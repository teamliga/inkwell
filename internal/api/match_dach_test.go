package api

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"inkwell/internal/store"
)

func dachTableLine(tb matchTable) string {
	games := ""
	for _, g := range tb.Games {
		games += g.Winner
	}
	name := func(s tableSide) string {
		if s.Player == nil {
			return "-"
		}
		return *s.Player
	}
	forfeit := ""
	if tb.Forfeit != nil {
		forfeit = " forfeit " + *tb.Forfeit
	}
	return fmt.Sprintf("%d decider=%v %s %d:%d %s [%s] %s%s", tb.Tisch, tb.IsDecider, name(tb.A), tb.A.Wins, tb.B.Wins, name(tb.B),
		games, tb.Outcome, forfeit)
}

func scoreOf(r matchDetailResponse) string {
	if r.ScoreA == nil {
		return "–"
	}
	w := "-"
	if r.Winner != nil {
		w = *r.Winner
	}
	return fmt.Sprintf("%d:%d %s", *r.ScoreA, *r.ScoreB, w)
}

// The public match page of a duel shows its current published revision: four
// Bo3s with timed draws and conceded tables, a no-show's 4:0 without tables,
// a captains' decider and a relegation duel awaiting the league's ruling. A
// reopened result, or a stale score on the match row, shows nothing.
func TestMatchDetailDACH2027(t *testing.T) {
	a, s := newTestAPI(t)
	exec(t, s, `
		INSERT INTO accounts (id, email) VALUES (100, 'a@x.test');
		INSERT INTO account_roles (account_id, role) VALUES (100, 'admin');
		INSERT INTO seasons (id, name, starts_on, is_current, competition_format)
			VALUES (4, 'Saison 4', '2027-02-15', 1, 'dach2027');
		INSERT INTO teams (id, slug, name) VALUES (1, 'crows', 'Crows'), (2, 'bears', 'Bears'), (3, 'ducks', 'Ducks'), (4, 'foxes', 'Foxes');
		INSERT INTO season_teams (season_id, team_id, division) VALUES (4, 1, 1), (4, 2, 1), (4, 3, 1), (4, 4, 1);
		INSERT INTO players (id, slug, name) VALUES (11, 'p11', 'P11'), (12, 'p12', 'P12'), (13, 'p13', 'P13'), (14, 'p14', 'P14'),
			(21, 'p21', 'P21'), (22, 'p22', 'P22'), (23, 'p23', 'P23'), (24, 'p24', 'P24'),
			(31, 'p31', 'P31'), (32, 'p32', 'P32'), (33, 'p33', 'P33'), (34, 'p34', 'P34'),
			(41, 'p41', 'P41'), (42, 'p42', 'P42'), (43, 'p43', 'P43'), (44, 'p44', 'P44');
		INSERT INTO rosters (season_id, player_id, team_id) VALUES (4, 11, 1), (4, 12, 1), (4, 13, 1), (4, 14, 1),
			(4, 21, 2), (4, 22, 2), (4, 23, 2), (4, 24, 2), (4, 31, 3), (4, 32, 3), (4, 33, 3), (4, 34, 3),
			(4, 41, 4), (4, 42, 4), (4, 43, 4), (4, 44, 4);
		INSERT INTO matchdays (id, season_id, no) VALUES (41, 4, 1);
		INSERT INTO matches (id, season_id, matchday_id, stage, team_a, team_b, scheduled_at) VALUES
			(1, 4, 41, 'regular', 1, 2, '2027-02-16T19:00:00Z'),
			(2, 4, 41, 'regular', 3, 4, '2027-02-16T19:00:00Z'),
			(3, 4, NULL, 'semi1', 1, 4, '2027-11-27T15:00:00Z'),
			(4, 4, NULL, 'div1_relegation', 1, 3, '2027-02-07T15:00:00Z'),
			(5, 4, 41, 'regular', 2, 4, '2027-02-17T19:00:00Z');
		INSERT INTO seasons (id, name, starts_on) VALUES (3, 'Saison 3', '2026-09-01');
		INSERT INTO season_teams (season_id, team_id, division) VALUES (3, 1, 1), (3, 2, 1);
		INSERT INTO matchdays (id, season_id, no) VALUES (31, 3, 1);
		INSERT INTO matches (id, season_id, matchday_id, team_a, team_b, published, has_result) VALUES (9, 3, 31, 1, 2, 1, 1);
		INSERT INTO pairings (match_id, table_no, player_a, player_b) VALUES (9, 1, 11, 21);
		INSERT INTO deck_submissions (id, match_id, team_id, slot, player_id, name, inks, list) VALUES
			(501, 1, 1, 1, 11, 'Played', 'amber_ruby', '4 A'),
			(502, 1, 1, 5, 12, 'Spare', 'sapphire_steel', '4 B');`)
	ctx := context.Background()
	by := ptrTo(int64(100))
	level := func(a, b int64) []store.DachTable {
		return []store.DachTable{dachBo3(1, a+1, b+1, "aa", "a"), dachBo3(2, a+2, b+2, "bb", "b"),
			dachBo3(3, a+3, b+3, "aba", "a"), dachBo3(4, a+4, b+4, "abb", "b")}
	}
	played := dachBo3(1, 11, 21, "aa", "a")
	played.DeckA = ptrTo(int64(501))
	for _, p := range []store.DachPublication{
		{MatchID: 1, Source: store.DachFromAdmin, Reason: "Test", By: by, Tables: []store.DachTable{
			played, dachBo3(2, 12, 22, "b", "b"), dachBo3(3, 13, 23, "ab", "draw"),
			{No: 4, PlayerA: ptrTo(int64(14)), PlayerB: ptrTo(int64(24)), Outcome: "a", Forfeit: "b",
				Games: []store.DachGame{{No: 1, Winner: "b", OnPlay: "a"}}}}},
		{MatchID: 2, Source: store.DachFromAdmin, Reason: "Test", By: by, NoShow: "b"},
		{MatchID: 3, Source: store.DachFromAdmin, Reason: "Test", By: by, Tables: append(level(10, 40), dachBo3(5, 11, 41, "b", "b"))},
		{MatchID: 4, Source: store.DachFromAdmin, Reason: "Test", By: by, Tables: level(10, 30)},
	} {
		if _, err := s.PublishDachResult(ctx, p); err != nil {
			t.Fatalf("match %d: %v", p.MatchID, err)
		}
	}

	m := getJSON[matchDetailResponse](t, a, "/api/public/match/1")
	if m.Format != "dach2027" || m.Mode != "recap" || m.Status != "finished" || scoreOf(m) != "2:1 A" || m.Dach == nil ||
		m.Dach.DecidedBy != "tables" || !m.Dach.Points || m.Dach.PointsA != 3 || m.Dach.TablesDrawn != 1 || m.Deciders != 0 {
		t.Fatalf("league duel: %s %+v", scoreOf(m), m.Dach)
	}
	var lines []string
	for _, tb := range m.Tables {
		lines = append(lines, dachTableLine(tb))
	}
	want := []string{
		"1 decider=false P11 2:0 P21 [AA] A",
		"2 decider=false P12 0:1 P22 [B] B",
		"3 decider=false P13 1:1 P23 [AB] D",
		"4 decider=false P14 0:1 P24 [B] A forfeit B",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("tables:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if ink := m.Tables[0].A.Ink; ink == nil || *ink != "amber_ruby" || m.Tables[0].B.Ink != nil {
		t.Errorf("inks of table 1: %v %v", m.Tables[0].A.Ink, m.Tables[0].B.Ink)
	}
	if g := m.Tables[3].Games[0]; g.OnPlay == nil || *g.OnPlay != "A" {
		t.Errorf("on the play: %+v", g)
	}
	if len(m.Decks["a"]) != 1 || m.Decks["a"][0].DeckID != 501 || len(m.Decks["b"]) != 0 {
		t.Errorf("only the deck the result was played with is public: %+v", m.Decks)
	}

	ns := getJSON[matchDetailResponse](t, a, "/api/public/match/2")
	if scoreOf(ns) != "4:0 A" || len(ns.Tables) != 0 || !ns.Awarded || ns.Dach == nil || ns.Dach.NoShow == nil ||
		*ns.Dach.NoShow != "B" || ns.Dach.GamesA != 8 || ns.Dach.GamesB != 0 || ns.Dach.DecidedBy != "no_show" {
		t.Errorf("no-show: %s %d tables %+v", scoreOf(ns), len(ns.Tables), ns.Dach)
	}

	semi := getJSON[matchDetailResponse](t, a, "/api/public/match/3")
	if scoreOf(semi) != "2:2 B" || semi.Dach.DecidedBy != "captain" || semi.Dach.Points || semi.Deciders != 1 ||
		len(semi.Tables) != 5 || dachTableLine(semi.Tables[4]) != "5 decider=true P11 0:1 P41 [B] B" {
		t.Errorf("semifinal: %s %+v %v", scoreOf(semi), semi.Dach, semi.Tables)
	}

	rel := getJSON[matchDetailResponse](t, a, "/api/public/match/4")
	if scoreOf(rel) != "2:2 -" || rel.Dach.DecidedBy != "pending_ruling" || rel.Winner != nil {
		t.Errorf("relegation awaiting the ruling: %s %+v", scoreOf(rel), rel.Dach)
	}

	if err := s.ReopenDachResult(ctx, 1, 1, "Einspruch", by); err != nil {
		t.Fatal(err)
	}
	re := getJSON[matchDetailResponse](t, a, "/api/public/match/1")
	if re.ScoreA != nil || re.Winner != nil || re.Dach != nil || len(re.Tables) != 0 || re.Mode == "recap" || re.Status == "finished" ||
		len(re.Decks["a"])+len(re.Decks["b"]) != 0 {
		t.Errorf("reopened: %s %+v %d tables, decks %+v", scoreOf(re), re.Dach, len(re.Tables), re.Decks)
	}

	if _, desc, _, err := a.MatchTitle(httptest.NewRequest("GET", "/match/1", nil), 1); err != nil || strings.Contains(desc, "Endstand") {
		t.Errorf("reopened title %q %v", desc, err)
	}

	exec(t, s, `UPDATE matches SET published = 0 WHERE id = 3`)
	if un := getJSON[matchDetailResponse](t, a, "/api/public/match/3"); un.ScoreA != nil || un.Dach != nil || len(un.Tables) != 0 {
		t.Errorf("unpublished duel: %s %+v %d tables", scoreOf(un), un.Dach, len(un.Tables))
	}

	exec(t, s, `UPDATE matches SET published = 1, is_live = 1, in_review = 1 WHERE id = 5;
		INSERT INTO streamers (id, slug, name, created_at) VALUES (1, 'nova', 'Nova', '2026-12-01T00:00:00Z'); INSERT INTO streams (match_id, streamer_id, claimed_at) VALUES (5, 1, '2026-12-01T00:00:00Z')`)
	if rv := getJSON[matchDetailResponse](t, a, "/api/public/match/5"); rv.Status != "review" || rv.IsLive || rv.ScoreA != nil {
		t.Errorf("awaiting the confirmations: %s, live %v, %s", rv.Status, rv.IsLive, scoreOf(rv))
	}
	for _, m := range getJSON[matchesResponse](t, a, "/api/public/matches").Matches {
		if m.ID == 5 && (m.Status != "review" || m.IsLive) {
			t.Errorf("listed while awaiting the confirmations: %s, live %v", m.Status, m.IsLive)
		}
	}
	if body := get(t, a, "/api/public/streams").Body.String(); !strings.Contains(body, `"isLive":false,"inReview":true`) {
		t.Errorf("stream while awaiting the confirmations: %s", body)
	}

	exec(t, s, `UPDATE matches SET is_live = 0, in_review = 0, published = 1, has_result = 1, score_a = 3, score_b = 1 WHERE id = 5`)
	if st := getJSON[matchDetailResponse](t, a, "/api/public/match/5"); st.ScoreA != nil || st.Status != "scheduled" || st.Dach != nil {
		t.Errorf("stale score on the match row: %s %s", scoreOf(st), st.Status)
	}
	if body := get(t, a, "/api/public/match/9").Body.String(); strings.Contains(body, `"dach"`) ||
		strings.Contains(body, `"format"`) || strings.Contains(body, `"outcome"`) || strings.Contains(body, `"forfeit"`) {
		t.Errorf("legacy match changed shape: %s", body)
	}
	if title, desc, _, err := a.MatchTitle(httptest.NewRequest("GET", "/match/2", nil), 2); err != nil || !strings.Contains(desc, "Endstand 4:0") {
		t.Errorf("no-show title %q %q %v", title, desc, err)
	}
}
