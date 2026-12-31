package main

import (
	"context"
	"database/sql"
	"encoding/xml"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"inkwell/internal/store"
)

func TestRobots(t *testing.T) {
	h := seededHandler(t)
	rec := get(t, h, "/robots.txt")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") {
		t.Fatalf("robots.txt = %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	body := rec.Body.String()
	for _, want := range []string{"User-agent: *\n", "Allow: /streamer-team\n", "Disallow: /admin\n", "Disallow: /manager\n",
		"Disallow: /judge\n", "Disallow: /streamer\n", "Disallow: /caster\n", "Disallow: /overlay\n", "Disallow: /api/\n",
		"Disallow: /konto\n", "Disallow: /gewinnspiel/versand\n", "Disallow: /passwort-reset\n", "Disallow: /account-signup\n",
		"Sitemap: https://liga.example/sitemap.xml\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("robots.txt lacks %q:\n%s", want, body)
		}
	}
	for _, unwanted := range []string{"/r\n", "/regelwerk\n", "/ranking\n"} {
		if strings.Contains(body, "Disallow: "+unwanted) {
			t.Errorf("robots disallows %q", unwanted)
		}
	}
}

func TestSitemap(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	if _, err := st.SeedDemo(ctx, os.DirFS(demoDir)); err != nil {
		t.Fatal(err)
	}
	err = st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE players SET erased_at = '2026-11-01T00:00:00Z' WHERE id = (SELECT min(id) FROM players);
			UPDATE matches SET published = 0 WHERE id = 93;
			UPDATE pages SET body = 'Die Regeln.', updated_at = '2026-11-02T10:00:00Z' WHERE slug = 'regelwerk';
			UPDATE pages SET body = '' WHERE slug = 'impressum';
			UPDATE streamers SET public = 0 WHERE id = (SELECT min(id) FROM streamers WHERE public)`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var erased, hidden string
	st.Write(ctx, func(tx *sql.Tx) error {
		tx.QueryRow("SELECT slug FROM players WHERE erased_at IS NOT NULL").Scan(&erased)
		return tx.QueryRow("SELECT slug FROM streamers WHERE NOT public ORDER BY id LIMIT 1").Scan(&hidden)
	})
	cfg := config{dataDir: t.TempDir(), webDir: t.TempDir(), publicURL: "https://liga.example"}
	writeFile(t, filepath.Join(cfg.webDir, "index.html"), testIndex)
	if body := get(t, routes(st, cfg, cfg.images(st)), "/sitemap.xml").Body.String(); strings.Contains(body, "/set-champs") {
		t.Error("the sitemap lists Set Champs with the area off")
	}
	cfg.setChamps = true
	h := routes(st, cfg, cfg.images(st))

	rec := get(t, h, "/sitemap.xml")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/xml") {
		t.Fatalf("sitemap.xml = %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	var set struct {
		URLs []struct {
			Loc     string `xml:"loc"`
			LastMod string `xml:"lastmod"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal(rec.Body.Bytes(), &set); err != nil {
		t.Fatal(err)
	}
	locs := map[string]string{}
	var order []string
	for _, u := range set.URLs {
		if _, dup := locs[u.Loc]; dup {
			t.Errorf("%s listed twice", u.Loc)
		}
		locs[u.Loc] = u.LastMod
		order = append(order, u.Loc)
	}
	const base = "https://liga.example"
	for _, want := range []string{"/", "/tabelle", "/kalender", "/teamuebersicht", "/players", "/decklisten", "/statistik",
		"/ranking", "/news", "/rueckblick", "/streamer-team", "/regelwerk", "/team/kartenkobolde", "/match/105",
		"/sponsoren", "/sponsoren/spielwiese-tintenhafen", "/gewinnspiel/winterlos",
		"/qualifikation", "/set-champs"} {
		if _, ok := locs[base+want]; !ok {
			t.Errorf("sitemap lacks %s", want)
		}
	}
	if order[0] != base+"/" {
		t.Errorf("first is %s", order[0])
	}
	if locs[base+"/regelwerk"] != "2026-11-02" {
		t.Errorf("regelwerk lastmod %q", locs[base+"/regelwerk"])
	}
	for _, unwanted := range []string{"/impressum", "/match/93", "/player/" + erased, "/streamer-team/" + hidden, "/admin", "/login"} {
		if _, ok := locs[base+unwanted]; ok {
			t.Errorf("sitemap lists %s", unwanted)
		}
	}
	players := 0
	for _, loc := range order {
		if !strings.HasPrefix(loc, base+"/") {
			t.Errorf("%s isn't on PUBLIC_URL", loc)
		}
		if strings.HasPrefix(loc, base+"/player/") {
			players++
		}
		if strings.HasPrefix(loc, base+"/community") {
			t.Errorf("sitemap lists %s", loc)
		}
	}
	if players == 0 || slices.Contains(order, base+"/player/") {
		t.Errorf("%d players", players)
	}
}

func TestSitemapLeavesOutEmptyAreas(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := config{dataDir: t.TempDir(), webDir: t.TempDir(), publicURL: "https://liga.example"}
	writeFile(t, filepath.Join(cfg.webDir, "index.html"), testIndex)
	body := get(t, routes(st, cfg, cfg.images(st)), "/sitemap.xml").Body.String()
	for _, hidden := range []string{"/sponsoren", "/gewinnspiel", "/set-champs", "/streamer-team", "/qualifikation",
		"/quali-turnier", "/regelwerk"} {
		if strings.Contains(body, "https://liga.example"+hidden+"<") || strings.Contains(body, "https://liga.example"+hidden+"/") {
			t.Errorf("an empty site lists %s", hidden)
		}
	}
	if !strings.Contains(body, "https://liga.example/tabelle<") {
		t.Errorf("the league pages are missing:\n%s", body)
	}
}
