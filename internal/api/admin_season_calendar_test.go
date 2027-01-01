package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAdminSeasonCompetitionFormat(t *testing.T) {
	a, s := newTestAPI(t)
	exec(t, s, "INSERT INTO seasons (id, name, starts_on, is_current) VALUES (1, 'Saison 3', '2026-09-01', 1)")
	_, session := loggedIn(t, s, "admin@example.org", "admin")
	c := []string{"Cookie", cookie + "=" + session}

	list := decode[adminSeasonsResponse](t, get(t, a, "/api/admin/seasons", c...).Body.Bytes())
	if list.Seasons[0].CompetitionFormat != "legacy" {
		t.Fatalf("default %+v", list.Seasons[0])
	}
	body := `{"name":"Saison 4","startsOn":"2027-02-15","playoffDivisions":1,"directMoves":2,"startElo":1200,"kFactor":32,
		"eloIncludesPlayoffs":true,"competitionFormat":"dach2027"}`
	rec := post(t, a, "/api/admin/seasons", body, c...)
	wantStatus(t, rec, http.StatusOK, "")
	created := decode[adminSeasonJSON](t, rec.Body.Bytes())
	if created.CompetitionFormat != "dach2027" {
		t.Fatalf("created %+v", created)
	}
	wantStatus(t, post(t, a, "/api/admin/seasons", strings.Replace(body, "dach2027", "s9", 1), c...), http.StatusBadRequest, "bad_request")

	path := fmt.Sprintf("/api/admin/seasons/%d/competition", created.ID)
	wantStatus(t, post(t, a, path, `{"competitionFormat":""}`, c...), http.StatusBadRequest, "bad_request")
	rec = post(t, a, path, `{"competitionFormat":"legacy"}`, c...)
	wantStatus(t, rec, http.StatusOK, "")
	if got := decode[adminSeasonJSON](t, rec.Body.Bytes()); got.CompetitionFormat != "legacy" {
		t.Fatalf("switched %+v", got)
	}

	exec(t, s, `INSERT INTO teams (id, slug, name) VALUES (1, 'a', 'A'), (2, 'b', 'B');
		INSERT INTO season_teams (season_id, team_id, division) VALUES (1, 1, 1), (1, 2, 1);
		INSERT INTO matchdays (id, season_id, no) VALUES (11, 1, 1);
		INSERT INTO matches (season_id, matchday_id, team_a, team_b, has_result) VALUES (1, 11, 1, 2, 1)`)
	wantStatus(t, post(t, a, "/api/admin/seasons/1/competition", `{"competitionFormat":"dach2027"}`, c...), http.StatusConflict, "conflict")
	wantStatus(t, post(t, a, "/api/admin/seasons/9/competition", `{"competitionFormat":"dach2027"}`, c...), http.StatusNotFound, "not_found")
}

func TestAdminSeasonCalendar(t *testing.T) {
	a, s := newTestAPI(t)
	planned := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return planned }
	exec(t, s, "INSERT INTO seasons (id, name, starts_on, is_current, competition_format) VALUES (1, 'Saison 4', '2027-02-15', 1, 'dach2027')")
	_, session := loggedInAt(t, s, planned, "admin@example.org", "admin")
	c := []string{"Cookie", cookie + "=" + session}

	got := decode[adminSeasonCalendarResponse](t, get(t, a, "/api/admin/seasons/1/calendar", c...).Body.Bytes())
	preset, ok := got.Presets["dach2027"]
	if !ok || got.CompetitionFormat != "dach2027" || len(got.Events) != 0 || preset.Start != "2027-02-15" || len(preset.Events) != 9 {
		t.Fatalf("calendar %+v", got)
	}

	withDryRun := func(req calendarRequestJSON, dry bool) string {
		b := strings.Builder{}
		fmt.Fprintf(&b, `{"start":%q,"matchdays":%d,"baseWeeks":%d,"dryRun":%t,"events":[`, req.Start, req.Matchdays, req.BaseWeeks, dry)
		for i, e := range req.Events {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, `{"kind":%q,"name":%q,"dateFrom":%q,"dateTo":%q}`, e.Kind, e.Name, e.DateFrom, e.DateTo)
		}
		b.WriteString("]}")
		return b.String()
	}
	rec := post(t, a, "/api/admin/seasons/1/calendar", withDryRun(preset, true), c...)
	wantStatus(t, rec, http.StatusOK, "")
	plan := decode[calendarPlanResponse](t, rec.Body.Bytes())
	if plan.Applied || len(plan.Windows) != 11 || plan.Windows[10].To.DateTo != "2027-11-14" || plan.Windows[10].ReportBy != "2027-10-31" {
		t.Fatalf("preview %+v", plan)
	}
	if n := decode[adminSeasonCalendarResponse](t, get(t, a, "/api/admin/seasons/1/calendar", c...).Body.Bytes()); len(n.Matchdays) != 0 {
		t.Fatal("the preview wrote matchdays")
	}

	rec = post(t, a, "/api/admin/seasons/1/calendar", withDryRun(preset, false), c...)
	wantStatus(t, rec, http.StatusOK, "")
	got = decode[adminSeasonCalendarResponse](t, get(t, a, "/api/admin/seasons/1/calendar", c...).Body.Bytes())
	if len(got.Matchdays) != 11 || len(got.Events) != 9 || got.Matchdays[0].Extensions[0].Name != "DLC Turin" || got.Matchdays[0].ReportBy != "2027-02-21" {
		t.Fatalf("applied %+v", got)
	}
	log, err := s.AuditLog(context.Background(), 1, 0)
	if err != nil || log[0].Action != "season.calendar" {
		t.Fatalf("audit %+v %v", log, err)
	}

	bad := preset
	bad.Start = "2027-02-16"
	wantStatus(t, post(t, a, "/api/admin/seasons/1/calendar", withDryRun(bad, true), c...), http.StatusBadRequest, "bad_request")
	bad = preset
	bad.Events = append([]seasonEventJSON{}, preset.Events...)
	bad.Events[0].Kind = "holiday"
	wantStatus(t, post(t, a, "/api/admin/seasons/1/calendar", withDryRun(bad, true), c...), http.StatusBadRequest, "bad_request")
	bad = preset
	bad.Events = append(append([]seasonEventJSON{}, preset.Events...), seasonEventJSON{"extension", "WM", "2027-06-25", "2027-06-27"})
	rec = post(t, a, "/api/admin/seasons/1/calendar", withDryRun(bad, true), c...)
	wantStatus(t, rec, http.StatusBadRequest, "bad_request")
	if !strings.Contains(rec.Body.String(), "„Nachholwoche“ beginnt, bevor Spieltag 11 endet") {
		t.Errorf("overflow: %s", rec.Body)
	}

	running := time.Date(2027, 3, 20, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return running }
	_, session = loggedInAt(t, s, running, "admin2@example.org", "admin")
	c = []string{"Cookie", cookie + "=" + session}
	moved := preset
	moved.Events = append(append([]seasonEventJSON{}, preset.Events[:len(preset.Events)-2]...), seasonEventJSON{"extension", "X", "2027-02-17", "2027-02-17"})
	wantStatus(t, post(t, a, "/api/admin/seasons/1/calendar", withDryRun(moved, true), c...), http.StatusConflict, "conflict")
	wantStatus(t, post(t, a, "/api/admin/seasons/9/calendar", withDryRun(preset, true), c...), http.StatusNotFound, "not_found")
}

func TestAdminScheduleFlagsOverdueDates(t *testing.T) {
	a, s := newTestAPI(t)
	now := time.Date(2027, 2, 22, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	exec(t, s, `INSERT INTO seasons (id, name, starts_on, is_current, competition_format) VALUES (1, 'Saison 4', '2027-02-15', 1, 'dach2027');
		INSERT INTO teams (id, slug, name) VALUES (1, 'a', 'A'), (2, 'b', 'B'), (3, 'c', 'C'), (4, 'd', 'D');
		INSERT INTO season_teams (season_id, team_id, division) VALUES (1, 1, 1), (1, 2, 1), (1, 3, 1), (1, 4, 1);
		INSERT INTO matchdays (id, season_id, no, date_from, date_to, report_by) VALUES (11, 1, 1, '2027-02-15', '2027-03-14', '2027-02-21');
		INSERT INTO matches (id, season_id, matchday_id, team_a, team_b, scheduled_at) VALUES
			(1, 1, 11, 1, 2, NULL), (2, 1, 11, 3, 4, '2027-02-25T18:00:00Z')`)
	_, session := loggedInAt(t, s, now, "admin@example.org", "admin")
	got := decode[adminScheduleResponse](t, get(t, a, "/api/admin/schedule", "Cookie", cookie+"="+session).Body.Bytes())
	overdue := map[int64]bool{}
	for _, m := range got.Matches {
		overdue[m.ID] = m.DateOverdue
	}
	if len(got.Matches) != 2 || !overdue[1] || overdue[2] || got.Matchdays[0].ReportBy != "2027-02-21" {
		t.Fatalf("schedule %+v", got)
	}
}

func TestAdminGenerateScheduleReportsTheRoundRobinCheck(t *testing.T) {
	a, s := newTestAPI(t)
	var b strings.Builder
	b.WriteString(`INSERT INTO seasons (id, name, starts_on, is_current, competition_format) VALUES (1, 'Saison 4', '2027-02-15', 1, 'dach2027');`)
	for i := 1; i <= 12; i++ {
		fmt.Fprintf(&b, "INSERT INTO teams (id, slug, name, sort_order) VALUES (%d, 't%d', 'T%d', %d);", i, i, i, i)
		fmt.Fprintf(&b, "INSERT INTO season_teams (season_id, team_id, division) VALUES (1, %d, 1);", i)
	}
	for no := 1; no <= 11; no++ {
		fmt.Fprintf(&b, "INSERT INTO matchdays (season_id, no) VALUES (1, %d);", no)
	}
	exec(t, s, b.String())
	_, session := loggedIn(t, s, "admin@example.org", "admin")
	c := []string{"Cookie", cookie + "=" + session}
	rec := post(t, a, "/api/admin/schedule/generate", `{"season":1,"division":1,"dryRun":true}`, c...)
	wantStatus(t, rec, http.StatusOK, "")
	plan := decode[schedulePlanResponse](t, rec.Body.Bytes())
	if plan.Check == nil || !plan.Check.OK || plan.Check.Pairs != 66 || len(plan.Matches) != 66 {
		t.Fatalf("plan %+v", plan.Check)
	}
	exec(t, s, "DELETE FROM season_teams WHERE team_id = 12")
	rec = post(t, a, "/api/admin/schedule/generate", `{"season":1,"division":1,"dryRun":true}`, c...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), "12 Teams") {
		t.Errorf("team count: %s", rec.Body)
	}
}

func TestAdminSeasonCalendarGuards(t *testing.T) {
	a, s := newTestAPI(t)
	planned := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return planned }
	exec(t, s, `INSERT INTO seasons (id, name, starts_on, is_current, competition_format) VALUES (1, 'Saison 4', '2027-02-15', 1, 'dach2027');
		INSERT INTO teams (id, slug, name) VALUES (1, 'a', 'Alpha'), (2, 'b', 'Beta');
		INSERT INTO season_teams (season_id, team_id, division) VALUES (1, 1, 1), (1, 2, 1)`)
	_, session := loggedInAt(t, s, planned, "admin@example.org", "admin")
	c := []string{"Cookie", cookie + "=" + session}
	preset := decode[adminSeasonCalendarResponse](t, get(t, a, "/api/admin/seasons/1/calendar", c...).Body.Bytes()).Presets["dach2027"]
	send := func(req calendarRequestJSON, dry bool) *httptest.ResponseRecorder {
		b, err := json.Marshal(struct {
			calendarRequestJSON
			DryRun bool `json:"dryRun"`
		}{req, dry})
		if err != nil {
			t.Fatal(err)
		}
		return post(t, a, "/api/admin/seasons/1/calendar", string(b), c...)
	}

	early := preset
	early.Events = append([]seasonEventJSON{}, preset.Events...)
	early.Events[1].DateFrom, early.Events[1].DateTo = "2027-02-15", "2027-02-15"
	rec := send(early, true)
	wantStatus(t, rec, http.StatusBadRequest, "bad_request")
	if !strings.Contains(rec.Body.String(), "„Relegation“ gehört vor die Saison") {
		t.Errorf("preseason: %s", rec.Body)
	}

	wantStatus(t, send(preset, false), http.StatusOK, "")
	mds := decode[adminSeasonCalendarResponse](t, get(t, a, "/api/admin/seasons/1/calendar", c...).Body.Bytes()).Matchdays
	exec(t, s, fmt.Sprintf("INSERT INTO matches (season_id, matchday_id, team_a, team_b, scheduled_at) VALUES (1, %d, 1, 2, '2027-03-10T18:00:00Z')", mds[0].ID))

	short := preset
	short.Events = []seasonEventJSON{}
	for _, e := range preset.Events {
		if e.Name != "DLC Turin" {
			short.Events = append(short.Events, e)
		}
	}
	rec = send(short, true)
	wantStatus(t, rec, http.StatusOK, "")
	plan := decode[calendarPlanResponse](t, rec.Body.Bytes())
	if got := plan.Windows[0].Stranded; len(got) != 1 || got[0].TeamA != "Alpha" || got[0].Matchday != 1 {
		t.Fatalf("stranded %+v", got)
	}
	rec = send(short, false)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), "Alpha – Beta (Spieltag 1)") {
		t.Errorf("stranded apply: %s", rec.Body)
	}

	path := fmt.Sprintf("/api/admin/matchdays/%d", mds[0].ID)
	rec = post(t, a, path, `{"no":1,"dateFrom":"2027-02-15","dateTo":"2027-03-07","setNo":10}`, c...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	wantStatus(t, post(t, a, path, `{"no":1,"dateFrom":"2027-02-16","dateTo":"2027-03-14","setNo":10}`, c...), http.StatusBadRequest, "bad_request")

	override := preset
	override.OverrideSets = true
	rec = send(override, true)
	wantStatus(t, rec, http.StatusOK, "")
}
