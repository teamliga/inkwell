package main

import (
	"context"
	"encoding/xml"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"inkwell/internal/store"
)

// sitemapURL is one page in /sitemap.xml; LastMod is a day or empty.
type sitemapURL struct {
	Path    string
	LastMod string
}

// sitemapSource lists one kind of public page. More areas add theirs to
// sitemapSources.
type sitemapSource func(ctx context.Context) ([]sitemapURL, error)

// noIndex are the areas behind a login or a link token, for robots.txt.
var noIndex = []string{"/admin", "/manager", "/judge", "/streamer", "/caster", "/overlay", "/api/", "/konto",
	"/login", "/passwort-reset", "/account-signup", "/manager-signup", "/gewinnspiel/versand"}

type seo struct {
	publicURL string
	sources   []sitemapSource
}

func (h *seo) robots(w http.ResponseWriter, r *http.Request) {
	var b strings.Builder
	b.WriteString("User-agent: *\n")
	// Disallow /streamer would also match the public /streamer-team; the longer rule wins.
	b.WriteString("Allow: /streamer-team\n")
	for _, p := range noIndex {
		b.WriteString("Disallow: " + p + "\n")
	}
	b.WriteString("\nSitemap: " + h.publicURL + "/sitemap.xml\n")
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Write([]byte(b.String()))
}

type xmlURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

type xmlURLSet struct {
	XMLName xml.Name `xml:"urlset"`
	NS      string   `xml:"xmlns,attr"`
	URLs    []xmlURL `xml:"url"`
}

func (h *seo) sitemap(w http.ResponseWriter, r *http.Request) {
	set := xmlURLSet{NS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	seen := map[string]bool{}
	for _, source := range h.sources {
		urls, err := source(r.Context())
		if err != nil {
			log.Printf("sitemap: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		for _, u := range urls {
			if seen[u.Path] {
				continue
			}
			seen[u.Path] = true
			set.URLs = append(set.URLs, xmlURL{Loc: h.publicURL + u.Path, LastMod: u.LastMod})
		}
	}
	out, err := xml.MarshalIndent(set, "", "  ")
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Write([]byte(xml.Header))
	w.Write(out)
}

// sitemapSources are the league's pages; slices adding public areas append theirs.
func sitemapSources(st *store.Store, setChamps bool) []sitemapSource {
	return []sitemapSource{
		staticPages(st, setChamps),
		slugPages("/team/", st.SitemapTeams),
		slugPages("/player/", st.SitemapPlayers),
		idPages("/match/", st.SitemapMatches),
		func(ctx context.Context) ([]sitemapURL, error) {
			posts, err := st.NewsPosts(ctx, time.Now())
			out := make([]sitemapURL, len(posts))
			for i, p := range posts {
				out[i] = sitemapURL{Path: "/news/" + p.Slug, LastMod: p.PublishedAt.UTC().Format(time.DateOnly)}
			}
			return out, err
		},
		slugPages("/streamer-team/", st.SitemapStreamers),
		slugPages("/sponsoren/", st.SitemapSponsors),
		slugPages("/gewinnspiel/", st.SitemapContests),
	}
}

func slugPages(prefix string, list func(context.Context) ([]string, error)) sitemapSource {
	return func(ctx context.Context) ([]sitemapURL, error) {
		slugs, err := list(ctx)
		out := make([]sitemapURL, len(slugs))
		for i, s := range slugs {
			out[i] = sitemapURL{Path: prefix + s}
		}
		return out, err
	}
}

func idPages(prefix string, list func(context.Context) ([]int64, error)) sitemapSource {
	return func(ctx context.Context) ([]sitemapURL, error) {
		ids, err := list(ctx)
		out := make([]sitemapURL, len(ids))
		for i, id := range ids {
			out[i] = sitemapURL{Path: prefix + strconv.FormatInt(id, 10)}
		}
		return out, err
	}
}

// listPages are content pages whose text is only an intro to a list.
var listPages = map[string]bool{"/sponsoren": true}

// staticPages are the fixed routes, and the content pages with a text: an
// empty one only says that its text follows.
func staticPages(st *store.Store, setChamps bool) sitemapSource {
	return func(ctx context.Context) ([]sitemapURL, error) {
		pages, err := st.SitemapPages(ctx)
		if err != nil {
			return nil, err
		}
		site, err := st.SiteContent(ctx, time.Now())
		if err != nil {
			return nil, err
		}
		site.SetChamps = site.SetChamps && setChamps
		hidden := hiddenAreas(site)
		content := map[string]store.SitemapPage{}
		for _, p := range pages {
			content["/"+p.Slug] = p
		}
		paths := []string{"/", "/streamer-team"}
		for p := range pageMetas {
			paths = append(paths, p)
		}
		for p := range content {
			paths = append(paths, p)
		}
		slices.Sort(paths[1:])
		var out []sitemapURL
		for _, path := range slices.Compact(paths) {
			if slices.ContainsFunc(hidden, func(prefix string) bool { return path == prefix || strings.HasPrefix(path, prefix+"/") }) {
				continue
			}
			u := sitemapURL{Path: path}
			if p, ok := content[path]; ok {
				if !p.HasBody && !listPages[path] {
					continue
				}
				if p.UpdatedAt != nil && len(*p.UpdatedAt) >= 10 {
					u.LastMod = (*p.UpdatedAt)[:10]
				}
			}
			out = append(out, u)
		}
		return out, nil
	}
}

// hiddenAreas are the optional areas without content (store.SiteContent):
// the shell doesn't link them, so neither does the sitemap.
func hiddenAreas(c store.SiteContent) []string {
	var out []string
	for _, a := range []struct {
		shown    bool
		prefixes []string
	}{
		{c.Sponsors, []string{"/sponsoren"}},
		{c.Contests, []string{"/gewinnspiel"}},
		{c.SetChamps, []string{"/set-champs"}},
		{c.StreamerTeam, []string{"/streamer-team"}},
		{c.Qualifier, []string{"/qualifikation", "/quali-turnier"}},
	} {
		if !a.shown {
			out = append(out, a.prefixes...)
		}
	}
	return out
}
