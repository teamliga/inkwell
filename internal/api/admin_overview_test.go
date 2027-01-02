package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"inkwell/internal/jobs"
	"inkwell/internal/mail"
)

func TestAdminOverview(t *testing.T) {
	a, s := newTestAPI(t)
	_, session := loggedIn(t, s, "admin@example.org", "admin")
	c := []string{"Cookie", cookie + "=" + session}

	// No season yet: only the photo list can have entries.
	rec := get(t, a, "/api/admin/overview", c...)
	wantStatus(t, rec, http.StatusOK, "")
	if got := rec.Body.String(); got != `{"season":null,"teamsWithoutLogo":[],"shortRosters":[],"minRoster":5,"dach2027":false,"matchdaysWithoutDates":[],"resultsMissing":[],"unpublished":[],"disputedResults":[],"openMessages":[],"openCostShares":[],"pendingRegistrations":[],"system":[{"kind":"imprint"},{"kind":"privacy"},{"kind":"mail"}]}`+"\n" {
		t.Fatalf("empty overview = %s", got)
	}

	exec(t, s, `INSERT INTO seasons (id, name, starts_on, is_current) VALUES (1, 'Saison 3', '2026-09-01', 1), (2, 'Saison 4', '2027-09-01', 0);
		INSERT INTO teams (id, slug, name, logo_path) VALUES (1, 'a', 'Alpha', 'uploads/teams/a.png'), (2, 'b', 'Beta', NULL), (3, 'c', 'Gamma', NULL);
		INSERT INTO season_teams (season_id, team_id, division) VALUES (1, 1, 1), (1, 2, 2), (2, 3, 1);
		INSERT INTO players (id, slug, name, image_path) VALUES
			(1, 'p1', 'Zoe', 'private/players/1.png'), (2, 'p2', 'anna', 'private/players/2.png'),
			(3, 'p3', 'Ben', 'private/players/3.png'), (4, 'p4', 'Cem', NULL), (5, 'p5', 'Dana', NULL);
		INSERT INTO rosters (season_id, player_id, team_id) VALUES (1, 1, 1), (1, 2, 1), (1, 3, 1), (1, 4, 1), (1, 5, 1), (2, 1, 3);
		INSERT INTO matchdays (season_id, no, date_from, date_to) VALUES (1, 1, '2026-09-01', '2026-09-07'), (1, 2, NULL, NULL), (2, 1, NULL, NULL);
		INSERT INTO matches (id, season_id, matchday_id, team_a, team_b, scheduled_at, has_result, published, is_live) VALUES
			(1, 1, 1, 1, 2, NULL, 0, 0, 0), (2, 1, 1, 2, 1, '2026-09-03T18:00:00Z', 1, 0, 0),
			(3, 1, 2, 1, 2, '2026-09-20T18:00:00+02:00', 0, 0, 0), (4, 1, 1, 1, 2, '2026-09-02T18:00:00Z', 1, 1, 0),
			(5, 1, 1, 2, 1, '2026-09-02T18:00:00Z', 0, 1, 1);
		INSERT INTO contact_messages (id, created_at, topic, name, email, message, handled_at) VALUES
			(1, '2026-09-02T10:00:00Z', 'team', 'Lena', 'lena@example.org', 'Wir möchten mitspielen.', NULL),
			(2, '2026-09-01T10:00:00Z', 'press', 'Max', 'max@example.org', 'Eine Frage zur Liga.', '2026-09-03T10:00:00Z');
		INSERT INTO team_cost_shares (season_id, team_id, status, updated_at) VALUES (1, 1, 'paid', '2026-08-20T10:00:00Z')`)
	a.now = func() time.Time { return time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC) }

	got := decode[adminOverviewResponse](t, get(t, a, "/api/admin/overview", c...).Body.Bytes())
	want := adminOverviewResponse{
		TeamsWithoutLogo:      []namedJSON{{2, "b", "Beta"}},
		ShortRosters:          []shortRosterJSON{{namedJSON{2, "b", "Beta"}, 0}},
		MinRoster:             5,
		MatchdaysWithoutDates: []int{2},
		ResultsMissing:        []openMatchJSON{{1, "Alpha", "Beta", 1, "regular"}},
		Unpublished:           []openMatchJSON{{2, "Beta", "Alpha", 1, "regular"}},
		DisputedResults:       []disputedResultJSON{},
		OpenMessages:          []openMessageJSON{{1, "Lena", "team"}},
		OpenCostShares:        []namedJSON{},
		PendingRegistrations:  []pendingRegistrationJSON{},
		System:                []systemIssueJSON{{Kind: "imprint"}, {Kind: "privacy"}, {Kind: "mail"}},
	}
	if got.Season == nil || got.Season.ID != 1 {
		t.Fatalf("season = %+v, want the current one", got.Season)
	}
	got.Season = nil
	if g, w := mustJSON(t, got), mustJSON(t, want); g != w {
		t.Fatalf("overview =\n%s\nwant\n%s", g, w)
	}

	exec(t, s, "UPDATE seasons SET cost_share_cents = 1000 WHERE id = 1")
	got = decode[adminOverviewResponse](t, get(t, a, "/api/admin/overview", c...).Body.Bytes())
	if len(got.OpenCostShares) != 1 || got.OpenCostShares[0] != (namedJSON{2, "b", "Beta"}) {
		t.Fatalf("open cost shares once the season has an amount = %+v", got.OpenCostShares)
	}

	// Another season by ?season=.
	got = decode[adminOverviewResponse](t, get(t, a, "/api/admin/overview?season=2", c...).Body.Bytes())
	if got.Season.ID != 2 || len(got.TeamsWithoutLogo) != 1 || got.ShortRosters[0].Players != 1 || len(got.MatchdaysWithoutDates) != 1 {
		t.Fatalf("season 2 overview = %+v", got)
	}
	wantStatus(t, get(t, a, "/api/admin/overview?season=9", c...), http.StatusNotFound, "not_found")
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAdminOverviewGoLiveIssues(t *testing.T) {
	a, s := newTestAPI(t)
	_, session := loggedIn(t, s, "admin@example.org", "admin")
	c := cookieOf(session)
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.WithMail(mail.Log{})
	sched := jobs.NewScheduler(s, jobs.Job{Name: "backup", Nightly: true}, jobs.Job{Name: "notify", Every: time.Minute})
	a.WithJobs(sched)
	exec(t, s, `UPDATE pages SET body = 'Verantwortlich: …' WHERE slug = 'impressum';
		INSERT INTO tournaments (id, slug, name, rounds_total, created_at) VALUES (1, 'quali-3', 'Quali Saison 3', 4, '2026-10-01T00:00:00Z');
		INSERT INTO quali_registrations (id, tournament_id, team_name, status, created_at, decided_at) VALUES
			(1, 1, 'Neue Tinte', 'pending', '2026-10-02T00:00:00Z', NULL),
			(2, 1, 'Alte Hasen', 'declined', '2026-10-01T00:00:00Z', '2026-10-03T00:00:00Z')`)
	run := func(job, status string, at time.Time) {
		t.Helper()
		var runErr error
		if status == "error" {
			runErr = errors.New("kaputt")
		}
		id, err := s.StartJobRun(context.Background(), job, nil, at)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.FinishJobRun(context.Background(), id, "", runErr, at.Add(time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	overview := func() adminOverviewResponse {
		t.Helper()
		return decode[adminOverviewResponse](t, get(t, a, "/api/admin/overview", c...).Body.Bytes())
	}

	got := overview()
	if g := mustJSON(t, got.System); g != `[{"kind":"privacy"},{"kind":"backup"}]` {
		t.Fatalf("system = %s", g)
	}
	if len(got.PendingRegistrations) != 1 || got.PendingRegistrations[0] != (pendingRegistrationJSON{1, "Neue Tinte", "Quali Saison 3"}) {
		t.Fatalf("registrations = %+v", got.PendingRegistrations)
	}

	run("backup", "ok", now.Add(-30*time.Hour))
	run("notify", "error", now.Add(-time.Minute))
	if g := mustJSON(t, overview().System); g != `[{"kind":"privacy"},{"kind":"backup","at":"2026-11-09T06:00:00Z"},{"kind":"job","job":"notify","at":"2026-11-10T11:59:00Z"}]` {
		t.Fatalf("stale backup, failed job: %s", g)
	}
	run("backup", "error", now.Add(-2*time.Hour))
	run("notify", "ok", now)
	if g := mustJSON(t, overview().System); g != `[{"kind":"privacy"},{"kind":"backup","at":"2026-11-09T06:00:00Z"}]` {
		t.Fatalf("failed backup once: %s", g)
	}
	run("backup", "ok", now.Add(-time.Hour))
	if g := mustJSON(t, overview().System); g != `[{"kind":"privacy"}]` {
		t.Fatalf("fresh backup: %s", g)
	}

	sched.Add(jobs.Job{Name: jobs.OffsiteJobName, Nightly: true})
	if g := mustJSON(t, overview().System); g != `[{"kind":"privacy"},{"kind":"offsite"}]` {
		t.Fatalf("no copy off the host yet: %s", g)
	}
	run(jobs.OffsiteJobName, "ok", now.Add(-time.Hour))
	run(jobs.OffsiteJobName, "error", now)
	if g := mustJSON(t, overview().System); g != `[{"kind":"privacy"},{"kind":"job","job":"offsite","at":"2026-11-10T12:00:00Z"}]` {
		t.Fatalf("failed after a fresh copy: %s", g)
	}
}
