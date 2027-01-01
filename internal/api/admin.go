package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"time"

	"inkwell/internal/mail"
	"inkwell/internal/store"
)

// The admin area's account pages (Phase 2 step 3): accounts, invites, roles and
// the audit log. Every route here is admin-only; the other admin pages register
// theirs from routeAdmin too.

func (a *API) routeAdmin() {
	admin := func(h handlerFunc) http.Handler { return a.authed("admin", h) }
	a.routeAdminSurveys(admin)
	a.routeAdminCostShares(admin)
	a.mux.Handle("GET /api/admin/accounts", admin(a.adminAccounts))
	a.mux.Handle("POST /api/admin/accounts/invite", admin(a.mutation(a.adminInvite)))
	a.mux.Handle("POST /api/admin/accounts/{id}/roles", admin(a.mutation(a.adminRoles)))
	a.mux.Handle("POST /api/admin/accounts/{id}/disabled", admin(a.mutation(a.adminDisabled)))
	a.mux.Handle("POST /api/admin/accounts/{id}/reset", admin(a.mutation(a.adminReset)))
	a.mux.Handle("POST /api/admin/accounts/{id}/erase", admin(a.mutation(a.adminEraseAccount)))
	a.mux.Handle("GET /api/admin/audit", admin(a.adminAudit))
	a.mux.Handle("GET /api/admin/overview", admin(a.adminOverview))
	a.routeAdminSeasons(admin)
	a.routeAdminMatchdays(admin)
	a.routeAdminTeams(admin)
	a.routeAdminManagers(admin)
	a.routeAdminPlayers(admin)
	a.routeAdminSchedule(admin)
	a.routeAdminResults(admin)
	a.routeAdminPlayoffs(admin)
	a.routeAdminWarnings(admin)
	a.routeAdminContent(admin)
	a.routeAdminAnalytics(admin)
	a.routeAdminDrafts(admin)
	a.routeAdminJudges(admin)
	a.routeAdminStreamers(admin)
	a.routeAdminJobs(admin)
	a.routeAdminSetChamps(admin)
	a.routeAdminSponsors(admin)
	a.routeAdminRecruit(admin)
	a.routeAdminCalendarEntries(admin)
	a.routeAdminIntegrations(admin)
	a.routeAdminQuali(admin)
	a.routeAdminQualiBo3s(admin)
	a.routeAdminTransitions(admin)
	a.routeAdminDuelConfirmations(admin)
	a.routeAdminDACHRosters(admin)
}

// Account states as the admin pages show them.
const (
	stateInvited  = "invited"
	stateActive   = "active"
	stateDisabled = "disabled"
)

type adminAccountJSON struct {
	ID        int64    `json:"id"`
	Email     string   `json:"email"`
	Name      string   `json:"name"`
	Roles     []string `json:"roles"`
	State     string   `json:"state"`
	CreatedAt string   `json:"createdAt"`
}

func toAdminAccount(acc *store.Account) adminAccountJSON {
	state := stateActive
	switch {
	case acc.Disabled:
		state = stateDisabled
	case acc.PasswordHash == "":
		state = stateInvited
	}
	return adminAccountJSON{acc.ID, acc.Email, acc.Name, acc.Roles, state, acc.CreatedAt}
}

type adminAccountsResponse struct {
	Accounts []adminAccountJSON `json:"accounts"`
	Roles    []string           `json:"roles"`
	// Whether invite and reset links go out by mail; without mail the admin
	// passes the link on by hand.
	Mail bool `json:"mail"`
}

func (a *API) mailOn(ctx context.Context) bool { return mail.On(ctx, a.mail) }

func (a *API) adminAccounts(w http.ResponseWriter, r *http.Request) error {
	list, err := a.store.Accounts(r.Context())
	if err != nil {
		return err
	}
	out := make([]adminAccountJSON, len(list))
	for i := range list {
		out[i] = toAdminAccount(&list[i])
	}
	writeJSON(w, adminAccountsResponse{out, store.Roles, a.mailOn(r.Context())})
	return nil
}

// adminLinkResponse carries an invite or reset link back to the admin, who may
// have to pass it on by hand (no mail, or the mail didn't arrive). Only admins
// see it, and they could make a new link at any time anyway.
type adminLinkResponse struct {
	Account adminAccountJSON `json:"account"`
	Link    string           `json:"link"`
	Mailed  bool             `json:"mailed"`
}

func (a *API) adminInvite(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Email string   `json:"email"`
		Roles []string `json:"roles"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	by := accountFrom(r)
	token, err := a.store.Invite(r.Context(), req.Email, req.Roles, &by.ID, a.now())
	switch {
	case errors.Is(err, store.ErrAccountActive):
		return Conflict("Dieses Konto ist schon aktiv. Es braucht einen Link zum Zurücksetzen, keine Einladung.")
	case errors.Is(err, store.ErrUnknownRole):
		return BadRequest("Unbekannte Rolle.")
	case errors.Is(err, store.ErrBadEmail):
		return BadRequest("Bitte gib eine E-Mail-Adresse ein.")
	case err != nil:
		return err
	}
	acc, err := a.store.AccountByEmail(r.Context(), req.Email)
	if err != nil {
		return err
	}
	link := a.InviteURL(token)
	mailed := a.sendLink(r.Context(), acc, InviteMailSubject, InviteMailBody(by.Name, link))
	writeJSON(w, adminLinkResponse{toAdminAccount(acc), link, mailed})
	return nil
}

// sendLink mails a link and reports whether that worked. Unlike the "forgot
// password" form, the admin waits for the answer: they need to know whether
// to pass the link on themselves.
func (a *API) sendLink(ctx context.Context, acc *store.Account, subject, body string) bool {
	if !a.mailOn(ctx) {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := a.mail.Send(ctx, acc.Email, subject, body); err != nil {
		log.Printf("link mail for account %d: %v", acc.ID, err)
		return false
	}
	return true
}

func (a *API) sendMail(ctx context.Context, to, subject, body string) bool {
	if !a.mailOn(ctx) {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := a.mail.Send(ctx, to, subject, body); err != nil {
		log.Printf("mail: %v", err)
		return false
	}
	return true
}

// target is the account named by the path.
func (a *API) target(r *http.Request) (*store.Account, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return nil, NotFound("Kein solches Konto.")
	}
	acc, err := a.store.AccountByID(r.Context(), id)
	if errors.Is(err, store.ErrNoAccount) {
		return nil, NotFound("Kein solches Konto.")
	}
	return acc, err
}

func (a *API) adminRoles(w http.ResponseWriter, r *http.Request) error {
	acc, err := a.target(r)
	if err != nil {
		return err
	}
	var req struct {
		Roles []string `json:"roles"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	if req.Roles == nil {
		req.Roles = []string{}
	}
	by := accountFrom(r)
	// An admin keeps their own admin role, so at least one admin always remains.
	if acc.ID == by.ID && !slices.Contains(req.Roles, "admin") {
		return Conflict("Deine eigene Admin-Rolle kannst du nicht entfernen.")
	}
	err = a.store.SetRoles(r.Context(), acc.ID, req.Roles, &by.ID)
	if errors.Is(err, store.ErrUnknownRole) {
		return BadRequest("Unbekannte Rolle.")
	}
	if err != nil {
		return err
	}
	return a.writeAdminAccount(w, r, acc.ID)
}

func (a *API) adminDisabled(w http.ResponseWriter, r *http.Request) error {
	acc, err := a.target(r)
	if err != nil {
		return err
	}
	var req struct {
		Disabled bool `json:"disabled"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	by := accountFrom(r)
	if acc.ID == by.ID && req.Disabled {
		return Conflict("Dein eigenes Konto kannst du nicht sperren.")
	}
	if err := a.store.SetDisabled(r.Context(), acc.ID, req.Disabled, &by.ID, a.now()); err != nil {
		return err
	}
	return a.writeAdminAccount(w, r, acc.ID)
}

// adminEraseAccount anonymises an account at its owner's request (DSGVO Art. 17).
func (a *API) adminEraseAccount(w http.ResponseWriter, r *http.Request) error {
	acc, err := a.target(r)
	if err != nil {
		return err
	}
	by := accountFrom(r)
	if acc.ID == by.ID {
		return Conflict("Dein eigenes Konto kann nur jemand anderes aus der Ligaleitung löschen.")
	}
	err = a.store.EraseAccount(r.Context(), acc.ID, &by.ID, a.now())
	if errors.Is(err, store.ErrLastAdmin) {
		return Conflict("Das ist das letzte aktive Konto der Ligaleitung.")
	}
	if err != nil {
		return err
	}
	writeJSON(w, nil)
	return nil
}

// adminReset makes a password reset link for an active account; an account
// that is still invited gets a new invite instead (its old link is replaced).
func (a *API) adminReset(w http.ResponseWriter, r *http.Request) error {
	acc, err := a.target(r)
	if err != nil {
		return err
	}
	if acc.Disabled {
		return Conflict("Das Konto ist gesperrt. Entsperre es zuerst.")
	}
	by := accountFrom(r)
	var link, subject, body string
	if acc.PasswordHash == "" {
		token, err := a.store.Invite(r.Context(), acc.Email, nil, &by.ID, a.now())
		if err != nil {
			return err
		}
		link = a.InviteURL(token)
		subject, body = InviteMailSubject, InviteMailBody(by.Name, link)
	} else {
		token, err := a.store.ResetLink(r.Context(), acc.ID, &by.ID, a.now())
		if err != nil {
			return err
		}
		link = a.ResetURL(token)
		subject, body = ResetMailSubject, ResetMailBody(acc.Name, link)
	}
	mailed := a.sendLink(r.Context(), acc, subject, body)
	writeJSON(w, adminLinkResponse{toAdminAccount(acc), link, mailed})
	return nil
}

func (a *API) writeAdminAccount(w http.ResponseWriter, r *http.Request, id int64) error {
	acc, err := a.store.AccountByID(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, toAdminAccount(acc))
	return nil
}

const InviteMailSubject = "Inkwell: Einladung zu deinem Konto"

func InviteMailBody(inviter, link string) string {
	who := "Du wurdest"
	if inviter != "" {
		who = inviter + " hat dich"
	}
	return fmt.Sprintf(`Hallo,

%s zu einem Konto bei Inkwell eingeladen. Über diesen Link legst
du deinen Namen und dein Passwort fest; er gilt sieben Tage und nur einmal:

%s

Wenn du damit nichts anfangen kannst, ignoriere diese Mail einfach.
`, who, link)
}

const auditPage = 100

type auditEntryJSON struct {
	ID     int64           `json:"id"`
	At     string          `json:"at"`
	Actor  *auditActorJSON `json:"actor"`
	Action string          `json:"action"`
	Target *string         `json:"target"`
	Detail json.RawMessage `json:"detail"`
}

type auditActorJSON struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

type auditResponse struct {
	Entries []auditEntryJSON `json:"entries"`
	// The id to pass as ?before= for the next (older) page; null on the last.
	Next *int64 `json:"next"`
}

// adminAudit is the audit log, newest first, a page at a time (?before=id).
// The actor is resolved to the account; an erased one is named as such, and
// the command line and the system have none (actor null).
func (a *API) adminAudit(w http.ResponseWriter, r *http.Request) error {
	var before int64
	if v := r.URL.Query().Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			return BadRequest("Ungültiger Parameter before.")
		}
		before = n
	}
	// ?logins=0 leaves out successful logins, which are most of the log.
	// Failed ones stay: they are what someone looking for trouble wants.
	var skip []string
	if r.URL.Query().Get("logins") == "0" {
		skip = append(skip, "account.login")
	}
	// One more than a page tells whether there is a next one.
	entries, err := a.store.AuditLog(r.Context(), auditPage+1, before, skip...)
	if err != nil {
		return err
	}
	var next *int64
	if len(entries) > auditPage {
		entries = entries[:auditPage]
		next = &entries[auditPage-1].ID
	}
	actors := map[int64]*auditActorJSON{}
	out := make([]auditEntryJSON, len(entries))
	for i, e := range entries {
		out[i] = auditEntryJSON{ID: e.ID, At: e.At, Action: e.Action, Target: e.Target}
		if e.Detail != nil && json.Valid([]byte(*e.Detail)) {
			out[i].Detail = json.RawMessage(*e.Detail)
		} else {
			out[i].Detail = json.RawMessage("null")
		}
		if e.AccountID == nil {
			continue
		}
		actor, seen := actors[*e.AccountID]
		if !seen {
			acc, err := a.store.AccountByID(r.Context(), *e.AccountID)
			if err != nil && !errors.Is(err, store.ErrNoAccount) {
				return err
			}
			actor = &auditActorJSON{ID: *e.AccountID, Name: store.ErasedAccountName}
			if acc != nil {
				actor = &auditActorJSON{acc.ID, acc.Email, acc.Name}
			}
			actors[*e.AccountID] = actor
		}
		out[i].Actor = actor
	}
	writeJSON(w, auditResponse{out, next})
	return nil
}
