package store

import (
	"context"
	"errors"
	"time"
)

// ErrStakeholderConflict: the person serves another team this season, so
// they could act for both sides of a duel.
var ErrStakeholderConflict = errors.New("person serves another team this season")

// stakeholderTeams lists the teams of the season that the account serves
// at now as manager, active roster deputy or, once player_accounts exists, as
// the verified account of a roster player.
func stakeholderTeams(ctx context.Context, q querier, seasonID, accountID int64, now time.Time) (map[int64]bool, error) {
	linked := ""
	if ok, err := stakeholderTable(ctx, q, "player_accounts"); err != nil {
		return nil, err
	} else if ok {
		linked = `
		UNION
		SELECT m.team_id FROM player_accounts pa
		JOIN roster_memberships m ON m.season_id = ?1 AND m.player_id = pa.player_id
		WHERE pa.account_id = ?2 AND pa.revoked_at IS NULL
		  AND m.joined_at <= ?3 AND (m.left_at IS NULL OR m.left_at > ?3)`
	}
	rows, err := q.QueryContext(ctx, `
		SELECT tm.team_id FROM team_managers tm
		JOIN account_roles r ON r.account_id = tm.account_id AND r.role = 'manager'
		JOIN season_teams st ON st.team_id = tm.team_id AND st.season_id = ?1
		WHERE tm.account_id = ?2
		UNION
		SELECT d.team_id FROM team_deputies d
		JOIN roster_memberships m ON m.season_id = d.season_id AND m.team_id = d.team_id AND m.player_id = d.player_id
		WHERE d.season_id = ?1 AND d.account_id = ?2 AND d.revoked_at IS NULL
		  AND m.joined_at <= ?3 AND (m.left_at IS NULL OR m.left_at > ?3)`+linked,
		seasonID, accountID, stamp(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var team int64
		if err := rows.Scan(&team); err != nil {
			return nil, err
		}
		out[team] = true
	}
	return out, rows.Err()
}

func stakeholderTable(ctx context.Context, q querier, name string) (bool, error) {
	var ok bool
	err := q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?)", name).Scan(&ok)
	return ok, err
}
