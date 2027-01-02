package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func open(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestMigrateIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	for range 2 {
		open(t, path).Close()
	}
}

func TestMigrateRefusesNewerDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	s := open(t, path)
	if _, err := s.db.Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s, err := Open(path); err == nil {
		s.Close()
		t.Fatal("opened a database with more migrations than this build knows")
	}
}

func TestHealthyNoticesADeletedDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	st := open(t, path)
	defer st.Close()
	ctx := context.Background()
	if _, err := st.DataVersion(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.Healthy(ctx); err != nil {
		t.Fatalf("intact database: %v", err)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(path + suffix); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	if _, err := st.DataVersion(ctx); err != nil {
		t.Fatalf("the pooled connection should still read the deleted file: %v", err)
	}
	if err := st.Healthy(ctx); err == nil {
		t.Error("deleted database counts as healthy")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the check created the file: %v", err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.Healthy(ctx); err == nil {
		t.Error("empty database counts as healthy")
	}
}

func TestWriteBumpsDataVersionOnlyOnCommit(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "test.db"))
	defer s.Close()
	ctx := context.Background()
	version := func() int64 {
		t.Helper()
		v, err := s.DataVersion(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	before := version()
	err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO teams (slug, name) VALUES ('crows', 'Soot Crows')")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := version(); got != before+1 {
		t.Fatalf("data_version after write = %d, want %d", got, before+1)
	}

	err = s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO teams (slug, name) VALUES ('crows', 'Duplicate')")
		return err
	})
	if err == nil {
		t.Fatal("duplicate slug was accepted")
	}
	if got := version(); got != before+1 {
		t.Fatalf("data_version after failed write = %d, want %d", got, before+1)
	}
}

// rawDB opens path without migrating it, to set up a database as an older build left it.
func rawDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestOpenRefusesPreSquashDatabases(t *testing.T) {
	for name, setup := range map[string]string{
		// The skeleton's 001 only: no meta table at all.
		"skeleton": "CREATE TABLE seasons (id INTEGER PRIMARY KEY); PRAGMA user_version = 1;",
		// Migrated up to the old 007: meta without the baseline.
		"phase 1": "CREATE TABLE meta (key TEXT PRIMARY KEY, value INTEGER NOT NULL) WITHOUT ROWID;" +
			"INSERT INTO meta VALUES ('data_version', 9); PRAGMA user_version = 7;",
		// Migrated by the 49 files of the first squashed schema.
		"before 2027": "CREATE TABLE meta (key TEXT PRIMARY KEY, value INTEGER NOT NULL) WITHOUT ROWID;" +
			"INSERT INTO meta VALUES ('data_version', 9), ('schema_baseline', 1); PRAGMA user_version = 49;",
		// The first squashed schema alone: as many files applied as there are now.
		"first squash": "CREATE TABLE meta (key TEXT PRIMARY KEY, value INTEGER NOT NULL) WITHOUT ROWID;" +
			"INSERT INTO meta VALUES ('data_version', 9), ('schema_baseline', 1); PRAGMA user_version = 1;",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "test.db")
			before := fileWith(t, path, setup)
			s, err := Open(path, BackupBeforeMigrating(filepath.Join(filepath.Dir(path), "backups")))
			if err == nil {
				s.Close()
				t.Fatal("opened a database migrated before the squash")
			}
			if !errors.Is(err, ErrPreSquash) {
				t.Fatalf("error = %v, want ErrPreSquash", err)
			}
			leftAlone(t, path, before)
		})
	}
}

// fileWith is a closed database file made by setup, and its bytes.
func fileWith(t *testing.T, path, setup string) []byte {
	t.Helper()
	db := rawDB(t, path)
	if _, err := db.Exec(setup); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func leftAlone(t *testing.T, path string, before []byte) {
	t.Helper()
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("the refused database file changed")
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("%d files beside the refused database, want none", len(entries)-1)
	}
}

func TestOpenDoesNotCallANewerBaselineOld(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	before := fileWith(t, path, "CREATE TABLE meta (key TEXT PRIMARY KEY, value INTEGER NOT NULL) WITHOUT ROWID;"+
		"INSERT INTO meta VALUES ('schema_baseline', 3); PRAGMA user_version = 1;")
	s, err := Open(path)
	if err == nil {
		s.Close()
		t.Fatal("opened a database of a later squash")
	}
	if errors.Is(err, ErrPreSquash) {
		t.Errorf("error = %v: it tells the operator to delete a newer database", err)
	}
	leftAlone(t, path, before)
}

func TestOpenRefusesWhatNoMigrationMade(t *testing.T) {
	for name, c := range map[string]struct {
		setup string
		want  error
	}{
		"someone else's tables": {"CREATE TABLE notes (body TEXT); INSERT INTO notes VALUES ('keep me');", ErrNotInkwell},
		"a meta table": {"CREATE TABLE meta (key TEXT PRIMARY KEY, value INTEGER NOT NULL) WITHOUT ROWID; INSERT INTO meta VALUES ('schema_baseline', 2);",
			ErrNotInkwell},
		"a negative count": {"PRAGMA user_version = -1;", nil},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "test.db")
			before := fileWith(t, path, c.setup)
			s, err := Open(path)
			if err == nil {
				s.Close()
				t.Fatal("opened it")
			}
			if c.want != nil && !errors.Is(err, c.want) {
				t.Errorf("error = %v, want %v", err, c.want)
			}
			leftAlone(t, path, before)
		})
	}
}

func TestOpenSwitchesAnAcceptedDatabaseToWAL(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "test.db"))
	defer s.Close()
	var mode string
	if err := s.db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal mode %q, %v", mode, err)
	}
}

func TestOpenStartsFromTheBaseline(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "test.db"))
	defer s.Close()
	got := map[string]int64{}
	rows, err := s.db.Query("SELECT key, value FROM meta")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var v int64
		if err := rows.Scan(&k, &v); err != nil {
			t.Fatal(err)
		}
		got[k] = v
	}
	if fmt.Sprint(got) != "map[cards_synced_at:0 data_version:1 schema_baseline:2]" {
		t.Fatalf("meta = %v", got)
	}
	var pages int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM pages").Scan(&pages); err != nil || pages != 8 {
		t.Fatalf("pages = %d (%v), want the eight static pages", pages, err)
	}
}

// A minimal league for the schema's constraints: two teams, one matchday, one match.
const constraintsLeague = `
	INSERT INTO seasons (id, name, is_current) VALUES (1, 'Saison 1', 1), (2, 'Saison 2', 0);
	INSERT INTO teams (id, slug, name) VALUES (1, 'crows', 'Soot Crows'), (2, 'bears', 'Bramble Badgers'), (3, 'ducks', 'Puddle Ducks');
	INSERT INTO players (id, slug, name) VALUES (1, 'anna', 'Anna'), (2, 'bo', 'Bo');
	INSERT INTO season_teams (season_id, team_id, division) VALUES (1, 1, 1), (1, 2, 1), (1, 3, 1), (2, 1, 1), (2, 2, 1);
	INSERT INTO matchdays (id, season_id, no) VALUES (1, 1, 1);
	INSERT INTO matches (id, season_id, matchday_id, team_a, team_b) VALUES (10, 1, 1, 1, 2);
	INSERT INTO deck_submissions (id, match_id, team_id, slot, player_id, inks, list) VALUES
		(1, 10, 1, 1, 1, 'amber_steel', '4 A'), (2, 10, 2, 1, 2, 'ruby', '4 B');
	INSERT INTO pairings (match_id, table_no, player_a, player_b, deck_a, deck_b) VALUES (10, 1, 1, 2, 1, 2);
	INSERT INTO games (match_id, table_no, game_no, a_on_play, winner) VALUES (10, 1, 1, 1, 'a');
`

func TestSchemaConstraints(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "test.db"))
	defer s.Close()
	ctx := context.Background()
	write := func(q string) error {
		return s.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec(q)
			return err
		})
	}
	if err := write(constraintsLeague); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, query string }{
		{"a match on another season's matchday", "INSERT INTO matches (season_id, matchday_id, team_a, team_b) VALUES (2, 1, 1, 2)"},
		{"a regular match without a matchday", "INSERT INTO matches (season_id, team_a, team_b) VALUES (1, 1, 2)"},
		{"a pairing with a deck that doesn't exist", "UPDATE pairings SET deck_a = 99 WHERE match_id = 10"},
		{"a deck without its match", "INSERT INTO deck_submissions (team_id, slot, player_id, inks, list) VALUES (1, 2, 1, 'ruby', 'x')"},
		{"a deck without a slot", "INSERT INTO deck_submissions (match_id, team_id, player_id, inks, list) VALUES (10, 1, 1, 'ruby', 'x')"},
		{"two decks in one slot", "INSERT INTO deck_submissions (match_id, team_id, slot, player_id, inks, list) VALUES (10, 1, 1, 1, 'ruby', 'x')"},
		{"a deck of a team not in the match", "INSERT INTO deck_submissions (match_id, team_id, slot, player_id, inks, list) VALUES (10, 3, 1, 1, 'ruby', 'x')"},
		{"moving a deck to a team not in the match", "UPDATE deck_submissions SET team_id = 3 WHERE id = 1"},
	} {
		if err := write(c.query); err == nil {
			t.Errorf("accepted %s", c.name)
		}
	}
	if err := write("DELETE FROM matches WHERE id = 10"); err != nil {
		t.Fatal(err)
	}
	var left int
	err := s.db.QueryRow("SELECT (SELECT COUNT(*) FROM pairings) + (SELECT COUNT(*) FROM games) + (SELECT COUNT(*) FROM deck_submissions)").Scan(&left)
	if err != nil || left != 0 {
		t.Fatalf("after deleting the match: %d pairings, games and decks left (%v), want the cascade to remove them", left, err)
	}
}

func seeded(t *testing.T) *Store {
	t.Helper()
	s := open(t, filepath.Join(t.TempDir(), "test.db"))
	t.Cleanup(func() { s.Close() })
	if _, err := s.SeedDemo(context.Background(), os.DirFS("../../testdata/demo")); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSeedPostseasonFollowsTheTable(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	tables, err := s.Standings(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 2 {
		t.Fatalf("Saison 1 has %d divisions, want 2", len(tables))
	}
	rank := map[int][]string{}
	for _, d := range tables {
		for _, r := range d.Rows {
			if r.Played != 9 {
				t.Errorf("Saison 1 %s played %d, want 9", r.Team.Slug, r.Played)
			}
			rank[d.Division] = append(rank[d.Division], r.Team.Slug)
		}
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT m.stage, sa.division, ta.slug, tb.slug
		FROM matches m
		JOIN season_teams sa ON sa.season_id = m.season_id AND sa.team_id = m.team_a
		JOIN teams ta ON ta.id = m.team_a JOIN teams tb ON tb.id = m.team_b
		WHERE m.season_id = 1 AND m.stage IN ('semi1', 'semi2', 'div1_relegation', 'qualifier_relegation')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]bool{}
	for rows.Next() {
		var stage, a, b string
		var div int
		if err := rows.Scan(&stage, &div, &a, &b); err != nil {
			t.Fatal(err)
		}
		got[fmt.Sprintf("%s %d %s-%s", stage, div, a, b)] = true
	}
	d1, d2 := rank[1], rank[2]
	want := []string{
		"semi1 1 " + d1[0] + "-" + d1[3], "semi2 1 " + d1[1] + "-" + d1[2],
		"semi1 2 " + d2[0] + "-" + d2[3], "semi2 2 " + d2[1] + "-" + d2[2],
		"div1_relegation 1 " + d1[8] + "-" + d2[1],
		"qualifier_relegation 2 " + d2[8] + "-morgentau-muenster",
	}
	for _, w := range want {
		if !got[w] {
			t.Errorf("missing %q; seeded: %v", w, got)
		}
	}
	if len(got) != len(want) {
		t.Errorf("seeded %d semis/relegation matches, want %d", len(got), len(want))
	}
}

func TestSeedKnockoutMatchesEndWithAWinner(t *testing.T) {
	s := seeded(t)
	rows, err := s.db.QueryContext(context.Background(), `
		WITH tables AS (
			SELECT m.id,
			       COUNT(CASE WHEN g.table_no <= 3 AND g.winner = 'a' THEN 1 END) AS a,
			       COUNT(CASE WHEN g.table_no <= 3 AND g.winner = 'b' THEN 1 END) AS b,
			       COUNT(DISTINCT CASE WHEN g.table_no > 3 THEN g.table_no END) AS deciders
			FROM matches m JOIN games g ON g.match_id = m.id
			WHERE m.stage <> 'regular' GROUP BY m.id
		)
		SELECT t.id, t.a, t.b, t.deciders,
		       (SELECT winner FROM games WHERE match_id = t.id ORDER BY table_no DESC, game_no DESC LIMIT 1)
		FROM tables t`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n, withDecider := 0, 0
	for rows.Next() {
		var id, a, b, deciders int
		var last string
		if err := rows.Scan(&id, &a, &b, &deciders, &last); err != nil {
			t.Fatal(err)
		}
		n++
		if deciders > 0 {
			withDecider++
		}
		if (a == b) != (deciders > 0) || (deciders > 0 && last == "draw") {
			t.Errorf("match %d: tables %d:%d, %d deciders, last decider %s", id, a, b, deciders, last)
		}
	}
	if n != 10 || withDecider < 2 {
		t.Fatalf("%d knockout matches, %d with a decider; want 10 and at least 2", n, withDecider)
	}
	var regularDeciders int
	err = s.db.QueryRow(`
		SELECT COUNT(*) FROM pairings p JOIN matches m ON m.id = p.match_id
		WHERE m.stage = 'regular' AND p.is_decider`).Scan(&regularDeciders)
	if err != nil || regularDeciders != 0 {
		t.Fatalf("%d decider pairings in regular matches (%v), want none", regularDeciders, err)
	}
}

func TestSeedRunningSeasonCountsOnlyPublishedResults(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	var counted int
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM matches
		WHERE season_id = 2 AND stage = 'regular' AND has_result AND published`).Scan(&counted)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := s.Standings(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	played := 0
	for _, d := range tables {
		for _, r := range d.Rows {
			played += r.Played
		}
	}
	if played != 2*counted {
		t.Fatalf("standings count %d team results, want %d", played, 2*counted)
	}
	var live, unpublished int
	err = s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FILTER (WHERE is_live), COUNT(*) FILTER (WHERE has_result AND NOT published)
		FROM matches WHERE season_id = 2`).Scan(&live, &unpublished)
	if err != nil || live != 1 || unpublished != 1 {
		t.Fatalf("live = %d, unpublished = %d (%v), want one each", live, unpublished, err)
	}
}

func demoFS(files map[string]string) fstest.MapFS {
	m := fstest.MapFS{}
	for name, body := range files {
		m[name] = &fstest.MapFile{Data: []byte(body)}
	}
	return m
}

func TestSeedDemoAddsNewFilesToADemoDatabase(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "test.db"))
	defer s.Close()
	dir := demoFS(map[string]string{
		"001_league.sql": "INSERT INTO teams (slug, name) VALUES ('a', 'A')",
		"README.md":      "not a demo file",
	})
	if got, err := s.SeedDemo(ctx, dir); err != nil || fmt.Sprint(got) != "[001_league.sql]" {
		t.Fatalf("first seed = %v, %v", got, err)
	}
	before, _ := s.DataVersion(ctx)
	if got, err := s.SeedDemo(ctx, dir); err != nil || got != nil {
		t.Fatalf("seed without new files = %v, %v; want nothing", got, err)
	}
	if after, _ := s.DataVersion(ctx); after != before {
		t.Fatalf("data_version moved from %d to %d with nothing to seed", before, after)
	}

	// A later file reaches the demo database; the loaded one isn't run again
	// (it would fail on the unique slug).
	dir["003_more.sql"] = &fstest.MapFile{Data: []byte("INSERT INTO teams (slug, name) VALUES ('b', 'B')")}
	if got, err := s.SeedDemo(ctx, dir); err != nil || fmt.Sprint(got) != "[003_more.sql]" {
		t.Fatalf("seed with a new file = %v, %v", got, err)
	}
	// A file numbered below the last one loaded is never picked up.
	dir["002_late.sql"] = &fstest.MapFile{Data: []byte("INSERT INTO teams (slug, name) VALUES ('c', 'C')")}
	if got, err := s.SeedDemo(ctx, dir); err != nil || got != nil {
		t.Fatalf("seed with a file below the marker = %v, %v", got, err)
	}
	var teams int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM teams").Scan(&teams); err != nil || teams != 2 {
		t.Fatalf("teams = %d (%v), want 2", teams, err)
	}
}

func TestSeedDemoRefusesOtherData(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "test.db"))
	defer s.Close()
	// Real data: never seeded from empty, so it has no demo marker.
	err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO teams (slug, name) VALUES ('real', 'Real Team')")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := s.DataVersion(ctx)
	dir := demoFS(map[string]string{"001_x.sql": "INSERT INTO seasons (name) VALUES ('Demo')"})
	if _, err := s.SeedDemo(ctx, dir); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("seed into real data: %v, want ErrNotEmpty", err)
	}
	var seasons int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM seasons").Scan(&seasons); err != nil || seasons != 0 {
		t.Fatalf("seasons = %d (%v), want none", seasons, err)
	}
	if after, _ := s.DataVersion(ctx); after != before {
		t.Fatalf("data_version moved from %d to %d on a refused seed", before, after)
	}
}

func TestSeedDemoFailsWhole(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "test.db"))
	defer s.Close()
	dir := demoFS(map[string]string{
		"001_ok.sql":     "INSERT INTO teams (slug, name) VALUES ('a', 'A')",
		"002_broken.sql": "INSERT INTO nope VALUES (1)",
	})
	if _, err := s.SeedDemo(ctx, dir); err == nil || !strings.Contains(err.Error(), "002_broken.sql") {
		t.Fatalf("broken seed: %v, want an error naming the file", err)
	}
	var teams, marked int
	s.db.QueryRow("SELECT COUNT(*) FROM teams").Scan(&teams)
	s.db.QueryRow("SELECT COUNT(*) FROM meta WHERE key = 'demo_seed'").Scan(&marked)
	if teams != 0 || marked != 0 {
		t.Fatalf("after a failed seed: %d teams, marker %d; want everything rolled back", teams, marked)
	}
	if _, err := s.SeedDemo(ctx, demoFS(map[string]string{"001_a.sql": "", "001_b.sql": ""})); err == nil {
		t.Fatal("two files with one number accepted")
	}
}

func TestDrawsAndDecidersAreConstrained(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "test.db"))
	defer s.Close()
	err := s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(constraintsLeague)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		stmt string
		ok   bool
	}{
		{"INSERT INTO games (match_id, table_no, game_no, a_on_play, winner, overtime) VALUES (10, 1, 2, 0, 'draw', 1)", true},
		{"INSERT INTO pairings (match_id, table_no) VALUES (10, 2); INSERT INTO games (match_id, table_no, game_no, a_on_play, winner) VALUES (10, 2, 1, 1, 'draw')", false},
		{"INSERT INTO pairings (match_id, table_no) VALUES (10, 4)", true},
		{"INSERT INTO pairings (match_id, table_no, is_decider) VALUES (10, 5, 1)", false},
	} {
		err := s.Write(context.Background(), func(tx *sql.Tx) error {
			_, err := tx.Exec(tc.stmt)
			return err
		})
		if (err == nil) != tc.ok {
			t.Errorf("%s: err = %v, want ok = %v", tc.stmt, err, tc.ok)
		}
	}
	var deciders string
	if err := s.db.QueryRow("SELECT group_concat(table_no || ':' || is_decider) FROM (SELECT * FROM pairings WHERE match_id = 10 ORDER BY table_no)").Scan(&deciders); err != nil || deciders != "1:0,4:1" {
		t.Fatalf("pairings = %q (%v), want 1:0,4:1", deciders, err)
	}
}

func TestSeedRostersHaveFiveToEightPlayers(t *testing.T) {
	s := seeded(t)
	var bad int
	err := s.db.QueryRow(`
		SELECT COUNT(*) FROM (SELECT COUNT(*) AS n FROM rosters GROUP BY season_id, team_id)
		WHERE n NOT BETWEEN 5 AND 8`).Scan(&bad)
	if err != nil || bad != 0 {
		t.Fatalf("%d rosters outside 5-8 players (%v), want none (Regelwerk §1.2)", bad, err)
	}
}

func TestSeasonsCarryTheirRules(t *testing.T) {
	s := seeded(t)
	seasons, err := s.Seasons(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprint(seasons)
	if want := "[{2 Saison 2 true false {2 2 false}} {1 Saison 1 false false {2 1 false}}]"; got != want {
		t.Fatalf("seasons = %s, want %s", got, want)
	}
	current, ok, err := s.CurrentSeason(context.Background())
	if err != nil || !ok || current != seasons[0] {
		t.Fatalf("current = %+v %v %v", current, ok, err)
	}
}

func TestKnockoutsLinkAStreamOnTheOwnChannel(t *testing.T) {
	s, ctx := demoStore(t), context.Background()
	mustExec(t, s, `UPDATE matches SET stage = 'semi1', matchday_id = NULL WHERE id = 127;
		UPDATE streams SET channel = 'own' WHERE match_id = 127;
		UPDATE streamers SET public = 1, stream_url = 'https://stream.example/demo' WHERE id = 1`)
	list, err := s.Knockouts(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(k Knockout) bool { return k.ID == 127 })
	if i < 0 || list[i].StreamURL == nil || *list[i].StreamURL != "https://stream.example/demo" {
		t.Fatalf("index %d of %+v doesn't link the streamer's channel", i, list)
	}
}

func TestKnockoutsScoreDecidersAndHideUnpublished(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	knockouts, err := s.Knockouts(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[int64]Knockout{}
	for _, k := range knockouts {
		byID[k.ID] = k
	}
	if len(knockouts) != 10 {
		t.Fatalf("Saison 1 has %d knockout matches, want 10", len(knockouts))
	}
	for _, tc := range []struct {
		id                 int64
		stage, winner      string
		division, deciders int
	}{
		{93, "final", "b", 1, 1},
		{95, "semi1", "a", 2, 2},
		{99, "div1_relegation", byID[99].Winner(), 1, 1},
		{100, "qualifier_relegation", byID[100].Winner(), 2, 1},
	} {
		k := byID[tc.id]
		if k.Stage != tc.stage || k.Winner() != tc.winner || k.Winner() == "" || k.Division != tc.division || k.Deciders != tc.deciders {
			t.Errorf("match %d = %+v (winner %q), want %s in division %d won by %q with %d deciders",
				tc.id, k, k.Winner(), tc.stage, tc.division, tc.winner, tc.deciders)
		}
	}

	err = s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE matches SET published = 0 WHERE id = 93")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	knockouts, err = s.Knockouts(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range knockouts {
		if k.ID == 93 && (k.Final() || k.Winner() != "") {
			t.Errorf("unpublished final = %+v, want no winner", k)
		}
	}
}
