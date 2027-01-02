package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"inkwell/internal/league"
)

// Streams: a streamed match's streams row, claimed by its streamer or set by
// an admin, the stats reported after it, and the lore counters its overlay
// shows.

var (
	ErrStreamTaken      = errors.New("match already has a streamer")
	ErrNotStreamerOf    = errors.New("streamer doesn't stream this match")
	ErrChannelBusy      = errors.New("another stream is on the channel then")
	ErrStreamNotStarted = errors.New("match hasn't started yet")
	ErrChannelLocked    = errors.New("the channel is fixed from the deck check on")
	ErrOwnChannelOnly   = errors.New("dach2027 matches are streamed on the streamer's own channel")
	ErrNoStreamStats    = errors.New("dach2027 streams report no stats")
)

// ChannelGap is how far apart two streams on one league channel must start.
const ChannelGap = 3 * time.Hour

// Channels a stream can be on: the league's two and the streamer's own.
var Channels = []string{"ltd1", "ltd2", ownChannel}

const ownChannel = "own"

type StreamStats struct {
	StartedAt, EndedAt                                                     string
	PeakViewers, UniqueViewers, UniqueChatters, LiveViews, Followers, Subs int
}

type StreamMatch struct {
	JudgeMatch
	// DACH streams run on the streamer's own channel, without stats.
	DACH       bool
	IsLive     bool
	InReview   bool
	StreamerID *int64
	Channel    *string
	CoStreamer *string
	Stats      *StreamStats
	// The channel is a league channel connected to Twitch, or the
	// streamer's own channel, connected by the streamer.
	TwitchConnected bool
}

const streamMatchQuery = `
	SELECT m.id, m.stage, md.no, md.date_from, md.date_to, (SELECT division FROM season_teams WHERE season_id = m.season_id AND team_id = m.team_a),
	       m.scheduled_at, ta.id, ta.slug, ta.name, tb.id, tb.slug, tb.name, m.has_result,
	       EXISTS (SELECT 1 FROM streamer_slots s WHERE s.streamer_id = ?1 AND s.starts_at <= m.scheduled_at AND s.ends_at > m.scheduled_at),
	       m.competition_format IS 'dach2027', m.is_live, m.is_live AND m.in_review, x.streamer_id, x.channel, x.co_streamer, x.stats_at IS NOT NULL, coalesce(x.started_at, ''), coalesce(x.ended_at, ''),
	       coalesce(x.peak_viewers, 0), coalesce(x.unique_viewers, 0), coalesce(x.unique_chatters, 0), coalesce(x.live_views, 0),
	       coalesce(x.followers, 0), coalesce(x.subs, 0),
	       EXISTS (SELECT 1 FROM twitch_channels tc WHERE tc.channel = x.channel)
	         OR x.channel = 'own' AND EXISTS (SELECT 1 FROM streamer_twitch tw WHERE tw.streamer_id = x.streamer_id)
	FROM matches m
	LEFT JOIN matchdays md ON md.id = m.matchday_id
	JOIN teams ta ON ta.id = m.team_a
	JOIN teams tb ON tb.id = m.team_b
	LEFT JOIN streams x ON x.match_id = m.id`

func streamMatches(ctx context.Context, q querier, query string, args ...any) ([]StreamMatch, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StreamMatch{}
	for rows.Next() {
		var m StreamMatch
		var hasStats bool
		var st StreamStats
		if err := rows.Scan(&m.ID, &m.Stage, &m.MatchdayNo, &m.MatchdayFrom, &m.MatchdayTo, &m.Division, &m.ScheduledAt, &m.TeamA.ID, &m.TeamA.Slug, &m.TeamA.Name,
			&m.TeamB.ID, &m.TeamB.Slug, &m.TeamB.Name, &m.HasResult, &m.Fits, &m.DACH, &m.IsLive, &m.InReview, &m.StreamerID, &m.Channel, &m.CoStreamer,
			&hasStats, &st.StartedAt, &st.EndedAt, &st.PeakViewers, &st.UniqueViewers, &st.UniqueChatters, &st.LiveViews,
			&st.Followers, &st.Subs, &m.TwitchConnected); err != nil {
			return nil, err
		}
		if hasStats {
			m.Stats = &st
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// StreamerMatches are the streamer's own matches (from a week ago on, or
// without a result yet; undated last) and the open ones they could claim.
func (s *Store) StreamerMatches(ctx context.Context, streamerID int64, now time.Time) (mine, open []StreamMatch, err error) {
	if mine, err = streamMatches(ctx, s.db, streamMatchQuery+`
		WHERE x.streamer_id = ?1 AND (m.scheduled_at >= ?2 OR NOT m.has_result)
		ORDER BY m.scheduled_at NULLS LAST, m.id`, streamerID, stamp(now.Add(-judgeHistory))); err != nil {
		return nil, nil, err
	}
	open, err = streamMatches(ctx, s.db, streamMatchQuery+`
		JOIN seasons se ON se.id = m.season_id AND se.is_current
		WHERE x.match_id IS NULL AND m.scheduled_at > ?2 AND NOT m.has_result AND NOT m.is_live
		ORDER BY m.scheduled_at, m.id`, streamerID, stamp(now))
	return mine, open, err
}

func ownStream(ctx context.Context, q querier, streamerID, matchID int64) (StreamMatch, error) {
	ms, err := streamMatches(ctx, q, streamMatchQuery+" WHERE m.id = ?2 AND x.streamer_id = ?1", streamerID, matchID)
	if err != nil {
		return StreamMatch{}, err
	}
	if len(ms) == 0 {
		return StreamMatch{}, ErrNotStreamerOf
	}
	return ms[0], nil
}

func dachStream(ctx context.Context, q querier, matchID int64) (bool, error) {
	f, err := matchCompetitionFormat(ctx, q, matchID)
	return f == league.FormatDACH2027, err
}

// checkChannel refuses a league channel for a dach2027 match, and while
// another stream on it starts within ChannelGap of the match.
func checkChannel(ctx context.Context, q querier, matchID int64, channel *string) error {
	if channel == nil || *channel == ownChannel {
		return nil
	}
	if dach, err := dachStream(ctx, q, matchID); err != nil {
		return err
	} else if dach {
		return ErrOwnChannelOnly
	}
	var busy bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM streams x JOIN matches o ON o.id = x.match_id, matches m
		WHERE m.id = ?1 AND x.match_id <> ?1 AND x.channel = ?2 AND m.scheduled_at IS NOT NULL AND o.scheduled_at IS NOT NULL
		AND abs(unixepoch(o.scheduled_at) - unixepoch(m.scheduled_at)) < ?3)`, matchID, *channel, int(ChannelGap.Seconds())).Scan(&busy)
	if err == nil && busy {
		err = ErrChannelBusy
	}
	return err
}

func (s *Store) ClaimStream(ctx context.Context, streamerID, matchID int64, channel string, by *int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		var scheduledAt *string
		var taken, closed, current bool
		err := tx.QueryRowContext(ctx, `SELECT m.scheduled_at, EXISTS (SELECT 1 FROM streams WHERE match_id = m.id), m.has_result OR m.is_live, se.is_current
			FROM matches m JOIN seasons se ON se.id = m.season_id WHERE m.id = ?`, matchID).Scan(&scheduledAt, &taken, &closed, &current)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoMatch
		}
		if err != nil {
			return err
		}
		switch {
		case taken:
			return ErrStreamTaken
		case closed || !current || scheduledAt == nil || *scheduledAt <= stamp(now):
			return ErrMatchClosed
		}
		if err := checkChannel(ctx, tx, matchID, &channel); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO streams (match_id, streamer_id, channel, claimed_at) VALUES (?, ?, ?, ?)",
			matchID, streamerID, channel, stamp(now)); err != nil {
			return err
		}
		return auditStream(ctx, tx, by, "stream.claim", matchID, map[string]any{"channel": channel})
	})
}

func auditStream(ctx context.Context, tx *sql.Tx, by *int64, action string, matchID int64, detail map[string]any) error {
	target, err := matchTarget(ctx, tx, matchID)
	if err != nil {
		return err
	}
	return audit(ctx, tx, by, action, target, detail)
}

// CanRelease is whether the streamer may still hand the match back: until
// the deck check starts (S−60), or any time before it has a date.
func (m StreamMatch) CanRelease(now time.Time) bool { return !m.IsLive && m.JudgeMatch.CanRelease(now) }

func (s *Store) ReleaseStream(ctx context.Context, streamerID, matchID int64, by *int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		m, err := ownStream(ctx, tx, streamerID, matchID)
		if err != nil {
			return err
		}
		if !m.CanRelease(now) {
			return ErrReleaseTooLate
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM streams WHERE match_id = ?", matchID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE streamers SET active_match_id = NULL WHERE id = ? AND active_match_id = ?", streamerID, matchID); err != nil {
			return err
		}
		if err := dropCasterLinks(ctx, tx, matchID, by); err != nil {
			return err
		}
		return auditStream(ctx, tx, by, "stream.release", matchID, nil)
	})
}

func auditStreamSettings(channel, coStreamer *string) map[string]any {
	return map[string]any{"channel": orDash(channel), "coStreamer": orDash(coStreamer)}
}

// UpdateStream sets the channel and co-streamer of the streamer's match.
// From the deck check (S−60) on, only an admin changes the channel.
func (s *Store) UpdateStream(ctx context.Context, streamerID, matchID int64, channel string, coStreamer *string, admin bool, by *int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		m, err := ownStream(ctx, tx, streamerID, matchID)
		if err != nil {
			return err
		}
		if m.DACH && channel != ownChannel {
			return ErrOwnChannelOnly
		}
		diff := changed(auditStreamSettings(m.Channel, m.CoStreamer), auditStreamSettings(&channel, coStreamer))
		if len(diff["to"].(map[string]any)) == 0 {
			return nil
		}
		if _, moved := diff["to"].(map[string]any)["channel"]; moved {
			if !admin && !m.DACH && !m.JudgeMatch.CanRelease(now) {
				return ErrChannelLocked
			}
			if err := checkChannel(ctx, tx, matchID, &channel); err != nil {
				return err
			}
		}
		// A row edited here is no longer the import's, which then keeps it.
		if _, err := tx.ExecContext(ctx, "UPDATE streams SET channel = ?, co_streamer = ?, source_id = NULL WHERE match_id = ?",
			channel, coStreamer, matchID); err != nil {
			return err
		}
		return auditStream(ctx, tx, by, "stream.update", matchID, diff)
	})
}

// SetActiveStream makes the match the one the streamer's overlays show, or
// with active false stops it being that.
func (s *Store) SetActiveStream(ctx context.Context, streamerID, matchID int64, active bool) error {
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		if _, err := ownStream(ctx, tx, streamerID, matchID); err != nil {
			return err
		}
		var err error
		if active {
			_, err = tx.ExecContext(ctx, "UPDATE streamers SET active_match_id = ? WHERE id = ?", matchID, streamerID)
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE streamers SET active_match_id = NULL WHERE id = ? AND active_match_id = ?", streamerID, matchID)
		}
		return err
	})
}

func auditStats(st *StreamStats) map[string]any {
	if st == nil {
		return map[string]any{}
	}
	return map[string]any{
		"startedAt": st.StartedAt, "endedAt": st.EndedAt, "peakViewers": st.PeakViewers, "uniqueViewers": st.UniqueViewers,
		"uniqueChatters": st.UniqueChatters, "liveViews": st.LiveViews, "followers": st.Followers, "subs": st.Subs,
	}
}

// ReportStreamStats stores the stats of the streamer's match once it has
// started. Only the pay needs them, which dach2027 matches don't have.
func (s *Store) ReportStreamStats(ctx context.Context, streamerID, matchID int64, st StreamStats, by *int64, now time.Time) error {
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		m, err := ownStream(ctx, tx, streamerID, matchID)
		if err != nil {
			return err
		}
		if m.DACH {
			return ErrNoStreamStats
		}
		if m.ScheduledAt == nil || *m.ScheduledAt > stamp(now) {
			return ErrStreamNotStarted
		}
		if _, err := tx.ExecContext(ctx, `UPDATE streams SET stats_at = ?, started_at = ?, ended_at = ?, peak_viewers = ?, unique_viewers = ?,
			unique_chatters = ?, live_views = ?, followers = ?, subs = ? WHERE match_id = ?`,
			stamp(now), st.StartedAt, st.EndedAt, st.PeakViewers, st.UniqueViewers, st.UniqueChatters, st.LiveViews, st.Followers, st.Subs,
			matchID); err != nil {
			return err
		}
		return auditStream(ctx, tx, by, "stream.stats", matchID, changed(auditStats(m.Stats), auditStats(&st)))
	})
}

type Lore struct{ Table, A, B int }

// loreTables is how many tables the lore counters show at least: a duel's four,
// and the captains' Bo1 where one can decide it.
func loreTables(ctx context.Context, q querier, matchID int64) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT CASE WHEN competition_format IS NOT 'dach2027' THEN 3
		WHEN stage IN ('semi1', 'semi2', 'final') THEN 5 ELSE 4 END FROM matches WHERE id = ?`, matchID).Scan(&n)
	return n, err
}

func streamLore(ctx context.Context, q querier, matchID int64) ([]Lore, error) {
	n, err := loreTables(ctx, q, matchID)
	if err != nil {
		return nil, err
	}
	out := make([]Lore, n)
	for i := range out {
		out[i].Table = i + 1
	}
	rows, err := q.QueryContext(ctx, "SELECT table_no, lore_a, lore_b FROM stream_lore WHERE match_id = ? ORDER BY table_no", matchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var l Lore
		if err := rows.Scan(&l.Table, &l.A, &l.B); err != nil {
			return nil, err
		}
		for len(out) < l.Table {
			out = append(out, Lore{Table: len(out) + 1})
		}
		out[l.Table-1] = l
	}
	return out, rows.Err()
}

func (s *Store) StreamLore(ctx context.Context, streamerID, matchID int64) ([]Lore, error) {
	if _, err := ownStream(ctx, s.db, streamerID, matchID); err != nil {
		return nil, err
	}
	return streamLore(ctx, s.db, matchID)
}

func (s *Store) SetStreamLore(ctx context.Context, streamerID, matchID int64, l Lore, now time.Time) error {
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		if _, err := ownStream(ctx, tx, streamerID, matchID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO stream_lore (match_id, table_no, lore_a, lore_b, updated_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (match_id, table_no) DO UPDATE SET lore_a = excluded.lore_a, lore_b = excluded.lore_b, updated_at = excluded.updated_at`,
			matchID, l.Table, l.A, l.B, stamp(now))
		return err
	})
}

// ActiveStream is the match the streamer's overlays show: the one they made
// active, else their running match, else their next dated one without a
// result (one more than 6 hours past its start only when nothing is ahead,
// so a match whose result never came in doesn't hold the overlay); 0 for none.
func (s *Store) ActiveStream(ctx context.Context, st Streamer, now time.Time) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT m.id FROM streams x JOIN matches m ON m.id = x.match_id
		WHERE x.streamer_id = ?1 AND (m.id = ?2 OR m.is_live OR m.scheduled_at IS NOT NULL AND NOT m.has_result)
		ORDER BY m.id = ?2 DESC, (m.is_live AND NOT m.in_review) DESC, m.scheduled_at < ?3, m.scheduled_at, m.id LIMIT 1`,
		st.ID, st.ActiveMatchID, stamp(now.Add(-6*time.Hour))).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

type OverlayTeam struct {
	MatchTeam
	LogoPath *string
}

type OverlayMatch struct {
	ID           int64
	Stage        string
	MatchdayNo   *int
	Division     *int
	ScheduledAt  *string
	TeamA, TeamB OverlayTeam
	Lore         []Lore
}

func (s *Store) OverlayMatch(ctx context.Context, matchID int64) (OverlayMatch, error) {
	var m OverlayMatch
	err := s.db.QueryRowContext(ctx, `SELECT m.id, m.stage, md.no,
		(SELECT division FROM season_teams WHERE season_id = m.season_id AND team_id = m.team_a), m.scheduled_at,
		ta.id, ta.slug, ta.name, ta.logo_path, tb.id, tb.slug, tb.name, tb.logo_path
		FROM matches m LEFT JOIN matchdays md ON md.id = m.matchday_id
		JOIN teams ta ON ta.id = m.team_a JOIN teams tb ON tb.id = m.team_b WHERE m.id = ?`, matchID).
		Scan(&m.ID, &m.Stage, &m.MatchdayNo, &m.Division, &m.ScheduledAt, &m.TeamA.ID, &m.TeamA.Slug, &m.TeamA.Name, &m.TeamA.LogoPath,
			&m.TeamB.ID, &m.TeamB.Slug, &m.TeamB.Name, &m.TeamB.LogoPath)
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNoMatch
	}
	if err != nil {
		return m, err
	}
	m.Lore, err = streamLore(ctx, s.db, matchID)
	return m, err
}

type StreamRef struct {
	ID         int64
	Slug, Name string
}

type AdminStream struct {
	MatchID     int64
	DACH        bool
	ScheduledAt *string
	Stage       string
	MatchdayNo  *int
	Division    *int
	TeamA       MatchTeam
	TeamB       MatchTeam
	Streamer    StreamRef
	Channel     *string
	CoStreamer  *string
	Stats       *StreamStats
}

// AdminStreams are a season's streams by date, undated last.
func (s *Store) AdminStreams(ctx context.Context, seasonID int64) ([]AdminStream, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT m.id, m.competition_format IS 'dach2027', m.scheduled_at, m.stage, md.no,
		(SELECT division FROM season_teams WHERE season_id = m.season_id AND team_id = m.team_a),
		ta.id, ta.slug, ta.name, tb.id, tb.slug, tb.name, st.id, st.slug, st.name, x.channel, x.co_streamer,
		x.stats_at IS NOT NULL, coalesce(x.started_at, ''), coalesce(x.ended_at, ''), coalesce(x.peak_viewers, 0),
		coalesce(x.unique_viewers, 0), coalesce(x.unique_chatters, 0), coalesce(x.live_views, 0), coalesce(x.followers, 0), coalesce(x.subs, 0)
		FROM streams x JOIN matches m ON m.id = x.match_id JOIN streamers st ON st.id = x.streamer_id
		LEFT JOIN matchdays md ON md.id = m.matchday_id
		JOIN teams ta ON ta.id = m.team_a JOIN teams tb ON tb.id = m.team_b
		WHERE m.season_id = ? ORDER BY m.scheduled_at NULLS LAST, m.id`, seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminStream{}
	for rows.Next() {
		var x AdminStream
		var hasStats bool
		var st StreamStats
		if err := rows.Scan(&x.MatchID, &x.DACH, &x.ScheduledAt, &x.Stage, &x.MatchdayNo, &x.Division, &x.TeamA.ID, &x.TeamA.Slug, &x.TeamA.Name,
			&x.TeamB.ID, &x.TeamB.Slug, &x.TeamB.Name, &x.Streamer.ID, &x.Streamer.Slug, &x.Streamer.Name, &x.Channel, &x.CoStreamer,
			&hasStats, &st.StartedAt, &st.EndedAt, &st.PeakViewers, &st.UniqueViewers, &st.UniqueChatters, &st.LiveViews,
			&st.Followers, &st.Subs); err != nil {
			return nil, err
		}
		if hasStats {
			x.Stats = &st
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// StreamerRefs are all profiles by name, for assigning one to a match.
func (s *Store) StreamerRefs(ctx context.Context) ([]StreamRef, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, slug, name FROM streamers ORDER BY name COLLATE NOCASE, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StreamRef{}
	for rows.Next() {
		var r StreamRef
		if err := rows.Scan(&r.ID, &r.Slug, &r.Name); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type streamRow struct {
	streamerID          int64
	streamer            string
	channel, coStreamer *string
}

func (r *streamRow) audit() map[string]any {
	if r == nil {
		return map[string]any{"streamer": "–", "channel": "–", "coStreamer": "–"}
	}
	return map[string]any{"streamer": r.streamer, "channel": orDash(r.channel), "coStreamer": orDash(r.coStreamer)}
}

func currentStream(ctx context.Context, q querier, matchID int64) (*streamRow, error) {
	var r streamRow
	err := q.QueryRowContext(ctx, `SELECT x.streamer_id, st.name, x.channel, x.co_streamer FROM streams x
		JOIN streamers st ON st.id = x.streamer_id WHERE x.match_id = ?`, matchID).Scan(&r.streamerID, &r.streamer, &r.channel, &r.coStreamer)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &r, err
}

// setStream makes the match's streams row say want (nil: none). A new
// streamer starts without stats and lore. It audits stream.assign if
// anything changed.
func setStream(ctx context.Context, tx *sql.Tx, matchID int64, want *streamRow, by *int64, now time.Time) error {
	old, err := currentStream(ctx, tx, matchID)
	if err != nil {
		return err
	}
	if want != nil {
		if dach, err := dachStream(ctx, tx, matchID); err != nil {
			return err
		} else if dach {
			own := ownChannel
			want.channel = &own
		}
		if err := tx.QueryRowContext(ctx, "SELECT name FROM streamers WHERE id = ?", want.streamerID).Scan(&want.streamer); errors.Is(err, sql.ErrNoRows) {
			return ErrNoStreamer
		} else if err != nil {
			return err
		}
	}
	diff := changed(old.audit(), want.audit())
	if len(diff["to"].(map[string]any)) == 0 {
		return nil
	}
	switch {
	case want == nil:
		_, err = tx.ExecContext(ctx, "DELETE FROM streams WHERE match_id = ?", matchID)
	case old == nil || old.streamerID != want.streamerID:
		if _, err = tx.ExecContext(ctx, "DELETE FROM streams WHERE match_id = ?", matchID); err == nil {
			_, err = tx.ExecContext(ctx, "INSERT INTO streams (match_id, streamer_id, channel, co_streamer, claimed_at) VALUES (?, ?, ?, ?, ?)",
				matchID, want.streamerID, want.channel, want.coStreamer, stamp(now))
		}
	default:
		_, err = tx.ExecContext(ctx, "UPDATE streams SET channel = ?, co_streamer = ?, source_id = NULL WHERE match_id = ?",
			want.channel, want.coStreamer, matchID)
	}
	if err != nil {
		return err
	}
	if old != nil && (want == nil || old.streamerID != want.streamerID) {
		if _, err := tx.ExecContext(ctx, "UPDATE streamers SET active_match_id = NULL WHERE id = ? AND active_match_id = ?", old.streamerID, matchID); err != nil {
			return err
		}
		if err := dropCasterLinks(ctx, tx, matchID, by); err != nil {
			return err
		}
	}
	return auditStream(ctx, tx, by, "stream.assign", matchID, diff)
}

// dropCasterLinks ends the match's caster links, which its streamer handed
// out, once the match changes hands.
func dropCasterLinks(ctx context.Context, tx *sql.Tx, matchID int64, by *int64) error {
	res, err := tx.ExecContext(ctx, "DELETE FROM caster_links WHERE match_id = ?", matchID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return err
	}
	return auditStream(ctx, tx, by, "caster_link.delete", matchID, map[string]any{"links": n, "streamChanged": true})
}

// AssignStream is the admin's way to set a match's streamer (nil: none),
// past the claim rules except a clash on a league channel.
func (s *Store) AssignStream(ctx context.Context, matchID int64, streamerID *int64, channel, coStreamer *string, by *int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM matches WHERE id = ?)", matchID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNoMatch
		}
		if streamerID == nil {
			return setStream(ctx, tx, matchID, nil, by, now)
		}
		if err := checkChannel(ctx, tx, matchID, channel); err != nil {
			return err
		}
		return setStream(ctx, tx, matchID, &streamRow{streamerID: *streamerID, channel: channel, coStreamer: coStreamer}, by, now)
	})
}

// scheduleStream sets the streamer the admin's schedule picked, keeping the
// channel and co-streamer.
func scheduleStream(ctx context.Context, tx *sql.Tx, matchID int64, streamerID *int64, by *int64) error {
	if streamerID == nil {
		return setStream(ctx, tx, matchID, nil, by, time.Now())
	}
	want := &streamRow{streamerID: *streamerID}
	old, err := currentStream(ctx, tx, matchID)
	if err != nil {
		return err
	}
	if old != nil {
		want.channel, want.coStreamer = old.channel, old.coStreamer
	}
	return setStream(ctx, tx, matchID, want, by, time.Now())
}

type PublicStream struct {
	MatchID      int64
	SeasonID     int64
	DACH         bool
	ScheduledAt  *string
	Stage        string
	MatchdayNo   *int
	Division     *int
	TeamA, TeamB MatchTeam
	Streamer     StreamRef
	Public       bool
	CoStreamer   *string
	Channel      *string
	StreamURL    *string
	VodURL       *string
	IsLive       bool
	InReview     bool
	HasResult    bool
}

const publicStreamQuery = `SELECT m.id, m.season_id, m.competition_format IS 'dach2027', m.scheduled_at, m.stage, md.no,
	(SELECT division FROM season_teams WHERE season_id = m.season_id AND team_id = m.team_a),
	ta.id, ta.slug, ta.name, tb.id, tb.slug, tb.name, st.id, st.slug, st.name, st.public, x.co_streamer, x.channel,
	coalesce(m.stream_url,
	         CASE WHEN x.channel IN ('ltd1', 'ltd2') THEN (SELECT 'https://www.twitch.tv/' || login FROM twitch_channels WHERE channel = x.channel)
	              WHEN x.channel = 'own' AND st.public THEN coalesce(st.stream_url, st.twitch) END),
	m.vod_url, m.is_live AND NOT m.in_review, m.is_live AND m.in_review, m.has_result
	FROM streams x JOIN matches m ON m.id = x.match_id JOIN streamers st ON st.id = x.streamer_id
	LEFT JOIN matchdays md ON md.id = m.matchday_id
	JOIN teams ta ON ta.id = m.team_a JOIN teams tb ON tb.id = m.team_b`

func publicStreams(ctx context.Context, q querier, where string, args ...any) ([]PublicStream, error) {
	rows, err := q.QueryContext(ctx, publicStreamQuery+" WHERE "+where+" ORDER BY m.scheduled_at DESC NULLS LAST, m.id DESC", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PublicStream{}
	for rows.Next() {
		var p PublicStream
		if err := rows.Scan(&p.MatchID, &p.SeasonID, &p.DACH, &p.ScheduledAt, &p.Stage, &p.MatchdayNo, &p.Division, &p.TeamA.ID, &p.TeamA.Slug,
			&p.TeamA.Name, &p.TeamB.ID, &p.TeamB.Slug, &p.TeamB.Name, &p.Streamer.ID, &p.Streamer.Slug, &p.Streamer.Name, &p.Public,
			&p.CoStreamer, &p.Channel, &p.StreamURL, &p.VodURL, &p.IsLive, &p.InReview, &p.HasResult); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PublicStreams are a season's streams, newest first.
func (s *Store) PublicStreams(ctx context.Context, seasonID int64) ([]PublicStream, error) {
	return publicStreams(ctx, s.db, "m.season_id = ?", seasonID)
}

// StreamerStreams are all of a streamer's streams, newest first.
func (s *Store) StreamerStreams(ctx context.Context, streamerID int64) ([]PublicStream, error) {
	return publicStreams(ctx, s.db, "x.streamer_id = ?", streamerID)
}

type PublicStreamer struct {
	Streamer
	Streams, LtdStreams int
}

// PublicStreamers are the public profiles by name, with their streams over all seasons.
func (s *Store) PublicStreamers(ctx context.Context) ([]PublicStreamer, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+prefixed("st.", streamerColumns)+`,
		(SELECT count(*) FROM streams x WHERE x.streamer_id = st.id),
		(SELECT count(*) FROM streams x WHERE x.streamer_id = st.id AND x.channel IN ('ltd1', 'ltd2'))
		FROM streamers st WHERE st.public ORDER BY st.name COLLATE NOCASE, st.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PublicStreamer{}
	for rows.Next() {
		var p PublicStreamer
		if err := rows.Scan(&p.ID, &p.AccountID, &p.Slug, &p.Name, &p.Bio, &p.Twitch, &p.YouTube, &p.Instagram, &p.TwitterX,
			&p.Facebook, &p.StreamURL, &p.Discord, &p.Public, &p.PhotoPath, &p.HasOverlay, &p.ActiveMatchID, &p.ConsentAt,
			&p.Streams, &p.LtdStreams); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
