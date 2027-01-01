package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"inkwell/internal/demo"
	"inkwell/internal/jobs"
	"inkwell/internal/mail"
	"inkwell/internal/secretbox"
	"inkwell/internal/settings"
	"inkwell/internal/store"
	"inkwell/internal/twitch"
)

type API struct {
	store     *store.Store
	publicURL string
	build     string
	mux       *http.ServeMux
	// Sends password reset mails; mail.Off until WithMail.
	mail mail.Sender
	// The session cookie is Secure (and __Host-) when the public URL is https.
	secure bool
	limits limits
	now    func() time.Time
	// Reads the original site's calendar for /admin/spieltage; nil: off.
	originalCalendar CalendarFetcher
	// Holds uploads/ (team logos); "": uploads are off.
	dataDir  string
	views    *Views
	viewPage func(r *http.Request, path string) (string, bool)
	hub      *roomHub
	// Seals the Twitch tokens; nil: INKWELL_SECRET_KEY unset, Twitch off.
	secrets *secretbox.Box
	// The env file's Twitch app (TWITCH_CLIENT_ID/SECRET), or nil; one stored
	// in the settings takes its place (twitchClient).
	twitch *twitch.Client
	// The integrations an admin sets up (/admin/integrationen); nil: only
	// the env file's values, nothing to edit.
	settings *settings.Settings
	// Runs the background jobs; nil in tests that don't need them.
	jobs *jobs.Scheduler
	// Offers a demo database's logins; false wherever SEED is unset.
	demoLogins bool
	// The Season 4 demo; nil wherever SEED isn't season-4.
	demo *demo.Keeper
	// Off unless SET_CHAMPS=on: the results are typed in by hand, and the
	// area stays closed until an import keeps them complete.
	setChamps bool
}

// New serves /api/ and /calendar.ics; publicURL is the site's base URL for links
// in the calendar and in mails.
func New(s *store.Store, publicURL string) *API {
	a := &API{
		store:     s,
		publicURL: publicURL,
		build:     strconv.FormatInt(time.Now().UnixNano(), 36),
		mux:       http.NewServeMux(),
		mail:      mail.Off{},
		secure:    strings.HasPrefix(publicURL, "https://"),
		now:       time.Now,
		views:     NewViews(s),
	}
	a.hub = newRoomHub(s.Room, func() time.Time { return a.now() })
	a.hub.loadDuel = s.DuelRoom
	a.mux.Handle("GET /api/auth/me", handlerFunc(a.me))
	a.mux.Handle("POST /api/auth/login", a.mutation(a.login))
	a.mux.Handle("POST /api/auth/logout", a.mutation(a.logout))
	a.mux.Handle("POST /api/auth/password", a.authed("", a.mutation(a.changePassword)))
	a.mux.Handle("GET /api/auth/export", a.authed("", a.accountExport))
	a.mux.Handle("POST /api/auth/reset-request", a.mutation(a.resetRequest))
	a.mux.Handle("POST /api/auth/link", a.mutation(a.link))
	a.mux.Handle("POST /api/auth/reset", a.mutation(a.useLink(store.TokenReset)))
	a.mux.Handle("POST /api/auth/signup", a.mutation(a.useLink(store.TokenInvite)))
	a.routeAdmin()
	a.routeManager()
	a.routeRoom()
	a.routeDuel()
	a.routeMatchTimer()
	a.routeJudge()
	a.routeJudgeTest()
	a.routeStreamer()
	a.routeCasters()
	a.routeTwitch()
	a.routeSetChamps()
	a.routeSponsors()
	a.routeRecruit()
	a.routeQuali()
	a.mux.Handle("GET /api/table/{division}", a.cached(handlerFunc(a.table)))
	a.mux.Handle("GET /api/public/postseason", a.cached(handlerFunc(a.postseason)))
	a.mux.Handle("GET /api/public/matches", a.cached(handlerFunc(a.matches)))
	a.mux.Handle("GET /api/public/match/{id}", a.cached(handlerFunc(a.match)))
	a.mux.Handle("GET /api/teams", a.cached(handlerFunc(a.teams)))
	a.mux.Handle("GET /api/public/team/{slug}", a.cached(handlerFunc(a.team)))
	a.mux.Handle("GET /api/players/index", a.cached(handlerFunc(a.players)))
	a.mux.Handle("GET /api/player/{slug}", a.cached(handlerFunc(a.player)))
	a.mux.Handle("GET /api/public/decks", a.cached(handlerFunc(a.decks)))
	a.mux.Handle("GET /api/public/deck/{id}/pdf", a.cached(handlerFunc(a.deckPDF)))
	a.mux.Handle("GET /api/public/deck/{id}", a.cached(handlerFunc(a.deck)))
	a.mux.Handle("GET /api/public/decklists-status", handlerFunc(a.decklistsStatus))
	a.mux.Handle("GET /api/public/elo", a.cached(handlerFunc(a.eloRanking)))
	a.mux.Handle("GET /api/public/stats", a.cached(handlerFunc(a.stats)))
	a.mux.Handle("GET /api/public/news", handlerFunc(a.news))
	a.mux.Handle("GET /api/public/news/{slug}", handlerFunc(a.newsPostPage))
	a.mux.Handle("GET /api/public/page/{slug}", a.cached(handlerFunc(a.page)))
	a.mux.Handle("GET /api/public/recap", a.cached(handlerFunc(a.recap)))
	a.mux.Handle("GET /api/public/calendar-events", a.cached(handlerFunc(a.calendarEvents)))
	a.mux.Handle("GET /api/public/site", handlerFunc(a.site))
	a.mux.Handle("GET /api/public/demo", handlerFunc(a.demoStatus))
	a.mux.Handle("POST /api/admin/demo/reset", a.authed("admin", a.mutation(a.adminResetDemo)))
	a.mux.Handle("POST /api/public/view", a.mutation(a.view))
	a.mux.Handle("POST /api/public/contact", a.mutationUpTo(contactBodyLimit, a.contact))
	a.mux.Handle("GET /calendar.ics", a.cached(handlerFunc(a.calendar)))
	a.mux.Handle("GET /api/", handlerFunc(unknownPath))
	return a
}

func unknownPath(http.ResponseWriter, *http.Request) error {
	return NotFound("Unbekannter API-Pfad")
}

// WithClock replaces time.Now for the API (the e2e build's fixed clock).
func (a *API) WithClock(now func() time.Time) *API {
	a.now = now
	return a
}

func (a *API) WithSetChamps() *API {
	a.setChamps = true
	return a
}

// WithSecrets turns on what needs INKWELL_SECRET_KEY: the Twitch tokens.
func (a *API) WithSecrets(b *secretbox.Box) *API {
	a.secrets = b
	return a
}

// WithSettings turns on /admin/integrationen; the mail sender and Discord
// webhooks the server uses read the same settings.
func (a *API) WithSettings(s *settings.Settings) *API {
	a.settings = s
	return a
}

// WithMail sets how password reset mails are sent.
func (a *API) WithMail(m mail.Sender) *API {
	a.mail = m
	return a
}

// Close ends the draft rooms' event streams, which would otherwise keep a
// graceful shutdown waiting.
func (a *API) Close() { a.hub.Close() }

func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) { a.mux.ServeHTTP(w, r) }
