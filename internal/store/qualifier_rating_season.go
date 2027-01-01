package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

var (
	// A round was started: the Bo3s may already be captured for the season.
	ErrRatingSeasonLocked = errors.New("the qualifier's rating season is locked once play started")
	// Only dach2027 seasons rate individual Bo3s.
	ErrRatingSeasonNotDach        = errors.New("the rating season isn't a dach2027 season")
	ErrRatingSeasonReasonRequired = errors.New("assigning a rating season needs a reason")
)

const maxRatingSeasonReason = 500

type TournamentRating struct {
	SeasonID       *int64
	RatingSeasonID *int64
	Format         string
	Locked         bool
	// The latest admin assignment, from the audit log; nil if the link is
	// still the one set on creation.
	Assignment *RatingAssignment
}

type RatingAssignment struct {
	Reason string
	At     string
	By     *string
}

// TournamentRatingSeason reads which seasons a tournament decides and is
// rated for, and whether the rating link can still change.
func (s *Store) TournamentRatingSeason(ctx context.Context, tournamentID int64) (TournamentRating, error) {
	_, r, err := tournamentRating(ctx, s.db, tournamentID)
	if err != nil {
		return r, err
	}
	var a RatingAssignment
	var assigned *int64
	err = s.db.QueryRowContext(ctx, `SELECT json_extract(l.detail, '$.reason'), l.at, nullif(a.name, ''), json_extract(l.detail, '$.to.ratingSeason')
		FROM audit_log l LEFT JOIN accounts a ON a.id = l.account_id
		WHERE l.action = 'tournament.rating_season' AND json_extract(l.detail, '$.tournament') = ?
		ORDER BY l.id DESC LIMIT 1`, tournamentID).Scan(&a.Reason, &a.At, &a.By, &assigned)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return r, nil
	case err != nil:
		return r, err
	}
	// A season format change can supersede the latest manual assignment.
	if sameID(assigned, r.RatingSeasonID) {
		r.Assignment = &a
	}
	return r, nil
}

func tournamentRating(ctx context.Context, q querier, id int64) (string, TournamentRating, error) {
	var name string
	var r TournamentRating
	err := q.QueryRowContext(ctx, `SELECT name, season_id, rating_season_id, coalesce(competition_format, 'legacy'),
		status <> 'setup' OR EXISTS (SELECT 1 FROM rounds WHERE tournament_id = tournaments.id)
		FROM tournaments WHERE id = ?`, id).Scan(&name, &r.SeasonID, &r.RatingSeasonID, &r.Format, &r.Locked)
	if errors.Is(err, sql.ErrNoRows) {
		return "", r, ErrNoTournament
	}
	return name, r, err
}

// SetTournamentRatingSeason sets tournaments.rating_season_id (migration
// 032), nil for none, until a round is started (ErrRatingSeasonLocked).
// Bo3s are captured in dach2027 only, so a rated tournament is pinned to it.
func (s *Store) SetTournamentRatingSeason(ctx context.Context, tournamentID int64, ratingSeason *int64, reason string, by *int64) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return ErrRatingSeasonReasonRequired
	}
	if utf8.RuneCountInString(reason) > maxRatingSeasonReason {
		return fmt.Errorf("%w: reason longer than %d characters", ErrRatingSeasonReasonRequired, maxRatingSeasonReason)
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		name, old, err := tournamentRating(ctx, tx, tournamentID)
		if err != nil {
			return err
		}
		if sameID(old.RatingSeasonID, ratingSeason) {
			return nil
		}
		if old.Locked {
			return ErrRatingSeasonLocked
		}
		format := "legacy"
		if ratingSeason != nil {
			var f string
			err := tx.QueryRowContext(ctx, "SELECT competition_format FROM seasons WHERE id = ?", *ratingSeason).Scan(&f)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNoSeason
			}
			if err != nil {
				return err
			}
			if f != "dach2027" {
				return fmt.Errorf("%w: season %d", ErrRatingSeasonNotDach, *ratingSeason)
			}
			format = f
		} else if old.SeasonID != nil {
			if err := tx.QueryRowContext(ctx, "SELECT competition_format FROM seasons WHERE id = ?", *old.SeasonID).Scan(&format); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE tournaments SET competition_format = ?, rating_season_id = ? WHERE id = ?",
			format, ratingSeason, tournamentID); err != nil {
			return err
		}
		return audit(ctx, tx, by, "tournament.rating_season", name, map[string]any{
			"tournament": tournamentID, "season": old.SeasonID, "reason": reason,
			"from": map[string]any{"ratingSeason": old.RatingSeasonID, "format": old.Format},
			"to":   map[string]any{"ratingSeason": ratingSeason, "format": format},
		})
	})
}
