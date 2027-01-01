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
