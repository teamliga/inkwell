package league

import (
	"errors"
	"fmt"
	"testing"
)

var (
	winA2_0  = TableResult{2, 0, SideA, SideNone}
	winA2_1  = TableResult{2, 1, SideA, SideNone}
	winB2_0  = TableResult{0, 2, SideB, SideNone}
	winB2_1  = TableResult{1, 2, SideB, SideNone}
	drawn1_1 = TableResult{1, 1, SideNone, SideNone}
	drawn0_0 = TableResult{0, 0, SideNone, SideNone}
)

// tables builds a duel with Team 1's wins, draws and losses at 2–0 and 1–1.
func tables(w, d, l int) []TableResult {
	var out []TableResult
	for range w {
		out = append(out, winA2_0)
	}
	for range d {
		out = append(out, drawn1_1)
	}
	for range l {
		out = append(out, winB2_0)
	}
	return out
}

func mirror(ts []TableResult) []TableResult {
	out := make([]TableResult, len(ts))
	for i, t := range ts {
		out[i] = TableResult{t.GamesB, t.GamesA, t.Winner.other(), t.Forfeit.other()}
	}
	return out
}

func TestScoreDuelAllNineCases(t *testing.T) {
	for _, tc := range []struct {
		w, d, l          int
		tablesA, tablesB int
		winner           Side
	}{
		{4, 0, 0, 4, 0, SideA},
		{3, 0, 1, 3, 1, SideA},
		{2, 0, 2, 2, 2, SideNone},
		{3, 1, 0, 3, 0, SideA},
		{2, 1, 1, 2, 1, SideA},
		{2, 2, 0, 2, 0, SideA},
		{1, 2, 1, 1, 1, SideNone},
		{1, 3, 0, 1, 0, SideA},
		{0, 4, 0, 0, 0, SideNone},
	} {
		name := fmt.Sprintf("%d-%d-%d", tc.w, tc.d, tc.l)
		for _, mirrored := range []bool{false, true} {
			ts := tables(tc.w, tc.d, tc.l)
			wantA, wantB, winner := tc.tablesA, tc.tablesB, tc.winner
			if mirrored {
				ts, wantA, wantB, winner = mirror(ts), tc.tablesB, tc.tablesA, winner.other()
			}
			s, err := ScoreDuel(Duel{TeamA: "x", TeamB: "y", Tables: ts})
			if err != nil {
				t.Fatalf("%s mirrored=%v: %v", name, mirrored, err)
			}
			if s.TablesA != wantA || s.TablesB != wantB || s.Winner != winner {
				t.Errorf("%s mirrored=%v = %+v, want %d:%d winner %q", name, mirrored, s, wantA, wantB, winner)
			}
			wantPoints := map[Side][2]int{SideA: {3, 0}, SideB: {0, 3}, SideNone: {1, 1}}[winner]
			if s.PointsA != wantPoints[0] || s.PointsB != wantPoints[1] {
				t.Errorf("%s mirrored=%v points %d:%d, want %v", name, mirrored, s.PointsA, s.PointsB, wantPoints)
			}
		}
	}
}

func TestScoreDuelLevelTablesDecidedByGames(t *testing.T) {
	// The §5.2 example: two 2–0 wins and two 1–2 losses make 6:4 games.
	s, err := ScoreDuel(Duel{TeamA: "x", TeamB: "y", Tables: []TableResult{winA2_0, winA2_0, winB2_1, winB2_1}})
	if err != nil || s.GamesA != 6 || s.GamesB != 4 || s.Winner != SideA || s.PointsA != 3 {
		t.Errorf("case 3 example = %+v, %v; want a wins 6:4", s, err)
	}
	// Case 7 decided by games, with timed draws at 1–1 and 0–0.
	s, _ = ScoreDuel(Duel{TeamA: "x", TeamB: "y", Tables: []TableResult{winA2_1, winB2_0, drawn1_1, drawn0_0}})
	if s.Winner != SideB || s.GamesA != 3 || s.GamesB != 4 {
		t.Errorf("case 7 = %+v, want b on games 3:4", s)
	}
	// Four drawn tables are level on games too: a draw on time is level.
	s, _ = ScoreDuel(Duel{TeamA: "x", TeamB: "y", Tables: []TableResult{drawn0_0, drawn1_1, drawn1_1, drawn0_0}})
	if s.Winner != SideNone || s.DrawnTables != 4 || s.PointsA != 1 || s.PointsB != 1 {
		t.Errorf("case 9 = %+v, want a draw", s)
	}
}

func TestTableAheadOnTimeIsWon(t *testing.T) {
	for _, tc := range []struct {
		a, b int
		want Side
	}{{2, 0, SideA}, {2, 1, SideA}, {1, 0, SideA}, {0, 1, SideB}, {1, 2, SideB}, {0, 0, SideNone}, {1, 1, SideNone}} {
		if got := TableWinner(tc.a, tc.b); got != tc.want {
			t.Errorf("TableWinner(%d, %d) = %q, want %q", tc.a, tc.b, got, tc.want)
		}
	}
	// The winner on time has one table and only the game played.
	s, err := ScoreDuel(Duel{TeamA: "x", TeamB: "y", Tables: []TableResult{{1, 0, SideA, SideNone}, drawn1_1, drawn1_1, drawn0_0}})
	if err != nil || s.TablesA != 1 || s.DrawnTables != 3 || s.GamesA != 3 || s.GamesB != 2 || s.Winner != SideA {
		t.Errorf("1–0 on time = %+v, %v", s, err)
	}
	// A result stored as a draw at 1–0, from before that was a win, still scores as stored.
	s, err = ScoreDuel(Duel{TeamA: "x", TeamB: "y", Tables: []TableResult{{1, 0, SideNone, SideNone}, drawn1_1, drawn1_1, drawn0_0}})
	if err != nil || s.TablesA != 0 || s.DrawnTables != 4 || s.Winner != SideA {
		t.Errorf("old draw at 1–0 = %+v, %v", s, err)
	}
}

func TestScoreDuelRejectsInvalidDuels(t *testing.T) {
	for name, d := range map[string]Duel{
		"three tables":       {TeamA: "x", TeamB: "y", Tables: tables(2, 0, 1)},
		"five tables":        {TeamA: "x", TeamB: "y", Tables: append(tables(2, 0, 2), winA2_0)},
		"same team":          {TeamA: "x", TeamB: "x", Tables: tables(4, 0, 0)},
		"no team":            {TeamB: "y", Tables: tables(4, 0, 0)},
		"win from behind":    {TeamA: "x", TeamB: "y", Tables: []TableResult{{0, 1, SideA, SideNone}, winA2_0, winA2_0, winA2_0}},
		"win when level":     {TeamA: "x", TeamB: "y", Tables: []TableResult{{1, 1, SideB, SideNone}, winA2_0, winA2_0, winA2_0}},
		"draw at two":        {TeamA: "x", TeamB: "y", Tables: []TableResult{{2, 1, SideNone, SideNone}, winA2_0, winA2_0, winA2_0}},
		"three games":        {TeamA: "x", TeamB: "y", Tables: []TableResult{{3, 0, SideA, SideNone}, winA2_0, winA2_0, winA2_0}},
		"negative games":     {TeamA: "x", TeamB: "y", Tables: []TableResult{{2, -1, SideA, SideNone}, winA2_0, winA2_0, winA2_0}},
		"unknown winner":     {TeamA: "x", TeamB: "y", Tables: []TableResult{{2, 0, "c", SideNone}, winA2_0, winA2_0, winA2_0}},
		"no-show is no game": {TeamA: "x", TeamB: "y", NoShow: SideA},
	} {
		if _, err := ScoreDuel(d); !errors.Is(err, ErrInvalidDuel) {
			t.Errorf("%s: err = %v, want ErrInvalidDuel", name, err)
		}
	}
}

func TestChampionshipDuelWinner(t *testing.T) {
	level := Duel{TeamA: "x", TeamB: "y", Tables: tables(2, 0, 2)}
	for _, tc := range []struct {
		name    string
		d       Duel
		captain Side
		want    Side
		err     error
	}{
		{"tables", Duel{TeamA: "x", TeamB: "y", Tables: tables(1, 3, 0)}, SideNone, SideA, nil},
		{"games", Duel{TeamA: "x", TeamB: "y", Tables: []TableResult{winA2_0, winA2_0, winB2_1, winB2_1}}, SideNone, SideA, nil},
		{"level awaits captains", level, SideNone, SideNone, ErrCaptainDeciderNeeded},
		{"captain a", level, SideA, SideA, nil},
		{"captain b", level, SideB, SideB, nil},
		{"captain in a decided duel", Duel{TeamA: "x", TeamB: "y", Tables: tables(4, 0, 0)}, SideB, SideNone, ErrInvalidDuel},
		{"no-show", Duel{TeamA: "x", TeamB: "y", NoShow: SideA}, SideNone, SideB, nil},
		{"no-show with captain", Duel{TeamA: "x", TeamB: "y", NoShow: SideA}, SideA, SideNone, ErrInvalidDuel},
		{"no-show with tables", Duel{TeamA: "x", TeamB: "y", NoShow: SideA, Tables: tables(4, 0, 0)}, SideNone, SideNone, ErrInvalidDuel},
	} {
		got, err := ChampionshipDuelWinner(tc.d, tc.captain)
		if got != tc.want || !errors.Is(err, tc.err) || (tc.err == nil) != (err == nil) {
			t.Errorf("%s = %q, %v; want %q, %v", tc.name, got, err, tc.want, tc.err)
		}
	}
}

func TestParseCompetitionFormat(t *testing.T) {
	for in, want := range map[string]CompetitionFormat{"": FormatLegacy, "legacy": FormatLegacy, "dach2027": FormatDACH2027} {
		if got, err := ParseCompetitionFormat(in); got != want || err != nil {
			t.Errorf("ParseCompetitionFormat(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := ParseCompetitionFormat("dach2028"); !errors.Is(err, ErrUnknownFormat) {
		t.Errorf("unknown format err = %v", err)
	}
}

func TestRelegationDuelWinner(t *testing.T) {
	d := Duel{TeamA: "x", TeamB: "y", Tables: tables(2, 0, 2)}
	if got, err := RelegationDuelWinner(d); got != SideNone || !errors.Is(err, ErrOfficialRulingNeeded) {
		t.Fatalf("level relegation: %v, %v", got, err)
	}
	d.Tables = tables(3, 0, 1)
	if got, err := RelegationDuelWinner(d); got != SideA || err != nil {
		t.Fatalf("decided relegation: %v, %v", got, err)
	}
}

func TestForfeitedTableGivesTheOpponentTwoGamesInTotal(t *testing.T) {
	for _, tc := range []struct {
		played       [2]int
		wantA, wantB int
	}{
		{[2]int{0, 0}, 2, 0},
		{[2]int{1, 0}, 2, 0},
		{[2]int{0, 1}, 2, 1},
		{[2]int{1, 1}, 2, 1},
	} {
		byB := TableResult{GamesA: tc.played[0], GamesB: tc.played[1], Winner: SideA, Forfeit: SideB}
		byA := mirror([]TableResult{byB})[0]
		for _, c := range []struct {
			name         string
			table        TableResult
			wantA, wantB int
			tablesA      int
		}{
			{"conceded by b", byB, tc.wantA, tc.wantB, 4},
			{"conceded by a", byA, tc.wantB, tc.wantA, 3},
		} {
			name := fmt.Sprintf("%s at %d–%d", c.name, c.table.GamesA, c.table.GamesB)
			if a, b := c.table.ScoredGames(); a != c.wantA || b != c.wantB {
				t.Errorf("%s scores %d–%d, want %d–%d", name, a, b, c.wantA, c.wantB)
			}
			s, err := ScoreDuel(Duel{TeamA: "x", TeamB: "y", Tables: []TableResult{winA2_0, winA2_0, winA2_0, c.table}})
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if s.TablesA != c.tablesA || s.TablesA+s.TablesB != 4 || s.GamesA != 6+c.wantA || s.GamesB != c.wantB {
				t.Errorf("%s: duel %+v, want tables %d and games %d–%d", name, s, c.tablesA, 6+c.wantA, c.wantB)
			}
		}
	}
}

func TestForfeitDecidesALevelDuelOnGames(t *testing.T) {
	// Level 2–2 on tables. Counting only the games played, a's concession at 1–1
	// would win a the duel 6:5.
	level := []TableResult{winA2_1, winA2_1, winB2_1, {GamesA: 1, GamesB: 1, Winner: SideB, Forfeit: SideA}}
	s, err := ScoreDuel(Duel{TeamA: "x", TeamB: "y", Tables: level})
	if err != nil || s.GamesA != 6 || s.GamesB != 6 || s.Winner != SideNone {
		t.Errorf("conceded at 1–1 = %+v, %v; want a draw at 6:6", s, err)
	}
	level[3] = TableResult{GamesA: 1, GamesB: 0, Winner: SideB, Forfeit: SideA}
	s, err = ScoreDuel(Duel{TeamA: "x", TeamB: "y", Tables: level})
	if err != nil || s.GamesA != 6 || s.GamesB != 6 || s.Winner != SideNone || s.PointsA != 1 {
		t.Errorf("conceded at 1–0 = %+v, %v; want a draw at 6:6", s, err)
	}
	level[3] = TableResult{GamesA: 0, GamesB: 1, Winner: SideB, Forfeit: SideA}
	s, err = ScoreDuel(Duel{TeamA: "x", TeamB: "y", Tables: level})
	if err != nil || s.GamesA != 5 || s.GamesB != 6 || s.Winner != SideB || s.PointsB != 3 {
		t.Errorf("conceded at 0–1 = %+v, %v; want b on games 5:6", s, err)
	}
}

func TestForfeitValidation(t *testing.T) {
	for name, tr := range map[string]TableResult{
		"winner is the conceding side": {GamesA: 1, GamesB: 0, Winner: SideA, Forfeit: SideA},
		"forfeit drawn":                {GamesA: 1, GamesB: 1, Winner: SideNone, Forfeit: SideB},
		"forfeit after the match":      {GamesA: 2, GamesB: 1, Winner: SideA, Forfeit: SideB},
		"double forfeit":               {Winner: SideNone, Forfeit: "both"},
	} {
		d := Duel{TeamA: "x", TeamB: "y", Tables: []TableResult{winA2_0, winA2_0, winA2_0, tr}}
		if _, err := ScoreDuel(d); !errors.Is(err, ErrInvalidDuel) {
			t.Errorf("%s: err = %v, want ErrInvalidDuel", name, err)
		}
	}
}
