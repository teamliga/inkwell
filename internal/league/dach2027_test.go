package league

import (
	"errors"
	"slices"
	"testing"
)

func duel(a, b string, ts ...TableResult) Duel { return Duel{TeamA: a, TeamB: b, Tables: ts} }

func duelOrder(rows []DuelRow) string {
	out := make([]StandingRow, len(rows))
	for i, r := range rows {
		out[i] = r.StandingRow
	}
	return order(out)
}

func duelRanks(rows []DuelRow) []int {
	var out []int
	for _, r := range rows {
		out = append(out, r.Rank)
	}
	return out
}

func unresolved(rows []DuelRow) []bool {
	var out []bool
	for _, r := range rows {
		out = append(out, r.Unresolved)
	}
	return out
}

func TestDACH2027StandingsCountsTablesGamesAndPoints(t *testing.T) {
	got, err := ComputeDACH2027Standings(teams("a", "b", "c"), []Duel{
		{TeamA: "a", TeamB: "b", Tables: tables(2, 1, 1)},
		{TeamA: "b", TeamB: "c", Tables: tables(1, 2, 1)},
		{TeamA: "x", TeamB: "a", Tables: tables(4, 0, 0)},
	}, DACH2027Policy{})
	if err != nil {
		t.Fatal(err)
	}
	if duelOrder(got) != "a c b" {
		t.Fatalf("order = %s", duelOrder(got))
	}
	a, c, b := got[0], got[1], got[2]
	if a.Points != 3 || a.Wins != 1 || a.TableWins != 2 || a.TableDraws != 1 || a.TableLosses != 1 || a.GameWins != 5 || a.GameLosses != 3 || a.MatchDiff() != 1 {
		t.Errorf("a = %+v", a)
	}
	if b.Points != 1 || b.Played != 2 || b.Draws != 1 || b.Losses != 1 || b.MatchDiff() != -1 || !slices.Equal(b.Form, []Result{Loss, Draw}) {
		t.Errorf("b = %+v", b)
	}
	if c.Points != 1 || c.MatchDiff() != 0 || c.GameDiff() != 0 {
		t.Errorf("c = %+v", c)
	}
	if !slices.Equal(duelRanks(got), []int{1, 2, 3}) {
		t.Errorf("ranks = %v", duelRanks(got))
	}
}

func TestDACH2027GameDiffWhenMatchDiffLevel(t *testing.T) {
	// a and b both end on 3 points and 0 match differential; b's games are +0, a's -3.
	got, err := ComputeDACH2027Standings(teams("a", "b", "c", "d"), []Duel{
		duel("a", "c", winA2_1, winA2_1, winA2_1, winB2_0),
		duel("d", "a", winA2_0, winA2_0, winA2_0, winB2_0),
		duel("b", "c", winA2_0, winA2_0, drawn1_1, drawn1_1),
		duel("d", "b", winA2_0, winA2_0, winA2_0, winB2_0),
	}, DACH2027Policy{})
	if err != nil {
		t.Fatal(err)
	}
	b, a := got[1], got[2]
	if duelOrder(got) != "d b a c" || a.Points != b.Points || a.MatchDiff() != b.MatchDiff() || b.GameDiff() != 0 || a.GameDiff() != -3 {
		t.Errorf("order = %s; b %+d/%+d, a %+d/%+d", duelOrder(got), b.MatchDiff(), b.GameDiff(), a.MatchDiff(), a.GameDiff())
	}
}

func TestDACH2027MatchDiffOutranksGameDiff(t *testing.T) {
	got, err := ComputeDACH2027Standings(teams("a", "b", "c"), []Duel{
		duel("a", "c", winA2_1, winA2_1, winA2_1, drawn0_0),  // a +3 tables, +3 games
		duel("b", "c", winA2_0, winA2_0, drawn1_1, drawn1_1), // b +2 tables, +4 games
	}, DACH2027Policy{})
	if err != nil {
		t.Fatal(err)
	}
	if duelOrder(got) != "a b c" || got[0].GameDiff() >= got[1].GameDiff() {
		t.Errorf("order = %s, a %+d games, b %+d games", duelOrder(got), got[0].GameDiff(), got[1].GameDiff())
	}
}

func TestDACH2027HeadToHeadBreaksTwoTeamTie(t *testing.T) {
	// a and b end level on points, matches and games; b won their duel.
	got, err := ComputeDACH2027Standings(teams("a", "b", "c"), []Duel{
		duel("a", "b", winB2_0, winB2_0, winA2_0, winB2_1),
		duel("a", "c", winA2_0, winA2_0, winA2_0, winB2_1),
		duel("b", "c", winA2_0, winB2_1, winB2_1, winB2_1),
	}, DACH2027Policy{})
	if err != nil {
		t.Fatal(err)
	}
	if a, b := got[0], got[1]; a.Points != b.Points || a.MatchDiff() != b.MatchDiff() || a.GameDiff() != b.GameDiff() {
		t.Fatalf("setup: %+v %+v", a, b)
	}
	if duelOrder(got)[:3] != "b a" || !slices.Equal(duelRanks(got)[:2], []int{1, 2}) || got[0].Unresolved || got[1].Unresolved {
		t.Errorf("order = %s ranks %v unresolved %v", duelOrder(got), duelRanks(got), unresolved(got))
	}
}

func TestDACH2027UnresolvedTies(t *testing.T) {
	// Not met yet: level, shared rank, by name.
	got, err := ComputeDACH2027Standings(teams("b", "a"), nil, DACH2027Policy{})
	if err != nil || duelOrder(got) != "a b" || !slices.Equal(duelRanks(got), []int{1, 1}) || !slices.Equal(unresolved(got), []bool{true, true}) {
		t.Errorf("unplayed = %s %v %v %v", duelOrder(got), duelRanks(got), unresolved(got), err)
	}

	got, _ = ComputeDACH2027Standings(teams("b", "a", "c"), []Duel{
		duel("a", "b", drawn1_1, drawn1_1, drawn1_1, drawn1_1),
		duel("a", "c", tables(4, 0, 0)...),
		duel("b", "c", tables(4, 0, 0)...),
	}, DACH2027Policy{})
	if duelOrder(got) != "a b c" || !slices.Equal(duelRanks(got), []int{1, 1, 3}) || !slices.Equal(unresolved(got), []bool{true, true, false}) {
		t.Errorf("drawn head to head = %s %v %v", duelOrder(got), duelRanks(got), unresolved(got))
	}

	// Three teams level in a cycle: the multiway policy is undecided.
	got, _ = ComputeDACH2027Standings(teams("a", "b", "c", "d"), []Duel{
		duel("a", "b", tables(3, 0, 1)...),
		duel("b", "c", tables(3, 0, 1)...),
		duel("c", "a", tables(3, 0, 1)...),
		duel("d", "a", drawn0_0, drawn0_0, drawn0_0, TableResult{1, 0, SideA, SideNone}),
		duel("d", "b", drawn0_0, drawn0_0, drawn0_0, TableResult{1, 0, SideA, SideNone}),
		duel("d", "c", drawn0_0, drawn0_0, drawn0_0, TableResult{1, 0, SideA, SideNone}),
	}, DACH2027Policy{})
	if duelOrder(got) != "d a b c" || !slices.Equal(duelRanks(got), []int{1, 2, 2, 2}) || !slices.Equal(unresolved(got), []bool{false, true, true, true}) {
		t.Errorf("cycle = %s %v %v", duelOrder(got), duelRanks(got), unresolved(got))
	}
}

func TestDACH2027NoShows(t *testing.T) {
	duels := []Duel{{TeamA: "a", TeamB: "b", NoShow: SideB}}
	if _, err := ComputeDACH2027Standings(teams("a", "b"), duels, DACH2027Policy{}); !errors.Is(err, ErrPolicyUndefined) {
		t.Fatalf("no policy: err = %v, want ErrPolicyUndefined", err)
	}
	got, err := ComputeDACH2027Standings(teams("a", "b"), duels, DACH2027Policy{NoShow: &NoShowScore{Tables: 4, Games: 8}})
	if err != nil {
		t.Fatal(err)
	}
	a, b := got[0], got[1]
	if a.Team.Slug != "a" || a.Points != 3 || a.Wins != 1 || a.TableWins != 4 || a.GameWins != 8 || a.NoShows != 0 {
		t.Errorf("a = %+v", a)
	}
	if b.Losses != 1 || b.NoShows != 1 || b.TableLosses != 4 || b.GameLosses != 8 || b.Form[0] != Loss {
		t.Errorf("b = %+v", b)
	}
	if _, err := ComputeDACH2027Standings(teams("a", "b"), duels, DACH2027Policy{NoShow: &NoShowScore{Tables: 5}}); !errors.Is(err, ErrInvalidDuel) {
		t.Errorf("bad policy: err = %v", err)
	}
	withTables := []Duel{{TeamA: "a", TeamB: "b", NoShow: SideA, Tables: tables(4, 0, 0)}}
	if _, err := ComputeDACH2027Standings(teams("a", "b"), withTables, DACH2027Policy{NoShow: &NoShowScore{}}); !errors.Is(err, ErrInvalidDuel) {
		t.Errorf("no-show with tables: err = %v", err)
	}
}

func TestDACH2027DeductionsAndInvalidInput(t *testing.T) {
	ts := teams("a", "b")
	ts[0].Deduction = 3
	got, err := ComputeDACH2027Standings(ts, []Duel{duel("a", "b", tables(3, 0, 1)...)}, DACH2027Policy{})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Points != 0 || got[0].PointDeduction != 3 || got[1].Points != 0 {
		t.Errorf("rows = %+v", got)
	}
	if _, err := ComputeDACH2027Standings(teams("a", "b"), []Duel{duel("a", "b", winA2_0)}, DACH2027Policy{}); !errors.Is(err, ErrInvalidDuel) {
		t.Errorf("short duel: err = %v", err)
	}
	if _, err := ComputeDACH2027Standings(teams("a", "a"), nil, DACH2027Policy{}); err == nil {
		t.Error("duplicate team accepted")
	}
}

func TestDACH2027RulesZones(t *testing.T) {
	if got := zones(DACH2027Rules, 1, 2, 12); got != "P P P P - - - - - relegation down down" {
		t.Errorf("Liga 1 = %s", got)
	}
	if got := zones(DACH2027Rules, 2, 2, 12); got != "up up relegation - - - - - - qualifier_relegation out out" {
		t.Errorf("Liga 2 = %s", got)
	}
}

func TestDACH2027DefaultPolicyNoShow(t *testing.T) {
	for _, absent := range []Side{SideA, SideB} {
		d := Duel{TeamA: "a", TeamB: "b", NoShow: absent}
		present, missing := "a", "b"
		if absent == SideA {
			present, missing = "b", "a"
		}
		got, err := ComputeDACH2027Standings(teams("a", "b"), []Duel{d}, DefaultDACH2027Policy())
		if err != nil {
			t.Fatalf("absent %s: %v", absent, err)
		}
		p, m := got[0], got[1]
		if p.Team.Slug != present || p.Rank != 1 || p.Points != 3 || p.Wins != 1 || p.Played != 1 ||
			p.TableWins != 4 || p.TableLosses != 0 || p.TableDraws != 0 || p.MatchDiff() != 4 ||
			p.GameWins != 8 || p.GameLosses != 0 || p.GameDiff() != 8 || p.NoShows != 0 || p.Form[0] != Win {
			t.Errorf("absent %s: present %+v", absent, p)
		}
		if m.Team.Slug != missing || m.Rank != 2 || m.Points != 0 || m.Losses != 1 || m.NoShows != 1 ||
			m.MatchDiff() != -4 || m.GameDiff() != -8 || m.Form[0] != Loss {
			t.Errorf("absent %s: no-show %+v", absent, m)
		}
		if winner, err := RelegationDuelWinner(d); err != nil || winner != absent.other() {
			t.Errorf("absent %s: relegation winner %q, %v", absent, winner, err)
		}
	}
	if p := DefaultDACH2027Policy(); p.validate() != nil || *p.NoShow != (NoShowScore{Tables: 4, Games: 8}) {
		t.Errorf("default policy %+v", p.NoShow)
	}
	DefaultDACH2027Policy().NoShow.Tables = 0
	if SeasonFourNoShow.Tables != 4 {
		t.Error("default policy shares SeasonFourNoShow")
	}
}

// A no-show win counts exactly as a played 4–0 at 8–0, so after a drawn head to
// head both pairs stay level and need an admin decision.
func TestDACH2027DefaultPolicyNoShowAgainstPlayedDuels(t *testing.T) {
	got, err := ComputeDACH2027Standings(teams("a", "b", "c", "d"), []Duel{
		{TeamA: "a", TeamB: "b", NoShow: SideB},
		duel("c", "d", winA2_0, winA2_0, winA2_0, winA2_0),
		duel("a", "c", tables(2, 0, 2)...),
	}, DefaultDACH2027Policy())
	if err != nil {
		t.Fatal(err)
	}
	if duelOrder(got) != "a c b d" || !slices.Equal(duelRanks(got), []int{1, 1, 3, 3}) ||
		!slices.Equal(unresolved(got), []bool{true, true, true, true}) {
		t.Errorf("order %s ranks %v unresolved %v", duelOrder(got), duelRanks(got), unresolved(got))
	}
	if got[0].Points != 4 || got[1].Points != 4 || got[0].MatchDiff() != 4 || got[1].MatchDiff() != 4 ||
		got[0].GameDiff() != 8 || got[1].GameDiff() != 8 {
		t.Errorf("a %+v c %+v", got[0], got[1])
	}
}

func TestDACH2027ForfeitedTableCountsInTheTable(t *testing.T) {
	// c concedes a table to a at 1–0: a scores it 2–0, one game more than b's
	// played 2–1. Counting only the games played, a and b would be level.
	conceded := TableResult{GamesA: 1, GamesB: 0, Winner: SideA, Forfeit: SideB}
	got, err := ComputeDACH2027Standings(teams("a", "b", "c"), []Duel{
		duel("a", "c", winA2_1, winA2_1, winB2_0, conceded),
		duel("b", "c", winA2_1, winA2_1, winB2_0, winA2_1),
	}, DefaultDACH2027Policy())
	if err != nil {
		t.Fatal(err)
	}
	a, b, c := got[0], got[1], got[2]
	if duelOrder(got) != "a b c" || a.Unresolved || a.MatchDiff() != b.MatchDiff() || a.GameWins != 6 || a.GameLosses != 4 || a.NoShows != 0 {
		t.Errorf("order %s, a = %+v", duelOrder(got), a)
	}
	if b.GameWins != 6 || b.GameLosses != 5 {
		t.Errorf("b = %+v", b)
	}
	if c.TableLosses != 6 || c.GameWins != 9 || c.GameLosses != 12 {
		t.Errorf("c = %+v", c)
	}
}
