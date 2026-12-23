package importer

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"inkwell/internal/store"
)

func (db *testDB) id(t *testing.T, q string, args ...any) int64 {
	t.Helper()
	var id int64
	if err := db.ro.QueryRow(q, args...).Scan(&id); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return id
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestApplyKeepsWhatAnAdminEdited(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	apply(t, db, testPlan())
	st := db.st

	se, err := st.SeasonAdmin(ctx, 1)
	must(t, err)
	se.Name, se.KFactor = "Saison Eins", 24
	must(t, st.UpdateSeason(ctx, 1, se.SeasonSettings, nil))
	foxes := db.id(t, "SELECT id FROM teams WHERE source_id = 'team:2'")
	must(t, st.UpdateTeam(ctx, foxes, store.TeamSettings{Slug: "kupferfuechse", Name: "Kupferfüchse", LogoScale: 1.2, Active: true, SortOrder: 2}, nil))
	owls := db.id(t, "SELECT id FROM teams WHERE source_id = 'team:1'")
	must(t, st.SetTeamLogo(ctx, owls, nil, nil))
	pip := db.id(t, "SELECT id FROM players WHERE source_id = 'player:pip'")
	must(t, st.UpdatePlayer(ctx, pip, store.PlayerSettings{Slug: "pippa", Name: "Pippa"}, nil))
	md := db.id(t, "SELECT id FROM matchdays WHERE source_id = 'matchday:1:1'")
	must(t, st.UpdateMatchday(ctx, md, store.MatchdaySettings{No: 1, DateFrom: "2026-06-02", DateTo: "2026-06-15", SetNo: ptr(5)}, nil))

	plan := testPlan()
	plan.Players[5].Name = "Toddy"
	plan.Matches[1].Published, plan.Matches[1].HasResult = true, true
	plan.Matches[1].Tables = []PairingRow{table(1, "kit", "nova", nil, nil, "b", "b")}
	diff := apply(t, db, plan)

	for q, want := range map[string]string{
		"SELECT name, k_factor, is_current FROM seasons":                                 "Saison Eins|24|1",
		"SELECT slug, name, logo_path FROM teams ORDER BY id":                            "amber-owls|Amber Owls|NULL kupferfuechse|Kupferfüchse|NULL",
		"SELECT slug, name FROM players WHERE source_id IN ('player:pip', 'player:tod')": "pippa|Pippa tod|Toddy",
		"SELECT date_from, date_to FROM matchdays":                                       "2026-06-02|2026-06-15",
		"SELECT count(*) FROM teams":                                                     "2",
	} {
		if got := db.query(t, q); got != want {
			t.Errorf("%s = %s, want %s", q, got, want)
		}
	}
	if got, want := db.query(t, "SELECT team_a, team_b, has_result FROM matches WHERE source_id = 'match:5'"), fmt.Sprintf("%d|%d|1", foxes, owls); got != want {
		t.Errorf("match 5 = %s, want %s", got, want)
	}
	if got := db.query(t, "SELECT count(*) FROM games WHERE match_id = 5"); got != "2" {
		t.Errorf("match 5 has %s games", got)
	}

	for name, want := range map[string]string{
		"seasons": "+0 ~0 =0 −0 stale 0 kept 1", "teams": "+0 ~0 =0 −0 stale 0 kept 2",
		"players": "+0 ~1 =4 −0 stale 0 kept 1", "matchdays": "+0 ~0 =0 −0 stale 0 kept 1",
	} {
		if got := keptCounts(tableDiff(t, diff, name)); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	out := diff.String()
	for _, want := range []string{
		"teams          +0 ~0 =0 stale 0 kept 2\n",
		"  kept team:2  Kupferfüchse (admin edit)\n",
		"  kept season:1  Saison Eins (admin edit)\n",
		"  kept player:pip  Pippa (admin edit)\n",
		"  kept matchday:1:1  Saison 1, Spieltag 1 (admin edit)\n",
		"  ~ player:tod  name Tod→Toddy\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("diff lacks %q:\n%s", want, out)
		}
	}

	if again := apply(t, db, plan); !again.Empty() {
		t.Errorf("re-import:\n%s", again)
	}
}

func keptCounts(td TableDiff) string {
	return fmt.Sprintf("%s kept %d", counts(td), len(td.Kept))
}

func TestApplyKeepsARosterAnAdminEdited(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	apply(t, db, testPlan())
	st := db.st
	foxes := db.id(t, "SELECT id FROM teams WHERE source_id = 'team:2'")
	rex, err := st.CreatePlayer(ctx, store.PlayerSettings{Slug: "rex", Name: "Rex"}, nil)
	must(t, err)
	must(t, st.SetRoster(ctx, rex, 1, foxes, "sub", nil))

	plan := testPlan()
	plan.Rosters[1].Role = "captain"
	plan.Rosters[4].Role = "sub"
	diff := apply(t, db, plan)

	const q = `SELECT t.source_id, p.slug, r.role FROM rosters r JOIN players p ON p.id = r.player_id JOIN teams t ON t.id = r.team_id
		ORDER BY t.source_id, p.slug`
	if got, want := db.query(t, q),
		"team:1|hoot|captain team:1|nova|player team:1|pip|player team:2|kit|captain team:2|rex|sub team:2|tod|player team:2|vixen|player"; got != want {
		t.Errorf("rosters = %s\nwant %s", got, want)
	}
	rosters := tableDiff(t, diff, "rosters")
	if got := keptCounts(rosters); got != "+0 ~1 =2 −0 stale 1 kept 1" {
		t.Errorf("rosters: %s\n%s", got, diff)
	}
	if !strings.Contains(diff.String(), "  kept 1 team:2  Copper Foxes (admin edit)\n") {
		t.Errorf("diff:\n%s", diff)
	}
}

func TestAdminRosterChangesMarkBothTeams(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	apply(t, db, testPlan())
	st := db.st
	owls := db.id(t, "SELECT id FROM teams WHERE source_id = 'team:1'")
	foxes := db.id(t, "SELECT id FROM teams WHERE source_id = 'team:2'")
	rex, err := st.CreatePlayer(ctx, store.PlayerSettings{Slug: "rex", Name: "Rex"}, nil)
	must(t, err)
	const q = "SELECT team_id, roster_edited_at IS NOT NULL FROM season_teams ORDER BY team_id"
	must(t, st.SetRoster(ctx, rex, 1, owls, "player", nil))
	if got := db.query(t, q); got != "1|1 2|0" {
		t.Fatalf("after putting rex on the owls: %s", got)
	}
	must(t, st.SetRoster(ctx, rex, 1, foxes, "player", nil))
	if got := db.query(t, q); got != "1|1 2|1" {
		t.Fatalf("after moving rex to the foxes: %s", got)
	}

	db2 := newTestDB(t)
	apply(t, db2, testPlan())
	rex2, err := db2.st.CreatePlayer(ctx, store.PlayerSettings{Slug: "rex", Name: "Rex"}, nil)
	must(t, err)
	must(t, db2.st.SetRoster(ctx, rex2, 1, foxes, "player", nil))
	must(t, db2.st.RemoveRoster(ctx, rex2, 1, nil))
	if got := db2.query(t, q); got != "1|0 2|1" {
		t.Fatalf("after a roster removal: %s", got)
	}
}

func TestApplyKeepsAnEntryAndTheCurrentSeasonAnAdminChose(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	first := testPlan()
	first.Teams = append(first.Teams, TeamRow{SourceID: "team:3", Slug: "jade-otters", Name: "Jade Otters", LogoScale: 1, Active: true})
	first.SeasonTeams = append(first.SeasonTeams, SeasonTeamRow{SeasonID: 1, TeamSourceID: "team:3", Division: 2})
	apply(t, db, first)
	otters := db.id(t, "SELECT id FROM teams WHERE source_id = 'team:3'")
	must(t, db.st.SetTeamEntry(ctx, otters, 1, store.TeamEntry{Division: 1}, nil))
	next, err := db.st.CreateSeason(ctx, store.SeasonSettings{Name: "Saison 9", StartsOn: "2027-01-01", PlayoffDivisions: 2,
		DirectMoves: 2, StartElo: 1200, KFactor: 32}, true, nil)
	must(t, err)

	plan := testPlan()
	plan.Teams, plan.SeasonTeams = first.Teams, first.SeasonTeams
	plan.Seasons = append(plan.Seasons, SeasonRow{ID: 5, SourceID: "season:5", Name: "Saison 5", IsCurrent: true,
		PlayoffDivisions: 2, DirectMoves: 2, StartElo: 1200, KFactor: 32})
	plan.Seasons[0].IsCurrent = false
	diff := apply(t, db, plan)
	if got := db.query(t, "SELECT division FROM season_teams WHERE team_id = ?", otters); got != "1" {
		t.Errorf("otters' division %s, want the admin's 1", got)
	}
	if got := db.query(t, "SELECT id FROM seasons WHERE is_current"); got != strconv.FormatInt(next, 10) {
		t.Errorf("current season %s, want the admin's %d", got, next)
	}
	if want := "  kept 1 team:3  Jade Otters (admin edit)\n"; !strings.Contains(diff.String(), want) {
		t.Errorf("diff lacks %q:\n%s", want, diff)
	}
	// Season 5 was written, only not made current: a warning, not kept.
	if want := "season:5 not made current: an admin chose Saison 9"; !slices.Contains(diff.Warnings, want) {
		t.Errorf("warnings lack %q:\n%s", want, diff)
	}
	if kept := tableDiff(t, diff, "seasons").Kept; len(kept) != 0 {
		t.Errorf("seasons kept: %v", kept)
	}

	// Made current again by an admin, an imported season stays current; the
	// plan's current season, edited too, is kept for both reasons.
	se, err := db.st.SeasonAdmin(ctx, 5)
	must(t, err)
	se.Name = "Saison Fünf"
	must(t, db.st.UpdateSeason(ctx, 5, se.SeasonSettings, nil))
	must(t, db.st.SetCurrentSeason(ctx, 1, nil))
	diff = apply(t, db, plan)
	if got := db.query(t, "SELECT id FROM seasons WHERE is_current"); got != "1" {
		t.Errorf("current season %s, want 1", got)
	}
	if want := "  kept season:5  Saison Fünf (admin edit; not made current: an admin chose Saison 1)\n"; !strings.Contains(diff.String(), want) {
		t.Errorf("diff lacks %q:\n%s", want, diff)
	}
}

func TestApplyLeavesOutATeamAnAdminTookOutOfTheSeason(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	withOtters := func() *Plan {
		p := testPlan()
		p.Teams = append(p.Teams, TeamRow{SourceID: "team:3", Slug: "jade-otters", Name: "Jade Otters", LogoScale: 1, Active: true})
		p.SeasonTeams = append(p.SeasonTeams, SeasonTeamRow{SeasonID: 1, TeamSourceID: "team:3", Division: 2})
		p.Players = append(p.Players, PlayerRow{SourceID: "player:otto", Slug: "otto", Name: "Otto"})
		p.Rosters = append(p.Rosters, RosterRow{SeasonID: 1, PlayerSourceID: "player:otto", TeamSourceID: "team:3", Role: "player"})
		return p
	}
	apply(t, db, withOtters())
	otters := db.id(t, "SELECT id FROM teams WHERE source_id = 'team:3'")
	otto := db.id(t, "SELECT id FROM players WHERE slug = 'otto'")
	must(t, db.st.RemoveRoster(ctx, otto, 1, nil))
	must(t, db.st.RemoveTeamEntry(ctx, otters, 1, nil))

	const entries = `SELECT (SELECT count(*) FROM season_teams WHERE team_id = ?1) || ' ' || (SELECT count(*) FROM rosters WHERE team_id = ?1)`
	diff := apply(t, db, withOtters())
	if got := db.query(t, entries, otters); got != "0 0" {
		t.Errorf("entries and roster after the import = %s", got)
	}
	if !diff.Empty() {
		t.Errorf("the import changed something:\n%s", diff)
	}
	if out := diff.String(); strings.Count(out, "  kept 1 team:3  not here (taken out by an admin)\n") != 2 {
		t.Errorf("diff:\n%s", out)
	}
	if e, err := db.st.AdminEdits(ctx); err != nil || !slices.Equal(e.Removed[1], []string{"team:3"}) {
		t.Errorf("the check doesn't know of the removal: %+v, %v", e, err)
	}

	// Entered again by an admin, the team keeps the roster the admin emptied.
	must(t, db.st.SetTeamEntry(ctx, otters, 1, store.TeamEntry{Division: 1}, nil))
	apply(t, db, withOtters())
	if got := db.query(t, entries, otters); got != "1 0" {
		t.Errorf("entries and roster once entered again = %s", got)
	}

	// A match in the source brings the team back as the source has it.
	must(t, db.st.RemoveTeamEntry(ctx, otters, 1, nil))
	plan := withOtters()
	plan.Matches = append(plan.Matches, MatchRow{ID: 6, SourceID: "match:6", SeasonID: 1, MatchdaySourceID: ptr("matchday:1:1"),
		Stage: "regular", TeamASourceID: "team:1", TeamBSourceID: "team:3"})
	diff = apply(t, db, plan)
	if got := db.query(t, entries, otters); got != "1 1" {
		t.Errorf("entries and roster with a match = %s", got)
	}
	if want := "1 team:3: an admin took this team out of the season, but the source has matches for it: entered again"; !slices.Contains(diff.Warnings, want) {
		t.Errorf("warnings = %q", diff.Warnings)
	}
	if got := db.query(t, "SELECT count(*) FROM removed_season_teams"); got != "0" {
		t.Errorf("%s removals left", got)
	}

	// A match an admin gave to other teams doesn't.
	db.adminWrite(t, fmt.Sprintf("UPDATE matches SET team_b = 2, edited_at = '2026-11-01T00:00:00Z' WHERE team_b = %d", otters))
	must(t, db.st.RemoveRoster(ctx, otto, 1, nil))
	must(t, db.st.RemoveTeamEntry(ctx, otters, 1, nil))
	apply(t, db, plan)
	if got := db.query(t, entries, otters); got != "0 0" {
		t.Errorf("entries and roster with an edited match = %s", got)
	}

	// Deleted here, the team comes back, but not into the season.
	must(t, db.st.DeleteTeam(ctx, otters, nil))
	apply(t, db, plan)
	otters = db.id(t, "SELECT id FROM teams WHERE source_id = 'team:3'")
	if got := db.query(t, entries, otters); got != "0 0" {
		t.Errorf("entries and roster of the deleted team = %s", got)
	}
}

func TestApplyRekeysATeamPastARemovalOfItsDeletedNamesake(t *testing.T) {
	ctx := context.Background()
	for _, again := range []bool{false, true} {
		db := newTestDB(t)
		plan := func(source string) *Plan {
			p := testPlan()
			p.Teams = append(p.Teams, TeamRow{SourceID: source, Slug: "jade-otters", Name: "Jade Otters", LogoScale: 1, Active: true})
			p.SeasonTeams = append(p.SeasonTeams, SeasonTeamRow{SeasonID: 1, TeamSourceID: source, Division: 2})
			return p
		}
		otters := func() int64 { return db.id(t, "SELECT id FROM teams WHERE slug = 'jade-otters'") }
		apply(t, db, plan("team:3"))
		must(t, db.st.RemoveTeamEntry(ctx, otters(), 1, nil))
		must(t, db.st.DeleteTeam(ctx, otters(), nil))
		apply(t, db, plan("team:name:Jade Otters"))
		want := "1"
		if again {
			must(t, db.st.RemoveTeamEntry(ctx, otters(), 1, nil))
			want = "0"
		}
		apply(t, db, plan("team:3"))
		if got := db.query(t, "SELECT count(*) FROM season_teams WHERE team_id = ?", otters()); got != want {
			t.Errorf("removed again %v: %s entries, want %s", again, got, want)
		}
		if !again {
			must(t, db.st.RemoveTeamEntry(ctx, otters(), 1, nil))
		}
	}
}

func TestRemovingATeamTheSourceNeverHadLeavesNoTrace(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	apply(t, db, testPlan())
	id, err := db.st.CreateTeam(ctx, store.TeamSettings{Slug: "own", Name: "Own", LogoScale: 1}, nil)
	must(t, err)
	must(t, db.st.SetTeamEntry(ctx, id, 1, store.TeamEntry{Division: 1}, nil))
	must(t, db.st.RemoveTeamEntry(ctx, id, 1, nil))
	if got := db.query(t, "SELECT count(*) FROM removed_season_teams"); got != "0" {
		t.Errorf("%s removals", got)
	}
}

func TestRunLeavesOutARemovedTeam(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	must(t, db.st.AddAlias(ctx, "nova", "owl-nova", ""))
	var log strings.Builder
	opt := fixtureOptions(t, t.TempDir(), &log)
	opt.NoFiles = true
	run(t, db, opt)
	quokkas := db.id(t, "SELECT id FROM teams WHERE name = 'Quill Quokkas'")
	db.adminWrite(t, fmt.Sprintf(`UPDATE matches SET edited_at = '2026-11-01T00:00:00Z',
		team_a = iif(team_a = %[1]d, (SELECT id FROM teams WHERE name = 'Tide Turtles'), team_a),
		team_b = iif(team_b = %[1]d, (SELECT id FROM teams WHERE name = 'Tide Turtles'), team_b) WHERE %[1]d IN (team_a, team_b)`, quokkas))
	must(t, db.st.RemoveTeamEntry(ctx, quokkas, 1, nil))
	if res := run(t, db, opt); res.Report.Failed() {
		t.Errorf("import with a removed team:\n%s%s", res.Diff, res.Report)
	}
	if got := db.query(t, "SELECT count(*) FROM season_teams WHERE team_id = ?", quokkas); got != "0" {
		t.Errorf("the removed team is back")
	}
}

func TestApplyKeepsADuplicateAnAdminWorkedOn(t *testing.T) {
	ctx := context.Background()
	type edit func(*store.Store, int64) error
	sql := func(q string) edit {
		return func(st *store.Store, id int64) error {
			return st.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec(q, id); return err })
		}
	}
	for reason, edit := range map[string]edit{
		"admin edit": func(st *store.Store, id int64) error {
			p, err := st.PlayerAdmin(ctx, id, 0)
			if err != nil {
				return err
			}
			p.Nickname = ptr("Supernova")
			return st.UpdatePlayer(ctx, id, p.PlayerSettings, nil)
		},
		"admin edit (photo)": func(st *store.Store, id int64) error {
			_, err := st.SetPlayerPhoto(ctx, id, ptr("private/players/own.png"), nil)
			return err
		},
		"player_photo_consents": func(st *store.Store, id int64) error {
			return st.SetPlayerPhotoConsent(ctx, id, true, nil, time.Now())
		},
		"player_attestations": sql("INSERT INTO player_attestations (player_id, kind, attested_at) VALUES (?, 'min_age_13', '2026-11-01T00:00:00Z')"),
		"roster_memberships": sql(`INSERT INTO roster_memberships (season_id, team_id, player_id, kind, joined_at)
			VALUES (1, 1, ?, 'initial', '2026-11-01T00:00:00Z')`),
		"community_players": sql("INSERT INTO community_players (name, name_key, player_id, created_at) VALUES ('Nova', 'nova', ?, '2026-11-01T00:00:00Z')"),
	} {
		t.Run(reason, func(t *testing.T) {
			db := newTestDB(t)
			apply(t, db, testPlan())
			nova := db.id(t, "SELECT id FROM players WHERE slug = 'nova'")
			must(t, edit(db.st, nova))
			db.adminWrite(t, "UPDATE matches SET edited_at = '2026-11-01T00:00:00Z' WHERE source_id = 'match:4'")
			must(t, db.st.AddAlias(ctx, "nova", "owl-nova", ""))
			plan := testPlan()
			plan.Players = append(plan.Players, PlayerRow{SourceID: "player:owl-nova", Slug: "owl-nova", Name: "Owl Nova"})
			plan.Players = plan.Players[1:]
			plan.Rosters[0].PlayerSourceID = "player:owl-nova"
			plan.Decks[0].PlayerSourceID = "player:owl-nova"
			plan.Matches[0].Tables[0].PlayerASourceID = ptr("player:owl-nova")
			diff := apply(t, db, plan)
			if got := db.query(t, "SELECT id FROM players WHERE slug = 'nova'"); got != strconv.FormatInt(nova, 10) {
				t.Errorf("nova = %q, want the edited duplicate kept", got)
			}
			name, _, _ := strings.Cut(reason, " (")
			if want := "player:nova is an alias of owl-nova: its results moved over, but it stays because of data entered here (" + name + ")"; !slices.Contains(diff.Warnings, want) {
				t.Errorf("warnings = %q", diff.Warnings)
			}
			if got := db.query(t, `SELECT (SELECT count(*) FROM rosters WHERE player_id = ?1) + (SELECT count(*) FROM pairings WHERE ?1 IN (player_a, player_b))`, nova); got != "0" {
				t.Errorf("%s places left with nova", got)
			}
			if diff := apply(t, db, plan); !diff.Empty() {
				t.Errorf("the second import changed something:\n%s", diff)
			}
		})
	}
}

func TestApplyMovesTheCurrentSeasonToAnEditedOne(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	plan := testPlan()
	plan.Seasons = append(plan.Seasons, SeasonRow{ID: 2, SourceID: "season:2", Name: "Saison 2",
		PlayoffDivisions: 2, DirectMoves: 2, StartElo: 1200, KFactor: 32})
	apply(t, db, plan)
	se, err := db.st.SeasonAdmin(ctx, 2)
	must(t, err)
	se.Name = "Saison Zwei"
	must(t, db.st.UpdateSeason(ctx, 2, se.SeasonSettings, nil))

	plan.Seasons[0].IsCurrent, plan.Seasons[1].IsCurrent = false, true
	diff := apply(t, db, plan)
	if got := db.query(t, "SELECT id, name, is_current FROM seasons ORDER BY id"); got != "1|Saison 1|0 2|Saison Zwei|1" {
		t.Errorf("seasons = %s", got)
	}
	if want := "  kept season:2  Saison Zwei (admin edit)\n"; !strings.Contains(diff.String(), want) {
		t.Errorf("diff lacks %q:\n%s", want, diff)
	}
}

func TestApplyAdoptsATeamWhoseSlugAnAdminChanged(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	first := testPlan()
	renameTeam(first, "team:2", "team:name:Copper Foxes")
	apply(t, db, first)
	foxes := db.id(t, "SELECT id FROM teams WHERE source_id = 'team:name:Copper Foxes'")
	must(t, db.st.UpdateTeam(ctx, foxes, store.TeamSettings{Slug: "foxes", Name: "Copper Foxes", LogoScale: 1.2, Active: true, SortOrder: 2}, nil))

	apply(t, db, testPlan())
	if got := db.query(t, "SELECT id || ':' || source_id || ':' || slug FROM teams ORDER BY id"); got != "1:team:1:amber-owls 2:team:2:foxes" {
		t.Errorf("teams = %s", got)
	}
}

func TestRunVerifiesAndAppliesAroundAdminEdits(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	must(t, db.st.AddAlias(ctx, "nova", "owl-nova", ""))
	var log strings.Builder
	opt := fixtureOptions(t, t.TempDir(), &log)
	opt.NoFiles = true
	if res := run(t, db, opt); !res.Applied {
		t.Fatalf("first run:\n%s", res.Report)
	}
	team := db.id(t, "SELECT id FROM teams WHERE source_id LIKE 'team:%' ORDER BY id LIMIT 1")
	ta, err := db.st.TeamAdmin(ctx, team, 0)
	must(t, err)
	ta.Slug, ta.Name = "umbenannt", "Umbenannt"
	must(t, db.st.UpdateTeam(ctx, team, ta.TeamSettings, nil))
	player := db.id(t, `SELECT p.id FROM players p WHERE EXISTS (SELECT 1 FROM pairings WHERE p.id IN (player_a, player_b))
		ORDER BY p.id LIMIT 1`)
	pa, err := db.st.PlayerAdmin(ctx, player, 0)
	must(t, err)
	pa.Slug = "neu-" + pa.Slug
	must(t, db.st.UpdatePlayer(ctx, player, pa.PlayerSettings, nil))
	se, err := db.st.SeasonAdmin(ctx, 2)
	must(t, err)
	se.KFactor = 20
	must(t, db.st.UpdateSeason(ctx, 2, se.SeasonSettings, nil))

	opt.DryRun = true
	dry := run(t, db, opt)
	opt.DryRun = false
	res := run(t, db, opt)
	if res.Report.Failed() || !res.Applied {
		t.Fatalf("applied %v, report:\n%s", res.Applied, res.Report)
	}
	for _, d := range []*Diff{dry.Diff, res.Diff} {
		out := d.String()
		for _, want := range []string{"  Umbenannt (admin edit)\n", "  " + pa.Name + " (admin edit)\n", "kept season:2  "} {
			if !strings.Contains(out, want) {
				t.Errorf("diff lacks %q:\n%s", want, out)
			}
		}
	}
	if !slices.ContainsFunc(res.Report.Expected, func(e string) bool { return strings.Contains(e, "kept: admin edit") }) {
		t.Errorf("no expected difference for the edits:\n%s", res.Report)
	}
	if got := db.query(t, "SELECT slug FROM teams WHERE id = ?", team); got != "umbenannt" {
		t.Errorf("team slug %s", got)
	}
}

// withoutTeam is the fixture with a team no longer in /api/teams.
type withoutTeam struct {
	Source
	name string
}

func (w withoutTeam) JSON(ctx context.Context, path string, v any) error {
	err := w.Source.JSON(ctx, path, v)
	if teams, ok := v.(*[]Team); ok && err == nil && path == "/api/teams" {
		*teams = slices.DeleteFunc(*teams, func(t Team) bool { return t.Name == w.name })
	}
	return err
}

func TestRunVerifiesATeamThatLeftAPITeamsAfterAnAdminEdit(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	must(t, db.st.AddAlias(ctx, "nova", "owl-nova", ""))
	var log strings.Builder
	opt := fixtureOptions(t, t.TempDir(), &log)
	opt.NoFiles = true
	run(t, db, opt)
	foxes := db.id(t, "SELECT id FROM teams WHERE name = 'Copper Foxes'")
	ta, err := db.st.TeamAdmin(ctx, foxes, 0)
	must(t, err)
	ta.Slug = "kupferfuechse"
	must(t, db.st.UpdateTeam(ctx, foxes, ta.TeamSettings, nil))

	opt.Source = withoutTeam{opt.Source, "Copper Foxes"}
	res := run(t, db, opt)
	if res.Report.Failed() || !res.Applied {
		t.Fatalf("applied %v, report:\n%s", res.Applied, res.Report)
	}
	if got := db.query(t, "SELECT count(*) || ' ' || max(slug) FROM teams WHERE name = 'Copper Foxes'"); got != "1 kupferfuechse" {
		t.Errorf("foxes = %s", got)
	}
}

func TestVerifyComparesTheImportedTeamNotAnAdminsNamesake(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	must(t, db.st.AddAlias(ctx, "nova", "owl-nova", ""))
	settings := store.TeamSettings{Slug: "kupfer", Name: "Copper Foxes", LogoScale: 1, Active: true}
	id, err := db.st.CreateTeam(ctx, settings, nil)
	must(t, err)
	settings.SortOrder = 9
	must(t, db.st.UpdateTeam(ctx, id, settings, nil))

	var log strings.Builder
	opt := fixtureOptions(t, t.TempDir(), &log)
	opt.NoFiles = true
	opt.Source = withoutTeam{opt.Source, "Copper Foxes"}
	res := run(t, db, opt)
	if res.Report.Failed() || !res.Applied {
		t.Fatalf("applied %v, report:\n%s", res.Applied, res.Report)
	}
	if got := db.query(t, "SELECT coalesce(source_id, '-') || ':' || slug FROM teams WHERE name = 'Copper Foxes' ORDER BY id"); got != "-:kupfer team:name:Copper Foxes:copper-foxes" {
		t.Errorf("foxes = %s", got)
	}
}

// wrongElo is the fixture with one player's rating off in Saison 2.
type wrongElo struct{ Source }

func (w wrongElo) JSON(ctx context.Context, path string, v any) error {
	err := w.Source.JSON(ctx, path, v)
	if e, ok := v.(*EloRanking); ok && err == nil && path == "/api/public/elo?season=2" {
		e.Divisions[1].Players[0].Elo += 50
	}
	return err
}

func TestVerifyExpectsRankShiftsFromAMovedRosterPlayer(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	must(t, db.st.AddAlias(ctx, "nova", "owl-nova", ""))
	var log strings.Builder
	opt := fixtureOptions(t, t.TempDir(), &log)
	opt.NoFiles = true
	run(t, db, opt)
	// The admin pages refuse to move a player who has played, so this stands
	// in for a move made before their games were imported.
	must(t, db.st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE rosters SET team_id = (SELECT id FROM teams WHERE name = 'Tide Turtles')
				WHERE season_id = 1 AND player_id = (SELECT id FROM players WHERE slug = 'owl-nova');
			UPDATE season_teams SET roster_edited_at = '2026-11-01T00:00:00Z'
				WHERE season_id = 1 AND team_id IN (SELECT id FROM teams WHERE name IN ('Amber Owls', 'Tide Turtles'))`)
		return err
	}))

	opt.Source = wrongElo{opt.Source}
	res := run(t, db, opt)
	var unexpected []string
	for _, f := range res.Report.Failures {
		if !strings.HasPrefix(f, "elo S2 D2 frost: ") {
			unexpected = append(unexpected, f)
		}
	}
	if len(unexpected) > 0 || len(res.Report.Failures) == 0 {
		t.Errorf("failures %q, want only the wrong rating in Saison 2:\n%s", unexpected, res.Report)
	}
}

func TestVerifyDowngradesOnlyWhatAnAdminEdit(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	must(t, db.st.AddAlias(ctx, "nova", "owl-nova", ""))
	var log strings.Builder
	opt := fixtureOptions(t, t.TempDir(), &log)
	opt.NoFiles = true
	run(t, db, opt)
	owls := db.id(t, "SELECT id FROM teams WHERE name = 'Amber Owls'")
	rex, err := db.st.CreatePlayer(ctx, store.PlayerSettings{Slug: "rex", Name: "Rex"}, nil)
	must(t, err)
	must(t, db.st.SetRoster(ctx, rex, 1, owls, "sub", nil))
	se, err := db.st.SeasonAdmin(ctx, 2)
	must(t, err)
	se.KFactor = 20
	must(t, db.st.UpdateSeason(ctx, 2, se.SeasonSettings, nil))
	db.adminWrite(t, "INSERT INTO removed_season_teams (season_id, team_source_id, removed_at) VALUES (1, 'team:99', '2026-11-01T00:00:00Z')")

	opt.Source = wrongTable{opt.Source}
	res := run(t, db, opt)
	if !slices.ContainsFunc(res.Report.Failures, func(f string) bool { return strings.HasPrefix(f, "table S1 D1 ") }) {
		t.Errorf("the wrong table S1 D1 passed in a season with an edited roster:\n%s", res.Report)
	}
	if !slices.ContainsFunc(res.Report.Expected, func(e string) bool {
		return strings.HasPrefix(e, "elo S2: kFactor 20 here") && strings.HasSuffix(e, "(kept: admin edit)")
	}) {
		t.Errorf("K-factor edit not expected:\n%s", res.Report)
	}
	if res.Report.Kept == 0 || !strings.Contains(res.Report.String(), fmt.Sprintf(", %d of them from admin edits\n", res.Report.Kept)) {
		t.Errorf("no count of admin edits:\n%s", res.Report)
	}
}

func TestApplyStillImportsTheNewPhotoOfAnEditedPlayer(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	apply(t, db, testPlan())
	pip := db.id(t, "SELECT id FROM players WHERE source_id = 'player:pip'")
	must(t, db.st.UpdatePlayer(ctx, pip, store.PlayerSettings{Slug: "pippa", Name: "Pippa"}, nil))

	plan := testPlan()
	plan.Files = append(plan.Files, FileRow{Kind: FilePhoto, OwnerSourceID: "player:pip", URL: "/pip.png"})
	sink := stubSink{"/pip.png": {Path: "private/players/pip.png", New: true}}
	diff, err := Apply(ctx, db.st, plan, sink, false)
	must(t, err)
	if got := db.query(t, "SELECT slug, name, image_path FROM players WHERE id = ?", pip); got != "pippa|Pippa|private/players/pip.png" {
		t.Errorf("pip = %s", got)
	}
	out := diff.String()
	for _, want := range []string{"  ~ player:pip  image_path NULL→private/players/pip.png\n", "  kept player:pip  Pippa (admin edit)\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("diff lacks %q:\n%s", want, out)
		}
	}
}

// adminWrite stands in for the admin pages' match edits, which set
// matches.edited_at.
func (db *testDB) adminWrite(t *testing.T, statements string) {
	t.Helper()
	must(t, db.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(statements)
		return err
	}))
}

func TestApplyKeepsAMatchAnAdminEdited(t *testing.T) {
	db := newTestDB(t)
	apply(t, db, testPlan())
	db.adminWrite(t, `UPDATE games SET winner = 'b' WHERE match_id = 4 AND table_no = 1;
		UPDATE matches SET scheduled_at = '2026-06-04T19:00:00Z', featured = 1, edited_at = '2026-11-08T10:00:00Z' WHERE id = 4;
		UPDATE matches SET edited_at = '2026-11-08T10:00:00Z' WHERE id = 5`)
	const state = `SELECT m.scheduled_at, m.stream_url, m.featured,
		(SELECT group_concat(table_no || '.' || game_no || ':' || winner, ',') FROM (SELECT * FROM games WHERE match_id = m.id ORDER BY 1, 2, 3)),
		(SELECT group_concat(id || ':' || coalesce(name, '-'), ',') FROM deck_submissions WHERE match_id = m.id),
		(SELECT group_concat(table_no || ':' || coalesce(deck_a, '-'), ',') FROM pairings WHERE match_id = m.id)
		FROM matches m WHERE id = 4`
	before := db.query(t, state)

	plan := testPlan()
	plan.Matches[0].StreamURL = ptr("https://twitch.tv/y")
	plan.Matches[0].Tables[0].Games = games("b", "a")
	plan.Decks[0].Name = ptr("Steelsong II")
	plan.Matches = slices.Delete(plan.Matches, 1, 2)

	for run := 1; run <= 2; run++ {
		diff := apply(t, db, plan)
		if got := db.query(t, state); got != before {
			t.Errorf("run %d: match 4 = %s\nwant %s", run, got, before)
		}
		if got := keptCounts(tableDiff(t, diff, "matches")); got != "+0 ~0 =1 −0 stale 1 kept 1" {
			t.Errorf("run %d: matches %s\n%s", run, got, diff)
		}
		if got := keptCounts(tableDiff(t, diff, "decks")); got != "+0 ~0 =0 −0 stale 0 kept 2" {
			t.Errorf("run %d: decks %s\n%s", run, got, diff)
		}
		out := diff.String()
		for _, want := range []string{
			"  kept match:4  2026-06-04 Amber Owls – Copper Foxes (regular, Spieltag 1) (admin edit)\n",
			"  stale match:5  Copper Foxes – Amber Owls (regular, Spieltag 1) (admin edit)\n",
			"  kept deck:101  Nova: Steelsong (admin edit of match:4)\n",
			"games          replaced for 0 matches",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("run %d: diff lacks %q:\n%s", run, want, out)
			}
		}
		if strings.Contains(out, "kept match:5") {
			t.Errorf("run %d: match:5 isn't in the plan, so stale, not kept:\n%s", run, out)
		}
	}
	if again := apply(t, db, plan); !again.Empty() {
		t.Errorf("re-import:\n%s", again)
	}
}

func TestApplyMovesAMatchOutOfTheWayOfAnEditedOneNeverTheEditedOne(t *testing.T) {
	db := newTestDB(t)
	apply(t, db, testPlan())
	db.adminWrite(t, `INSERT INTO pairings (match_id, table_no) VALUES (6, 1);
		INSERT INTO games (match_id, table_no, game_no, winner) VALUES (6, 1, 1, 'b');
		UPDATE matches SET edited_at = '2026-11-08T10:00:00Z' WHERE id = 6`)

	plan := testPlan()
	plan.Matches[2].ID = 7
	plan.Matches = append(plan.Matches, MatchRow{ID: 6, SourceID: "match:6", SeasonID: 1, MatchdaySourceID: ptr("matchday:1:1"),
		Stage: "regular", TeamASourceID: "team:1", TeamBSourceID: "team:2", Published: true, HasResult: true,
		Tables: []PairingRow{table(1, "nova", "kit", ptr(int64(103)), nil, "a")}})
	plan.Decks = append(plan.Decks, DeckRow{ID: 103, SourceID: "deck:103", MatchID: 6, TeamSourceID: "team:1", Slot: 1,
		PlayerSourceID: "player:nova", Inks: "amber_steel", List: "4 Be Our Guest"})
	diff := apply(t, db, plan)
	const q = "SELECT id || ':' || source_id || ':' || (SELECT count(*) FROM games WHERE match_id = m.id) FROM matches m ORDER BY id"
	want := "4:match:4:5 5:match:5:0 6:relegation:1:1:1 8:match:6:1"
	if got := db.query(t, q); got != want {
		t.Errorf("matches = %s, want %s", got, want)
	}
	if got := db.query(t, "SELECT match_id FROM deck_submissions WHERE id = 103"); got != "8" {
		t.Errorf("deck 103 in match %s, want 8", got)
	}
	if want := "match:6 has id 8, not the original's 6: an admin's match holds it"; !slices.Contains(diff.Warnings, want) {
		t.Errorf("warnings lack %q:\n%s", want, diff)
	}
	if !strings.Contains(diff.String(), "  kept relegation:1:1  ") {
		t.Errorf("diff:\n%s", diff)
	}
	if again := apply(t, db, plan); !again.Empty() {
		t.Errorf("re-import:\n%s", again)
	}
	if got := db.query(t, q); got != want {
		t.Errorf("after a re-import, matches = %s, want %s", got, want)
	}

	db.adminWrite(t, "UPDATE matches SET edited_at = NULL WHERE id = 6")
	apply(t, db, plan)
	if got, want := db.query(t, q), "4:match:4:5 5:match:5:0 6:match:6:1 7:relegation:1:1:0"; got != want {
		t.Errorf("once no admin's match holds them, matches = %s, want %s", got, want)
	}
}

func TestApplyLeavesAMatchAnAdminCreatedAlone(t *testing.T) {
	db := newTestDB(t)
	apply(t, db, testPlan())
	db.adminWrite(t, `INSERT INTO matches (id, season_id, matchday_id, stage, team_a, team_b, has_result, published) VALUES (7, 1, 1, 'regular', 2, 1, 1, 1);
		INSERT INTO pairings (match_id, table_no) VALUES (7, 1);
		INSERT INTO games (match_id, table_no, game_no, winner) VALUES (7, 1, 1, 'a')`)
	const q = `SELECT m.id, m.team_a, m.team_b, m.stage, (SELECT group_concat(table_no || '.' || game_no || ':' || winner) FROM games WHERE match_id = m.id)
		FROM matches m WHERE source_id IS NULL`
	before := db.query(t, q)

	plan := testPlan()
	plan.Matches = append(plan.Matches, MatchRow{ID: 7, SourceID: "match:7", SeasonID: 1, MatchdaySourceID: ptr("matchday:1:1"),
		Stage: "regular", TeamASourceID: "team:1", TeamBSourceID: "team:2", Published: true, HasResult: true,
		Tables: []PairingRow{table(1, "nova", "kit", nil, nil, "b")}})
	diff := apply(t, db, plan)
	if got := db.query(t, q); got != before {
		t.Errorf("admin's match = %s, want %s", got, before)
	}
	if got := db.query(t, "SELECT id FROM matches WHERE source_id = 'match:7'"); got != "8" {
		t.Errorf("match:7 is %s, want 8", got)
	}
	if !strings.Contains(diff.String(), "  stale matches#7  ") {
		t.Errorf("diff:\n%s", diff)
	}
}

// tampered is the fixture with the original's answers changed by fn.
type tampered struct {
	Source
	fn func(path string, v any)
}

func (s tampered) JSON(ctx context.Context, path string, v any) error {
	err := s.Source.JSON(ctx, path, v)
	if err == nil {
		s.fn(path, v)
	}
	return err
}

func TestVerifyDowngradesOnlyWhatAMatchEditExplains(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	must(t, db.st.AddAlias(ctx, "nova", "owl-nova", ""))
	var log strings.Builder
	opt := fixtureOptions(t, t.TempDir(), &log)
	opt.NoFiles = true
	run(t, db, opt)
	// match:5 is Amber Owls – Glimmer Geese in Saison 1, division 1.
	db.adminWrite(t, `UPDATE games SET winner = CASE winner WHEN 'a' THEN 'b' WHEN 'b' THEN 'a' ELSE winner END WHERE match_id = 5;
		UPDATE matches SET score_a = score_b, score_b = score_a, edited_at = '2026-11-08T10:00:00Z' WHERE id = 5`)
	const results = "SELECT group_concat(winner, '') FROM (SELECT winner FROM games WHERE match_id = 5 ORDER BY table_no, game_no)"
	edited := db.query(t, results)

	opt.Source = tampered{opt.Source, func(path string, v any) {
		switch x := v.(type) {
		case *Standings:
			if path == "/api/table/2?season=1" {
				x.Rows[0].Points++
			}
		case *EloRanking:
			if path == "/api/public/elo?season=1" {
				x.Divisions[1].Players[0].Elo += 50
			}
		}
	}}
	opt.DryRun = true
	dry := run(t, db, opt)
	opt.DryRun = false
	res := run(t, db, opt)
	for _, r := range []*Result{dry, res} {
		if !strings.Contains(r.Diff.String(), "  kept match:5  ") {
			t.Errorf("diff lacks match:5 as kept:\n%s", r.Diff)
		}
		var unexpected []string
		for _, f := range r.Report.Failures {
			if !strings.HasPrefix(f, "table S1 D2 ") && !strings.HasPrefix(f, "elo S1 D2 ") {
				unexpected = append(unexpected, f)
			}
		}
		if len(unexpected) > 0 {
			t.Errorf("failures %q, want only the tampered S1 D2:\n%s", unexpected, r.Report)
		}
		for _, prefix := range []string{"table S1 D2 ", "elo S1 D2 "} {
			if !slices.ContainsFunc(r.Report.Failures, func(f string) bool { return strings.HasPrefix(f, prefix) }) {
				t.Errorf("no failure %s…, though the edited match isn't in that division:\n%s", prefix, r.Report)
			}
		}
		for _, prefix := range []string{"table S1 D1 amber-owls: ", "table S1 D1 glimmer-geese: ", "elo S1 D1 honk: "} {
			if !slices.ContainsFunc(r.Report.Expected, func(e string) bool {
				return strings.HasPrefix(e, prefix) && strings.HasSuffix(e, "(kept: admin edit)")
			}) {
				t.Errorf("no expected %s… from the match edit:\n%s", prefix, r.Report)
			}
		}
		if r.Report.Kept == 0 {
			t.Errorf("no count of admin edits:\n%s", r.Report)
		}
	}
	if res.Applied {
		t.Error("applied despite the failures")
	}
	opt.Force = true
	run(t, db, opt)
	if got := db.query(t, results); got != edited {
		t.Errorf("match 5's games %s after a forced import, want the admin's %s", got, edited)
	}
}

func TestApplyTeamLinksWithoutConsentAndNotOverAnEdit(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	plan := testPlan()
	plan.Teams[0].Homepage, plan.Teams[0].Twitch = ptr("https://amber-owls.example"), ptr("https://www.twitch.tv/owls")
	plan.Teams[1].Instagram = ptr("https://www.instagram.com/foxes")
	plan.Teams[0].HasLinks, plan.Teams[1].HasLinks = true, true
	apply(t, db, plan)
	const q = `SELECT source_id, homepage, instagram, twitch, youtube, twitter_x, publish_consent_at, publish_consent_by
		FROM teams ORDER BY source_id`
	if got := db.query(t, q); got != "team:1|https://amber-owls.example|NULL|https://www.twitch.tv/owls|NULL|NULL|NULL|NULL "+
		"team:2|NULL|https://www.instagram.com/foxes|NULL|NULL|NULL|NULL|NULL" {
		t.Errorf("teams = %s", got)
	}

	db.adminWrite(t, "UPDATE teams SET publish_consent_at = '2026-12-01T10:00:00Z' WHERE source_id = 'team:1'")
	foxes := db.id(t, "SELECT id FROM teams WHERE source_id = 'team:2'")
	must(t, db.st.UpdateTeam(ctx, foxes, store.TeamSettings{Slug: "copper-foxes", Name: "Copper Foxes", Short: ptr("CF"), LogoScale: 1.2, Active: true, SortOrder: 2,
		TeamLinks: store.TeamLinks{Instagram: ptr("https://www.instagram.com/foxes")}}, nil))
	plan.Teams[0].Twitch, plan.Teams[0].YouTube = nil, ptr("https://www.youtube.com/@owls")
	plan.Teams[1].Instagram, plan.Teams[1].TwitterX = ptr("https://www.instagram.com/foxes2"), ptr("https://x.com/foxes")
	diff := apply(t, db, plan)
	if got := db.query(t, q); got != "team:1|https://amber-owls.example|NULL|NULL|https://www.youtube.com/@owls|NULL|2026-12-01T10:00:00Z|NULL "+
		"team:2|NULL|https://www.instagram.com/foxes|NULL|NULL|NULL|NULL|NULL" {
		t.Errorf("teams after the second import = %s", got)
	}
	td := tableDiff(t, diff, "teams")
	if keptCounts(td) != "+0 ~1 =0 −0 stale 0 kept 1" || fmt.Sprint(td.Changed[0].Columns) != "[{twitch https://www.twitch.tv/owls NULL} {youtube NULL https://www.youtube.com/@owls}]" {
		t.Errorf("teams diff %s %+v", keptCounts(td), td.Changed)
	}
}

func TestApplyLeavesTheLinksOfATeamWithoutAPage(t *testing.T) {
	db := newTestDB(t)
	plan := testPlan()
	plan.Teams[0].HasLinks, plan.Teams[0].Instagram = true, ptr("https://www.instagram.com/owls")
	apply(t, db, plan)
	db.adminWrite(t, "UPDATE teams SET twitch = 'https://www.twitch.tv/foxes' WHERE source_id = 'team:2'")

	plan = testPlan()
	diff := apply(t, db, plan)
	if got := db.query(t, "SELECT source_id, instagram, twitch FROM teams ORDER BY source_id"); got !=
		"team:1|https://www.instagram.com/owls|NULL team:2|NULL|https://www.twitch.tv/foxes" {
		t.Errorf("teams = %s", got)
	}
	if !diff.Empty() {
		t.Errorf("re-import without pages:\n%s", diff)
	}
}
