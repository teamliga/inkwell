package api

import (
	"errors"
	"net/http"
	"strconv"

	"inkwell/internal/roster"
	"inkwell/internal/store"
)

// Which account is a player's own, as an admin verified it (player_accounts):
// only such an account can be made the player's roster deputy. Linking and
// unlinking need a reason, which the audit log keeps.

func (a *API) routeAdminPlayerAccounts(admin func(handlerFunc) http.Handler) {
	a.mux.Handle("GET /api/admin/players/{id}/account", admin(a.adminPlayerAccount))
	a.mux.Handle("POST /api/admin/players/{id}/account", admin(a.mutation(a.adminVerifyPlayerAccount)))
	a.mux.Handle("POST /api/admin/players/{id}/account/revoke", admin(a.mutation(a.adminRevokePlayerAccount)))
}

const maxVerificationReason = 500

type playerAccountJSON struct {
	AccountID  int64   `json:"accountId"`
	Email      string  `json:"email"`
	Name       string  `json:"name"`
	Disabled   bool    `json:"disabled"`
	Reason     string  `json:"reason"`
	VerifiedAt string  `json:"verifiedAt"`
	VerifiedBy *string `json:"verifiedBy"`
}

type playerAccountResponse struct {
	Account *playerAccountJSON `json:"account"`
}

// stakeholderError maps the refusals that keep one account from acting for
// two teams of a season, or for a player who isn't its own. The messages
// name neither the other team nor the other account or player.
func stakeholderError(err error) error {
	switch {
	case errors.Is(err, store.ErrStakeholderConflict):
		return Conflict("Diese Person oder ihr Konto ist in dieser Saison schon für ein anderes Team tätig (als Manager oder Vertretung). Niemand handelt für zwei Teams einer Saison.")
	case errors.Is(err, store.ErrPlayerAccountUnverified):
		return Conflict("Dieses Konto ist nicht als das eigene Konto der Person bestätigt. Das bestätigt die Ligaleitung auf der Spielerseite.").On("account")
	case errors.Is(err, store.ErrDeputyTaken):
		return Conflict("Diese Person vertritt das Team schon über ein anderes Konto.").On("player")
	case errors.Is(err, store.ErrDeputyRemoval):
		return Forbidden("Die Vertretung eines anderen Kontos beendet nur der Manager oder die Ligaleitung.")
	case errors.Is(err, store.ErrPlayerAccountTaken):
		return Conflict("Die Person oder das Konto ist schon mit jemand anderem verknüpft. Löse zuerst diese Verknüpfung.").On("email")
	}
	return err
}

func entryManagerConflict(err error) error {
	team := "dieses Teams"
	var c store.EntryManagerConflict
	if errors.As(err, &c) {
		team = "von " + c.Team
	}
	return Conflict("Ein Manager " + team + " ist in der Saison schon für ein anderes Team tätig. Niemand handelt für zwei Teams einer Saison.")
}

func playerAccountError(err error) error {
	switch {
	case errors.Is(err, roster.ErrForbidden):
		return Forbidden("Konten bestätigt nur die Ligaleitung.")
	case errors.Is(err, store.ErrVerificationReason):
		return BadRequest("Bitte gib einen Grund an (höchstens " + strconv.Itoa(maxVerificationReason) + " Zeichen).").On("reason")
	case errors.Is(err, store.ErrNoAccount):
		return NotFound("Kein Konto mit dieser E-Mail-Adresse.").On("email")
	case errors.Is(err, store.ErrAccountDisabled):
		return Conflict("Dieses Konto ist gesperrt. Entsperre es zuerst.").On("email")
	case errors.Is(err, store.ErrNoPlayerAccount):
		return NotFound("Dieses Konto ist nicht mit der Person verknüpft.")
	case errors.Is(err, store.ErrNoPlayer), errors.Is(err, store.ErrPlayerErased):
		return playerError(err)
	}
	return stakeholderError(err)
}

func (a *API) writePlayerAccount(w http.ResponseWriter, r *http.Request, playerID int64) error {
	ctx := r.Context()
	link, err := a.store.PlayerAccountOf(ctx, playerID)
	if err != nil {
		return err
	}
	resp := playerAccountResponse{}
	if link != nil {
		acc, err := a.store.AccountByID(ctx, link.AccountID)
		if err != nil {
			return err
		}
		out := playerAccountJSON{
			AccountID: acc.ID, Email: acc.Email, Name: acc.Name, Disabled: acc.Disabled,
			Reason: link.Reason, VerifiedAt: link.VerifiedAt,
		}
		if link.VerifiedBy != nil {
			by, err := a.store.AccountByID(ctx, *link.VerifiedBy)
			if err != nil && !errors.Is(err, store.ErrNoAccount) {
				return err
			}
			if by != nil {
				out.VerifiedBy = &by.Name
			}
		}
		resp.Account = &out
	}
	writeJSON(w, resp)
	return nil
}

// existingPlayer answers 404 for a player that doesn't exist.
func (a *API) existingPlayer(r *http.Request) (int64, error) {
	id, err := pathPlayer(r)
	if err != nil {
		return 0, err
	}
	if _, err := a.store.PlayerAdmin(r.Context(), id, 0); err != nil {
		return 0, playerError(err)
	}
	return id, nil
}

func (a *API) adminPlayerAccount(w http.ResponseWriter, r *http.Request) error {
	id, err := a.existingPlayer(r)
	if err != nil {
		return err
	}
	return a.writePlayerAccount(w, r, id)
}

func (a *API) adminVerifyPlayerAccount(w http.ResponseWriter, r *http.Request) error {
	id, err := a.existingPlayer(r)
	if err != nil {
		return err
	}
	var req struct {
		Email  string `json:"email"`
		Reason string `json:"reason"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	if store.NormalizeEmail(req.Email) == "" {
		return BadRequest("Bitte gib die E-Mail-Adresse des Kontos an.").On("email")
	}
	acc, err := a.store.AccountByEmail(r.Context(), req.Email)
	if err != nil {
		return playerAccountError(err)
	}
	if _, err := a.store.VerifyPlayerAccount(r.Context(), acc.ID, id, req.Reason, &accountFrom(r).ID, a.now()); err != nil {
		return playerAccountError(err)
	}
	return a.writePlayerAccount(w, r, id)
}

func (a *API) adminRevokePlayerAccount(w http.ResponseWriter, r *http.Request) error {
	id, err := a.existingPlayer(r)
	if err != nil {
		return err
	}
	var req struct {
		AccountID int64  `json:"accountId"`
		Reason    string `json:"reason"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	if err := a.store.RevokePlayerAccount(r.Context(), req.AccountID, id, req.Reason, &accountFrom(r).ID, a.now()); err != nil {
		return playerAccountError(err)
	}
	return a.writePlayerAccount(w, r, id)
}
