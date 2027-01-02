package store

import (
	"context"
	"testing"
	"time"
)

func TestCleanupExpired(t *testing.T) {
	s := scheduleLeague(t)
	ctx := context.Background()
	acc, _ := signUp(t, s, "kim@example.org", "admin")
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	past, future := stamp(now.Add(-time.Minute)), stamp(now.Add(time.Hour))
	mustExec(t, s, `
		INSERT INTO sessions (token_hash, account_id, created_at, last_seen_at, expires_at) VALUES
			(x'01', ?1, ?2, ?2, ?2), (x'02', ?1, ?2, ?2, ?3);
		INSERT INTO tokens (token_hash, kind, account_id, created_at, expires_at, used_at) VALUES
			(x'11', 'reset', ?1, ?2, ?2, NULL), (x'12', 'reset', ?1, ?2, ?3, ?2), (x'13', 'reset', ?1, ?2, ?3, NULL);
		-- Match 23 was on 2 December (links end 2 days after it), 22 on 15 December
		-- but moved to the 19th; 20 has no date (links end 30 days after they were made).
		UPDATE matches SET scheduled_at = '2026-12-19T18:00:00Z' WHERE id = 22;
		INSERT INTO caster_links (match_id, token_hash, created_at, expires_at) VALUES
			(23, x'31', '2026-11-30T10:00:00Z', '2026-12-04T18:00:00Z'),
			(22, x'32', '2026-12-10T10:00:00Z', '2026-12-17T18:00:00Z'),
			(20, x'33', '2026-11-10T10:00:00Z', '2026-12-10T10:00:00Z'),
			(20, x'34', '2026-12-10T10:00:00Z', '2027-01-09T10:00:00Z');
		INSERT INTO judge_tests (token_hash, name, questions, max_score, pass_percent, created_at, expires_at, submitted_at, answers, score) VALUES
			(x'41', 'Alt offen', '[]', 1, 80, '2026-10-01T10:00:00Z', '2026-11-01T10:00:00Z', NULL, NULL, NULL),
			(x'42', 'Alt beantwortet', '[]', 1, 80, '2026-10-01T10:00:00Z', '2026-11-01T10:00:00Z', '2026-10-02T10:00:00Z', '[]', 1),
			(x'44', 'Vor einem Jahr', '[]', 1, 80, '2025-10-01T10:00:00Z', '2025-11-01T10:00:00Z', '2025-10-02T10:00:00Z', '[]', 1),
			(x'43', 'Gerade abgelaufen', '[]', 1, 80, '2026-12-01T10:00:00Z', '2026-12-15T10:00:00Z', NULL, NULL, NULL);`,
		acc.ID, past, future)
	c, err := s.CleanupExpired(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	// The signup's own session (idle since t0) and used invite count too.
	if c != (Cleaned{Sessions: 2, Tokens: 3, CasterLinks: 2, JudgeTests: 2}) {
		t.Fatalf("cleaned %+v", c)
	}
	left := func(query string) []string {
		t.Helper()
		var out []string
		rows, err := s.db.Query(query)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var v string
			rows.Scan(&v)
			out = append(out, v)
		}
		return out
	}
	if got := left("SELECT hex(token_hash) FROM caster_links ORDER BY 1"); len(got) != 2 || got[0] != "32" || got[1] != "34" {
		t.Errorf("caster links left: %v", got)
	}
	if got := left("SELECT name FROM judge_tests ORDER BY id"); len(got) != 2 || got[0] != "Alt beantwortet" || got[1] != "Gerade abgelaufen" {
		t.Errorf("judge tests left: %v", got)
	}
	if got := left("SELECT hex(token_hash) FROM tokens"); len(got) != 1 || got[0] != "13" {
		t.Errorf("tokens left: %v", got)
	}
}

func TestPruneJobRuns(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	old, err := s.StartJobRun(ctx, "backup", nil, now.AddDate(0, 0, -JobRunDays-1))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishJobRun(ctx, old, "", nil, now.AddDate(0, 0, -JobRunDays-1)); err != nil {
		t.Fatal(err)
	}
	for i := range JobRunsKept + 2 {
		id, err := s.StartJobRun(ctx, "schedule", nil, now.Add(time.Duration(i-JobRunsKept-2)*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		if i < JobRunsKept+1 {
			if err := s.FinishJobRun(ctx, id, "", nil, now); err != nil {
				t.Fatal(err)
			}
		}
	}
	n, err := s.PruneJobRuns(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("pruned %d, want the old backup run and the two oldest schedule runs", n)
	}
	runs, err := s.JobRuns(ctx, "schedule", JobRunsKept+10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != JobRunsKept || runs[0].Status != JobRunning {
		t.Fatalf("%d schedule runs left, newest %s", len(runs), runs[0].Status)
	}
}
