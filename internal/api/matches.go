package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the image has no zoneinfo

	"inkwell/internal/decks"
	"inkwell/internal/league"
	"inkwell/internal/store"
)

var berlin = mustLoadLocation("Europe/Berlin")

func mustLoadLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// localMatchDate is the original's matchDate: German local time without a zone,
// e.g. "2026-11-04T19:30". Unparseable values pass through unchanged.
func localMatchDate(scheduledAt *string) *string {
	if scheduledAt == nil {
		return nil
	}
	t, err := time.Parse(time.RFC3339, *scheduledAt)
	if err != nil {
		return scheduledAt
	}
	s := t.In(berlin).Format("2006-01-02T15:04")
	return &s
}

var stageLabels = map[string]string{
	"semi1":                "Halbfinale 1",
	"semi2":                "Halbfinale 2",
	"final":                "Finale",
	"third":                "Spiel um Platz 3",
	"div1_relegation":      "Relegation",
	"qualifier_relegation": "Quali-Relegation",
}

func isPlayoff(stage string) bool {
	return stage == "semi1" || stage == "semi2" || stage == "final" || stage == "third"
}

func stageLabel(stage string) *string {
	if l, ok := stageLabels[stage]; ok {
		return &l
	}
	return nil
}

// spieltag is the matchday number, or the stage for knockout matches, as on the original.
func spieltag(m store.MatchSummary) string { return spieltagOf(m.Stage, m.MatchdayNo) }

func spieltagOf(stage string, matchdayNo *int) string {
	if l := stageLabel(stage); l != nil {
		return *l
	}
	if matchdayNo != nil {
		return strconv.Itoa(*matchdayNo)
	}
	return ""
}

// matchLabelOf is the original's "Team A vs Team B · Spieltag 5".
func matchLabelOf(teamA, teamB, stage string, matchdayNo *int) string {
	label := teamA + " vs " + teamB
	if l := stageLabel(stage); l != nil {
		label += " · " + *l
	} else if matchdayNo != nil {
		label += " · Spieltag " + strconv.Itoa(*matchdayNo)
	}
	return label
}

// status is ours: "scheduled", "live", "review" (played, not yet confirmed by both
// teams), "pending" (result entered, not yet published) or "finished".
func status(m store.MatchSummary) string {
	switch {
	case m.IsLive:
		return "live"
	case m.InReview:
		return "review"
	case m.Final():
		return "finished"
	case m.HasResult:
		return "pending"
	}
	return "scheduled"
}

// The original's fields first, then ours. division is the bare number as a string,
// as in the original's league matches.
type matchListItem struct {
	ID         int64   `json:"id"`
	TeamA      string  `json:"teamA"`
	TeamB      string  `json:"teamB"`
	Division   string  `json:"division"`
	LogoA      *string `json:"logoA"`
	LogoB      *string `json:"logoB"`
	MatchDate  *string `json:"matchDate"`
	Published  bool    `json:"published"`
	Spieltag   string  `json:"spieltag"`
	IsPlayoff  bool    `json:"isPlayoff"`
	StageLabel *string `json:"stageLabel"`
	StreamURL  *string `json:"streamUrl"`
	IsLive     bool    `json:"isLive"`
	Featured   bool    `json:"featured"`
	WinsA      int     `json:"winsA"`
	WinsB      int     `json:"winsB"`
	HasResult  bool    `json:"hasResult"`
	Season     int64   `json:"season"`

	SlugA       string  `json:"slugA"`
	SlugB       string  `json:"slugB"`
	DivisionNo  int     `json:"divisionNo"`
	Stage       string  `json:"stage"`
	MatchdayID  *int64  `json:"matchdayId"`
	Status      string  `json:"status"`
	ScheduledAt *string `json:"scheduledAt"`
	VodURL      *string `json:"vodUrl"`
	Deciders    int     `json:"deciders"`
	Overtime    int     `json:"overtime"`
	// "A", "B" or "D"; null while there is no result, or none that names a winner.
	Winner *string `json:"winner"`
	// How a dach2027 duel was decided (matchDachResult); its winsA and winsB
	// are tables won.
	DecidedBy store.DachDecision `json:"decidedBy,omitempty"`
	// A match of a dach2027 season, whose divisions are called Liga 1 and Liga 2.
	DACH bool `json:"dach2027"`
}

func matchWinner(m store.MatchSummary) *string {
	if m.Drawn() {
		d := "D"
		return &d
	}
	return upperSide(m.Winner())
}

// resultFor is the result from one side's view ("a" or "b"); nil like matchWinner.
func resultFor(m store.MatchSummary, side string) *string {
	res := string(league.Loss)
	switch {
	case m.Drawn():
		res = string(league.Draw)
	case m.Winner() == "":
		return nil
	case m.Winner() == side:
		res = string(league.Win)
	}
	return &res
}

func newMatchListItem(m store.MatchSummary) matchListItem {
	return matchListItem{
		ID: m.ID, TeamA: m.TeamA.Name, TeamB: m.TeamB.Name, Division: strconv.Itoa(m.Division),
		LogoA: logoSlug(m.TeamA), LogoB: logoSlug(m.TeamB), MatchDate: localMatchDate(m.ScheduledAt),
		Published: m.Published, Spieltag: spieltag(m), IsPlayoff: isPlayoff(m.Stage), StageLabel: stageLabel(m.Stage),
		StreamURL: m.StreamURL, IsLive: m.IsLive, Featured: m.Featured, WinsA: m.GamesA, WinsB: m.GamesB,
		HasResult: m.Final(), Season: m.SeasonID,
		SlugA: m.TeamA.Slug, SlugB: m.TeamB.Slug, DivisionNo: m.Division, Stage: m.Stage, MatchdayID: m.MatchdayID,
		Status: status(m), ScheduledAt: m.ScheduledAt, VodURL: m.VodURL, Deciders: m.Deciders, Overtime: m.Overtime,
		Winner: matchWinner(m), DecidedBy: m.DecidedBy, DACH: m.IsDuel,
	}
}

type matchesResponse struct {
	Matches     []matchListItem `json:"matches"`
	GeneratedAt int64           `json:"generatedAt"`

	Season        *int64           `json:"season"`
	CurrentSeason *int64           `json:"currentSeason"`
	SeasonOptions []store.Season   `json:"seasonOptions"`
	Matchdays     []store.Matchday `json:"matchdays"`
}

// matches lists every season's matches like the original, or one season's with
// ?season= (an id or "current").
func (a *API) matches(w http.ResponseWriter, r *http.Request) error {
	sc, err := a.seasons(r)
	if err != nil {
		return err
	}
	var filter *int64
	if r.URL.Query().Get("season") != "" {
		if sc.selected == nil {
			writeJSON(w, matchesResponse{Matches: []matchListItem{}, SeasonOptions: sc.all,
				Matchdays: []store.Matchday{}, GeneratedAt: time.Now().UnixMilli()})
			return nil
		}
		filter = &sc.selected.ID
	}
	ctx := r.Context()
	list, err := a.store.Matches(ctx, filter)
	if err != nil {
		return err
	}
	matchdays, err := a.store.Matchdays(ctx, filter)
	if err != nil {
		return err
	}
	resp := matchesResponse{
		Matches:       make([]matchListItem, 0, len(list)),
		GeneratedAt:   time.Now().UnixMilli(),
		Season:        filter,
		CurrentSeason: seasonID(sc.current),
		SeasonOptions: sc.all,
		Matchdays:     matchdays,
	}
	for _, m := range list {
		resp.Matches = append(resp.Matches, newMatchListItem(m))
	}
	writeJSON(w, resp)
	return nil
}

type matchTeam struct {
	Name     string  `json:"name"`
	Slug     string  `json:"slug"`
	LogoSlug *string `json:"logoSlug"`
}

type tableSide struct {
	Player     *string `json:"player"`
	PlayerSlug *string `json:"playerSlug"`
	// Always null: match pages show no photos.
	ImageURL *string `json:"imageUrl"`
	Ink      *string `json:"ink"`
	InkLabel *string `json:"inkLabel"`
	Wins     int     `json:"wins"`

	Nickname *string  `json:"nickname"`
	Inks     []string `json:"inks"`
}

type tableGame struct {
	GameNumber int    `json:"gameNumber"`
	Winner     string `json:"winner"` // "A", "B" or "D" (drawn in overtime)
	Overtime   bool   `json:"overtime"`

	OnPlay  *string `json:"onPlay"` // "A", "B" or null if not recorded
	Awarded bool    `json:"awarded"`
}

type matchTable struct {
	Tisch     int         `json:"tisch"`
	IsDecider bool        `json:"isDecider"`
	A         tableSide   `json:"a"`
	B         tableSide   `json:"b"`
	Games     []tableGame `json:"games"`
	HasResult bool        `json:"hasResult"`

	// dach2027 only: "A", "B" or "D" for a Bo3 level when its time ran out,
	// and the side that conceded or forfeited the table.
	Outcome string  `json:"outcome,omitempty"`
	Forfeit *string `json:"forfeit,omitempty"`
}

// The original also has imageUrl, the deck as an image.
type matchDeck struct {
	SlotIndex  int      `json:"slotIndex"`
	PlayerName *string  `json:"playerName"`
	DeckName   *string  `json:"deckName"`
	Inks       []string `json:"inks"`
	CardCount  int      `json:"cardCount"`
	PdfURL     string   `json:"pdfUrl"`

	DeckID     int64  `json:"deckId"`
	PlayerSlug string `json:"playerSlug"`
}

type matchDetailResponse struct {
	Mode          string                 `json:"mode"`
	ID            int64                  `json:"id"`
	TeamA         matchTeam              `json:"teamA"`
	TeamB         matchTeam              `json:"teamB"`
	Division      string                 `json:"division"`
	DivisionLabel string                 `json:"divisionLabel"`
	Spieltag      string                 `json:"spieltag"`
	MatchDate     *string                `json:"matchDate"`
	IsPlayoff     bool                   `json:"isPlayoff"`
	ScoreA        *int                   `json:"scoreA"`
	ScoreB        *int                   `json:"scoreB"`
	Tables        []matchTable           `json:"tables"`
	StreamURL     *string                `json:"streamUrl"`
	IsLive        bool                   `json:"isLive"`
	Decks         map[string][]matchDeck `json:"decks"`
	GeneratedAt   int64                  `json:"generatedAt"`

	Status      string          `json:"status"`
	Stage       string          `json:"stage"`
	StageLabel  *string         `json:"stageLabel"`
	Season      int64           `json:"season"`
	SeasonName  string          `json:"seasonName"`
	DivisionNo  int             `json:"divisionNo"`
	Matchday    *store.Matchday `json:"matchday"`
	ScheduledAt *string         `json:"scheduledAt"`
	VodURL      *string         `json:"vodUrl"`
	Featured    bool            `json:"featured"`
	// "A", "B", "D" for a draw, or null until the result is published.
	Winner   *string `json:"winner"`
	Awarded  bool    `json:"awarded"`
	Deciders int     `json:"deciders"`
	// "dach2027" for a duel, whose room is /api/duel/{id}; "" for legacy.
	Format string `json:"format,omitempty"`
	// A duel's current published result, null before publication, while
	// reopened and for legacy matches.
	Dach *matchDachResult `json:"dach,omitempty"`
}

func newMatchTeam(t league.Team) matchTeam {
	return matchTeam{Name: t.Name, Slug: t.Slug, LogoSlug: logoSlug(t)}
}

func newTableSide(p *store.Player, ink *string, wins int) tableSide {
	s := tableSide{Ink: ink, Wins: wins, Inks: []string{}}
	if p != nil {
		s.Player, s.PlayerSlug, s.Nickname = &p.Name, &p.Slug, p.Nickname
	}
	if ink != nil {
		label := league.InkLabel(*ink)
		s.InkLabel, s.Inks = &label, league.Inks(*ink)
	}
	return s
}

// A table is done after two games, a decider after one, and any table once the
// match's result is in (overtime can end a table after one game).
func tableDone(t store.Table, matchDone bool) bool {
	if t.IsDecider() {
		return len(t.Games) > 0
	}
	return matchDone || len(t.Games) >= 2
}

func newMatchTable(t store.Table, matchDone bool) matchTable {
	mt := matchTable{Tisch: t.No, IsDecider: t.IsDecider(), Games: []tableGame{}, HasResult: tableDone(t, matchDone)}
	winsA, winsB := 0, 0
	for _, g := range t.Games {
		tg := tableGame{GameNumber: g.No, Overtime: g.Overtime, Awarded: g.Awarded}
		if g.AOnPlay != nil {
			side := "B"
			if *g.AOnPlay {
				side = "A"
			}
			tg.OnPlay = &side
		}
		switch g.Winner {
		case "a":
			tg.Winner = "A"
			winsA++
		case "b":
			tg.Winner = "B"
			winsB++
		default:
			tg.Winner = "D"
		}
		mt.Games = append(mt.Games, tg)
	}
	mt.A = newTableSide(t.PlayerA, t.InkA, winsA)
	mt.B = newTableSide(t.PlayerB, t.InkB, winsB)
	return mt
}

func newMatchDeck(d store.Deck) matchDeck {
	return matchDeck{SlotIndex: d.Slot, PlayerName: &d.Owner.Name, DeckName: d.Name, Inks: league.Inks(d.Inks),
		CardCount: decks.Parse(d.List).Total(), PdfURL: publicDeckPDF(d.ID), DeckID: d.ID, PlayerSlug: d.Owner.Slug}
}

// newMatchDetail shows decks, which store.PublicDecks only lists once the match is over.
func newMatchDetail(m *store.MatchDetail, matchDecks []store.Deck) matchDetailResponse {
	resp := matchDetailResponse{
		Mode: "preview", ID: m.ID, TeamA: newMatchTeam(m.TeamA), TeamB: newMatchTeam(m.TeamB),
		Division: strconv.Itoa(m.Division), DivisionLabel: m.DivisionName(), Spieltag: spieltag(m.MatchSummary),
		MatchDate: localMatchDate(m.ScheduledAt), IsPlayoff: isPlayoff(m.Stage), Tables: []matchTable{},
		StreamURL: m.StreamURL, IsLive: m.IsLive, Decks: map[string][]matchDeck{"a": {}, "b": {}},
		GeneratedAt: time.Now().UnixMilli(),
		Status:      status(m.MatchSummary), Stage: m.Stage, StageLabel: stageLabel(m.Stage), Season: m.SeasonID,
		SeasonName: m.SeasonName, DivisionNo: m.Division, Matchday: m.Matchday, ScheduledAt: m.ScheduledAt,
		VodURL: m.VodURL, Featured: m.Featured, Awarded: m.Awarded && m.Published, Deciders: m.Deciders,
		Format: m.Format,
	}
	switch {
	case m.IsLive:
		resp.Mode = "live"
	case m.Final():
		resp.Mode = "recap"
	}
	if m.Published {
		resp.ScoreA, resp.ScoreB = &m.GamesA, &m.GamesB
	}
	if m.Final() {
		resp.Winner = matchWinner(m.MatchSummary)
	}
	for _, t := range m.Tables {
		resp.Tables = append(resp.Tables, newMatchTable(t, m.Final()))
	}
	if m.Format == string(league.FormatDACH2027) {
		applyDach(&resp, m, league.DefaultDACH2027Policy())
	}
	for _, d := range matchDecks {
		side := "b"
		if d.Home {
			side = "a"
		}
		resp.Decks[side] = append(resp.Decks[side], newMatchDeck(d))
	}
	return resp
}

func (a *API) match(w http.ResponseWriter, r *http.Request) error {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return BadRequest("Die Match-ID muss eine positive Zahl sein")
	}
	m, err := a.store.Match(r.Context(), id)
	if err != nil {
		return err
	}
	if m == nil {
		return NotFound("Dieses Match gibt es nicht")
	}
	matchDecks, err := a.store.PublicDecks(r.Context(), store.DeckFilter{Match: &id})
	if err != nil {
		return err
	}
	writeJSON(w, newMatchDetail(m, matchDecks))
	return nil
}

// MatchTitle is a match's page title and description for the SPA's head, or ok
// false if there is no such match.
func (a *API) MatchTitle(r *http.Request, id int64) (title, description string, ok bool, err error) {
	m, err := a.store.Match(r.Context(), id)
	if err != nil || m == nil {
		return "", "", false, err
	}
	title = m.TeamA.Name + " – " + m.TeamB.Name
	parts := []string{m.SeasonName}
	if l := stageLabel(m.Stage); l != nil {
		parts = append(parts, *l)
	} else if m.MatchdayNo != nil {
		parts = append(parts, "Spieltag "+strconv.Itoa(*m.MatchdayNo))
	}
	parts = append(parts, m.DivisionName())
	if m.Format == string(league.FormatDACH2027) {
		resp := matchDetailResponse{}
		applyDach(&resp, m, league.DefaultDACH2027Policy())
		if resp.ScoreA != nil {
			end := "Endstand " + strconv.Itoa(*resp.ScoreA) + ":" + strconv.Itoa(*resp.ScoreB)
			if note := m.DecisionNote(); note != "" {
				end += " (" + note + ")"
			}
			parts = append(parts, end)
		}
	} else if m.Final() {
		parts = append(parts, "Endstand "+strconv.Itoa(m.GamesA)+":"+strconv.Itoa(m.GamesB))
	}
	return title, strings.Join(parts, ", ") + ".", true, nil
}
