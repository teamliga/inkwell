package store

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// later is the schema followed by migrations of the test's own: the embedded
// files are a single one since the squash.
func later(t *testing.T, files map[string]string) fstest.MapFS {
	t.Helper()
	schema, err := migrations.ReadFile("migrations/001_schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	out := fstest.MapFS{"migrations/001_schema.sql": &fstest.MapFile{Data: schema}}
	for name, body := range files {
		out["migrations/"+name] = &fstest.MapFile{Data: []byte(body)}
	}
	return out
}

// migratedTo is a database that has the first n of files, with seed run in it.
func migratedTo(t *testing.T, files fstest.MapFS, n int, seed string) string {
	t.Helper()
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	first := fstest.MapFS{}
	for _, name := range names[:n] {
		first[name] = files[name]
	}
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := openFrom(path, first)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.db.Exec(seed); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMigrateAppliesLaterFilesInOrderAndOnce(t *testing.T) {
	steps := map[string]string{
		"002_notes.sql": "CREATE TABLE notes (id INTEGER PRIMARY KEY, team_id INTEGER REFERENCES teams(id), body TEXT); INSERT INTO notes (body) VALUES ('first')",
		"003_shout.sql": "UPDATE notes SET body = upper(body)",
	}
	path := migratedTo(t, later(t, nil), 1, "SELECT 1")
	for range 2 {
		s, err := openFrom(path, later(t, steps))
		if err != nil {
			t.Fatal(err)
		}
		if got := rows(t, s, "SELECT n.id, n.body, v.user_version FROM notes n, pragma_user_version v"); got != "1 FIRST 3" {
			t.Fatalf("notes and version = %q, want one row 'FIRST' at 3", got)
		}
		s.Close()
	}

	steps["004_orphan.sql"] = "INSERT INTO notes (team_id, body) VALUES (404, 'nobody')"
	if s, err := openFrom(path, later(t, steps)); err == nil || !strings.Contains(err.Error(), "004_orphan.sql") {
		if err == nil {
			s.Close()
		}
		t.Fatalf("a migration leaving a dangling reference: %v", err)
	}
	delete(steps, "004_orphan.sql")
	s, err := openFrom(path, later(t, steps))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := rows(t, s, "SELECT count(*), v.user_version FROM notes, pragma_user_version v"); got != "1 3" {
		t.Fatalf("after the refused migration: %q, want 1 note at version 3", got)
	}
}

func TestDroppingTwitchKeepsTheStreamLinks(t *testing.T) {
	files := fstest.MapFS{}
	for _, name := range []string{"001_schema.sql", "002_prune_published_rulings.sql", "003_drop_twitch_connection.sql"} {
		body, err := migrations.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		files["migrations/"+name] = &fstest.MapFile{Data: body}
	}
	path := migratedTo(t, files, 2, `
		INSERT INTO seasons (id, name) VALUES (1, 'S');
		INSERT INTO teams (id, slug, name) VALUES (1, 'a', 'A'), (2, 'b', 'B');
		INSERT INTO season_teams (season_id, team_id, division) VALUES (1, 1, 1), (1, 2, 1);
		INSERT INTO streamers (id, slug, name, created_at) VALUES (1, 'x', 'X', '2026-11-08T14:00:00Z');
		INSERT INTO matches (id, season_id, stage, team_a, team_b, has_result, stream_url) VALUES
			(1, 1, 'third', 1, 2, 1, NULL), (2, 1, 'third', 1, 2, 1, 'https://example.org/live'), (3, 1, 'third', 1, 2, 1, NULL), (4, 1, 'third', 1, 2, 1, NULL), (5, 1, 'third', 1, 2, 0, NULL);
		INSERT INTO streams (match_id, streamer_id, channel, claimed_at) VALUES
			(1, 1, 'ltd1', '2026-11-08T14:00:00Z'), (2, 1, 'ltd1', '2026-11-08T14:00:00Z'), (3, 1, 'ltd2', '2026-11-08T14:00:00Z'), (4, 1, 'own', '2026-11-08T14:00:00Z'), (5, 1, 'ltd1', '2026-11-08T14:00:00Z');
		INSERT INTO twitch_channels (channel, broadcaster_id, login, tokens, expires_at, connected_at) VALUES ('ltd1', '8', 'ligakanal', x'01', '2027-01-01T00:00:00Z', '2026-12-01T00:00:00Z');
		INSERT INTO streamer_twitch (streamer_id, broadcaster_id, login, tokens, expires_at, connected_at) VALUES (1, '9', 'x', x'01', '2027-01-01T00:00:00Z', '2026-12-01T00:00:00Z');
		INSERT INTO settings (key, updated_at) VALUES ('mail', '2026-12-01T00:00:00Z'), ('twitch', '2026-12-01T00:00:00Z');
		INSERT INTO notifications_sent (key, channel, status, created_at, updated_at) VALUES
			('m', 'mail', 'sent', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z'), ('t', 'twitch', 'sent', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z');
		INSERT INTO job_runs (job, started_at, finished_at, status) VALUES
			('cards', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z', 'ok'), ('twitch-titles', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z', 'ok')`)
	s, err := openFrom(path, files)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for query, want := range map[string][]string{
		"SELECT coalesce(stream_url, '') FROM matches ORDER BY id":  {"https://www.twitch.tv/ligakanal", "https://example.org/live", "", "", ""},
		"SELECT name FROM sqlite_schema WHERE name LIKE '%twitch%'": {},
		"SELECT key FROM settings":                                  {"mail"},
		"SELECT key FROM notifications_sent":                        {"m"},
		"SELECT job FROM job_runs":                                  {"cards"},
	} {
		if got := names(t, s.db, query); !slices.Equal(got, want) {
			t.Errorf("%s = %q, want %q", query, got, want)
		}
	}
}

func TestADatabaseIsCopiedBeforeItIsMigrated(t *testing.T) {
	files := later(t, map[string]string{
		"002_notes.sql": "CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT)",
		"003_loud.sql":  "ALTER TABLE notes ADD COLUMN loud INTEGER NOT NULL DEFAULT 0",
	})
	backups := filepath.Join(t.TempDir(), "backups")
	migrate := func(path string) {
		t.Helper()
		s, err := openFrom(path, files, BackupBeforeMigrating(backups))
		if err != nil {
			t.Fatal(err)
		}
		s.Close()
	}
	copies := func() []string {
		names := []string{}
		entries, _ := os.ReadDir(backups)
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return names
	}
	copied := func(name string) (version int, step string) {
		t.Helper()
		db := rawDB(t, filepath.Join(backups, name))
		defer db.Close()
		if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow("SELECT value FROM meta WHERE key = 'step'").Scan(&step); err != nil {
			t.Fatal(err)
		}
		return version, step
	}

	fresh := filepath.Join(t.TempDir(), "fresh.db")
	migrate(fresh)
	migrate(fresh)
	if got := copies(); len(got) != 0 {
		t.Fatalf("a new database, or one with nothing pending, was copied: %v", got)
	}

	migrate(migratedTo(t, files, 1, "INSERT INTO meta (key, value) VALUES ('step', 'two behind')"))
	migrate(migratedTo(t, files, 2, "INSERT INTO meta (key, value) VALUES ('step', 'one behind')"))
	const name = "before-migration-003.db"
	if got, want := copies(), []string{"before-migration-002.db", name}; !slices.Equal(got, want) {
		t.Fatalf("copies = %v, want %v", got, want)
	}
	if version, step := copied(name); version != 2 || step != "one behind" {
		t.Errorf("the copy has schema %d and step %q, want the state before the migration", version, step)
	}

	migrate(migratedTo(t, files, 2, "INSERT INTO meta (key, value) VALUES ('step', 'after a rollback')"))
	if _, step := copied(name); step != "after a rollback" {
		t.Errorf("the copy still holds %q: an older copy of the same name was kept", step)
	}

	if err := os.WriteFile(filepath.Join(backups, "blocked"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	path := migratedTo(t, files, 2, "SELECT 1")
	if s, err := openFrom(path, files, BackupBeforeMigrating(filepath.Join(backups, "blocked"))); err == nil {
		s.Close()
		t.Error("a database was migrated although it could not be copied first")
	}
	var version int
	if err := rawDB(t, path).QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 2 {
		t.Errorf("schema %d (%v) after a refused migration, want 2", version, err)
	}
}

func TestOldMigrationCopiesAreRemovedAndNothingElse(t *testing.T) {
	dir := t.TempDir()
	cutoff := time.Date(2027, 1, 15, 3, 0, 0, 0, time.UTC)
	files := map[string]time.Time{
		"before-migration-047.db":          cutoff.Add(-time.Hour),
		".partial-before-migration-046.db": cutoff.Add(-time.Hour),
		"before-migration-048.db":          cutoff.Add(time.Hour),
		".partial-before-migration-048.db": cutoff.Add(time.Hour),
		"before-migration-048.db.bak":      cutoff.Add(-time.Hour),
		"inkwell-20270101T030000Z.db":      cutoff.Add(-time.Hour),
		"notes.txt":                        cutoff.Add(-time.Hour),
	}
	for name, at := range files {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "before-migration-001.db"), 0o700); err != nil {
		t.Fatal(err)
	}
	removed, err := RemoveMigrationBackups(dir, cutoff)
	if err != nil || removed != 2 {
		t.Fatalf("removed %d, %v", removed, err)
	}
	entries, _ := os.ReadDir(dir)
	var left []string
	for _, e := range entries {
		left = append(left, e.Name())
	}
	want := []string{".partial-before-migration-048.db", "before-migration-001.db", "before-migration-048.db", "before-migration-048.db.bak", "inkwell-20270101T030000Z.db", "notes.txt"}
	if !slices.Equal(left, want) {
		t.Fatalf("left %v, want %v", left, want)
	}
}
