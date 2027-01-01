package store

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// openMigratedFrom fills a database that has only the first n migrations with
// seed, then opens it, which runs the rest.
func openMigratedFrom(t *testing.T, n int, seed string) *Store {
	t.Helper()
	s := open(t, migratedFile(t, n, seed))
	t.Cleanup(func() { s.Close() })
	return s
}

func migratedFile(t *testing.T, n int, seed string) string {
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
		body, err := migrations.ReadFile("migrations/" + f.Name())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(string(body)); err != nil {
			t.Fatalf("%s: %v", f.Name(), err)
		}
	}
	if _, err := db.Exec(fmt.Sprintf("%s; PRAGMA user_version = %d;", seed, n)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	return path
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

func TestCommunityMigrationDropsItsTablesAndKeepsTheCalendar(t *testing.T) {
	s := openMigratedFrom(t, 47, `
		INSERT INTO players (id, slug, name) VALUES (1, 'mira', 'Mira');
		INSERT INTO stores (id, name, city, created_at) VALUES (1, 'Laden', 'Bonn', '2026-09-01T10:00:00Z');
		INSERT INTO community_players (id, name, name_key, player_id, created_at) VALUES (1, 'Mira K.', 'mira k.', 1, '2026-10-01T20:00:00Z');
		INSERT INTO community_events (id, store_id, name, starts_at, category, created_at)
			VALUES (1, 1, 'Runde', '2026-10-01T17:00:00Z', 'locals', '2026-09-20T10:00:00Z');
		INSERT INTO community_results (event_id, player_id, place) VALUES (1, 1, 1);
		INSERT INTO calendar_events (id, title, starts_on, kind, url, created_at) VALUES
			(7, 'Winterpause', '2026-12-21', 'community', NULL, '2026-11-01T10:00:00Z'),
			(8, 'Runde', '2026-10-01', 'community', '/community/events/1', '2026-11-01T10:00:00Z'),
			(9, 'Finale', '2027-06-01', 'league', '/tabelle', '2026-11-01T10:00:00Z'),
			(10, 'Rangliste', '2027-06-02', 'community', '/community?category=locals', '2026-11-01T10:00:00Z')`)
	if got := rows(t, s, `SELECT type, name FROM sqlite_master
		WHERE tbl_name IN ('stores', 'community_players', 'community_events', 'community_results')
			OR sql LIKE '%community\_%' ESCAPE '\' OR sql LIKE '%REFERENCES stores%'`); got != "" {
		t.Errorf("left of the community area:\n%s", got)
	}
	if got := rows(t, s, "SELECT id, title, kind, url FROM calendar_events ORDER BY id"); got != "7 Winterpause community <nil>\n8 Runde community <nil>\n9 Finale league /tabelle\n10 Rangliste community <nil>" {
		t.Errorf("calendar entries after the migration: %q", got)
	}
	if got := rows(t, s, "SELECT name FROM sqlite_master WHERE name = 'calendar_events_by_day'"); got != "calendar_events_by_day" {
		t.Errorf("the calendar's index: %q", got)
	}
	if got := rows(t, s, "SELECT id, name FROM players"); got != "1 Mira" {
		t.Errorf("players after the migration: %q", got)
	}
}

func TestRaffleAddressAndPayMigrationDropsItsTables(t *testing.T) {
	s := openMigratedFrom(t, 48, `
		INSERT INTO accounts (id, email, name, created_at) VALUES (1, 'judge@example.org', 'Jo', '2026-09-01T10:00:00Z');
		INSERT INTO teams (id, slug, name) VALUES (1, 'crows', 'Crows');
		INSERT INTO kit_addresses (account_id, address, updated_at) VALUES (1, x'00', '2026-10-01T10:00:00Z');
		INSERT INTO team_addresses (team_id, kind, address, updated_at) VALUES (1, 'shipping', x'00', '2026-10-01T10:00:00Z'),
			(1, 'billing', x'00', '2026-10-01T10:00:00Z');
		INSERT INTO contests (id, slug, title, starts_at, ends_at, created_at)
			VALUES (1, 'winterlos', 'Winterlos', '2026-11-01T00:00:00Z', '2027-01-31T23:00:00Z', '2026-11-01T00:00:00Z');
		INSERT INTO contest_entries (contest_id, name, email, created_at) VALUES (1, 'A', 'a@example.org', '2026-11-03T09:00:00Z');
		INSERT INTO seasons (id, name, is_current, stream_rate_cents) VALUES (1, 'Saison 3', 1, 1500);
		INSERT INTO streamers (id, slug, name, created_at) VALUES (1, 'funkenfee', 'Funkenfee', '2026-09-01T10:00:00Z');
		INSERT INTO streamer_payouts (streamer_id, season_id, paid_cents, paid_at) VALUES (1, 1, 1500, '2026-12-01T10:00:00Z');
		INSERT INTO calendar_events (id, title, starts_on, kind, url, created_at) VALUES
			(7, 'Verlosung', '2026-12-21', 'league', '/gewinnspiel/winterlos', '2026-11-01T10:00:00Z'),
			(8, 'Alle Verlosungen', '2026-12-22', 'league', '/gewinnspiel', '2026-11-01T10:00:00Z'),
			(9, 'Finale', '2027-06-01', 'league', '/tabelle', '2026-11-01T10:00:00Z')`)
	if got := rows(t, s, `SELECT type, name FROM sqlite_master
		WHERE tbl_name IN ('contests', 'contest_entries', 'kit_addresses', 'team_addresses', 'streamer_payouts')
			OR sql LIKE '%contest%' OR sql LIKE '%\_addresses%' ESCAPE '\' OR sql LIKE '%payout%' OR sql LIKE '%stream_rate%'`); got != "" {
		t.Errorf("left of raffles, addresses and pay:\n%s", got)
	}
	if got := rows(t, s, "SELECT id, title, url FROM calendar_events ORDER BY id"); got != "7 Verlosung <nil>\n8 Alle Verlosungen <nil>\n9 Finale /tabelle" {
		t.Errorf("calendar entries after the migration: %q", got)
	}
	if got := rows(t, s, `SELECT (SELECT count(*) FROM accounts), (SELECT count(*) FROM teams),
		(SELECT count(*) FROM streamers), (SELECT name FROM seasons WHERE is_current)`); got != "1 1 1 Saison 3" {
		t.Errorf("accounts, teams, streamers and the season after the migration: %q", got)
	}
}

func TestADatabaseIsCopiedBeforeItIsMigrated(t *testing.T) {
	files, err := migrations.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	last := len(files)
	backups := filepath.Join(t.TempDir(), "backups")
	migrate := func(path string) {
		t.Helper()
		s, err := Open(path, BackupBeforeMigrating(backups))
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

	migrate(migratedFile(t, last-2, "INSERT INTO meta (key, value) VALUES ('step', 'two behind')"))
	migrate(migratedFile(t, last-1, "INSERT INTO meta (key, value) VALUES ('step', 'one behind')"))
	name := fmt.Sprintf("before-migration-%03d.db", last)
	if got, want := copies(), []string{fmt.Sprintf("before-migration-%03d.db", last-1), name}; !slices.Equal(got, want) {
		t.Fatalf("copies = %v, want %v", got, want)
	}
	if version, step := copied(name); version != last-1 || step != "one behind" {
		t.Errorf("the copy has schema %d and step %q, want the state before the migration", version, step)
	}

	migrate(migratedFile(t, last-1, "INSERT INTO meta (key, value) VALUES ('step', 'after a rollback')"))
	if _, step := copied(name); step != "after a rollback" {
		t.Errorf("the copy still holds %q: an older copy of the same name was kept", step)
	}

	if err := os.WriteFile(filepath.Join(backups, "blocked"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	path := migratedFile(t, last-1, "SELECT 1")
	if s, err := Open(path, BackupBeforeMigrating(filepath.Join(backups, "blocked"))); err == nil {
		s.Close()
		t.Error("a database was migrated although it could not be copied first")
	}
	var version int
	if err := rawDB(t, path).QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != last-1 {
		t.Errorf("schema %d (%v) after a refused migration, want %d", version, err, last-1)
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
