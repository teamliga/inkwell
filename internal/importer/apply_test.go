package importer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"inkwell/internal/store"
)

func ptr[T any](v T) *T { return &v }

type testDB struct {
	st   *store.Store
	path string
	ro   *sql.DB
}

func newTestDB(t *testing.T) *testDB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "inkwell.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ro, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ro.Close() })
	return &testDB{st: st, path: path, ro: ro}
}

// query joins the rows of a query, columns by "|" and rows by " ".
func (db *testDB) query(t *testing.T, q string, args ...any) string {
	t.Helper()
	rows, err := db.ro.Query(q, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	var out []string
	for rows.Next() {
		raw := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range raw {
			ptrs[i] = &raw[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		v := make([]string, len(raw))
		for i, r := range raw {
			v[i] = formatValue(r)
		}
		out = append(out, strings.Join(v, "|"))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, " ")
}

func (db *testDB) dataVersion(t *testing.T) int64 {
	t.Helper()
	v, err := db.st.DataVersion(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func games(results ...string) []GameRow {
	var out []GameRow
	for i, r := range results {
		g := GameRow{GameNo: i + 1, Winner: r}
		if r == "draw" {
			g.Overtime = true
		}
		out = append(out, g)
	}
	return out
}

func table(no int, a, b string, deckA, deckB *int64, results ...string) PairingRow {
	return PairingRow{TableNo: no, PlayerASourceID: ptr("player:" + a), PlayerBSourceID: ptr("player:" + b),
		DeckA: deckA, DeckB: deckB, InkA: ptr("amber_steel"), InkB: ptr("amethyst_ruby"), Games: games(results...)}
}

// testPlan is one season of two teams, Owls and Foxes, with a regular match,
// one not played yet and a relegation match.
func testPlan() *Plan {
	owls, foxes := "team:1", "team:2"
	p := &Plan{
		Seasons: []SeasonRow{{ID: 1, SourceID: "season:1", Name: "Saison 1", StartsOn: ptr("2026-06-01"), IsCurrent: true,
			PlayoffDivisions: 1, DirectMoves: 1, StartElo: 1200, KFactor: 32, EloIncludesPlayoffs: true}},
		Teams: []TeamRow{
			{SourceID: owls, Slug: "amber-owls", Name: "Amber Owls", Short: ptr("OWL"), LogoScale: 1, Active: true, SortOrder: 1},
			{SourceID: foxes, Slug: "copper-foxes", Name: "Copper Foxes", LogoScale: 1.2, Active: true, SortOrder: 2},
		},
		SeasonTeams: []SeasonTeamRow{{SeasonID: 1, TeamSourceID: owls, Division: 1}, {SeasonID: 1, TeamSourceID: foxes, Division: 1}},
		Matchdays: []MatchdayRow{{SourceID: "matchday:1:1", SeasonID: 1, No: 1, DateFrom: ptr("2026-06-01"),
			DateTo: ptr("2026-06-14"), SetNo: ptr(5)}},
		Matches: []MatchRow{
			{ID: 4, SourceID: "match:4", SeasonID: 1, MatchdaySourceID: ptr("matchday:1:1"), Stage: "regular",
				TeamASourceID: owls, TeamBSourceID: foxes, ScheduledAt: ptr("2026-06-03T18:00:00Z"), Published: true,
				HasResult: true, StreamURL: ptr("https://twitch.tv/x"),
				Tables: []PairingRow{
					table(1, "nova", "kit", ptr(int64(101)), ptr(int64(102)), "a", "a"),
					table(2, "hoot", "vixen", nil, nil, "b", "draw"),
					table(3, "pip", "tod", nil, nil, "a"),
				}},
			{ID: 5, SourceID: "match:5", SeasonID: 1, MatchdaySourceID: ptr("matchday:1:1"), Stage: "regular",
				TeamASourceID: foxes, TeamBSourceID: owls},
			{SourceID: "relegation:1:1", SeasonID: 1, Stage: "div1_relegation", TeamASourceID: foxes, TeamBSourceID: owls,
				ScheduledAt: ptr("2026-08-02T16:00:00Z"), Published: true, HasResult: true, ScoreA: ptr(0), ScoreB: ptr(1)},
		},
		Decks: []DeckRow{
			{ID: 101, SourceID: "deck:101", MatchID: 4, TeamSourceID: owls, Slot: 1, PlayerSourceID: "player:nova",
				Name: ptr("Steelsong"), Inks: "amber_steel", List: "4 Tipo - Growing Son\n4 Be Our Guest"},
			{ID: 102, SourceID: "deck:102", MatchID: 4, TeamSourceID: foxes, Slot: 1, PlayerSourceID: "player:kit",
				Inks: "amethyst_ruby", List: "4 Mickey Mouse - Brave Little Tailor"},
		},
		Files: []FileRow{
			{Kind: FileLogo, OwnerSourceID: owls, URL: "/team-logo/owls"},
			{Kind: FilePhoto, OwnerSourceID: "player:hoot", URL: "/player-image/7"},
		},
		Warnings: []string{"match:4 sides differ between list and detail"},
	}
	for _, pl := range []struct{ slug, name, team string }{
		{"nova", "Nova", owls}, {"hoot", "Hoot", owls}, {"pip", "Pip", owls},
		{"kit", "Kit", foxes}, {"vixen", "Vixen", foxes}, {"tod", "Tod", foxes},
	} {
		p.Players = append(p.Players, PlayerRow{SourceID: "player:" + pl.slug, Slug: pl.slug, Name: pl.name})
		role := "player"
		if pl.slug == "kit" {
			role = "captain"
		}
		p.Rosters = append(p.Rosters, RosterRow{SeasonID: 1, PlayerSourceID: "player:" + pl.slug, TeamSourceID: pl.team, Role: role})
	}
	p.Players[1].Nickname = ptr("Hooty")
	return p
}

type stubSink map[string]SavedFile

func (s stubSink) Save(_ context.Context, f FileRow, _ bool) (SavedFile, error) {
	saved, ok := s[f.URL]
	if !ok {
		return SavedFile{}, &FileProblem{URL: f.URL, Reason: "not found"}
	}
	return saved, nil
}

type recordingSink struct{ urls []string }

func (s *recordingSink) Save(_ context.Context, f FileRow, _ bool) (SavedFile, error) {
	s.urls = append(s.urls, f.URL)
	return SavedFile{Path: "private/players" + f.URL, New: true}, nil
}

type countingSink struct{ calls int }

func (s *countingSink) Save(context.Context, FileRow, bool) (SavedFile, error) {
	s.calls++
	return SavedFile{Path: "uploads/teams/x.png", New: true}, nil
}

var testSink = stubSink{"/team-logo/owls": {Path: "uploads/teams/0123.png", New: true}}

func apply(t *testing.T, db *testDB, plan *Plan) *Diff {
	t.Helper()
	diff, err := Apply(context.Background(), db.st, plan, testSink, false)
	if err != nil {
		t.Fatal(err)
	}
	return diff
}

func tableDiff(t *testing.T, d *Diff, name string) TableDiff {
	t.Helper()
	for _, td := range d.Tables {
		if td.Table == name {
			return td
		}
	}
	t.Fatalf("no diff for %s", name)
	return TableDiff{}
}

func counts(td TableDiff) string {
	return fmt.Sprintf("+%d ~%d =%d −%d stale %d", len(td.Added), len(td.Changed), td.Unchanged, len(td.Removed), len(td.Stale))
}

func TestApplyIntoEmptyStore(t *testing.T) {
	db := newTestDB(t)
	v0 := db.dataVersion(t)
	diff := apply(t, db, testPlan())

	for name, want := range map[string]string{
		"seasons": "+1 ~0 =0 −0 stale 0", "teams": "+2 ~0 =0 −0 stale 0", "players": "+6 ~0 =0 −0 stale 0",
		"rosters": "+6 ~0 =0 −0 stale 0", "matches": "+3 ~0 =0 −0 stale 0", "decks": "+2 ~0 =0 −0 stale 0",
	} {
		if got := counts(tableDiff(t, diff, name)); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	if g := diff.Games; fmt.Sprint(g.Matches) != "[match:4]" || g.Added != 5 || g.Removed != 0 {
		t.Errorf("games diff = %+v", g)
	}
	if fmt.Sprint(diff.Files.New) != "[uploads/teams/0123.png]" {
		t.Errorf("new files = %v", diff.Files.New)
	}
	if len(diff.Warnings) != 2 || !strings.Contains(diff.Warnings[1], "/player-image/7") {
		t.Errorf("warnings = %q", diff.Warnings)
	}
	if v := db.dataVersion(t); v != v0+1 {
		t.Errorf("data_version %d → %d, want one bump", v0, v)
	}

	if got := db.query(t, "SELECT id, is_current, k_factor FROM seasons"); got != "1|1|32" {
		t.Errorf("seasons = %s", got)
	}
	if got := db.query(t, "SELECT slug, logo_path FROM teams ORDER BY slug"); got != "amber-owls|uploads/teams/0123.png copper-foxes|NULL" {
		t.Errorf("teams = %s", got)
	}
	if got := db.query(t, "SELECT id, source_id, matchday_id IS NULL, score_a, score_b, is_live FROM matches ORDER BY id"); got !=
		"4|match:4|0|NULL|NULL|0 5|match:5|0|NULL|NULL|0 6|relegation:1:1|1|0|1|0" {
		t.Errorf("matches = %s", got)
	}
	if got := db.query(t, `SELECT g.table_no || '.' || g.game_no, g.winner, g.overtime, g.awarded, g.a_on_play IS NULL
		FROM games g ORDER BY 1`); got != "1.1|a|0|0|1 1.2|a|0|0|1 2.1|b|0|0|1 2.2|draw|1|0|1 3.1|a|0|0|1" {
		t.Errorf("games = %s", got)
	}
	if got := db.query(t, `SELECT pr.table_no, pa.slug, pb.slug, pr.deck_a, pr.deck_b FROM pairings pr
		JOIN players pa ON pa.id = pr.player_a JOIN players pb ON pb.id = pr.player_b WHERE pr.table_no = 1`); got != "1|nova|kit|101|102" {
		t.Errorf("table 1 = %s", got)
	}
	if got := db.query(t, "SELECT r.role, p.slug FROM rosters r JOIN players p ON p.id = r.player_id WHERE r.role = 'captain'"); got != "captain|kit" {
		t.Errorf("captains = %s", got)
	}
}

func TestApplyTwiceChangesNothing(t *testing.T) {
	db := newTestDB(t)
	apply(t, db, testPlan())
	v := db.dataVersion(t)
	diff := apply(t, db, testPlan())
	if !diff.Empty() {
		t.Fatalf("second import changed something:\n%s", diff)
	}
	for _, td := range diff.Tables {
		if len(td.Stale) > 0 {
			t.Errorf("%s: stale %v", td.Table, td.Stale)
		}
	}
	if got := counts(tableDiff(t, diff, "matches")); got != "+0 ~0 =3 −0 stale 0" {
		t.Errorf("matches: %s", got)
	}
	if got := db.dataVersion(t); got != v {
		t.Errorf("data_version %d → %d after an import that changed nothing", v, got)
	}
	if !strings.Contains(diff.String(), "matches        +0 ~0 =3 stale 0\n") {
		t.Errorf("diff:\n%s", diff)
	}
}

func TestApplyReportsChanges(t *testing.T) {
	db := newTestDB(t)
	apply(t, db, testPlan())
	plan := testPlan()
	plan.Matches[1].Published, plan.Matches[1].HasResult = true, true
	plan.Matches[1].Tables = []PairingRow{table(1, "kit", "nova", nil, nil, "b", "b")}
	plan.Matches[0].Tables[2].Games = games("a", "b")
	plan.Players[2].Name = "Pippa"
	diff := apply(t, db, plan)

	out := diff.String()
	for _, want := range []string{
		"  ~ match:5  published 0→1, has_result 0→1\n",
		"  ~ player:pip  name Pip→Pippa\n",
		"games          replaced for 2 matches (+3 −0)\n",
		"  ~ match:4\n  ~ match:5\n",
		"warnings       match:4 sides differ between list and detail\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("diff lacks %q:\n%s", want, out)
		}
	}
	if Apply2 := apply(t, db, plan); !Apply2.Empty() {
		t.Errorf("re-import of the changed plan:\n%s", Apply2)
	}
}

func TestApplyKeepsWhatThePlanNoLongerHas(t *testing.T) {
	db := newTestDB(t)
	apply(t, db, testPlan())
	plan := testPlan()
	plan.Matches = plan.Matches[:1]
	plan.Teams[1].Short = ptr("FOX")
	diff := apply(t, db, plan)
	if got := counts(tableDiff(t, diff, "matches")); got != "+0 ~0 =1 −0 stale 2" {
		t.Errorf("matches: %s", got)
	}
	if !strings.Contains(diff.String(), "  stale relegation:1:1  2026-08-02 Copper Foxes – Amber Owls (div1_relegation)\n") {
		t.Errorf("diff:\n%s", diff)
	}
	if got := db.query(t, "SELECT count(*) FROM matches"); got != "3" {
		t.Errorf("%s matches left", got)
	}
}

func TestApplyMovesTheCurrentSeason(t *testing.T) {
	db := newTestDB(t)
	apply(t, db, testPlan())
	plan := testPlan()
	plan.Seasons[0].IsCurrent = false
	plan.Seasons = append(plan.Seasons, SeasonRow{ID: 2, SourceID: "season:2", Name: "Saison 2", IsCurrent: true,
		PlayoffDivisions: 2, DirectMoves: 2, StartElo: 1200, KFactor: 32})
	apply(t, db, plan)
	if got := db.query(t, "SELECT id, is_current FROM seasons ORDER BY id"); got != "1|0 2|1" {
		t.Errorf("seasons = %s", got)
	}
}

func TestApplyRefusesTheDemoDatabase(t *testing.T) {
	db := newTestDB(t)
	err := db.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO meta (key, value) VALUES ('demo_seed', 2)")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	sink := &countingSink{}
	if _, err := Apply(context.Background(), db.st, testPlan(), sink, false); !errors.Is(err, ErrDemoDatabase) {
		t.Fatalf("Apply into a demo database: %v", err)
	}
	if sink.calls != 0 {
		t.Errorf("%d files fetched for a refused database", sink.calls)
	}
	if got := db.query(t, "SELECT count(*) FROM seasons"); got != "0" {
		t.Errorf("%s seasons written", got)
	}
}

func TestApplyMergesAPlayerWhoseSlugBecameAnAlias(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	first := testPlan()
	first.Files = append(first.Files, FileRow{Kind: FilePhoto, OwnerSourceID: "player:nova", URL: "/nova.png"})
	sink := stubSink{"/nova.png": {Path: "private/players/nova.png", New: true}}
	if _, err := Apply(ctx, db.st, first, sink, false); err != nil {
		t.Fatal(err)
	}
	if err := db.st.AddAlias(ctx, "nova", "owl-nova", ""); err != nil {
		t.Fatal(err)
	}

	// The source now spells nova owl-nova everywhere but in match 5, which it
	// no longer has: that table has to move over.
	plan := testPlan()
	rename := func(s *string) {
		if s != nil && *s == "player:nova" {
			*s = "player:owl-nova"
		}
	}
	plan.Players[0] = PlayerRow{SourceID: "player:owl-nova", Slug: "owl-nova", Name: "Owl Nova"}
	plan.Rosters[0].PlayerSourceID = "player:owl-nova"
	plan.Decks[0].PlayerSourceID = "player:owl-nova"
	for i := range plan.Matches[0].Tables {
		rename(plan.Matches[0].Tables[i].PlayerASourceID)
	}
	if err := db.st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO pairings (match_id, table_no, player_a) SELECT 5, 1, id FROM players WHERE slug = 'nova'`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	plan.Matches = append(plan.Matches[:1], plan.Matches[2:]...)

	diff := apply(t, db, plan)
	if got := db.query(t, "SELECT count(*) FROM players WHERE slug = 'nova'"); got != "0" {
		t.Errorf("nova still there")
	}
	if got := db.query(t, `SELECT pr.match_id || '.' || pr.table_no FROM pairings pr JOIN players p ON p.id = pr.player_a
		WHERE p.slug = 'owl-nova' ORDER BY 1`); got != "4.1 5.1" {
		t.Errorf("owl-nova's tables = %s", got)
	}
	if got := db.query(t, `SELECT d.id FROM deck_submissions d JOIN players p ON p.id = d.player_id WHERE p.slug = 'owl-nova'`); got != "101" {
		t.Errorf("owl-nova's decks = %s", got)
	}
	if got := db.query(t, `SELECT p.slug FROM rosters r JOIN players p ON p.id = r.player_id WHERE r.team_id = 1 ORDER BY 1`); got != "hoot owl-nova pip" {
		t.Errorf("owls' roster = %s", got)
	}
	players := tableDiff(t, diff, "players")
	if got := counts(players); got != "+1 ~0 =5 −1 stale 0" {
		t.Errorf("players: %s", got)
	}
	if !strings.Contains(diff.String(), "  − player:nova  Nova\n") {
		t.Errorf("diff:\n%s", diff)
	}
}

func TestApplyMovesARelegationMatchOutOfTheWayOnce(t *testing.T) {
	db := newTestDB(t)
	apply(t, db, testPlan())
	plan := testPlan()
	for _, id := range []int64{6, 7} {
		plan.Matches = append(plan.Matches, MatchRow{ID: id, SourceID: fmt.Sprintf("match:%d", id), SeasonID: 1,
			MatchdaySourceID: ptr("matchday:1:1"), Stage: "regular", TeamASourceID: "team:1", TeamBSourceID: "team:2"})
	}
	diff := apply(t, db, plan)
	if got := db.query(t, "SELECT id || ':' || source_id FROM matches ORDER BY id"); got != "4:match:4 5:match:5 6:match:6 7:match:7 8:relegation:1:1" {
		t.Errorf("matches = %s", got)
	}
	if n := strings.Count(diff.String(), "relegation:1:1 moved"); n != 1 || !strings.Contains(diff.String(), "relegation:1:1 moved from id 6 to 8 for match:6") {
		t.Errorf("diff:\n%s", diff)
	}
}

func TestApplyRefusesDuplicateSourceIDs(t *testing.T) {
	db := newTestDB(t)
	plan := testPlan()
	plan.Matches = append(plan.Matches, plan.Matches[2])
	plan.Players = append(plan.Players, plan.Players[0])
	_, err := Apply(context.Background(), db.st, plan, nil, false)
	if err == nil || !strings.Contains(err.Error(), "more than once: player:nova, relegation:1:1") {
		t.Fatalf("Apply of a plan with duplicates: %v", err)
	}
	if got := db.query(t, "SELECT count(*) FROM seasons"); got != "0" {
		t.Errorf("%s seasons written", got)
	}
}

func TestApplyRekeysARelegationMatchOnceTheSourceNumbersIt(t *testing.T) {
	db := newTestDB(t)
	apply(t, db, testPlan())
	plan := testPlan()
	rel := &plan.Matches[2]
	rel.ID = 40
	rel.Tables = []PairingRow{table(1, "kit", "nova", nil, nil, "a", "b")}
	plan.Decks = append(plan.Decks, DeckRow{ID: 103, SourceID: "deck:103", MatchID: 40, TeamSourceID: "team:2", Slot: 1,
		PlayerSourceID: "player:kit", Inks: "amber_steel", List: "4 Be Our Guest"})
	err := db.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO pairings (match_id, table_no) VALUES (6, 1);
			INSERT INTO games (match_id, table_no, game_no, winner) VALUES (6, 1, 1, 'b');
			INSERT INTO deck_submissions (id, source_id, match_id, team_id, slot, player_id, inks, list)
				SELECT 103, 'deck:103', 6, 2, 1, id, 'amber_steel', '4 Be Our Guest' FROM players WHERE slug = 'kit'`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	diff := apply(t, db, plan)
	if got := db.query(t, "SELECT id FROM matches WHERE source_id = 'relegation:1:1'"); got != "40" {
		t.Errorf("relegation match is %s, want 40", got)
	}
	if got := db.query(t, "SELECT match_id || '.' || table_no || '.' || game_no || ':' || winner FROM games WHERE match_id IN (6, 40) ORDER BY 1"); got != "40.1.1:a 40.1.2:b" {
		t.Errorf("games = %s", got)
	}
	if got := db.query(t, "SELECT match_id FROM deck_submissions WHERE id = 103"); got != "40" {
		t.Errorf("deck 103 in match %s", got)
	}
	if !strings.Contains(diff.String(), "relegation:1:1 moved from id 6 to 40") {
		t.Errorf("diff:\n%s", diff)
	}
	if again := apply(t, db, plan); !again.Empty() {
		t.Errorf("re-import:\n%s", again)
	}
}

func TestApplyAdoptsATeamThatChangedSourceID(t *testing.T) {
	db := newTestDB(t)
	first := testPlan()
	renameTeam(first, "team:2", "team:name:Copper Foxes")
	apply(t, db, first)

	diff := apply(t, db, testPlan())
	if got := db.query(t, "SELECT id || ':' || source_id FROM teams WHERE slug = 'copper-foxes'"); got != "2:team:2" {
		t.Errorf("foxes = %s", got)
	}
	if !strings.Contains(diff.String(), "team:name:Copper Foxes is team:2 now") {
		t.Errorf("diff:\n%s", diff)
	}

	back := testPlan()
	renameTeam(back, "team:2", "team:name:Copper Foxes")
	back.Teams[1].Active = false
	diff = apply(t, db, back)
	if got := db.query(t, "SELECT id || ':' || source_id || ':' || active FROM teams WHERE slug = 'copper-foxes'"); got != "2:team:2:0" {
		t.Errorf("foxes after leaving /api/teams = %s", got)
	}
	if got := counts(tableDiff(t, diff, "teams")); got != "+0 ~1 =1 −0 stale 0" {
		t.Errorf("teams: %s\n%s", got, diff)
	}
	if got := counts(tableDiff(t, diff, "season_teams")); got != "+0 ~0 =2 −0 stale 0" {
		t.Errorf("season_teams: %s\n%s", got, diff)
	}
	if again := apply(t, db, back); !again.Empty() {
		t.Errorf("re-import:\n%s", again)
	}
}

func renameTeam(p *Plan, from, to string) {
	swap := func(s *string) {
		if *s == from {
			*s = to
		}
	}
	for i := range p.Teams {
		swap(&p.Teams[i].SourceID)
	}
	for i := range p.SeasonTeams {
		swap(&p.SeasonTeams[i].TeamSourceID)
	}
	for i := range p.Rosters {
		swap(&p.Rosters[i].TeamSourceID)
	}
	for i := range p.Matches {
		swap(&p.Matches[i].TeamASourceID)
		swap(&p.Matches[i].TeamBSourceID)
	}
	for i := range p.Decks {
		swap(&p.Decks[i].TeamSourceID)
	}
	for i := range p.Files {
		swap(&p.Files[i].OwnerSourceID)
	}
}

func TestApplyLeavesAPhotoAnAdminChanged(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	plan := testPlan()
	plan.Files = append(plan.Files, FileRow{Kind: FilePhoto, OwnerSourceID: "player:nova", URL: "/nova.png"},
		FileRow{Kind: FilePhoto, OwnerSourceID: "player:kit", URL: "/kit.png"})
	sink := stubSink{"/nova.png": {Path: "private/players/nova.png", New: true}, "/kit.png": {Path: "private/players/kit.png", New: true}}
	if _, err := Apply(ctx, db.st, plan, sink, false); err != nil {
		t.Fatal(err)
	}
	id := func(slug string) int64 {
		var id int64
		if err := db.ro.QueryRow("SELECT id FROM players WHERE slug = ?", slug).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	// Nova's photo is removed on request.
	if _, err := db.st.SetPlayerPhoto(ctx, id("nova"), nil, nil); err != nil {
		t.Fatal(err)
	}
	// The same files again change nothing: Nova's photo stays away.
	if _, err := Apply(ctx, db.st, plan, sink, false); err != nil {
		t.Fatal(err)
	}
	const q = "SELECT slug, image_path FROM players WHERE slug IN ('kit', 'nova') ORDER BY slug"
	if got := db.query(t, q); got != "kit|private/players/kit.png nova|NULL" {
		t.Fatalf("after the same import: %s", got)
	}
	// A new photo for Kit replaces the old one.
	sink["/kit.png"] = SavedFile{Path: "private/players/kit2.png", New: true}
	if _, err := Apply(ctx, db.st, plan, sink, false); err != nil {
		t.Fatal(err)
	}
	if got := db.query(t, q); got != "kit|private/players/kit2.png nova|NULL" {
		t.Fatalf("after a new photo: %s", got)
	}
}

func TestApplyLeavesAnErasedPlayerAlone(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	plan := testPlan()
	if _, err := Apply(ctx, db.st, plan, stubSink{}, false); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := db.ro.QueryRow("SELECT id FROM players WHERE slug = 'nova'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.st.ErasePlayer(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	before := db.query(t, "SELECT count(*) FROM rosters WHERE player_id = "+strconv.FormatInt(id, 10))
	// Nova's photo isn't even fetched again; Kit's still is.
	plan.Files = append(plan.Files, FileRow{Kind: FilePhoto, OwnerSourceID: "player:nova", URL: "/nova.png"},
		FileRow{Kind: FilePhoto, OwnerSourceID: "player:kit", URL: "/kit.png"})
	sink := &recordingSink{}
	diff, err := Apply(ctx, db.st, plan, sink, false)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(sink.urls, "/nova.png") || !slices.Contains(sink.urls, "/kit.png") || slices.Contains(diff.Files.New, "private/players/nova.png") {
		t.Fatalf("fetched %v, new files %v", sink.urls, diff.Files.New)
	}
	if got := db.query(t, "SELECT slug, name, nickname FROM players WHERE id = "+strconv.FormatInt(id, 10)); got != "geloescht-"+strconv.FormatInt(id, 10)+"|"+store.ErasedName+"|NULL" {
		t.Fatalf("after the import: %s", got)
	}
	if got := db.query(t, "SELECT count(*) FROM players WHERE slug = 'nova'"); got != "0" {
		t.Fatalf("nova is back: %s", got)
	}
	if got := db.query(t, "SELECT count(*) FROM players WHERE instr(source_id, 'nova') > 0"); got != "0" {
		t.Fatal("the source key still holds the name")
	}
	if got := db.query(t, "SELECT count(*), count(name) FROM deck_submissions WHERE player_id = "+strconv.FormatInt(id, 10)); got != "1|0" {
		t.Fatalf("decks and their names after the import: %s", got)
	}
	// The plan's nova is still the erased row, so the same import again finds
	// nothing new and nothing left over.
	if diff, err = Apply(ctx, db.st, plan, sink, false); err != nil {
		t.Fatal(err)
	}
	for _, td := range diff.Tables {
		if len(td.Added)+len(td.Changed)+len(td.Removed)+len(td.Stale) > 0 {
			t.Errorf("%s: added %v, changed %v, removed %v, stale %v", td.Table, td.Added, td.Changed, td.Removed, td.Stale)
		}
	}
	if got := db.query(t, "SELECT count(*) FROM rosters WHERE player_id = "+strconv.FormatInt(id, 10)); got != before || got == "0" {
		t.Fatalf("rosters %s, were %s", got, before)
	}
}
