package main

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"inkwell/internal/api"
	"inkwell/internal/store"
)

const browserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Safari/605.1.15"

func TestSPACountsPageViews(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.SeedDemo(context.Background(), os.DirFS(demoDir)); err != nil {
		t.Fatal(err)
	}
	if err := st.AddAlias(context.Background(), "anton-w", "anton-wolf", ""); err != nil {
		t.Fatal(err)
	}
	views := api.NewViews(st)
	cfg := config{dataDir: t.TempDir(), webDir: t.TempDir(), publicURL: "https://liga.example", views: views}
	writeFile(t, filepath.Join(cfg.webDir, "index.html"), testIndex)
	writeFile(t, filepath.Join(cfg.webDir, "assets", "app.js"), "console.log(1)")
	writeFile(t, filepath.Join(cfg.webDir, "favicon.svg"), "<svg/>")
	h := routes(st, cfg, cfg.images(st))
	seen := 0

	for _, tc := range []struct {
		method, path string
		header       []string
		counted      bool
	}{
		{"GET", "/", nil, true},
		{"GET", "/tabelle?division=2", nil, true},
		{"GET", "/team/tintenfische-koeln", nil, true},
		{"GET", "/player/anton-w", nil, true},
		{"GET", "/match/93", nil, true},
		{"HEAD", "/tabelle", nil, false},
		{"GET", "/team/gibts-nicht", nil, false},
		{"GET", "/match/093", nil, false},
		{"GET", "/irgendwas", nil, false},
		{"GET", "/admin", nil, false},
		{"GET", "/admin/postfach", nil, false},
		{"GET", "/konto", nil, false},
		{"GET", "/login", nil, false},
		{"GET", "/passwort-reset", nil, false},
		{"GET", "/account-signup", nil, false},
		{"GET", "/roster/abc", nil, false},
		{"GET", "/assets/app.js", nil, false},
		{"GET", "/favicon.svg", nil, false},
		{"GET", "/api/teams", nil, false},
		{"GET", "/healthz", nil, false},
		{"GET", "/tabelle", []string{"User-Agent", "Mozilla/5.0 (compatible; Googlebot/2.1)"}, false},
		{"GET", "/tabelle", []string{"User-Agent", "facebookexternalhit/1.1 Preview"}, false},
		{"GET", "/tabelle", []string{"User-Agent", ""}, false},
		{"GET", "/tabelle", []string{"Sec-Purpose", "prefetch"}, false},
		{"GET", "/tabelle", []string{"Purpose", "prefetch"}, false},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("User-Agent", browserUA)
		for i := 0; i+1 < len(tc.header); i += 2 {
			req.Header.Set(tc.header[i], tc.header[i+1])
		}
		h.ServeHTTP(httptest.NewRecorder(), req)
		if err := views.Flush(context.Background()); err != nil {
			t.Fatal(err)
		}
		today := time.Now().Format(time.DateOnly)
		days, err := st.PageViewsByDay(context.Background(), today, today)
		if err != nil {
			t.Fatal(err)
		}
		total := 0
		for _, d := range days {
			total += d.Count
		}
		if counted := total > seen; counted != tc.counted {
			t.Errorf("%s %s %v: counted = %v, want %v", tc.method, tc.path, tc.header, counted, tc.counted)
		}
		seen = total
	}
	today := time.Now().Format(time.DateOnly)
	top, _ := st.PathViews(context.Background(), today, today)
	if got := fmt.Sprint(top); got != "[{/ 1} {/match/93 1} {/player/anton-wolf 1} {/tabelle 1} {/team/tintenfische-koeln 1}]" {
		t.Fatalf("top = %s", got)
	}
}

func TestBeaconCountsOnlyKnownPages(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.SeedDemo(context.Background(), os.DirFS(demoDir)); err != nil {
		t.Fatal(err)
	}
	if err := st.AddAlias(context.Background(), "anton-w", "anton-wolf", ""); err != nil {
		t.Fatal(err)
	}
	views := api.NewViews(st)
	cfg := config{dataDir: t.TempDir(), webDir: t.TempDir(), publicURL: "https://liga.example", views: views}
	h := routes(st, cfg, cfg.images(st))
	for _, p := range []string{"/team/gibts-nicht", "/irgendwas", "/match/093", "/team/tintenfische-koeln", "/player/anton-w", "/tabelle?division=2", "/"} {
		req := httptest.NewRequest(http.MethodPost, "/api/public/view", strings.NewReader(`{"path":"`+p+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", browserUA)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("beacon %s = %d %s", p, rec.Code, rec.Body)
		}
	}
	if err := views.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	today := time.Now().Format(time.DateOnly)
	top, _ := st.PathViews(context.Background(), today, today)
	if got := fmt.Sprint(top); got != "[{/ 1} {/player/anton-wolf 1} {/tabelle 1} {/team/tintenfische-koeln 1}]" {
		t.Fatalf("top = %s", got)
	}
}

func TestSPACountsOnlyServedPages(t *testing.T) {
	var counted []string
	s := &spa{dir: t.TempDir(), views: countFunc(func(r *http.Request, p string) { counted = append(counted, p) })}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tabelle", nil))
	if rec.Code != http.StatusServiceUnavailable || len(counted) != 0 {
		t.Fatalf("without a build: %d, counted %v", rec.Code, counted)
	}
}

type countFunc func(r *http.Request, p string)

func (f countFunc) Count(r *http.Request, p string) { f(r, p) }

func TestOldSiteLinksLoseTheirToken(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	views := api.NewViews(st)
	cfg := config{dataDir: t.TempDir(), webDir: t.TempDir(), publicURL: "https://liga.example", views: views}
	writeFile(t, filepath.Join(cfg.webDir, "index.html"), testIndex)
	h := routes(st, cfg, cfg.images(st))
	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("User-Agent", browserUA)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	const token = "geheim123"
	for _, kind := range oldLinks {
		for _, path := range []string{
			"/" + kind + "/" + token, "/" + kind + "/" + token + "/", "/" + kind + "/" + token + "/mehr?x=1",
			"/" + strings.ToUpper(kind) + "/" + token, "/" + kind + "%2F" + token, "/" + kind + "/" + token + "%2F..",
		} {
			for _, method := range []string{http.MethodGet, http.MethodHead} {
				rec := do(method, path, "")
				if to := rec.Header().Get("Location"); rec.Code != http.StatusFound || to != "/alter-link/"+kind ||
					rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(rec.Body.String(), token) {
					t.Errorf("%s %s: %d to %q", method, path, rec.Code, to)
				}
			}
			if rec := do(http.MethodPost, "/api/public/view", `{"path":"`+path+`"}`); rec.Code != http.StatusNoContent {
				t.Errorf("view of %s: %d", path, rec.Code)
			}
		}
		for _, path := range []string{"/" + kind, "/" + kind + "/", "/alter-link/" + kind} {
			if rec := do(http.MethodGet, path, ""); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `rel="canonical"`) {
				t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
			}
		}
	}
	if err := views.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	counted, err := st.PageViewsByDay(context.Background(), "2000-01-01", "2100-01-01")
	if err != nil {
		t.Fatal(err)
	}
	if len(counted) != 0 || strings.Contains(logged.String(), token) {
		t.Errorf("counted %v, logged %s", counted, &logged)
	}
}

func TestEveryPageHasAnAnalyticsArea(t *testing.T) {
	for path := range pageMetas {
		if area := api.ViewArea(path); area == "other" {
			t.Errorf("%s is in no area of /admin/analyse (viewAreas in internal/api)", path)
		}
	}
	for _, path := range []string{"/", "/match/1", "/deck/1", "/team/a", "/player/a", "/news/a", "/sponsoren/a", "/gewinnspiel/a", "/streamer-team/a"} {
		if area := api.ViewArea(path); area == "other" {
			t.Errorf("%s is in no area", path)
		}
	}
}
