package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"inkwell/internal/mail"
	"inkwell/internal/secretbox"
	"inkwell/internal/settings"
)

type integrationsResp struct {
	SecretKey bool `json:"secretKey"`
	Mail      struct {
		Source, Host, Port, User, From string
		HasPassword                    bool    `json:"hasPassword"`
		Error                          *string `json:"error"`
	} `json:"mail"`
	Discord struct {
		Source string          `json:"source"`
		Hooks  map[string]bool `json:"hooks"`
		Env    bool            `json:"env"`
	} `json:"discord"`
}

func integrationsAPI(t *testing.T, withKey bool) (*API, *settings.Settings, []string) {
	t.Helper()
	a, s := newTestAPI(t)
	cfg := &settings.Settings{Store: s, EnvMail: mail.Log{}, EnvDiscord: ""}
	if withKey {
		box, err := secretbox.FromKey(strings.Repeat("cd", 32))
		if err != nil {
			t.Fatal(err)
		}
		cfg.Secrets = box
	}
	a.WithSettings(cfg).WithMail(settings.Mailer{Settings: cfg})
	_, session := loggedIn(t, s, "admin@example.org", "admin")
	return a, cfg, cookieOf(session)
}

func TestIntegrationsMail(t *testing.T) {
	a, cfg, admin := integrationsAPI(t, true)
	_, mgr := loggedIn(t, cfg.Store, "m@example.org", "manager")
	wantStatus(t, get(t, a, "/api/admin/integrations", cookieOf(mgr)...), http.StatusForbidden, "forbidden")

	got := decode[integrationsResp](t, get(t, a, "/api/admin/integrations", admin...).Body.Bytes())
	if !got.SecretKey || got.Mail.Source != "log" || got.Discord.Source != "off" {
		t.Fatalf("before %+v", got)
	}

	for body, field := range map[string]string{
		`{"host":"","from":"liga@example.org"}`:                     "host",
		`{"host":"smtp.example.org","port":"0","from":"a@b.de"}`:    "port",
		`{"host":"smtp.example.org","from":"keine Adresse"}`:        "from",
		`{"host":"smtp.example.org:587","from":"liga@example.org"}`: "host",
	} {
		rec := post(t, a, "/api/admin/integrations/mail", body, admin...)
		wantStatus(t, rec, http.StatusBadRequest, "bad_request")
		if !strings.Contains(rec.Body.String(), `"field":"`+field+`"`) {
			t.Errorf("%s: %s", body, rec.Body)
		}
	}

	rec := post(t, a, "/api/admin/integrations/mail",
		`{"host":"smtp.example.org","user":"liga","from":"Liga <liga@example.org>","password":"s3cret-pass"}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	got = decode[integrationsResp](t, rec.Body.Bytes())
	if got.Mail.Source != "settings" || got.Mail.Port != "587" || got.Mail.From != `"Liga" <liga@example.org>` || !got.Mail.HasPassword {
		t.Fatalf("saved %+v", got.Mail)
	}
	if strings.Contains(rec.Body.String(), "s3cret") {
		t.Fatalf("the password came back: %s", rec.Body)
	}
	ctx := context.Background()
	snd, err := cfg.MailSender(ctx)
	if smtp, ok := snd.(mail.SMTP); err != nil || !ok || smtp.Pass != "s3cret-pass" || smtp.Host != "smtp.example.org" {
		t.Fatalf("sender %#v %v", snd, err)
	}
	if strings.Contains(sqlString(t, cfg.Store, "SELECT CAST(secret AS TEXT) FROM settings WHERE key = 'mail'"), "s3cret") ||
		strings.Contains(sqlString(t, cfg.Store, "SELECT group_concat(detail) FROM audit_log"), "s3cret") {
		t.Fatal("the password is stored or audited in plaintext")
	}
	if e := hasAudit(t, cfg.Store, "settings.save"); e == nil {
		t.Fatal("no settings.save audit")
	}

	// Saving without a password keeps it.
	wantStatus(t, post(t, a, "/api/admin/integrations/mail", `{"host":"mail.example.org","port":"465","from":"liga@example.org"}`, admin...), http.StatusOK, "")
	if snd, _ := cfg.MailSender(ctx); snd.(mail.SMTP).Pass != "s3cret-pass" || snd.(mail.SMTP).Port != "465" {
		t.Fatalf("kept %#v", snd)
	}
	if !mail.On(ctx, a.mail) {
		t.Fatal("mail is off with a server stored")
	}

	rec = post(t, a, "/api/admin/integrations/mail/reset", `{}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	if got := decode[integrationsResp](t, rec.Body.Bytes()); got.Mail.Source != "log" {
		t.Fatalf("after reset %+v", got.Mail)
	}
	if snd, _ := cfg.MailSender(ctx); snd != (mail.Log{}) {
		t.Fatalf("after reset %#v", snd)
	}
}

func TestIntegrationsNeedTheKeyForSecrets(t *testing.T) {
	a, cfg, admin := integrationsAPI(t, false)
	cfg.EnvMail = mail.Off{}
	if mail.On(context.Background(), a.mail) {
		t.Fatal("mail on with nothing set up")
	}
	wantStatus(t, post(t, a, "/api/admin/integrations/mail/test", `{}`, admin...), http.StatusConflict, "conflict")
	rec := post(t, a, "/api/admin/integrations/mail", `{"host":"smtp.example.org","from":"liga@example.org","password":"x"}`, admin...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), "INKWELL_SECRET_KEY") {
		t.Errorf("no key: %s", rec.Body)
	}
	// A server without a login needs no secret.
	wantStatus(t, post(t, a, "/api/admin/integrations/mail", `{"host":"relay.example.org","from":"liga@example.org"}`, admin...), http.StatusOK, "")
	wantStatus(t, post(t, a, "/api/admin/integrations/discord", `{"hooks":{"default":"https://discord.com/api/webhooks/1/abc"}}`, admin...),
		http.StatusConflict, "conflict")
}

func TestIntegrationsDiscord(t *testing.T) {
	a, cfg, admin := integrationsAPI(t, true)
	cfg.EnvDiscord = "https://discord.com/api/webhooks/9/env"
	ctx := context.Background()
	if h := cfg.Webhook(ctx, settings.DiscordNews); h == nil || h.URL != cfg.EnvDiscord {
		t.Fatalf("env hook %+v", h)
	}
	for _, bad := range []string{"http://discord.com/api/webhooks/1/a", "https://evil.example/api/webhooks/1/a", "https://discord.com/channels/1"} {
		rec := post(t, a, "/api/admin/integrations/discord", `{"hooks":{"results":"`+bad+`"}}`, admin...)
		wantStatus(t, rec, http.StatusBadRequest, "bad_request")
	}
	wantStatus(t, post(t, a, "/api/admin/integrations/discord", `{"hooks":{"later":"https://discord.com/api/webhooks/1/a"}}`, admin...),
		http.StatusBadRequest, "bad_request")

	rec := post(t, a, "/api/admin/integrations/discord",
		`{"hooks":{"default":"https://discord.com/api/webhooks/1/all","results":"https://discord.com/api/webhooks/2/res"}}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	got := decode[integrationsResp](t, rec.Body.Bytes())
	if got.Discord.Source != "settings" || !got.Discord.Hooks["default"] || !got.Discord.Hooks["results"] || got.Discord.Hooks["news"] || !got.Discord.Env {
		t.Fatalf("saved %+v", got.Discord)
	}
	if strings.Contains(rec.Body.String(), "webhooks/") {
		t.Fatalf("a webhook URL came back: %s", rec.Body)
	}
	if h := cfg.Webhook(ctx, settings.DiscordResults); h.URL != "https://discord.com/api/webhooks/2/res" {
		t.Errorf("results go to %s", h.URL)
	}
	if h := cfg.Webhook(ctx, settings.DiscordStreams); h.URL != "https://discord.com/api/webhooks/1/all" {
		t.Errorf("streams go to %s", h.URL)
	}

	// Calls for a judge aren't public: only their own webhook gets them.
	if h := cfg.Webhook(ctx, settings.DiscordJudges); h != nil {
		t.Errorf("calls for a judge go to %s", h.URL)
	}
	wantStatus(t, post(t, a, "/api/admin/integrations/discord", `{"hooks":{"judges":"https://discord.com/api/webhooks/3/jud"}}`, admin...), http.StatusOK, "")
	if h := cfg.Webhook(ctx, settings.DiscordJudges); h == nil || h.URL != "https://discord.com/api/webhooks/3/jud" {
		t.Errorf("calls for a judge go to %+v", h)
	}
	wantStatus(t, post(t, a, "/api/admin/integrations/discord", `{"hooks":{"judges":""}}`, admin...), http.StatusOK, "")

	// null keeps, "" removes.
	wantStatus(t, post(t, a, "/api/admin/integrations/discord", `{"hooks":{"default":null,"results":""}}`, admin...), http.StatusOK, "")
	if h := cfg.Webhook(ctx, settings.DiscordResults); h.URL != "https://discord.com/api/webhooks/1/all" {
		t.Errorf("results after removing their own hook go to %s", h.URL)
	}
	wantStatus(t, post(t, a, "/api/admin/integrations/discord", `{"hooks":{"default":""}}`, admin...), http.StatusOK, "")
	if h := cfg.Webhook(ctx, settings.DiscordResults); h == nil || h.URL != cfg.EnvDiscord {
		t.Errorf("with no stored hooks, results go to %+v", h)
	}
}
