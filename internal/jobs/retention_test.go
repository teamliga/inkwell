package jobs

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"inkwell/internal/store"
)

func TestPrune(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 8, 3, 0, 0, 0, time.Local)
	if err := s.AddPageViews(ctx, map[string]map[string]int{"2025-01-01": {"/": 1}, "2026-11-07": {"/": 1}}, 10); err != nil {
		t.Fatal(err)
	}
	for _, at := range []time.Time{now.AddDate(-3, 0, 0), now.AddDate(0, 0, -1)} {
		if _, err := s.AddContactMessage(ctx, store.ContactMessage{Topic: "other", Name: "N", Email: "n@example.org", Message: "Hallo zusammen"}, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := Prune(ctx, s, now); err != nil {
		t.Fatal(err)
	}
	days, _ := s.PageViewsByDay(ctx, "2000-01-01", "2100-01-01")
	messages, _ := s.ContactMessages(ctx, store.InboxAll)
	if len(days) != 1 || len(messages) != 1 {
		t.Fatalf("left %v and %d messages", days, len(messages))
	}
}

func TestPruneMatchChat(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 8, 3, 0, 0, 0, time.UTC)
	err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`
			INSERT INTO seasons (id, name, is_current) VALUES (1, 'Saison 1', 0);
			INSERT INTO teams (id, slug, name) VALUES (1, 'crows', 'Soot Crows'), (2, 'bears', 'Bramble Badgers');
			INSERT INTO season_teams (season_id, team_id, division) VALUES (1, 1, 1), (1, 2, 1);
			INSERT INTO matches (id, season_id, stage, team_a, team_b, scheduled_at, has_result) VALUES
				(1, 1, 'final', 1, 2, '2026-05-01T18:00:00Z', 1), (2, 1, 'semi1', 1, 2, '2026-10-01T18:00:00Z', 1);
			INSERT INTO match_chat (match_id, body, created_at) VALUES (1, 'alt', '2026-04-30T10:00:00Z'), (2, 'neu', '2026-09-30T10:00:00Z');`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := Prune(ctx, s, now); err != nil {
		t.Fatal(err)
	}
	if old, _ := s.ChatMessages(ctx, 1, 0); len(old) != 0 {
		t.Fatalf("old chat left: %+v", old)
	}
	if recent, _ := s.ChatMessages(ctx, 2, 0); len(recent) != 1 {
		t.Fatalf("recent chat = %+v", recent)
	}
}

func TestPruneApplications(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 8, 3, 0, 0, 0, time.UTC)
	err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`
			INSERT INTO recruit_applications (kind, name, email, discord, created_at, status, handled_at) VALUES
				('judge', 'C', 'c@example.org', 'c', '2026-01-02T00:00:00Z', 'declined', '2026-01-03T00:00:00Z'),
				('judge', 'D', 'd@example.org', 'd', '2026-10-02T00:00:00Z', 'open', NULL);`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := Prune(ctx, s, now); err != nil {
		t.Fatal(err)
	}
	if apps, _ := s.RecruitApplications(ctx); len(apps) != 1 || apps[0].Name != "D" {
		t.Fatalf("applications = %+v", apps)
	}
}
