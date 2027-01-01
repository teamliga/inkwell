package store

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"inkwell/internal/draft"
	"inkwell/internal/league"
	"inkwell/internal/roster"
)

// Publishing Ligakonzept 2027 duel results. The live room, or
// an admin correcting a result, hands over a whole confirmed revision; it is
// validated against the match's stage and stored atomically as the match's
// current result. Standings and ELO replay the current revisions on read, so
// a repeated publication changes nothing and a correction applies at once.

type DachSource string

const (
	DachFromRoom  DachSource = "room"
	DachFromAdmin DachSource = "admin"
)

const (
	DachRegularTables = league.DuelTables
	// The captains' Bo1 of a level championship knockout.
	DachDeciderTable = DachRegularTables + 1
)

type DachGame struct {
	No     int    `json:"no"`
	Winner string `json:"winner"`
	// "a", "b" or "" when not recorded.
	OnPlay string `json:"onPlay,omitempty"`
}

// DachTable is one individual Bo3 (No 1–4) or the captains' Bo1 (No 5).
type DachTable struct {
	No               int
	PlayerA, PlayerB *int64
	DeckA, DeckB     *int64
	Games            []DachGame
	// "a", "b" or "draw". Explicit because a timed Bo3 is drawn whatever its
	// games say.
	Outcome string
	// The side that conceded or forfeited the table, "" if it was played out.
	// The outcome is then the other side. Games holds only the games played;
	// the duel's totals count the table 2–0 or 2–1 (league.TableResult).
	Forfeit string
}

func (t DachTable) Wins() (a, b int) {
	for _, g := range t.Games {
		switch g.Winner {
		case "a":
			a++
		case "b":
			b++
		}
	}
	return a, b
}

// DachRuling is a league official's decision of a level relegation duel.
type DachRuling struct {
	Winner string
	Note   string
	By     int64
}

// DachPublication is one confirmed result revision of a dach2027 match.
type DachPublication struct {
	MatchID int64
	Source  DachSource
	// Room: the room's result revision both teams confirmed (DuelState.Revision);
	// it must exceed every room revision published for the match before.
	// Admin: the Revision of the match's latest publication (0 for none), so a
	// correction made from an outdated view is refused.
	SourceRevision int64
	// Tables 1–4, plus DachDeciderTable in a championship knockout; none for a
	// no-show.
	Tables []DachTable
	NoShow string
	// Admin only: decides a level relegation duel.
	Ruling *DachRuling
	// The accounts that confirmed the revision for each side. Required from the
	// room unless a team didn't show.
	ConfirmedA, ConfirmedB *int64
	// Required for an admin correction.
	Reason string
	By     *int64
}

type DachDecision string

const (
	DachByTables  DachDecision = "tables"
	DachByGames   DachDecision = "games"
	DachDraw      DachDecision = "draw"
	DachByNoShow  DachDecision = "no_show"
	DachByCaptain DachDecision = "captain"
	DachByRuling  DachDecision = "ruling"
	// A level relegation duel: no winner until an official records a ruling.
	DachPendingRuling DachDecision = "pending_ruling"
)

// DachOutcome is the scored current revision of a duel. Points are 3/1/0 in
// the league and 0 in knockouts.
type DachOutcome struct {
	MatchID          int64
	Stage            string
	Revision         int
	TablesA, TablesB int
	TablesDrawn      int
	GamesA, GamesB   int
	PointsA, PointsB int
	NoShow           string
	Winner           string
	DecidedBy        DachDecision
}

// AwaitingRuling blocks advancement out of a level relegation duel.
func (o DachOutcome) AwaitingRuling() bool { return o.DecidedBy == DachPendingRuling }

// DachPublished is what a publication did. Changed is false for a repeated
// submission: the caller sends notifications only when it is true.
type DachPublished struct {
	DachOutcome
	Changed bool
}

var (
	ErrNotDACHMatch       = errors.New("match is not played under the dach2027 format")
	ErrInvalidDachResult  = errors.New("invalid dach2027 result")
	ErrDachUnconfirmed    = errors.New("result revision not confirmed by both teams")
	ErrDachStaleRevision  = errors.New("result revision is older than the published one")
	ErrDachRevisionClash  = errors.New("result revision already published with different content")
	ErrDachDeciderStage   = errors.New("only championship knockouts have a captain decider")
	ErrDachRulingNotTied  = errors.New("an official ruling decides only a level relegation duel")
	ErrDachRulingRecorded = errors.New("relegation duel already ruled; publish a correction to change it")
	ErrNoDachResult       = errors.New("match has no published dach2027 result")
	// The current result is an admin's correction: the room publishes over it
	// only after an admin reopens it (ReopenDachResult).
	ErrDachCorrected = errors.New("the published result is an admin's correction; reopen it first")
)

func dachChampionship(stage string) bool {
	return stage == "semi1" || stage == "semi2" || stage == "final"
}

func dachRelegation(stage string) bool {
	return stage == "div1_relegation" || stage == "qualifier_relegation"
}

func otherSide(s string) string {
	switch s {
	case "a":
		return "b"
	case "b":
		return "a"
	}
	return ""
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidDachResult, fmt.Sprintf(format, args...))
}

type dachTableRow struct {
	DachTable
	gamesA, gamesB int
}

func (r dachTableRow) leagueTable() league.TableResult {
	t := league.TableResult{GamesA: r.gamesA, GamesB: r.gamesB, Forfeit: league.Side(r.Forfeit)}
	if r.Outcome != "draw" {
		t.Winner = league.Side(r.Outcome)
	}
	return t
}

type dachScored struct {
	outcome DachOutcome
	tables  []dachTableRow
	digest  string
}

func validateDachGames(t DachTable, target int) (a, b int, err error) {
	if len(t.Games) > 2*target-1 {
		return 0, 0, invalid("table %d has %d games", t.No, len(t.Games))
	}
	for i, g := range t.Games {
		if g.No != i+1 {
			return 0, 0, invalid("table %d game %d numbered %d", t.No, i+1, g.No)
		}
		if a == target || b == target {
			return 0, 0, invalid("table %d game %d after the match was won", t.No, g.No)
		}
		if g.OnPlay != "" && g.OnPlay != "a" && g.OnPlay != "b" {
			return 0, 0, invalid("table %d game %d on the play %q", t.No, g.No, g.OnPlay)
		}
		switch g.Winner {
		case "a":
			a++
		case "b":
			b++
		default:
			return 0, 0, invalid("table %d game %d winner %q", t.No, g.No, g.Winner)
		}
	}
	return a, b, nil
}

func validateDachTable(t DachTable) (dachTableRow, error) {
	target := 2
	if t.No == DachDeciderTable {
		target = 1
	}
	a, b, err := validateDachGames(t, target)
	if err != nil {
		return dachTableRow{}, err
	}
	row := dachTableRow{DachTable: t, gamesA: a, gamesB: b}
	for _, p := range []*int64{t.PlayerA, t.PlayerB} {
		if p != nil && *p <= 0 {
			return row, invalid("table %d player %d", t.No, *p)
		}
	}
	if t.Forfeit != "" {
		if t.Forfeit != "a" && t.Forfeit != "b" {
			return row, invalid("table %d forfeit %q", t.No, t.Forfeit)
		}
		if t.Outcome != otherSide(t.Forfeit) || a >= target || b >= target {
			return row, invalid("table %d forfeited by %s with outcome %q at %d–%d", t.No, t.Forfeit, t.Outcome, a, b)
		}
		if t.PlayerA != nil && t.PlayerB != nil && *t.PlayerA == *t.PlayerB {
			return row, invalid("table %d seats one player twice", t.No)
		}
		return row, nil
	}
	if t.PlayerA == nil || t.PlayerB == nil || *t.PlayerA == *t.PlayerB {
		return row, invalid("table %d needs two different players", t.No)
	}
	ok := false
	switch t.Outcome {
	case "a":
		ok = a == target
	case "b":
		ok = b == target
	case "draw":
		ok = target == 2 && a < target && b < target
	}
	if !ok {
		return row, invalid("table %d outcome %q at %d–%d", t.No, t.Outcome, a, b)
	}
	return row, nil
}

func leadingSide(a, b int) string {
	switch {
	case a > b:
		return "a"
	case b > a:
		return "b"
	}
	return ""
}

// scoreDach validates a publication against the match's stage and scores it
// by §5: tables won (draws score nothing), then games won, then a draw (3/1/0)
// in the league; a level championship knockout goes to the captains' Bo1, a
// level relegation duel to an official ruling (league.ChampionshipDuelWinner,
// league.RelegationDuelWinner). A conceded or forfeited table counts as won by
// the other side, with two games in total for it (league.TableResult.ScoredGames).
func scoreDach(stage string, p DachPublication) (dachScored, error) {
	out := DachOutcome{MatchID: p.MatchID, Stage: stage}
	inLeague := stage == "regular"
	if !inLeague && !dachChampionship(stage) && !dachRelegation(stage) {
		return dachScored{}, invalid("stage %q has no dach2027 duel", stage)
	}
	if r := p.Ruling; r != nil {
		if r.Winner != "a" && r.Winner != "b" {
			return dachScored{}, invalid("ruling winner %q", r.Winner)
		}
		if strings.TrimSpace(r.Note) == "" || r.By <= 0 {
			return dachScored{}, invalid("a ruling needs a note and the official who made it")
		}
		if !dachRelegation(stage) {
			return dachScored{}, ErrDachRulingNotTied
		}
	}

	var rows []dachTableRow
	switch p.NoShow {
	case "":
	case "a", "b":
		if len(p.Tables) != 0 {
			return dachScored{}, invalid("no-show duel with tables")
		}
		if p.Ruling != nil {
			return dachScored{}, ErrDachRulingNotTied
		}
		out.NoShow, out.Winner, out.DecidedBy = p.NoShow, otherSide(p.NoShow), DachByNoShow
		if inLeague {
			if out.Winner == "a" {
				out.PointsA = 3
			} else {
				out.PointsB = 3
			}
		}
		return finishDach(out, rows, p)
	default:
		return dachScored{}, invalid("no-show %q", p.NoShow)
	}

	tables := slices.Clone(p.Tables)
	slices.SortFunc(tables, func(x, y DachTable) int { return cmp.Compare(x.No, y.No) })
	var decider *dachTableRow
	for i, t := range tables {
		switch {
		case t.No == i+1 && t.No <= DachRegularTables:
		case t.No == DachDeciderTable && i == DachRegularTables:
		default:
			return dachScored{}, invalid("tables must be 1–%d, plus %d for a captain decider", DachRegularTables, DachDeciderTable)
		}
		row, err := validateDachTable(t)
		if err != nil {
			return dachScored{}, err
		}
		if t.No == DachDeciderTable {
			decider = &row
			continue
		}
		rows = append(rows, row)
		ga, gb := row.leagueTable().ScoredGames()
		out.GamesA += ga
		out.GamesB += gb
		switch t.Outcome {
		case "a":
			out.TablesA++
		case "b":
			out.TablesB++
		default:
			out.TablesDrawn++
		}
	}
	if len(rows) != DachRegularTables {
		return dachScored{}, invalid("%d tables, want %d", len(rows), DachRegularTables)
	}
	for _, side := range []string{"a", "b"} {
		seen := map[int64]bool{}
		for _, r := range rows {
			p := r.PlayerA
			if side == "b" {
				p = r.PlayerB
			}
			if p == nil {
				continue
			}
			if seen[*p] {
				return dachScored{}, invalid("side %s seats player %d twice", side, *p)
			}
			seen[*p] = true
		}
	}

	regulation, by := leadingSide(out.TablesA, out.TablesB), DachByTables
	if regulation == "" {
		regulation, by = leadingSide(out.GamesA, out.GamesB), DachByGames
	}
	if decider != nil && (!dachChampionship(stage) || regulation != "") {
		if !dachChampionship(stage) {
			return dachScored{}, ErrDachDeciderStage
		}
		return dachScored{}, invalid("captain decider in a duel decided by %s", by)
	}
	if p.Ruling != nil && regulation != "" {
		return dachScored{}, ErrDachRulingNotTied
	}
	switch {
	case regulation != "":
		out.Winner, out.DecidedBy = regulation, by
	case inLeague:
		out.DecidedBy = DachDraw
	case dachChampionship(stage):
		if decider == nil {
			return dachScored{}, fmt.Errorf("%w: %w", ErrInvalidDachResult, league.ErrCaptainDeciderNeeded)
		}
		out.Winner, out.DecidedBy = decider.Outcome, DachByCaptain
		rows = append(rows, *decider)
	case p.Ruling != nil:
		out.Winner, out.DecidedBy = p.Ruling.Winner, DachByRuling
	default:
		out.DecidedBy = DachPendingRuling
	}
	if inLeague {
		switch out.Winner {
		case "a":
			out.PointsA = 3
		case "b":
			out.PointsB = 3
		default:
			out.PointsA, out.PointsB = 1, 1
		}
	}
	return finishDach(out, rows, p)
}

type dachDigestTable struct {
	No               int
	PlayerA, PlayerB *int64
	DeckA, DeckB     *int64
	Games            []DachGame
	Outcome, Forfeit string
}

func finishDach(out DachOutcome, rows []dachTableRow, p DachPublication) (dachScored, error) {
	content := struct {
		NoShow string
		Tables []dachDigestTable
		Ruling []string
	}{NoShow: p.NoShow, Tables: []dachDigestTable{}}
	for _, r := range rows {
		games := r.Games
		if games == nil {
			games = []DachGame{}
		}
		content.Tables = append(content.Tables, dachDigestTable{r.No, r.PlayerA, r.PlayerB, r.DeckA, r.DeckB, games, r.Outcome, r.Forfeit})
	}
	if p.Ruling != nil {
		content.Ruling = []string{p.Ruling.Winner, strings.TrimSpace(p.Ruling.Note)}
	}
	body, err := json.Marshal(content)
	if err != nil {
		return dachScored{}, err
	}
	sum := sha256.Sum256(body)
	return dachScored{outcome: out, tables: rows, digest: hex.EncodeToString(sum[:])}, nil
}

type dachMatch struct {
	stage, format        string
	season, teamA, teamB int64
}

func loadDachMatch(ctx context.Context, q querier, matchID int64) (dachMatch, error) {
	var m dachMatch
	err := q.QueryRowContext(ctx, "SELECT stage, competition_format, season_id, team_a, team_b FROM matches WHERE id = ?", matchID).
		Scan(&m.stage, &m.format, &m.season, &m.teamA, &m.teamB)
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrUnknownMatch
	}
	if err != nil {
		return m, err
	}
	if m.format != string(league.FormatDACH2027) {
		return m, ErrNotDACHMatch
	}
	return m, nil
}

type dachRevisionRow struct {
	id       int64
	revision int
	digest   string
	current  bool
}

// PublishDachResult stores a confirmed revision as the match's current result
// in one transaction: the revision with its tables, games and lists, the
// match's finished score (matches.score_a/score_b are tables won) and an audit
// entry. A submission identical to the one already stored under its source
// revision returns Changed false; a different one under the same source
// revision is ErrDachRevisionClash, an outdated one ErrDachStaleRevision.
func (s *Store) PublishDachResult(ctx context.Context, p DachPublication) (DachPublished, error) {
	if err := validateDachSource(p); err != nil {
		return DachPublished{}, err
	}
	var res DachPublished
	err := s.Write(ctx, func(tx *sql.Tx) error {
		var err error
		res, err = publishDachResult(ctx, tx, p)
		return err
	})
	return res, err
}

func validateDachSource(p DachPublication) error {
	switch p.Source {
	case DachFromRoom:
		if p.SourceRevision <= 0 {
			return invalid("room revision %d", p.SourceRevision)
		}
		if p.Ruling != nil {
			return invalid("only an admin records a ruling")
		}
		if p.NoShow != "" {
			if p.By == nil {
				return fmt.Errorf("%w: a no-show is recorded by an admin", ErrNotAdmin)
			}
			break
		}
		if p.ConfirmedA == nil || p.ConfirmedB == nil {
			return ErrDachUnconfirmed
		}
		if *p.ConfirmedA == *p.ConfirmedB {
			return fmt.Errorf("%w: one account confirmed for both teams", ErrDachUnconfirmed)
		}
	case DachFromAdmin:
		if p.SourceRevision < 0 || p.By == nil || strings.TrimSpace(p.Reason) == "" {
			return invalid("a correction needs its base revision, an account and a reason")
		}
	default:
		return invalid("source %q", p.Source)
	}
	return nil
}

// publishDachResult is PublishDachResult inside the caller's transaction, so
// the live room can append its publish event and the revision atomically. The
// caller's transaction must bump data_version (Store.Write does).
func publishDachResult(ctx context.Context, tx *sql.Tx, p DachPublication) (DachPublished, error) {
	var res DachPublished
	if err := validateDachSource(p); err != nil {
		return res, err
	}
	err := func() error {
		m, err := loadDachMatch(ctx, tx, p.MatchID)
		if err != nil {
			return err
		}
		scored, err := scoreDach(m.stage, p)
		if err != nil {
			return err
		}

		var prior dachRevisionRow
		err = tx.QueryRowContext(ctx, `SELECT id, revision, digest, superseded_at IS NULL FROM dach_results
			WHERE match_id = ? AND source = ? AND source_revision = ?`, p.MatchID, p.Source, p.SourceRevision).
			Scan(&prior.id, &prior.revision, &prior.digest, &prior.current)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return err
		case prior.digest == scored.digest && prior.current:
			res.DachOutcome, err = dachOutcomeOf(ctx, tx, p.MatchID, prior.id)
			return err
		case prior.digest == scored.digest || p.Source == DachFromAdmin:
			return ErrDachStaleRevision
		default:
			return ErrDachRevisionClash
		}

		if err := authorizeDachPublication(ctx, tx, m, p); err != nil {
			return err
		}

		var latest, latestRoom int64
		var currentID sql.NullInt64
		var currentSource sql.NullString
		err = tx.QueryRowContext(ctx, `SELECT coalesce(max(revision), 0),
				coalesce(max(CASE WHEN source = 'room' THEN source_revision END), 0),
				max(CASE WHEN superseded_at IS NULL THEN id END),
				max(CASE WHEN superseded_at IS NULL THEN source END)
			FROM dach_results WHERE match_id = ?`, p.MatchID).Scan(&latest, &latestRoom, &currentID, &currentSource)
		if err != nil {
			return err
		}
		if (p.Source == DachFromRoom && p.SourceRevision <= latestRoom) || (p.Source == DachFromAdmin && p.SourceRevision != latest) {
			return ErrDachStaleRevision
		}
		if p.Source == DachFromRoom && currentSource.String == string(DachFromAdmin) {
			return ErrDachCorrected
		}

		now := stamp(time.Now())
		if currentID.Valid {
			if _, err := tx.ExecContext(ctx, "UPDATE dach_results SET superseded_at = ? WHERE id = ?", now, currentID.Int64); err != nil {
				return err
			}
		}
		o := scored.outcome
		o.Revision = int(latest) + 1
		var rulingBy *int64
		var rulingNote, rulingAt *string
		if r := p.Ruling; r != nil && o.DecidedBy == DachByRuling {
			note := strings.TrimSpace(r.Note)
			rulingBy, rulingNote, rulingAt = &r.By, &note, &now
		}
		var reason *string
		if t := strings.TrimSpace(p.Reason); t != "" {
			reason = &t
		}
		r, err := tx.ExecContext(ctx, `INSERT INTO dach_results (match_id, revision, source, source_revision, digest, no_show,
				tables_a, tables_b, tables_drawn, games_a, games_b, points_a, points_b, winner, decided_by,
				ruling_note, ruling_by, ruling_at, confirmed_a, confirmed_b, reason, published_by, published_at)
			VALUES (?, ?, ?, ?, ?, nullif(?, ''), ?, ?, ?, ?, ?, ?, ?, nullif(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.MatchID, o.Revision, p.Source, p.SourceRevision, scored.digest, o.NoShow,
			o.TablesA, o.TablesB, o.TablesDrawn, o.GamesA, o.GamesB, o.PointsA, o.PointsB, o.Winner, o.DecidedBy,
			rulingNote, rulingBy, rulingAt, p.ConfirmedA, p.ConfirmedB, reason, p.By, now)
		if err != nil {
			return err
		}
		resultID, err := r.LastInsertId()
		if err != nil {
			return err
		}
		for _, t := range scored.tables {
			kind, status := "table", "completed"
			if t.No == DachDeciderTable {
				kind = "captain_decider"
			}
			if t.Forfeit != "" {
				status = "forfeit"
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO dach_result_tables (result_id, table_no, kind, status, player_a, player_b,
					deck_a, deck_b, games_a, games_b, outcome, forfeit) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, nullif(?, ''))`,
				resultID, t.No, kind, status, t.PlayerA, t.PlayerB, t.DeckA, t.DeckB, t.gamesA, t.gamesB, t.Outcome, t.Forfeit)
			if err != nil {
				return err
			}
			for _, g := range t.Games {
				_, err := tx.ExecContext(ctx, `INSERT INTO dach_result_games (result_id, table_no, game_no, winner, on_play)
					VALUES (?, ?, ?, ?, nullif(?, ''))`, resultID, t.No, g.No, g.Winner, g.OnPlay)
				if err != nil {
					return err
				}
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE matches SET has_result = 1, published = 1, is_live = 0, in_review = 0, score_a = ?, score_b = ?, `+
			markEdited+` WHERE id = ?`, o.TablesA, o.TablesB, p.MatchID)
		if err != nil {
			return err
		}
		target, err := matchTarget(ctx, tx, p.MatchID)
		if err != nil {
			return err
		}
		detail := map[string]any{"revision": o.Revision, "source": p.Source, "sourceRevision": p.SourceRevision,
			"tables": fmt.Sprintf("%d–%d", o.TablesA, o.TablesB), "games": fmt.Sprintf("%d–%d", o.GamesA, o.GamesB),
			"winner": o.Winner, "decidedBy": o.DecidedBy}
		if reason != nil {
			detail["reason"] = *reason
		}
		if err := audit(ctx, tx, p.By, "match.dach_result", target, detail); err != nil {
			return err
		}
		res = DachPublished{DachOutcome: o, Changed: true}
		return nil
	}()
	return res, err
}

// authorizeDachPublication checks the accounts a new publication names: an
// enabled admin publishes a correction, records a ruling or a room's no-show,
// and each confirming account is enabled and confirmed for its side, in the
// room or as one who may report the team's results now. Checked after a
// replay is recognized, so a room resending a revision it already published
// still succeeds.
func authorizeDachPublication(ctx context.Context, tx *sql.Tx, m dachMatch, p DachPublication) error {
	if p.Source == DachFromAdmin || p.NoShow != "" {
		if err := enabledAdmin(ctx, tx, p.By); err != nil {
			return err
		}
	}
	if p.Ruling != nil {
		if err := enabledAdmin(ctx, tx, &p.Ruling.By); err != nil {
			return err
		}
	}
	if p.Source != DachFromRoom {
		return nil
	}
	for _, c := range []struct {
		team    int64
		account *int64
	}{{m.teamA, p.ConfirmedA}, {m.teamB, p.ConfirmedB}} {
		if c.account == nil {
			continue
		}
		if err := dachConfirmer(ctx, tx, m, p.MatchID, c.team, p.SourceRevision, *c.account); err != nil {
			return err
		}
	}
	return nil
}

func enabledAdmin(ctx context.Context, q querier, by *int64) error {
	if by == nil {
		return ErrNotAdmin
	}
	var admin bool
	if err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM accounts a JOIN account_roles r ON r.account_id = a.id
		WHERE a.id = ? AND a.disabled_at IS NULL AND r.role = 'admin')`, *by).Scan(&admin); err != nil {
		return err
	}
	if !admin {
		return fmt.Errorf("%w: account %d", ErrNotAdmin, *by)
	}
	return nil
}

// dachConfirmer accepts the account's confirmation for team: a confirm event
// of the room since its last reset (the room checked the account's rights, or
// recorded an admin's exception, when it was made), or else the right to
// report the team's results now.
func dachConfirmer(ctx context.Context, tx *sql.Tx, m dachMatch, matchID, team, revision, account int64) error {
	refuse := func(why string) error {
		return fmt.Errorf("%w: account %d %s for team %d", ErrDachUnconfirmed, account, why, team)
	}
	switch err := enabledAccount(ctx, tx, account); {
	case errors.Is(err, ErrNoAccount), errors.Is(err, ErrAccountDisabled):
		return refuse(err.Error())
	case err != nil:
		return err
	}
	var confirmed bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM room_events
		WHERE match_id = ?1 AND type = ?2 AND team_id = ?3 AND account_id = ?4 AND json_extract(payload, '$.revision') = ?5
		  AND seq > coalesce((SELECT max(seq) FROM room_events WHERE match_id = ?1 AND type = ?6), 0))`,
		matchID, draft.EvConfirm, team, account, revision, draft.EvReset).Scan(&confirmed); err != nil {
		return err
	}
	if confirmed {
		return nil
	}
	a, err := dachActor(ctx, tx, account, m.season, team, time.Now())
	if err != nil {
		return err
	}
	// An admin confirms for a team only through the room, as a recorded
	// exception.
	a.Admin = false
	if !a.Can(roster.PermResult) {
		return refuse("may not confirm")
	}
	return nil
}

// ReopenDachResult withdraws a match's current result, say after a dispute,
// until a new revision is published; revision must be the current one. The
// revision stays in the history. Reopening an already reopened revision is a
// no-op.
func (s *Store) ReopenDachResult(ctx context.Context, matchID int64, revision int, reason string, by *int64) error {
	reason = strings.TrimSpace(reason)
	if reason == "" || by == nil {
		return invalid("reopening needs an account and a reason")
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		if err := enabledAdmin(ctx, tx, by); err != nil {
			return err
		}
		if _, err := loadDachMatch(ctx, tx, matchID); err != nil {
			return err
		}
		var id int64
		var current bool
		err := tx.QueryRowContext(ctx, `SELECT id, superseded_at IS NULL FROM dach_results
			WHERE match_id = ? AND revision = ? AND revision = (SELECT max(revision) FROM dach_results WHERE match_id = ?)`,
			matchID, revision, matchID).Scan(&id, &current)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDachStaleRevision
		}
		if err != nil {
			return err
		}
		if !current {
			return nil
		}
		if err := withdrawDachResult(ctx, tx, matchID, id, by, reason, "match.dach_reopen", map[string]any{"revision": revision}); err != nil {
			return err
		}
		return reopenRoom(ctx, tx, matchID, revision, by)
	})
}

// reopenRoom tells the match's live room that its result was reopened: the
// room starts a new revision, which both teams confirm afresh to publish it.
// The reason stays out of the room's log, which spectators read; the result's
// history and the audit log keep it. A room without events has nothing to
// reopen.
func reopenRoom(ctx context.Context, tx *sql.Tx, matchID int64, revision int, by *int64) error {
	var events bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM room_events WHERE match_id = ?)", matchID).Scan(&events); err != nil {
		return err
	}
	if !events {
		return nil
	}
	payload, err := json.Marshal(map[string]int{"revision": revision})
	if err != nil {
		return err
	}
	now := time.Now()
	if err := appendRoomEvents(ctx, tx, matchID, draft.Event{Type: draft.EvReopen, Account: by, Payload: payload, At: now}); err != nil {
		return err
	}
	r, err := duelRoom(ctx, tx, matchID, now, nil)
	if err != nil {
		return err
	}
	st, err := draft.ReplayDuel(r, now)
	if err != nil {
		return err
	}
	return markDuelReview(ctx, tx, matchID, st)
}

// withdrawDachResult takes the current result resultID out of the standings,
// ratings and the match's score, keeping it in the history, and audits action
// with detail and the reason.
func withdrawDachResult(ctx context.Context, tx *sql.Tx, matchID, resultID int64, by *int64, reason, action string, detail map[string]any) error {
	r, err := tx.ExecContext(ctx, `UPDATE dach_results SET superseded_at = ?, reopened_by = ?, reopen_reason = ?
		WHERE id = ? AND match_id = ? AND superseded_at IS NULL`, stamp(time.Now()), by, reason, resultID, matchID)
	if err != nil {
		return err
	}
	if n, err := r.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return ErrDachStaleRevision
	}
	// Back to what the room shows: live once a table started, public from the
	// first seat on.
	live, err := roomReached(ctx, tx, matchID, draft.EvTableStart)
	if err != nil {
		return err
	}
	seated, err := roomReached(ctx, tx, matchID, draft.EvSeat)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE matches SET has_result = 0, score_a = NULL, score_b = NULL,
			is_live = ?2, published = published AND ?3, `+markEdited+` WHERE id = ?1`, matchID, live, seated)
	if err != nil {
		return err
	}
	target, err := matchTarget(ctx, tx, matchID)
	if err != nil {
		return err
	}
	detail["reason"] = reason
	return audit(ctx, tx, by, action, target, detail)
}

// RecordDachRuling decides the current revision of a level relegation duel,
// which waits for it (DachPendingRuling). Recording the same ruling again is a
// no-op; a different one needs a correction.
func (s *Store) RecordDachRuling(ctx context.Context, matchID int64, revision int, ruling DachRuling) (DachOutcome, error) {
	var out DachOutcome
	note := strings.TrimSpace(ruling.Note)
	if (ruling.Winner != "a" && ruling.Winner != "b") || note == "" || ruling.By <= 0 {
		return out, invalid("a ruling needs a winner, a note and the official who made it")
	}
	err := s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := loadDachMatch(ctx, tx, matchID); err != nil {
			return err
		}
		var id int64
		var decided DachDecision
		var winner, was sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT id, decided_by, winner, ruling_note FROM dach_results
			WHERE match_id = ? AND revision = ? AND superseded_at IS NULL`, matchID, revision).Scan(&id, &decided, &winner, &was)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDachStaleRevision
		}
		if err != nil {
			return err
		}
		switch decided {
		case DachPendingRuling:
		case DachByRuling:
			if winner.String == ruling.Winner && was.String == note {
				out, err = dachOutcomeOf(ctx, tx, matchID, id)
				return err
			}
			return ErrDachRulingRecorded
		default:
			return ErrDachRulingNotTied
		}
		if err := enabledAdmin(ctx, tx, &ruling.By); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE dach_results SET winner = ?, decided_by = 'ruling', ruling_note = ?, ruling_by = ?, ruling_at = ?
			WHERE id = ?`, ruling.Winner, note, ruling.By, stamp(time.Now()), id)
		if err != nil {
			return err
		}
		target, err := matchTarget(ctx, tx, matchID)
		if err != nil {
			return err
		}
		if err := audit(ctx, tx, &ruling.By, "match.dach_ruling", target,
			map[string]any{"revision": revision, "winner": ruling.Winner, "note": note}); err != nil {
			return err
		}
		out, err = dachOutcomeOf(ctx, tx, matchID, id)
		return err
	})
	return out, err
}

// roomReached is whether the match's room has an event of the type since its
// last reset.
func roomReached(ctx context.Context, q querier, matchID int64, event string) (bool, error) {
	var reached bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM room_events WHERE match_id = ?1 AND type = ?2
		AND seq > coalesce((SELECT max(seq) FROM room_events WHERE match_id = ?1 AND type = ?3), 0))`,
		matchID, event, draft.EvReset).Scan(&reached)
	return reached, err
}

func dachOutcomeOf(ctx context.Context, q querier, matchID, resultID int64) (DachOutcome, error) {
	var o DachOutcome
	var noShow, winner sql.NullString
	err := q.QueryRowContext(ctx, `SELECT r.match_id, m.stage, r.revision, r.tables_a, r.tables_b, r.tables_drawn, r.games_a, r.games_b,
			r.points_a, r.points_b, r.no_show, r.winner, r.decided_by
		FROM dach_results r JOIN matches m ON m.id = r.match_id WHERE r.id = ? AND r.match_id = ?`, resultID, matchID).
		Scan(&o.MatchID, &o.Stage, &o.Revision, &o.TablesA, &o.TablesB, &o.TablesDrawn, &o.GamesA, &o.GamesB,
			&o.PointsA, &o.PointsB, &noShow, &winner, &o.DecidedBy)
	o.NoShow, o.Winner = noShow.String, winner.String
	return o, err
}

// DachResultOutcome is a match's current result, ErrNoDachResult while it has
// none (never published, or reopened).
func (s *Store) DachResultOutcome(ctx context.Context, matchID int64) (DachOutcome, error) {
	if _, err := loadDachMatch(ctx, s.db, matchID); err != nil {
		return DachOutcome{}, err
	}
	var id int64
	err := s.db.QueryRowContext(ctx, "SELECT id FROM dach_results WHERE match_id = ? AND superseded_at IS NULL", matchID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return DachOutcome{}, ErrNoDachResult
	}
	if err != nil {
		return DachOutcome{}, err
	}
	return dachOutcomeOf(ctx, s.db, matchID, id)
}

// DachDuelWinner is the side that advances from a knockout duel: wrapping
// league.ErrOfficialRulingNeeded while a level relegation duel awaits its
// ruling, ErrNoDachResult without a current result.
func (s *Store) DachDuelWinner(ctx context.Context, matchID int64) (string, error) {
	o, err := s.DachResultOutcome(ctx, matchID)
	if err != nil {
		return "", err
	}
	if o.AwaitingRuling() {
		return "", fmt.Errorf("match %d revision %d: %w", matchID, o.Revision, league.ErrOfficialRulingNeeded)
	}
	return o.Winner, nil
}
