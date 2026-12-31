package store

import (
	"context"
	"time"

	"inkwell/internal/draft"
)

// JudgeCall is an open call for a judge from a dach2027 duel room.
type JudgeCall struct {
	MatchID, Seq int64
	At           time.Time
	// 0: no particular table.
	Table int
	// The team that called; nil when an admin did.
	Team         *string
	Note         string
	TeamA, TeamB MatchTeam
	Stage        string
	MatchdayNo   *int
	Taken        bool
	// Who took it: the id is nil once the account is gone, the name also without one.
	TakenBy     *int64
	TakenByName *string
	// The account asking belongs to one of the teams.
	Conflict bool
}

// callEvents are the calls (e) of a duel (m) since its last reset.
const callEvents = `e.match_id = m.id AND e.type = 'escalate' AND m.competition_format = 'dach2027'
	AND e.seq > coalesce((SELECT max(seq) FROM room_events WHERE match_id = m.id AND type = 'reset'), 0)`

// inDuelTeams says whether the account ?1 belongs to a team of the duel m: as
// its manager or deputy, or as a player on its roster.
const inDuelTeams = `(EXISTS (SELECT 1 FROM team_managers tm JOIN account_roles r ON r.account_id = tm.account_id AND r.role = 'manager'
	           WHERE tm.account_id = ?1 AND tm.team_id IN (m.team_a, m.team_b))
	OR EXISTS (SELECT 1 FROM team_deputies WHERE account_id = ?1 AND season_id = m.season_id AND team_id IN (m.team_a, m.team_b) AND revoked_at IS NULL)
	OR EXISTS (SELECT 1 FROM player_accounts pa JOIN roster_memberships rm ON rm.player_id = pa.player_id
	           WHERE pa.account_id = ?1 AND pa.revoked_at IS NULL AND rm.season_id = m.season_id AND rm.team_id IN (m.team_a, m.team_b) AND rm.left_at IS NULL))`

// inDuelTeam says whether the account belongs to one of the duel's teams.
func inDuelTeam(ctx context.Context, q querier, accountID, matchID int64) (own bool, err error) {
	err = q.QueryRowContext(ctx, `SELECT `+inDuelTeams+` FROM matches m WHERE m.id = ?2`, accountID, matchID).Scan(&own)
	return own, err
}

// JudgeCalls are all open calls as accountID sees them, oldest first.
func (s *Store) JudgeCalls(ctx context.Context, accountID int64) ([]JudgeCall, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT m.id, e.seq, e.created_at, coalesce(e.payload ->> 'table', 0), t.name, coalesce(e.payload ->> 'note', ''),
		       ta.id, ta.slug, ta.name, tb.id, tb.slug, tb.name, m.stage, md.no,
		       k.seq IS NOT NULL, k.account_id, nullif(ka.name, ''), `+inDuelTeams+`
		FROM room_events e
		JOIN matches m ON `+callEvents+`
		JOIN teams ta ON ta.id = m.team_a
		JOIN teams tb ON tb.id = m.team_b
		LEFT JOIN matchdays md ON md.id = m.matchday_id
		LEFT JOIN teams t ON t.id = e.team_id
		LEFT JOIN room_events k ON k.match_id = e.match_id AND k.type = '`+draft.EvEscalationTaken+`' AND k.payload ->> 'escalation' = e.seq
		LEFT JOIN accounts ka ON ka.id = k.account_id
		WHERE NOT EXISTS (SELECT 1 FROM room_events c
			WHERE c.match_id = e.match_id AND c.type = '`+draft.EvEscalationClosed+`' AND c.payload ->> 'escalation' = e.seq)
		ORDER BY e.created_at, m.id, e.seq`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []JudgeCall{}
	for rows.Next() {
		var c JudgeCall
		var at string
		if err := rows.Scan(&c.MatchID, &c.Seq, &at, &c.Table, &c.Team, &c.Note, &c.TeamA.ID, &c.TeamA.Slug, &c.TeamA.Name,
			&c.TeamB.ID, &c.TeamB.Slug, &c.TeamB.Name, &c.Stage, &c.MatchdayNo, &c.Taken, &c.TakenBy, &c.TakenByName, &c.Conflict); err != nil {
			return nil, err
		}
		if c.At, err = time.Parse(time.RFC3339, at); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
