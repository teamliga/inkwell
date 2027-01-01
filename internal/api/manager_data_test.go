package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestManagerExport(t *testing.T) {
	a, s, manager := managerLeague(t)
	_, otherSession := loggedIn(t, s, "stranger@example.org", "manager")
	wantStatus(t, get(t, a, "/api/manager/team/crows/export"), http.StatusUnauthorized, "unauthorized")
	wantStatus(t, get(t, a, "/api/manager/team/crows/export", cookieOf(otherSession)...), http.StatusNotFound, "not_found")
	co, _ := loggedIn(t, s, "co@example.org", "manager")
	if _, _, err := s.AddManager(context.Background(), 1, co.Email, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	exec(t, s, `INSERT INTO warning_categories (id, name, penalty) VALUES (901, 'Zu spät am Tisch', 'warning');
		INSERT INTO warnings (season_id, team_id, category_id, note) VALUES (1, 1, 901, 'intern: zweite Verwarnung folgt');
		UPDATE players SET discord = 'ann#1' WHERE id = 1;
		INSERT INTO players (id, slug, name) VALUES (9, 'zed', 'Zed Elsewhere');
		INSERT INTO rosters (season_id, player_id, team_id, role) VALUES (1, 9, 2, 'player');`)

	rec := get(t, a, "/api/manager/team/crows/export", manager...)
	wantStatus(t, rec, http.StatusOK, "")
	if cd := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, `attachment; filename="inkwell-datenauskunft-crows-`) {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	got := decode[struct {
		ExportedAt string                      `json:"exportedAt"`
		Data       map[string][]map[string]any `json:"data"`
	}](t, rec.Body.Bytes())
	if acc := got.Data["account"]; len(acc) != 1 || acc[0]["email"] != "m@example.org" || acc[0]["roles"] != "manager" {
		t.Fatalf("account = %v", got.Data["account"])
	}
	if len(got.Data["roster"]) != 2 || len(got.Data["team"]) != 1 || len(got.Data["sessions"]) != 1 {
		t.Fatalf("export = %s", rec.Body)
	}
	body := rec.Body.String()
	// The judge's note on a warning and a co-manager's address aren't the caller's to get.
	if len(got.Data["warnings"]) != 1 || len(got.Data["managers"]) != 2 {
		t.Fatalf("warnings = %v, managers = %v", got.Data["warnings"], got.Data["managers"])
	}
	for _, want := range []string{"ann#1", `"activity"`, "Name co@example.org", "Zu spät am Tisch"} {
		if !strings.Contains(body, want) {
			t.Errorf("export lacks %s", want)
		}
	}
	// Nothing of another team or account, and no secrets.
	for _, hidden := range []string{"Zed Elsewhere", "stranger@example.org", "password_hash", "token_hash", `"hash"`, `"co@example.org"`, "intern: zweite"} {
		if strings.Contains(body, hidden) {
			t.Errorf("export holds %s", hidden)
		}
	}
	if hasAudit(t, s, "team.data_export") == nil {
		t.Fatal("the export isn't audited")
	}
}

// The dashboard's matches name the judge, the streamer and where to watch.
func TestManagerDashboardCrew(t *testing.T) {
	a, s, manager := managerLeague(t)
	judge, _ := loggedIn(t, s, "judge@example.org", "judge")
	exec(t, s, `
		INSERT INTO streamers (id, slug, name, public, twitch, created_at) VALUES (1, 'lumi', 'Lumi', 1, 'https://www.twitch.tv/lumi', '2026-09-01T00:00:00Z'),
			(2, 'shy', 'Shy Streamer', 0, 'https://www.twitch.tv/shy', '2026-09-01T00:00:00Z');
		INSERT INTO streams (match_id, streamer_id, channel, claimed_at) VALUES (10, 1, 'own', '2026-09-01T00:00:00Z'),
			(11, 2, 'own', '2026-09-01T00:00:00Z');
		UPDATE matches SET vod_url = 'https://www.twitch.tv/videos/1', judge_id = (SELECT id FROM accounts WHERE email = '`+judge.Email+`') WHERE id = 10;`)
	rec := get(t, a, "/api/manager/team/crows", manager...)
	wantStatus(t, rec, http.StatusOK, "")
	got := decode[struct {
		Matches []struct {
			ID        int64   `json:"id"`
			Judge     *string `json:"judge"`
			Streamer  *string `json:"streamer"`
			StreamURL *string `json:"streamUrl"`
			VodURL    *string `json:"vodUrl"`
		} `json:"matches"`
	}](t, rec.Body.Bytes())
	// A streamer without a public profile is neither named nor linked.
	if strings.Contains(rec.Body.String(), "Shy") || strings.Contains(rec.Body.String(), "twitch.tv/shy") {
		t.Fatalf("non-public streamer shown: %s", rec.Body)
	}
	for _, m := range got.Matches {
		switch {
		case m.ID == 10 && (m.Judge == nil || *m.Judge != "Name judge@example.org" || m.Streamer == nil || *m.Streamer != "Lumi" ||
			m.StreamURL == nil || *m.StreamURL != "https://www.twitch.tv/lumi" || m.VodURL == nil):
			t.Fatalf("match 10 = %s", rec.Body)
		case m.ID != 10 && (m.Judge != nil || m.Streamer != nil):
			t.Fatalf("match %d has a crew: %s", m.ID, rec.Body)
		}
	}
}
