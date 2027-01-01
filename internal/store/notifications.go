package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// What internal/notify reads to find the events worth a mail or a Discord
// post, and its record of what it sent (notifications_sent).

// Notification states (notifications_sent.status).
const (
	NotificationSent    = "sent"
	NotificationError   = "error"
	NotificationSkipped = "skipped"
)

const (
	// NotifyWindow is how long after an event its message may still go out.
	NotifyWindow = 48 * time.Hour
	// ResultNewsWindow is how long after a match its result is still news.
	ResultNewsWindow = 7 * 24 * time.Hour
)

// notifyBaseline is the meta key holding the Unix time of the first
// notification run: what happened before it is never announced.
const notifyBaseline = "notify_baseline"

type NotificationState struct {
	Status   string
	Attempts int
}

// NotificationStates is the recorded state of each of keys that has one.
func (s *Store) NotificationStates(ctx context.Context, keys []string) (map[string]NotificationState, error) {
	out := map[string]NotificationState{}
	if len(keys) == 0 {
		return out, nil
	}
	list, err := json.Marshal(keys)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT key, status, attempts FROM notifications_sent WHERE key IN (SELECT value FROM json_each(?))", string(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var st NotificationState
		if err := rows.Scan(&key, &st.Status, &st.Attempts); err != nil {
			return nil, err
		}
		out[key] = st
	}
	return out, rows.Err()
}

const (
	resultKind = "discord.result:"
	rulingKind = "discord.ruling:"
	scoreKind  = "discord.score:"
)

// ResultKey names the post of a match's result. The level duel that waits for
// a ruling has one of its own, so the ruling is announced after it.
func ResultKey(matchID int64, pendingRuling bool) string {
	if pendingRuling {
		return rulingKind + strconv.FormatInt(matchID, 10)
	}
	return resultKind + strconv.FormatInt(matchID, 10)
}

// ResultScoreKey records which score was posted. A match keeps only its latest,
// and the last one Discord showed if that one was skipped.
func ResultScoreKey(matchID int64, score string) string {
	return scoreKind + strconv.FormatInt(matchID, 10) + ":" + score
}

// PostedResult is what Discord was told about a match.
type PostedResult struct {
	// By ResultKey, without failed posts.
	Status map[string]string
	// The score it shows, as given to ResultScoreKey, "" if that isn't recorded.
	Score string
	// Another score was skipped or failed since.
	Unshown bool
}

func (p PostedResult) Sent() bool {
	if p.Score != "" {
		return true
	}
	for _, status := range p.Status {
		if status == NotificationSent {
			return true
		}
	}
	return false
}

// PostedResults are the results Discord was told, that were skipped or that failed, by match id.
func (s *Store) PostedResults(ctx context.Context) (map[int64]PostedResult, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, status FROM notifications_sent
		WHERE key GLOB ?1 || '*' OR key GLOB ?2 || '*' OR key GLOB ?3 || '*'`, resultKind, rulingKind, scoreKind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]PostedResult{}
	for rows.Next() {
		var key, status string
		if err := rows.Scan(&key, &status); err != nil {
			return nil, err
		}
		parts := strings.SplitN(key, ":", 3)
		id, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			return nil, err
		}
		p, ok := out[id]
		if !ok {
			p.Status = map[string]string{}
		}
		switch {
		case len(parts) == 3 && status == NotificationSent:
			p.Score = parts[2]
		case len(parts) == 3:
			p.Unshown = true
		case status != NotificationError:
			p.Status[key] = status
		}
		out[id] = p
	}
	return out, rows.Err()
}

// RecordNotification notes how sending key went; another attempt counts up.
// A score replaces the match's former one (ResultScoreKey).
func (s *Store) RecordNotification(ctx context.Context, key, channel, status string, sendErr *string, now time.Time) error {
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO notifications_sent (key, channel, status, error, created_at, updated_at) VALUES (?1, ?2, ?3, ?4, ?5, ?5)
			ON CONFLICT (key) DO UPDATE SET status = excluded.status, error = excluded.error, updated_at = excluded.updated_at,
				attempts = attempts + 1`, key, channel, status, sendErr, stamp(now))
		if err != nil || status == NotificationError {
			return err
		}
		rest, isScore := strings.CutPrefix(key, scoreKind)
		match, _, _ := strings.Cut(rest, ":")
		if _, err := strconv.ParseInt(match, 10, 64); !isScore || err != nil {
			return nil
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM notifications_sent WHERE key GLOB ?1 || ':*' AND key <> ?2 AND (?3 = ?4 OR status <> ?4)",
			scoreKind+match, key, status, NotificationSent)
		return err
	})
}

// PruneNotifications deletes the records of messages that are over. NotifyWindow
// alone settles that only for events whose time never changes. The others stay
// as long as an ordinary edit could bring them back: a post published again, a
// survey reopened, a former season made current once more. A kind of
// key not listed here is kept.
func (s *Store) PruneNotifications(ctx context.Context, now time.Time) (int64, error) {
	var n int64
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `WITH old AS (
				SELECT key, substr(key, 1, instr(key, ':') - 1) AS kind, CAST(substr(key, instr(key, ':') + 1) AS INTEGER) AS id
				FROM notifications_sent WHERE created_at < ?1),
			open_matches AS (
				SELECT m.id, m.matchday_id FROM matches m JOIN seasons se ON se.id = m.season_id
				WHERE se.is_current OR m.scheduled_at IS NULL OR julianday(m.scheduled_at) >= julianday(?2))
			DELETE FROM notifications_sent WHERE key IN (SELECT key FROM old WHERE CASE
				WHEN kind IN ('proposal.created', 'proposal.accepted', 'proposal.declined', 'proposal.default', 'survey.open', 'discord.streams', 'discord.call') THEN 1
				WHEN kind = 'survey.reminder' THEN id NOT IN (SELECT id FROM surveys)
				WHEN kind = 'discord.news' THEN id NOT IN (SELECT id FROM news)
				WHEN kind IN ('discord.result', 'discord.ruling', 'discord.score') THEN id NOT IN (SELECT id FROM open_matches)
				WHEN kind = 'discord.recap' THEN id NOT IN (SELECT matchday_id FROM open_matches WHERE matchday_id IS NOT NULL)
				WHEN kind = 'twitch.title' THEN id NOT IN (SELECT id FROM open_matches UNION SELECT id FROM matches WHERE NOT has_result)
				ELSE 0 END)`, stamp(now.Add(-NotifyWindow)), stamp(now.Add(-ResultNewsWindow)))
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}

// NotifyBaseline is when notifications started (zero before the first run).
func (s *Store) NotifyBaseline(ctx context.Context) (time.Time, error) {
	var unix int64
	err := s.db.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = ?", notifyBaseline).Scan(&unix)
	if err == sql.ErrNoRows {
		return time.Time{}, nil
	}
	return time.Unix(unix, 0).UTC(), err
}

// StartNotifications records keys as skipped and sets the baseline, so the
// events that exist when notifications start aren't announced.
func (s *Store) StartNotifications(ctx context.Context, keys map[string]string, now time.Time) error {
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		for key, channel := range keys {
			if _, err := tx.ExecContext(ctx, `INSERT INTO notifications_sent (key, channel, status, created_at, updated_at) VALUES (?1, ?2, ?3, ?4, ?4)
				ON CONFLICT (key) DO NOTHING`, key, channel, NotificationSkipped, stamp(now)); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO NOTHING", notifyBaseline, now.Unix())
		return err
	})
}

// Recipient is an active manager account of a team.
type Recipient struct {
	AccountID   int64
	Email, Name string
}

// TeamManagers is each team's managers who can log in, by team id.
func (s *Store) TeamManagers(ctx context.Context, teamIDs ...int64) (map[int64][]Recipient, error) {
	out := map[int64][]Recipient{}
	if len(teamIDs) == 0 {
		return out, nil
	}
	list, err := json.Marshal(teamIDs)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT tm.team_id, a.id, a.email, a.name FROM team_managers tm JOIN accounts a ON a.id = tm.account_id
		WHERE tm.team_id IN (SELECT value FROM json_each(?)) AND a.password_hash IS NOT NULL AND a.disabled_at IS NULL
		ORDER BY tm.team_id, a.id`, string(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var team int64
		var r Recipient
		if err := rows.Scan(&team, &r.AccountID, &r.Email, &r.Name); err != nil {
			return nil, err
		}
		out[team] = append(out[team], r)
	}
	return out, rows.Err()
}

// ProposalEvent is a date proposal made or decided since a time.
type ProposalEvent struct {
	ID, MatchID    int64
	Match          string
	Team, Opponent MatchTeam
	StartsAt       string
	RespondBy      string
	Status         string
	ByDefault      bool
	// The match is pinned to dach2027: an unanswered proposal lapses.
	AgreementOnly   bool
	CreatedAt       string
	DecidedAt       *string
	CreatedRecently bool
	DecidedRecently bool
}

// ProposalEvents are the proposals made since since, and those accepted or
// declined since then.
func (s *Store) ProposalEvents(ctx context.Context, since time.Time) ([]ProposalEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.id, p.match_id, p.team_id, t.slug, t.name, o.id, o.slug, o.name,
			p.starts_at, p.respond_by, p.status, p.by_default, m.competition_format = 'dach2027', p.created_at, p.decided_at,
			p.created_at >= ?1, coalesce(p.decided_at >= ?1 AND p.status IN ('accepted', 'declined'), 0)
		FROM schedule_proposals p JOIN matches m ON m.id = p.match_id JOIN teams t ON t.id = p.team_id
		JOIN teams o ON o.id = CASE WHEN p.team_id = m.team_a THEN m.team_b ELSE m.team_a END
		WHERE p.created_at >= ?1 OR (p.decided_at >= ?1 AND p.status IN ('accepted', 'declined'))
		ORDER BY p.id`, stamp(since))
	if err != nil {
		return nil, err
	}
	var out []ProposalEvent
	for rows.Next() {
		var e ProposalEvent
		if err := rows.Scan(&e.ID, &e.MatchID, &e.Team.ID, &e.Team.Slug, &e.Team.Name, &e.Opponent.ID, &e.Opponent.Slug, &e.Opponent.Name,
			&e.StartsAt, &e.RespondBy, &e.Status, &e.ByDefault, &e.AgreementOnly, &e.CreatedAt, &e.DecidedAt, &e.CreatedRecently, &e.DecidedRecently); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Match, err = matchTarget(ctx, s.db, out[i].MatchID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// OpenSurvey is a survey open now, with the teams that haven't answered it.
type OpenSurvey struct {
	ID         int64
	Title      string
	OpensAt    string
	ClosesAt   *string
	Unanswered []MatchTeam
}

func (s *Store) OpenSurveys(ctx context.Context, now time.Time) ([]OpenSurvey, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.id, s.title, s.opens_at, s.closes_at FROM surveys s
		WHERE s.opens_at IS NOT NULL AND s.opens_at <= ?1 AND (s.closes_at IS NULL OR s.closes_at > ?1) ORDER BY s.id`, stamp(now))
	if err != nil {
		return nil, err
	}
	var out []OpenSurvey
	for rows.Next() {
		var sv OpenSurvey
		if err := rows.Scan(&sv.ID, &sv.Title, &sv.OpensAt, &sv.ClosesAt); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, sv)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		teams, err := s.db.QueryContext(ctx, `SELECT t.id, t.slug, t.name FROM teams t, surveys s WHERE s.id = ? AND `+teamInAudience+`
			AND NOT EXISTS (SELECT 1 FROM survey_responses r WHERE r.survey_id = s.id AND r.team_id = t.id) ORDER BY t.id`, out[i].ID)
		if err != nil {
			return nil, err
		}
		for teams.Next() {
			var t MatchTeam
			if err := teams.Scan(&t.ID, &t.Slug, &t.Name); err != nil {
				teams.Close()
				return nil, err
			}
			out[i].Unanswered = append(out[i].Unanswered, t)
		}
		teams.Close()
		if err := teams.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// TitleStream is a stream on a league channel about to start.
type TitleStream struct {
	MatchID int64
	Channel string
	// Whether someone set the channel's title for the match by hand already.
	TitleSet bool
}

// StreamsStartingBetween are the streams on connected league channels whose
// match starts in [from, to).
func (s *Store) StreamsStartingBetween(ctx context.Context, from, to time.Time) ([]TitleStream, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT m.id, x.channel FROM streams x JOIN matches m ON m.id = x.match_id
		JOIN twitch_channels c ON c.channel = x.channel
		WHERE m.scheduled_at IS NOT NULL AND julianday(m.scheduled_at) >= julianday(?) AND julianday(m.scheduled_at) < julianday(?)
		  AND NOT m.has_result
		ORDER BY m.scheduled_at, m.id`, stamp(from), stamp(to))
	if err != nil {
		return nil, err
	}
	var out []TitleStream
	for rows.Next() {
		var t TitleStream
		if err := rows.Scan(&t.MatchID, &t.Channel); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		target, err := matchTarget(ctx, s.db, out[i].MatchID)
		if err != nil {
			return nil, err
		}
		if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM audit_log WHERE action = 'twitch.title' AND target = ? AND account_id IS NOT NULL)`,
			target).Scan(&out[i].TitleSet); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// StageName is a knockout or relegation stage's German name, "" for regular matches.
func StageName(stage string) string { return stageNames[stage] }
