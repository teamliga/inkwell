package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func calendarAdmin(t *testing.T) (*API, []string) {
	t.Helper()
	a, s := seeded(t)
	_, session := loggedIn(t, s, "kim@example.org", "admin")
	return a, []string{"Cookie", cookie + "=" + session}
}

func TestAdminCalendarEntriesOnlyForAdmins(t *testing.T) {
	a, s := seeded(t)
	_, judge := loggedIn(t, s, "jo@example.org", "judge")
	wantStatus(t, get(t, a, "/api/admin/calendar-events"), http.StatusUnauthorized, "unauthorized")
	wantStatus(t, get(t, a, "/api/admin/calendar-events", "Cookie", cookie+"="+judge), http.StatusForbidden, "forbidden")
	for _, path := range []string{"/api/admin/calendar-events", "/api/admin/calendar-events/1", "/api/admin/calendar-events/1/delete"} {
		wantStatus(t, post(t, a, path, `{}`), http.StatusUnauthorized, "unauthorized")
		wantStatus(t, post(t, a, path, `{}`, "Cookie", cookie+"="+judge), http.StatusForbidden, "forbidden")
	}
}

func TestAdminCalendarEntries(t *testing.T) {
	a, c := calendarAdmin(t)
	rec := get(t, a, "/api/admin/calendar-events", c...)
	wantStatus(t, rec, http.StatusOK, "")
	if !strings.Contains(rec.Body.String(), `"title":"Winterpause"`) {
		t.Fatal(rec.Body)
	}
	for _, tc := range []struct{ body, field string }{
		{`{"title":"","startsOn":"2027-01-01","kind":"league"}`, "title"},
		{`{"title":"x","startsOn":"1.1.2027","kind":"league"}`, "startsOn"},
		{`{"title":"x","startsOn":"2027-01-02","endsOn":"2027-01-01","kind":"league"}`, "endsOn"},
		{`{"title":"x","startsOn":"2027-01-02","kind":"party"}`, "kind"},
		{`{"title":"x","startsOn":"2027-01-02","kind":"league","url":"javascript:alert(1)"}`, "url"},
	} {
		rec := post(t, a, "/api/admin/calendar-events", tc.body, c...)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"field":"`+tc.field+`"`) {
			t.Errorf("%s: %d %s", tc.body, rec.Code, rec.Body)
		}
	}
	rec = post(t, a, "/api/admin/calendar-events", `{"title":"Playoffs","startsOn":"2026-12-12","kind":"league","url":"/tabelle"}`, c...)
	wantStatus(t, rec, http.StatusOK, "")
	entries := decode[struct {
		Entries []struct {
			ID    int64  `json:"id"`
			Title string `json:"title"`
		} `json:"entries"`
	}](t, rec.Body.Bytes())
	if len(entries.Entries) != 4 || entries.Entries[0].Title != "Playoffs" {
		t.Fatalf("entries = %+v", entries)
	}
	id := entries.Entries[0].ID
	wantStatus(t, post(t, a, fmt.Sprintf("/api/admin/calendar-events/%d", id), `{"title":"Playoffs","startsOn":"2026-12-13","kind":"league"}`, c...), http.StatusOK, "")
	if !strings.Contains(get(t, a, "/api/public/calendar-events").Body.String(), `"date":"2026-12-13"`) {
		t.Fatal("the change isn't public")
	}
	wantStatus(t, post(t, a, fmt.Sprintf("/api/admin/calendar-events/%d/delete", id), `{}`, c...), http.StatusOK, "")
	wantStatus(t, post(t, a, fmt.Sprintf("/api/admin/calendar-events/%d/delete", id), `{}`, c...), http.StatusNotFound, "not_found")
	wantStatus(t, post(t, a, fmt.Sprintf("/api/admin/calendar-events/%d", id), `{"title":"Playoffs","startsOn":"2026-12-13","kind":"league"}`, c...), http.StatusNotFound, "not_found")
}

func TestCalendarLink(t *testing.T) {
	for s, want := range map[string]bool{
		"/tabelle": true, "https://example.org/x": true,
		"//evil.example": false, "/\t/evil.example": false, "/x\r\nURL:https://evil.example": false, "/a b": false,
		"/a\\b": false, "/x\x7f": false, "http://example.org": false,
	} {
		if got := calendarLink(s); got != want {
			t.Errorf("calendarLink(%q) = %v, want %v", s, got, want)
		}
	}
}
