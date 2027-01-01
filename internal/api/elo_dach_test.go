package api

import (
	"context"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"inkwell/internal/elo"
	"inkwell/internal/store"
)

func ptrTo[T any](v T) *T { return &v }

func dachBo3(no int, a, b int64, games, outcome string) store.DachTable {
	t := store.DachTable{No: no, PlayerA: &a, PlayerB: &b, Outcome: outcome}
	for i, w := range games {
		t.Games = append(t.Games, store.DachGame{No: i + 1, Winner: string(w)})
	}
	return t
}

// A dach2027 season rates each individual Bo3 once, the final included: a
// timed draw is half; the games inside a Bo3, the captains' Bo1 and a table
// conceded after play don't count.
func TestEloRankingDACH2027(t *testing.T) {
	a, s := newTestAPI(t)
	exec(t, s, `
		INSERT INTO accounts (id, email) VALUES (100, 'a@x.test'), (101, 'b@x.test');
		INSERT INTO seasons (id, name, starts_on, is_current, start_elo, k_factor, competition_format, elo_includes_playoffs, elo_prizes)
			VALUES (4, 'Saison 4', '2027-02-15', 1, 1000, 20, 'dach2027', 1, '[25,15,10]');
		INSERT INTO teams (id, slug, name) VALUES (1, 'crows', 'Crows'), (2, 'bears', 'Bears');
		INSERT INTO account_roles (account_id, role) VALUES (100, 'manager'), (101, 'manager');
		INSERT INTO team_managers (team_id, account_id, added_at) VALUES (1, 100, '2027-01-01T00:00:00Z'), (2, 101, '2027-01-01T00:00:00Z');
		INSERT INTO season_teams (season_id, team_id, division) VALUES (4, 1, 1), (4, 2, 1);
		INSERT INTO players (id, slug, name) VALUES (11, 'p11', 'P11'), (12, 'p12', 'P12'), (13, 'p13', 'P13'), (14, 'p14', 'P14'),
			(15, 'ole', 'Ole'), (21, 'p21', 'P21'), (22, 'p22', 'P22'), (23, 'p23', 'P23'), (24, 'p24', 'P24');
		INSERT INTO rosters (season_id, player_id, team_id) VALUES (4, 11, 1), (4, 12, 1), (4, 13, 1), (4, 14, 1),
			(4, 21, 2), (4, 22, 2), (4, 23, 2), (4, 24, 2);
		INSERT INTO matchdays (id, season_id, no) VALUES (41, 4, 1);
		INSERT INTO matches (id, season_id, matchday_id, stage, team_a, team_b, scheduled_at) VALUES
			(1, 4, 41, 'regular', 1, 2, '2027-02-16T19:00:00Z'),
			(2, 4, NULL, 'final', 1, 2, '2027-11-28T15:00:00Z');`)
	ctx := context.Background()
	confirmed := func(match, rev int64, tables ...store.DachTable) store.DachPublication {
		return store.DachPublication{MatchID: match, Source: store.DachFromRoom, SourceRevision: rev, Tables: tables,
			ConfirmedA: ptrTo(int64(100)), ConfirmedB: ptrTo(int64(101))}
	}
	forfeit := store.DachTable{No: 4, PlayerA: ptrTo(int64(14)), PlayerB: ptrTo(int64(24)), Outcome: "b", Forfeit: "a",
		Games: []store.DachGame{{No: 1, Winner: "a"}}}
	for _, p := range []store.DachPublication{
		confirmed(1, 7, dachBo3(1, 11, 21, "aba", "a"), dachBo3(2, 15, 22, "ab", "draw"), dachBo3(3, 13, 23, "b", "b"), forfeit),
		// The final, level 2–2 and 4–4, goes to the captains: never rated.
		confirmed(2, 3, dachBo3(1, 11, 21, "aa", "a"), dachBo3(2, 12, 22, "bb", "b"), dachBo3(3, 13, 23, "aa", "a"),
			dachBo3(4, 14, 24, "bb", "b"), dachBo3(5, 11, 21, "b", "b")),
	} {
		if _, err := s.PublishDachResult(ctx, p); err != nil {
			t.Fatal(err)
		}
	}

	resp := getJSON[eloResponse](t, a, "/api/public/elo")
	if resp.Format != "dach2027" || resp.RatingMethod != "bo3" {
		t.Fatalf("header %+v", resp)
	}
	// The 2027 concept has no prize pool, whatever the season still has stored.
	if first := resp.Divisions[0].Players[0]; resp.Prizes != nil || first.Prize != nil {
		t.Errorf("prizes %v, first place %v", resp.Prizes, first.Prize)
	}
	byslug := map[string]eloPlayer{}
	for _, p := range resp.Divisions[0].Players {
		byslug[p.Slug] = p
	}
	// P11 beats P21 in duel 1 (1010 to 990), then again in the final.
	p11 := 1010 + 20*(1-expected(1010, 990))
	if p := byslug["p11"]; p.Elo != int(math.Round(p11)) || p.Games != 2 || p.Wins != 2 {
		t.Errorf("p11 %+v, want %.1f", p, p11)
	}
	if p := byslug["ole"]; p.Elo != 1000 || p.Games != 1 || p.Draws != 1 || p.TeamSlug != "crows" {
		t.Errorf("Ole, unrostered, drew: %+v", p)
	}
	if p := byslug["p14"]; p.Games != 1 || p.Losses != 1 {
		t.Errorf("p14 conceded in duel 1, lost the final: %+v", p)
	}
	if len(byslug) != 9 {
		t.Errorf("%d players", len(byslug))
	}
	if q := resp.Qualifier; q == nil || q.Status != "none" || q.Provisional || q.Tournaments != 0 {
		t.Errorf("no qualifier rated: %+v", q)
	}

	// Legacy responses keep their shape.
	rec := get(t, a, "/api/public/elo?season=4")
	exec(t, s, `UPDATE seasons SET is_current = 0 WHERE id = 4;
		INSERT INTO seasons (id, name, starts_on, is_current) VALUES (3, 'Saison 3', '2026-09-01', 1);`)
	legacy := get(t, a, "/api/public/elo?season=3").Body.String()
	if !strings.Contains(rec.Body.String(), `"ratingMethod":"bo3"`) || strings.Contains(legacy, "ratingMethod") ||
		strings.Contains(legacy, `"format"`) || strings.Contains(legacy, `"qualifier":`) {
		t.Errorf("legacy response: %s", legacy)
	}
}

// Season 4 rates the February qualifier (tournament 9 of Season 3, rated for
// Season 4) before its league: Bears (participant 91) play Ducks (92), who
// aren't in Season 4, and Hawks (93, Division 2) play Crows (94).
const dachQualifierEloFixture = `
	INSERT INTO accounts (id, email) VALUES (100, 'a@x.test'), (101, 'b@x.test');
	INSERT INTO seasons (id, name, starts_on, is_current) VALUES (3, 'Saison 3', '2026-09-01', 0);
	INSERT INTO seasons (id, name, starts_on, is_current, start_elo, k_factor, competition_format, elo_includes_playoffs)
		VALUES (4, 'Saison 4', '2027-02-15', 1, 1000, 20, 'dach2027', 0);
	INSERT INTO teams (id, slug, name) VALUES (1, 'crows', 'Crows'), (2, 'bears', 'Bears'), (3, 'ducks', 'Ducks'), (4, 'hawks', 'Hawks');
	INSERT INTO account_roles (account_id, role) VALUES (100, 'manager'), (101, 'manager');
	INSERT INTO team_managers (team_id, account_id, added_at) VALUES (1, 100, '2027-01-01T00:00:00Z'), (2, 101, '2027-01-01T00:00:00Z');
	INSERT INTO season_teams (season_id, team_id, division) VALUES (4, 1, 1), (4, 2, 1), (4, 4, 2);
	INSERT INTO players (id, slug, name) VALUES (11, 'p11', 'P11'), (12, 'p12', 'P12'), (13, 'p13', 'P13'), (14, 'p14', 'P14'),
		(21, 'p21', 'P21'), (22, 'p22', 'P22'), (23, 'p23', 'P23'), (24, 'p24', 'P24'),
		(31, 'p31', 'P31'), (32, 'p32', 'P32'), (41, 'p41', 'P41');
	INSERT INTO rosters (season_id, player_id, team_id) VALUES (4, 11, 1), (4, 12, 1), (4, 13, 1), (4, 14, 1),
		(4, 21, 2), (4, 22, 2), (4, 23, 2), (4, 24, 2);
	INSERT INTO matchdays (id, season_id, no) VALUES (41, 4, 1);
	INSERT INTO matches (id, season_id, matchday_id, stage, team_a, team_b, scheduled_at) VALUES
		(1, 4, 41, 'regular', 1, 2, '2027-02-16T19:00:00Z');
	INSERT INTO tournaments (id, season_id, slug, name, rounds_total, status, created_at, competition_format, rating_season_id)
		VALUES (9, 3, 'quali-2027', 'Qualifikation 2027', 3, 'running', '2027-01-01T00:00:00Z', 'dach2027', 4);
	INSERT INTO participants (id, tournament_id, team_id, seed, created_at) VALUES
		(91, 9, 2, 1, '2027-01-01T00:00:00Z'), (92, 9, 3, 2, '2027-01-01T00:00:00Z'),
		(93, 9, 4, 3, '2027-01-01T00:00:00Z'), (94, 9, 1, 4, '2027-01-01T00:00:00Z');
	INSERT INTO t_roster (participant_id, player_id, added_at) VALUES
		(91, 21, '2027-01-01T00:00:00Z'), (91, 22, '2027-01-01T00:00:00Z'), (92, 31, '2027-01-01T00:00:00Z'),
		(92, 32, '2027-01-01T00:00:00Z'), (93, 41, '2027-01-01T00:00:00Z'), (94, 11, '2027-01-01T00:00:00Z');
	INSERT INTO rounds (tournament_id, no, started_at) VALUES (9, 1, '2027-02-06T10:00:00Z'), (9, 2, '2027-02-06T12:00:00Z');
	INSERT INTO t_pairings (id, tournament_id, round_no, table_no, a_participant, b_participant, games_a, games_b, status) VALUES
		(1, 9, 1, 1, 91, 92, 2, 0, 'confirmed'),
		(2, 9, 1, 2, 93, 94, 1, 1, 'confirmed');`

func dachQualifierEloAPI(t *testing.T) (*API, *store.Store) {
	t.Helper()
	a, s := newTestAPI(t)
	exec(t, s, dachQualifierEloFixture)
	ctx := context.Background()
	if _, err := s.PublishDachResult(ctx, store.DachPublication{MatchID: 1, Source: store.DachFromRoom, SourceRevision: 1,
		Tables: []store.DachTable{dachBo3(1, 11, 21, "aa", "a"), dachBo3(2, 12, 22, "aa", "a"), dachBo3(3, 13, 23, "bb", "b"),
			dachBo3(4, 14, 24, "bb", "b")}, ConfirmedA: ptrTo(int64(100)), ConfirmedB: ptrTo(int64(101))}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 2, 6, 14, 0, 0, 0, time.UTC)
	for _, e := range []store.QualifierBo3Entry{
		{Tournament: 9, Pairing: 1, Tables: []store.QualifierBo3Table{
			{Table: 1, Kind: elo.KindTable, Status: elo.StatusCompleted, PlayerA: 21, PlayerB: 31, GamesA: 2, GamesB: 1, Winner: elo.OutcomeA},
			{Table: 2, Kind: elo.KindTable, Status: elo.StatusForfeit, PlayerA: 22, PlayerB: 32, ForfeitBy: "b"},
		}},
		{Tournament: 9, Pairing: 2, Tables: []store.QualifierBo3Table{
			{Table: 1, Kind: elo.KindTable, Status: elo.StatusCompleted, PlayerA: 41, PlayerB: 11, GamesA: 1, GamesB: 1, Winner: elo.OutcomeDraw},
		}},
	} {
		if _, _, err := s.SubmitQualifierBo3s(ctx, e, nil, now); err != nil {
			t.Fatal(err)
		}
	}
	return a, s
}

func eloBySlug(resp eloResponse) map[string]eloPlayer {
	out := map[string]eloPlayer{}
	for _, d := range resp.Divisions {
		for _, p := range d.Players {
			out[p.Slug] = p
		}
	}
	return out
}

func TestEloRankingDACH2027RatesQualifierBo3s(t *testing.T) {
	a, _ := dachQualifierEloAPI(t)
	resp := getJSON[eloResponse](t, a, "/api/public/elo")
	if q := resp.Qualifier; q == nil || q.Status != "rated" || !q.Provisional || q.Tournaments != 1 || len(q.MissingPairings) != 0 {
		t.Fatalf("qualifier %+v", q)
	}
	if !resp.IncludesPlayoffs {
		t.Error("dach2027 rates semifinals and final whatever elo_includes_playoffs says")
	}
	var divs []int
	for _, d := range resp.Divisions {
		divs = append(divs, d.DivisionNo)
	}
	if !slices.Equal(divs, []int{1, 2, 0}) || resp.Divisions[2].Division != "Qualifikation" {
		t.Fatalf("divisions %+v", resp.Divisions)
	}
	by := eloBySlug(resp)
	// The qualifier first: P21 beats P31 (1010), P11 draws P41 (1000); then
	// P11 beats P21 in the league.
	p21 := 1010 + 20*(0-expected(1010, 1000))
	if p := by["p21"]; p.Elo != int(math.Round(p21)) || p.Games != 2 || p.Wins != 1 || p.Losses != 1 {
		t.Errorf("p21 %+v, want %.1f", p, p21)
	}
	if p := by["p11"]; p.Games != 2 || p.Wins != 1 || p.Draws != 1 {
		t.Errorf("p11 %+v", p)
	}
	if p := by["p31"]; p.Elo != 990 || p.Games != 1 || p.TeamSlug != "ducks" || p.DivisionNo != 0 || p.Prize != nil {
		t.Errorf("qualifier-only p31 %+v", p)
	}
	if p := by["p41"]; p.Elo != 1000 || p.Draws != 1 || p.TeamSlug != "hawks" || p.DivisionNo != 2 {
		t.Errorf("qualifier-only p41, whose team is in Division 2: %+v", p)
	}
	if p := by["p22"]; p.Games != 1 || p.Losses != 1 {
		t.Errorf("p22's qualifier forfeit isn't rated, the league loss is: %+v", p)
	}
	if _, ok := by["p32"]; ok {
		t.Error("p32 only forfeited and isn't listed")
	}
}

func TestEloRankingDACH2027FlagsMissingQualifierBo3s(t *testing.T) {
	a, s := dachQualifierEloAPI(t)
	exec(t, s, `INSERT INTO t_pairings (id, tournament_id, round_no, table_no, a_participant, b_participant, games_a, games_b, status)
		VALUES (3, 9, 2, 1, 93, 92, 2, 1, 'confirmed')`)
	resp := getJSON[eloResponse](t, a, "/api/public/elo")
	if q := resp.Qualifier; q == nil || q.Status != "missing" || !slices.Equal(q.MissingPairings, []int64{3}) {
		t.Fatalf("qualifier %+v", q)
	}
	by := eloBySlug(resp)
	if p := by["p21"]; p.Elo != 990 || p.Games != 1 {
		t.Errorf("p21 rated on the league alone: %+v", p)
	}
	for _, slug := range []string{"p31", "p41"} {
		if _, ok := by[slug]; ok {
			t.Errorf("%s played only the qualifier left out", slug)
		}
	}
	for _, d := range resp.Divisions {
		if d.DivisionNo == 0 {
			t.Errorf("qualifier division %+v", d)
		}
	}
}

func TestEloRankingDACH2027FlagsInvalidQualifierBo3s(t *testing.T) {
	a, s := dachQualifierEloAPI(t)
	// Entered before capture evidence existed, naming a player who isn't on
	// the Ducks' roster.
	exec(t, s, `INSERT INTO t_pairings (id, tournament_id, round_no, table_no, a_participant, b_participant, games_a, games_b, status)
			VALUES (3, 9, 2, 1, 93, 92, 2, 0, 'confirmed');
		INSERT INTO qualifier_bo3_submissions (id, pairing_id, revision, base_revision, digest, entered_at)
			VALUES (900, 3, 1, 0, 'legacy', '2027-02-06T14:00:00Z');
		INSERT INTO qualifier_bo3_tables (submission_id, table_no, kind, status, player_a, player_b, games_a, games_b, outcome)
			VALUES (900, 1, 'table', 'completed', 41, 11, 2, 0, 'a');`)
	resp := getJSON[eloResponse](t, a, "/api/public/elo")
	if q := resp.Qualifier; q == nil || q.Status != "invalid" {
		t.Fatalf("qualifier %+v", q)
	}
	if p := eloBySlug(resp)["p21"]; p.Games != 1 {
		t.Errorf("p21 rated on the league alone: %+v", p)
	}
}
