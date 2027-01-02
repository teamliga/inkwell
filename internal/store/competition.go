package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"inkwell/internal/league"
)

// ErrFormatPinned refuses a season's format change once something of the
// season was played under the old one: a match with a result, games, decks,
// room events or a live state, or a tournament that left setup.
var ErrFormatPinned = errors.New("season has matches or tournaments played under its format")

var ErrUnknownMatch = errors.New("no such match")

// competitionColumn is the stored value; league.FormatLegacy is "" in Go.
func competitionColumn(f league.CompetitionFormat) string {
	if f == league.FormatLegacy {
		return "legacy"
	}
	return string(f)
}

func parseCompetitionColumn(table string, id int64, v string) (league.CompetitionFormat, error) {
	f, err := league.ParseCompetitionFormat(v)
	if err != nil {
		return f, fmt.Errorf("%s.competition_format of %d: %w", table, id, err)
	}
	return f, nil
}

// SeasonCompetitionFormat is the format a season's new matches and
// tournaments are pinned to.
func (s *Store) SeasonCompetitionFormat(ctx context.Context, seasonID int64) (league.CompetitionFormat, error) {
	return seasonCompetitionFormat(ctx, s.db, seasonID)
}

// MatchCompetitionFormat is the format a match, and so its live room and its
// replay, is played under.
func (s *Store) MatchCompetitionFormat(ctx context.Context, matchID int64) (league.CompetitionFormat, error) {
	return matchCompetitionFormat(ctx, s.db, matchID)
}

func matchCompetitionFormat(ctx context.Context, q querier, matchID int64) (league.CompetitionFormat, error) {
	var v string
	err := q.QueryRowContext(ctx, "SELECT competition_format FROM matches WHERE id = ?", matchID).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrUnknownMatch
	}
	if err != nil {
		return "", err
	}
	return parseCompetitionColumn("matches", matchID, v)
}

// TournamentCompetitionFormat is the format a tournament (the preseason
// qualifier) is played under.
func (s *Store) TournamentCompetitionFormat(ctx context.Context, tournamentID int64) (league.CompetitionFormat, error) {
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT competition_format FROM tournaments WHERE id = ?", tournamentID).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoTournament
	}
	if err != nil {
		return "", err
	}
	return parseCompetitionColumn("tournaments", tournamentID, v)
}

// SetCompetitionFormat changes a season's format and re-pins its matches and
// tournaments, as long as none of them was played yet (ErrFormatPinned).
func (s *Store) SetCompetitionFormat(ctx context.Context, seasonID int64, f league.CompetitionFormat, by *int64) error {
	if _, err := league.ParseCompetitionFormat(string(f)); err != nil {
		return err
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		var name, was string
		err := tx.QueryRowContext(ctx, "SELECT name, competition_format FROM seasons WHERE id = ?", seasonID).Scan(&name, &was)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoSeason
		}
		if err != nil {
			return err
		}
		to := competitionColumn(f)
		if was == to {
			return nil
		}
		var played bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM matches m WHERE m.season_id = ?1 AND (m.has_result OR m.published OR m.is_live OR m.score_a IS NOT NULL
				OR EXISTS (SELECT 1 FROM games g WHERE g.match_id = m.id)
				OR EXISTS (SELECT 1 FROM deck_submissions d WHERE d.match_id = m.id)
				OR EXISTS (SELECT 1 FROM room_events e WHERE e.match_id = m.id))
			UNION ALL
			SELECT 1 FROM tournaments t WHERE t.season_id = ?1 AND t.status <> 'setup')`, seasonID).Scan(&played)
		if err != nil {
			return err
		}
		if played {
			return ErrFormatPinned
		}
		// Tournaments follow their season into and out of dach2027 and so its
		// rating, as tournaments_default_rating_season does on creation. A
		// qualifier an admin rated for this season from another one has to
		// be unassigned first; one rated for another season keeps that
		// season's format.
		if to != "dach2027" {
			var rated int64
			err := tx.QueryRowContext(ctx, `SELECT id FROM tournaments WHERE rating_season_id = ?1 AND season_id IS NOT ?1
				ORDER BY id LIMIT 1`, seasonID).Scan(&rated)
			if err == nil {
				return fmt.Errorf("%w: tournament %d of another season is rated for it", ErrFormatPinned, rated)
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		stmts := []string{"tournaments SET rating_season_id = NULL WHERE rating_season_id = ?2 AND ?1 <> 'dach2027'",
			"seasons SET competition_format = ?1 WHERE id = ?2",
			"matches SET competition_format = ?1 WHERE season_id = ?2",
			"streams SET channel = 'own' WHERE ?1 = 'dach2027' AND match_id IN (SELECT id FROM matches WHERE season_id = ?2)",
			"tournaments SET competition_format = ?1 WHERE coalesce(rating_season_id, season_id) = ?2",
			`tournaments SET rating_season_id = season_id WHERE season_id = ?2 AND rating_season_id IS NULL AND ?1 = 'dach2027'
             AND COALESCE((SELECT json_extract(l.detail, '$.to.ratingSeason') IS NOT NULL FROM audit_log l
                 WHERE l.action = 'tournament.rating_season' AND json_extract(l.detail, '$.tournament') = tournaments.id
                 ORDER BY l.id DESC LIMIT 1), 1)`}
		for _, table := range stmts {
			if _, err := tx.ExecContext(ctx, "UPDATE "+table, to, seasonID); err != nil {
				return err
			}
		}
		return audit(ctx, tx, by, "season.competition", name, map[string]any{"from": was, "to": to})
	})
}
