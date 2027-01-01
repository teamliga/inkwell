package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"inkwell/internal/draft"
)

// Judges (/judge, Phase 5): when they can judge, the matches they claim and
// the warnings they issued.

var (
	ErrMatchTaken     = errors.New("match already has a judge")
	ErrMatchClosed    = errors.New("match is past, finished or not in the current season")
	ErrOwnTeamsMatch  = errors.New("the judge belongs to one of the teams")
	ErrNotJudgeOf     = errors.New("caller isn't the match's judge")
	ErrReleaseTooLate = errors.New("the deck check has started")
)

const (
	MaxJudgeSlots      = 100
	MaxJudgeSlotLength = 24 * time.Hour
	// A claimed match stays on the judge's list this long after it was played.
	judgeHistory = 7 * 24 * time.Hour
)

type JudgeMatch struct {
	ID           int64
	DACH         bool
	Stage        string
	MatchdayNo   *int
	Division     *int
	ScheduledAt  *string
	TeamA, TeamB MatchTeam
	HasResult    bool
	Fits         bool
	Published    bool
	// The judge who claimed it, with the name the account goes by.
	JudgeID   *int64
	JudgeName *string
	// The streamer of its stream and where it runs, as the public pages link it.
	// A Season 4 duel of a team the asking judge belongs to: not theirs to claim.
	OwnTeams  bool
	Streamer  *string
	StreamURL *string
	VodURL    *string
}

// CanRelease is whether the judge may still hand the match back: until the
// deck check starts (S−60), or any time before it has a date.
func (m JudgeMatch) CanRelease(now time.Time) bool {
	if m.HasResult {
		return false
	}
	if m.ScheduledAt == nil {
		return true
	}
	at, err := time.Parse(time.RFC3339, *m.ScheduledAt)
	return err == nil && now.Before(at.Add(-draft.ListsBefore))
}

const ownDuel = `(m.competition_format IS 'dach2027' AND ` + inDuelTeams + `)`

const judgeMatchQuery = `
	SELECT m.id, m.competition_format IS 'dach2027', m.stage, md.no, (SELECT division FROM season_teams WHERE season_id = m.season_id AND team_id = m.team_a),
	       m.scheduled_at, ta.id, ta.slug, ta.name, tb.id, tb.slug, tb.name, m.has_result,
	       EXISTS (SELECT 1 FROM judge_slots s WHERE s.account_id = ?1 AND s.starts_at <= m.scheduled_at AND s.ends_at > m.scheduled_at),
	       m.published, m.judge_id, nullif(ja.name, ''), ` + ownDuel + `, st.name,
	       coalesce(m.stream_url,
	                CASE WHEN x.channel IN ('ltd1', 'ltd2') THEN (SELECT 'https://www.twitch.tv/' || login FROM twitch_channels WHERE channel = x.channel)
	                     WHEN x.channel = 'own' AND st.public THEN coalesce(st.stream_url, st.twitch) END),
	       m.vod_url
	FROM matches m
	LEFT JOIN matchdays md ON md.id = m.matchday_id
	JOIN teams ta ON ta.id = m.team_a
	JOIN teams tb ON tb.id = m.team_b
	LEFT JOIN accounts ja ON ja.id = m.judge_id
	LEFT JOIN streams x ON x.match_id = m.id
	LEFT JOIN streamers st ON st.id = x.streamer_id`

// JudgeMatches are the judge's own matches (from a week ago on, or without a
// result yet; undated last) and the open ones they could claim, each by date.
func (s *Store) JudgeMatches(ctx context.Context, judgeID int64, now time.Time) (mine, open []JudgeMatch, err error) {
	if mine, err = judgeMatches(ctx, s.db, judgeMatchQuery+`
		WHERE m.judge_id = ?1 AND (m.scheduled_at >= ?2 OR NOT m.has_result)
		ORDER BY m.scheduled_at NULLS LAST, m.id`, judgeID, stamp(now.Add(-judgeHistory))); err != nil {
		return nil, nil, err
	}
	open, err = judgeMatches(ctx, s.db, judgeMatchQuery+`
		JOIN seasons se ON se.id = m.season_id AND se.is_current
		WHERE m.judge_id IS NULL AND m.scheduled_at > ?2 AND NOT m.has_result
		  AND NOT `+ownDuel+`
		ORDER BY m.scheduled_at, m.id`, judgeID, stamp(now))
	return mine, open, err
}

// JudgeBoard is every match of the current season, by date and undated last,
// with who judges and streams it, and how many of them the judge has judged
// to the end: the league pays a booster for each.
func (s *Store) JudgeBoard(ctx context.Context, judgeID int64) (all []JudgeMatch, judged int, err error) {
	if all, err = judgeMatches(ctx, s.db, judgeMatchQuery+`
		JOIN seasons se ON se.id = m.season_id AND se.is_current
		ORDER BY m.scheduled_at NULLS LAST, m.id`, judgeID); err != nil {
		return nil, 0, err
	}
	for _, m := range all {
		if m.HasResult && m.JudgeID != nil && *m.JudgeID == judgeID {
			judged++
		}
	}
	return all, judged, nil
}

func judgeMatches(ctx context.Context, q querier, query string, args ...any) ([]JudgeMatch, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []JudgeMatch{}
	for rows.Next() {
		var m JudgeMatch
		if err := rows.Scan(&m.ID, &m.DACH, &m.Stage, &m.MatchdayNo, &m.Division, &m.ScheduledAt, &m.TeamA.ID, &m.TeamA.Slug, &m.TeamA.Name,
			&m.TeamB.ID, &m.TeamB.Slug, &m.TeamB.Name, &m.HasResult, &m.Fits,
			&m.Published, &m.JudgeID, &m.JudgeName, &m.OwnTeams, &m.Streamer, &m.StreamURL, &m.VodURL); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) ClaimMatch(ctx context.Context, judgeID, matchID int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		var judge *int64
		var scheduledAt *string
		var hasResult, current, own bool
		err := tx.QueryRowContext(ctx, `SELECT m.judge_id, m.scheduled_at, m.has_result OR m.is_live, se.is_current,
				`+ownDuel+`
			FROM matches m JOIN seasons se ON se.id = m.season_id WHERE m.id = ?2`, judgeID, matchID).Scan(&judge, &scheduledAt, &hasResult, &current, &own)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoMatch
		}
		if err != nil {
			return err
		}
		switch {
		case judge != nil:
			return ErrMatchTaken
		case hasResult || !current || scheduledAt == nil || *scheduledAt <= stamp(now):
			return ErrMatchClosed
		case own:
			return ErrOwnTeamsMatch
		}
		if _, err := tx.ExecContext(ctx, "UPDATE matches SET judge_id = ? WHERE id = ? AND judge_id IS NULL", judgeID, matchID); err != nil {
			return err
		}
		target, err := matchTarget(ctx, tx, matchID)
		if err != nil {
			return err
		}
		return audit(ctx, tx, &judgeID, "judge.claim", target, nil)
	})
}

// ReleaseMatch hands the judge's match back, until the deck check starts.
func (s *Store) ReleaseMatch(ctx context.Context, judgeID, matchID int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		ms, err := judgeMatches(ctx, tx, judgeMatchQuery+" WHERE m.id = ?2 AND m.judge_id = ?1", judgeID, matchID)
		if err != nil {
			return err
		}
		if len(ms) == 0 {
			return ErrNotJudgeOf
		}
		if !ms[0].CanRelease(now) {
			return ErrReleaseTooLate
		}
		if _, err := tx.ExecContext(ctx, "UPDATE matches SET judge_id = NULL WHERE id = ?", matchID); err != nil {
			return err
		}
		target, err := matchTarget(ctx, tx, matchID)
		if err != nil {
			return err
		}
		return audit(ctx, tx, &judgeID, "judge.release", target, nil)
	})
}

// JudgeSlots are the judge's windows that haven't ended, by start.
func (s *Store) JudgeSlots(ctx context.Context, judgeID int64, now time.Time) ([]ScheduleSlot, error) {
	return s.availability(ctx, judgeSlots, judgeID, now)
}

func (s *Store) CreateJudgeSlot(ctx context.Context, judgeID int64, start, end time.Time, note *string, now time.Time) error {
	return s.createAvailability(ctx, judgeSlots, judgeID, start, end, note, now)
}

func (s *Store) DeleteJudgeSlot(ctx context.Context, judgeID, id int64) error {
	return s.deleteAvailability(ctx, judgeSlots, judgeID, id)
}

type JudgeWarning struct {
	ID           int64
	IssuedAt     string
	MatchID      *int64
	Team         MatchTeam
	PlayerSlug   *string
	PlayerName   *string
	CategoryID   int64
	CategoryName string
	Penalty      string
	Note         string
	RevokedAt    *string
	// Who issued it: the account's name (nil once it is gone or unnamed) and
	// whether that is the asking judge.
	IssuedBy *string
	Mine     bool
}

// maxJudgeWarnings caps the list a judge gets; the admin's page has them all.
const maxJudgeWarnings = 500

// JudgeWarnings are the league's warnings over all seasons, newest first, so
// every judge can see what a player or team was warned for before, and by whom.
func (s *Store) JudgeWarnings(ctx context.Context, judgeID int64) ([]JudgeWarning, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT w.id, w.issued_at, w.match_id, t.id, t.slug, t.name, p.slug, p.name,
		c.id, c.name, c.penalty, w.note, w.revoked_at, nullif(a.name, ''), coalesce(w.issued_by = ?1, 0)
		FROM warnings w JOIN teams t ON t.id = w.team_id JOIN warning_categories c ON c.id = w.category_id
		LEFT JOIN players p ON p.id = w.player_id
		LEFT JOIN accounts a ON a.id = w.issued_by
		ORDER BY w.issued_at DESC, w.id DESC LIMIT ?2`, judgeID, maxJudgeWarnings)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []JudgeWarning{}
	for rows.Next() {
		var w JudgeWarning
		if err := rows.Scan(&w.ID, &w.IssuedAt, &w.MatchID, &w.Team.ID, &w.Team.Slug, &w.Team.Name, &w.PlayerSlug, &w.PlayerName,
			&w.CategoryID, &w.CategoryName, &w.Penalty, &w.Note, &w.RevokedAt, &w.IssuedBy, &w.Mine); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

type JudgeSummary struct {
	ID          int64
	Name, Email string
	// active, pending (invite not used yet) or disabled.
	Status      string
	Upcoming    int
	LastMatchAt *string
	// Matches of the current season judged to the end: a booster each.
	Judged int
	Slots  int
}

func (s *Store) Judges(ctx context.Context, now time.Time) ([]JudgeSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT a.id, a.name, a.email,
		       CASE WHEN a.disabled_at IS NOT NULL THEN 'disabled' WHEN a.password_hash IS NULL THEN 'pending' ELSE 'active' END,
		       (SELECT count(*) FROM matches m WHERE m.judge_id = a.id AND m.scheduled_at > ?1 AND NOT m.has_result),
		       (SELECT max(m.scheduled_at) FROM matches m WHERE m.judge_id = a.id AND m.scheduled_at <= ?1),
		       (SELECT count(*) FROM matches m JOIN seasons se ON se.id = m.season_id AND se.is_current
		        WHERE m.judge_id = a.id AND m.has_result),
		       (SELECT count(*) FROM judge_slots s WHERE s.account_id = a.id AND s.ends_at > ?1)
		FROM accounts a JOIN account_roles r ON r.account_id = a.id AND r.role = 'judge'
		ORDER BY a.name COLLATE NOCASE, a.email`, stamp(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []JudgeSummary{}
	for rows.Next() {
		var j JudgeSummary
		if err := rows.Scan(&j.ID, &j.Name, &j.Email, &j.Status, &j.Upcoming, &j.LastMatchAt, &j.Judged, &j.Slots); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}
