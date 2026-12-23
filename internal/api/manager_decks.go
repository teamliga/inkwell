package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"inkwell/internal/decks"
	"inkwell/internal/draft"
	"inkwell/internal/league"
	"inkwell/internal/roster"
	"inkwell/internal/store"
)

// A team's decks for its matches (Regelwerk §2.3, §3.2): three slots per
// match, due at the judge 60 minutes before the start; the opponent sees only
// the inks from 30 minutes before, and the full lists once the result is
// published. A dach2027 duel has four slots, for players eligible for the
// match, and its matchday's pinned set narrows the format.

// The deck routes also let in an active deputy with the lineup right
// (deckTeam), for the dach2027 matches of their team in the current season.
func (a *API) routeManagerDecks() {
	manager := a.teamMember
	a.mux.Handle("GET /api/manager/team/{slug}/decks", manager(a.managerDeckMatches))
	a.mux.Handle("GET /api/manager/team/{slug}/matches/{id}/decks", manager(a.managerDecks))
	a.mux.Handle("POST /api/manager/team/{slug}/matches/{id}/decks/check", manager(a.mutation(a.managerCheckDeck)))
	a.mux.Handle("POST /api/manager/team/{slug}/matches/{id}/decks/{slot}", manager(a.mutation(a.managerSaveDeck)))
	a.mux.Handle("POST /api/manager/team/{slug}/matches/{id}/decks/{slot}/delete", manager(a.mutation(a.managerDeleteDeck)))
	a.mux.Handle("GET /api/manager/team/{slug}/matches/{id}/decks/{slot}/pdf", manager(a.managerDeckPDF))
}

const (
	deckSlots     = 3
	dachDeckSlots = draft.DuelLineupSize
	maxDeckName   = 60
	editableFull  = store.DecksOpen
	editableEmpty = store.DecksEmptyOnly
	editableNone  = store.DecksLocked
)

type deckTiming struct {
	deadline, inkReveal *time.Time
	editable            string
	revealed            bool
}

// deckTimes is what a manager may do with a match's decks now. Admins may
// always change them.
func deckTimes(m store.MatchRef, now time.Time, admin bool) deckTiming {
	t := deckTiming{editable: editableFull}
	if start := scheduledTime(m); start != nil {
		deadline, reveal := start.Add(-store.DeckDeadline), start.Add(-store.DeckInkReveal)
		t.deadline, t.inkReveal = &deadline, &reveal
		t.revealed = !now.Before(reveal)
	}
	// A live or finished match shows its inks at the tables anyway.
	t.revealed = t.revealed || m.IsLive || m.HasResult
	if !admin {
		t.editable = store.DeckEditable(m.ScheduledAt, m.HasResult, m.IsLive, now)
	}
	return t
}

// deckTeam is the team in the path for its managers and admins, as
// managedTeam has it, or for an account whose deputy grant with the lineup
// right counts in the current dach2027 season; deputySeason is that season
// for such a deputy and 0 otherwise.
func (a *API) deckTeam(r *http.Request) (teamID, deputySeason int64, err error) {
	acc := accountFrom(r)
	if acc.HasRole("manager") || acc.HasRole("admin") {
		if teamID, err = a.managedTeam(r); !errors.Is(err, errTeamNotFound) {
			return teamID, 0, err
		}
	}
	seasonID, teamID, deputyOnly, err := a.dachTeamAccess(r)
	if err != nil {
		return 0, 0, err
	}
	if !deputyOnly {
		return teamID, 0, nil
	}
	if err := a.store.AuthorizeDACH(r.Context(), acc.ID, seasonID, teamID, roster.PermLineup, a.now()); err != nil {
		return 0, 0, deckError(err)
	}
	return teamID, seasonID, nil
}

// deckMatch is managedMatch for the deck routes: a deputy reaches only the
// team's dach2027 matches of the season their grant is for.
func (a *API) deckMatch(r *http.Request) (teamID int64, m store.MatchRef, err error) {
	teamID, deputySeason, err := a.deckTeam(r)
	if err != nil {
		return 0, m, err
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, m, errMatchNotFound
	}
	m, err = a.store.ManagerMatch(r.Context(), teamID, id)
	if errors.Is(err, store.ErrNoMatch) {
		return 0, m, errMatchNotFound
	}
	if err != nil {
		return 0, m, err
	}
	if deputySeason != 0 && (m.Format != league.FormatDACH2027 || m.SeasonID != deputySeason) {
		return 0, m, errMatchNotFound
	}
	return teamID, m, nil
}

func scheduledTime(m store.MatchRef) *time.Time {
	if m.ScheduledAt == nil {
		return nil
	}
	t, err := time.Parse(time.RFC3339, *m.ScheduledAt)
	if err != nil {
		return nil
	}
	return &t
}

func rfc3339(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}

type deckFormatJSON struct {
	LegalSets   []string `json:"legalSets"`
	BannedCards []string `json:"bannedCards"`
	// The set a dach2027 match plays with; cards of later sets aren't legal
	// yet. Cutoff is where it comes from ("matchday", "relegation" or
	// "finals"), CutoffDay the event's opening day it is taken on.
	// NoCutoff: the set can't be determined, so no deck is valid.
	SetNo     *int   `json:"setNo,omitempty"`
	Cutoff    string `json:"cutoff,omitempty"`
	CutoffDay string `json:"cutoffDay,omitempty"`
	NoCutoff  bool   `json:"noCutoff,omitempty"`
}

type deckPlayerJSON struct {
	ID   int64  `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type ownDeckJSON struct {
	Slot        int             `json:"slot"`
	ID          int64           `json:"id"`
	Player      deckPlayerJSON  `json:"player"`
	Name        *string         `json:"name"`
	Ink         string          `json:"ink"`
	Inks        []string        `json:"inks"`
	CardCount   int             `json:"cardCount"`
	SubmittedAt *string         `json:"submittedAt"`
	Late        bool            `json:"late"`
	Valid       bool            `json:"valid"`
	Problems    []decks.Problem `json:"problems"`
	List        string          `json:"list"`
	PdfURL      string          `json:"pdfUrl"`
	Approved    bool            `json:"approved"`
	Rejected    bool            `json:"rejected"`
	Reason      *string         `json:"reason"`
	// The player may still play the match (on the roster, and for dach2027
	// eligible for its matchday).
	Eligible bool `json:"eligible"`
}

type opponentInkJSON struct {
	Slot int      `json:"slot"`
	Ink  string   `json:"ink"`
	Inks []string `json:"inks"`
}

type opponentListJSON struct {
	Slot   int         `json:"slot"`
	DeckID int64       `json:"deckId"`
	Player teamRefJSON `json:"player"`
	Name   *string     `json:"name"`
	Ink    string      `json:"ink"`
	URL    string      `json:"url"`
	PdfURL string      `json:"pdfUrl"`
}

type opponentDecksJSON struct {
	Submitted int                `json:"submitted"`
	Decks     []opponentInkJSON  `json:"decks"`
	Lists     []opponentListJSON `json:"lists"`
}

type deckMatchRefJSON struct {
	ID          int64       `json:"id"`
	Label       string      `json:"label"`
	Stage       string      `json:"stage"`
	MatchdayNo  *int        `json:"matchdayNo"`
	ScheduledAt *string     `json:"scheduledAt"`
	HasResult   bool        `json:"hasResult"`
	Published   bool        `json:"published"`
	IsLive      bool        `json:"isLive"`
	IsA         bool        `json:"isA"`
	Opponent    teamRefJSON `json:"opponent"`
}

type managerDecksJSON struct {
	Match       deckMatchRefJSON `json:"match"`
	Format      deckFormatJSON   `json:"format"`
	Deadline    *string          `json:"deadline"`
	InkRevealAt *string          `json:"inkRevealAt"`
	Editable    string           `json:"editable"`
	Revealed    bool             `json:"revealed"`
	CanForce    bool             `json:"canForce"`
	// False for an account the team's dach2027 rights don't let change the
	// lineup.
	CanEdit  bool              `json:"canEdit"`
	Slots    int               `json:"slots"`
	Roster   []deckPlayerJSON  `json:"roster"`
	Own      []ownDeckJSON     `json:"own"`
	Opponent opponentDecksJSON `json:"opponent"`
}

func toDeckMatchRef(m store.MatchRef) deckMatchRefJSON {
	opp := m.TeamB
	if !m.IsA {
		opp = m.TeamA
	}
	return deckMatchRefJSON{
		ID: m.ID, Label: matchLabelOf(m.TeamA.Name, m.TeamB.Name, m.Stage, m.MatchdayNo), Stage: m.Stage,
		MatchdayNo: m.MatchdayNo, ScheduledAt: m.ScheduledAt, HasResult: m.HasResult, Published: m.Published,
		IsLive: m.IsLive, IsA: m.IsA, Opponent: teamRefJSON{opp.Slug, opp.Name},
	}
}

func toDeckFormat(f decks.Format) deckFormatJSON {
	return deckFormatJSON{LegalSets: f.LegalSets, BannedCards: f.BannedCards}
}

func toMatchDeckFormat(md store.MatchDecks) deckFormatJSON {
	out := toDeckFormat(md.Format)
	out.SetNo, out.Cutoff, out.CutoffDay, out.NoCutoff = md.SetNo, md.Cutoff, md.CutoffDay, md.Format.NoCutoff
	return out
}

func (m deckTiming) isLate(submittedAt *string) bool {
	if m.deadline == nil || submittedAt == nil {
		return false
	}
	t, err := time.Parse(time.RFC3339, *submittedAt)
	return err == nil && t.After(*m.deadline)
}

func (a *API) checkLists(ctx context.Context, f decks.Format, texts ...string) ([]decks.List, map[string]decks.Card, []decks.Check, error) {
	lists := make([]decks.List, len(texts))
	var keys []string
	for i, text := range texts {
		lists[i] = decks.Parse(text)
		for _, l := range lists[i].Lines {
			keys = append(keys, l.Key)
		}
	}
	cards, err := a.store.CardsByKey(ctx, keys)
	if err != nil {
		return nil, nil, nil, err
	}
	printings, err := a.store.Printings(ctx, keys)
	if err != nil {
		return nil, nil, nil, err
	}
	checks := make([]decks.Check, len(lists))
	for i, l := range lists {
		checks[i] = decks.Validate(l, cards, printings, f)
	}
	return lists, cards, checks, nil
}

func managerDeckPath(slug string, matchID int64) string {
	return "/api/manager/team/" + slug + "/matches/" + strconv.FormatInt(matchID, 10) + "/decks"
}

func publicDeckPDF(id int64) string { return "/api/public/deck/" + strconv.FormatInt(id, 10) + "/pdf" }

func (a *API) writeManagerDecks(w http.ResponseWriter, r *http.Request, teamID int64, m store.MatchRef) error {
	ctx := r.Context()
	admin := accountFrom(r).HasRole("admin")
	timing := deckTimes(m, a.now(), admin)
	opened, err := a.store.RoomOpened(ctx, m.ID)
	if err != nil {
		return err
	}
	if opened {
		timing.revealed = true
		if timing.editable == editableFull && !admin {
			timing.editable = editableEmpty
		}
	}
	md, err := a.store.MatchDecks(ctx, m.ID)
	if err != nil {
		return err
	}
	players, err := a.store.MatchDeckPlayers(ctx, m.ID, teamID, a.now())
	if err != nil {
		return err
	}
	canEdit := true
	if md.DACH {
		actor, err := a.store.DACHActor(ctx, accountFrom(r).ID, m.SeasonID, teamID, a.now())
		if err != nil {
			return err
		}
		canEdit = actor.Can(roster.PermLineup)
	}
	own, err := a.store.TeamDecks(ctx, m.ID, teamID)
	if err != nil {
		return err
	}
	team, opp := m.TeamA, m.TeamB
	if !m.IsA {
		team, opp = m.TeamB, m.TeamA
	}
	theirs, err := a.store.TeamDecks(ctx, m.ID, opp.ID)
	if err != nil {
		return err
	}
	texts := make([]string, len(own))
	for i, d := range own {
		texts[i] = d.List
	}
	lists, _, checks, err := a.checkLists(ctx, md.Format, texts...)
	if err != nil {
		return err
	}
	out := managerDecksJSON{
		Match: toDeckMatchRef(m), Format: toMatchDeckFormat(md), Deadline: rfc3339(timing.deadline),
		InkRevealAt: rfc3339(timing.inkReveal), Editable: timing.editable, Revealed: timing.revealed, CanForce: admin,
		CanEdit: canEdit, Slots: md.Slots,
		Roster: make([]deckPlayerJSON, len(players)), Own: make([]ownDeckJSON, len(own)),
		Opponent: opponentDecksJSON{Submitted: len(theirs)},
	}
	eligible := map[int64]bool{}
	for i, p := range players {
		out.Roster[i] = deckPlayerJSON{p.ID, p.Slug, p.Name}
		eligible[p.ID] = true
	}
	base := managerDeckPath(team.Slug, m.ID)
	for i, d := range own {
		out.Own[i] = ownDeckJSON{
			Slot: d.Slot, ID: d.ID, Player: deckPlayerJSON{d.Player.ID, d.Player.Slug, d.Player.Name}, Name: d.Name,
			Ink: d.Inks, Inks: league.Inks(d.Inks), CardCount: lists[i].Total(), SubmittedAt: d.SubmittedAt,
			Late: timing.isLate(d.SubmittedAt), Valid: checks[i].Valid, Problems: checks[i].Problems, List: d.List,
			PdfURL: base + "/" + strconv.Itoa(d.Slot) + "/pdf", Approved: d.Approved, Rejected: d.Rejected, Reason: d.Reason,
			Eligible: eligible[d.Player.ID],
		}
	}
	if timing.revealed {
		out.Opponent.Decks = []opponentInkJSON{}
		for _, d := range theirs {
			out.Opponent.Decks = append(out.Opponent.Decks, opponentInkJSON{d.Slot, d.Inks, league.Inks(d.Inks)})
		}
	}
	if m.Published && m.HasResult {
		public, err := a.store.PublicDecks(ctx, store.DeckFilter{Match: &m.ID})
		if err != nil {
			return err
		}
		out.Opponent.Lists = []opponentListJSON{}
		for _, d := range public {
			if d.Team.Slug != opp.Slug {
				continue
			}
			out.Opponent.Lists = append(out.Opponent.Lists, opponentListJSON{
				Slot: d.Slot, DeckID: d.ID, Player: teamRefJSON{d.Owner.Slug, d.Owner.Name}, Name: d.Name, Ink: d.Inks,
				URL: "/deck/" + strconv.FormatInt(d.ID, 10), PdfURL: publicDeckPDF(d.ID),
			})
		}
	}
	writeJSON(w, out)
	return nil
}

func (a *API) managerDecks(w http.ResponseWriter, r *http.Request) error {
	teamID, m, err := a.deckMatch(r)
	if err != nil {
		return err
	}
	return a.writeManagerDecks(w, r, teamID, m)
}

type deckMatchStatusJSON struct {
	deckMatchRefJSON
	Slots             int     `json:"slots"`
	Submitted         int     `json:"submitted"`
	OpponentSubmitted int     `json:"opponentSubmitted"`
	Deadline          *string `json:"deadline"`
	Editable          string  `json:"editable"`
}

type managerDeckMatchesJSON struct {
	Season  *managerSeasonJSON    `json:"season"`
	Slots   int                   `json:"slots"`
	Matches []deckMatchStatusJSON `json:"matches"`
}

func (a *API) managerDeckMatches(w http.ResponseWriter, r *http.Request) error {
	teamID, deputySeason, err := a.deckTeam(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	out := managerDeckMatchesJSON{Slots: deckSlots, Matches: []deckMatchStatusJSON{}}
	season, ok, err := a.store.CurrentSeason(ctx)
	if err != nil {
		return err
	}
	if !ok {
		writeJSON(w, out)
		return nil
	}
	out.Season = &managerSeasonJSON{season.ID, season.Name}
	if f, err := a.store.SeasonCompetitionFormat(ctx, season.ID); err != nil {
		return err
	} else if f == league.FormatDACH2027 {
		out.Slots = dachDeckSlots
	}
	list, err := a.store.TeamDeckMatches(ctx, teamID, season.ID)
	if err != nil {
		return err
	}
	now, admin := a.now(), accountFrom(r).HasRole("admin")
	for _, d := range list {
		if deputySeason != 0 && (d.Format != league.FormatDACH2027 || d.SeasonID != deputySeason) {
			continue
		}
		timing := deckTimes(d.MatchRef, now, admin)
		slots := deckSlots
		if d.Format == league.FormatDACH2027 {
			slots = dachDeckSlots
		}
		out.Matches = append(out.Matches, deckMatchStatusJSON{
			deckMatchRefJSON: toDeckMatchRef(d.MatchRef), Slots: slots, Submitted: d.Own, OpponentSubmitted: d.Opponent,
			Deadline: rfc3339(timing.deadline), Editable: timing.editable,
		})
	}
	writeJSON(w, out)
	return nil
}

type deckCheckJSON struct {
	Valid    bool              `json:"valid"`
	Total    int               `json:"total"`
	Ink      string            `json:"ink"`
	Inks     []string          `json:"inks"`
	Problems []decks.Problem   `json:"problems"`
	Cards    []decks.CardCheck `json:"cards"`
	// Lines that weren't counted, without the section headers. They don't make
	// the deck invalid.
	Ignored []decks.Skipped `json:"ignored"`
}

func (a *API) writeDeckCheck(w http.ResponseWriter, r *http.Request, f decks.Format, list string) error {
	lists, _, checks, err := a.checkLists(r.Context(), f, list)
	if err != nil {
		return err
	}
	c := checks[0]
	writeJSON(w, deckCheckJSON{c.Valid, c.Total, c.Ink, league.Inks(c.Ink), c.Problems, c.Cards, lists[0].Ignored()})
	return nil
}

func (a *API) managerCheckDeck(w http.ResponseWriter, r *http.Request) error {
	_, m, err := a.deckMatch(r)
	if err != nil {
		return err
	}
	var req struct {
		List string `json:"list"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	md, err := a.store.MatchDecks(r.Context(), m.ID)
	if err != nil {
		return err
	}
	return a.writeDeckCheck(w, r, md.Format, req.List)
}

func pathSlot(r *http.Request, m store.MatchRef) (int, error) {
	slots, msg := deckSlots, "Ein Team hat drei Deckplätze, 1 bis 3."
	if m.Format == league.FormatDACH2027 {
		slots, msg = dachDeckSlots, "Ein Team hat vier Deckplätze, 1 bis 4."
	}
	slot, err := strconv.Atoi(r.PathValue("slot"))
	if err != nil || slot < 1 || slot > slots {
		return 0, BadRequest(msg).On("slot")
	}
	return slot, nil
}

var (
	errDecksLocked = Conflict("Die Decks für dieses Spiel stehen fest: Es läuft, ist vorbei oder hat begonnen.")
	errInksShown   = Conflict("Die Tintenfarben sind schon aufgedeckt (30 Minuten vor Beginn, Regelwerk §3.2). Du kannst nur noch leere Plätze füllen.")
)

func deckError(err error) error {
	switch {
	case errors.Is(err, store.ErrDeckLocked):
		return errDecksLocked
	case errors.Is(err, store.ErrDeckSlotTaken):
		return errInksShown
	case errors.Is(err, store.ErrDeckPlayerTaken):
		return Conflict("Diese Person spielt in diesem Spiel schon ein anderes Deck.").On("player")
	case errors.Is(err, store.ErrDeckPlayerNotRostered):
		return BadRequest("Diese Person steht in dieser Saison nicht im Kader.").On("player")
	case errors.Is(err, store.ErrDeckPlayerIneligible) && errors.Is(err, roster.ErrNotAttested):
		return BadRequest("Für diese Person ist nicht bestätigt, dass sie mindestens 13 Jahre alt ist (Ligakonzept §2).").On("player")
	case errors.Is(err, store.ErrDeckPlayerIneligible) && errors.Is(err, roster.ErrNotYetEligible):
		return BadRequest("Diese Person ist erst ab einem späteren Spieltag spielberechtigt (§9). Ein verlegtes Spiel zählt zu seinem ursprünglichen Spieltag.").On("player")
	case errors.Is(err, store.ErrDeckPlayerIneligible):
		return BadRequest("Diese Person ist für dieses Spiel nicht spielberechtigt.").On("player")
	case errors.Is(err, store.ErrDeckSlot):
		return BadRequest("Ein Team hat vier Deckplätze, 1 bis 4.").On("slot")
	case errors.Is(err, roster.ErrForbidden):
		return Forbidden("Dafür fehlt dir die Berechtigung für die Aufstellung dieses Teams.")
	case errors.Is(err, roster.ErrPolicyUndefined):
		return Conflict("Das Ligakonzept regelt für dieses Spiel nicht, wer spielberechtigt ist. Bitte wende dich an die Ligaleitung.")
	case errors.Is(err, store.ErrNoDeck):
		return NotFound("Auf diesem Platz liegt kein Deck.")
	case errors.Is(err, store.ErrDeckSeeded):
		return Conflict("Die Auslosung im Draft-Raum hat begonnen. Ein abgelehntes Deck kann nicht mehr ersetzt werden.")
	case errors.Is(err, store.ErrDeckInUse):
		return Conflict("Dieses Deck ist schon einem Tisch zugeordnet. Ändere zuerst das Ergebnis.")
	case errors.Is(err, store.ErrNoMatch):
		return errMatchNotFound
	}
	return err
}

func (a *API) managerSaveDeck(w http.ResponseWriter, r *http.Request) error {
	teamID, m, err := a.deckMatch(r)
	if err != nil {
		return err
	}
	slot, err := pathSlot(r, m)
	if err != nil {
		return err
	}
	admin := accountFrom(r).HasRole("admin")
	timing := deckTimes(m, a.now(), admin)
	if timing.editable == editableNone {
		return errDecksLocked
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
	if err := a.store.CheckDeckPlayer(r.Context(), m.ID, teamID, *req.Player, a.now()); err != nil {
		return deckError(err)
	}
	md, err := a.store.MatchDecks(r.Context(), m.ID)
	if err != nil {
		return err
	}
	_, _, checks, err := a.checkLists(r.Context(), md.Format, req.List)
	if err != nil {
		return err
	}
	check := checks[0]
	forced := admin && req.Force && !check.Valid
	if !check.Valid && !forced {
		return &Error{Status: http.StatusBadRequest, Code: "invalid_deck", Field: "list",
			Message: "Das Deck erfüllt die Regeln nicht.", Details: check.Problems}
	}
	_, err = a.store.SaveDeck(r.Context(), store.DeckWrite{
		MatchID: m.ID, TeamID: teamID, Slot: slot, PlayerID: *req.Player, Name: name, Inks: check.Ink,
		List: strings.TrimSpace(req.List), At: a.now(), Forced: forced,
		Open: !admin,
	}, &accountFrom(r).ID)
	if err != nil {
		return deckError(err)
	}
	a.hub.Notify(m.ID)
	return a.writeManagerDecks(w, r, teamID, m)
}

func (a *API) managerDeleteDeck(w http.ResponseWriter, r *http.Request) error {
	teamID, m, err := a.deckMatch(r)
	if err != nil {
		return err
	}
	slot, err := pathSlot(r, m)
	if err != nil {
		return err
	}
	admin := accountFrom(r).HasRole("admin")
	switch deckTimes(m, a.now(), admin).editable {
	case editableNone:
		return errDecksLocked
	case editableEmpty:
		return errInksShown
	}
	if err := a.store.DeleteDeck(r.Context(), m.ID, teamID, slot, !admin, a.now(), &accountFrom(r).ID); err != nil {
		return deckError(err)
	}
	a.hub.Notify(m.ID)
	return a.writeManagerDecks(w, r, teamID, m)
}

func (a *API) managerDeckPDF(w http.ResponseWriter, r *http.Request) error {
	teamID, m, err := a.deckMatch(r)
	if err != nil {
		return err
	}
	slot, err := pathSlot(r, m)
	if err != nil {
		return err
	}
	own, err := a.store.TeamDecks(r.Context(), m.ID, teamID)
	if err != nil {
		return err
	}
	team := m.TeamA
	if !m.IsA {
		team = m.TeamB
	}
	for _, d := range own {
		if d.Slot != slot {
			continue
		}
		pdf, err := a.deckPDFBytes(r.Context(), d.List, deckPDFDoc{
			name: d.Name, player: d.Player.Name, team: team.Name, inks: d.Inks,
			match: matchLabelOf(m.TeamA.Name, m.TeamB.Name, m.Stage, m.MatchdayNo),
		})
		if err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-store")
		writePDF(w, "deck-"+team.Slug+"-"+strconv.Itoa(slot)+".pdf", pdf)
		return nil
	}
	return deckError(store.ErrNoDeck)
}
