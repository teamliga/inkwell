package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"inkwell/internal/draft"
	"inkwell/internal/league"
	"inkwell/internal/store"
)

// Caster briefings (Phase 5): what a commentator needs about a match, read
// only. The match's streamer (or an admin) sees it and makes /caster#token
// links for co-casters without an account.

func (a *API) routeCasters() {
	streamer := func(h handlerFunc) http.Handler { return a.authed("streamer", h) }
	match := "/api/streamer/matches/{id}"
	a.mux.Handle("GET "+match+"/briefing", streamer(a.streamerBriefing))
	a.mux.Handle("GET "+match+"/caster-links", streamer(a.casterLinks))
	a.mux.Handle("POST "+match+"/caster-links", streamer(a.mutation(a.createCasterLink)))
	a.mux.Handle("POST "+match+"/caster-links/{link}/delete", streamer(a.mutation(a.deleteCasterLink)))
	a.mux.Handle("POST /api/caster", a.mutation(a.casterBriefing))
}

var (
	errNotYourStream = NotFound("Du streamst dieses Match nicht.")
	errNoCasterLink  = NotFound("Dieser Link gilt nicht (mehr).")
)

const maxCasterLabel = 100

// streamedMatch is the match in the path if the caller may act for its
// stream: the account of the match's streamer, or an admin.
func (a *API) streamedMatch(r *http.Request) (int64, error) {
	id, err := pathID(r, "id", errMatchNotFound.Message)
	if err != nil {
		return 0, err
	}
	acc := accountFrom(r)
	st, err := a.store.StreamAccess(r.Context(), id)
	streamed := err == nil
	switch {
	case err != nil && !errors.Is(err, store.ErrNoStream):
		return 0, err
	case streamed && st.StreamedBy(acc.ID):
		return id, nil
	case !acc.HasRole("admin"):
		return 0, errNotYourStream
	case streamed:
		return id, nil
	}
	m, err := a.store.Match(r.Context(), id)
	if err != nil {
		return 0, err
	}
	if m == nil {
		return 0, errMatchNotFound
	}
	return id, nil
}

type casterLinkJSON struct {
	ID        int64   `json:"id"`
	Label     *string `json:"label"`
	CreatedAt string  `json:"createdAt"`
	ExpiresAt string  `json:"expiresAt"`
}

func toCasterLink(l store.CasterLink) casterLinkJSON {
	return casterLinkJSON{l.ID, l.Label, l.CreatedAt, l.ExpiresAt}
}

func (a *API) writeCasterLinks(w http.ResponseWriter, r *http.Request, matchID int64) error {
	links, err := a.store.CasterLinks(r.Context(), matchID, a.now())
	if err != nil {
		return err
	}
	out := make([]casterLinkJSON, len(links))
	for i, l := range links {
		out[i] = toCasterLink(l)
	}
	writeJSON(w, out)
	return nil
}

func (a *API) casterLinks(w http.ResponseWriter, r *http.Request) error {
	id, err := a.streamedMatch(r)
	if err != nil {
		return err
	}
	return a.writeCasterLinks(w, r, id)
}

func (a *API) createCasterLink(w http.ResponseWriter, r *http.Request) error {
	id, err := a.streamedMatch(r)
	if err != nil {
		return err
	}
	var req struct {
		Label *string `json:"label"`
	}
	if err := decodeOptional(r, &req); err != nil {
		return err
	}
	var label *string
	if req.Label != nil {
		if l := strings.TrimSpace(*req.Label); l != "" {
			label = &l
		}
	}
	if label != nil && utf8.RuneCountInString(*label) > maxCasterLabel {
		return BadRequest("Die Bezeichnung ist höchstens " + strconv.Itoa(maxCasterLabel) + " Zeichen lang.").On("label")
	}
	acc := accountFrom(r)
	link, token, err := a.store.CreateCasterLink(r.Context(), id, label, &acc.ID, a.now())
	if errors.Is(err, store.ErrMatchOver) {
		return Conflict("Dieses Match ist vorbei. Ein neuer Link würde nicht mehr gelten.")
	}
	if err != nil {
		return err
	}
	writeJSON(w, struct {
		Link casterLinkJSON `json:"link"`
		URL  string         `json:"url"`
	}{toCasterLink(link), a.publicURL + "/caster#" + token})
	return nil
}

func (a *API) deleteCasterLink(w http.ResponseWriter, r *http.Request) error {
	id, err := a.streamedMatch(r)
	if err != nil {
		return err
	}
	linkID, err := pathID(r, "link", "Link nicht gefunden.")
	if err != nil {
		return err
	}
	acc := accountFrom(r)
	if err := a.store.DeleteCasterLink(r.Context(), id, linkID, &acc.ID); errors.Is(err, store.ErrNoCasterLink) {
		return NotFound("Link nicht gefunden.")
	} else if err != nil {
		return err
	}
	return a.writeCasterLinks(w, r, id)
}

// casterBriefing is POST /api/caster: the token is in the body, so it stays
// out of access logs.
func (a *API) casterBriefing(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Token string `json:"token"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	id, err := a.store.CasterMatch(r.Context(), req.Token, a.now())
	if errors.Is(err, store.ErrNoCasterLink) {
		return errNoCasterLink
	}
	if err != nil {
		return err
	}
	b, err := a.briefing(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, b)
	return nil
}

func (a *API) streamerBriefing(w http.ResponseWriter, r *http.Request) error {
	id, err := a.streamedMatch(r)
	if err != nil {
		return err
	}
	b, err := a.briefing(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, b)
	return nil
}

type briefingMatchJSON struct {
	ID          int64   `json:"id"`
	Stage       string  `json:"stage"`
	Matchday    *string `json:"matchday"`
	Division    *int    `json:"division"`
	ScheduledAt *string `json:"scheduledAt"`
	StreamURL   *string `json:"streamUrl"`
	Phase       string  `json:"phase"`
	// A match of a dach2027 season, whose divisions are called Liga 1 and Liga 2.
	DACH bool `json:"dach2027"`
}

type briefingPlayerJSON struct {
	Slug  string `json:"slug"`
	Name  string `json:"name"`
	Role  string `json:"role"`
	Elo   *int   `json:"elo"`
	Games int    `json:"games"`
	Wins  int    `json:"wins"`
}

type briefingInkJSON struct {
	Combo string `json:"combo"`
	Games int    `json:"games"`
}

type briefingResultJSON struct {
	MatchID      int64       `json:"matchId"`
	Date         *string     `json:"date"`
	Opponent     teamRefJSON `json:"opponent"`
	ScoreFor     int         `json:"scoreFor"`
	ScoreAgainst int         `json:"scoreAgainst"`
	// "W", "D" or "L"; null for a relegation duel awaiting its ruling.
	Result    *string            `json:"result"`
	DecidedBy store.DachDecision `json:"decidedBy,omitempty"`
}

type briefingTeamJSON struct {
	Side        string               `json:"side"`
	Slug        string               `json:"slug"`
	Name        string               `json:"name"`
	LogoURL     *string              `json:"logoUrl"`
	Division    *int                 `json:"division"`
	Rank        *int                 `json:"rank"`
	Points      *int                 `json:"points"`
	Form        []league.Result      `json:"form"`
	Roster      []briefingPlayerJSON `json:"roster"`
	Inks        []briefingInkJSON    `json:"inks"`
	LastMatches []briefingResultJSON `json:"lastMatches"`
}

type headToHeadJSON struct {
	MatchID int64   `json:"matchId"`
	Date    *string `json:"date"`
	Season  string  `json:"season"`
	ScoreA  int     `json:"scoreA"`
	ScoreB  int     `json:"scoreB"`
	// From team A's view, as in briefingResultJSON.
	Result    *string            `json:"result"`
	DecidedBy store.DachDecision `json:"decidedBy,omitempty"`
}

// briefingDeckJSON: Table is nil before the decks are seated.
type briefingDeckJSON struct {
	Side    string       `json:"side"`
	Table   *int         `json:"table"`
	Player  *teamRefJSON `json:"player"`
	Inks    []string     `json:"inks"`
	DeckURL *string      `json:"deckUrl"`
}

type briefingStreamerJSON struct {
	Name string `json:"name"`
}

type briefingJSON struct {
	Match      briefingMatchJSON     `json:"match"`
	Teams      []briefingTeamJSON    `json:"teams"`
	HeadToHead []headToHeadJSON      `json:"headToHead"`
	Decks      []briefingDeckJSON    `json:"decks"`
	Streamer   *briefingStreamerJSON `json:"streamer"`
	CoStreamer *string               `json:"coStreamer"`
}

const briefingRecent = 5

func (a *API) briefing(ctx context.Context, id int64) (briefingJSON, error) {
	m, err := a.store.Match(ctx, id)
	if err != nil {
		return briefingJSON{}, err
	}
	if m == nil {
		return briefingJSON{}, errMatchNotFound
	}
	rm, err := a.store.Room(ctx, id)
	if err != nil {
		return briefingJSON{}, err
	}
	now := a.now()
	phase, decks := "", []briefingDeckJSON{}
	// A duel's lineups follow its own reveal (/api/duel); the legacy deck
	// briefing would show them before it.
	if rm.Match.Format == "" {
		st, err := draft.Replay(rm, now)
		if err != nil {
			return briefingJSON{}, err
		}
		phase, decks = st.Phase, briefingDecks(rm, st, m, now)
	}
	out := briefingJSON{
		Match: briefingMatchJSON{ID: m.ID, Stage: m.Stage, Division: &m.Division, ScheduledAt: m.ScheduledAt,
			StreamURL: m.StreamURL, Phase: phase, DACH: m.IsDuel},
		Teams: []briefingTeamJSON{}, HeadToHead: []headToHeadJSON{},
		Decks: decks,
	}
	if m.MatchdayNo != nil {
		md := "Spieltag " + strconv.Itoa(*m.MatchdayNo)
		out.Match.Matchday = &md
	}
	stream, err := a.store.StreamAccess(ctx, id)
	switch {
	case err == nil:
		out.Streamer, out.CoStreamer = &briefingStreamerJSON{stream.StreamerName}, stream.CoStreamer
	case !errors.Is(err, store.ErrNoStream):
		return out, err
	}

	teamA, teamB, err := a.store.BriefingTeams(ctx, id)
	if err != nil {
		return out, err
	}
	standings, err := a.store.Standings(ctx, m.SeasonID)
	if err != nil {
		return out, err
	}
	rows := map[string]league.StandingRow{}
	for _, d := range standings {
		for _, r := range d.Rows {
			rows[r.Team.Slug] = r
		}
	}
	_, divisions, err := a.eloDivisions(ctx, m.SeasonID)
	if err != nil {
		return out, err
	}
	ratings := map[string]eloPlayer{}
	for _, d := range divisions {
		for _, p := range d.Players {
			ratings[p.Slug] = p
		}
	}
	for _, side := range []struct {
		name string
		team store.BriefingTeam
	}{{draft.SideA, teamA}, {draft.SideB, teamB}} {
		t, history, err := a.briefingTeam(ctx, side.name, side.team, m, rows, ratings)
		if err != nil {
			return out, err
		}
		out.Teams = append(out.Teams, t)
		if side.name == draft.SideA {
			if out.HeadToHead, err = a.headToHead(ctx, history, m, teamB.Slug); err != nil {
				return out, err
			}
		}
	}
	return out, nil
}

func (a *API) briefingTeam(ctx context.Context, side string, t store.BriefingTeam, m *store.MatchDetail,
	rows map[string]league.StandingRow, ratings map[string]eloPlayer) (briefingTeamJSON, []store.MatchSummary, error) {
	out := briefingTeamJSON{Side: side, Slug: t.Slug, Name: t.Name, LogoURL: teamLogoURL(t.Slug, t.LogoPath), Division: t.Division,
		Form: []league.Result{}, Roster: []briefingPlayerJSON{}, Inks: []briefingInkJSON{}, LastMatches: []briefingResultJSON{}}
	if r, ok := rows[t.Slug]; ok {
		out.Rank, out.Points, out.Form = &r.Rank, &r.Points, r.Form
	}
	for _, p := range t.Roster {
		bp := briefingPlayerJSON{Slug: p.Slug, Name: p.Name, Role: p.Role}
		if r, ok := ratings[p.Slug]; ok {
			bp.Elo, bp.Games, bp.Wins = &r.Elo, r.Games, r.Wins
		}
		out.Roster = append(out.Roster, bp)
	}
	apps, err := a.store.Appearances(ctx, store.AppearanceFilter{Team: &t.Slug, Season: &m.SeasonID})
	if err != nil {
		return out, nil, err
	}
	for _, s := range inkStats(apps) {
		out.Inks = append(out.Inks, briefingInkJSON{s.Combo, s.Games})
	}
	history, err := a.store.TeamMatches(ctx, t.Slug)
	if err != nil {
		return out, nil, err
	}
	for _, h := range slices.Backward(history) {
		if len(out.LastMatches) == briefingRecent {
			break
		}
		if !h.Final() || h.ID == m.ID {
			continue
		}
		r := briefingResultJSON{MatchID: h.ID, Date: h.ScheduledAt, Opponent: teamRefJSON{h.TeamB.Slug, h.TeamB.Name},
			ScoreFor: h.GamesA, ScoreAgainst: h.GamesB, Result: resultFor(h, "a"), DecidedBy: h.DecidedBy}
		if h.TeamB.Slug == t.Slug {
			r.Opponent, r.ScoreFor, r.ScoreAgainst = teamRefJSON{h.TeamA.Slug, h.TeamA.Name}, h.GamesB, h.GamesA
			r.Result = resultFor(h, "b")
		}
		out.LastMatches = append(out.LastMatches, r)
	}
	return out, history, nil
}

// headToHead is every finished match of team A's history against
// opponent, newest first, scored from team A's view.
func (a *API) headToHead(ctx context.Context, history []store.MatchSummary, m *store.MatchDetail, opponent string) ([]headToHeadJSON, error) {
	seasons, err := a.store.Seasons(ctx)
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	for _, s := range seasons {
		names[s.ID] = s.Name
	}
	out := []headToHeadJSON{}
	for _, h := range slices.Backward(history) {
		if !h.Final() || h.ID == m.ID || (h.TeamA.Slug != opponent && h.TeamB.Slug != opponent) {
			continue
		}
		e := headToHeadJSON{MatchID: h.ID, Date: h.ScheduledAt, Season: names[h.SeasonID], ScoreA: h.GamesA, ScoreB: h.GamesB,
			Result: resultFor(h, "a"), DecidedBy: h.DecidedBy}
		if h.TeamA.Slug == opponent {
			e.ScoreA, e.ScoreB, e.Result = h.GamesB, h.GamesA, resultFor(h, "b")
		}
		out = append(out, e)
	}
	return out, nil
}

// briefingDecks follows the room's reveal rules: nothing before the
// preparation (S−30), then each deck's inks; players per table once seated
// (the published pairings); links to the full lists only once the result is
// published.
func briefingDecks(rm draft.Room, st draft.State, m *store.MatchDetail, now time.Time) []briefingDeckJSON {
	out := []briefingDeckJSON{}
	if len(m.Tables) > 0 {
		for _, t := range m.Tables {
			for _, side := range []struct {
				name   string
				player *store.Player
				ink    *string
				deck   *int64
			}{{draft.SideA, t.PlayerA, t.InkA, t.DeckA}, {draft.SideB, t.PlayerB, t.InkB, t.DeckB}} {
				d := briefingDeckJSON{Side: side.name, Table: &t.No}
				if side.player != nil {
					d.Player = &teamRefJSON{side.player.Slug, side.player.Name}
				}
				if side.ink != nil && *side.ink != "" {
					d.Inks = league.Inks(*side.ink)
				}
				if m.HasResult && side.deck != nil {
					u := "/deck/" + strconv.FormatInt(*side.deck, 10)
					d.DeckURL = &u
				}
				out = append(out, d)
			}
		}
		return out
	}
	start := rm.Match.ScheduledAt
	if !st.Opened && (start == nil || now.Before(start.Add(-draft.PrepBefore))) {
		return out
	}
	decks := slices.Clone(rm.Decks)
	slices.SortFunc(decks, func(x, y draft.Deck) int {
		return cmp.Or(strings.Compare(st.DeckSide(x.ID), st.DeckSide(y.ID)), x.Slot-y.Slot, cmp.Compare(x.ID, y.ID))
	})
	for _, d := range decks {
		if d.Slot > 3 {
			continue
		}
		out = append(out, briefingDeckJSON{Side: st.DeckSide(d.ID), Inks: league.Inks(d.Inks)})
	}
	return out
}
