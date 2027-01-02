package notify

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"inkwell/internal/store"
)

type sentMail struct{ to, subject, body string }

type fakeMail struct {
	mu   sync.Mutex
	sent []sentMail
	fail error
}

func (m *fakeMail) Send(_ context.Context, to, subject, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return m.fail
	}
	m.sent = append(m.sent, sentMail{to, subject, body})
	return nil
}

func (m *fakeMail) take() []sentMail {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.sent
	m.sent = nil
	return out
}

func recipients(list []sentMail) []string {
	var out []string
	for _, m := range list {
		out = append(out, m.to)
	}
	slices.Sort(out)
	return out
}

var t0 = time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)

func exec(t *testing.T, s *store.Store, query string, args ...any) {
	t.Helper()
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// league is two teams of the current season with a match on matchday 1
// (30 November to 13 December), managed by a@ (crows) and b@ (bears); c@ is
// invited to the bears but hasn't signed up.
func league(t *testing.T) (*store.Store, map[string]int64) {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	exec(t, s, `
		INSERT INTO seasons (id, name, is_current) VALUES (1, 'Saison 3', 1);
		INSERT INTO teams (id, slug, name) VALUES (1, 'crows', 'Soot Crows'), (2, 'bears', 'Bramble Badgers');
		INSERT INTO season_teams (season_id, team_id, division) VALUES (1, 1, 1), (1, 2, 1);
		INSERT INTO matchdays (id, season_id, no, date_from, date_to) VALUES (1, 1, 1, '2026-11-30', '2026-12-13');
		INSERT INTO matches (id, season_id, stage, matchday_id, team_a, team_b) VALUES (20, 1, 'regular', 1, 1, 2);`)
	ctx := context.Background()
	ids := map[string]int64{}
	for _, m := range []struct {
		email string
		team  int64
		join  bool
	}{{"a@example.org", 1, true}, {"b@example.org", 2, true}, {"c@example.org", 2, false}} {
		token, err := s.Invite(ctx, m.email, []string{"manager"}, nil, t0)
		if err != nil {
			t.Fatal(err)
		}
		acc, err := s.AccountByEmail(ctx, m.email)
		if err != nil {
			t.Fatal(err)
		}
		if m.join {
			if _, _, err := s.UseToken(ctx, store.TokenInvite, token, "", "hash", t0); err != nil {
				t.Fatal(err)
			}
		}
		ids[m.email] = acc.ID
		exec(t, s, "INSERT INTO team_managers (team_id, account_id, added_at) VALUES (?, ?, ?)", m.team, acc.ID, t0.Format(time.RFC3339))
	}
	return s, ids
}

func run(t *testing.T, n *Notifier, now time.Time) string {
	t.Helper()
	detail, err := n.Run(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	return detail
}

func TestNotifyProposals(t *testing.T) {
	s, ids := league(t)
	ctx := context.Background()
	m := &fakeMail{}
	n := &Notifier{Store: s, Mail: m, PublicURL: "https://liga.example"}
	if d := run(t, n, t0); !strings.HasPrefix(d, "Gestartet") {
		t.Fatalf("first run: %s", d)
	}

	ref, err := s.ManagerMatch(ctx, 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	crows := ids["a@example.org"]
	start := time.Date(2026, 12, 3, 18, 0, 0, 0, time.UTC)
	proposal, err := s.ProposeDate(ctx, 1, ref, start, &crows, t0.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	run(t, n, t0.Add(2*time.Minute))
	sent := m.take()
	if got := recipients(sent); !slices.Equal(got, []string{"b@example.org"}) {
		t.Fatalf("proposal mailed to %v", got)
	}
	if !strings.Contains(sent[0].body, "Soot Crows schlägt") || !strings.Contains(sent[0].body, "03.12.2026 um 19:00 Uhr") ||
		!strings.Contains(sent[0].body, "https://liga.example/manager/termine/20?team=bears") {
		t.Fatalf("mail:\n%s", sent[0].body)
	}
	if d := run(t, n, t0.Add(3*time.Minute)); len(m.take()) != 0 {
		t.Fatalf("sent again: %s", d)
	}

	bearsRef, err := s.ManagerMatch(ctx, 2, 20)
	if err != nil {
		t.Fatal(err)
	}
	bears := ids["b@example.org"]
	if err := s.AnswerProposal(ctx, 2, bearsRef, proposal, false, &bears, t0.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	run(t, n, t0.Add(5*time.Minute))
	sent = m.take()
	if got := recipients(sent); !slices.Equal(got, []string{"a@example.org"}) || sent[0].subject != "Inkwell: Terminvorschlag abgelehnt" {
		t.Fatalf("decline mailed to %v: %+v", got, sent)
	}

	// A proposal nobody answers becomes binding: both teams hear of it.
	if _, err := s.ProposeDate(ctx, 1, ref, start.Add(time.Hour), &crows, t0.Add(6*time.Minute)); err != nil {
		t.Fatal(err)
	}
	run(t, n, t0.Add(7*time.Minute))
	m.take()
	bindAt := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	if ids, err := s.BindDueProposalMatches(ctx, bindAt); err != nil || len(ids) != 1 {
		t.Fatalf("bound %v, %v", ids, err)
	}
	run(t, n, bindAt.Add(time.Minute))
	sent = m.take()
	if got := recipients(sent); !slices.Equal(got, []string{"a@example.org", "b@example.org"}) || sent[0].subject != "Inkwell: Termin steht fest" {
		t.Fatalf("binding mailed to %v: %+v", got, sent)
	}
}

func TestNotifySkipsWhatPredatesIt(t *testing.T) {
	s, _ := league(t)
	exec(t, s, `UPDATE matches SET has_result = 1, published = 1, score_a = 4, score_b = 2 WHERE id = 20;
		INSERT INTO schedule_proposals (match_id, team_id, starts_at, respond_by, created_at) VALUES (20, 1, '2026-12-03T18:00:00Z', '2026-11-24T23:00:00Z', ?)`,
		t0.Add(-time.Hour).Format(time.RFC3339))
	d, h := testDiscord(t, status(http.StatusNoContent, ""))
	m := &fakeMail{}
	n := &Notifier{Store: s, Mail: m, Discord: d, PublicURL: "https://liga.example"}
	if detail := run(t, n, t0); detail != "Gestartet, bestehende übersprungen: 3" {
		t.Fatalf("first run: %s", detail)
	}
	run(t, n, t0.Add(time.Minute))
	if h.calls.Load() != 0 || len(m.take()) != 0 {
		t.Fatal("announced what was there before the first run")
	}
}

func TestNotifyDiscordResults(t *testing.T) {
	s, _ := league(t)
	exec(t, s, `INSERT INTO teams (id, slug, name) VALUES (3, 'ducks', 'Puddle Ducks');
		INSERT INTO season_teams (season_id, team_id, division) VALUES (1, 3, 1);
		INSERT INTO matches (id, season_id, stage, matchday_id, team_a, team_b) VALUES (21, 1, 'regular', 1, 3, 1);`)
	d, h := testDiscord(t, status(http.StatusNoContent, ""))
	n := &Notifier{Store: s, Mail: &fakeMail{}, Discord: d, PublicURL: "https://liga.example"}
	run(t, n, t0)
	exec(t, s, "UPDATE matches SET has_result = 1, published = 1, score_a = 4, score_b = 2 WHERE id = 20")
	if detail := run(t, n, t0.Add(time.Minute)); detail != "Gesendet: 1, übersprungen: 0, fehlgeschlagen: 0" {
		t.Fatalf("run: %s", detail)
	}
	if body := h.last.Load().(string); !strings.Contains(body, `Division 1, Spieltag 1: Soot Crows **4:2** Bramble Badgers · https://liga.example/match/20`) {
		t.Fatalf("posted %s", body)
	}
	exec(t, s, "UPDATE matches SET has_result = 1, published = 1, score_a = 3, score_b = 3 WHERE id = 21")
	run(t, n, t0.Add(2*time.Minute))
	if h.calls.Load() != 3 {
		t.Fatalf("%d posts, want one per result and one for the complete matchday", h.calls.Load())
	}
	run(t, n, t0.Add(3*time.Minute))
	if h.calls.Load() != 3 {
		t.Fatal("posted again")
	}

	exec(t, s, `INSERT INTO matches (id, season_id, stage, team_a, team_b, scheduled_at, has_result, published, score_a, score_b)
		VALUES (22, 1, 'final', 1, 3, '2026-10-20T18:00:00Z', 1, 1, 4, 0)`)
	run(t, n, t0.Add(4*time.Minute))
	if h.calls.Load() != 3 {
		t.Fatal("posted the result of a match played weeks ago")
	}
}

func TestNotifyDiscordSaysHowADuelWasDecided(t *testing.T) {
	for _, c := range []struct{ values, want string }{
		{`2, 2, 0, 4, 5, NULL, 'b', 'games', NULL`, "**2:2** Bramble Badgers (4:5 nach Spielen) ·"},
		{`2, 2, 0, 4, 4, NULL, 'a', 'captain', NULL`, "**2:2** Bramble Badgers (Kapitäns-Bo1 an Soot Crows) ·"},
		{`2, 2, 0, 4, 4, NULL, 'b', 'ruling', 'Los'`, "**2:2** Bramble Badgers (Ligaleitung entscheidet für Bramble Badgers) ·"},
		{`0, 0, 0, 0, 0, 'a', 'b', 'no_show', NULL`, "**0:4** Bramble Badgers (Soot Crows nicht angetreten) ·"},
		{`3, 1, 0, 6, 3, NULL, 'a', 'tables', NULL`, "**3:1** Bramble Badgers ·"},
	} {
		s, _ := league(t)
		d, h := testDiscord(t, status(http.StatusNoContent, ""))
		n := &Notifier{Store: s, Mail: &fakeMail{}, Discord: d, PublicURL: "https://liga.example"}
		exec(t, s, `INSERT INTO matches (id, season_id, stage, matchday_id, team_a, team_b) VALUES (21, 1, 'regular', 1, 2, 1)`)
		run(t, n, t0)
		publishDuel(t, s, 1, c.values)
		run(t, n, t0.Add(time.Minute))
		if body, _ := h.last.Load().(string); !strings.Contains(body, c.want) {
			t.Errorf("posted %s, want %s", body, c.want)
		}
	}
}

// values are the scores, no_show, winner, decided_by and ruling_note of match 20.
func publishDuel(t *testing.T, s *store.Store, revision int, values string) {
	t.Helper()
	exec(t, s, `UPDATE matches SET competition_format = 'dach2027', has_result = 1, published = 1, score_a = 2, score_b = 2 WHERE id = 20;
		UPDATE dach_results SET superseded_at = '2026-12-02T00:00:00Z' WHERE match_id = 20`)
	exec(t, s, fmt.Sprintf(`INSERT INTO dach_results (match_id, revision, source, source_revision, digest, points_a, points_b, published_at,
			tables_a, tables_b, tables_drawn, games_a, games_b, no_show, winner, decided_by, ruling_note)
		VALUES (20, %[1]d, 'admin', %[1]d, 'x%[1]d', 0, 0, '2026-12-01T00:00:00Z', %[2]s)`, revision, values))
}

func TestNotifyDiscordPostsARulingAfterTheLevelDuel(t *testing.T) {
	s, _ := league(t)
	d, h := testDiscord(t, status(http.StatusNoContent, ""))
	n := &Notifier{Store: s, Mail: &fakeMail{}, Discord: d, PublicURL: "https://liga.example"}
	exec(t, s, `INSERT INTO matches (id, season_id, stage, matchday_id, team_a, team_b) VALUES (21, 1, 'regular', 1, 2, 1)`)
	run(t, n, t0)
	for i, c := range []struct{ values, want string }{
		{`2, 2, 0, 4, 4, NULL, NULL, 'pending_ruling', NULL`, "Entscheidung der Ligaleitung steht aus"},
		{`2, 2, 0, 4, 4, NULL, 'a', 'ruling', 'Los'`, "Ligaleitung entscheidet für Soot Crows"},
	} {
		publishDuel(t, s, i+1, c.values)
		run(t, n, t0.Add(time.Duration(i+1)*time.Minute))
		run(t, n, t0.Add(time.Duration(i+1)*time.Minute+time.Second))
		if body, _ := h.last.Load().(string); !strings.Contains(body, c.want) || int(h.calls.Load()) != i+1 {
			t.Errorf("%d posts, last %s, want %s", h.calls.Load(), body, c.want)
		}
	}
}

func TestNotifyDiscordCorrectsAChangedResult(t *testing.T) {
	s, _ := league(t)
	d, h := testDiscord(t, status(http.StatusNoContent, ""))
	n := &Notifier{Store: s, Mail: &fakeMail{}, Discord: d, PublicURL: "https://liga.example"}
	exec(t, s, `INSERT INTO matches (id, season_id, stage, matchday_id, team_a, team_b) VALUES (21, 1, 'regular', 1, 2, 1)`)
	run(t, n, t0)
	now, posts := t0, 0
	score := func(a, b int) {
		exec(t, s, "UPDATE matches SET has_result = 1, published = 1, score_a = ?, score_b = ? WHERE id = 20", a, b)
	}
	// want is part of the one new post, "" if there must be none.
	step := func(what, want string) {
		t.Helper()
		if want != "" {
			posts++
		}
		for range 2 {
			now = now.Add(time.Minute)
			run(t, n, now)
		}
		body, _ := h.last.Load().(string)
		if int(h.calls.Load()) != posts || !strings.Contains(body, want) {
			t.Fatalf("%s: %d posts, want %d; last %s", what, h.calls.Load(), posts, body)
		}
	}

	score(4, 2)
	step("first result", "**Ergebnisse**")
	score(4, 2)
	step("saved unchanged", "")
	score(2, 4)
	step("changed", "Soot Crows **2:4** Bramble Badgers · vorher 4:2 · https://liga.example/match/20")
	if body := h.last.Load().(string); !strings.Contains(body, "**Korrigierte Ergebnisse**") {
		t.Fatalf("not marked as a correction: %s", body)
	}
	score(4, 2)
	step("changed back", "**4:2** Bramble Badgers · vorher 2:4")

	exec(t, s, "UPDATE matches SET published = 0 WHERE id = 20")
	step("withdrawn", "")
	exec(t, s, "UPDATE matches SET published = 1 WHERE id = 20")
	step("published again", "")
	exec(t, s, "UPDATE teams SET name = 'Coal Crows' WHERE id = 1")
	step("team renamed", "")

	now = now.AddDate(0, 0, 20)
	exec(t, s, "UPDATE matches SET scheduled_at = ? WHERE id = 20", t0.Format(time.RFC3339))
	if _, err := s.PruneNotifications(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	score(3, 3)
	step("changed weeks after the match", "**3:3** Bramble Badgers · vorher 4:2")
	if left := notifiedKinds(t, s); left["discord.score"] != 1 {
		t.Fatalf("records left: %v, want one score per match", left)
	}
}

func TestNotifyDiscordRetriesACorrection(t *testing.T) {
	s, _ := league(t)
	exec(t, s, `INSERT INTO matches (id, season_id, stage, matchday_id, team_a, team_b) VALUES (21, 1, 'regular', 1, 2, 1)`)
	good, h := testDiscord(t, status(http.StatusNoContent, ""))
	bad, _ := testDiscord(t, status(http.StatusInternalServerError, ""), status(http.StatusInternalServerError, ""))
	n := &Notifier{Store: s, Mail: &fakeMail{}, Discord: good}
	run(t, n, t0)
	exec(t, s, "UPDATE matches SET has_result = 1, published = 1, score_a = 4, score_b = 2 WHERE id = 20")
	run(t, n, t0.Add(time.Minute))
	exec(t, s, "UPDATE matches SET score_a = 1 WHERE id = 20")
	n.Discord = bad
	if _, err := n.Run(context.Background(), t0.Add(2*time.Minute)); err == nil {
		t.Fatal("a failed correction isn't reported")
	}
	n.Discord = good
	run(t, n, t0.Add(3*time.Minute))
	run(t, n, t0.Add(4*time.Minute))
	if body := h.last.Load().(string); h.calls.Load() != 2 || !strings.Contains(body, "**1:2** Bramble Badgers · vorher 4:2") {
		t.Fatalf("%d posts, last %s", h.calls.Load(), body)
	}
}

func TestNotifyDiscordCorrectsOnlyWhatItPosted(t *testing.T) {
	s, _ := league(t)
	d, h := testDiscord(t, status(http.StatusNoContent, ""))
	n := &Notifier{Store: s, Mail: &fakeMail{}, Discord: d}
	exec(t, s, `INSERT INTO matches (id, season_id, stage, matchday_id, team_a, team_b) VALUES (21, 1, 'regular', 1, 2, 1), (22, 1, 'regular', 1, 2, 1);
		UPDATE matches SET has_result = 1, published = 1, score_a = 4, score_b = 2 WHERE id = 20`)
	run(t, n, t0)
	exec(t, s, "UPDATE matches SET score_a = 3 WHERE id = 20")
	run(t, n, t0.Add(time.Minute))
	if h.calls.Load() != 0 {
		t.Fatalf("corrected a result Discord never showed: %v", h.last.Load())
	}

	// Posted before scores were recorded: the next run notes the score, later changes are corrections.
	exec(t, s, `UPDATE matches SET has_result = 1, published = 1, score_a = 4, score_b = 2 WHERE id = 21;
		INSERT INTO notifications_sent (key, channel, status, created_at, updated_at) VALUES ('discord.result:21', 'discord', 'sent', ?1, ?1)`, t0.Format(time.RFC3339))
	run(t, n, t0.Add(2*time.Minute))
	if h.calls.Load() != 0 {
		t.Fatalf("posted an old result again: %v", h.last.Load())
	}
	exec(t, s, "UPDATE matches SET score_a = 5 WHERE id = 21")
	run(t, n, t0.Add(3*time.Minute))
	if h.calls.Load() != 1 || !strings.Contains(h.last.Load().(string), "**5:2** Soot Crows · vorher 4:2") {
		t.Fatalf("%d posts, last %v", h.calls.Load(), h.last.Load())
	}
}

func TestNotifyDiscordCorrectsADuel(t *testing.T) {
	s, _ := league(t)
	d, h := testDiscord(t, status(http.StatusNoContent, ""))
	n := &Notifier{Store: s, Mail: &fakeMail{}, Discord: d}
	exec(t, s, `INSERT INTO matches (id, season_id, stage, matchday_id, team_a, team_b) VALUES (21, 1, 'regular', 1, 2, 1)`)
	run(t, n, t0)
	const correction, plain = "**Korrigierte Ergebnisse**", "**Ergebnisse**"
	posts := 0
	for i, c := range []struct{ values, heading, line string }{
		{`3, 1, 0, 6, 3, NULL, 'a', 'tables', NULL`, plain, "**3:1** Bramble Badgers ·"},
		// The games behind a duel won on tables aren't in the post.
		{`3, 1, 0, 6, 2, NULL, 'a', 'tables', NULL`, "", ""},
		{`2, 2, 0, 4, 4, NULL, NULL, 'pending_ruling', NULL`, correction, "**2:2** Bramble Badgers (Entscheidung der Ligaleitung steht aus) · vorher 3:1"},
		{`2, 2, 0, 4, 4, NULL, 'a', 'ruling', 'Los'`, plain, "Ligaleitung entscheidet für Soot Crows"},
		{`2, 2, 0, 4, 4, NULL, 'b', 'ruling', 'Los'`, correction, "**2:2** Bramble Badgers (Ligaleitung entscheidet für Bramble Badgers) ·"},
	} {
		publishDuel(t, s, i+1, c.values)
		run(t, n, t0.Add(time.Duration(i+1)*time.Minute))
		if c.heading != "" {
			posts++
		}
		if body, _ := h.last.Load().(string); int(h.calls.Load()) != posts || !strings.Contains(body, c.heading) || !strings.Contains(body, c.line) {
			t.Errorf("step %d: %d posts, want %d; last %s", i+1, h.calls.Load(), posts, body)
		}
	}
}

// Each step publishes a duel result, with the webhook on, off or failing.
func TestNotifyDiscordKnowsWhatItShowed(t *testing.T) {
	const correction, plain = "**Korrigierte Ergebnisse**", "**Ergebnisse**"
	const tables, turned, level, pending, ruled, ruledB = `3, 1, 0, 6, 3, NULL, 'a', 'tables', NULL`, `1, 3, 0, 3, 6, NULL, 'b', 'tables', NULL`,
		`2, 2, 0, 4, 5, NULL, 'b', 'games', NULL`, `2, 2, 0, 4, 4, NULL, NULL, 'pending_ruling', NULL`,
		`2, 2, 0, 4, 4, NULL, 'a', 'ruling', 'Los'`, `2, 2, 0, 4, 4, NULL, 'b', 'ruling', 'Los'`
	type step struct{ webhook, values, heading, line string }
	for name, steps := range map[string][]step{
		"first post failed for good": {{"failing", tables, "", ""}, {"on", turned, plain, "**1:3**"}, {"on", level, correction, "(4:5 nach Spielen) · vorher 1:3"}},
		"changed back after a change without the webhook": {{"on", tables, plain, "**3:1**"}, {"off", turned, "", ""}, {"on", turned, "", ""}, {"on", tables, "", ""},
			{"off", turned, "", ""}, {"on", level, correction, "· vorher 3:1"}},
		"wrong table behind a level duel":              {{"on", pending, plain, "steht aus"}, {"on", tables, correction, "**3:1** Bramble Badgers · vorher 2:2"}},
		"level duel decided by games":                  {{"on", pending, plain, "steht aus"}, {"on", level, correction, "(4:5 nach Spielen) ·"}},
		"never shown, then level":                      {{"off", tables, "", ""}, {"on", pending, "", ""}, {"on", ruled, "", ""}},
		"changed back, then changed again":             {{"on", tables, plain, "**3:1**"}, {"off", turned, "", ""}, {"on", tables, "", ""}, {"on", turned, correction, "**1:3** Bramble Badgers · vorher 3:1"}},
		"failed, changed back, then again":             {{"on", tables, plain, "**3:1**"}, {"failing", turned, "", ""}, {"on", tables, "", ""}, {"on", turned, correction, "**1:3** Bramble Badgers · vorher 3:1"}},
		"never shown, wrong table":                     {{"off", pending, "", ""}, {"on", tables, "", ""}},
		"ruling on a level duel never shown":           {{"off", pending, "", ""}, {"on", ruled, plain, "entscheidet für Soot Crows"}},
		"ruling changed after one without the webhook": {{"on", pending, plain, "steht aus"}, {"off", ruled, "", ""}, {"on", ruledB, plain, "entscheidet für Bramble Badgers"}},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := league(t)
			on, h := testDiscord(t, status(http.StatusNoContent, ""))
			failing, _ := testDiscord(t, status(http.StatusInternalServerError, ""), status(http.StatusInternalServerError, ""), status(http.StatusInternalServerError, ""))
			n := &Notifier{Store: s, Mail: &fakeMail{}, Discord: on}
			exec(t, s, `INSERT INTO matches (id, season_id, stage, matchday_id, team_a, team_b) VALUES (21, 1, 'regular', 1, 2, 1)`)
			run(t, n, t0)
			posts, now := 0, t0
			for i, c := range steps {
				n.Discord = map[string]Webhooks{"on": on, "failing": failing}[c.webhook]
				publishDuel(t, s, i+1, c.values)
				for range MaxAttempts {
					now = now.Add(time.Minute)
					if _, err := n.Run(context.Background(), now); (err != nil) != (c.webhook == "failing") {
						t.Fatal(err)
					}
				}
				if c.heading != "" {
					posts++
				}
				if body, _ := h.last.Load().(string); int(h.calls.Load()) != posts || !strings.Contains(body, c.heading) || !strings.Contains(body, c.line) {
					t.Fatalf("step %d: %d posts, want %d; last %s", i+1, h.calls.Load(), posts, body)
				}
			}
		})
	}
}

func TestGroupedPostsFitIntoAMessage(t *testing.T) {
	var msgs []message
	for i := range 30 {
		msgs = append(msgs, message{keys: []string{strconv.Itoa(i)}, group: "corrections", body: strings.Repeat("ä", 190)})
	}
	keys := 0
	for _, m := range grouped(msgs) {
		keys += len(m.keys)
		if n := utf8.RuneCountInString(m.body); n > discordMax || strings.Count(m.body, "\n") != len(m.keys) {
			t.Errorf("%d characters for %d results", n, len(m.keys))
		}
	}
	if keys != len(msgs) {
		t.Errorf("%d of %d results posted", keys, len(msgs))
	}
}

func TestNotifyRetriesFailedMails(t *testing.T) {
	s, _ := league(t)
	m := &fakeMail{}
	n := &Notifier{Store: s, Mail: m, PublicURL: "https://liga.example"}
	run(t, n, t0)
	exec(t, s, `INSERT INTO surveys (id, season_id, title, opens_at, closes_at, created_at) VALUES (1, 1, 'Spieltermine', ?, NULL, ?);
		INSERT INTO survey_responses (survey_id, team_id, answers, submitted_at) VALUES (1, 1, '{}', ?)`,
		t0.Format(time.RFC3339), t0.Format(time.RFC3339), t0.Format(time.RFC3339))
	m.fail = errors.New("smtp down")
	for i := range MaxAttempts {
		if _, err := n.Run(context.Background(), t0.Add(time.Duration(i+1)*time.Minute)); err == nil {
			t.Fatal("a failed mail isn't reported")
		}
	}
	m.fail = nil
	run(t, n, t0.Add(10*time.Minute))
	if len(m.take()) != 0 {
		t.Fatal("tried more than MaxAttempts times")
	}
}

func TestNotifySurveys(t *testing.T) {
	s, _ := league(t)
	m := &fakeMail{}
	n := &Notifier{Store: s, Mail: m, PublicURL: "https://liga.example"}
	run(t, n, t0)
	closes := t0.Add(5 * 24 * time.Hour)
	exec(t, s, `INSERT INTO surveys (id, season_id, title, opens_at, closes_at, created_at) VALUES (1, 1, 'Spieltermine', ?, ?, ?);
		INSERT INTO survey_responses (survey_id, team_id, answers, submitted_at) VALUES (1, 1, '{}', ?)`,
		t0.Add(time.Minute).Format(time.RFC3339), closes.Format(time.RFC3339), t0.Format(time.RFC3339), t0.Format(time.RFC3339))
	run(t, n, t0.Add(2*time.Minute))
	sent := m.take()
	if got := recipients(sent); !slices.Equal(got, []string{"b@example.org"}) || sent[0].subject != "Inkwell: neue Umfrage" ||
		!strings.Contains(sent[0].body, "„Spieltermine“") || !strings.Contains(sent[0].body, "/manager/umfragen?team=bears") {
		t.Fatalf("survey mailed to %v: %+v", got, sent)
	}
	run(t, n, closes.Add(-3*24*time.Hour))
	if len(m.take()) != 0 {
		t.Fatal("reminded too early")
	}
	run(t, n, closes.Add(-47*time.Hour))
	sent = m.take()
	if got := recipients(sent); !slices.Equal(got, []string{"b@example.org"}) || sent[0].subject != "Inkwell: Umfrage endet bald" {
		t.Fatalf("reminder mailed to %v: %+v", got, sent)
	}
	run(t, n, closes.Add(-time.Hour))
	if len(m.take()) != 0 {
		t.Fatal("reminded twice")
	}
}

func TestNotifyStreamsOfTheDay(t *testing.T) {
	s, _ := league(t)
	d, h := testDiscord(t, status(http.StatusNoContent, ""))
	n := &Notifier{Store: s, Mail: &fakeMail{}, Discord: d, PublicURL: "https://liga.example"}
	run(t, n, t0)
	exec(t, s, `UPDATE matches SET scheduled_at = '2026-12-03T18:00:00Z' WHERE id = 20;
		INSERT INTO streamers (id, slug, name, public, created_at) VALUES (1, 'sina', 'Sina', 1, '2026-11-01T00:00:00Z');
		INSERT INTO streams (match_id, streamer_id, channel, claimed_at) VALUES (20, 1, 'own', '2026-11-01T00:00:00Z')`)
	run(t, n, time.Date(2026, 12, 3, 7, 59, 0, 0, time.UTC))
	if h.calls.Load() != 0 {
		t.Fatal("posted before nine")
	}
	run(t, n, time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC))
	run(t, n, time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC))
	if h.calls.Load() != 1 || !strings.Contains(h.last.Load().(string), "19:00 Uhr · Soot Crows vs Bramble Badgers · mit Sina") {
		t.Fatalf("%d posts, last %v", h.calls.Load(), h.last.Load())
	}
}

func TestNotifyStreamsLeavesOutAHiddenStreamer(t *testing.T) {
	s, _ := league(t)
	d, h := testDiscord(t, status(http.StatusNoContent, ""))
	n := &Notifier{Store: s, Mail: &fakeMail{}, Discord: d, PublicURL: "https://liga.example"}
	run(t, n, t0)
	exec(t, s, `UPDATE matches SET scheduled_at = '2026-12-03T18:00:00Z' WHERE id = 20;
		INSERT INTO streamers (id, slug, name, public, created_at) VALUES (1, 'sina', 'Sina', 0, '2026-11-01T00:00:00Z');
		INSERT INTO streams (match_id, streamer_id, co_streamer, channel, claimed_at) VALUES (20, 1, 'Kim', 'own', '2026-11-01T00:00:00Z')`)
	run(t, n, time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC))
	post, _ := h.last.Load().(string)
	if !strings.Contains(post, "Soot Crows vs Bramble Badgers") || strings.Contains(post, "Sina") || strings.Contains(post, "Kim") {
		t.Fatalf("post = %q", post)
	}
}

// purposeHooks sends each purpose to its own webhook, and skips streams.
type purposeHooks map[string]*Discord

func (p purposeHooks) Webhook(_ context.Context, purpose string) *Discord { return p[purpose] }

func TestNotifyPicksTheWebhookPerPurpose(t *testing.T) {
	s, _ := league(t)
	results, rh := testDiscord(t, status(http.StatusNoContent, ""))
	n := &Notifier{Store: s, Mail: &fakeMail{}, Discord: purposeHooks{"results": results}, PublicURL: "https://liga.example"}
	run(t, n, t0)
	exec(t, s, `UPDATE matches SET scheduled_at = '2026-12-03T18:00:00Z' WHERE id = 20;
		INSERT INTO streamers (id, slug, name, public, created_at) VALUES (1, 'sina', 'Sina', 1, '2026-11-01T00:00:00Z');
		INSERT INTO streams (match_id, streamer_id, channel, claimed_at) VALUES (20, 1, 'own', '2026-11-01T00:00:00Z')`)
	if detail := run(t, n, time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)); detail != "Gesendet: 0, übersprungen: 1, fehlgeschlagen: 0" {
		t.Fatalf("run: %s, want the streams post skipped", detail)
	}
	exec(t, s, "UPDATE matches SET has_result = 1, published = 1, score_a = 4, score_b = 2 WHERE id = 20")
	run(t, n, time.Date(2026, 12, 3, 21, 0, 0, 0, time.UTC))
	// The result and the complete matchday both go to the results hook.
	if rh.calls.Load() != 2 {
		t.Fatalf("%d results posts, last %v", rh.calls.Load(), rh.last.Load())
	}
}

func TestNotifyJudgeCalls(t *testing.T) {
	s, _ := league(t)
	judges, h := testDiscord(t, status(http.StatusNoContent, ""))
	others, oh := testDiscord(t, status(http.StatusNoContent, ""))
	hooks := purposeHooks{"results": others, "news": others, "streams": others}
	n := &Notifier{Store: s, Mail: &fakeMail{}, Discord: hooks, PublicURL: "https://liga.example"}
	run(t, n, t0)
	exec(t, s, "UPDATE matches SET competition_format = 'dach2027' WHERE id = 20")
	event := func(seq int, kind, team, payload string, at time.Time) {
		t.Helper()
		exec(t, s, "INSERT INTO room_events (match_id, seq, type, team_id, payload, created_at) VALUES (20, ?, ?, nullif(?, ''), ?, ?)",
			seq, kind, team, payload, at.Format(time.RFC3339))
	}
	event(1, "escalate", "1", `{"table":3,"note":"Geheime Notiz"}`, t0.Add(time.Minute))
	event(2, "escalate", "2", `{"note":"Schon in Arbeit"}`, t0.Add(time.Minute))
	event(3, "escalation_taken", "", `{"escalation":2}`, t0.Add(time.Minute))
	event(4, "escalate", "2", `{"note":"Schon geklärt"}`, t0.Add(time.Minute))
	event(5, "escalation_closed", "", `{"escalation":4}`, t0.Add(time.Minute))

	// Without a webhook of its own a call goes nowhere, and isn't lost.
	run(t, n, t0.Add(2*time.Minute))
	if h.calls.Load() != 0 || oh.calls.Load() != 0 {
		t.Fatal("posted without a judges webhook")
	}
	event(6, "escalate", "2", `{"table":5,"note":"Kamera"}`, t0.Add(3*time.Minute))
	hooks["judges"] = judges
	run(t, n, t0.Add(4*time.Minute))
	run(t, n, t0.Add(6*time.Minute))
	last, _ := h.last.Load().(string)
	if h.calls.Load() != 1 || oh.calls.Load() != 0 || !strings.Contains(last, "**Judge gerufen:** Soot Crows – Bramble Badgers, Kapitäns-Bo1") ||
		!strings.Contains(last, "Gerufen von Bramble Badgers") || !strings.Contains(last, "https://liga.example/match/20") {
		t.Fatalf("%d posts to the judges, %d elsewhere, last %q", h.calls.Load(), oh.calls.Load(), last)
	}
	if strings.Contains(last, "Kamera") {
		t.Errorf("the team's note went to Discord: %q", last)
	}
}

func TestNotifyDACHProposalSaysItLapses(t *testing.T) {
	s, _ := league(t)
	m := &fakeMail{}
	n := &Notifier{Store: s, Mail: m, PublicURL: "https://liga.example"}
	run(t, n, t0)
	exec(t, s, `UPDATE matches SET competition_format = 'dach2027' WHERE id = 20;
		INSERT INTO schedule_proposals (match_id, team_id, starts_at, respond_by, created_at) VALUES (20, 1, '2026-12-03T18:00:00Z', '2026-11-24T23:00:00Z', ?)`,
		t0.Add(time.Minute).Format(time.RFC3339))
	run(t, n, t0.Add(2*time.Minute))
	sent := m.take()
	if len(sent) != 1 || !strings.Contains(sent[0].body, "verfällt er; ohne Einigung legt die Ligaleitung den Termin fest") ||
		!strings.Contains(sent[0].body, "vorläufige Regel") || strings.Contains(sent[0].body, "wird er verbindlich") {
		t.Fatalf("mails %+v", sent)
	}
}

// notifiedKinds counts the records by the first part of their key.
func notifiedKinds(t *testing.T, s *store.Store) map[string]int {
	t.Helper()
	out := map[string]int{}
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		rows, err := tx.Query("SELECT substr(key, 1, instr(key, ':') - 1), count(*) FROM notifications_sent GROUP BY 1")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var kind string
			var n int
			if err := rows.Scan(&kind, &n); err != nil {
				return err
			}
			out[kind] = n
		}
		return rows.Err()
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestNothingGoesOutTwiceAfterPruning(t *testing.T) {
	s, _ := league(t)
	ctx := context.Background()
	d, h := testDiscord(t, status(http.StatusNoContent, ""))
	m := &fakeMail{}
	n := &Notifier{Store: s, Mail: m, Discord: d, PublicURL: "https://liga.example"}
	run(t, n, t0)

	// Everything there is to announce, the result of a match without a date
	// included: it counts as recent for good.
	at := func(d time.Duration) string { return t0.Add(d).Format(time.RFC3339) }
	exec(t, s, `
		INSERT INTO schedule_proposals (match_id, team_id, starts_at, respond_by, created_at, status, decided_at) VALUES
			(20, 1, '2026-12-03T18:00:00Z', '2026-11-24T23:00:00Z', ?1, 'declined', ?2);
		INSERT INTO surveys (id, season_id, title, opens_at, closes_at, created_at) VALUES (1, 1, 'Spieltermine', ?1, ?3, ?1);
		INSERT INTO news (id, slug, title, body, published_at) VALUES (1, 'start', 'Los geht es', 'Text', ?1);
		INSERT INTO matches (id, season_id, stage, matchday_id, team_a, team_b, scheduled_at) VALUES (21, 1, 'regular', 1, 2, 1, '2026-11-12T18:00:00Z');
		INSERT INTO streamers (id, slug, name, public, created_at) VALUES (1, 'sina', 'Sina', 1, ?1);
		INSERT INTO streams (match_id, streamer_id, channel, claimed_at) VALUES (21, 1, 'own', ?1);
		UPDATE matches SET has_result = 1, published = 1, score_a = 4, score_b = 2 WHERE id = 20`,
		at(time.Minute), at(2*time.Minute), at(5*24*time.Hour))
	for _, key := range []string{"proposal.accepted:7:account:1", "proposal.default:7:account:1", "discord.ruling:21", "discord.call:21:3", "twitch.title:21", "later.kind:1"} {
		if err := s.RecordNotification(ctx, key, "discord", store.NotificationSent, nil, t0); err != nil {
			t.Fatal(err)
		}
	}

	mails, posts := map[string]int{}, 0
	step := func(now time.Time) {
		t.Helper()
		if _, err := s.PruneNotifications(ctx, now); err != nil {
			t.Fatal(err)
		}
		run(t, n, now)
		for _, sent := range m.take() {
			mails[sent.to+": "+sent.subject]++
		}
		posts = int(h.calls.Load())
	}
	for hour := 1; hour <= 30*24; hour += 5 {
		if hour == 5*24+1 {
			exec(t, s, "UPDATE matches SET has_result = 1, published = 1, score_a = 3, score_b = 3 WHERE id = 21")
		}
		// Switched off for a while with its results fresh.
		exec(t, s, "UPDATE seasons SET is_current = ?", hour != 10*24+11)
		step(t0.Add(time.Duration(hour) * time.Hour))
	}
	// News, two results, the complete matchday and the streams of one day.
	if posts != 5 {
		t.Errorf("%d posts, want 5", posts)
	}
	want := map[string]int{
		"b@example.org: Inkwell: neuer Terminvorschlag": 1, "a@example.org: Inkwell: Terminvorschlag abgelehnt": 1,
	}
	for _, to := range []string{"a@example.org", "b@example.org"} {
		for _, subject := range []string{"neue Umfrage", "Umfrage endet bald"} {
			want[to+": Inkwell: "+subject] = 1
		}
	}
	if !maps.Equal(mails, want) {
		t.Errorf("mails %v, want %v", mails, want)
	}
	if left := notifiedKinds(t, s); !maps.Equal(left, map[string]int{
		"survey.reminder": 2, "discord.news": 1, "discord.result": 2, "discord.score": 2, "discord.recap": 1,
		"discord.ruling": 1, "twitch.title": 1, "later.kind": 1,
	}) {
		t.Errorf("records left: %v", left)
	}

	// Edits that make an old event look new again.
	later := t0.AddDate(0, 0, 40)
	exec(t, s, `UPDATE surveys SET closes_at = ?1; UPDATE news SET published_at = ?2; UPDATE seasons SET is_current = 0`,
		later.Add(30*time.Hour).Format(time.RFC3339), later.Format(time.RFC3339))
	step(later.Add(time.Hour))
	exec(t, s, "UPDATE seasons SET is_current = 1")
	step(later.Add(2 * time.Hour))
	if got := int(h.calls.Load()); got != 5 || !maps.Equal(mails, want) {
		t.Errorf("after the edits: %d posts, mails %v", got, mails)
	}

	exec(t, s, `UPDATE seasons SET is_current = 0; UPDATE matches SET scheduled_at = '2026-11-11T18:00:00Z' WHERE id = 20;
		DELETE FROM surveys; DELETE FROM news`)
	step(later.Add(3 * time.Hour))
	if left := notifiedKinds(t, s); !maps.Equal(left, map[string]int{"later.kind": 1}) {
		t.Errorf("records left of a former season: %v", left)
	}
}
