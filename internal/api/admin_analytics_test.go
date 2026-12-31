package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"inkwell/internal/store"
)

func TestAdminAnalytics(t *testing.T) {
	a, s := newTestAPI(t)
	_, session := loggedIn(t, s, "admin@example.org", "admin")
	c := []string{"Cookie", cookie + "=" + session}
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.Local)
	a.now = func() time.Time { return now }
	a.views.now = a.now
	err := s.AddPageViews(context.Background(), map[string]map[string]int{
		"2026-11-08": {"/": 3, "/tabelle": 1},
		"2026-11-06": {"/": 1, "/team/crows": 5},
		"2026-10-01": {"/": 100},
	}, 500)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("User-Agent", browserUA)
	a.views.Count(req, "/tabelle")

	resp := decode[analyticsResponse](t, get(t, a, "/api/admin/analytics?days=7", c...).Body.Bytes())
	if resp.Days != 7 || resp.From != "2026-11-02" || resp.To != "2026-11-08" || resp.Total != 11 || len(resp.PerDay) != 7 ||
		fmt.Sprint(resp.PerDay[4], resp.PerDay[6]) != "{2026-11-06 6} {2026-11-08 5}" {
		t.Fatalf("analytics = %+v", resp)
	}
	if len(resp.Top) != 3 || resp.Top[0].Path != "/team/crows" || resp.Top[0].Count != 5 || resp.Top[1].Path != "/" ||
		resp.Top[0].Share < 0.45 || resp.Top[0].Share > 0.46 {
		t.Fatalf("top = %+v", resp.Top)
	}
	if len(resp.Areas) != 3 || resp.Areas[0].Area != "teams" || resp.Areas[0].Count != 5 || resp.Areas[0].Pages != 1 ||
		resp.Areas[1].Area != "home" || resp.Areas[1].Count != 4 || resp.Areas[2].Area != "table" || resp.Areas[2].Count != 2 {
		t.Fatalf("areas = %+v", resp.Areas)
	}
	if def := decode[analyticsResponse](t, get(t, a, "/api/admin/analytics", c...).Body.Bytes()); def.Days != 30 || def.Total != 11 {
		t.Fatalf("default = %+v", def)
	}
	if year := decode[analyticsResponse](t, get(t, a, "/api/admin/analytics?days=365", c...).Body.Bytes()); year.Total != 111 || len(year.PerDay) != 365 {
		t.Fatalf("year total = %d, %d days", year.Total, len(year.PerDay))
	}
	wantStatus(t, get(t, a, "/api/admin/analytics?days=12", c...), http.StatusBadRequest, "bad_request")

	players := map[string]int{}
	for i := range 2 * topPaths {
		players[fmt.Sprintf("/player/p%d", i)] = 1
	}
	now = now.AddDate(0, 0, 10)
	if err := s.AddPageViews(context.Background(), map[string]map[string]int{"2026-11-18": players}, 500); err != nil {
		t.Fatal(err)
	}
	resp = decode[analyticsResponse](t, get(t, a, "/api/admin/analytics?days=7", c...).Body.Bytes())
	if len(resp.Top) != topPaths || len(resp.Areas) != 1 || resp.Areas[0] != (areaViewsJSON{"players", 2 * topPaths, 2 * topPaths, 1}) {
		t.Fatalf("%d top pages, areas %+v", len(resp.Top), resp.Areas)
	}
}

func TestAreaViewsSumUpEveryPath(t *testing.T) {
	areas := areaViews([]store.PathViews{{Path: "/player/mira", Count: 3}, {Path: "/players", Count: 2}, {Path: "/player/jon", Count: 1},
		{Path: "/tabelle", Count: 5}, {Path: store.OtherPaths, Count: 4}, {Path: "/etwas-neues", Count: 1}, {Path: "/deck/7", Count: 4}}, 20)
	want := []areaViewsJSON{{"players", 3, 6, 0.3}, {"table", 1, 5, 0.25}, {"capped", 1, 4, 0.2}, {"decks", 1, 4, 0.2}, {"other", 1, 1, 0.05}}
	if !slices.Equal(areas, want) {
		t.Fatalf("areas = %v, want %v", areas, want)
	}
}

func TestViewsOfRemovedPagesCountAsOther(t *testing.T) {
	for _, path := range []string{"/community", "/community/stores/1", "/community/spieler/4"} {
		if area := ViewArea(path); area != "other" {
			t.Errorf("ViewArea(%q) = %q", path, area)
		}
	}
	areas := areaViews([]store.PathViews{{Path: "/community/stores", Count: 3}, {Path: "/community", Count: 2}, {Path: "/tabelle", Count: 5}}, 10)
	want := []areaViewsJSON{{"other", 2, 5, 0.5}, {"table", 1, 5, 0.5}}
	if !slices.Equal(areas, want) {
		t.Fatalf("areas = %v, want %v", areas, want)
	}
}
