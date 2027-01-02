package importer

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"inkwell/internal/api"
)

// ownSnapshot is what our API serves for testPlan, read as if it were the
// original's.
func ownSnapshot(t *testing.T, db *testDB) *Snapshot {
	t.Helper()
	h := api.New(db.st, "https://liga.example")
	get := func(path string, v any) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: %d", path, rec.Code)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
			t.Fatal(err)
		}
	}
	snap := &Snapshot{Seasons: []int{1}, Standings: map[int]map[int]*Standings{1: {1: {}}}, Elo: map[int]*EloRanking{1: {}}}
	get("/api/table/1?season=1", snap.Standings[1][1])
	get("/api/public/elo?season=1", snap.Elo[1])
	return snap
}

func verify(t *testing.T, db *testDB, snap *Snapshot, plan *Plan) *Report {
	t.Helper()
	r, err := Verify(context.Background(), db.st, snap, plan)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestVerifyMatchesOwnOutput(t *testing.T) {
	db := newTestDB(t)
	plan := testPlan()
	apply(t, db, plan)
	snap := ownSnapshot(t, db)
	if r := verify(t, db, snap, plan); r.Failed() || len(r.Expected) > 0 || r.Checks != 2+1+6 {
		t.Fatalf("report:\n%s", r)
	}
}

func TestVerifyReportsDifferences(t *testing.T) {
	db := newTestDB(t)
	plan := testPlan()
	apply(t, db, plan)

	snap := ownSnapshot(t, db)
	snap.Standings[1][1].Rows[0].Points++
	snap.Elo[1].KFactor = 24
	players := snap.Elo[1].Divisions[0].Players
	players[0].Elo += 5
	players[1].Games++
	r := verify(t, db, snap, plan)
	out := r.String()
	for _, want := range []string{
		"FAIL table S1 D1 amber-owls: points 3 here, 4 on the original\n",
		"FAIL elo S1: kFactor 32 here, 24 on the original\n",
		"FAIL elo S1 D1 " + players[0].Slug + ": elo ",
		"FAIL elo S1 D1 " + players[1].Slug + ": games ",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
	if !r.Failed() {
		t.Error("not failed")
	}
}

// split makes p two rows of the original, hoot-old with p's drawn game and hoot
// with the rest.
func split(div *EloDivision, p EloPlayer) {
	for i := range div.Players {
		if div.Players[i].Slug == p.Slug {
			div.Players[i].Games--
		}
	}
	p.Slug, p.Games, p.Wins, p.Losses = "hoot-old", 1, 0, 0
	div.Players = append(div.Players, p)
}

func TestVerifyExpectsMergedIdentities(t *testing.T) {
	db := newTestDB(t)
	plan := testPlan()
	apply(t, db, plan)
	snap := ownSnapshot(t, db)
	div := &snap.Elo[1].Divisions[0]
	var hoot EloPlayer
	for i, p := range div.Players {
		switch p.Slug {
		case "hoot":
			hoot = p
		case "kit":
			div.Players[i].Elo -= 2
		}
	}
	split(div, hoot)
	plan.Aliases = map[string]string{"hoot-old": "hoot"}

	r := verify(t, db, snap, plan)
	if r.Failed() {
		t.Fatalf("report:\n%s", r)
	}
	out := r.String()
	for _, want := range []string{
		"expected elo S1 D1: hoot and hoot-old are one player here (hoot)\n",
		"expected elo S1 D1 kit: elo ",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
}

func findPlayer(div *EloDivision, slug string) *EloPlayer {
	for i := range div.Players {
		if div.Players[i].Slug == slug {
			return &div.Players[i]
		}
	}
	return nil
}

func TestVerifyComparesRenamedPlayersExactly(t *testing.T) {
	db := newTestDB(t)
	plan := testPlan()
	apply(t, db, plan)
	snap := ownSnapshot(t, db)
	div := &snap.Elo[1].Divisions[0]
	hoot := findPlayer(div, "hoot")
	hoot.Slug = "hoot-old"
	hoot.Games += 2
	findPlayer(div, "kit").Elo -= 2
	plan.Aliases = map[string]string{"hoot-old": "hoot"}

	r := verify(t, db, snap, plan)
	out := r.String()
	for _, want := range []string{"FAIL elo S1 D1 hoot (was hoot-old): games 2 here, 4 on the original\n", "FAIL elo S1 D1 kit: elo "} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
}

func TestVerifyChecksMergedRowsAddUp(t *testing.T) {
	db := newTestDB(t)
	plan := testPlan()
	apply(t, db, plan)
	snap := ownSnapshot(t, db)
	div := &snap.Elo[1].Divisions[0]
	split(div, *findPlayer(div, "hoot"))
	findPlayer(div, "hoot-old").Wins = 1
	plan.Aliases = map[string]string{"hoot-old": "hoot"}

	r := verify(t, db, snap, plan)
	if !strings.Contains(r.String(), "FAIL elo S1 D1 hoot (hoot and hoot-old): wins 0 here, 1 on the original\n") {
		t.Errorf("report:\n%s", r)
	}
}

func TestVerifyCapsRankShifts(t *testing.T) {
	db := newTestDB(t)
	plan := testPlan()
	apply(t, db, plan)
	snap := ownSnapshot(t, db)
	div := &snap.Elo[1].Divisions[0]
	split(div, *findPlayer(div, "hoot"))
	findPlayer(div, "kit").Rank += 2
	findPlayer(div, "tod").Rank += 3
	plan.Aliases = map[string]string{"hoot-old": "hoot"}

	out := verify(t, db, snap, plan).String()
	if !strings.Contains(out, "expected elo S1 D1 kit: rank ") || !strings.Contains(out, "FAIL elo S1 D1 tod: rank ") {
		t.Errorf("report:\n%s", out)
	}
}

// moveDown puts the first player other than hoot three places lower on the
// original's list, past players whose rating is off by gap.
func moveDown(div *EloDivision, gap float64) string {
	var others []*EloPlayer
	for i := range div.Players {
		if p := &div.Players[i]; !strings.HasPrefix(p.Slug, "hoot") {
			others = append(others, p)
		}
	}
	slices.SortFunc(others, func(a, b *EloPlayer) int { return a.Rank - b.Rank })
	moved := others[0]
	rank := others[3].Rank
	for _, p := range others[1:4] {
		p.Rank--
		p.Elo = moved.Elo + gap
	}
	moved.Rank = rank
	return moved.Slug
}

func TestVerifyExplainsRankShiftsByDrift(t *testing.T) {
	for _, c := range []struct {
		gap  float64
		want string
	}{
		{2, "expected elo S1 D1 %s: rank %d here, %d on the original (the players in between are within 3 points)\n"},
		{9, "FAIL elo S1 D1 %s: rank %d here, %d on the original\n"},
	} {
		db := newTestDB(t)
		plan := testPlan()
		apply(t, db, plan)
		snap := ownSnapshot(t, db)
		div := &snap.Elo[1].Divisions[0]
		split(div, *findPlayer(div, "hoot"))
		plan.Aliases = map[string]string{"hoot-old": "hoot"}
		before := map[string]int{}
		for _, p := range div.Players {
			before[p.Slug] = p.Rank
		}
		slug := moveDown(div, c.gap)
		want := fmt.Sprintf(c.want, slug, before[slug], findPlayer(div, slug).Rank)
		if out := verify(t, db, snap, plan).String(); !strings.Contains(out, want) {
			t.Errorf("gap %v: report lacks %q:\n%s", c.gap, want, out)
		}
	}
}

func TestVerifyFailsASubWhoseOwnGamesAreMappedWrong(t *testing.T) {
	snap, _ := fetchFixture(t)
	plan, err := Map(snap, novaAlias, MapOptions{OldRulesThrough: 1})
	if err != nil {
		t.Fatal(err)
	}
	flipped := false
	for mi := range plan.Matches {
		m := &plan.Matches[mi]
		for ti := range m.Tables {
			tbl := &m.Tables[ti]
			if m.SeasonID != 2 || deref(tbl.PlayerBSourceID) != "player:tufts" || m.TeamBSourceID != "team:8" || flipped {
				continue
			}
			for gi := range tbl.Games {
				g := &tbl.Games[gi]
				g.Winner = map[string]string{"a": "b", "b": "a", "draw": "draw"}[g.Winner]
			}
			flipped = true
		}
	}
	if !flipped {
		t.Fatal("no table of tufts for Lantern Lynx in season 2")
	}
	db := newTestDB(t)
	apply(t, db, plan)
	out := verify(t, db, snap, plan).String()
	if !strings.Contains(out, "FAIL elo S2 D2 tufts: wins ") && !strings.Contains(out, "FAIL elo S2 D2 tufts: losses ") {
		t.Errorf("report:\n%s", out)
	}
}

func TestVerifyKnowsAnErasedPlayer(t *testing.T) {
	db := newTestDB(t)
	plan := testPlan()
	apply(t, db, plan)
	snap := ownSnapshot(t, db)
	if _, err := db.st.ErasePlayer(context.Background(), db.id(t, "SELECT id FROM players WHERE slug = 'nova'"), nil); err != nil {
		t.Fatal(err)
	}
	apply(t, db, plan)
	r := verify(t, db, snap, plan)
	if r.Failed() {
		t.Errorf("report:\n%s", r)
	}
}
