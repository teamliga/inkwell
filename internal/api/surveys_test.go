package api

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

var surveyNow = time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)

const surveyBody = `{"season":1,"title":"Termine","intro":"Hallo","closesAt":null,"questions":[
	{"kind":"text","label":"Wie geht es?","required":true},
	{"kind":"choice","label":"Wann?","options":["Mo","Di"]},
	{"kind":"multi","label":"Was?","options":["A","B"," A "]},
	{"kind":"yesno","label":"Ja?"}]}`

func surveySetup(t *testing.T) (a *API, admin, manager, other []string) {
	t.Helper()
	a, s, mc := managerLeague(t)
	a.now = func() time.Time { return surveyNow }
	_, adminSession := loggedIn(t, s, "admin@example.org", "admin")
	acc, otherSession := loggedIn(t, s, "other@example.org", "manager")
	if _, _, err := s.AddManager(t.Context(), 2, acc.Email, nil, surveyNow); err != nil {
		t.Fatal(err)
	}
	return a, []string{"Cookie", cookie + "=" + adminSession}, mc, []string{"Cookie", cookie + "=" + otherSession}
}

func TestSurveyLifecycleAndAnswers(t *testing.T) {
	a, admin, manager, other := surveySetup(t)

	wantStatus(t, get(t, a, "/api/admin/surveys", manager...), http.StatusForbidden, "forbidden")
	rec := post(t, a, "/api/admin/surveys", surveyBody, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	sv := decode[surveyJSON](t, rec.Body.Bytes())
	if sv.State != "draft" || sv.Season == nil || sv.Audience != 2 || len(sv.Questions) != 4 || sv.Questions[0].ID != "q1" ||
		sv.Questions[2].ID != "q3" || len(sv.Questions[2].Options) != 2 || len(sv.Questions[0].Options) != 0 {
		t.Fatalf("created = %+v", sv)
	}
	path := "/api/admin/surveys/1"
	if got := decode[struct{ Surveys []surveyJSON }](t, get(t, a, "/api/admin/surveys", admin...).Body.Bytes()); len(got.Surveys) != 1 {
		t.Fatalf("list = %+v", got)
	}

	mine := "/api/manager/team/crows/surveys"
	if got := decode[struct{ Surveys []surveyJSON }](t, get(t, a, mine, manager...).Body.Bytes()); len(got.Surveys) != 0 {
		t.Fatalf("a draft shows: %+v", got)
	}
	wantStatus(t, post(t, a, mine+"/1", `{"answers":{}}`, manager...), http.StatusNotFound, "not_found")
	wantStatus(t, post(t, a, path+"/open", `{}`, admin...), http.StatusOK, "")
	wantStatus(t, post(t, a, path+"/open", `{}`, admin...), http.StatusConflict, "conflict")

	got := decode[struct{ Surveys []managerSurveyJSON }](t, get(t, a, mine, manager...).Body.Bytes())
	if len(got.Surveys) != 1 || got.Surveys[0].State != "open" || got.Surveys[0].Answers != nil || got.Surveys[0].SubmittedAt != nil {
		t.Fatalf("open survey = %+v", got)
	}
	wantStatus(t, post(t, a, "/api/manager/team/bears/surveys/1", `{"answers":{}}`, manager...), http.StatusNotFound, "not_found")

	rec = post(t, a, mine+"/1", `{"answers":{"q2":"Mo"}}`, manager...)
	wantStatus(t, rec, http.StatusBadRequest, "bad_request")
	if !strings.Contains(rec.Body.String(), `"field":"q1"`) {
		t.Fatalf("required answer: %s", rec.Body)
	}
	rec = post(t, a, mine+"/1", `{"answers":{"q1":"gut","q2":"Mi"}}`, manager...)
	if !strings.Contains(rec.Body.String(), `"field":"q2"`) {
		t.Fatalf("invalid option: %s", rec.Body)
	}
	rec = post(t, a, mine+"/1", `{"answers":{"q1":"gut; =cmd","q3":["B"],"q4":true}}`, manager...)
	wantStatus(t, rec, http.StatusOK, "")
	if r := decode[managerSurveyJSON](t, rec.Body.Bytes()); r.SubmittedAt == nil || r.Answers["q1"] != "gut; =cmd" {
		t.Fatalf("answered = %+v", r)
	}
	wantStatus(t, post(t, a, mine+"/1", `{"answers":{"q1":"besser"}}`, manager...), http.StatusOK, "")

	wantStatus(t, post(t, a, path, strings.Replace(surveyBody, `"Wie geht es?"`, `"Anders?"`, 1), admin...), http.StatusConflict, "conflict")
	wantStatus(t, post(t, a, path, strings.Replace(surveyBody, `"Termine"`, `"Neu"`, 1), admin...), http.StatusOK, "")

	resp := decode[struct {
		Survey    surveyJSON
		Responses []surveyResponseJSON
		Missing   []surveyTeamJSON
	}](t, get(t, a, path+"/responses", admin...).Body.Bytes())
	if resp.Survey.Responses != 1 || len(resp.Responses) != 1 || resp.Responses[0].Answers["q1"] != "besser" || len(resp.Missing) != 1 || resp.Missing[0].Slug != "bears" {
		t.Fatalf("responses = %+v", resp)
	}

	csv := get(t, a, path+"/responses.csv", admin...)
	body := csv.Body.String()
	if csv.Code != 200 || !strings.HasPrefix(body, "\xEF\xBB\xBFTeam;Eingereicht;Eingereicht von;Wie geht es?;Wann?;Was?;Ja?\n") ||
		!strings.Contains(body, "Soot Crows;2026-11-08T12:00:00Z;Name m@example.org;besser;;;\n") ||
		!strings.HasPrefix(csv.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("csv = %d %q %v", csv.Code, body, csv.Header())
	}
	wantStatus(t, get(t, a, path+"/responses.csv", manager...), http.StatusForbidden, "forbidden")

	wantStatus(t, post(t, a, path+"/close", `{}`, admin...), http.StatusOK, "")
	rec = post(t, a, mine+"/1", `{"answers":{"q1":"zu spät"}}`, manager...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if got := decode[struct{ Surveys []managerSurveyJSON }](t, get(t, a, mine, manager...).Body.Bytes()); got.Surveys[0].State != "closed" || got.Surveys[0].Answers["q1"] != "besser" {
		t.Fatalf("closed survey = %+v", got)
	}
	if got := decode[struct{ Surveys []managerSurveyJSON }](t, get(t, a, "/api/manager/team/bears/surveys", other...).Body.Bytes()); len(got.Surveys) != 1 || got.Surveys[0].Answers != nil {
		t.Fatalf("other team's view = %+v", got)
	}

	wantStatus(t, post(t, a, path+"/delete", `{}`, admin...), http.StatusNoContent, "")
	wantStatus(t, post(t, a, path+"/delete", `{}`, admin...), http.StatusNotFound, "not_found")
}

func TestSurveyRequestIsChecked(t *testing.T) {
	a, admin, _, _ := surveySetup(t)
	for name, body := range map[string]string{
		"title":     `{"title":" ","questions":[]}`,
		"season":    `{"season":99,"title":"X","questions":[]}`,
		"closesAt":  `{"title":"X","questions":[],"closesAt":"2026-12-01T10:00"}`,
		"questions": `{"title":"X","questions":[{"kind":"choice","label":"A?","options":["eins"]}]}`,
	} {
		rec := post(t, a, "/api/admin/surveys", body, admin...)
		wantStatus(t, rec, http.StatusBadRequest, "bad_request")
		if !strings.Contains(rec.Body.String(), `"field":"`+name+`"`) {
			t.Errorf("%s: %s", name, rec.Body)
		}
	}
	wantStatus(t, post(t, a, "/api/admin/surveys/7/open", `{}`, admin...), http.StatusNotFound, "not_found")
}

func TestDemoSurveyAndCostShares(t *testing.T) {
	a, s := seeded(t)
	_, session := loggedIn(t, s, "demo-admin@example.org", "admin")
	admin := []string{"Cookie", cookie + "=" + session}
	list := decode[struct{ Surveys []surveyJSON }](t, get(t, a, "/api/admin/surveys", admin...).Body.Bytes())
	if len(list.Surveys) != 1 || list.Surveys[0].State != "open" || len(list.Surveys[0].Questions) != 4 || list.Surveys[0].Audience != 20 {
		t.Fatalf("demo surveys = %+v", list)
	}
	shares := decode[struct {
		AmountCents *int
		Teams       []adminCostShareJSON
	}](t, get(t, a, "/api/admin/cost-shares", admin...).Body.Bytes())
	paid, noted := 0, 0
	for _, c := range shares.Teams {
		if c.Status == "paid" {
			paid++
		}
		if c.Note != nil {
			noted++
		}
	}
	if shares.AmountCents == nil || *shares.AmountCents != 1000 || len(shares.Teams) != 20 || paid != 1 || noted != 1 {
		t.Fatalf("demo cost shares = %+v", shares)
	}
}
