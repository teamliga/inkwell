package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"inkwell/internal/api"
	"inkwell/internal/cards"
	"inkwell/internal/importer"
	"inkwell/internal/jobs"
	"inkwell/internal/mail"
	"inkwell/internal/notify"
	"inkwell/internal/secretbox"
	"inkwell/internal/settings"
	"inkwell/internal/store"
	"inkwell/internal/twitch"
)

type config struct {
	dataDir   string
	webDir    string
	port      string
	publicURL string
	// Where cards are synced from: the Lorcast API, or a directory like testdata/lorcast.
	lorcast  string
	cardSync bool
	// SET_CHAMPS=on opens the Set Champs area (api.WithSetChamps).
	setChamps bool
	// Where /admin/spieltage reads the original site's calendar: its URL, a
	// directory recorded with import --record, or "off".
	original string
	// How password reset mails go out; nil is mail.Off.
	mail mail.Sender
	// From INKWELL_SECRET_KEY; nil turns Twitch and stored passwords and webhooks off.
	secrets *secretbox.Box
	// From TWITCH_CLIENT_ID/TWITCH_CLIENT_SECRET, only with secrets; nil turns Twitch off.
	twitch *twitch.Client
	// Invited as the first admin when the database has no accounts yet.
	bootstrapEmail string
	// From SEED: "demo" and "season-4" offer a demo database's logins, and
	// "season-4" its reset.
	seed string
	// Where commands print their results; nil is stdout.
	out io.Writer
	// Counts page views; nil gives the API its own, which nothing flushes on shutdown.
	views *api.Views
	// The server routes runs in, which ends the draft rooms' event streams
	// when it shuts down; nil in tests.
	server *http.Server
	// Where the nightly backups go (BACKUP_DIR, default DATA_DIR/backups).
	backupDir string
	// Whether RESTIC_REPOSITORY names a place for the nightly copy off the host.
	offsite bool
	// From DISCORD_WEBHOOK_URL; nil turns the Discord posts off.
	discord *notify.Discord
	// The integrations stored in /admin/integrationen over the env file's
	// mail, discord and twitch; nil in tests that don't need them.
	settings *settings.Settings
	// The background jobs; nil in tests.
	jobs *jobs.Scheduler
	// The server's time; nil is time.Now (clock.go).
	now func() time.Time
}

func (c config) stdout() io.Writer {
	if c.out == nil {
		return os.Stdout
	}
	return c.out
}

func (c config) userAgent() string { return "Inkwell (+" + c.publicURL + ")" }

func (c config) importerUserAgent() string { return "Inkwell importer (+" + c.publicURL + ")" }

func (c config) images(st *store.Store) *cards.Images {
	return &cards.Images{Dir: filepath.Join(c.dataDir, "cache", "cards"), Store: st, UserAgent: c.userAgent()}
}

func main() {
	cfg := config{
		dataDir:   envOr("DATA_DIR", "data"),
		webDir:    envOr("WEB_DIR", "web/dist"),
		port:      envOr("PORT", "8080"),
		publicURL: strings.TrimRight(envOr("PUBLIC_URL", "http://localhost:"+envOr("PORT", "8080")), "/"),
		lorcast:   envOr("LORCAST_URL", "https://api.lorcast.com/v0"),
		original:  envOr("ORIGINAL_URL", originalSite),
		cardSync:  os.Getenv("CARD_SYNC") != "off",
		setChamps: os.Getenv("SET_CHAMPS") == "on",

		bootstrapEmail: os.Getenv("ADMIN_BOOTSTRAP_EMAIL"),
		seed:           os.Getenv("SEED"),
		now:            clock(),
		discord:        notify.NewDiscord(os.Getenv("DISCORD_WEBHOOK_URL")),
	}
	cfg.backupDir = envOr("BACKUP_DIR", filepath.Join(cfg.dataDir, "backups"))
	cfg.offsite = os.Getenv("RESTIC_REPOSITORY") != ""
	mailer, err := mail.FromEnv(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	cfg.mail = mailer
	if cfg.secrets, err = secretbox.FromKey(os.Getenv("INKWELL_SECRET_KEY")); err != nil {
		log.Fatal(err)
	}
	cfg.twitch = twitchFromEnv(os.Getenv, cfg.secrets)
	if err := os.MkdirAll(cfg.dataDir, 0o755); err != nil {
		log.Fatal(err)
	}
	st, err := store.Open(filepath.Join(cfg.dataDir, "inkwell.db"), store.BackupBeforeMigrating(cfg.backupDir))
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()
	cfg.settings = &settings.Settings{Store: st, Secrets: cfg.secrets, EnvMail: cfg.mail, EnvDiscord: os.Getenv("DISCORD_WEBHOOK_URL")}

	if len(os.Args) > 1 {
		if err := runCommand(st, cfg, os.Args[1:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := seedOnStart(context.Background(), st, cfg.seed); err != nil {
		log.Fatal(err)
	}
	// The demo brings its own admin, and only an empty database becomes one.
	if cfg.seed != seedSeason4 {
		if err := bootstrapAdmin(context.Background(), st, cfg); err != nil {
			log.Fatal(err)
		}
	}
	switch cfg.mail.(type) {
	case mail.Off:
		log.Printf("mail from the env file is off (SMTP_HOST unset); an admin can set up a server in /admin/integrationen")
	case mail.Log:
		log.Printf("MAIL_LOG=1: mails are written to this log, not sent, unless an admin sets up a server in /admin/integrationen")
	}
	if cfg.secrets == nil {
		log.Printf("INKWELL_SECRET_KEY unset: Twitch and stored passwords and webhooks are off")
	}
	// From here on, mails and Discord posts follow /admin/integrationen.
	cfg.mail = settings.Mailer{Settings: cfg.settings}

	cfg.views = api.NewViews(st)
	images := cfg.images(st)
	cfg.jobs = backgroundJobs(st, cfg, images)
	httpSrv := &http.Server{
		Addr:              ":" + cfg.port,
		ReadHeaderTimeout: 10 * time.Second,
	}
	cfg.server = httpSrv
	httpSrv.Handler = routes(st, cfg, images)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go cfg.jobs.Run(ctx)
	go cfg.views.Run(ctx)
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			log.Printf("shutdown: %v", err)
		}
	}()

	log.Printf("listening on %s", httpSrv.Addr)
	if err := httpSrv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-drained
	if err := cfg.views.Flush(context.Background()); err != nil {
		log.Printf("page views: %v", err)
	}
}

func runCommand(st *store.Store, cfg config, args []string) error {
	switch args[0] {
	case "seed":
		return seedCommand(st, args[1:])
	case "cards-sync":
		return cardsSyncCommand(st, cfg, args[1:])
	case "import":
		return importCommand(st, cfg, args[1:])
	case "alias":
		return aliasCommand(st, cfg, args[1:])
	case "account":
		return accountCommand(st, cfg, args[1:])
	default:
		return fmt.Errorf("unknown command %q (known: seed, cards-sync, import, alias, account)", args[0])
	}
}

const originalSite = "https://luminariteamliga.de"

// originalSource is the original site for the calendar import, nil when off.
func (c config) originalSource() importer.Source {
	switch {
	case c.original == "" || c.original == "off":
		return nil
	case strings.HasPrefix(c.original, "http://") || strings.HasPrefix(c.original, "https://"):
		return importer.NewHTTP(c.original, c.importerUserAgent())
	}
	return importer.NewDir(c.original)
}

// twitchFromEnv needs the secret key too, which seals the channels' tokens.
func twitchFromEnv(getenv func(string) string, secrets *secretbox.Box) *twitch.Client {
	id, secret := getenv("TWITCH_CLIENT_ID"), getenv("TWITCH_CLIENT_SECRET")
	if id == "" || secret == "" || secrets == nil {
		return nil
	}
	return &twitch.Client{ClientID: id, ClientSecret: secret}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func routes(st *store.Store, cfg config, images *cards.Images) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := st.Healthy(r.Context()); err != nil {
			if r.Context().Err() == nil {
				log.Printf("healthz: %v", err)
			}
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ok"))
	})
	a := api.New(st, cfg.publicURL).WithDataDir(cfg.dataDir)
	if cfg.now != nil {
		a.WithClock(cfg.now)
	}
	if cfg.mail != nil {
		a.WithMail(cfg.mail)
	}
	if cfg.settings != nil {
		a.WithSettings(cfg.settings)
	}
	if cfg.secrets != nil {
		a.WithSecrets(cfg.secrets)
	}
	if cfg.twitch != nil {
		a.WithTwitch(cfg.twitch)
	}
	switch cfg.seed {
	case "demo":
		a.WithDemoLogins()
	case seedSeason4:
		if cfg.jobs != nil {
			k := demoKeeper(st)
			k.Jobs, k.Done = cfg.jobs, a.DemoReset
			cfg.jobs.Add(k.Job())
			a.WithDemo(k)
		}
	}
	if cfg.server != nil {
		cfg.server.RegisterOnShutdown(a.Close)
	}
	if cfg.jobs != nil {
		apiJobs(cfg.jobs, st, a)
	}
	if cfg.setChamps {
		a.WithSetChamps()
	}
	pages := &spa{dir: cfg.webDir, publicURL: cfg.publicURL, lookup: a, setChamps: cfg.setChamps}
	if cfg.views != nil {
		a.WithViews(cfg.views, pages.knownPage)
	}
	if src := cfg.originalSource(); src != nil {
		a.WithOriginalCalendar(func(ctx context.Context, season int) (*api.OriginalCalendar, error) {
			c, err := importer.FetchCalendar(ctx, src, season)
			if err != nil {
				return nil, err
			}
			return &api.OriginalCalendar{Season: c.Season, Seasons: c.Seasons, Matchdays: c.Matchdays}, nil
		})
	}
	search := &seo{publicURL: cfg.publicURL, sources: sitemapSources(st, cfg.setChamps)}
	mux.HandleFunc("GET /robots.txt", search.robots)
	mux.HandleFunc("GET /sitemap.xml", search.sitemap)
	mux.Handle("/api/", a)
	mux.Handle("GET /calendar.ics", a)
	mux.Handle("GET /media/cards/{id}", images)
	mux.Handle("GET /media/teams/{slug}", a)
	mux.Handle("GET /media/players/{slug}", a)
	mux.Handle("GET /media/streamers/{slug}", a)
	mux.Handle("GET /media/sponsors/{slug}", a)
	pages.views = a.Views()
	mux.Handle("/", pages)
	return secureHeaders(compress(mux))
}

// Only 'self': third-party content (card images) must be proxied through our
// origin rather than allowed here. The style nonce is for the <style> elements
// Radix injects at runtime (scroll lock); see spa.go.
func contentSecurityPolicy(styleNonce string) string {
	style := "style-src 'self'"
	if styleNonce != "" {
		style += " 'nonce-" + styleNonce + "'"
	}
	return "default-src 'self'; script-src 'self'; " + style + "; " +
		"img-src 'self' data: blob:; font-src 'self'; connect-src 'self'; object-src 'none'; " +
		"base-uri 'self'; form-action 'self'; frame-ancestors 'self'"
}

func secureHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr := w.Header()
		hdr.Set("Content-Security-Policy", contentSecurityPolicy(""))
		hdr.Set("X-Content-Type-Options", "nosniff")
		hdr.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		hdr.Set("X-Frame-Options", "SAMEORIGIN")
		h.ServeHTTP(w, r)
	})
}
