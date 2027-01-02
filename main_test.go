package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"inkwell/internal/auth"
	"inkwell/internal/secretbox"
	"inkwell/internal/store"
)

func TestTwitchNeedsAllThreeSettings(t *testing.T) {
	box, err := secretbox.FromKey(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	env := func(id, secret string) func(string) string {
		return func(k string) string {
			return map[string]string{"TWITCH_CLIENT_ID": id, "TWITCH_CLIENT_SECRET": secret}[k]
		}
	}
	if c := twitchFromEnv(env("cid", "sec"), box); c == nil || c.ClientID != "cid" || c.ClientSecret != "sec" {
		t.Fatalf("all set: %+v", c)
	}
	for _, c := range []struct {
		id, secret string
		box        *secretbox.Box
	}{{"", "sec", box}, {"cid", "", box}, {"cid", "sec", nil}} {
		if got := twitchFromEnv(env(c.id, c.secret), c.box); got != nil {
			t.Errorf("%+v: Twitch on", c)
		}
	}
}

const testIndex = `<!doctype html>
<html lang="de">
  <head>
    <meta charset="utf-8" />
    <title>Inkwell · Lorcana Teamliga</title>
    <script type="module" src="/assets/app.js"></script>
  </head>
  <body><div id=root></div></body>
</html>`

func newTestHandler(t *testing.T) (http.Handler, config) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := config{dataDir: t.TempDir(), webDir: t.TempDir(), publicURL: "https://liga.example"}
	writeFile(t, filepath.Join(cfg.webDir, "index.html"), testIndex)
	writeFile(t, filepath.Join(cfg.webDir, "assets", "app.js"), "console.log(1)")
	return routes(st, cfg, cfg.images(st)), cfg
}

func writeFile(t *testing.T, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestRoutes(t *testing.T) {
	h, _ := newTestHandler(t)
	for _, tc := range []struct {
		path, wantBody string
		wantCode       int
	}{
		{"/", "<div id=root>", http.StatusOK},
		{"/tabelle", "<div id=root>", http.StatusOK},
		{"/team/some-team", "<div id=root>", http.StatusOK},
		{"/assets/app.js", "console.log", http.StatusOK},
		{"/assets/old-chunk.js", "404", http.StatusNotFound},
		{"/healthz", "ok", http.StatusOK},
		{"/api/nope", `"not_found"`, http.StatusNotFound},
		{"/api/table/1", `"divisions":[]`, http.StatusOK},
		{"/api/public/postseason", `"relegation":[]`, http.StatusOK},
	} {
		rec := get(t, h, tc.path)
		if rec.Code != tc.wantCode || !strings.Contains(rec.Body.String(), tc.wantBody) {
			t.Errorf("GET %s = %d %q, want %d containing %q", tc.path, rec.Code, rec.Body, tc.wantCode, tc.wantBody)
		}
	}
}

func TestHealthzFailsWithoutTheDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := config{dataDir: t.TempDir(), webDir: t.TempDir()}
	h := routes(st, cfg, cfg.images(st))
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	rec := get(t, h, "/healthz")
	if rec.Code != http.StatusServiceUnavailable || strings.Contains(rec.Body.String(), path) {
		t.Errorf("GET /healthz = %d %q, want 503 without the path", rec.Code, rec.Body)
	}
}

func TestSPARejectsWrites(t *testing.T) {
	h, _ := newTestHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/tabelle", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /tabelle = %d, want 405", rec.Code)
	}
}

func TestSecurityHeadersOnEveryResponse(t *testing.T) {
	h, _ := newTestHandler(t)
	for _, p := range []string{"/", "/assets/app.js", "/api/public/table", "/api/nope", "/healthz"} {
		hdr := get(t, h, p).Header()
		if !strings.Contains(hdr.Get("Content-Security-Policy"), "frame-ancestors 'self'") ||
			hdr.Get("X-Content-Type-Options") != "nosniff" || hdr.Get("Referrer-Policy") == "" {
			t.Errorf("GET %s headers = %v", p, hdr)
		}
	}
}

func TestImagesLoadFromThisOriginOnly(t *testing.T) {
	h, _ := newTestHandler(t)
	for _, p := range []string{"/", "/api/public/table"} {
		csp := get(t, h, p).Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, "img-src 'self' data: blob:;") || !strings.Contains(csp, "script-src 'self';") ||
			!strings.Contains(csp, "connect-src 'self';") || strings.Contains(csp, "https:") {
			t.Errorf("GET %s CSP = %s", p, csp)
		}
	}
}

func TestIndexHeadPerRoute(t *testing.T) {
	h, _ := newTestHandler(t)
	rec := get(t, h, "/tabelle")
	body := rec.Body.String()
	for _, want := range []string{
		"<title>Tabelle · Inkwell</title>",
		`<link rel="canonical" href="https://liga.example/tabelle" />`,
		`<meta property="og:title" content="Tabelle · Inkwell" />`,
		`<script type="module" src="/assets/app.js"></script>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("GET /tabelle lacks %q:\n%s", want, body)
		}
	}
	if strings.Count(body, "<title>") != 1 {
		t.Errorf("want exactly one <title>:\n%s", body)
	}
	if rec.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}

	body = get(t, h, "/unbekannt").Body.String()
	if !strings.Contains(body, "<title>Inkwell · Lorcana Teamliga</title>") || strings.Contains(body, "canonical") || strings.Contains(body, "og:url") {
		t.Errorf("unknown route should have the default title and no canonical URL:\n%s", body)
	}
	if body := get(t, h, "/index.html").Body.String(); !strings.Contains(body, "<title>Inkwell · Lorcana Teamliga</title>") || strings.Count(body, "<title>") != 1 {
		t.Errorf("GET /index.html isn't templated:\n%s", body)
	}
	if body := get(t, h, "/").Body.String(); !strings.Contains(body, `href="https://liga.example/"`) {
		t.Errorf("GET / lacks the root canonical URL:\n%s", body)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/tabelle", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("HEAD /tabelle = %d", rec.Code)
	}
}

func TestIndexCarriesFreshStyleNonce(t *testing.T) {
	h, _ := newTestHandler(t)
	nonces := map[string]bool{}
	for range 2 {
		rec := get(t, h, "/tabelle")
		csp := rec.Header().Get("Content-Security-Policy")
		_, after, ok := strings.Cut(csp, "'nonce-")
		nonce, _, _ := strings.Cut(after, "'")
		if !ok || nonce == "" || !strings.Contains(rec.Body.String(), `<meta name="csp-nonce" content="`+nonce+`" />`) {
			t.Fatalf("CSP %q and page don't share a nonce:\n%s", csp, rec.Body)
		}
		nonces[nonce] = true
	}
	if len(nonces) != 2 {
		t.Fatal("nonce was reused across responses")
	}
	if csp := get(t, h, "/api/public/table").Header().Get("Content-Security-Policy"); strings.Contains(csp, "nonce") {
		t.Fatalf("API response CSP has a nonce: %s", csp)
	}
}

func TestIndexHeadEscapesMeta(t *testing.T) {
	h, _ := newTestHandler(t)
	pageMetas["/x"] = pageMeta{Title: `"><script>alert(1)</script>`, Description: `a"b<c`}
	t.Cleanup(func() { delete(pageMetas, "/x") })
	body := get(t, h, "/x").Body.String()
	for _, want := range []string{
		"<title>&#34;&gt;&lt;script&gt;alert(1)&lt;/script&gt;</title>",
		`<meta name="description" content="a&#34;b&lt;c" />`,
		`href="https://liga.example/x"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "<script>alert") {
		t.Fatalf("meta was injected unescaped:\n%s", body)
	}
}

func TestSpliceHeadWithoutTitle(t *testing.T) {
	got := string(spliceHead([]byte("<html><head><meta charset=utf-8></head></html>"), []byte("<title>T</title>")))
	if !strings.Contains(got, "<title>T</title>\n  </head>") {
		t.Fatalf("got %s", got)
	}
}

func TestSPAStaysInWebDir(t *testing.T) {
	_, cfg := newTestHandler(t)
	writeFile(t, filepath.Join(filepath.Dir(cfg.webDir), "secret.txt"), "s3cr3t-content")
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.URL.Path = "/../secret.txt"
	rec := httptest.NewRecorder()
	(&spa{dir: cfg.webDir}).ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), "s3cr3t-content") {
		t.Fatalf("served a file outside the web dir: %q", rec.Body)
	}
}

func TestSeedCommand(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	before, err := st.DataVersion(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := runCommand(st, config{}, []string{"seed"}); err != nil {
		t.Fatal(err)
	}
	after, err := st.DataVersion(context.Background())
	if err != nil || after <= before {
		t.Fatalf("data_version %d -> %d (%v), want a bump so running servers drop cached ETags", before, after, err)
	}
	if err := runCommand(st, config{}, []string{"nope"}); err == nil {
		t.Fatal("unknown command accepted")
	}
}

func TestSeedOnStart(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := seedOnStart(ctx, st, ""); err != nil {
		t.Fatal(err)
	}
	v0, _ := st.DataVersion(ctx)
	if err := seedOnStart(ctx, st, "demo"); err != nil {
		t.Fatal(err)
	}
	v1, _ := st.DataVersion(ctx)
	if v1 <= v0 {
		t.Fatalf("SEED=demo didn't load the seed (data_version %d -> %d)", v0, v1)
	}
	// A restart with data already there keeps it.
	if err := seedOnStart(ctx, st, "demo"); err != nil {
		t.Fatalf("second start: %v", err)
	}
	if v2, _ := st.DataVersion(ctx); v2 != v1 {
		t.Fatalf("second start changed data (data_version %d -> %d)", v1, v2)
	}
	if err := seedOnStart(ctx, st, seedSeason4); err != nil {
		t.Fatal(err)
	}
	if err := seedOnStart(ctx, st, "live"); err == nil {
		t.Fatal("unknown SEED accepted")
	}
}

// seededHandler serves the seed league with a minimal frontend build.
func seededHandler(t *testing.T) http.Handler {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.SeedDemo(context.Background(), os.DirFS(demoDir)); err != nil {
		t.Fatal(err)
	}
	if err := runCommand(st, config{}, []string{"cards-sync", "testdata/lorcast"}); err != nil {
		t.Fatal(err)
	}
	cfg := config{dataDir: t.TempDir(), webDir: t.TempDir(), publicURL: "https://liga.example"}
	writeFile(t, filepath.Join(cfg.webDir, "index.html"), testIndex)
	return routes(st, cfg, cfg.images(st))
}

func TestMatchPagesAndCalendar(t *testing.T) {
	h := seededHandler(t)

	body := get(t, h, "/match/93").Body.String()
	for _, want := range []string{
		"<title>Nachtfalter – Mondlicht Mainz · Inkwell</title>",
		`content="Saison 1, Finale, Division 1, Endstand 3:4."`,
		`<link rel="canonical" href="https://liga.example/match/93" />`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("GET /match/93 lacks %q:\n%s", want, body)
		}
	}
	// Unpublished results stay out of the head too.
	if body := get(t, h, "/match/124").Body.String(); strings.Contains(body, "Endstand") || !strings.Contains(body, "Spieltag 5") {
		t.Errorf("GET /match/124:\n%s", body)
	}
	for _, p := range []string{"/match/999", "/match/093", "/match/x"} {
		rec := get(t, h, p)
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "canonical") {
			t.Errorf("GET %s = %d, want the SPA without a canonical URL:\n%s", p, rec.Code, rec.Body)
		}
	}
	if body := get(t, h, "/kalender").Body.String(); !strings.Contains(body, "<title>Kalender · Inkwell</title>") {
		t.Errorf("GET /kalender:\n%s", body)
	}
	if rec := get(t, h, "/calendar.ics"); rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "BEGIN:VCALENDAR") {
		t.Errorf("GET /calendar.ics = %d %.40q", rec.Code, rec.Body)
	}
}

func TestTeamAndPlayerPages(t *testing.T) {
	h := seededHandler(t)
	for path, wants := range map[string][]string{
		"/team/tintenfische-koeln": {
			"<title>Tintenfische Köln · Inkwell</title>",
			`content="Tintenfische Köln in der Lorcana-Teamliga: Kader, Ergebnisse und Bilanz (Saison 2, Division 1)."`,
			`<link rel="canonical" href="https://liga.example/team/tintenfische-koeln" />`,
		},
		"/player/anton-wolf": {
			"<title>Anton Wolf · Inkwell</title>",
			`content="Anton Wolf (Tintenfische Köln) in der Lorcana-Teamliga: Bilanz, gespielte Inks und letzte Matches."`,
			`<link rel="canonical" href="https://liga.example/player/anton-wolf" />`,
		},
		"/teamuebersicht": {"<title>Teams · Inkwell</title>"},
		"/players":        {"<title>Spieler · Inkwell</title>"},
	} {
		body := get(t, h, path).Body.String()
		for _, want := range wants {
			if !strings.Contains(body, want) {
				t.Errorf("GET %s lacks %q:\n%s", path, want, body)
			}
		}
	}
	for _, p := range []string{"/team/gibt-es-nicht", "/team/Tintenfische-Koeln", "/player/", "/player/anton-wolf/x"} {
		rec := get(t, h, p)
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "canonical") {
			t.Errorf("GET %s = %d, want the SPA without a canonical URL:\n%s", p, rec.Code, rec.Body)
		}
	}
}

func TestPlayerAliasPageNamesTheCanonicalURL(t *testing.T) {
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
	cfg := config{dataDir: t.TempDir(), webDir: t.TempDir(), publicURL: "https://liga.example"}
	writeFile(t, filepath.Join(cfg.webDir, "index.html"), testIndex)
	body := get(t, routes(st, cfg, cfg.images(st)), "/player/anton-w").Body.String()
	for _, want := range []string{
		"<title>Anton Wolf · Inkwell</title>",
		`<link rel="canonical" href="https://liga.example/player/anton-wolf" />`,
		`<meta property="og:url" content="https://liga.example/player/anton-wolf" />`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("GET /player/anton-w lacks %q:\n%s", want, body)
		}
	}
}

func TestDeckPages(t *testing.T) {
	h := seededHandler(t)
	// Deck 1 is in match 1 (Saison 1, Spieltag 1); live and unpublished matches' decks get no head.
	body := get(t, h, "/deck/1").Body.String()
	for _, want := range []string{
		`<link rel="canonical" href="https://liga.example/deck/1" />`,
		"gespielt für ",
		"(Saison 1).",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("GET /deck/1 lacks %q:\n%s", want, body)
		}
	}
	if body := get(t, h, "/decklisten").Body.String(); !strings.Contains(body, "<title>Decklisten · Inkwell</title>") {
		t.Errorf("GET /decklisten:\n%s", body)
	}
	for _, p := range []string{"/deck/999999", "/deck/01", "/deck/x"} {
		rec := get(t, h, p)
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "canonical") {
			t.Errorf("GET %s = %d, want the SPA without a canonical URL:\n%s", p, rec.Code, rec.Body)
		}
	}
	// An unknown card has no image, and nothing outside card ids is fetched; an
	// unknown team has no logo, an unknown player no photo.
	for _, p := range []string{"/media/cards/crd_00000000000000000000000000000000", "/media/cards/x", "/media/teams/no-such-team", "/media/players/no-such-player",
		"/media/streamers/no-such-streamer", "/media/sponsors/no-such-sponsor"} {
		if rec := get(t, h, p); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d", p, rec.Code)
		}
	}
}

func TestSponsorTitles(t *testing.T) {
	h := seededHandler(t)
	for path, want := range map[string]string{
		"/sponsoren/spielwiese-tintenhafen": "<title>Spielwiese Tintenhafen · Inkwell</title>",
		"/sponsoren/gibt-es-nicht":          "<title>Inkwell · Lorcana Teamliga</title>",
	} {
		rec := get(t, h, path)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("GET %s = %d, lacks %q", path, rec.Code, want)
		}
	}
}

func TestRemovedPagesAreUnknown(t *testing.T) {
	h := seededHandler(t)
	for _, path := range []string{"/community", "/community/termine", "/community/statistik", "/community/stores", "/community/stores/1",
		"/community/events/3", "/community/spieler/4", "/gewinnspiel", "/gewinnspiel/winterlos", "/gewinnspiel/versand"} {
		body := get(t, h, path).Body.String()
		if !strings.Contains(body, "<title>Inkwell · Lorcana Teamliga</title>") || strings.Contains(body, "canonical") {
			t.Errorf("GET %s has a head of its own:\n%s", path, body)
		}
	}
}

func TestSetChampsPagesNeedTheSwitch(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := config{dataDir: t.TempDir(), webDir: t.TempDir(), publicURL: "https://liga.example"}
	writeFile(t, filepath.Join(cfg.webDir, "index.html"), testIndex)
	off := routes(st, cfg, cfg.images(st))
	cfg.setChamps = true
	on := routes(st, cfg, cfg.images(st))
	for _, path := range []string{"/set-champs", "/set-champs/ergebnisse", "/set-champs/rangliste"} {
		if body := get(t, off, path).Body.String(); !strings.Contains(body, "<title>Inkwell · Lorcana Teamliga</title>") || strings.Contains(body, "canonical") {
			t.Errorf("GET %s has a head of its own with the area off:\n%s", path, body)
		}
		if body := get(t, on, path).Body.String(); !strings.Contains(body, "<title>Set Champs") || !strings.Contains(body, "https://liga.example"+path) {
			t.Errorf("GET %s lacks its head with the area on:\n%s", path, body)
		}
	}
}

func TestAliasAndImportCommands(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var out strings.Builder
	cfg := config{dataDir: t.TempDir(), out: &out}
	for _, args := range [][]string{
		{"alias", "add", "nova", "owl-nova", "renamed", "in", "Saison", "2"},
		{"alias", "add", "old", "gone"},
		{"alias", "rm", "old"},
		{"alias", "list"},
	} {
		if err := runCommand(st, cfg, args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	if got := out.String(); got != "nova → owl-nova  # renamed in Saison 2\n" {
		t.Errorf("alias list = %q", got)
	}
	if err := runCommand(st, cfg, []string{"alias", "rm", "old"}); !errors.Is(err, store.ErrNoAlias) {
		t.Errorf("removing a missing alias: %v", err)
	}

	out.Reset()
	importArgs := []string{"import", "--from-archive", "testdata/import/site", "--old-rules-through", "1", "--no-files"}
	if err := runCommand(st, cfg, append(importArgs, "--dry-run")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "matches        +30 ") || !strings.Contains(out.String(), "dry run: nothing was written") {
		t.Errorf("dry run printed:\n%s", out.String())
	}
	if v, _ := st.DataVersion(context.Background()); v != 4 {
		t.Errorf("data_version %d after three alias writes and a dry run, want 4", v)
	}
	out.Reset()
	if err := runCommand(st, cfg, importArgs); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "\nverify         ") || !strings.Contains(out.String(), " 0 failures, ") ||
		!strings.HasSuffix(out.String(), "\nwritten\n") {
		t.Errorf("import printed:\n%s", out.String())
	}
	if err := runCommand(st, cfg, []string{"import", "--from", "https://example.com", "--from-archive", "x"}); err == nil {
		t.Error("--from with --from-archive accepted")
	}
}

func TestImporterUserAgentNamesTheSite(t *testing.T) {
	if got := (config{publicURL: "https://liga.example"}).importerUserAgent(); got != "Inkwell importer (+https://liga.example)" {
		t.Errorf("importer user agent = %q", got)
	}
}

func TestAccountCommandAndBootstrap(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	var out strings.Builder
	cfg := config{dataDir: t.TempDir(), publicURL: "https://liga.example", out: &out, bootstrapEmail: "Chef@Example.org"}

	if err := bootstrapAdmin(ctx, st, cfg); err != nil {
		t.Fatal(err)
	}
	if err := bootstrapAdmin(ctx, st, config{bootstrapEmail: "other@example.org"}); err != nil {
		t.Fatal(err)
	}
	if err := runCommand(st, cfg, []string{"account", "invite", "kim@example.org", "judge", "streamer"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "https://liga.example/account-signup#") {
		t.Errorf("invite printed %q", out.String())
	}
	if err := runCommand(st, cfg, []string{"account", "reset", "kim@example.org"}); !errors.Is(err, store.ErrAccountPending) {
		t.Errorf("reset of an invited account: %v", err)
	}
	for _, args := range [][]string{
		{"account", "roles", "kim@example.org", "manager"},
		{"account", "disable", "chef@example.org"},
	} {
		if err := runCommand(st, cfg, args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	out.Reset()
	if err := runCommand(st, cfg, []string{"account", "list"}); err != nil {
		t.Fatal(err)
	}
	// The bootstrap ran once: the second call saw an account and invited nobody.
	if want := "chef@example.org\t\tadmin\tdisabled\nkim@example.org\t\tmanager\tinvited\n"; out.String() != want {
		t.Errorf("account list = %q, want %q", out.String(), want)
	}
	if err := runCommand(st, cfg, []string{"account", "roles", "kim@example.org", "owner"}); !errors.Is(err, store.ErrUnknownRole) {
		t.Errorf("unknown role: %v", err)
	}
	if err := runCommand(st, cfg, []string{"account", "reset", "nobody@example.org"}); err == nil {
		t.Error("reset of a missing account succeeded")
	}
}

func TestAuthPagesServeTheApp(t *testing.T) {
	h, _ := newTestHandler(t)
	for _, p := range []string{"/login", "/konto", "/passwort-reset", "/account-signup"} {
		rec := get(t, h, p)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `<div id=root>`) {
			t.Errorf("GET %s = %d", p, rec.Code)
		}
		// No canonical URL, so these pages aren't offered for indexing.
		if strings.Contains(rec.Body.String(), `rel="canonical"`) {
			t.Errorf("GET %s has a canonical URL", p)
		}
	}
}

// The demo seed's starting admin (testdata/demo/003_admin.sql) can log in with
// the password its file documents.
func TestDemoAdmin(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.SeedDemo(ctx, os.DirFS(demoDir)); err != nil {
		t.Fatal(err)
	}
	acc, err := st.AccountByEmail(ctx, "admin@example.org")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := auth.Verify(ctx, acc.PasswordHash, "inkwell-demo-admin"); err != nil || !ok {
		t.Fatalf("demo admin password: %v %v", ok, err)
	}
	if !acc.HasRole("admin") || acc.Disabled {
		t.Fatalf("demo admin = %+v", acc)
	}
}

// The demo manager (testdata/demo/005_manager.sql) logs in with its documented
// password and manages Tintenfische Köln.
func TestDemoManager(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.SeedDemo(ctx, os.DirFS(demoDir)); err != nil {
		t.Fatal(err)
	}
	acc, err := st.AccountByEmail(ctx, "manager@example.org")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := auth.Verify(ctx, acc.PasswordHash, "inkwell-demo-manager"); err != nil || !ok {
		t.Fatalf("demo manager password: %v %v", ok, err)
	}
	teams, err := st.ManagedTeams(ctx, acc.ID)
	if err != nil || !acc.HasRole("manager") || len(teams) != 1 || teams[0].Slug != "tintenfische-koeln" {
		t.Fatalf("demo manager = %+v, teams %+v %v", acc, teams, err)
	}
	d, err := st.ManagerDashboard(ctx, teams[0].ID)
	if err != nil || d.Division == nil || !d.Onboarding[3].Done {
		t.Fatalf("dashboard = %+v %v", d, err)
	}
}

// A demo database that already has an account with the demo admin's email
// (invited by hand) still takes the file: the account keeps its state and
// gets the admin role, and the server starts.
func TestDemoAdminEmailTaken(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	older := fstest.MapFS{}
	for _, name := range []string{"001_league.sql", "002_content.sql"} {
		body, err := os.ReadFile(filepath.Join(demoDir, name))
		if err != nil {
			t.Fatal(err)
		}
		older[name] = &fstest.MapFile{Data: body}
	}
	if _, err := st.SeedDemo(ctx, older); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Invite(ctx, "admin@example.org", []string{"judge"}, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := seedOnStart(ctx, st, "demo"); err != nil {
		t.Fatal(err)
	}
	acc, err := st.AccountByEmail(ctx, "admin@example.org")
	if err != nil {
		t.Fatal(err)
	}
	if acc.PasswordHash != "" || !acc.HasRole("admin") || !acc.HasRole("judge") {
		t.Fatalf("existing account = %+v", acc)
	}
}
