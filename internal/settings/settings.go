// Package settings reads the integrations an admin sets up in
// /admin/integrationen (the SMTP server and the Discord webhooks) and falls
// back to the env file's values for what was never stored, so the
// league configures them without a deploy. Secrets are sealed with
// INKWELL_SECRET_KEY; without the key only settings without secrets can be
// stored.
package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"inkwell/internal/mail"
	"inkwell/internal/notify"
	"inkwell/internal/secretbox"
	"inkwell/internal/store"
)

// ErrNoKey: a secret can't be stored without INKWELL_SECRET_KEY.
var ErrNoKey = errors.New("settings: INKWELL_SECRET_KEY is unset")

// ErrUnreadable: the stored secrets were sealed with another key.
var ErrUnreadable = errors.New("settings: stored secrets were sealed with another INKWELL_SECRET_KEY")

type Settings struct {
	Store   *store.Store
	Secrets *secretbox.Box
	// The env file's values: the sender from SMTP_HOST and the rest (or
	// mail.Log, mail.Off), and DISCORD_WEBHOOK_URL.
	EnvMail    mail.Sender
	EnvDiscord string
}

// Mail is the stored SMTP server; the password is a secret.
type Mail struct {
	Host string `json:"host"`
	Port string `json:"port"`
	User string `json:"user"`
	From string `json:"from"`
}

type MailSecrets struct {
	Pass string `json:"pass,omitempty"`
}

// Discord purposes: each may have its own webhook; Default serves the rest.
const (
	DiscordDefault = "default"
	DiscordResults = "results"
	DiscordNews    = "news"
	DiscordStreams = "streams"
	// Calls for a judge. Only a duel's participants see those on the site, and
	// the default channel may be public, so this one has no fallback.
	DiscordJudges = "judges"
)

var DiscordPurposes = []string{DiscordDefault, DiscordResults, DiscordNews, DiscordStreams, DiscordJudges}

// DiscordSecrets are the webhook URLs by purpose: each holds the webhook's
// token, so all of them are secrets.
type DiscordSecrets map[string]string

func aad(key string) []byte { return []byte("settings:" + key) }

// Load reads a key into value and secrets; found is false when it was never
// stored.
func Load[V, S any](ctx context.Context, s *Settings, key string) (value V, secrets S, found bool, err error) {
	st, err := s.Store.Setting(ctx, key)
	if err != nil || st == nil {
		return value, secrets, false, err
	}
	if err := json.Unmarshal(st.Value, &value); err != nil {
		return value, secrets, true, fmt.Errorf("settings %s: %w", key, err)
	}
	if len(st.Secret) == 0 {
		return value, secrets, true, nil
	}
	if s.Secrets == nil {
		return value, secrets, true, ErrUnreadable
	}
	plain, err := s.Secrets.Open(st.Secret, aad(key))
	if err != nil {
		return value, secrets, true, ErrUnreadable
	}
	if err := json.Unmarshal(plain, &secrets); err != nil {
		return value, secrets, true, fmt.Errorf("settings %s: %w", key, err)
	}
	return value, secrets, true, nil
}

// Save stores a key; secrets is sealed unless it is empty (nothing secret to
// keep). changed names the secrets that changed, for the audit log.
func Save[V, S any](ctx context.Context, s *Settings, key string, value V, secrets S, empty bool, changed []string, by *int64, now time.Time) error {
	var sealed []byte
	if !empty {
		if s.Secrets == nil {
			return ErrNoKey
		}
		plain, err := json.Marshal(secrets)
		if err != nil {
			return err
		}
		sealed = s.Secrets.Seal(plain, aad(key))
	}
	return s.Store.SaveSetting(ctx, key, value, sealed, changed, by, now)
}

// MailSender is the stored SMTP server, else the env file's sender.
func (s *Settings) MailSender(ctx context.Context) (mail.Sender, error) {
	m, sec, found, err := Load[Mail, MailSecrets](ctx, s, "mail")
	if err != nil {
		return nil, err
	}
	if !found {
		if s.EnvMail == nil {
			return mail.Off{}, nil
		}
		return s.EnvMail, nil
	}
	return mail.SMTP{Host: m.Host, Port: m.Port, User: m.User, Pass: sec.Pass, From: m.From}, nil
}

// Mailer is the mail.Sender the server uses: it reads the settings for each
// mail, so a server set up in the admin applies at once.
type Mailer struct{ *Settings }

func (m Mailer) Send(ctx context.Context, to, subject, body string) error {
	snd, err := m.MailSender(ctx)
	if err != nil {
		return err
	}
	return snd.Send(ctx, to, subject, body)
}

// On is false when no mail would go out: nothing stored and the env file's
// sender is off.
func (m Mailer) On(ctx context.Context) bool {
	snd, err := m.MailSender(ctx)
	return err != nil || mail.On(ctx, snd)
}

// Webhook is the Discord webhook for a purpose: its own, else the stored
// default, else DISCORD_WEBHOOK_URL (DiscordJudges only its own); nil when there is none.
func (s *Settings) Webhook(ctx context.Context, purpose string) *notify.Discord {
	_, hooks, _, err := Load[struct{}, DiscordSecrets](ctx, s, "discord")
	if err != nil {
		return nil
	}
	if u := hooks[purpose]; u != "" {
		return notify.NewDiscord(u)
	}
	if purpose == DiscordJudges {
		return nil
	}
	if u := hooks[DiscordDefault]; u != "" {
		return notify.NewDiscord(u)
	}
	return notify.NewDiscord(s.EnvDiscord)
}
