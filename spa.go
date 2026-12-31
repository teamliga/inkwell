package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"html/template"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type pageMeta struct {
	Title       string
	Description string
}

var defaultMeta = pageMeta{
	Title:       "Inkwell · Lorcana Teamliga",
	Description: "Tabelle, Spieltage und Ergebnisse der deutschen Lorcana-Teamliga.",
}

var pageMetas = map[string]pageMeta{
	"/tabelle": {
		Title:       "Tabelle · Inkwell",
		Description: "Der aktuelle Stand aller Spielklassen der Lorcana-Teamliga.",
	},
	"/kalender": {
		Title:       "Kalender · Inkwell",
		Description: "Alle Spieltage und Matches der Lorcana-Teamliga, mit Ergebnissen und Streams.",
	},
	"/teamuebersicht": {
		Title:       "Teams · Inkwell",
		Description: "Alle Teams der Lorcana-Teamliga nach Spielklassen, mit Kader und Bilanz.",
	},
	"/players": {
		Title:       "Spieler · Inkwell",
		Description: "Alle Spielerinnen und Spieler der Lorcana-Teamliga, nach Name und Team durchsuchbar.",
	},
	"/statistik": {
		Title:       "Statistik · Inkwell",
		Description: "Win-Raten der Ink-Kombinationen und Overtime-Quote je Spieltag in der Lorcana-Teamliga.",
	},
	"/ranking": {
		Title:       "ELO-Ranking · Inkwell",
		Description: "Die ELO-Wertung aller Spielerinnen und Spieler der Lorcana-Teamliga, nach Spielklassen.",
	},
	"/news": {
		Title:       "News · Inkwell",
		Description: "Neuigkeiten der Lorcana-Teamliga und die Ergebnisse jedes Spieltags im Überblick.",
	},
	"/rueckblick": {
		Title:       "Saisonrückblick · Inkwell",
		Description: "Meister, Tabellenführer, beste Spielerinnen und Spieler und die Zahlen einer Saison der Lorcana-Teamliga.",
	},
	"/regelwerk": {
		Title:       "Regelwerk · Inkwell",
		Description: "Die Regeln der Lorcana-Teamliga: Teams, Spieltage, Matches, Decklisten und Wertung.",
	},
	"/mitmachen": {
		Title:       "Mitmachen · Inkwell",
		Description: "So kommt dein Team in die Lorcana-Teamliga.",
	},
	"/ueber-uns": {
		Title:       "Über uns · Inkwell",
		Description: "Wer hinter der Lorcana-Teamliga und Inkwell steht.",
	},
	"/partner": {
		Title:       "Partner · Inkwell",
		Description: "Die Partner der Lorcana-Teamliga.",
	},
	"/mediakit": {
		Title:       "Mediakit · Inkwell",
		Description: "Logos, Zahlen und Kontakt für Presse und Partner der Lorcana-Teamliga.",
	},
	"/impressum": {
		Title:       "Impressum · Inkwell",
		Description: "Impressum von Inkwell.",
	},
	"/datenschutz": {
		Title:       "Datenschutz · Inkwell",
		Description: "Wie Inkwell mit personenbezogenen Daten umgeht.",
	},
	"/set-champs": {
		Title:       "Set Champs · Inkwell",
		Description: "Die Set-Meisterschaften der Stores: kommende Termine und die Sieger des aktuellen Sets.",
	},
	"/set-champs/ergebnisse": {
		Title:       "Set Champs: Ergebnisse · Inkwell",
		Description: "Die Top 8 jeder Set-Meisterschaft, nach Set und Ort durchsuchbar.",
	},
	"/set-champs/rangliste": {
		Title:       "Set Champs: Rangliste · Inkwell",
		Description: "Wer bei den Set-Meisterschaften am weitesten kam: Punkte für jede Top-8-Platzierung, je Set und gesamt.",
	},
	"/gewinnspiel": {
		Title:       "Gewinnspiele · Inkwell",
		Description: "Laufende und vergangene Gewinnspiele der Lorcana-Teamliga.",
	},
	"/sponsoren": {
		Title:       "Sponsoren · Inkwell",
		Description: "Die Sponsoren, die die Lorcana-Teamliga möglich machen.",
	},
	"/decklisten": {
		Title:       "Decklisten · Inkwell",
		Description: "Alle gespielten Decks der Lorcana-Teamliga, nach Inks, Team, Spieltag und Spielklasse filterbar.",
	},
	"/qualifikation": {
		Title:       "Qualifikation · Inkwell",
		Description: "Das Qualifikationsturnier der Lorcana-Teamliga: Termine, Modus und die angemeldeten Teams.",
	},
	"/qualifikation/anmelden": {
		Title:       "Team anmelden · Inkwell",
		Description: "Meldet euer Team mit Kader zum Qualifikationsturnier der Lorcana-Teamliga an.",
	},
	"/quali-turnier": {
		Title:       "Quali-Turnier live · Inkwell",
		Description: "Tabelle, Paarungen und Rundentimer des laufenden Qualifikationsturniers.",
	},
	"/quali-turnier/decklisten": {
		Title:       "Quali-Decklisten · Inkwell",
		Description: "Die Decks aller Teams des Qualifikationsturniers, öffentlich nach dem Turnier.",
	},
}

// pageTitles looks up the head of a match, team, player or deck page; *api.API implements it.
type pageTitles interface {
	MatchTitle(r *http.Request, id int64) (title, description string, ok bool, err error)
	DeckTitle(r *http.Request, id int64) (title, description string, ok bool, err error)
	TeamTitle(r *http.Request, slug string) (title, description string, ok bool, err error)
	NewsTitle(r *http.Request, slug string) (title, description string, ok bool, err error)
	PlayerTitle(r *http.Request, slug string) (title, description, canonical string, ok bool, err error)
}

var headTemplate = template.Must(template.New("head").Parse(`<title>{{.Title}}</title>
    <meta name="csp-nonce" content="{{.Nonce}}" />
    <meta name="description" content="{{.Description}}" />{{if .URL}}
    <link rel="canonical" href="{{.URL}}" />{{end}}
    <meta property="og:type" content="website" />
    <meta property="og:site_name" content="Inkwell" />
    <meta property="og:locale" content="de_DE" />
    <meta property="og:title" content="{{.Title}}" />
    <meta property="og:description" content="{{.Description}}" />
    {{- if .URL}}
    <meta property="og:url" content="{{.URL}}" />{{end}}`))

// spa serves the built frontend; unknown paths get index.html so client-side routes work on reload.
// Missing assets stay 404, so a tab still holding an old build's chunk names fails loudly.
type spa struct {
	dir       string
	publicURL string
	lookup    pageTitles
	views     viewCounter
	setChamps bool
}

// oldLinks are the original site's pages with a token in the path. Ours carry
// it after the #.
var oldLinks = []string{"passwort-reset", "account-signup", "manager-signup", "roster", "r", "caster", "judge-test"}

// oldLink is the kind of an original site's link. Its visitor is redirected
// (web/src/routes/OldLink.tsx), so the token is in no further request, neither
// as the path nor as the Referer. It takes the path uncleaned: an encoded
// "/.." after the token would otherwise hide it. The original's routes ignored
// case.
func oldLink(path string) (string, bool) {
	kind, token, _ := strings.Cut(strings.Trim(path, "/"), "/")
	kind = strings.ToLower(kind)
	return kind, token != "" && slices.Contains(oldLinks, kind)
}

// viewCounter counts a page view; *api.Views implements it.
type viewCounter interface {
	Count(r *http.Request, path string)
}

func (s *spa) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if kind, ok := oldLink(r.URL.Path); ok {
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, "/alter-link/"+kind, http.StatusFound)
		return
	}
	clean := path.Clean("/" + r.URL.Path)
	name := filepath.Join(s.dir, filepath.FromSlash(clean))
	isAsset := strings.HasPrefix(clean, "/assets/")
	if clean != "/index.html" {
		if info, err := os.Stat(name); err == nil && !info.IsDir() {
			if isAsset {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeFile(w, r, name)
			return
		}
	}
	if isAsset {
		http.NotFound(w, r)
		return
	}
	s.index(w, r, clean)
}

// index is read per request rather than cached, so a rebuilt frontend is picked up
// without a restart; the file is small.
func (s *spa) index(w http.ResponseWriter, r *http.Request, clean string) {
	page, err := os.ReadFile(filepath.Join(s.dir, "index.html"))
	if err != nil {
		log.Printf("spa: %v", err)
		http.Error(w, "frontend not built", http.StatusServiceUnavailable)
		return
	}
	// Unknown paths get no canonical URL, so crawlers aren't invited to index them.
	meta, url, counted := defaultMeta, "", ""
	if m, canonical, ok := s.page(r, clean); ok {
		meta, url, counted = m, s.publicURL+canonical, canonical
	}
	nonce := base64.RawURLEncoding.EncodeToString(randomBytes(16))
	var head bytes.Buffer
	err = headTemplate.Execute(&head, struct {
		pageMeta
		URL   string
		Nonce string
	}{meta, url, nonce})
	if err != nil {
		log.Printf("spa: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Security-Policy", contentSecurityPolicy(nonce))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(spliceHead(page, head.Bytes()))
	// Only pages the server knows are counted: an unknown path is the SPA's
	// not-found page.
	if counted != "" && r.Method == http.MethodGet && s.views != nil {
		s.views.Count(r, counted)
	}
}

func (s *spa) page(r *http.Request, clean string) (pageMeta, string, bool) {
	if clean == "/" {
		return defaultMeta, clean, true
	}
	if !s.setChamps && (clean == "/set-champs" || strings.HasPrefix(clean, "/set-champs/")) {
		return pageMeta{}, "", false
	}
	if m, ok := pageMetas[clean]; ok {
		return m, clean, true
	}
	return s.lookupMeta(r, clean)
}

// knownPage is the canonical path of a page the server knows, for the view
// beacon: counting only those keeps one client from filling a day's paths.
func (s *spa) knownPage(r *http.Request, p string) (string, bool) {
	_, canonical, ok := s.page(r, p)
	return canonical, ok
}

// lookupMeta is the head of /match/{id}, /deck/{id}, /team/{slug} or /player/{slug} for one
// that exists, with the page's canonical path: a player reached by an alias has its own.
// A failed lookup only costs the page its specific title, so it is logged and the default used.
func (s *spa) lookupMeta(r *http.Request, clean string) (pageMeta, string, bool) {
	if s.lookup == nil {
		return pageMeta{}, "", false
	}
	var title, description string
	canonical := clean
	var ok bool
	var err error
	if rest, found := strings.CutPrefix(clean, "/match/"); found {
		id, valid := pageID(rest)
		if !valid {
			return pageMeta{}, "", false
		}
		title, description, ok, err = s.lookup.MatchTitle(r, id)
	} else if rest, found := strings.CutPrefix(clean, "/deck/"); found {
		id, valid := pageID(rest)
		if !valid {
			return pageMeta{}, "", false
		}
		title, description, ok, err = s.lookup.DeckTitle(r, id)
	} else if rest, found := strings.CutPrefix(clean, "/team/"); found && isSlug(rest) {
		title, description, ok, err = s.lookup.TeamTitle(r, rest)
	} else if rest, found := strings.CutPrefix(clean, "/news/"); found && isSlug(rest) {
		title, description, ok, err = s.lookup.NewsTitle(r, rest)
	} else if rest, found := strings.CutPrefix(clean, "/player/"); found && isSlug(rest) {
		var slug string
		title, description, slug, ok, err = s.lookup.PlayerTitle(r, rest)
		canonical = "/player/" + slug
	} else if kind, slug, found := extrasPage(clean); found {
		et, has := s.lookup.(extrasTitles)
		if !has {
			return pageMeta{}, "", false
		}
		if kind == "sponsor" {
			title, description, ok, err = et.SponsorTitle(r, slug)
		} else {
			title, description, ok, err = et.ContestTitle(r, slug)
		}
	} else {
		return pageMeta{}, "", false
	}
	if err != nil {
		log.Printf("spa: %s: %v", clean, err)
	}
	if !ok {
		return pageMeta{}, "", false
	}
	return pageMeta{Title: title + " · Inkwell", Description: description}, canonical, true
}

// extrasTitles looks up the head of a sponsor or contest page.
type extrasTitles interface {
	SponsorTitle(r *http.Request, slug string) (title, description string, ok bool, err error)
	ContestTitle(r *http.Request, slug string) (title, description string, ok bool, err error)
}

// extrasPage is the kind ("sponsor" or "contest") and slug of a sponsor or
// contest page; /gewinnspiel/versand is the winners' form, not a contest.
func extrasPage(clean string) (string, string, bool) {
	if rest, found := strings.CutPrefix(clean, "/sponsoren/"); found && isSlug(rest) {
		return "sponsor", rest, true
	}
	if rest, found := strings.CutPrefix(clean, "/gewinnspiel/"); found && isSlug(rest) && rest != "versand" {
		return "contest", rest, true
	}
	return "", "", false
}

// pageID accepts a positive id written without leading zeros, so a page has one URL.
func pageID(s string) (int64, bool) {
	id, err := strconv.ParseInt(s, 10, 64)
	return id, err == nil && id > 0 && strconv.FormatInt(id, 10) == s
}

// isSlug accepts the lowercase-kebab slugs of teams and players.
func isSlug(s string) bool {
	if s == "" || len(s) > 100 {
		return false
	}
	for _, c := range s {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

// spliceHead replaces the build's static <title> with the per-route head, or
// adds it before </head> if the build has no title.
func spliceHead(page, head []byte) []byte {
	if start := bytes.Index(page, []byte("<title>")); start >= 0 {
		if end := bytes.Index(page[start:], []byte("</title>")); end >= 0 {
			end += start + len("</title>")
			return concat(page[:start], head, page[end:])
		}
	}
	if i := bytes.Index(page, []byte("</head>")); i >= 0 {
		return concat(page[:i], head, []byte("\n  "), page[i:])
	}
	return page
}

func concat(parts ...[]byte) []byte {
	return bytes.Join(parts, nil)
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}
