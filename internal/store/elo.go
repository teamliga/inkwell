package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"inkwell/internal/league"
)

// EloSettings is a season's ELO configuration.
type EloSettings struct {
	Start            int
	K                int
	IncludesPlayoffs bool
	// Prize amounts for the top places, best first; nil for none. Always nil in
	// a dach2027 season: the 2027 concept has no prize pool (§12).
	Prizes []int
}

func (s *Store) EloSettings(ctx context.Context, seasonID int64) (EloSettings, error) {
	var e EloSettings
	var prizes sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT start_elo, k_factor, elo_includes_playoffs, CASE WHEN competition_format = 'dach2027' THEN NULL ELSE elo_prizes END
		FROM seasons WHERE id = ?`, seasonID).
		Scan(&e.Start, &e.K, &e.IncludesPlayoffs, &prizes)
	if err != nil {
		return e, err
	}
	if prizes.Valid {
		if err := json.Unmarshal([]byte(prizes.String), &e.Prizes); err != nil {
			return e, fmt.Errorf("seasons.elo_prizes of season %d: %w", seasonID, err)
		}
	}
	return e, nil
}

// EloGame is one played game, with player ids and the winner ("a", "b" or "draw").
type EloGame struct {
	PlayerA, PlayerB int64
	Winner           string
}

// EloGames lists a season's games in the order they were played: by match date
// (undated matches last), match, table and game. Only finished, published matches
// count, without awarded games (they weren't played) or tables missing a player.
// Playoff matches count if knockouts is set; relegation matches never do, as
// on the original.
func (s *Store) EloGames(ctx context.Context, seasonID int64, knockouts bool) ([]EloGame, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.player_a, p.player_b, g.winner
		FROM matches m
		JOIN pairings p ON p.match_id = m.id
		JOIN games g ON g.match_id = p.match_id AND g.table_no = p.table_no
		WHERE m.season_id = ? AND m.published AND m.has_result AND NOT g.awarded
		  AND p.player_a IS NOT NULL AND p.player_b IS NOT NULL
		  AND (? OR m.stage = 'regular') AND m.stage NOT IN ('div1_relegation', 'qualifier_relegation')
		ORDER BY m.scheduled_at IS NULL, m.scheduled_at, m.id, p.table_no, g.game_no`, seasonID, knockouts)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EloGame{}
	for rows.Next() {
		var g EloGame
		if err := rows.Scan(&g.PlayerA, &g.PlayerB, &g.Winner); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// SeasonPlayer is a player of a season and the team they played for.
type SeasonPlayer struct {
	ID int64
	Player
	Team     league.Team
	Division int
	// The team was only there for the qualifier relegation.
	Qualifier bool
}

// SeasonPlayers lists a season's rostered players, plus players who played a
// finished, published match for a team they aren't rostered with (under the team
// of their first such match), counting only the matches EloGames counts. A player
// is listed once.
func (s *Store) SeasonPlayers(ctx context.Context, seasonID int64, knockouts bool) ([]SeasonPlayer, error) {
	rows, err := s.db.QueryContext(ctx, `
		WITH played AS (
			SELECT m.season_id, p.player_a AS player_id, m.team_a AS team_id, m.scheduled_at, m.id AS match_id
			FROM matches m JOIN pairings p ON p.match_id = m.id
			WHERE m.published AND m.has_result AND p.player_a IS NOT NULL
			  AND (?2 OR m.stage = 'regular') AND m.stage NOT IN ('div1_relegation', 'qualifier_relegation')
			UNION ALL
			SELECT m.season_id, p.player_b, m.team_b, m.scheduled_at, m.id
			FROM matches m JOIN pairings p ON p.match_id = m.id
			WHERE m.published AND m.has_result AND p.player_b IS NOT NULL
			  AND (?2 OR m.stage = 'regular') AND m.stage NOT IN ('div1_relegation', 'qualifier_relegation')
		), entries AS (
			SELECT player_id, team_id, 0 AS ord, '' AS scheduled_at, 0 AS match_id
			FROM rosters WHERE season_id = ?1
			UNION ALL
			SELECT player_id, team_id, 1, COALESCE(scheduled_at, '~'), match_id
			FROM played
			WHERE season_id = ?1 AND player_id NOT IN (SELECT player_id FROM rosters WHERE season_id = ?1)
		)
		SELECT pl.id, pl.slug, pl.name, pl.nickname, `+shownPhoto+`, t.slug, t.name, t.logo_path IS NOT NULL,
		       st.division, st.is_qualifier
		FROM entries e
		JOIN players pl ON pl.id = e.player_id
		JOIN teams t ON t.id = e.team_id
		JOIN season_teams st ON st.season_id = ?1 AND st.team_id = e.team_id
		ORDER BY e.ord, e.scheduled_at, e.match_id`, seasonID, knockouts)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[int64]bool{}
	out := []SeasonPlayer{}
	for rows.Next() {
		var p SeasonPlayer
		err := rows.Scan(&p.ID, &p.Slug, &p.Name, &p.Nickname, &p.Photo, &p.Team.Slug, &p.Team.Name, &p.Team.HasLogo,
			&p.Division, &p.Qualifier)
		if err != nil {
			return nil, err
		}
		if !seen[p.ID] {
			seen[p.ID] = true
			out = append(out, p)
		}
	}
	return out, rows.Err()
}
