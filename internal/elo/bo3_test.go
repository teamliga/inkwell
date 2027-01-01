package elo

import (
	"errors"
	"slices"
	"testing"
	"time"
)

var day = time.Date(2027, 2, 15, 19, 0, 0, 0, time.UTC)

func table(duel int64, no int, a, b int64, ga, gb int, w Outcome) Bo3 {
	return Bo3{Duel: duel, Table: no, Kind: KindTable, Scheduled: day.Add(time.Duration(duel) * time.Hour),
		Status: StatusCompleted, PlayerA: a, PlayerB: b, GamesA: ga, GamesB: gb, Winner: w}
}

func TestMethodFor(t *testing.T) {
	for format, want := range map[string]Method{"": PerGame, "legacy": PerGame, "dach2027": PerBo3} {
		if got, err := MethodFor(format); err != nil || got != want {
			t.Errorf("MethodFor(%q) = %v, %v, want %v", format, got, err, want)
		}
	}
	if _, err := MethodFor("dach2028"); !errors.Is(err, ErrUnknownFormat) {
		t.Errorf("unknown format: %v", err)
	}
}

func TestBo3RatedOnceWhateverTheGameCount(t *testing.T) {
	cfg := Config{Start: 1200, K: 32}
	sweep, err := ReplayBo3(cfg, []Bo3{table(1, 1, 1, 2, 2, 0, OutcomeA)})
	if err != nil {
		t.Fatal(err)
	}
	narrow, err := ReplayBo3(cfg, []Bo3{table(1, 1, 1, 2, 2, 1, OutcomeA)})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []map[int64]*Rating{sweep, narrow} {
		if !near(r[1].Rating, 1216) || !near(r[2].Rating, 1184) || r[1].Games != 1 || r[1].Wins != 1 || r[2].Losses != 1 {
			t.Errorf("one Bo3 win from level: %+v %+v, want 1216/1184 over one Bo3", *r[1], *r[2])
		}
	}
}

func TestBo3TimedDrawScoresHalf(t *testing.T) {
	cfg := Config{Start: 1200, K: 32}
	rows := []Bo3{
		table(1, 1, 1, 2, 2, 0, OutcomeA),
		table(2, 1, 1, 2, 1, 1, OutcomeDraw),
		table(3, 1, 3, 4, 0, 0, OutcomeDraw),
	}
	got, err := ReplayBo3(cfg, rows)
	if err != nil {
		t.Fatal(err)
	}
	want := Replay(cfg, []Game{{1, 2, 1}, {1, 2, 0.5}, {3, 4, 0.5}})
	for id, w := range want {
		if g := got[id]; !near(g.Rating, w.Rating) || g.Draws != w.Draws || g.Games != w.Games {
			t.Errorf("player %d = %+v, want %+v", id, *g, *w)
		}
	}
	if got[1].Draws != 1 || got[3].Draws != 1 || !near(got[3].Rating, 1200) {
		t.Errorf("draws: %+v %+v", *got[1], *got[3])
	}
}

func TestBo3LeavesOutForfeitsDecidersAndPending(t *testing.T) {
	forfeit := Bo3{Duel: 1, Table: 2, Kind: KindTable, Scheduled: day, Status: StatusForfeit, PlayerA: 3}
	decider := Bo3{Duel: 1, Kind: KindCaptainDecider, Scheduled: day, Status: StatusCompleted, PlayerA: 5, PlayerB: 6, GamesA: 1, Winner: OutcomeA}
	pending := Bo3{Duel: 1, Table: 3, Kind: KindTable, Scheduled: day, Status: StatusPending, PlayerA: 7, PlayerB: 8, GamesA: 1}
	games, err := Bo3Games([]Bo3{forfeit, table(1, 1, 1, 2, 1, 2, OutcomeB), decider, pending})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(games, []Game{{1, 2, 0}}) {
		t.Fatalf("games = %v, want only table 1", games)
	}
}

func TestBo3ForfeitOrConcessionAfterPlayExcluded(t *testing.T) {
	for _, status := range []Status{StatusForfeit, StatusConceded} {
		played := Bo3{Duel: 1, Table: 1, Kind: KindTable, Status: status, PlayerA: 1, PlayerB: 2, GamesA: 1, GamesB: 1}
		games, err := Bo3Games([]Bo3{played, table(1, 2, 3, 4, 2, 0, OutcomeA)})
		if err != nil || !slices.Equal(games, []Game{{3, 4, 1}}) {
			t.Errorf("%s at 1–1: games = %v, err = %v, want only table 2", status, games, err)
		}
	}
}

func TestBo3Invalid(t *testing.T) {
	for name, b := range map[string]Bo3{
		"same player":   table(1, 1, 1, 1, 2, 0, OutcomeA),
		"no player":     table(1, 1, 1, 0, 2, 0, OutcomeA),
		"three games":   table(1, 1, 1, 2, 3, 0, OutcomeA),
		"wrong winner":  table(1, 1, 1, 2, 2, 0, OutcomeB),
		"draw at 2–1":   table(1, 1, 1, 2, 2, 1, OutcomeDraw),
		"no outcome":    table(1, 1, 1, 2, 1, 0, OutcomeNone),
		"unknown kind":  {Duel: 1, Kind: "bo5", Status: StatusPending},
		"unknown state": {Duel: 1, Kind: KindTable, Status: "abandoned"},
		"negative rev":  {Duel: 1, Kind: KindTable, Status: StatusPending, Revision: -1},
	} {
		if _, err := Bo3Games([]Bo3{b}); !errors.Is(err, ErrInvalidBo3) {
			t.Errorf("%s: err = %v, want ErrInvalidBo3", name, err)
		}
	}
}

func TestBo3LatestRevisionWins(t *testing.T) {
	first := table(1, 1, 1, 2, 2, 0, OutcomeA)
	corrected := table(1, 1, 1, 2, 1, 2, OutcomeB)
	corrected.Revision = 1
	games, err := Bo3Games([]Bo3{corrected, first, table(1, 2, 3, 4, 2, 1, OutcomeA)})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(games, []Game{{1, 2, 0}, {3, 4, 1}}) {
		t.Fatalf("games = %v, want the correction only", games)
	}

	reopened := Bo3{Duel: 1, Table: 1, Kind: KindTable, Revision: 2, Scheduled: day, Status: StatusPending}
	games, err = Bo3Games([]Bo3{first, corrected, reopened})
	if err != nil || len(games) != 0 {
		t.Fatalf("reopened result: games = %v, err = %v, want none", games, err)
	}
}

func TestBo3DuplicateSubmissionCountsOnce(t *testing.T) {
	b := table(1, 1, 1, 2, 2, 0, OutcomeA)
	dup := b
	dup.Scheduled = b.Scheduled.In(time.FixedZone("CET", 3600))
	games, err := Bo3Games([]Bo3{b, dup, b})
	if err != nil || !slices.Equal(games, []Game{{1, 2, 1}}) {
		t.Fatalf("games = %v, err = %v, want one game", games, err)
	}
}

func TestBo3ConflictingRevision(t *testing.T) {
	a := table(1, 1, 1, 2, 2, 0, OutcomeA)
	b := table(1, 1, 1, 2, 0, 2, OutcomeB)
	if _, err := Bo3Games([]Bo3{a, b}); !errors.Is(err, ErrConflictingRevision) {
		t.Fatalf("err = %v, want ErrConflictingRevision", err)
	}
	b.Revision = 1
	if _, err := Bo3Games([]Bo3{a, b}); err != nil {
		t.Fatalf("a newer revision is a correction, not a conflict: %v", err)
	}
}

func TestBo3OrderIsScheduleDuelTable(t *testing.T) {
	cfg := Config{Start: 1200, K: 32}
	rows := []Bo3{
		table(2, 1, 1, 3, 2, 0, OutcomeA),
		table(1, 4, 1, 2, 0, 2, OutcomeB),
		table(1, 1, 1, 4, 2, 1, OutcomeA),
		table(1, 3, 2, 3, 1, 1, OutcomeDraw),
	}
	games, err := Bo3Games(rows)
	if err != nil {
		t.Fatal(err)
	}
	want := []Game{{1, 4, 1}, {2, 3, 0.5}, {1, 2, 0}, {1, 3, 1}}
	if !slices.Equal(games, want) {
		t.Fatalf("games = %v, want %v", games, want)
	}
	reversed := slices.Clone(rows)
	slices.Reverse(reversed)
	a, _ := ReplayBo3(cfg, rows)
	b, _ := ReplayBo3(cfg, reversed)
	for id := range a {
		if a[id].Rating != b[id].Rating {
			t.Errorf("player %d: %v vs %v depending on input order", id, a[id].Rating, b[id].Rating)
		}
	}
}

func TestBo3ReplayAfterCorrectionMatchesFreshReplay(t *testing.T) {
	cfg := Config{Start: 1200, K: 32}
	early := table(1, 1, 1, 2, 2, 0, OutcomeA)
	late := table(2, 1, 1, 3, 2, 1, OutcomeA)
	fixed := early
	fixed.Revision, fixed.GamesA, fixed.GamesB, fixed.Winner = 1, 1, 1, OutcomeDraw
	got, err := ReplayBo3(cfg, []Bo3{early, late, fixed})
	if err != nil {
		t.Fatal(err)
	}
	want := Replay(cfg, []Game{{1, 2, 0.5}, {1, 3, 1}})
	for id, w := range want {
		if !near(got[id].Rating, w.Rating) || got[id].Games != w.Games {
			t.Errorf("player %d = %+v, want %+v", id, *got[id], *w)
		}
	}
}

func permutations(rows []Bo3) [][]Bo3 {
	if len(rows) <= 1 {
		return [][]Bo3{slices.Clone(rows)}
	}
	var out [][]Bo3
	for i := range rows {
		rest := slices.Concat(rows[:i:i], rows[i+1:])
		for _, p := range permutations(rest) {
			out = append(out, append([]Bo3{rows[i]}, p...))
		}
	}
	return out
}

type plan struct {
	games []Game
	err   string
}

func planOf(t *testing.T, rows []Bo3) plan {
	t.Helper()
	games, held, err := PlanBo3(rows)
	if held != nil {
		t.Fatalf("held = %+v, want nothing ever held", held)
	}
	p := plan{games: games}
	if err != nil {
		p.err = err.Error()
	}
	return p
}

func samePlan(x, y plan) bool { return x.err == y.err && slices.Equal(x.games, y.games) }

func assertPermutationInvariant(t *testing.T, rows []Bo3) plan {
	t.Helper()
	want := planOf(t, rows)
	for _, p := range permutations(rows) {
		if got := planOf(t, p); !samePlan(got, want) {
			t.Fatalf("order %v: %+v, want %+v", p, got, want)
		}
	}
	return want
}

func rev(b Bo3, r int) Bo3 {
	b.Revision = r
	return b
}

func forfeitAfter(duel int64, no int, a, b int64, ga, gb int) Bo3 {
	f := table(duel, no, a, b, ga, gb, OutcomeNone)
	f.Status = StatusForfeit
	return f
}

func concededAfter(duel int64, no int, a, b int64, ga, gb int) Bo3 {
	f := forfeitAfter(duel, no, a, b, ga, gb)
	f.Status = StatusConceded
	return f
}

func TestBo3SupersededConflictDoesNotDependOnOrder(t *testing.T) {
	rows := []Bo3{
		table(1, 1, 1, 2, 2, 0, OutcomeA),
		table(1, 1, 1, 2, 0, 2, OutcomeB),
		rev(table(1, 1, 1, 2, 1, 1, OutcomeDraw), 1),
		table(1, 2, 3, 4, 2, 1, OutcomeA),
	}
	got := assertPermutationInvariant(t, rows)
	if got.err != "" || !slices.Equal(got.games, []Game{{1, 2, 0.5}, {3, 4, 1}}) {
		t.Fatalf("plan = %+v, want the correction to settle the old conflict", got)
	}
}

func TestBo3NewestConflictFailsInEveryOrder(t *testing.T) {
	rows := []Bo3{
		table(1, 1, 1, 2, 2, 0, OutcomeA),
		rev(table(1, 1, 1, 2, 2, 1, OutcomeA), 1),
		rev(table(1, 1, 1, 2, 1, 2, OutcomeB), 1),
		table(1, 2, 3, 4, 2, 1, OutcomeA),
	}
	got := assertPermutationInvariant(t, rows)
	if got.err == "" {
		t.Fatal("conflicting newest revision accepted")
	}
	if _, _, err := PlanBo3(rows); !errors.Is(err, ErrConflictingRevision) {
		t.Fatalf("err = %v, want ErrConflictingRevision", err)
	}
}

func TestBo3MalformedRowCorrectedLater(t *testing.T) {
	for name, bad := range map[string]Bo3{
		"wrong winner":    table(1, 1, 1, 2, 2, 0, OutcomeB),
		"same player":     table(1, 1, 1, 1, 2, 0, OutcomeA),
		"unknown status":  {Duel: 1, Table: 1, Kind: KindTable, Scheduled: day.Add(time.Hour), Status: "abandoned"},
		"forfeit at 2–0":  forfeitAfter(1, 1, 1, 2, 2, 0),
		"forfeit after 1": forfeitAfter(1, 1, 1, 2, 1, 0),
		"conceded at 0–2": concededAfter(1, 1, 1, 2, 0, 2),
	} {
		rows := []Bo3{bad, rev(table(1, 1, 1, 2, 2, 1, OutcomeA), 1)}
		got := assertPermutationInvariant(t, rows)
		if got.err != "" || !slices.Equal(got.games, []Game{{1, 2, 1}}) {
			t.Errorf("%s: plan = %+v, want the correction rated", name, got)
		}
		if _, err := Bo3Games(rows); err != nil {
			t.Errorf("%s: Bo3Games: %v", name, err)
		}
	}
}

func TestBo3MalformedIdentityFailsEvenWhenSuperseded(t *testing.T) {
	rows := []Bo3{
		{Duel: 1, Table: 1, Kind: "bo5", Status: StatusPending},
		table(1, 1, 1, 2, 2, 0, OutcomeA),
	}
	if _, _, err := PlanBo3(rows); !errors.Is(err, ErrInvalidBo3) {
		t.Fatalf("err = %v, want ErrInvalidBo3", err)
	}
	rows = []Bo3{{Duel: 1, Table: 1, Kind: KindTable, Revision: -1}, rev(table(1, 1, 1, 2, 2, 0, OutcomeA), 1)}
	if _, _, err := PlanBo3(rows); !errors.Is(err, ErrInvalidBo3) {
		t.Fatalf("negative revision: err = %v, want ErrInvalidBo3", err)
	}
}

func TestBo3ForfeitAfterPlayExcludedNotHeld(t *testing.T) {
	cfg := Config{Start: 1200, K: 32}
	rows := []Bo3{
		table(1, 1, 1, 2, 2, 0, OutcomeA),
		rev(forfeitAfter(1, 2, 3, 4, 0, 1), 2),
		table(2, 1, 1, 3, 1, 2, OutcomeB),
	}
	got, err := RateBo3(cfg, rows)
	if err != nil {
		t.Fatal(err)
	}
	want := Replay(cfg, []Game{{1, 2, 1}, {1, 3, 0}})
	for id, w := range want {
		if g := got.Ratings[id]; g == nil || !near(g.Rating, w.Rating) || g.Games != w.Games {
			t.Errorf("player %d = %+v, want %+v", id, g, *w)
		}
	}
	if len(got.Held) != 0 {
		t.Errorf("held = %+v, want none", got.Held)
	}
	if got.Ratings[4] != nil || got.Ratings[3].Games != 1 {
		t.Errorf("forfeited table rated: %+v %+v", got.Ratings[3], got.Ratings[4])
	}
	replayed, err := ReplayBo3(cfg, rows)
	if err != nil || len(replayed) != len(got.Ratings) {
		t.Errorf("ReplayBo3 = %v, %v, want the same ratings as RateBo3", replayed, err)
	}
	assertPermutationInvariant(t, rows)
}

func TestBo3ForfeitCorrectedToResult(t *testing.T) {
	cfg := Config{Start: 1200, K: 32}
	rows := []Bo3{
		forfeitAfter(1, 1, 1, 2, 1, 0),
		rev(table(1, 1, 1, 2, 1, 1, OutcomeDraw), 1),
	}
	got, err := RateBo3(cfg, rows)
	if err != nil {
		t.Fatalf("err = %v, want the correction rated", err)
	}
	if got.Ratings[1].Draws != 1 || !near(got.Ratings[1].Rating, 1200) {
		t.Errorf("player 1 = %+v, want one timed draw", *got.Ratings[1])
	}
	assertPermutationInvariant(t, rows)

	rows = []Bo3{table(1, 1, 1, 2, 2, 0, OutcomeA), rev(forfeitAfter(1, 1, 1, 2, 1, 1), 1)}
	got, err = RateBo3(cfg, rows)
	if err != nil || len(got.Held) != 0 || len(got.Ratings) != 0 {
		t.Fatalf("result corrected to a forfeit: %+v, %v, want it unrated", got, err)
	}
}

func TestBo3CorrectionToConcessionKeepsRestOfDuel(t *testing.T) {
	cfg := Config{Start: 1200, K: 32}
	t2 := table(1, 2, 3, 4, 2, 1, OutcomeA)
	rows := []Bo3{
		table(1, 1, 1, 2, 2, 0, OutcomeA),
		t2,
		rev(concededAfter(1, 2, 3, 4, 1, 1), 1),
		table(1, 3, 5, 6, 1, 1, OutcomeDraw),
		table(1, 4, 7, 8, 0, 2, OutcomeB),
		table(2, 1, 3, 5, 2, 0, OutcomeA),
	}
	got := assertPermutationInvariant(t, rows)
	want := []Game{{1, 2, 1}, {5, 6, 0.5}, {7, 8, 0}, {3, 5, 1}}
	if got.err != "" || !slices.Equal(got.games, want) {
		t.Fatalf("plan = %+v, want games %v", got, want)
	}
	rated, err := RateBo3(cfg, rows)
	if err != nil {
		t.Fatal(err)
	}
	fresh := Replay(cfg, want)
	for id, w := range fresh {
		if g := rated.Ratings[id]; g == nil || !near(g.Rating, w.Rating) || g.Games != w.Games {
			t.Errorf("player %d = %+v, want %+v as if the conceded table never counted", id, g, *w)
		}
	}
	if rated.Ratings[4] != nil {
		t.Errorf("conceding opponent rated: %+v", *rated.Ratings[4])
	}

	restored := rev(t2, 2)
	games, err := Bo3Games(append(slices.Clone(rows), restored))
	if err != nil || !slices.Contains(games, Game{3, 4, 1}) || len(games) != 5 {
		t.Errorf("concession corrected back to a result: games = %v, err = %v", games, err)
	}

	sameRev := rev(t2, 1)
	if _, err := Bo3Games(append(slices.Clone(rows), sameRev)); !errors.Is(err, ErrConflictingRevision) {
		t.Errorf("result and concession at one revision: err = %v, want ErrConflictingRevision", err)
	}
}

func TestBo3ConcessionMatchesForfeit(t *testing.T) {
	for _, ga := range []int{0, 1} {
		f, err := Bo3Games([]Bo3{forfeitAfter(1, 1, 1, 2, ga, 1), table(1, 2, 3, 4, 2, 0, OutcomeA)})
		if err != nil {
			t.Fatal(err)
		}
		c, err := Bo3Games([]Bo3{concededAfter(1, 1, 1, 2, ga, 1), table(1, 2, 3, 4, 2, 0, OutcomeA)})
		if err != nil || !slices.Equal(f, c) {
			t.Errorf("at %d–1: conceded %v (%v), forfeit %v", ga, c, err, f)
		}
	}
	unplayed := Bo3{Duel: 1, Table: 1, Kind: KindTable, Status: StatusConceded, PlayerA: 1}
	if games, err := Bo3Games([]Bo3{unplayed}); err != nil || len(games) != 0 {
		t.Errorf("unplayed concession: %v, %v", games, err)
	}
}

func TestBo3AheadOnTimeWins(t *testing.T) {
	rows := []Bo3{table(1, 1, 1, 2, 1, 0, OutcomeA), table(1, 2, 3, 4, 0, 1, OutcomeB), table(1, 3, 5, 6, 1, 1, OutcomeDraw)}
	games, err := Bo3Games(rows)
	if err != nil || !slices.Equal(games, []Game{{1, 2, 1}, {3, 4, 0}, {5, 6, 0.5}}) {
		t.Fatalf("games = %v, err = %v, want a win each way and a draw", games, err)
	}
	for name, b := range map[string]Bo3{
		"1–0 won by the player behind": table(1, 1, 1, 2, 1, 0, OutcomeB),
		"1–1 as a win":                 table(1, 1, 1, 2, 1, 1, OutcomeA),
		"0–0 as a win":                 table(1, 1, 1, 2, 0, 0, OutcomeA),
	} {
		if _, err := Bo3Games([]Bo3{b}); !errors.Is(err, ErrInvalidBo3) {
			t.Errorf("%s: err = %v, want ErrInvalidBo3", name, err)
		}
	}
	if games, err := Bo3Games([]Bo3{table(1, 1, 1, 2, 1, 0, OutcomeDraw)}); err != nil || !slices.Equal(games, []Game{{1, 2, 0.5}}) {
		t.Errorf("a draw at 1–0 from before the rule: %v, %v, want it rated as stored", games, err)
	}
}

func TestBo3SimultaneousTables(t *testing.T) {
	at := func(b Bo3) Bo3 {
		b.Scheduled = day
		return b
	}
	rows := []Bo3{
		at(table(2, 1, 5, 6, 2, 0, OutcomeA)),
		at(table(1, 3, 1, 6, 1, 1, OutcomeDraw)),
		at(forfeitAfter(1, 2, 3, 4, 1, 0)),
		at(table(1, 1, 1, 2, 0, 2, OutcomeB)),
		at(rev(table(2, 2, 2, 5, 1, 1, OutcomeDraw), 1)),
	}
	got := assertPermutationInvariant(t, rows)
	want := []Game{{1, 2, 0}, {1, 6, 0.5}, {5, 6, 1}, {2, 5, 0.5}}
	if got.err != "" || !slices.Equal(got.games, want) {
		t.Fatalf("plan = %+v, want games %v", got, want)
	}
}

func TestBo3ErrorsJoinedInOrder(t *testing.T) {
	rows := []Bo3{
		forfeitAfter(1, 1, 1, 2, 1, 0),
		table(3, 1, 1, 2, 2, 0, OutcomeB),
		table(2, 1, 3, 3, 2, 0, OutcomeA),
	}
	got := assertPermutationInvariant(t, rows)
	if got.games != nil {
		t.Fatalf("plan = %+v, want only the error", got)
	}
	_, err := RateBo3(Config{Start: 1200, K: 32}, rows)
	if !errors.Is(err, ErrInvalidBo3) {
		t.Fatalf("err = %v, want ErrInvalidBo3", err)
	}
	want := "invalid Bo3: duel 2 table 1 players 3 and 3\ninvalid Bo3: duel 3 table 1 winner \"b\" at 2–0"
	if err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestBo3ForfeitScoreOutOfRangeIsInvalid(t *testing.T) {
	for name, b := range map[string]Bo3{
		"already won":          forfeitAfter(1, 1, 1, 2, 2, 1),
		"negative":             forfeitAfter(1, 1, 1, 2, -1, 0),
		"conceded already won": concededAfter(1, 1, 1, 2, 2, 0),
		"conceded negative":    concededAfter(1, 1, 1, 2, 0, -1),
	} {
		if _, err := RateBo3(Config{Start: 1200, K: 32}, []Bo3{b}); !errors.Is(err, ErrInvalidBo3) {
			t.Errorf("%s: err = %v, want ErrInvalidBo3", name, err)
		}
	}
}

func TestInvalidPlayersAfterPlayAndDeciderStatus(t *testing.T) {
	for _, row := range []Bo3{
		{Duel: 1, Table: 1, Kind: KindTable, Status: StatusForfeit, GamesA: 1, PlayerB: 2},
		{Duel: 1, Table: 1, Kind: KindTable, Status: StatusForfeit, GamesA: 1, PlayerA: 2, PlayerB: 2},
		{Duel: 1, Table: 1, Kind: KindTable, Status: StatusConceded, GamesB: 1, PlayerA: 2},
		{Duel: 1, Kind: KindCaptainDecider, Status: "typo"},
	} {
		if _, _, err := PlanBo3([]Bo3{row}); !errors.Is(err, ErrInvalidBo3) {
			t.Errorf("%+v: %v", row, err)
		}
	}
	decider := Bo3{Duel: 1, Kind: KindCaptainDecider, Status: StatusConceded, PlayerA: 1, PlayerB: 2}
	if games, err := Bo3Games([]Bo3{decider}); err != nil || len(games) != 0 {
		t.Errorf("conceded decider: %v, %v", games, err)
	}
}
