package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"inkwell/internal/league"
)

// Result entry (/admin/ergebnisse): a match's tables and games, saved as a
// whole, and whether the match is live, finished and published. Every change
// marks the match as edited, so an import run keeps it.

type ResultGame struct {
	No       int
	Winner   string // "a", "b" or "draw"
	Overtime bool
	Awarded  bool
	// Nil: not recorded.
	AOnPlay *bool
	// Set by the draft room: who reported the game and when.
	RecordedBy *int64
	RecordedAt *string
}

type ResultTable struct {
	No               int
	PlayerA, PlayerB *int64
	InkA, InkB       *string
	DeckA, DeckB     *int64
	Games            []ResultGame
}

// Result is what an admin enters for a match. The official score, both or
// neither, overrides the games; Complete says the result is in.
type Result struct {
	Tables         []ResultTable
	ScoreA, ScoreB *int
	Complete       bool
}

type ResultTeam struct {
	ID   int64
	Slug string
	Name string
}

// ResultPlayer is a player who can sit at a table for one side. Role is the
// roster role, or "" for someone who already played this match but isn't on
// the roster (imported data).
type ResultPlayer struct {
	ID   int64
	Name string
	Role string
}

type ResultDeck struct {
	ID       int64
	Slot     int
	PlayerID int64
	Player   string
	Name     *string
	Inks     string
}

type ResultSide struct {
	ResultTeam
	Players []ResultPlayer
	Decks   []ResultDeck
}

type ResultMatch struct {
	ID          int64
	SeasonID    int64
	SeasonName  string
	Stage       string
	Matchday    *Matchday
	Division    int
	ScheduledAt *string
	A, B        ResultSide
	Published   bool
	HasResult   bool
	IsLive      bool
	InReview    bool
	Imported    bool
	ScoreA      *int
	ScoreB      *int
	Tables      []ResultTable
	// The draft room seated the tables (since its last reset), so its events
	// hold the games: the editor may only end the match with a complete
	// result, or reset it.
	RoomSeated bool
	// A semi whose division already has its final or third place match,
	// which were made from its winner.
	Followed bool
	// The competition format the match is pinned to. A dach2027 match's
	// result comes only from its duel room and ReopenDachResult.
	Format string
	// The current dach2027 revision (0 without one) and whether it is an
	// admin's correction.
	DachRevision   int
	DachCorrection bool
}

// Knockout is a match that needs a winner and may have deciders.
func (m *ResultMatch) Knockout() bool { return KnockoutStage(m.Stage) }

func KnockoutStage(stage string) bool { return stage != "regular" }

type ResultRow struct {
	ID          int64
	Stage       string
	MatchdayNo  *int
	MatchdayEnd *string
	Division    int
	TeamA       ResultTeam
	TeamB       ResultTeam
	ScheduledAt *string
	Published   bool
	HasResult   bool
	IsLive      bool
	InReview    bool
	Imported    bool
	// The official score if there is one, else games won over all tables.
	GamesA, GamesB int
	Official       bool
	DuelResult
}

var (
	ErrNoResultMatch = errors.New("no such match")
	// The legacy result editor never writes a dach2027 match: its room
	// publishes the result, an admin reopens it.
	ErrDachResultInRoom = errors.New("a dach2027 match's result is kept by its duel room")
	// Publishing needs a result or a live match.
	ErrPublishWithoutResult = errors.New("nothing to publish")
	ErrLiveWithResult       = errors.New("a match with a result can't be live")
	// A published match that isn't live keeps a complete result.
	ErrPublishedIncomplete = errors.New("a published result must stay complete")
	// The draft room's events hold the games (ResultMatch.RoomSeated): an
	// incomplete result from the editor would be overwritten by the room's
	// next report.
	ErrRoomHoldsGames = errors.New("the draft room holds this match's games")
	// The semi's final and third place match exist (ResultMatch.Followed), so
	// its winner can't change.
	ErrSemiFollowed = errors.New("the final and third place match follow this semi")
)

// The rules a result can break, named by ResultError.Rule.
const (
	RuleTableNo        = "table_no"
	RuleTableTwice     = "table_twice"
	RuleDeciderStage   = "decider_stage"
	RuleDeciderMissing = "decider_missing"
	RuleDeciderLevel   = "decider_level"
	RulePlayerRoster   = "player_roster"
	RulePlayerTwice    = "player_twice"
	RuleInk            = "ink"
	RuleDeck           = "deck"
	RuleDeckPlayer     = "deck_player"
	RuleGameNo         = "game_no"
	RuleDeciderGames   = "decider_games"
	RuleWinner         = "winner"
	RuleDraw           = "draw"
	RuleScorePair      = "score_pair"
	RuleScoreRange     = "score_range"
	RuleNoWinner       = "no_winner"
)

// ResultError says which rule a result breaks and in which request field,
// e.g. "tables.0.games.1.winner".
type ResultError struct {
	Field string
	Rule  string
}

func (e *ResultError) Error() string { return fmt.Sprintf("result: %s in %s", e.Rule, e.Field) }

const (
	MaxTables = 9
	MaxScore  = 99
)

var knownInks = []string{"amber", "amethyst", "emerald", "ruby", "sapphire", "steel"}

// NormalInk is the sorted combo id of one or two known inks, or false.
func NormalInk(s string) (string, bool) {
	parts := strings.Split(s, "_")
	slices.Sort(parts)
	if len(parts) > 2 || (len(parts) == 2 && parts[0] == parts[1]) {
		return "", false
	}
	for _, p := range parts {
		if !slices.Contains(knownInks, p) {
			return "", false
		}
	}
	return strings.Join(parts, "_"), true
}

func GamesWon(tables []ResultTable) (a, b int) {
	for _, t := range tables {
		for _, g := range t.Games {
			switch g.Winner {
			case "a":
				a++
			case "b":
				b++
			}
		}
	}
	return a, b
}

func (r Result) Score() (a, b int) {
	if r.ScoreA != nil && r.ScoreB != nil {
		return *r.ScoreA, *r.ScoreB
	}
	return GamesWon(r.Tables)
}

func (m *ResultMatch) result() Result {
	return Result{Tables: m.Tables, ScoreA: m.ScoreA, ScoreB: m.ScoreB, Complete: m.HasResult}
}

func (m *ResultMatch) Check(r Result) *ResultError {
	bad := func(rule, field string, args ...any) *ResultError {
		return &ResultError{Field: fmt.Sprintf(field, args...), Rule: rule}
	}
	allowed := func(side ResultSide, id *int64) bool {
		return id == nil || slices.ContainsFunc(side.Players, func(p ResultPlayer) bool { return p.ID == *id })
	}
	deckRule := func(side ResultSide, id, player *int64) string {
		if id == nil {
			return ""
		}
		i := slices.IndexFunc(side.Decks, func(d ResultDeck) bool { return d.ID == *id })
		switch {
		case i < 0:
			return RuleDeck
		case player != nil && side.Decks[i].PlayerID != *player:
			return RuleDeckPlayer
		}
		return ""
	}
	index := map[int]int{}
	seenA, seenB := map[int64]bool{}, map[int64]bool{}
	for i, t := range r.Tables {
		if t.No < 1 || t.No > MaxTables {
			return bad(RuleTableNo, "tables.%d.tableNo", i)
		}
		if _, dup := index[t.No]; dup {
			return bad(RuleTableTwice, "tables.%d.tableNo", i)
		}
		index[t.No] = i
		for _, p := range []struct {
			side  ResultSide
			id    *int64
			seen  map[int64]bool
			field string
		}{{m.A, t.PlayerA, seenA, "playerA"}, {m.B, t.PlayerB, seenB, "playerB"}} {
			if !allowed(p.side, p.id) {
				return bad(RulePlayerRoster, "tables.%d.%s", i, p.field)
			}
			if p.id != nil && t.No <= 3 {
				if p.seen[*p.id] {
					return bad(RulePlayerTwice, "tables.%d.%s", i, p.field)
				}
				p.seen[*p.id] = true
			}
		}
		for _, ink := range []struct {
			v     *string
			field string
		}{{t.InkA, "inkA"}, {t.InkB, "inkB"}} {
			if ink.v != nil {
				if _, ok := NormalInk(*ink.v); !ok {
					return bad(RuleInk, "tables.%d.%s", i, ink.field)
				}
			}
		}
		if rule := deckRule(m.A, t.DeckA, t.PlayerA); rule != "" {
			return bad(rule, "tables.%d.deckA", i)
		}
		if rule := deckRule(m.B, t.DeckB, t.PlayerB); rule != "" {
			return bad(rule, "tables.%d.deckB", i)
		}
		for j, g := range t.Games {
			switch {
			case g.No != j+1 || j >= 2:
				return bad(RuleGameNo, "tables.%d.games.%d.gameNo", i, j)
			case t.No > 3 && j > 0:
				return bad(RuleDeciderGames, "tables.%d.games.%d.gameNo", i, j)
			case g.Winner != "a" && g.Winner != "b" && g.Winner != "draw":
				return bad(RuleWinner, "tables.%d.games.%d.winner", i, j)
			case g.Winner == "draw" && !g.Overtime:
				return bad(RuleDraw, "tables.%d.games.%d.winner", i, j)
			}
		}
	}
	nos := make([]int, 0, len(index))
	for no := range index {
		nos = append(nos, no)
	}
	slices.Sort(nos)
	for _, no := range nos {
		if no <= 3 {
			continue
		}
		i := index[no]
		if !m.Knockout() {
			return bad(RuleDeciderStage, "tables.%d.tableNo", i)
		}
		before := make([]ResultTable, 0, no-1)
		for k := 1; k < no; k++ {
			j, ok := index[k]
			if !ok {
				return bad(RuleDeciderMissing, "tables.%d.tableNo", i)
			}
			before = append(before, r.Tables[j])
		}
		if a, b := GamesWon(before); a != b {
			return bad(RuleDeciderLevel, "tables.%d.tableNo", i)
		}
	}
	for _, s := range []struct {
		v, other *int
		field    string
	}{{r.ScoreA, r.ScoreB, "scoreB"}, {r.ScoreB, r.ScoreA, "scoreA"}} {
		if s.v != nil && s.other == nil {
			return &ResultError{Field: s.field, Rule: RuleScorePair}
		}
	}
	for _, s := range []struct {
		v     *int
		field string
	}{{r.ScoreA, "scoreA"}, {r.ScoreB, "scoreB"}} {
		if s.v != nil && (*s.v < 0 || *s.v > MaxScore) {
			return &ResultError{Field: s.field, Rule: RuleScoreRange}
		}
	}
	if a, b := r.Score(); r.Complete && m.Knockout() && a == b {
		return bad(RuleNoWinner, "complete")
	}
	return nil
}

const resultRowQuery = `
	SELECT m.id, m.stage, md.no, md.date_to, sa.division,
	       ta.id, ta.slug, ta.name, tb.id, tb.slug, tb.name,
	       m.scheduled_at, m.published, m.has_result, m.is_live, m.is_live AND m.in_review, m.source_id IS NOT NULL,
	       m.score_a IS NOT NULL,
	       COALESCE(m.score_a, (SELECT count(*) FROM games g WHERE g.match_id = m.id AND g.winner = 'a')),
	       COALESCE(m.score_b, (SELECT count(*) FROM games g WHERE g.match_id = m.id AND g.winner = 'b')), ` + duelColumns + `
	FROM matches m
	LEFT JOIN matchdays md ON md.id = m.matchday_id
	JOIN season_teams sa ON sa.season_id = m.season_id AND sa.team_id = m.team_a
	JOIN teams ta ON ta.id = m.team_a
	JOIN teams tb ON tb.id = m.team_b` + duelJoin

// ResultMatches lists a season's matches of every stage by date; undated ones come last.
func (s *Store) ResultMatches(ctx context.Context, seasonID int64) ([]ResultRow, error) {
	if _, err := seasonName(ctx, s.db, seasonID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, resultRowQuery+`
		WHERE m.season_id = ?
		ORDER BY m.scheduled_at IS NULL, m.scheduled_at, md.no, m.id`, seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ResultRow{}
	for rows.Next() {
		var m ResultRow
		err := rows.Scan(append([]any{&m.ID, &m.Stage, &m.MatchdayNo, &m.MatchdayEnd, &m.Division,
			&m.TeamA.ID, &m.TeamA.Slug, &m.TeamA.Name, &m.TeamB.ID, &m.TeamB.Slug, &m.TeamB.Name,
			&m.ScheduledAt, &m.Published, &m.HasResult, &m.IsLive, &m.InReview, &m.Imported, &m.Official, &m.GamesA, &m.GamesB}, m.scanInto()...)...)
		if err != nil {
			return nil, err
		}
		m.HasResult, m.GamesA, m.GamesB = m.score(m.HasResult, m.GamesA, m.GamesB)
		if m.IsDuel {
			m.Official = m.NoShow != ""
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) ResultMatch(ctx context.Context, id int64) (*ResultMatch, error) {
	return resultMatch(ctx, s.db, id)
}

func resultMatch(ctx context.Context, q querier, id int64) (*ResultMatch, error) {
	m := &ResultMatch{ID: id}
	var mdID sql.NullInt64
	err := q.QueryRowContext(ctx, `
		SELECT m.season_id, se.name, m.stage, m.matchday_id, sa.division, m.scheduled_at,
		       ta.id, ta.slug, ta.name, tb.id, tb.slug, tb.name,
		       m.published, m.has_result, m.is_live, m.is_live AND m.in_review, m.source_id IS NOT NULL, m.score_a, m.score_b,
		       coalesce(m.competition_format, 'legacy')
		FROM matches m
		JOIN seasons se ON se.id = m.season_id
		JOIN season_teams sa ON sa.season_id = m.season_id AND sa.team_id = m.team_a
		JOIN teams ta ON ta.id = m.team_a
		JOIN teams tb ON tb.id = m.team_b
		WHERE m.id = ?`, id).Scan(&m.SeasonID, &m.SeasonName, &m.Stage, &mdID, &m.Division, &m.ScheduledAt,
		&m.A.ID, &m.A.Slug, &m.A.Name, &m.B.ID, &m.B.Slug, &m.B.Name,
		&m.Published, &m.HasResult, &m.IsLive, &m.InReview, &m.Imported, &m.ScoreA, &m.ScoreB, &m.Format)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoResultMatch
	}
	if err != nil {
		return nil, err
	}
	if mdID.Valid {
		md := &Matchday{}
		err := q.QueryRowContext(ctx, "SELECT id, season_id, no, date_from, date_to, set_no FROM matchdays WHERE id = ?",
			mdID.Int64).Scan(&md.ID, &md.SeasonID, &md.No, &md.DateFrom, &md.DateTo, &md.SetNo)
		if err != nil {
			return nil, err
		}
		m.Matchday = md
	}
	for _, side := range []struct {
		s      *ResultSide
		column string
	}{{&m.A, "player_a"}, {&m.B, "player_b"}} {
		if side.s.Players, err = resultPlayers(ctx, q, m.SeasonID, side.s.ID, id, side.column); err != nil {
			return nil, err
		}
		if side.s.Decks, err = resultDecks(ctx, q, id, side.s.ID); err != nil {
			return nil, err
		}
	}
	if m.Format == string(league.FormatDACH2027) {
		var source string
		err := q.QueryRowContext(ctx, "SELECT revision, source FROM dach_results WHERE match_id = ? AND superseded_at IS NULL", id).
			Scan(&m.DachRevision, &source)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		m.DachCorrection = source == string(DachFromAdmin)
	}
	if m.Tables, err = resultTables(ctx, q, id); err != nil {
		return nil, err
	}
	if m.RoomSeated, err = roomSeatedTables(ctx, q, id); err != nil {
		return nil, err
	}
	if m.Stage == "semi1" || m.Stage == "semi2" {
		err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM matches f
			JOIN season_teams st ON st.season_id = f.season_id AND st.team_id = f.team_a
			WHERE f.season_id = ? AND f.stage IN ('final', 'third') AND st.division = ?)`, m.SeasonID, m.Division).Scan(&m.Followed)
		if err != nil {
			return nil, err
		}
	}
	return m, nil
}

// winner is the knockout winner a result names: "a", "b", or "" while it is
// incomplete or level.
func (r Result) winner() string {
	if !r.Complete {
		return ""
	}
	return league.KnockoutWinner(r.Score())
}

// checkEdit says whether the editor may replace m's result with r (nil for
// a reset): the draft room keeps its games, and a semi with a final after it
// keeps its winner.
func (m *ResultMatch) checkEdit(r *Result) error {
	if m.RoomSeated && (r != nil && !r.Complete) {
		return ErrRoomHoldsGames
	}
	next := ""
	if r != nil {
		next = r.winner()
	}
	if m.Followed && next != m.result().winner() {
		return ErrSemiFollowed
	}
	return nil
}

// resultPlayers is the team's roster in the season, captain first, then
// players and subs, and anyone already at one of the match's tables for it.
func resultPlayers(ctx context.Context, q querier, seasonID, teamID, matchID int64, column string) ([]ResultPlayer, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT p.id, p.name, coalesce(r.role, '') FROM players p
		LEFT JOIN rosters r ON r.player_id = p.id AND r.season_id = ?1 AND r.team_id = ?2
		WHERE r.player_id IS NOT NULL OR p.id IN (SELECT `+column+` FROM pairings WHERE match_id = ?3)
		ORDER BY CASE coalesce(r.role, '') WHEN 'captain' THEN 0 WHEN 'player' THEN 1 WHEN 'sub' THEN 2 ELSE 3 END, p.name, p.id`,
		seasonID, teamID, matchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ResultPlayer{}
	for rows.Next() {
		var p ResultPlayer
		if err := rows.Scan(&p.ID, &p.Name, &p.Role); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func resultDecks(ctx context.Context, q querier, matchID, teamID int64) ([]ResultDeck, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT d.id, d.slot, d.player_id, p.name, d.name, d.inks FROM deck_submissions d
		JOIN players p ON p.id = d.player_id
		WHERE d.match_id = ? AND d.team_id = ? ORDER BY d.slot`, matchID, teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ResultDeck{}
	for rows.Next() {
		var d ResultDeck
		if err := rows.Scan(&d.ID, &d.Slot, &d.PlayerID, &d.Player, &d.Name, &d.Inks); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func resultTables(ctx context.Context, q querier, matchID int64) ([]ResultTable, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT table_no, player_a, player_b, ink_a, ink_b, deck_a, deck_b FROM pairings
		WHERE match_id = ? ORDER BY table_no`, matchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tables := []ResultTable{}
	for rows.Next() {
		t := ResultTable{Games: []ResultGame{}}
		if err := rows.Scan(&t.No, &t.PlayerA, &t.PlayerB, &t.InkA, &t.InkB, &t.DeckA, &t.DeckB); err != nil {
			return nil, err
		}
		tables = append(tables, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	games, err := q.QueryContext(ctx, `
		SELECT table_no, game_no, winner, overtime, awarded, a_on_play FROM games
		WHERE match_id = ? ORDER BY table_no, game_no`, matchID)
	if err != nil {
		return nil, err
	}
	defer games.Close()
	for games.Next() {
		var no int
		var g ResultGame
		if err := games.Scan(&no, &g.No, &g.Winner, &g.Overtime, &g.Awarded, &g.AOnPlay); err != nil {
			return nil, err
		}
		for i := range tables {
			if tables[i].No == no {
				tables[i].Games = append(tables[i].Games, g)
			}
		}
	}
	return tables, games.Err()
}

var resultStageNames = map[string]string{
	"semi1": "Halbfinale 1", "semi2": "Halbfinale 2", "final": "Finale", "third": "Spiel um Platz 3",
	"div1_relegation": "Relegation", "qualifier_relegation": "Quali-Relegation",
}

func (m *ResultMatch) target() string {
	where := resultStageNames[m.Stage]
	if where == "" && m.Matchday != nil {
		where = "Spieltag " + strconv.Itoa(m.Matchday.No)
	}
	return m.SeasonName + ", " + where + ": " + m.A.Name + " – " + m.B.Name
}

func auditResult(r Result) map[string]any {
	score := "–"
	if len(r.Tables) > 0 || r.ScoreA != nil {
		a, b := r.Score()
		score = fmt.Sprintf("%d:%d", a, b)
	}
	return map[string]any{"score": score, "tables": len(r.Tables), "complete": r.Complete}
}

const markEdited = "edited_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now')"

// SaveResult replaces a match's tables and games with r, which must pass
// Check. A complete result ends the match being live. A game saved again
// unchanged keeps who recorded it and when. Once the draft room seated the
// tables, only a complete result may replace its games (ErrRoomHoldsGames),
// and a semi with a final after it keeps its winner (ErrSemiFollowed).
func (s *Store) SaveResult(ctx context.Context, id int64, r Result, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		m, err := resultMatch(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := m.legacyOnly(); err != nil {
			return err
		}
		if e := m.Check(r); e != nil {
			return e
		}
		if err := m.checkEdit(&r); err != nil {
			return err
		}
		if err := saveResult(ctx, tx, m, r, by); err != nil {
			return err
		}
		return audit(ctx, tx, by, "match.result", m.target(), changed(auditResult(m.result()), auditResult(r)))
	})
}

// saveResult is SaveResult's write into m, as read in tx. A game's
// RecordedAt, if set, says who recorded it and when instead of by and now.
func saveResult(ctx context.Context, tx *sql.Tx, m *ResultMatch, r Result, by *int64) error {
	id := m.ID
	if err := m.legacyOnly(); err != nil {
		return err
	}
	if e := m.Check(r); e != nil {
		return e
	}
	if m.Published && !m.IsLive && !r.Complete {
		return ErrPublishedIncomplete
	}
	type key struct{ table, game int }
	type recorded struct {
		by sql.NullInt64
		at sql.NullString
	}
	old := map[key]ResultGame{}
	for _, t := range m.Tables {
		for _, g := range t.Games {
			old[key{t.No, g.No}] = g
		}
	}
	kept := map[key]recorded{}
	rows, err := tx.QueryContext(ctx, "SELECT table_no, game_no, recorded_by, recorded_at FROM games WHERE match_id = ?", id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var k key
		var rec recorded
		if err := rows.Scan(&k.table, &k.game, &rec.by, &rec.at); err != nil {
			rows.Close()
			return err
		}
		kept[k] = rec
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM pairings WHERE match_id = ?", id); err != nil {
		return err
	}
	for _, t := range r.Tables {
		inkA, inkB := normalInkPtr(t.InkA), normalInkPtr(t.InkB)
		if _, err := tx.ExecContext(ctx, `INSERT INTO pairings (match_id, table_no, player_a, player_b, ink_a, ink_b, deck_a, deck_b)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, t.No, t.PlayerA, t.PlayerB, inkA, inkB, t.DeckA, t.DeckB); err != nil {
			return err
		}
		for _, g := range t.Games {
			k := key{t.No, g.No}
			var recBy, recAt any = by, nil
			if g.RecordedAt != nil {
				recBy, recAt = g.RecordedBy, *g.RecordedAt
			}
			if o, ok := old[k]; ok && sameGame(o, g) {
				recBy, recAt = kept[k].by, kept[k].at
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO games (match_id, table_no, game_no, a_on_play, winner, awarded, overtime, recorded_by, recorded_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, coalesce(?, strftime('%Y-%m-%dT%H:%M:%SZ', 'now')))`,
				id, t.No, g.No, g.AOnPlay, g.Winner, g.Awarded, g.Overtime, recBy, recAt); err != nil {
				return err
			}
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE matches SET has_result = ?1, is_live = is_live AND NOT ?1, score_a = ?2, score_b = ?3, `+markEdited+` WHERE id = ?4`,
		r.Complete, r.ScoreA, r.ScoreB, id)
	return err
}

func normalInkPtr(s *string) *string {
	if s == nil {
		return nil
	}
	n, _ := NormalInk(*s)
	return &n
}

func sameGame(a, b ResultGame) bool {
	return a.No == b.No && a.Winner == b.Winner && a.Overtime == b.Overtime && a.Awarded == b.Awarded &&
		(a.AOnPlay == nil) == (b.AOnPlay == nil) && (a.AOnPlay == nil || *a.AOnPlay == *b.AOnPlay)
}

func (m *ResultMatch) legacyOnly() error {
	if m.Format == string(league.FormatDACH2027) {
		return fmt.Errorf("%w: match %d", ErrDachResultInRoom, m.ID)
	}
	return nil
}

// resultChange runs change on the match in a transaction unless it is a no-op
// (change returns "" as the action).
func (s *Store) resultChange(ctx context.Context, id int64, by *int64, detail map[string]any, change func(m *ResultMatch) (action, set string, err error)) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		m, err := resultMatch(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := m.legacyOnly(); err != nil {
			return err
		}
		action, set, err := change(m)
		if err != nil || action == "" {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE matches SET "+set+", "+markEdited+" WHERE id = ?", id); err != nil {
			return err
		}
		return audit(ctx, tx, by, action, m.target(), detail)
	})
}

// SetResultPublished publishes a match's result, or a live match while it
// runs, or takes it back.
func (s *Store) SetResultPublished(ctx context.Context, id int64, published bool, by *int64) error {
	return s.resultChange(ctx, id, by, nil, func(m *ResultMatch) (string, string, error) {
		switch {
		case m.Published == published:
			return "", "", nil
		case !published:
			return "match.unpublish", "published = 0", nil
		case !m.HasResult && !m.IsLive:
			return "", "", ErrPublishWithoutResult
		}
		return "match.publish", "published = 1", nil
	})
}

// SetResultLive marks a match without a result as running, or not. A match
// published while live and stopped without a result is unpublished with it,
// and a match the draft room seated is published again when it goes back on.
func (s *Store) SetResultLive(ctx context.Context, id int64, live bool, by *int64) error {
	detail := map[string]any{"live": live}
	return s.resultChange(ctx, id, by, detail, func(m *ResultMatch) (string, string, error) {
		switch {
		case m.IsLive == live:
			return "", "", nil
		case live && m.HasResult:
			return "", "", ErrLiveWithResult
		case live && m.RoomSeated:
			// Back on after a stop: the room's tables are public again, as
			// they were before the stop took them off.
			return "match.live", "is_live = 1, published = 1", nil
		case live:
			return "match.live", "is_live = 1", nil
		case m.Published && !m.HasResult:
			detail["unpublished"] = true
			return "match.live", "is_live = 0, published = 0", nil
		}
		return "match.live", "is_live = 0", nil
	})
}

// ResetResult takes a match back to scheduled: no tables or games, no
// result or official score, neither live nor published. Its decks stay, but
// lose the judge's check: the draft room starts over (a reset event). A semi
// with a final after it can't be reset (ErrSemiFollowed).
func (s *Store) ResetResult(ctx context.Context, id int64, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		m, err := resultMatch(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := m.legacyOnly(); err != nil {
			return err
		}
		if err := m.checkEdit(nil); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM pairings WHERE match_id = ?", id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE deck_submissions SET "+clearReview+" WHERE match_id = ?", id); err != nil {
			return err
		}
		if err := appendRoomEvents(ctx, tx, id, resetEvent(by, time.Now())); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE matches SET has_result = 0, score_a = NULL, score_b = NULL, is_live = 0, published = 0, `+markEdited+` WHERE id = ?`, id); err != nil {
			return err
		}
		return audit(ctx, tx, by, "match.reset", m.target(), map[string]any{"from": auditResult(m.result())})
	})
}
