package notify

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"inkwell/internal/draft"
	"inkwell/internal/mail"
	"inkwell/internal/store"
)

// Notifier finds what happened since its last run and tells the people it
// concerns, each thing once: every message has a key, recorded in
// notifications_sent before the next run looks again. It reads the events
// from the database rather than being called by the writes, so nothing is
// sent inside a transaction, a restart loses nothing, and the API only kicks
// the job to send sooner. A failed message is tried again on the next runs,
// MaxAttempts times in all.
type Notifier struct {
	Store *store.Store
	// mail.Off (or nil) skips the mails.
	Mail mail.Sender
	// Picks the webhook per purpose; nil (or a nil webhook) skips the post.
	Discord   Webhooks
	PublicURL string
}

const (
	MaxAttempts = 3
	// From this hour (German time) the day's streams are posted.
	streamsHour = 9
	// Surveys: a reminder two days before they close.
	surveyReminder = 48 * time.Hour
	sendTimeout    = 30 * time.Second
)

const (
	channelMail    = "mail"
	channelDiscord = "discord"
)

type message struct {
	// More than one for a Discord post that announces several things at once.
	keys    []string
	channel string
	// Messages of a group that are due together go out as one post, their
	// bodies as lines under the group's heading.
	group string
	// Which Discord webhook gets it: results, news, streams or judges.
	purpose string
	to      string
	subject string
	body    string
	// Only noted with this status, never sent.
	recordAs string
	// Noted again although its keys are known.
	again bool
}

var berlin = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		return time.UTC
	}
	return loc
}()

// Run is the notify job: it sends what is due at now and sums up what it did.
func (n *Notifier) Run(ctx context.Context, now time.Time) (string, error) {
	baseline, err := n.Store.NotifyBaseline(ctx)
	if err != nil {
		return "", err
	}
	since := now.Add(-store.NotifyWindow)
	if baseline.After(since) {
		since = baseline
	}
	msgs, err := n.collect(ctx, now, since)
	if err != nil {
		return "", err
	}
	if baseline.IsZero() {
		keys := map[string]string{}
		for _, m := range msgs {
			for _, k := range m.keys {
				keys[k] = m.channel
			}
		}
		if err := n.Store.StartNotifications(ctx, keys, now); err != nil {
			return "", err
		}
		return fmt.Sprintf("Gestartet, bestehende übersprungen: %d", len(msgs)), nil
	}
	var all []string
	for _, m := range msgs {
		all = append(all, m.keys...)
	}
	states, err := n.Store.NotificationStates(ctx, all)
	if err != nil {
		return "", err
	}
	var due []message
	for _, m := range msgs {
		if !m.again {
			m.keys = pending(m.keys, states)
		}
		if len(m.keys) == 0 {
			continue
		}
		if m.recordAs == "" {
			due = append(due, m)
			continue
		}
		for _, k := range m.keys {
			if err := n.Store.RecordNotification(ctx, k, m.channel, m.recordAs, nil, now); err != nil {
				return "", err
			}
		}
	}
	var sent, skipped, failed int
	var errs []error
	for _, m := range grouped(due) {
		status, sendErr := n.send(ctx, m)
		var errText *string
		switch status {
		case store.NotificationSent:
			sent++
		case store.NotificationSkipped:
			skipped++
		default:
			failed++
			msg := sendErr.Error()
			errText = &msg
			errs = append(errs, fmt.Errorf("%s: %w", m.keys[0], sendErr))
			log.Printf("notify: %s: %v", m.keys[0], sendErr)
		}
		for _, k := range m.keys {
			if err := n.Store.RecordNotification(ctx, k, m.channel, status, errText, now); err != nil {
				return "", err
			}
		}
	}
	detail := fmt.Sprintf("Gesendet: %d, übersprungen: %d, fehlgeschlagen: %d", sent, skipped, failed)
	return detail, errors.Join(errs...)
}

// grouped joins the messages of a group, as many as fit into one post.
func grouped(msgs []message) []message {
	var out []message
	open := map[string]int{}
	for _, m := range msgs {
		if m.group == "" {
			out = append(out, m)
			continue
		}
		i, ok := open[m.group]
		if !ok || utf8.RuneCountInString(out[i].body+"\n"+m.body) > discordMax {
			open[m.group] = len(out)
			m.body = groupHeadings[m.group] + "\n" + m.body
			out = append(out, m)
			continue
		}
		out[i].keys = append(out[i].keys, m.keys...)
		out[i].body += "\n" + m.body
	}
	return out
}

var groupHeadings = map[string]string{"results": "**Ergebnisse**", "corrections": "**Korrigierte Ergebnisse**"}

func pending(keys []string, states map[string]store.NotificationState) []string {
	var out []string
	for _, k := range keys {
		st, seen := states[k]
		if !seen || st.Status == store.NotificationError && st.Attempts < MaxAttempts {
			out = append(out, k)
		}
	}
	return out
}

func (n *Notifier) mailOn(ctx context.Context) bool { return mail.On(ctx, n.Mail) }

func (n *Notifier) webhook(ctx context.Context, purpose string) *Discord {
	if n.Discord == nil {
		return nil
	}
	return n.Discord.Webhook(ctx, purpose)
}

func (n *Notifier) send(ctx context.Context, m message) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	var err error
	switch m.channel {
	case channelMail:
		if !n.mailOn(ctx) {
			return store.NotificationSkipped, nil
		}
		err = n.Mail.Send(ctx, m.to, m.subject, m.body)
	case channelDiscord:
		hook := n.webhook(ctx, m.purpose)
		if hook == nil {
			return store.NotificationSkipped, nil
		}
		err = hook.Post(ctx, m.body)
	}
	if err != nil {
		return store.NotificationError, err
	}
	return store.NotificationSent, nil
}

func (n *Notifier) collect(ctx context.Context, now, since time.Time) ([]message, error) {
	var out []message
	for _, step := range []func(context.Context, time.Time, time.Time) ([]message, error){
		n.proposals, n.surveys, n.calls, n.league,
	} {
		msgs, err := step(ctx, now, since)
		if err != nil {
			return nil, err
		}
		out = append(out, msgs...)
	}
	return out, nil
}

func (n *Notifier) link(path string, team string) string {
	if team != "" {
		path += "?team=" + url.QueryEscape(team)
	}
	return strings.TrimRight(n.PublicURL, "/") + path
}

func mailTo(key string, managers []store.Recipient, subject, body string) []message {
	out := make([]message, 0, len(managers))
	for _, r := range managers {
		out = append(out, message{keys: []string{key + ":account:" + strconv.FormatInt(r.AccountID, 10)},
			channel: channelMail, to: r.Email, subject: subject, body: greeting(r.Name) + body + footer})
	}
	return out
}

func greeting(name string) string {
	if name == "" {
		return "Hallo,\n\n"
	}
	return "Hallo " + name + ",\n\n"
}

const footer = "\nDiese Mail kommt von Inkwell, weil du ein Team der Liga betreust.\n"

// germanTime is an RFC 3339 time as Germans read it, in German time.
func germanTime(rfc string) string {
	t, err := time.Parse(time.RFC3339, rfc)
	if err != nil {
		return rfc
	}
	return t.In(berlin).Format("02.01.2006 um 15:04 Uhr")
}

func germanDay(day string) string {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	return t.Format("02.01.2006")
}

func (n *Notifier) proposals(ctx context.Context, now, since time.Time) ([]message, error) {
	events, err := n.Store.ProposalEvents(ctx, since)
	if err != nil {
		return nil, err
	}
	var teams []int64
	for _, e := range events {
		teams = append(teams, e.Team.ID, e.Opponent.ID)
	}
	managers, err := n.Store.TeamManagers(ctx, teams...)
	if err != nil {
		return nil, err
	}
	var out []message
	for _, e := range events {
		id := strconv.FormatInt(e.ID, 10)
		path := "/manager/termine/" + strconv.FormatInt(e.MatchID, 10)
		if e.CreatedRecently {
			unanswered := "Bleibt er bis dahin unbeantwortet, wird er verbindlich."
			if e.AgreementOnly {
				unanswered = "Bleibt er bis dahin unbeantwortet, verfällt er; ohne Einigung legt die Ligaleitung den Termin fest " +
					"(vorläufige Regel, vom Ligarat noch nicht beschlossen)."
			}
			body := fmt.Sprintf("%s schlägt für das Match %s diesen Termin vor:\n\n%s\n\n"+
				"Bitte nimm ihn an oder lehne ihn ab, spätestens am %s. %s\n\n%s\n",
				e.Team.Name, e.Match, germanTime(e.StartsAt), germanTime(e.RespondBy), unanswered, n.link(path, e.Opponent.Slug))
			out = append(out, mailTo("proposal.created:"+id, managers[e.Opponent.ID], "Inkwell: neuer Terminvorschlag", body)...)
		}
		if !e.DecidedRecently {
			continue
		}
		switch {
		case e.ByDefault:
			for _, t := range []store.MatchTeam{e.Team, e.Opponent} {
				body := fmt.Sprintf("Der Terminvorschlag von %s für das Match %s wurde nicht rechtzeitig beantwortet und ist damit verbindlich:\n\n%s\n\n%s\n",
					e.Team.Name, e.Match, germanTime(e.StartsAt), n.link(path, t.Slug))
				out = append(out, mailTo("proposal.default:"+id, managers[t.ID], "Inkwell: Termin steht fest", body)...)
			}
		case e.Status == "accepted":
			body := fmt.Sprintf("%s hat euren Terminvorschlag für das Match %s angenommen. Gespielt wird am %s.\n\n%s\n",
				e.Opponent.Name, e.Match, germanTime(e.StartsAt), n.link(path, e.Team.Slug))
			out = append(out, mailTo("proposal.accepted:"+id, managers[e.Team.ID], "Inkwell: Terminvorschlag angenommen", body)...)
		case e.Status == "declined":
			body := fmt.Sprintf("%s hat euren Terminvorschlag für das Match %s (%s) abgelehnt. Schlagt am besten gleich einen neuen vor.\n\n%s\n",
				e.Opponent.Name, e.Match, germanTime(e.StartsAt), n.link(path, e.Team.Slug))
			out = append(out, mailTo("proposal.declined:"+id, managers[e.Team.ID], "Inkwell: Terminvorschlag abgelehnt", body)...)
		}
	}
	return out, nil
}

func (n *Notifier) surveys(ctx context.Context, now, since time.Time) ([]message, error) {
	open, err := n.Store.OpenSurveys(ctx, now)
	if err != nil {
		return nil, err
	}
	var out []message
	for _, sv := range open {
		opened, err := time.Parse(time.RFC3339, sv.OpensAt)
		if err != nil {
			continue
		}
		var closes *time.Time
		if sv.ClosesAt != nil {
			if t, err := time.Parse(time.RFC3339, *sv.ClosesAt); err == nil {
				closes = &t
			}
		}
		remind := closes != nil && !now.Before(closes.Add(-surveyReminder))
		if !remind && opened.Before(since) {
			continue
		}
		var ids []int64
		for _, t := range sv.Unanswered {
			ids = append(ids, t.ID)
		}
		managers, err := n.Store.TeamManagers(ctx, ids...)
		if err != nil {
			return nil, err
		}
		id := strconv.FormatInt(sv.ID, 10)
		for _, t := range sv.Unanswered {
			link := n.link("/manager/umfragen", t.Slug)
			if remind {
				body := fmt.Sprintf("die Umfrage „%s“ endet am %s, und für %s fehlt noch eine Antwort.\n\n%s\n",
					sv.Title, germanTime(*sv.ClosesAt), t.Name, link)
				out = append(out, mailTo("survey.reminder:"+id+":team:"+strconv.FormatInt(t.ID, 10), managers[t.ID],
					"Inkwell: Umfrage endet bald", body)...)
				continue
			}
			until := ""
			if sv.ClosesAt != nil {
				until = " bis zum " + germanTime(*sv.ClosesAt)
			}
			body := fmt.Sprintf("die Liga hat eine neue Umfrage: „%s“. Bitte beantwortet sie für %s%s.\n\n%s\n",
				sv.Title, t.Name, until, link)
			out = append(out, mailTo("survey.open:"+id+":team:"+strconv.FormatInt(t.ID, 10), managers[t.ID],
				"Inkwell: neue Umfrage", body)...)
		}
	}
	return out, nil
}

func matchName(m store.MatchSummary) string {
	label := store.StageName(m.Stage)
	if label == "" && m.MatchdayNo != nil {
		label = "Spieltag " + strconv.Itoa(*m.MatchdayNo)
	}
	return m.DivisionName() + ", " + label
}

// calls tells the judges that a duel needs one. What the team wrote stays on
// the site.
func (n *Notifier) calls(ctx context.Context, _, since time.Time) ([]message, error) {
	calls, err := n.Store.JudgeCalls(ctx, 0)
	if err != nil {
		return nil, err
	}
	var out []message
	for _, c := range calls {
		if c.Taken || c.At.Before(since) {
			continue
		}
		where := ""
		switch {
		case c.Table == draft.DeciderTable:
			where = ", Kapitäns-Bo1"
		case c.Table != 0:
			where = fmt.Sprintf(", Tisch %d", c.Table)
		}
		body := fmt.Sprintf("**Judge gerufen:** %s – %s%s", c.TeamA.Name, c.TeamB.Name, where)
		if c.Team != nil {
			body += "\nGerufen von " + *c.Team
		}
		out = append(out, message{keys: []string{fmt.Sprintf("discord.call:%d:%d", c.MatchID, c.Seq)}, channel: channelDiscord, purpose: "judges",
			body: body + "\n" + n.link("/match/"+strconv.FormatInt(c.MatchID, 10), "")})
	}
	return out, nil
}

// league is the Discord side of the season: results, complete matchdays, news posts and
// the day's streams.
func (n *Notifier) league(ctx context.Context, now, since time.Time) ([]message, error) {
	var out []message
	posts, err := n.Store.NewsPosts(ctx, now)
	if err != nil {
		return nil, err
	}
	for _, p := range posts {
		if p.PublishedAt.Before(since) {
			continue
		}
		out = append(out, message{keys: []string{"discord.news:" + strconv.FormatInt(p.ID, 10)}, channel: channelDiscord, purpose: "news",
			body: fmt.Sprintf("**Neu in den News:** %s\n%s", p.Title, n.link("/news/"+p.Slug, ""))})
	}
	season, ok, err := n.Store.CurrentSeason(ctx)
	if err != nil || !ok {
		return out, err
	}
	matches, err := n.Store.Matches(ctx, &season.ID)
	if err != nil {
		return nil, err
	}
	posted, err := n.Store.PostedResults(ctx)
	if err != nil {
		return nil, err
	}
	type matchday struct {
		all, final int
		recent     bool
	}
	byMatchday := map[int64]*matchday{}
	numbers := map[int64]int{}
	for _, m := range matches {
		// A result of a match played long ago (an import, a correction) is no news.
		recent := true
		if m.ScheduledAt != nil {
			if at, err := time.Parse(time.RFC3339, *m.ScheduledAt); err == nil {
				recent = !at.Before(now.Add(-store.ResultNewsWindow))
			}
		}
		if m.Stage == "regular" && m.MatchdayID != nil {
			md := byMatchday[*m.MatchdayID]
			if md == nil {
				md = &matchday{}
				byMatchday[*m.MatchdayID] = md
			}
			md.all++
			md.recent = md.recent || recent
			if m.Final() {
				md.final++
			}
			if m.MatchdayNo != nil {
				numbers[*m.MatchdayID] = *m.MatchdayNo
			}
		}
		if msg, ok := n.result(m, posted[m.ID], recent); ok {
			out = append(out, msg)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(byMatchday)) {
		if md := byMatchday[id]; md.final == md.all && md.recent {
			out = append(out, message{keys: []string{"discord.recap:" + strconv.FormatInt(id, 10)}, channel: channelDiscord, purpose: "results",
				body: fmt.Sprintf("**Spieltag %d ist komplett.** Alle Ergebnisse und der Rückblick: %s", numbers[id], n.link("/news", ""))})
		}
	}
	if stream := n.streamsToday(ctx, season.ID, now); stream != nil {
		out = append(out, *stream)
	}
	return out, nil
}

// result announces a match's result, or that the one posted before was wrong.
func (n *Notifier) result(m store.MatchSummary, posted store.PostedResult, recent bool) (message, bool) {
	score := postedScore(m)
	if !m.Final() || !recent && !posted.Sent() {
		return message{}, false
	}
	if posted.Score == score {
		// Changed back to what Discord shows: forgets the score in between,
		// which is news again should it return.
		return message{keys: []string{store.ResultScoreKey(m.ID, score)}, channel: channelDiscord, recordAs: store.NotificationSent, again: true}, posted.Unshown
	}
	key := store.ResultKey(m.ID, m.DecidedBy == store.DachPendingRuling)
	msg := message{keys: []string{key, store.ResultScoreKey(m.ID, score)}, channel: channelDiscord, group: "results", purpose: "results"}
	switch {
	case posted.Status[key] == store.NotificationSent && posted.Score == "":
		// Posted before scores were recorded.
		msg.recordAs = store.NotificationSent
	case !posted.Sent() && (posted.Status[store.ResultKey(m.ID, false)] == store.NotificationSkipped ||
		m.DecidedBy != store.DachByRuling && posted.Status[store.ResultKey(m.ID, true)] == store.NotificationSkipped):
		msg.recordAs = store.NotificationSkipped
	}

	var before string
	// The ruling a level duel waited for is a result of its own.
	ruled := m.DecidedBy == store.DachByRuling && strings.HasSuffix(posted.Score, string(store.DachPendingRuling))
	if posted.Score != "" && !ruled {
		msg.group = "corrections"
		if games, _, _ := strings.Cut(posted.Score, " "); games != fmt.Sprintf("%d:%d", m.GamesA, m.GamesB) {
			before = " · vorher " + games
		}
	}
	note := m.DecisionNote()
	if note != "" {
		note = " (" + note + ")"
	}
	msg.body = fmt.Sprintf("%s: %s **%d:%d** %s%s%s · %s", matchName(m), m.TeamA.Name, m.GamesA, m.GamesB, m.TeamB.Name, note, before,
		n.link("/match/"+strconv.FormatInt(m.ID, 10), ""))
	return msg, true
}

// postedScore is what a post says about the result, without the team names: a
// renamed team is no correction.
func postedScore(m store.MatchSummary) string {
	score := fmt.Sprintf("%d:%d", m.GamesA, m.GamesB)
	switch m.DecidedBy {
	case store.DachByGames:
		score += fmt.Sprintf(" %d:%d", m.DuelGamesA, m.DuelGamesB)
	case store.DachByCaptain, store.DachByRuling, store.DachByNoShow:
		score += " " + m.Winner()
	}
	if m.DecidedBy != "" {
		score += " " + string(m.DecidedBy)
	}
	return score
}

func (n *Notifier) streamsToday(ctx context.Context, seasonID int64, now time.Time) *message {
	local := now.In(berlin)
	if local.Hour() < streamsHour {
		return nil
	}
	today := local.Format(time.DateOnly)
	streams, err := n.Store.PublicStreams(ctx, seasonID)
	if err != nil {
		log.Printf("notify: streams: %v", err)
		return nil
	}
	var lines []string
	for _, s := range streams {
		if s.ScheduledAt == nil || s.HasResult {
			continue
		}
		at, err := time.Parse(time.RFC3339, *s.ScheduledAt)
		if err != nil || at.In(berlin).Format(time.DateOnly) != today {
			continue
		}
		line := fmt.Sprintf("%s Uhr · %s vs %s", at.In(berlin).Format("15:04"), s.TeamA.Name, s.TeamB.Name)
		if s.Public {
			line += " · mit " + s.Streamer.Name
		}
		if s.StreamURL != nil {
			line += " · " + *s.StreamURL
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return nil
	}
	return &message{keys: []string{"discord.streams:" + today}, channel: channelDiscord, purpose: "streams",
		body: "**Heute im Stream**\n" + strings.Join(lines, "\n")}
}
