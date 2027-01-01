// Package legal holds the drafts of the imprint and the privacy policy that
// /admin/seiten offers. They describe what this code does, with its own
// retention periods; who runs the site is left open as [[placeholders]].
package legal

import (
	"embed"
	"regexp"
	"strings"
	"text/template"
	"time"

	"inkwell/internal/jobs"
	"inkwell/internal/store"
)

//go:embed *.md
var files embed.FS

var templates = template.Must(template.ParseFS(files, "*.md"))

// Site is what the drafts depend on besides the code.
type Site struct {
	SessionCookie         string
	Mail, Discord, Twitch bool
	// Whether an encrypted copy of the backups goes to another place.
	Offsite bool
	// Whether the Set Champs area is open.
	SetChamps bool
}

type facts struct {
	Site
	SessionIdleDays, SessionMaxDays      int
	PageViewDays, ChatDays               int
	AuditLoginDays, AuditKeepYears       int
	ContactHandledDays, ContactKeepYears int
	RegistrationDays                     int
	RecruitHandledDays, RecruitOpenDays  int
	JudgeTestDays, JudgeTestExpiredDays  int
	ContestEntryDays, ContestWinnerDays  int
	Backups                              int
	ErasedPlayer                         string
}

const day = 24 * time.Hour

// Draft is the draft for the content page slug; ok is false for a page
// without one.
func Draft(slug string, site Site) (body string, ok bool, err error) {
	t := templates.Lookup(slug + ".md")
	if t == nil {
		return "", false, nil
	}
	var b strings.Builder
	err = t.Execute(&b, facts{
		Site:            site,
		SessionIdleDays: int(store.SessionIdle / day), SessionMaxDays: int(store.SessionMax / day),
		PageViewDays: store.PageViewDays, ChatDays: store.ChatRetentionDays,
		AuditLoginDays: store.AuditLoginDays, AuditKeepYears: store.AuditKeepYears,
		ContactHandledDays: store.ContactHandledDays, ContactKeepYears: store.ContactKeepYears,
		RegistrationDays:   store.RegistrationKeepDays,
		RecruitHandledDays: store.RecruitHandledDays, RecruitOpenDays: store.RecruitOpenDays,
		JudgeTestDays: store.JudgeTestKeepDays, JudgeTestExpiredDays: store.JudgeTestExpiredDays,
		ContestEntryDays: store.ContestEntryDays, ContestWinnerDays: store.ContestWinnerDays,
		Backups:      jobs.BackupsKept,
		ErasedPlayer: store.ErasedName,
	})
	return b.String(), true, err
}

// HasDraft reports whether the page is one of the legal pages.
func HasDraft(slug string) bool { return templates.Lookup(slug+".md") != nil }

var placeholder = regexp.MustCompile(`\[\[[^\[\]\n]+\]\]`)

// Placeholders are the drafts' placeholders still in body.
func Placeholders(body string) []string { return placeholder.FindAllString(body, -1) }
