package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"inkwell/internal/elo"
	"inkwell/internal/league"
)

// Liga 1 of a dach2027 season: four teams of four players, Ole (15) played
// for the crows before leaving their roster. Match 9 is a legacy match.
// Accounts 100, 101, 103 and 104 manage the crows, bears, ducks and foxes;
// 102 is an admin.
const dachResultFixture = `
	INSERT INTO accounts (id, email, name) VALUES (100, 'a@x.test', 'Manager A'), (101, 'b@x.test', 'Manager B'),
		(102, 'admin@x.test', 'Admin'), (103, 'c@x.test', 'Manager C'), (104, 'd@x.test', 'Manager D');
	INSERT INTO account_roles (account_id, role) VALUES (100, 'manager'), (101, 'manager'), (102, 'admin'), (103, 'manager'), (104, 'manager');
	INSERT INTO seasons (id, name, starts_on, is_current) VALUES (3, 'Saison 3', '2026-09-01', 0);
	INSERT INTO seasons (id, name, starts_on, is_current, competition_format, elo_includes_playoffs)
		VALUES (4, 'Saison 4', '2027-02-15', 1, 'dach2027', 0);
	INSERT INTO teams (id, slug, name) VALUES (1, 'crows', 'Crows'), (2, 'bears', 'Bears'), (3, 'ducks', 'Ducks'), (4, 'foxes', 'Foxes');
	INSERT INTO season_teams (season_id, team_id, division) VALUES (4, 1, 1), (4, 2, 1), (4, 3, 1), (4, 4, 1), (3, 1, 1), (3, 2, 1);
	INSERT INTO team_managers (team_id, account_id, added_at) VALUES
		(1, 100, '2027-01-01T00:00:00Z'), (2, 101, '2027-01-01T00:00:00Z'), (3, 103, '2027-01-01T00:00:00Z'), (4, 104, '2027-01-01T00:00:00Z');
	INSERT INTO players (id, slug, name) VALUES
		(11, 'p11', 'P11'), (12, 'p12', 'P12'), (13, 'p13', 'P13'), (14, 'p14', 'P14'), (15, 'ole', 'Ole'),
		(21, 'p21', 'P21'), (22, 'p22', 'P22'), (23, 'p23', 'P23'), (24, 'p24', 'P24'),
		(31, 'p31', 'P31'), (32, 'p32', 'P32'), (33, 'p33', 'P33'), (34, 'p34', 'P34'),
		(41, 'p41', 'P41'), (42, 'p42', 'P42'), (43, 'p43', 'P43'), (44, 'p44', 'P44');
	INSERT INTO rosters (season_id, player_id, team_id) VALUES
		(4, 11, 1), (4, 12, 1), (4, 13, 1), (4, 14, 1), (4, 21, 2), (4, 22, 2), (4, 23, 2), (4, 24, 2),
		(4, 31, 3), (4, 32, 3), (4, 33, 3), (4, 34, 3), (4, 41, 4), (4, 42, 4), (4, 43, 4), (4, 44, 4);
	INSERT INTO matchdays (id, season_id, no) VALUES (41, 4, 1), (42, 4, 2), (31, 3, 1);
	INSERT INTO matches (id, season_id, matchday_id, stage, team_a, team_b, scheduled_at) VALUES
		(1, 4, 41, 'regular', 1, 2, '2027-02-16T19:00:00Z'),
		(2, 4, 41, 'regular', 3, 4, '2027-02-17T19:00:00Z'),
		(3, 4, NULL, 'semi1', 1, 4, '2027-11-27T15:00:00Z'),
		(4, 4, NULL, 'div1_relegation', 1, 3, '2027-02-07T15:00:00Z'),
		(5, 4, 42, 'regular', 1, 3, '2027-02-23T19:00:00Z'),
		(6, 4, 42, 'regular', 2, 4, '2027-02-24T19:00:00Z'),
		(7, 4, 42, 'regular', 1, 4, NULL);
	INSERT INTO matches (id, season_id, matchday_id, team_a, team_b) VALUES (9, 3, 31, 1, 2);`

func dachResultStore(t *testing.T) *Store {
	t.Helper()
	s := open(t, filepath.Join(t.TempDir(), "test.db"))
	t.Cleanup(func() { s.Close() })
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(dachResultFixture)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return s
}

func i64(v int64) *int64 { return &v }

// bo3 is a table whose games are won in the order given, e.g. "aba".
func bo3(no int, a, b int64, games, outcome string) DachTable {
	t := DachTable{No: no, PlayerA: i64(a), PlayerB: i64(b), Outcome: outcome}
	for i, w := range games {
		t.Games = append(t.Games, DachGame{No: i + 1, Winner: string(w)})
	}
	return t
}

// A 2–1 in tables (one timed draw at 1–1), 6–3 in games.
func crowsBeatBears() []DachTable {
	return []DachTable{bo3(1, 11, 21, "aa", "a"), bo3(2, 12, 22, "abb", "b"), bo3(3, 13, 23, "ab", "draw"), bo3(4, 14, 24, "aa", "a")}
}

// Level: 2–2 in tables, 5–5 in games.
func levelDuel(a, b int64) []DachTable {
	return []DachTable{bo3(1, a+1, b+1, "aa", "a"), bo3(2, a+2, b+2, "bb", "b"), bo3(3, a+3, b+3, "aba", "a"), bo3(4, a+4, b+4, "abb", "b")}
}

// fromRoom is a room revision confirmed by each team's manager.
func fromRoom(t *testing.T, s *Store, match, rev int64, tables []DachTable) DachPublication {
	t.Helper()
	a, b := teamManagers(t, s, match)
	return DachPublication{MatchID: match, Source: DachFromRoom, SourceRevision: rev, Tables: tables, ConfirmedA: a, ConfirmedB: b}
}

// teamManagers are the managers of the match's teams; placeholders for a
// match that doesn't exist, which is refused before anyone's rights count.
func teamManagers(t *testing.T, s *Store, match int64) (a, b *int64) {
	t.Helper()
	var teamA, teamB int64
	err := s.db.QueryRow("SELECT team_a, team_b FROM matches WHERE id = ?", match).Scan(&teamA, &teamB)
	if errors.Is(err, sql.ErrNoRows) {
		return i64(-1), i64(-2)
	}
	if err != nil {
		t.Fatal(err)
	}
	manager := func(team int64) *int64 {
		var id int64
		if err := s.db.QueryRow(`SELECT tm.account_id FROM team_managers tm
			JOIN account_roles r ON r.account_id = tm.account_id AND r.role = 'manager'
			WHERE tm.team_id = ? ORDER BY tm.account_id LIMIT 1`, team).Scan(&id); err != nil {
			t.Fatalf("manager of team %d: %v", team, err)
		}
		return &id
	}
	return manager(teamA), manager(teamB)
}

func matchScore(t *testing.T, s *Store, match int64) string {
	t.Helper()
	var hasResult, published bool
	var a, b sql.NullInt64
	if err := s.db.QueryRow("SELECT has_result, published, score_a, score_b FROM matches WHERE id = ?", match).
		Scan(&hasResult, &published, &a, &b); err != nil {
		t.Fatal(err)
	}
	if !a.Valid {
		return fmt.Sprintf("result=%v published=%v", hasResult, published)
	}
	return fmt.Sprintf("result=%v published=%v %d–%d", hasResult, published, a.Int64, b.Int64)
}

func TestPublishDachResultScoresAtomicallyAndOnce(t *testing.T) {
	s := dachResultStore(t)
	ctx := context.Background()
	got, err := s.PublishDachResult(ctx, fromRoom(t, s, 1, 10, crowsBeatBears()))
	if err != nil {
		t.Fatal(err)
	}
	o := got.DachOutcome
	if !got.Changed || o.Revision != 1 || o.TablesA != 2 || o.TablesB != 1 || o.TablesDrawn != 1 || o.GamesA != 6 || o.GamesB != 3 ||
		o.Winner != "a" || o.DecidedBy != DachByTables || o.PointsA != 3 || o.PointsB != 0 {
		t.Fatalf("published %+v", got)
	}
	if m := matchScore(t, s, 1); m != "result=true published=true 2–1" {
		t.Errorf("match: %s", m)
	}
	var games, audits int
	s.db.QueryRow("SELECT count(*) FROM dach_result_games").Scan(&games)
	s.db.QueryRow("SELECT count(*) FROM audit_log WHERE action = 'match.dach_result'").Scan(&audits)
	if games != 9 || audits != 1 {
		t.Errorf("%d games, %d audit entries", games, audits)
	}

	// The room restarts and sends the same revision again, confirmed by deputies.
	again := fromRoom(t, s, 1, 10, crowsBeatBears())
	again.ConfirmedA = i64(102)
	if got, err := s.PublishDachResult(ctx, again); err != nil || got.Changed || got.Revision != 1 || got.Winner != "a" {
		t.Fatalf("repeat: %+v %v", got, err)
	}
	s.db.QueryRow("SELECT count(*) FROM audit_log WHERE action = 'match.dach_result'").Scan(&audits)
	if audits != 1 {
		t.Errorf("repeat audited: %d", audits)
	}

	aheadDrawn := crowsBeatBears()
	aheadDrawn[2] = bo3(3, 13, 23, "a", "draw")
	behindWon := crowsBeatBears()
	behindWon[2] = bo3(3, 13, 23, "a", "b")
	levelWon := crowsBeatBears()
	levelWon[2] = bo3(3, 13, 23, "ab", "a")
	for name, tc := range map[string]struct {
		p    DachPublication
		want error
	}{
		"other content, same revision": {fromRoom(t, s, 1, 10, append(crowsBeatBears()[:2:2], bo3(3, 13, 23, "aa", "a"), crowsBeatBears()[3])), ErrDachRevisionClash},
		"older revision":               {fromRoom(t, s, 1, 9, crowsBeatBears()), ErrDachStaleRevision},
		"unconfirmed":                  {DachPublication{MatchID: 1, Source: DachFromRoom, SourceRevision: 11, Tables: crowsBeatBears(), ConfirmedA: i64(100)}, ErrDachUnconfirmed},
		"legacy match":                 {fromRoom(t, s, 9, 1, crowsBeatBears()), ErrNotDACHMatch},
		"unknown match":                {fromRoom(t, s, 99, 1, crowsBeatBears()), ErrUnknownMatch},
		"a lead on time called a draw": {fromRoom(t, s, 2, 1, aheadDrawn), ErrInvalidDachResult},
		"level on time called a win":   {fromRoom(t, s, 2, 1, levelWon), ErrInvalidDachResult},
		"won from behind":              {fromRoom(t, s, 2, 1, behindWon), ErrInvalidDachResult},
		"game after the win":           {fromRoom(t, s, 2, 1, append(crowsBeatBears()[:3:3], bo3(4, 14, 24, "aab", "a"))), ErrInvalidDachResult},
		"player twice on one side":     {fromRoom(t, s, 2, 1, append(crowsBeatBears()[:3:3], bo3(4, 11, 24, "aa", "a"))), ErrInvalidDachResult},
		"three tables":                 {fromRoom(t, s, 2, 1, crowsBeatBears()[:3]), ErrInvalidDachResult},
		"league decider":               {fromRoom(t, s, 2, 1, append(levelDuel(30, 40), bo3(5, 31, 41, "a", "a"))), ErrDachDeciderStage},
		"room ruling":                  {DachPublication{MatchID: 4, Source: DachFromRoom, SourceRevision: 1, Tables: levelDuel(10, 30), Ruling: &DachRuling{"a", "x", 102}, ConfirmedA: i64(100), ConfirmedB: i64(101)}, ErrInvalidDachResult},
	} {
		if _, err := s.PublishDachResult(ctx, tc.p); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	if o, err := s.DachResultOutcome(ctx, 1); err != nil || o.Revision != 1 || o.TablesA != 2 {
		t.Errorf("after refusals: %+v %v", o, err)
	}
	if _, err := s.DachResultOutcome(ctx, 2); !errors.Is(err, ErrNoDachResult) {
		t.Errorf("match 2: %v", err)
	}
}

func TestDachTableAheadOnTimeIsWon(t *testing.T) {
	s := dachResultStore(t)
	tables := []DachTable{bo3(1, 11, 21, "aa", "a"), bo3(2, 12, 22, "bb", "b"), bo3(3, 13, 23, "b", "b"), bo3(4, 14, 24, "ab", "draw")}
	got, err := s.PublishDachResult(context.Background(), fromRoom(t, s, 1, 1, tables))
	if err != nil {
		t.Fatal(err)
	}
	if o := got.DachOutcome; o.TablesA != 1 || o.TablesB != 2 || o.TablesDrawn != 1 || o.GamesA != 3 || o.GamesB != 4 ||
		o.Winner != "b" || o.DecidedBy != DachByTables {
		t.Fatalf("published %+v", got)
	}
}

func TestDachResultCorrectionsAndReopening(t *testing.T) {
	s := dachResultStore(t)
	ctx := context.Background()
	if _, err := s.PublishDachResult(ctx, fromRoom(t, s, 1, 10, crowsBeatBears())); err != nil {
		t.Fatal(err)
	}
	// Table 3 was in fact won by the bears before time: 2–2 in tables, 6–4 in games.
	fixed := crowsBeatBears()
	fixed[2] = bo3(3, 13, 23, "abb", "b")
	correction := DachPublication{MatchID: 1, Source: DachFromAdmin, SourceRevision: 1, Tables: fixed, Reason: "Tisch 3 falsch gemeldet", By: i64(102)}
	got, err := s.PublishDachResult(ctx, correction)
	if err != nil || !got.Changed || got.Revision != 2 || got.TablesA != 2 || got.TablesB != 2 || got.Winner != "a" ||
		got.DecidedBy != DachByGames || got.GamesA != 6 || got.GamesB != 4 {
		t.Fatalf("correction: %+v %v", got, err)
	}
	if got, err := s.PublishDachResult(ctx, correction); err != nil || got.Changed || got.Revision != 2 {
		t.Fatalf("correction resent: %+v %v", got, err)
	}
	other := correction
	other.Tables = crowsBeatBears()
	if _, err := s.PublishDachResult(ctx, other); !errors.Is(err, ErrDachStaleRevision) {
		t.Errorf("correction from an outdated view: %v", err)
	}
	if _, err := s.PublishDachResult(ctx, DachPublication{MatchID: 1, Source: DachFromAdmin, SourceRevision: 2, Tables: fixed}); !errors.Is(err, ErrInvalidDachResult) {
		t.Errorf("correction without reason: %v", err)
	}

	if err := s.ReopenDachResult(ctx, 1, 1, "Einspruch", i64(102)); !errors.Is(err, ErrDachStaleRevision) {
		t.Errorf("reopen superseded: %v", err)
	}
	for range 2 {
		if err := s.ReopenDachResult(ctx, 1, 2, "Einspruch", i64(102)); err != nil {
			t.Fatal(err)
		}
	}
	// Neither a result nor a live room is left to show.
	if m := matchScore(t, s, 1); m != "result=false published=false" {
		t.Errorf("reopened match: %s", m)
	}
	if _, err := s.DachResultOutcome(ctx, 1); !errors.Is(err, ErrNoDachResult) {
		t.Errorf("reopened outcome: %v", err)
	}
	if rows, err := s.DachEloTables(ctx, 4, DachSeason4EloStages); err != nil || len(rows) != 0 {
		t.Errorf("reopened result rated: %v %v", rows, err)
	}
	// A room restart can't bring back what was reopened.
	if _, err := s.PublishDachResult(ctx, fromRoom(t, s, 1, 10, crowsBeatBears())); !errors.Is(err, ErrDachStaleRevision) {
		t.Errorf("reopened revision resent: %v", err)
	}
	got, err = s.PublishDachResult(ctx, fromRoom(t, s, 1, 25, fixed))
	if err != nil || !got.Changed || got.Revision != 3 {
		t.Fatalf("republished: %+v %v", got, err)
	}
	if m := matchScore(t, s, 1); m != "result=true published=true 2–2" {
		t.Errorf("republished match: %s", m)
	}
	var revisions, current int
	s.db.QueryRow("SELECT count(*), count(*) FILTER (WHERE superseded_at IS NULL) FROM dach_results WHERE match_id = 1").Scan(&revisions, &current)
	if revisions != 3 || current != 1 {
		t.Errorf("%d revisions, %d current", revisions, current)
	}
}

func TestDachKnockoutDeciders(t *testing.T) {
	s := dachResultStore(t)
	ctx := context.Background()

	// Semifinal, crows vs foxes: level, so the captains' Bo1 decides.
	if _, err := s.PublishDachResult(ctx, fromRoom(t, s, 3, 5, levelDuel(10, 40))); !errors.Is(err, league.ErrCaptainDeciderNeeded) {
		t.Errorf("level semi without decider: %v", err)
	}
	won := append(crowsBeatBears()[:0:0], bo3(1, 11, 41, "aa", "a"), bo3(2, 12, 42, "aa", "a"), bo3(3, 13, 43, "bb", "b"), bo3(4, 14, 44, "aa", "a"))
	if _, err := s.PublishDachResult(ctx, fromRoom(t, s, 3, 5, append(won, bo3(5, 11, 41, "b", "b")))); !errors.Is(err, ErrInvalidDachResult) {
		t.Errorf("decider in a decided semi: %v", err)
	}
	got, err := s.PublishDachResult(ctx, fromRoom(t, s, 3, 6, append(levelDuel(10, 40), bo3(5, 11, 41, "b", "b"))))
	if err != nil || got.Winner != "b" || got.DecidedBy != DachByCaptain || got.PointsA+got.PointsB != 0 {
		t.Fatalf("semi: %+v %v", got, err)
	}
	if w, err := s.DachDuelWinner(ctx, 3); err != nil || w != "b" {
		t.Errorf("semi winner %q %v", w, err)
	}
	if want, _ := league.ChampionshipDuelWinner(league.Duel{TeamA: "crows", TeamB: "foxes", Tables: []league.TableResult{
		{GamesA: 2, Winner: league.SideA}, {GamesB: 2, Winner: league.SideB}, {GamesA: 2, GamesB: 1, Winner: league.SideA},
		{GamesA: 1, GamesB: 2, Winner: league.SideB}}}, league.SideB); string(want) != got.Winner {
		t.Errorf("league package says %q", want)
	}

	// Relegation, crows vs ducks: level, so it waits for the league's ruling.
	if _, err := s.PublishDachResult(ctx, fromRoom(t, s, 4, 3, append(levelDuel(10, 30), bo3(5, 11, 31, "a", "a")))); !errors.Is(err, ErrDachDeciderStage) {
		t.Errorf("relegation decider: %v", err)
	}
	got, err = s.PublishDachResult(ctx, fromRoom(t, s, 4, 3, levelDuel(10, 30)))
	if err != nil || got.Winner != "" || !got.AwaitingRuling() {
		t.Fatalf("relegation: %+v %v", got, err)
	}
	if _, err := s.DachDuelWinner(ctx, 4); !errors.Is(err, league.ErrOfficialRulingNeeded) {
		t.Errorf("unruled winner: %v", err)
	}
	if _, err := s.RecordDachRuling(ctx, 4, 1, DachRuling{Winner: "b"}); !errors.Is(err, ErrInvalidDachResult) {
		t.Errorf("ruling without note: %v", err)
	}
	if _, err := s.RecordDachRuling(ctx, 4, 2, DachRuling{"b", "Ligaleitung, Beschluss 3/27", 102}); !errors.Is(err, ErrDachStaleRevision) {
		t.Errorf("ruling on a missing revision: %v", err)
	}
	ruling := DachRuling{"b", "Ligaleitung, Beschluss 3/27", 102}
	for range 2 {
		o, err := s.RecordDachRuling(ctx, 4, 1, ruling)
		if err != nil || o.Winner != "b" || o.DecidedBy != DachByRuling {
			t.Fatalf("ruling: %+v %v", o, err)
		}
	}
	if _, err := s.RecordDachRuling(ctx, 4, 1, DachRuling{"a", "anders", 102}); !errors.Is(err, ErrDachRulingRecorded) {
		t.Errorf("second ruling: %v", err)
	}
	if w, err := s.DachDuelWinner(ctx, 4); err != nil || w != "b" {
		t.Errorf("ruled winner %q %v", w, err)
	}
	// The room resending its revision keeps the ruling.
	if got, err := s.PublishDachResult(ctx, fromRoom(t, s, 4, 3, levelDuel(10, 30))); err != nil || got.Changed || got.Winner != "b" {
		t.Errorf("resent after ruling: %+v %v", got, err)
	}
	// An admin may also rule in a correction; a ruling never decides a decided duel.
	corr := DachPublication{MatchID: 4, Source: DachFromAdmin, SourceRevision: 1, Tables: levelDuel(10, 30),
		Ruling: &DachRuling{"a", "Neu entschieden", 102}, Reason: "Beschluss revidiert", By: i64(102)}
	if got, err := s.PublishDachResult(ctx, corr); err != nil || got.Winner != "a" || got.DecidedBy != DachByRuling {
		t.Errorf("ruling correction: %+v %v", got, err)
	}
	if _, err := s.PublishDachResult(ctx, DachPublication{MatchID: 4, Source: DachFromAdmin, SourceRevision: 2,
		Tables: crowsBeatBears()[:0], NoShow: "a", Ruling: &DachRuling{"a", "x", 102}, Reason: "x", By: i64(102)}); !errors.Is(err, ErrDachRulingNotTied) {
		t.Errorf("ruling on a no-show: %v", err)
	}
	if _, err := s.PublishDachResult(ctx, fromRoom(t, s, 1, 1, crowsBeatBears())); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordDachRuling(ctx, 1, 1, ruling); !errors.Is(err, ErrDachRulingNotTied) {
		t.Errorf("ruling on a league duel: %v", err)
	}
}

func TestDachResultsFeedEloAndStandings(t *testing.T) {
	s := dachResultStore(t)
	ctx := context.Background()
	// Ole (15) plays table 4 for the crows without a roster spot.
	m1 := crowsBeatBears()
	m1[3] = bo3(4, 15, 24, "aa", "a")
	m2 := []DachTable{bo3(1, 31, 41, "aa", "a"), bo3(2, 32, 42, "aa", "a"), bo3(3, 33, 43, "", "draw"), bo3(4, 34, 44, "bb", "b")}
	// Table 2 conceded after a game each: the bears score it 2–1.
	m6 := []DachTable{bo3(1, 21, 41, "aa", "a"), {No: 2, PlayerA: i64(22), PlayerB: i64(42), Games: []DachGame{{1, "a", "a"}, {2, "b", "b"}}, Outcome: "a", Forfeit: "b"},
		bo3(3, 23, 43, "bb", "b"), bo3(4, 24, 44, "aa", "a")}
	for _, p := range []DachPublication{
		fromRoom(t, s, 1, 10, m1), fromRoom(t, s, 2, 4, m2), fromRoom(t, s, 6, 8, m6),
		{MatchID: 5, Source: DachFromRoom, SourceRevision: 2, NoShow: "b", By: i64(102)},
		fromRoom(t, s, 3, 6, append(levelDuel(10, 40), bo3(5, 11, 41, "b", "b"))),
		fromRoom(t, s, 4, 3, levelDuel(10, 30)),
	} {
		if _, err := s.PublishDachResult(ctx, p); err != nil {
			t.Fatalf("match %d: %v", p.MatchID, err)
		}
	}

	rows, err := s.DachEloTables(ctx, 4, DachSeason4EloStages)
	if err != nil {
		t.Fatal(err)
	}
	// Every stage, relegation and semifinal included (its captains' Bo1 too, for
	// elo to leave out); the no-show has no tables.
	deciders, relegation := 0, 0
	for _, r := range rows {
		if r.Kind == elo.KindCaptainDecider {
			deciders++
		}
		if r.Duel == 4 {
			relegation++
		}
	}
	if len(rows) != 21 || deciders != 1 || relegation != 4 {
		t.Fatalf("%d rows, %d deciders, %d relegation tables", len(rows), deciders, relegation)
	}
	ratings, err := elo.ReplayBo3(elo.Config{Start: 1000, K: 20}, rows)
	if err != nil {
		t.Fatal(err)
	}
	if r := ratings[33]; r == nil || r.Draws != 1 || r.Games != 2 {
		t.Errorf("timed draw at 0–0, then the relegation: %+v", r)
	}
	if r := ratings[15]; r == nil || r.Wins != 1 || r.Games != 1 {
		t.Errorf("Ole: %+v", r)
	}
	// The table conceded after a game each is never rated.
	if ratings[22].Games != 1 || ratings[42].Games != 2 {
		t.Errorf("forfeit rated: %+v %+v", ratings[22], ratings[42])
	}
	// Semifinal: four tables; relegation: four more; league: one.
	if r := ratings[11]; r.Games != 3 {
		t.Errorf("p11: %+v", r)
	}
	if games, err := elo.Bo3Games(rows[:4]); err != nil || len(games) != 4 {
		t.Errorf("first duel: %v %v", games, err)
	}

	players, err := s.DachSeasonPlayers(ctx, 4, DachSeason4EloStages)
	if err != nil {
		t.Fatal(err)
	}
	var ole *SeasonPlayer
	for i := range players {
		if players[i].ID == 15 {
			ole = &players[i]
		}
	}
	if len(players) != 17 || ole == nil || ole.Team.Slug != "crows" {
		t.Errorf("%d players, Ole %+v", len(players), ole)
	}

	tables, held, err := s.DachStandings(ctx, 4, league.DACH2027Policy{})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(held) != "[{5 1 crows ducks no_show_margin}]" {
		t.Errorf("held %v", held)
	}
	got := ""
	for _, r := range tables[0].Rows {
		got += fmt.Sprintf("%d %s %dP %d:%d/%d %d:%d; ", r.Rank, r.Team.Slug, r.Points, r.TableWins, r.TableLosses, r.TableDraws, r.GameWins, r.GameLosses)
	}
	if got != "1 crows 3P 2:1/1 6:3; 2 ducks 3P 2:1/1 4:2; 3 bears 3P 4:3/1 9:9; 4 foxes 0P 2:5/1 5:10; " {
		t.Errorf("standings: %s", got)
	}
	tables, held, err = s.DachStandings(ctx, 4, league.DACH2027Policy{NoShow: &league.NoShowScore{Tables: 3, Games: 6}})
	if err != nil || len(held) != 0 || tables[0].Rows[0].Team.Slug != "crows" || tables[0].Rows[0].Points != 6 {
		t.Errorf("with a no-show margin: %+v %v %v", tables, held, err)
	}
}

func TestDachConcededTableScoresTwoGamesForTheOpponent(t *testing.T) {
	s := dachResultStore(t)
	ctx := context.Background()
	rev := 0
	for _, by := range []string{"b", "a"} {
		for _, tc := range []struct {
			played       string
			rawA, rawB   int
			wantA, wantB int
		}{
			{"", 0, 0, 2, 0},
			{"a", 1, 0, 2, 0},
			{"b", 0, 1, 2, 1},
			{"ab", 1, 1, 2, 1},
		} {
			wantA, wantB, winner := tc.wantA, tc.wantB, "a"
			if by == "a" {
				wantA, wantB, winner = tc.rawA, 2, "b"
			}
			name := fmt.Sprintf("conceded by %s after %q", by, tc.played)
			conceded := bo3(4, 14, 24, tc.played, otherSide(by))
			conceded.Forfeit = by
			// Tables 1–3 make 2–1 and 4–2 in games for the crows.
			tables := []DachTable{bo3(1, 11, 21, "aa", "a"), bo3(2, 12, 22, "bb", "b"), bo3(3, 13, 23, "aba", "a"), conceded}
			got, err := s.PublishDachResult(ctx, DachPublication{MatchID: 1, Source: DachFromAdmin, SourceRevision: int64(rev),
				Tables: tables, Reason: "Aufgabe an Tisch 4", By: i64(102)})
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			rev = got.Revision
			tablesA := 2
			if winner == "a" {
				tablesA = 3
			}
			if got.GamesA != 4+wantA || got.GamesB != 3+wantB || got.TablesA != tablesA || got.TablesA+got.TablesB != 4 {
				t.Errorf("%s: outcome %+v, want games %d–%d", name, got.DachOutcome, 4+wantA, 3+wantB)
			}
			stored, err := s.DachResultOutcome(ctx, 1)
			if err != nil || stored.GamesA != got.GamesA || stored.GamesB != got.GamesB {
				t.Errorf("%s: stored %+v, %v", name, stored, err)
			}
			if raw := rows(t, s, `SELECT t.status || ' ' || t.games_a || '–' || t.games_b || ' ' || t.forfeit || ' ' ||
					(SELECT count(*) FROM dach_result_games g WHERE g.result_id = r.id AND g.table_no = 4)
				FROM dach_results r JOIN dach_result_tables t ON t.result_id = r.id AND t.table_no = 4
				WHERE r.match_id = 1 AND r.superseded_at IS NULL`); raw != fmt.Sprintf("forfeit %d–%d %s %d", tc.rawA, tc.rawB, by, len(tc.played)) {
				t.Errorf("%s: stored table %s", name, raw)
			}

			elos, err := s.DachEloTables(ctx, 4, DachSeason4EloStages)
			if err != nil || len(elos) != 4 || elos[3].Status != elo.StatusForfeit || elos[3].GamesA != tc.rawA || elos[3].GamesB != tc.rawB {
				t.Errorf("%s: elo rows %+v, %v", name, elos, err)
			}
			if ratings, err := elo.ReplayBo3(elo.Config{Start: 1000, K: 20}, elos); err != nil || ratings[14] != nil || ratings[24] != nil {
				t.Errorf("%s: the conceded table is rated: %v", name, err)
			}

			standings, _, err := s.DachStandings(ctx, 4, league.DefaultDACH2027Policy())
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range standings[0].Rows {
				switch r.Team.Slug {
				case "crows":
					if r.GameWins != 4+wantA || r.GameLosses != 3+wantB || r.TableWins != tablesA {
						t.Errorf("%s: crows %+v", name, r)
					}
				case "bears":
					if r.GameWins != 3+wantB || r.GameLosses != 4+wantA || r.NoShows != 0 {
						t.Errorf("%s: bears %+v", name, r)
					}
				}
			}
		}
	}
	if rev != 8 {
		t.Errorf("%d revisions, want 8 corrections", rev)
	}
}
