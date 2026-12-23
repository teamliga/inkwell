package store

import (
	"fmt"
	"path/filepath"
	"testing"
)

// openMigratedFrom fills a database that has only the first n migrations with
// seed, then opens it, which runs the rest.
func openMigratedFrom(t *testing.T, n int, seed string) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	files, err := migrations.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	db := rawDB(t, path)
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA synchronous = OFF; PRAGMA journal_mode = MEMORY"); err != nil {
		t.Fatal(err)
	}
	for _, f := range files[:n] {
		sql, err := migrations.ReadFile("migrations/" + f.Name())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(string(sql)); err != nil {
			t.Fatalf("%s: %v", f.Name(), err)
		}
	}
	if _, err := db.Exec(fmt.Sprintf("%s; PRAGMA user_version = %d;", seed, n)); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s := open(t, path)
	t.Cleanup(func() { s.Close() })
	return s
}

func TestSeasonCountryMigrationCopiesTheTeams(t *testing.T) {
	s := openMigratedFrom(t, 41, `
		INSERT INTO seasons (id, name, is_current, competition_format) VALUES (4, 'Saison 4', 1, 'dach2027');
		INSERT INTO teams (id, slug, name, country) VALUES (1, 'crows', 'Crows', 'AT'), (2, 'bears', 'Bears', NULL);
		INSERT INTO season_teams (season_id, team_id, division) VALUES (4, 1, 1), (4, 2, 1)`)
	if got := rows(t, s, "SELECT team_id, country FROM season_teams ORDER BY team_id"); got != "1 AT\n2 <nil>" {
		t.Fatalf("countries after the migration: %q", got)
	}
}

func TestResyncMigrationMakesTheCardSyncDue(t *testing.T) {
	s := openMigratedFrom(t, 44, "UPDATE meta SET value = 1800000000 WHERE key = 'cards_synced_at'")
	if last, err := s.CardsSyncedAt(t.Context()); err != nil || !last.IsZero() {
		t.Fatalf("last sync %v (%v), want none", last, err)
	}
}
