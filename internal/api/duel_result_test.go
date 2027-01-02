package api

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"inkwell/internal/store"
)

// Four teams of Saison 4 with one duel of every way to decide one, and the
// same teams' legacy Saison 3.
func duelResultsAPI(t *testing.T) (*API, *store.Store) {
	a, s := newTestAPI(t)
	exec(t, s, `
		INSERT INTO accounts (id, email) VALUES (100, 'a@x.test');
		INSERT INTO account_roles (account_id, role) VALUES (100, 'admin');
		INSERT INTO seasons (id, name, starts_on, is_current, competition_format, playoff_divisions)
			VALUES (4, 'Saison 4', '2027-02-15', 1, 'dach2027', 1);
		INSERT INTO teams (id, slug, name) VALUES (1, 'crows', 'Crows'), (2, 'bears', 'Bears'), (3, 'ducks', 'Ducks'), (4, 'foxes', 'Foxes');
		INSERT INTO season_teams (season_id, team_id, division) VALUES (4, 1, 1), (4, 2, 1), (4, 3, 1), (4, 4, 1);
		INSERT INTO players (id, slug, name) VALUES (11, 'p11', 'P11'), (12, 'p12', 'P12'), (13, 'p13', 'P13'), (14, 'p14', 'P14'),
			(21, 'p21', 'P21'), (22, 'p22', 'P22'), (23, 'p23', 'P23'), (24, 'p24', 'P24'),
			(31, 'p31', 'P31'), (32, 'p32', 'P32'), (33, 'p33', 'P33'), (34, 'p34', 'P34'),
			(41, 'p41', 'P41'), (42, 'p42', 'P42'), (43, 'p43', 'P43'), (44, 'p44', 'P44');
		INSERT INTO rosters (season_id, player_id, team_id) VALUES (4, 11, 1), (4, 12, 1), (4, 13, 1), (4, 14, 1),
			(4, 21, 2), (4, 22, 2), (4, 23, 2), (4, 24, 2), (4, 31, 3), (4, 32, 3), (4, 33, 3), (4, 34, 3),
			(4, 41, 4), (4, 42, 4), (4, 43, 4), (4, 44, 4);
		INSERT INTO matchdays (id, season_id, no) VALUES (41, 4, 1), (42, 4, 2);
		INSERT INTO matches (id, season_id, matchday_id, stage, team_a, team_b, scheduled_at) VALUES
			(1, 4, 41, 'regular', 1, 2, '2027-02-16T19:00:00Z'),
			(2, 4, 41, 'regular', 3, 4, '2027-02-16T19:30:00Z'),
			(3, 4, 42, 'regular', 1, 3, '2027-02-23T19:00:00Z'),
			(4, 4, 42, 'regular', 4, 2, '2027-02-23T19:30:00Z'),
			(5, 4, NULL, 'final', 1, 4, '2027-11-28T15:00:00Z'),
			(6, 4, NULL, 'div1_relegation', 1, 3, '2027-12-01T15:00:00Z'),
			(7, 4, NULL, 'qualifier_relegation', 3, 2, '2027-12-02T15:00:00Z'),
			(8, 4, 42, 'regular', 2, 1, '2027-12-09T15:00:00Z');
		INSERT INTO deck_submissions (id, match_id, team_id, slot, player_id, name, inks, list) VALUES
			(501, 1, 1, 1, 11, 'A', 'amber_ruby', '4 A'), (502, 1, 2, 1, 21, 'B', 'emerald_steel', '4 B');
		INSERT INTO seasons (id, name, starts_on) VALUES (3, 'Saison 3', '2026-09-01');
		INSERT INTO season_teams (season_id, team_id, division) VALUES (3, 1, 1), (3, 2, 1);
		INSERT INTO matchdays (id, season_id, no) VALUES (31, 3, 1);
		INSERT INTO matches (id, season_id, matchday_id, team_a, team_b, published, has_result, scheduled_at)
			VALUES (9, 3, 31, 1, 2, 1, 1, '2026-09-08T18:00:00Z');
		INSERT INTO pairings (match_id, table_no, player_a, player_b, ink_a, ink_b) VALUES
			(9, 1, 11, 21, 'amber_ruby', 'emerald_steel'), (9, 4, 12, 22, 'amber_ruby', 'emerald_steel');
		INSERT INTO games (match_id, table_no, game_no, winner) VALUES (9, 1, 1, 'a'), (9, 1, 2, 'b'), (9, 4, 1, 'a');`)
	level := func(a, b int64) []store.DachTable {
		return []store.DachTable{dachBo3(1, a+1, b+1, "aa", "a"), dachBo3(2, a+2, b+2, "bb", "b"),
			dachBo3(3, a+3, b+3, "aa", "a"), dachBo3(4, a+4, b+4, "bb", "b")}
	}
	byGames := level(10, 20)
	byGames[0].DeckA, byGames[0].DeckB = ptrTo(int64(501)), ptrTo(int64(502))
	byGames[3] = dachBo3(4, 14, 24, "abb", "b")
	by := ptrTo(int64(100))
	for _, p := range []store.DachPublication{
		{MatchID: 1, Tables: byGames},
		{MatchID: 2, NoShow: "b"},
		{MatchID: 3, Tables: []store.DachTable{dachBo3(1, 11, 31, "aa", "a"), dachBo3(2, 12, 32, "bb", "b"),
			dachBo3(3, 13, 33, "ab", "draw"), dachBo3(4, 14, 34, "", "draw")}},
		{MatchID: 4, Tables: []store.DachTable{dachBo3(1, 41, 21, "aa", "a"), dachBo3(2, 42, 22, "aa", "a"), dachBo3(3, 43, 23, "bb", "b"),
			{No: 4, PlayerA: ptrTo(int64(44)), PlayerB: ptrTo(int64(24)), Outcome: "a", Forfeit: "b", Games: []store.DachGame{{No: 1, Winner: "b"}}}}},
		{MatchID: 5, Tables: append(level(10, 40), dachBo3(5, 11, 41, "b", "b"))},
		{MatchID: 6, Tables: level(10, 30), Ruling: &store.DachRuling{By: 100, Note: "Losentscheid"}},
		{MatchID: 7, Tables: level(30, 20)},
	} {
		p.Source, p.Reason, p.By = store.DachFromAdmin, "Test", by
		if p.Ruling != nil {
			p.Ruling.Winner = "b"
		}
		if _, err := s.PublishDachResult(context.Background(), p); err != nil {
			t.Fatalf("match %d: %v", p.MatchID, err)
		}
	}
	return a, s
}

func TestDuelResultsAgreeWithTheTable(t *testing.T) {
	a, _ := duelResultsAPI(t)
	ctx := context.Background()

	rows := getJSON[tableResponse](t, a, "/api/table/1").Rows
	var table []string
	for _, r := range rows {
		table = append(table, fmt.Sprintf("%d %s %dP %d-%d-%d g%d:%d", r.Rank, r.Slug, r.Points, r.Wins, r.Draws, r.Losses, r.GameWins, r.GameLosses))
	}
	if got, want := strings.Join(table, "\n"), strings.Join([]string{
		"1 ducks 4P 1-1-0 g11:3", "2 crows 4P 1-1-0 g8:7", "3 foxes 3P 1-0-1 g6:11", "4 bears 0P 0-0-2 g7:11"}, "\n"); got != want {
		t.Fatalf("table:\n%s\nwant:\n%s", got, want)
	}
	b, err := a.briefing(ctx, 8)
	if err != nil {
		t.Fatal(err)
	}
	briefed := map[string]string{}
	for _, tm := range b.Teams {
		briefed[tm.Slug] = fmt.Sprintf("%d %dP", *tm.Rank, *tm.Points)
	}
	top := getJSON[postseasonResponse](t, a, "/api/public/postseason").Divisions[0].Top4
	for i, r := range rows {
		tm := getJSON[teamDetailResponse](t, a, "/api/public/team/"+r.Slug)
		for _, got := range []struct {
			rank *int
			rec  *teamRecord
		}{{tm.Rank, tm.Record}, {tm.History[0].Rank, tm.History[0].Record}} {
			if *got.rank != r.Rank || *got.rec != (teamRecord{r.Played, r.Wins, r.Draws, r.Losses, r.Points, r.GameWins, r.GameLosses}) {
				t.Errorf("%s: rank %d %+v, table %+v", r.Slug, *got.rank, *got.rec, r)
			}
		}
		if top[i].Slug != r.Slug || top[i].Rank != r.Rank || top[i].Points != r.Points {
			t.Errorf("top 4 place %d: %+v, table %+v", i+1, top[i], r)
		}
		if got, ok := briefed[r.Slug]; ok && got != fmt.Sprintf("%d %dP", r.Rank, r.Points) {
			t.Errorf("briefing %s: %s, table %+v", r.Slug, got, r)
		}
	}
	if l := getJSON[recapResponse](t, a, "/api/public/recap").Divisions[0].Leader; l.Slug != "ducks" || l.Points != 4 || l.Wins != 1 || l.GameWins != 11 {
		t.Errorf("recap leader %+v", l)
	}
}

func TestDuelWinnersInListsAndBrackets(t *testing.T) {
	a, s := duelResultsAPI(t)
	ctx := context.Background()
	str := func(p *string) string {
		if p == nil {
			return "-"
		}
		return *p
	}

	want := map[int64]string{
		1: "2:2 A games", 2: "4:0 A no_show", 3: "1:1 D draw", 4: "3:1 A tables", 5: "2:2 B captain", 6: "2:2 B ruling",
		7: "2:2 - pending_ruling", 8: "0:0 - ", 9: "2:1 A ",
	}
	for _, m := range getJSON[matchesResponse](t, a, "/api/public/matches").Matches {
		if got := fmt.Sprintf("%d:%d %s %s", m.WinsA, m.WinsB, str(m.Winner), m.DecidedBy); got != want[m.ID] {
			t.Errorf("match %d: %s, want %s", m.ID, got, want[m.ID])
		}
		detail := getJSON[matchDetailResponse](t, a, fmt.Sprintf("/api/public/match/%d", m.ID))
		if str(detail.Winner) != str(m.Winner) {
			t.Errorf("match %d: winner %s in the list, %s on its page", m.ID, str(m.Winner), str(detail.Winner))
		}
	}

	played := map[int64]string{}
	for _, m := range getJSON[teamDetailResponse](t, a, "/api/public/team/crows").Played {
		played[m.ID] = fmt.Sprintf("%d:%d %s", *m.OwnScore, *m.OppScore, str(m.Result))
	}
	if got := fmt.Sprint(played); got != "map[1:2:2 W 3:1:1 D 5:2:2 L 6:2:2 L 9:2:1 W]" {
		t.Errorf("crows' results %s", got)
	}
	history, err := s.TeamMatches(ctx, "bears")
	if err != nil {
		t.Fatal(err)
	}
	managed := map[int64]string{}
	for _, m := range history {
		managed[m.ID] = str(toManagerMatch(m, "bears").Result)
	}
	if got := fmt.Sprint(managed); got != "map[1:L 4:L 7:- 8:- 9:L]" {
		t.Errorf("bears' manager results %s", got)
	}

	post := getJSON[postseasonResponse](t, a, "/api/public/postseason")
	if f := post.Divisions[0].Final; str(f.Winner) != "Foxes" || *f.ScoreA != 2 || f.Deciders != 1 || f.DecidedBy != store.DachByCaptain {
		t.Errorf("final %+v", f)
	}
	var rel []string
	for _, r := range post.Relegation {
		rel = append(rel, r.Type+" "+str(r.WinnerTeam))
	}
	if got := strings.Join(rel, ", "); got != "div1_relegation Ducks, qualifier_relegation -" {
		t.Errorf("relegation: %s", got)
	}
	recap := getJSON[recapResponse](t, a, "/api/public/recap")
	if d := recap.Divisions[0]; d.Champion == nil || d.Champion.Slug != "foxes" || d.RunnerUp.Slug != "crows" {
		t.Errorf("champion %+v", d)
	}
	if len(recap.BiggestWins) != 1 || recap.BiggestWins[0].ID != 4 {
		t.Errorf("biggest wins %+v", recap.BiggestWins)
	}

	b, err := a.briefing(ctx, 8)
	if err != nil {
		t.Fatal(err)
	}
	var h2h []string
	for _, h := range b.HeadToHead {
		h2h = append(h2h, fmt.Sprintf("%d %d:%d %s", h.MatchID, h.ScoreA, h.ScoreB, str(h.Result)))
	}
	if got := strings.Join(h2h, ", "); got != "1 2:2 L, 9 1:2 L" {
		t.Errorf("head to head from the bears' side: %s", got)
	}

	var last []string
	for _, m := range b.Teams[1].LastMatches {
		last = append(last, fmt.Sprintf("%d %s %s", m.MatchID, str(m.Result), m.DecidedBy))
	}
	if got := strings.Join(last, ", "); got != "6 L ruling, 5 L captain, 3 D draw, 1 W games, 9 W " {
		t.Errorf("crows' last matches: %s", got)
	}

	news := getJSON[newsResponse](t, a, "/api/public/news").Items
	if len(news) != 2 || news[1].Headline != "Spieltag 1: Crows gewinnt 2:2 gegen Bears (5:4 nach Spielen)" || news[1].Draws != 0 ||
		news[1].Matches[0].Awarded || !news[1].Matches[1].Awarded || str(news[1].Matches[0].Winner) != "A" ||
		news[0].Draws != 1 || !strings.Contains(news[0].Intro, "Foxes mit 3:1 gegen Bears. Ein Match endete unentschieden.") {
		t.Errorf("news %+v", news)
	}
	ics := strings.ReplaceAll(get(t, a, "/calendar.ics").Body.String(), "\r\n ", "")
	for _, line := range []string{`Crows – Bears (2:2\, 5:4 nach Spielen)`, `Ducks – Foxes (4:0\, Foxes nicht angetreten)`,
		`Crows – Foxes (2:2\, Kapitäns-Bo1 an Foxes)`, `Crows – Ducks (2:2\, Ligaleitung entscheidet für Ducks)`} {
		if !strings.Contains(ics, line) {
			t.Errorf("calendar without %q", line)
		}
	}
	for what, times := range map[string]string{
		"published duel": "DTSTART:20270216T190000Z\r\nDTEND:20270216T220000Z\r\n",
		"coming duel":    "DTSTART:20271209T150000Z\r\nDTEND:20271209T180000Z\r\n",
		"legacy match":   "DTSTART:20260908T180000Z\r\nDTEND:20260908T200000Z\r\n",
	} {
		if !strings.Contains(ics, times) {
			t.Errorf("calendar has a wrong length for the %s", what)
		}
	}
	if _, desc, _, err := a.MatchTitle(httptest.NewRequest("GET", "/match/1", nil), 1); err != nil || !strings.Contains(desc, "Endstand 2:2 (5:4 nach Spielen)") {
		t.Errorf("title %q %v", desc, err)
	}

	if err := s.ReopenDachResult(ctx, 1, 1, "Einspruch", ptrTo(int64(100))); err != nil {
		t.Fatal(err)
	}
	for _, m := range getJSON[matchesResponse](t, a, "/api/public/matches").Matches {
		if m.ID == 1 && (m.HasResult || m.Winner != nil || m.DecidedBy != "" || m.WinsA+m.WinsB != 0) {
			t.Errorf("reopened duel %+v", m)
		}
	}
	if st := getJSON[statsResponse](t, a, "/api/public/stats").Summary; st.PublishedMatches != 3 || st.TotalSingleGames != 12 {
		t.Errorf("statistics after the reopening %+v", st)
	}
	if rec := getJSON[teamDetailResponse](t, a, "/api/public/team/crows").Record; rec.Played != 1 || rec.Points != 1 {
		t.Errorf("crows after the reopening %+v", rec)
	}
}

func TestDuelGamesInStatistics(t *testing.T) {
	a, _ := duelResultsAPI(t)
	st := getJSON[statsResponse](t, a, "/api/public/stats")
	// Duels 1, 3 and 4: 9, 6 and 6 games. The conceded table of duel 4, the
	// no-show and the knockouts are left out.
	if got := fmt.Sprintf("%s %+v", st.Format, st.Summary); got !=
		"dach2027 {PublishedMatches:4 MatchesWithInks:0 MatchesWithoutInks:4 TotalSingleGames:21 OvertimeSingleGames:0 OvertimePercent:0 DrawnSingleGames:0 TimedDraws:2}" {
		t.Errorf("summary %s", got)
	}
	if got := comboList(st); got != "amber_ruby 1 2/2/0/0 100, emerald_steel 1 2/0/2/0 0" {
		t.Errorf("combos %s", got)
	}

	// Plus 8 games each in the final and the relegations, without the captains' Bo1.
	tot := getJSON[recapResponse](t, a, "/api/public/recap").Totals
	if tot.Games != 45 || tot.Matches != 7 || tot.TimedDraws != 2 || tot.Deciders != 1 || tot.Players != 16 {
		t.Errorf("recap totals %+v", tot)
	}

	p := getJSON[playerDetailResponse](t, a, "/api/player/p14")
	var recent []string
	for _, r := range p.Recent {
		recent = append(recent, fmt.Sprintf("%d t%d %d:%d decider=%v timed=%v", r.MatchID, r.TableNo, r.GamesWon, r.GamesLost, r.IsDecider, r.TimedDraw))
	}
	if got, want := strings.Join(recent, ", "), "6 t4 0:2 decider=false timed=false, 5 t4 0:2 decider=false timed=false, "+
		"3 t4 0:0 decider=false timed=true, 1 t4 1:2 decider=false timed=false"; got != want {
		t.Errorf("p14's tables:\n%s\nwant\n%s", got, want)
	}
	if p.Stats.Appearances != 4 || p.Stats.GamesWon != 1 || p.Stats.GamesLost != 6 {
		t.Errorf("p14's record %+v", p.Stats)
	}
	if p24 := getJSON[playerDetailResponse](t, a, "/api/player/p24"); p24.Stats.Appearances != 2 || p24.Stats.GamesWon != 4 {
		t.Errorf("p24 conceded a table, which isn't in the record: %+v", p24.Stats)
	}
	if p12 := getJSON[playerDetailResponse](t, a, "/api/player/p12"); !p12.Recent[len(p12.Recent)-1].IsDecider {
		t.Errorf("table 4 of a legacy match is a decider: %+v", p12.Recent)
	}

	inks := getJSON[teamDetailResponse](t, a, "/api/public/team/crows").InkPreferences
	if len(inks) != 1 || inks[0].Combo != "amber_ruby" || inks[0].Decks != 3 || inks[0].Games != 5 {
		t.Errorf("crows' inks %+v", inks)
	}
}

func TestOnlyLiga1PlaysOff(t *testing.T) {
	a, s := duelResultsAPI(t)
	exec(t, s, `INSERT INTO teams (id, slug, name) VALUES (5, 'owls', 'Owls');
		INSERT INTO season_teams (season_id, team_id, division) VALUES (4, 5, 2), (3, 5, 2);`)
	for _, tc := range []struct {
		season, format string
		second         bool // Division 2 plays off, too
	}{{"4", "dach2027", false}, {"3", "legacy", true}} {
		post := getJSON[postseasonResponse](t, a, "/api/public/postseason?season="+tc.season)
		if post.Format != tc.format || (len(post.Divisions) == 2) != tc.second {
			t.Errorf("season %s: format %s, %d brackets", tc.season, post.Format, len(post.Divisions))
		}
		divs := getJSON[recapResponse](t, a, "/api/public/recap?season="+tc.season).Divisions
		if len(divs) != 2 || !divs[0].HasPlayoffs || divs[1].HasPlayoffs != tc.second {
			t.Errorf("season %s: recap %+v", tc.season, divs)
		}
	}
}
