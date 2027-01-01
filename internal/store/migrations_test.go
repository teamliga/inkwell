package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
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

func TestMigrateAppliesLaterFilesInOrderAndOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	open(t, path).Close()
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatal(err)
	}
	s := &Store{db: db}
	defer s.Close()
	version := func() (v int) {
		t.Helper()
		if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if version() != 1 {
		t.Fatalf("a new database is at version %d, want 1", version())
	}

	steps := map[string]string{
		"002_notes.sql": "CREATE TABLE notes (id INTEGER PRIMARY KEY, team_id INTEGER REFERENCES teams(id), body TEXT); INSERT INTO notes (body) VALUES ('first')",
		"003_shout.sql": "UPDATE notes SET body = upper(body)",
	}
	for range 2 {
		if err := s.migrateFrom(later(t, steps)); err != nil {
			t.Fatal(err)
		}
	}
	if got := rows(t, s, "SELECT id, body FROM notes"); got != "1 FIRST" || version() != 3 {
		t.Fatalf("notes = %q at version %d, want one row 'FIRST' at 3", got, version())
	}

	steps["004_orphan.sql"] = "INSERT INTO notes (team_id, body) VALUES (404, 'nobody')"
	err = s.migrateFrom(later(t, steps))
	if err == nil || !strings.Contains(err.Error(), "004_orphan.sql") {
		t.Fatalf("a migration leaving a dangling reference: %v", err)
	}
	if got := rows(t, s, "SELECT count(*) FROM notes"); got != "1" || version() != 3 {
		t.Fatalf("after the refused migration: %s notes at version %d, want 1 at 3", got, version())
	}
}
