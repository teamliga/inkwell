package api

import (
	"errors"
	"net/http"
	"slices"
	"strconv"

	"inkwell/internal/league"
	"inkwell/internal/roster"
	"inkwell/internal/store"
)

// Roster deputies of a dach2027 team (Ligakonzept §9): the manager hands a
// roster player, through the account an admin verified as theirs, some of
// the team's duties. As with the roster, the season is the current one and
// the actor the session's account. Deputies see the list; only the manager
// and admins change it.

type dachDeputyJSON struct {
	AccountID   int64    `json:"accountId"`
	PlayerID    int64    `json:"playerId"`
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
	GrantedAt   string   `json:"grantedAt"`
	// False while the grant counts for nothing: the player left the roster,
	// the link was revoked or the account serves another team.
	Active bool `json:"active"`
}

type dachDeputyCandidateJSON struct {
	PlayerID int64  `json:"playerId"`
	Name     string `json:"name"`
	Verified bool   `json:"verified"`
	Disabled bool   `json:"disabled,omitempty"`
}

type dachDeputiesResponse struct {
	Season      managerSeasonJSON `json:"season"`
	Deputies    []dachDeputyJSON  `json:"deputies"`
	Permissions []string          `json:"permissions"`
	// The active roster with whether each has a verified account; only for
	// whoever may grant.
	Candidates []dachDeputyCandidateJSON `json:"candidates"`
	// The session's own permissions when it comes in as a deputy.
	Mine    []string `json:"mine"`
	CanEdit bool     `json:"canEdit"`
}

func (a *API) routeManagerDACHDeputies() {
	const base = "/api/manager/team/{slug}/dach-deputies"
	member := a.teamMember
	a.mux.Handle("GET "+base, member(a.managerDACHDeputies))
	a.mux.Handle("POST "+base, member(a.mutation(a.managerDACHGrantDeputy)))
	a.mux.Handle("POST "+base+"/{account}/revoke", member(a.mutation(a.managerDACHRevokeDeputy)))
	a.mux.Handle("GET /api/deputy/teams", member(a.deputyTeams))
}

var errNoDeputy = NotFound("Diese Person ist keine Stellvertretung des Teams.")

func dachDeputyError(err error) error {
	switch {
	case errors.Is(err, store.ErrNoDeputy):
		return errNoDeputy
	case errors.Is(err, roster.ErrUnknownPermission):
		return BadRequest("Unbekanntes Recht.").On("permissions")
	case errors.Is(err, store.ErrPlayerAccountUnverified):
		return Conflict("Für diese Person hat die Ligaleitung noch kein eigenes Konto bestätigt. Erst dann kann sie das Team vertreten.").On("player")
	case errors.Is(err, store.ErrNoAccount), errors.Is(err, store.ErrAccountDisabled):
		return Conflict("Das bestätigte Konto dieser Person ist gesperrt.").On("player")
	case errors.Is(err, store.ErrStakeholderConflict):
		return Conflict("Diese Person ist in dieser Saison schon für ein anderes Team tätig. Niemand handelt für zwei Teams einer Saison.").On("player")
	}
	return dachRosterError(err)
}

func permissionStrings(in []roster.Permission) []string {
	out := make([]string, len(in))
	for i, p := range in {
		out[i] = string(p)
	}
	return out
}

func (a *API) writeDACHDeputies(w http.ResponseWriter, r *http.Request, seasonID, teamID int64) error {
	ctx := r.Context()
	season, _, err := a.store.CurrentSeason(ctx)
	if err != nil {
		return err
	}
	actor, err := a.store.DACHActor(ctx, accountFrom(r).ID, seasonID, teamID, a.now())
	if err != nil {
		return dachDeputyError(err)
	}
	list, err := a.store.TeamDeputies(ctx, seasonID, teamID)
	if err != nil {
		return dachDeputyError(err)
	}
	out := dachDeputiesResponse{
		Season: managerSeasonJSON{season.ID, season.Name}, Deputies: make([]dachDeputyJSON, len(list)),
		Permissions: permissionStrings(roster.Permissions), Candidates: []dachDeputyCandidateJSON{}, Mine: []string{},
		CanEdit: actor.CanAppointDeputies(),
	}
	if actor.DeputyActive && !actor.Admin && !actor.Manager {
		out.Mine = permissionStrings(actor.Deputy)
	}
	for i, d := range list {
		held, err := a.store.DACHActor(ctx, d.AccountID, seasonID, teamID, a.now())
		if err != nil {
			return err
		}
		out.Deputies[i] = dachDeputyJSON{
			AccountID: d.AccountID, PlayerID: d.PlayerID, Name: d.PlayerName,
			Permissions: permissionStrings(d.Permissions), GrantedAt: d.GrantedAt, Active: held.DeputyActive,
		}
	}
	if out.CanEdit {
		ro, err := a.store.DACHRoster(ctx, seasonID, teamID)
		if err != nil {
			return dachDeputyError(err)
		}
		for _, m := range ro.Active {
			verified, disabled, err := a.store.DeputyCandidateStatus(ctx, m.PlayerID)
			if err != nil {
				return err
			}
			out.Candidates = append(out.Candidates, dachDeputyCandidateJSON{PlayerID: m.PlayerID, Name: m.Name, Verified: verified, Disabled: disabled})
		}
	}
	writeJSON(w, out)
	return nil
}

func (a *API) managerDACHDeputies(w http.ResponseWriter, r *http.Request) error {
	seasonID, teamID, err := a.dachTeam(r)
	if err != nil {
		return err
	}
	return a.writeDACHDeputies(w, r, seasonID, teamID)
}

func (a *API) managerDACHGrantDeputy(w http.ResponseWriter, r *http.Request) error {
	seasonID, teamID, err := a.dachTeam(r)
	if err != nil {
		return err
	}
	var req struct {
		Player      *int64   `json:"player"`
		Permissions []string `json:"permissions"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	if req.Player == nil {
		return BadRequest("Bitte wähle eine Person aus dem Kader.").On("player")
	}
	perms, err := roster.ParsePermissions(req.Permissions)
	if err != nil {
		return dachDeputyError(err)
	}
	if len(perms) == 0 {
		return BadRequest("Wähle mindestens ein Recht.").On("permissions")
	}
	ctx := r.Context()
	// The actor and the roster come first, so that only someone who may
	// grant learns whether a player has a verified account.
	actor, err := a.store.DACHActor(ctx, accountFrom(r).ID, seasonID, teamID, a.now())
	if err != nil {
		return dachDeputyError(err)
	}
	if !actor.CanAppointDeputies() {
		return dachDeputyError(roster.ErrForbidden)
	}
	ro, err := a.store.DACHRoster(ctx, seasonID, teamID)
	if err != nil {
		return dachDeputyError(err)
	}
	if !slices.ContainsFunc(ro.Active, func(m store.DACHMember) bool { return m.PlayerID == *req.Player }) {
		return errNotOnRoster.On("player")
	}
	link, err := a.store.PlayerAccountOf(ctx, *req.Player)
	if err != nil {
		return err
	}
	if link == nil {
		return dachDeputyError(store.ErrPlayerAccountUnverified)
	}
	if _, err := a.store.GrantDeputy(ctx, seasonID, teamID, link.AccountID, *req.Player, perms, &accountFrom(r).ID, a.now()); err != nil {
		return dachDeputyError(err)
	}
	return a.writeDACHDeputies(w, r, seasonID, teamID)
}

func (a *API) managerDACHRevokeDeputy(w http.ResponseWriter, r *http.Request) error {
	seasonID, teamID, err := a.dachTeam(r)
	if err != nil {
		return err
	}
	accountID, err := strconv.ParseInt(r.PathValue("account"), 10, 64)
	if err != nil {
		return errNoDeputy
	}
	if err := a.store.RevokeDeputy(r.Context(), seasonID, teamID, accountID, &accountFrom(r).ID, a.now()); err != nil {
		return dachDeputyError(err)
	}
	return a.writeDACHDeputies(w, r, seasonID, teamID)
}

// deputyTeams lists the teams whose roster the session may open as a deputy
// in the current dach2027 season; empty in any other season.
type deputyTeamJSON struct {
	managerTeamJSON
	// The session's rights there, so the page offers only what they allow.
	Permissions []string `json:"permissions"`
}

func (a *API) deputyTeams(w http.ResponseWriter, r *http.Request) error {
	out := []deputyTeamJSON{}
	season, ok, err := a.store.CurrentSeason(r.Context())
	if err != nil {
		return err
	}
	if ok {
		f, err := a.store.SeasonCompetitionFormat(r.Context(), season.ID)
		if err != nil {
			return err
		}
		if f == league.FormatDACH2027 {
			teams, err := a.store.DeputyTeams(r.Context(), accountFrom(r).ID, season.ID, a.now())
			if err != nil {
				return err
			}
			for _, t := range teams {
				actor, err := a.store.DACHActor(r.Context(), accountFrom(r).ID, season.ID, t.ID, a.now())
				if err != nil {
					return err
				}
				out = append(out, deputyTeamJSON{managerTeamJSON{t.Slug, t.Name, teamLogoURL(t.Slug, t.LogoPath)}, permissionStrings(actor.Deputy)})
			}
		}
	}
	writeJSON(w, out)
	return nil
}
