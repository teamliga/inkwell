package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"inkwell/internal/decks"
	"inkwell/internal/league"
	"inkwell/internal/store"
)

// The "Quali" section of /manager, for a team in a tournament that hasn't
// finished: check-in, the roster with photos, decks and result reports.

func (a *API) routeManagerQuali(manager func(handlerFunc) http.Handler) {
	base := "/api/manager/team/{slug}/quali"
	a.mux.Handle("GET "+base, manager(a.managerQuali))
	a.mux.Handle("POST "+base+"/checkin", manager(a.mutation(a.managerQualiCheckIn)))
	a.mux.Handle("GET "+base+"/candidates", manager(a.managerQualiCandidates))
	a.mux.Handle("POST "+base+"/add", manager(a.mutation(a.managerQualiAddKnownPlayer)))
	a.mux.Handle("POST "+base+"/players", manager(a.mutation(a.managerQualiAddPlayer)))
	a.mux.Handle("POST "+base+"/players/{id}", manager(a.mutation(a.managerQualiUpdatePlayer)))
	a.mux.Handle("POST "+base+"/players/{id}/delete", manager(a.mutation(a.managerQualiRemovePlayer)))
	a.mux.Handle("POST "+base+"/players/{id}/photo", manager(a.upload(a.managerQualiUploadPhoto)))
	a.mux.Handle("POST "+base+"/players/{id}/photo/delete", manager(a.mutation(a.managerQualiDeletePhoto)))
	a.mux.Handle("POST "+base+"/players/{id}/photo-consent", manager(a.mutation(a.managerQualiPhotoConsent)))
	a.mux.Handle("POST "+base+"/decks/check", manager(a.mutation(a.managerQualiCheckDeck)))
	a.mux.Handle("POST "+base+"/decks/{slot}", manager(a.mutation(a.managerQualiSaveDeck)))
	a.mux.Handle("POST "+base+"/decks/{slot}/delete", manager(a.mutation(a.managerQualiDeleteDeck)))
	a.mux.Handle("POST "+base+"/report", manager(a.mutation(a.managerQualiReport)))
}

type managerQualiPlayerJSON struct {
	ID       int64   `json:"id"`
	Slug     string  `json:"slug"`
	Name     string  `json:"name"`
	Nickname *string `json:"nickname"`
	PhotoURL *string `json:"photoUrl"`
	HasDeck  bool    `json:"hasDeck"`
	// Whether the team may change the name and photo.
	Editable     bool `json:"editable"`
	PhotoConsent bool `json:"photoConsent"`
}

type managerQualiDeckJSON struct {
	Slot        int             `json:"slot"`
	ID          int64           `json:"id"`
	Player      deckPlayerJSON  `json:"player"`
	Name        *string         `json:"name"`
	Ink         string          `json:"ink"`
	Inks        []string        `json:"inks"`
	CardCount   int             `json:"cardCount"`
	Valid       bool            `json:"valid"`
	Problems    []decks.Problem `json:"problems"`
	List        string          `json:"list"`
	SubmittedAt string          `json:"submittedAt"`
}

// A score from the team's side: for is its games, against the opponent's.
type sideReportJSON struct {
	GamesFor        int    `json:"gamesFor"`
	GamesAgainst    int    `json:"gamesAgainst"`
	IntentionalDraw bool   `json:"intentionalDraw"`
	At              string `json:"at"`
}

func sideReport(r *store.TReport, isA bool) *sideReportJSON {
	if r == nil {
		return nil
	}
	if isA {
		return &sideReportJSON{r.GamesA, r.GamesB, r.IntentionalDraw, r.At}
	}
	return &sideReportJSON{r.GamesB, r.GamesA, r.IntentionalDraw, r.At}
}

type managerQualiMatchJSON struct {
	PairingID int64        `json:"pairingId"`
	Round     int          `json:"round"`
	Table     *int         `json:"table"`
	Opponent  *teamRefJSON `json:"opponent"`
	IsA       bool         `json:"isA"`
	Status    string       `json:"status"`
	Current   bool         `json:"current"`
	// The confirmed result, from the team's side.
	Result *sideReportJSON `json:"result"`
	Own    *sideReportJSON `json:"own"`
	// Whether the opponent reported; what they reported shows only in a conflict.
	TheirsIn bool            `json:"theirsIn"`
	Theirs   *sideReportJSON `json:"theirs"`
}

type managerQualiParticipantJSON struct {
	ID          int64   `json:"id"`
	Seed        int     `json:"seed"`
	CheckedInAt *string `json:"checkedInAt"`
	DroppedAt   *string `json:"droppedAt"`
}

type managerQualiJSON struct {
	Tournament     *tournamentJSON              `json:"tournament"`
	Participant    *managerQualiParticipantJSON `json:"participant"`
	Standing       *standingJSON                `json:"standing"`
	CanCheckIn     bool                         `json:"canCheckIn"`
	RosterEditable bool                         `json:"rosterEditable"`
	DecksEditable  bool                         `json:"decksEditable"`
	CanForce       bool                         `json:"canForce"`
	MinPlayers     int                          `json:"minPlayers"`
	MaxPlayers     int                          `json:"maxPlayers"`
	Format         deckFormatJSON               `json:"format"`
	Players        []managerQualiPlayerJSON     `json:"players"`
	Decks          []managerQualiDeckJSON       `json:"decks"`
	Matches        []managerQualiMatchJSON      `json:"matches"`
}

// qualiTeam is the managed team's place in a running or coming tournament.
func (a *API) qualiTeam(r *http.Request) (int64, *store.TournamentState, *store.TParticipant, error) {
	teamID, err := a.managedTeam(r)
	if err != nil {
		return 0, nil, nil, err
	}
	st, p, err := a.store.ActiveParticipation(r.Context(), teamID)
	if err != nil {
		return 0, nil, nil, err
	}
	return teamID, st, p, nil
}

var errNoQuali = NotFound("Dein Team spielt in keinem laufenden Turnier.")

func (a *API) activeQuali(r *http.Request) (*store.TournamentState, *store.TParticipant, error) {
	_, st, p, err := a.qualiTeam(r)
	if err == nil && p == nil {
		err = errNoQuali
	}
	return st, p, err
}

func tournamentFormat(r *http.Request, a *API, st *store.TournamentState) (decks.Format, error) {
	if st.SeasonID == nil {
		return decks.Format{}, nil
	}
	return a.store.SeasonFormat(r.Context(), *st.SeasonID)
}

func (a *API) writeManagerQuali(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	_, st, p, err := a.qualiTeam(r)
	if err != nil {
		return err
	}
	out := managerQualiJSON{MinPlayers: minQualiPlayers, MaxPlayers: store.MaxTRoster, Players: []managerQualiPlayerJSON{},
		Decks: []managerQualiDeckJSON{}, Matches: []managerQualiMatchJSON{}, Format: deckFormatJSON{}}
	if p == nil {
		writeJSON(w, out)
		return nil
	}
	admin := accountFrom(r).HasRole("admin")
	out.Tournament = toTournament(st)
	out.Participant = &managerQualiParticipantJSON{p.ID, p.Seed, p.CheckedInAt, p.DroppedAt}
	for _, s := range toStandings(st) {
		if s.ID == p.ID {
			s := s
			out.Standing = &s
		}
	}
	notStarted := st.CurrentRound == 0
	out.CanCheckIn = notStarted && p.DroppedAt == nil
	out.RosterEditable = notStarted
	out.DecksEditable = notStarted || admin
	out.CanForce = admin
	format, err := tournamentFormat(r, a, st)
	if err != nil {
		return err
	}
	out.Format = toDeckFormat(format)
	roster, err := a.store.TournamentRoster(ctx, p.ID)
	if err != nil {
		return err
	}
	for _, pl := range roster {
		out.Players = append(out.Players, managerQualiPlayerJSON{pl.ID, pl.Slug, pl.Name, pl.Nickname,
			photoURL(store.Player{Slug: pl.Slug, Photo: pl.ImagePath}), pl.HasDeck, pl.Kept, pl.PhotoConsent})
	}
	own, err := a.store.ParticipantDecks(ctx, p.ID)
	if err != nil {
		return err
	}
	texts := make([]string, len(own))
	for i, d := range own {
		texts[i] = d.List
	}
	lists, _, checks, err := a.checkLists(ctx, format, texts...)
	if err != nil {
		return err
	}
	for i, d := range own {
		out.Decks = append(out.Decks, managerQualiDeckJSON{
			Slot: d.Slot, ID: d.ID, Player: deckPlayerJSON{d.Player.ID, d.Player.Slug, d.Player.Name}, Name: d.Name,
			Ink: d.Inks, Inks: league.Inks(d.Inks), CardCount: lists[i].Total(), Valid: checks[i].Valid,
			Problems: checks[i].Problems, List: d.List, SubmittedAt: d.SubmittedAt,
		})
	}
	for _, rd := range st.Rounds {
		for _, pr := range rd.Pairings {
			isA := pr.A == p.ID
			if !isA && (pr.B == nil || *pr.B != p.ID) {
				continue
			}
			m := managerQualiMatchJSON{PairingID: pr.ID, Round: rd.No, Table: pr.Table, IsA: isA, Status: pr.Status,
				Current: rd.No == st.CurrentRound && st.Status == "running"}
			if pr.B != nil {
				opp := st.Participant(pr.A)
				if isA {
					opp = st.Participant(*pr.B)
				}
				m.Opponent = &teamRefJSON{opp.Team.Slug, opp.Team.Name}
			}
			if pr.Status == "confirmed" {
				m.Result = sideReport(&store.TReport{GamesA: *pr.GamesA, GamesB: *pr.GamesB, IntentionalDraw: pr.IntentionalDraw}, isA)
			}
			mine, theirs := pr.ReportA, pr.ReportB
			if !isA {
				mine, theirs = pr.ReportB, pr.ReportA
			}
			m.Own, m.TheirsIn = sideReport(mine, isA), theirs != nil
			if pr.Status == "conflict" {
				m.Theirs = sideReport(theirs, isA)
			}
			out.Matches = append(out.Matches, m)
		}
	}
	writeJSON(w, out)
	return nil
}

func (a *API) managerQuali(w http.ResponseWriter, r *http.Request) error {
	return a.writeManagerQuali(w, r)
}

func qualiError(err error) error {
	switch {
	case errors.Is(err, store.ErrTRosterFull):
		return Conflict(fmt.Sprintf("Der Kader ist voll (höchstens %d).", store.MaxTRoster))
	case errors.Is(err, store.ErrNotInTRoster):
		return BadRequest("Diese Person steht nicht in eurem Turnierkader.").On("player")
	case errors.Is(err, store.ErrPlayerKeptElsewhere):
		return Conflict("Diese Person ist schon von einem anderen Team bekannt. Name, Foto und Einwilligung ändert die Ligaleitung.")
	case errors.Is(err, store.ErrPlayerHasDeck):
		return Conflict("Diese Person hat ein Deck. Lösch zuerst das Deck.")
	case errors.Is(err, store.ErrDecksClosed):
		return Conflict("Das Turnier läuft: Decks ändert nur noch die Turnierleitung.")
	case errors.Is(err, store.ErrDeckPlayerUsed):
		return Conflict("Diese Person hat schon ein Deck.").On("player")
	case errors.Is(err, store.ErrNoDeck):
		return NotFound("Auf diesem Platz liegt kein Deck.")
	case errors.Is(err, store.ErrPlayerErased):
		return Conflict("Diese Person wurde gelöscht.")
	case errors.Is(err, store.ErrNoPlayer):
		return NotFound("Keine solche Person.").On("player")
	case errors.Is(err, store.ErrPlayerInTournament):
		return Conflict("Diese Person steht schon in einem Kader dieses Turniers.").On("player")
	}
	return tournamentError(err)
}

func (a *API) managerQualiCheckIn(w http.ResponseWriter, r *http.Request) error {
	_, p, err := a.activeQuali(r)
	if err != nil {
		return err
	}
	var req struct {
		CheckedIn bool `json:"checkedIn"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	if err := a.store.SetCheckedIn(r.Context(), p.ID, req.CheckedIn, &accountFrom(r).ID, a.now()); err != nil {
		return qualiError(err)
	}
	return a.writeManagerQuali(w, r)
}

func qualiPlayerRequest(r *http.Request) (store.RegistrationPlayer, error) {
	var req struct {
		Name     string  `json:"name"`
		Nickname *string `json:"nickname"`
	}
	if err := decodeBody(r, &req); err != nil {
		return store.RegistrationPlayer{}, err
	}
	p := store.RegistrationPlayer{Name: oneLine(req.Name), Nickname: optionalText(req.Nickname)}
	switch {
	case p.Name == "":
		return p, BadRequest("Bitte gib einen Namen ein.").On("name")
	case tooLong(&p.Name, maxPlayerName):
		return p, BadRequest(fmt.Sprintf("Der Name ist zu lang (höchstens %d Zeichen).", maxPlayerName)).On("name")
	case tooLong(p.Nickname, maxNickname):
		return p, BadRequest(fmt.Sprintf("Der Spitzname hat höchstens %d Zeichen.", maxNickname)).On("nickname")
	}
	return p, nil
}

func (a *API) managerQualiAddPlayer(w http.ResponseWriter, r *http.Request) error {
	_, part, err := a.activeQuali(r)
	if err != nil {
		return err
	}
	p, err := qualiPlayerRequest(r)
	if err != nil {
		return err
	}
	if _, err := a.store.AddTournamentPlayer(r.Context(), part.ID, p, &accountFrom(r).ID, a.now()); err != nil {
		return qualiError(err)
	}
	return a.writeManagerQuali(w, r)
}

func (a *API) managerQualiCandidates(w http.ResponseWriter, r *http.Request) error {
	st, _, err := a.activeQuali(r)
	if err != nil {
		return err
	}
	return writeCandidates(w, r, func(ctx context.Context, q string) ([]store.RosterCandidate, error) {
		return a.store.TournamentCandidates(ctx, st.ID, q)
	})
}

func (a *API) managerQualiAddKnownPlayer(w http.ResponseWriter, r *http.Request) error {
	_, part, err := a.activeQuali(r)
	if err != nil {
		return err
	}
	var req struct {
		Player *int64 `json:"player"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	if req.Player == nil {
		return BadRequest("Bitte wähle eine Person.").On("player")
	}
	if err := a.store.AddKnownTournamentPlayer(r.Context(), part.ID, *req.Player, &accountFrom(r).ID, a.now()); err != nil {
		return qualiError(err)
	}
	return a.writeManagerQuali(w, r)
}

func pathQualiPlayer(r *http.Request) (int64, error) {
	return pathID(r, "id", "Diese Person steht nicht in eurem Turnierkader.")
}

func (a *API) managerQualiUpdatePlayer(w http.ResponseWriter, r *http.Request) error {
	_, part, err := a.activeQuali(r)
	if err != nil {
		return err
	}
	id, err := pathQualiPlayer(r)
	if err != nil {
		return err
	}
	p, err := qualiPlayerRequest(r)
	if err != nil {
		return err
	}
	if err := a.store.UpdateTournamentPlayer(r.Context(), part.ID, id, p, &accountFrom(r).ID); err != nil {
		return qualiError(err)
	}
	return a.writeManagerQuali(w, r)
}

func (a *API) managerQualiRemovePlayer(w http.ResponseWriter, r *http.Request) error {
	_, part, err := a.activeQuali(r)
	if err != nil {
		return err
	}
	id, err := pathQualiPlayer(r)
	if err != nil {
		return err
	}
	if err := a.store.RemoveTournamentPlayer(r.Context(), part.ID, id, &accountFrom(r).ID); err != nil {
		return qualiError(err)
	}
	return a.writeManagerQuali(w, r)
}

func (a *API) managerQualiUploadPhoto(w http.ResponseWriter, r *http.Request) error {
	if a.dataDir == "" {
		return &Error{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "Uploads sind nicht eingerichtet."}
	}
	_, part, err := a.activeQuali(r)
	if err != nil {
		return err
	}
	id, err := pathQualiPlayer(r)
	if err != nil {
		return err
	}
	roster, err := a.store.TournamentRoster(r.Context(), part.ID)
	if err != nil {
		return err
	}
	found := false
	for _, p := range roster {
		found = found || p.ID == id
	}
	if !found {
		return qualiError(store.ErrNotInTRoster)
	}
	rel, err := a.saveImage(r, photoDir, fmt.Sprintf("quali photo upload for player %d", id))
	if err != nil {
		return err
	}
	if _, err := a.store.SetTournamentPlayerPhoto(r.Context(), part.ID, id, &rel, &accountFrom(r).ID); err != nil {
		return qualiError(err)
	}
	return a.writeManagerQuali(w, r)
}

func (a *API) managerQualiDeletePhoto(w http.ResponseWriter, r *http.Request) error {
	_, part, err := a.activeQuali(r)
	if err != nil {
		return err
	}
	id, err := pathQualiPlayer(r)
	if err != nil {
		return err
	}
	old, err := a.store.SetTournamentPlayerPhoto(r.Context(), part.ID, id, nil, &accountFrom(r).ID)
	if err != nil {
		return qualiError(err)
	}
	if old != nil {
		a.removeUnusedPhoto(r.Context(), *old)
	}
	return a.writeManagerQuali(w, r)
}

func (a *API) managerQualiPhotoConsent(w http.ResponseWriter, r *http.Request) error {
	_, part, err := a.activeQuali(r)
	if err != nil {
		return err
	}
	id, err := pathQualiPlayer(r)
	if err != nil {
		return err
	}
	consent, err := decodePhotoConsent(r)
	if err != nil {
		return err
	}
	if err := a.store.SetTournamentPlayerPhotoConsent(r.Context(), part.ID, id, consent, &accountFrom(r).ID, a.now()); err != nil {
		return qualiError(err)
	}
	return a.writeManagerQuali(w, r)
}

func (a *API) managerQualiCheckDeck(w http.ResponseWriter, r *http.Request) error {
	st, _, err := a.activeQuali(r)
	if err != nil {
		return err
	}
	var req struct {
		List string `json:"list"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	format, err := tournamentFormat(r, a, st)
	if err != nil {
		return err
	}
	return a.writeDeckCheck(w, r, format, req.List)
}

func pathQualiSlot(r *http.Request) (int, error) {
	slot, err := strconv.Atoi(r.PathValue("slot"))
	if err != nil || slot < 1 || slot > store.MaxTRoster {
		return 0, BadRequest(fmt.Sprintf("Ein Team hat %d Deckplätze, 1 bis %d.", store.MaxTRoster, store.MaxTRoster)).On("slot")
	}
	return slot, nil
}

func (a *API) managerQualiSaveDeck(w http.ResponseWriter, r *http.Request) error {
	st, part, err := a.activeQuali(r)
	if err != nil {
		return err
	}
	slot, err := pathQualiSlot(r)
	if err != nil {
		return err
	}
	var req struct {
		Player *int64  `json:"player"`
		Name   *string `json:"name"`
		List   string  `json:"list"`
		Force  bool    `json:"force"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	name := optionalText(req.Name)
	switch {
	case req.Player == nil:
		return BadRequest("Wähle, wer das Deck spielt.").On("player")
	case name != nil && utf8.RuneCountInString(*name) > maxDeckName:
		return BadRequest("Der Deckname ist zu lang (höchstens " + strconv.Itoa(maxDeckName) + " Zeichen).").On("name")
	case strings.TrimSpace(req.List) == "":
		return BadRequest("Füge die Deckliste ein.").On("list")
	}
	format, err := tournamentFormat(r, a, st)
	if err != nil {
		return err
	}
	_, _, checks, err := a.checkLists(r.Context(), format, req.List)
	if err != nil {
		return err
	}
	admin := accountFrom(r).HasRole("admin")
	check := checks[0]
	if !check.Valid && !(admin && req.Force) {
		return &Error{Status: http.StatusBadRequest, Code: "invalid_deck", Field: "list",
			Message: "Das Deck erfüllt die Regeln nicht.", Details: check.Problems}
	}
	err = a.store.SaveTournamentDeck(r.Context(), store.TDeckWrite{ParticipantID: part.ID, Slot: slot, PlayerID: *req.Player,
		Name: name, Inks: check.Ink, List: strings.TrimSpace(req.List)}, admin, &accountFrom(r).ID, a.now())
	if err != nil {
		return qualiError(err)
	}
	return a.writeManagerQuali(w, r)
}

func (a *API) managerQualiDeleteDeck(w http.ResponseWriter, r *http.Request) error {
	_, part, err := a.activeQuali(r)
	if err != nil {
		return err
	}
	slot, err := pathQualiSlot(r)
	if err != nil {
		return err
	}
	admin := accountFrom(r).HasRole("admin")
	if err := a.store.DeleteTournamentDeck(r.Context(), part.ID, slot, admin, &accountFrom(r).ID); err != nil {
		return qualiError(err)
	}
	return a.writeManagerQuali(w, r)
}

func (a *API) managerQualiReport(w http.ResponseWriter, r *http.Request) error {
	st, part, err := a.activeQuali(r)
	if err != nil {
		return err
	}
	var req struct {
		Pairing         int64 `json:"pairing"`
		GamesFor        int   `json:"gamesFor"`
		GamesAgainst    int   `json:"gamesAgainst"`
		IntentionalDraw bool  `json:"intentionalDraw"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	var pairing *store.TPairing
	for _, rd := range st.Rounds {
		for i := range rd.Pairings {
			p := &rd.Pairings[i]
			if p.ID == req.Pairing && (p.A == part.ID || (p.B != nil && *p.B == part.ID)) {
				pairing = p
			}
		}
	}
	if pairing == nil {
		return NotFound("Diese Begegnung gibt es für dein Team nicht.")
	}
	isA := pairing.A == part.ID
	rep := store.TReport{GamesA: req.GamesFor, GamesB: req.GamesAgainst}
	if !isA {
		rep.GamesA, rep.GamesB = req.GamesAgainst, req.GamesFor
	}
	if req.IntentionalDraw {
		rep = store.TReport{IntentionalDraw: true}
	}
	if _, err := a.store.ReportResult(r.Context(), pairing.ID, isA, rep, &accountFrom(r).ID, a.now()); err != nil {
		if errors.Is(err, store.ErrBadResult) {
			return BadRequest(fmt.Sprintf("Ein Match hat höchstens %d Spiele; 0:0 gibt es nur als abgesprochenes Unentschieden.", store.GamesPerMatch)).On("gamesFor")
		}
		return qualiError(err)
	}
	return a.writeManagerQuali(w, r)
}
