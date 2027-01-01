package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

const season3 = `{"name":"Saison 3","startsOn":"2026-02-01","playoffDivisions":2,"directMoves":2,
	"startElo":1200,"kFactor":32,"eloIncludesPlayoffs":true}`

func TestAdminSeasonsOnlyForAdmins(t *testing.T) {
	a, s := newTestAPI(t)
	_, judge := loggedIn(t, s, "judge@example.org", "judge")
	wantStatus(t, get(t, a, "/api/admin/seasons"), http.StatusUnauthorized, "unauthorized")
	wantStatus(t, get(t, a, "/api/admin/seasons", "Cookie", cookie+"="+judge), http.StatusForbidden, "forbidden")
	wantStatus(t, post(t, a, "/api/admin/seasons", season3, "Cookie", cookie+"="+judge), http.StatusForbidden, "forbidden")
}

func TestAdminSeasonsCreateEditCurrentDelete(t *testing.T) {
	a, s := newTestAPI(t)
	_, session := loggedIn(t, s, "admin@example.org", "admin")
	c := []string{"Cookie", cookie + "=" + session}

	rec := post(t, a, "/api/admin/seasons", strings.Replace(season3, `"name"`, `"current":true,"name"`, 1), c...)
	wantStatus(t, rec, http.StatusOK, "")
	s3 := decode[adminSeasonJSON](t, rec.Body.Bytes())
	if !s3.Current || s3.StartsOn != "2026-02-01" || s3.Imported {
		t.Fatalf("created = %+v", s3)
	}

	// The public pages follow the current season.
	publicSeason := func() string { return fmt.Sprint(getJSON[map[string]any](t, a, "/api/public/elo")["season"]) }
	if got := publicSeason(); got != fmt.Sprint(s3.ID) {
		t.Fatalf("public elo season = %v", got)
	}

	// A second season with the same name (any case) is refused; another is fine.
	wantStatus(t, post(t, a, "/api/admin/seasons", strings.Replace(season3, "Saison 3", " saison 3 ", 1), c...), http.StatusConflict, "conflict")
	s4body := strings.NewReplacer("Saison 3", "Saison 4", "2026-02-01", "2026-09-01").Replace(season3)
	rec = post(t, a, "/api/admin/seasons", s4body, c...)
	wantStatus(t, rec, http.StatusOK, "")
	s4 := decode[adminSeasonJSON](t, rec.Body.Bytes())
	if s4.Current {
		t.Fatalf("second season = %+v", s4)
	}

	// Edit: K and the moves change, and the audit entry keeps only what changed.
	edit := strings.NewReplacer(`"kFactor":32`, `"kFactor":24`, `"directMoves":2`, `"directMoves":1`).Replace(season3)
	rec = post(t, a, fmt.Sprintf("/api/admin/seasons/%d", s3.ID), edit, c...)
	wantStatus(t, rec, http.StatusOK, "")
	if got := decode[adminSeasonJSON](t, rec.Body.Bytes()); got.KFactor != 24 || got.DirectMoves != 1 || !got.Current {
		t.Fatalf("edited = %+v", got)
	}
	audit := decode[auditResponse](t, get(t, a, "/api/admin/audit?logins=0", c...).Body.Bytes())
	if e := audit.Entries[0]; e.Action != "season.update" || *e.Target != "Saison 3" ||
		string(e.Detail) != `{"from":{"directMoves":2,"kFactor":32},"to":{"directMoves":1,"kFactor":24}}` {
		t.Fatalf("audit = %s %s", e.Action, e.Detail)
	}
	wantStatus(t, post(t, a, fmt.Sprintf("/api/admin/seasons/%d", s4.ID), season3, c...), http.StatusConflict, "conflict")
	wantStatus(t, post(t, a, "/api/admin/seasons/999", season3, c...), http.StatusNotFound, "not_found")

	// Making Saison 4 current moves the mark.
	rec = post(t, a, fmt.Sprintf("/api/admin/seasons/%d/current", s4.ID), `{}`, c...)
	wantStatus(t, rec, http.StatusOK, "")
	list := decode[adminSeasonsResponse](t, get(t, a, "/api/admin/seasons", c...).Body.Bytes())
	if len(list.Seasons) != 2 || list.Seasons[0].Name != "Saison 4" || !list.Seasons[0].Current || list.Seasons[1].Current {
		t.Fatalf("seasons = %+v", list.Seasons)
	}
	if got := publicSeason(); got != fmt.Sprint(s4.ID) {
		t.Fatalf("public elo season after the switch = %v", got)
	}
	audit = decode[auditResponse](t, get(t, a, "/api/admin/audit?logins=0", c...).Body.Bytes())
	if e := audit.Entries[0]; e.Action != "season.current" || string(e.Detail) != `{"was":"Saison 3"}` {
		t.Fatalf("audit = %s %s", e.Action, e.Detail)
	}

	// A season with a team stays; an empty one goes.
	exec(t, s, fmt.Sprintf(`INSERT INTO teams (id, slug, name) VALUES (1, 'a', 'A');
		INSERT INTO season_teams (season_id, team_id, division) VALUES (%d, 1, 1)`, s3.ID))
	wantStatus(t, post(t, a, fmt.Sprintf("/api/admin/seasons/%d/delete", s3.ID), `{}`, c...), http.StatusConflict, "conflict")
	rec = post(t, a, fmt.Sprintf("/api/admin/seasons/%d/delete", s4.ID), `{}`, c...)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body)
	}
	list = decode[adminSeasonsResponse](t, get(t, a, "/api/admin/seasons", c...).Body.Bytes())
	if len(list.Seasons) != 1 || list.Seasons[0].Counts.Teams != 1 {
		t.Fatalf("seasons after delete = %+v", list.Seasons)
	}
}

// A season can limit how many matches managers put on one day; left out, it doesn't.
func TestAdminSeasonMatchesPerDay(t *testing.T) {
	a, s := newTestAPI(t)
	_, session := loggedIn(t, s, "admin@example.org", "admin")
	c := []string{"Cookie", cookie + "=" + session}
	rec := post(t, a, "/api/admin/seasons", season3, c...)
	wantStatus(t, rec, http.StatusOK, "")
	created := decode[adminSeasonJSON](t, rec.Body.Bytes())
	if created.MatchesPerDay != 0 {
		t.Fatalf("matchesPerDay = %d without the field", created.MatchesPerDay)
	}
	path := fmt.Sprintf("/api/admin/seasons/%d", created.ID)
	with := func(n string) string { return strings.Replace(season3, `"name"`, `"matchesPerDay":`+n+`,"name"`, 1) }
	rec = post(t, a, path, with("2"), c...)
	wantStatus(t, rec, http.StatusOK, "")
	if got := decode[adminSeasonJSON](t, rec.Body.Bytes()); got.MatchesPerDay != 2 {
		t.Fatalf("matchesPerDay = %d, want 2", got.MatchesPerDay)
	}
	// An update without the field keeps the limit.
	rec = post(t, a, path, strings.Replace(season3, `"kFactor":32`, `"kFactor":24`, 1), c...)
	wantStatus(t, rec, http.StatusOK, "")
	if got := decode[adminSeasonJSON](t, rec.Body.Bytes()); got.MatchesPerDay != 2 {
		t.Fatalf("matchesPerDay = %d after an update without it, want 2", got.MatchesPerDay)
	}
	for _, bad := range []string{"-1", "21"} {
		rec = post(t, a, path, with(bad), c...)
		wantStatus(t, rec, http.StatusBadRequest, "bad_request")
		if !strings.Contains(rec.Body.String(), `"field":"matchesPerDay"`) {
			t.Fatal(rec.Body)
		}
	}
}

func TestAdminSeasonValidation(t *testing.T) {
	a, s := newTestAPI(t)
	_, session := loggedIn(t, s, "admin@example.org", "admin")
	c := []string{"Cookie", cookie + "=" + session}
	for _, tc := range []struct{ from, to string }{
		{`"name":"Saison 3"`, `"name":"  "`},
		{`"name":"Saison 3"`, `"name":"` + strings.Repeat("x", 61) + `"`},
		{`"name":"Saison 3",`, ``},
		{`"2026-02-01"`, `"1.2.2026"`},
		{`"playoffDivisions":2`, `"playoffDivisions":-1`},
		{`"directMoves":2`, `"directMoves":3`},
		{`"startElo":1200`, `"startElo":0`},
		{`"kFactor":32`, `"kFactor":500`},
	} {
		body := strings.Replace(season3, tc.from, tc.to, 1)
		wantStatus(t, post(t, a, "/api/admin/seasons", body, c...), http.StatusBadRequest, "bad_request")
	}
	if list := decode[adminSeasonsResponse](t, get(t, a, "/api/admin/seasons", c...).Body.Bytes()); len(list.Seasons) != 0 {
		t.Fatalf("seasons = %+v", list.Seasons)
	}
}
