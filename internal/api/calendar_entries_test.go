package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func keysOf(t *testing.T, raw json.RawMessage) []string {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func hasKeys(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	for _, k := range want {
		if !slices.Contains(got, k) {
			t.Errorf("%s lacks %q (has %v)", what, k, got)
		}
	}
}

func TestPublicCalendarEvents(t *testing.T) {
	a, _ := seeded(t)
	a.now = func() time.Time { return time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC) }
	rec := get(t, a, "/api/public/calendar-events")
	wantStatus(t, rec, http.StatusOK, "")
	if rec.Header().Get("ETag") == "" {
		t.Fatal("no ETag")
	}
	var cal struct {
		Events      []json.RawMessage `json:"events"`
		GeneratedAt int64             `json:"generatedAt"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cal); err != nil {
		t.Fatal(err)
	}
	hasKeys(t, "a calendar event", keysOf(t, cal.Events[0]), "date", "endDate", "type", "season", "spieltag", "title", "id", "location", "url")
	var types []string
	for _, e := range cal.Events {
		var v struct {
			Type, Title string
		}
		json.Unmarshal(e, &v)
		types = append(types, v.Type)
		if v.Type == "league" && v.Title != "Winterpause" {
			t.Errorf("league entry = %s", e)
		}
	}
	if !slices.Contains(types, "matchday") || !slices.Contains(types, "league") || !slices.Contains(types, "external") || !slices.Contains(types, "community") {
		t.Fatalf("types = %v", types)
	}

	ics := get(t, a, "/calendar.ics").Body.String()
	if !strings.Contains(ics, "UID:calendar-1@inkwell") || !strings.Contains(ics, "DTSTART;VALUE=DATE:20261221") ||
		!strings.Contains(ics, "DTEND;VALUE=DATE:20270105") || !strings.Contains(ics, "SUMMARY:Winterpause") ||
		!strings.Contains(ics, "LOCATION:Drachenhort\\, Leipzig") || !strings.Contains(ics, "URL:https://liga.example/news") {
		t.Fatalf("ics lacks the calendar entries:\n%s", ics)
	}
	if team := get(t, a, "/calendar.ics?team=tintenfische-koeln").Body.String(); strings.Contains(team, "Winterpause") {
		t.Fatal("a team's feed has only its matches")
	}
}

func TestPublicCalendarEventsOnAnEmptyDatabase(t *testing.T) {
	a, _ := newTestAPI(t)
	rec := get(t, a, "/api/public/calendar-events")
	wantStatus(t, rec, http.StatusOK, "")
	if !strings.Contains(rec.Body.String(), `"events":[]`) {
		t.Fatalf("calendar = %s", rec.Body)
	}
}

func TestCommunityRoutesAreGone(t *testing.T) {
	a, s := seeded(t)
	_, session := loggedIn(t, s, "kim@example.org", "admin")
	c := []string{"Cookie", cookie + "=" + session}
	for _, path := range []string{"/api/public/community/status", "/api/public/community/stats", "/api/public/community/upcoming",
		"/api/public/community/events", "/api/public/community/rankings", "/api/public/community/stores", "/api/public/community/store/1",
		"/api/public/community/event/1", "/api/public/community/player/1", "/api/admin/community", "/api/admin/community/events/1"} {
		wantStatus(t, get(t, a, path, c...), http.StatusNotFound, "not_found")
	}
	for _, path := range []string{"/api/admin/community/stores", "/api/admin/community/events", "/api/admin/community/events/1/results",
		"/api/admin/community/players/1", "/api/admin/community/players/1/erase"} {
		if rec := post(t, a, path, `{}`, c...); rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("POST %s = %d %s", path, rec.Code, rec.Body)
		}
	}
}
