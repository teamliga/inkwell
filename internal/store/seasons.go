package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"inkwell/internal/decks"
	"inkwell/internal/league"
)

// The admin's season settings (Phase 2 step 3): everything a season row holds,
// written through Store.Write so public ETags change with it, and recorded in
// the audit log in the same transaction.

// SeasonSettings is what an admin sets on a season.
type SeasonSettings struct {
	Name string
	// YYYY-MM-DD; empty only for an imported season without a date.
	StartsOn string
	// How many divisions, from the top, play playoffs; teams per boundary that
	// move directly (league.Rules).
	PlayoffDivisions int
	DirectMoves      int
	// ELO (EloSettings).
	StartElo            int
	KFactor             int
	EloIncludesPlayoffs bool
	// How many matches managers may put on one day; 0 is no limit. KeepMatchesPerDay
	// in an update leaves it as it is (in a new season it is no limit).
	MatchesPerDay int
	// Only read by CreateSeason; SetCompetitionFormat changes it later.
	CompetitionFormat league.CompetitionFormat
}

// KeepMatchesPerDay is SeasonSettings.MatchesPerDay for "not given".
const KeepMatchesPerDay = -1

// SeasonAdmin is a season as the admin pages list it.
type SeasonAdmin struct {
	ID int64
	SeasonSettings
	Current  bool
	Imported bool
	Format   decks.Format
	// What hangs off the season; one that has nothing can be deleted.
	Teams, Matchdays, Matches, News int
}

var (
	ErrNoSeason        = errors.New("no such season")
	ErrSeasonNameTaken = errors.New("another season has this name")
	ErrSeasonInUse     = errors.New("season has teams, matchdays, matches or news")
)

const seasonAdminQuery = `
	SELECT s.id, s.name, coalesce(s.starts_on, ''), s.is_current, s.playoff_divisions, s.direct_moves,
	       s.start_elo, s.k_factor, s.elo_includes_playoffs, s.source_id IS NOT NULL,
	       s.legal_sets, s.banned_cards, s.max_matches_per_day, s.competition_format,
	       (SELECT count(*) FROM season_teams WHERE season_id = s.id),
	       (SELECT count(*) FROM matchdays WHERE season_id = s.id),
	       (SELECT count(*) FROM matches WHERE season_id = s.id),
	       (SELECT count(*) FROM news WHERE season_id = s.id)
	FROM seasons s`

func scanSeasonAdmin(row interface{ Scan(...any) error }) (SeasonAdmin, error) {
	var se SeasonAdmin
	var sets, banned sql.NullString
	var competition string
	err := row.Scan(&se.ID, &se.Name, &se.StartsOn, &se.Current, &se.PlayoffDivisions, &se.DirectMoves,
		&se.StartElo, &se.KFactor, &se.EloIncludesPlayoffs, &se.Imported, &sets, &banned, &se.MatchesPerDay, &competition,
		&se.Teams, &se.Matchdays, &se.Matches, &se.News)
	if err != nil {
		return se, err
	}
	if se.CompetitionFormat, err = league.ParseCompetitionFormat(competition); err != nil {
		return se, fmt.Errorf("seasons.competition_format of season %d: %w", se.ID, err)
	}
	if se.Format, err = parseFormat(se.ID, sets, banned); err != nil {
		return se, err
	}
	return se, nil
}

// SeasonsAdmin lists every season, newest first (as Seasons does).
func (s *Store) SeasonsAdmin(ctx context.Context) ([]SeasonAdmin, error) {
	rows, err := s.db.QueryContext(ctx, seasonAdminQuery+" ORDER BY s.starts_on DESC, s.id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SeasonAdmin{}
	for rows.Next() {
		se, err := scanSeasonAdmin(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, se)
	}
	return out, rows.Err()
}

func (s *Store) SeasonAdmin(ctx context.Context, id int64) (SeasonAdmin, error) {
	se, err := scanSeasonAdmin(s.db.QueryRowContext(ctx, seasonAdminQuery+" WHERE s.id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return se, ErrNoSeason
	}
	return se, err
}

func nameTaken(ctx context.Context, tx *sql.Tx, name string, except int64) error {
	var n int
	err := tx.QueryRowContext(ctx, "SELECT count(*) FROM seasons WHERE lower(trim(name)) = lower(trim(?)) AND id <> ?", name, except).Scan(&n)
	if err == nil && n > 0 {
		err = ErrSeasonNameTaken
	}
	return err
}

// auditSettings is the detail an audit entry keeps of a season's settings.
func auditSettings(se SeasonSettings) map[string]any {
	return map[string]any{
		"startsOn": se.StartsOn, "playoffDivisions": se.PlayoffDivisions, "directMoves": se.DirectMoves,
		"startElo": se.StartElo, "kFactor": se.KFactor, "eloIncludesPlayoffs": se.EloIncludesPlayoffs,
		"matchesPerDay": se.MatchesPerDay,
	}
}

// CreateSeason adds a season; current makes it the current one, in place of
// the season that was.
func (s *Store) CreateSeason(ctx context.Context, se SeasonSettings, current bool, by *int64) (int64, error) {
	if se.MatchesPerDay == KeepMatchesPerDay {
		se.MatchesPerDay = 0
	}
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		if err := nameTaken(ctx, tx, se.Name, 0); err != nil {
			return err
		}
		if current {
			if _, err := tx.ExecContext(ctx, "UPDATE seasons SET is_current = 0 WHERE is_current"); err != nil {
				return err
			}
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO seasons (name, starts_on, is_current, playoff_divisions, direct_moves,
			                     start_elo, k_factor, elo_includes_playoffs, max_matches_per_day, competition_format)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			se.Name, se.StartsOn, current, se.PlayoffDivisions, se.DirectMoves, se.StartElo, se.KFactor, se.EloIncludesPlayoffs, se.MatchesPerDay,
			competitionColumn(se.CompetitionFormat))
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		detail := auditSettings(se)
		detail["current"] = current
		detail["competitionFormat"] = competitionColumn(se.CompetitionFormat)
		return audit(ctx, tx, by, "season.create", se.Name, detail)
	})
	return id, err
}

// UpdateSeason replaces a season's settings. The audit entry keeps only the
// settings that changed, before and after.
func (s *Store) UpdateSeason(ctx context.Context, id int64, se SeasonSettings, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		old, err := scanSeasonAdmin(tx.QueryRowContext(ctx, seasonAdminQuery+" WHERE s.id = ?", id))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoSeason
		}
		if err != nil {
			return err
		}
		if err := nameTaken(ctx, tx, se.Name, id); err != nil {
			return err
		}
		if se.MatchesPerDay == KeepMatchesPerDay {
			se.MatchesPerDay = old.MatchesPerDay
		}
		before, after := auditSettings(old.SeasonSettings), auditSettings(se)
		before["name"], after["name"] = old.Name, se.Name
		from, to := map[string]any{}, map[string]any{}
		for k, v := range after {
			if before[k] != v {
				from[k], to[k] = before[k], v
			}
		}
		if len(to) == 0 {
			return nil
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE seasons SET name = ?, starts_on = ?, playoff_divisions = ?, direct_moves = ?,
			       start_elo = ?, k_factor = ?, elo_includes_playoffs = ?, max_matches_per_day = ?,
			       edited_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
			WHERE id = ?`,
			se.Name, se.StartsOn, se.PlayoffDivisions, se.DirectMoves, se.StartElo, se.KFactor, se.EloIncludesPlayoffs, se.MatchesPerDay, id)
		if err != nil {
			return err
		}
		return audit(ctx, tx, by, "season.update", se.Name, map[string]any{"from": from, "to": to})
	})
}

// SetCurrentSeason makes a season the current one, the season the public pages
// show without ?season=.
func (s *Store) SetCurrentSeason(ctx context.Context, id int64, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		var name string
		var current bool
		err := tx.QueryRowContext(ctx, "SELECT name, is_current FROM seasons WHERE id = ?", id).Scan(&name, &current)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoSeason
		}
		if err != nil || current {
			return err
		}
		var was sql.NullString
		if err := tx.QueryRowContext(ctx, "SELECT name FROM seasons WHERE is_current").Scan(&was); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE seasons SET is_current = 0 WHERE is_current"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE seasons SET is_current = 1, edited_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now') WHERE id = ?", id); err != nil {
			return err
		}
		var detail map[string]any
		if was.Valid {
			detail = map[string]any{"was": was.String}
		}
		return audit(ctx, tx, by, "season.current", name, detail)
	})
}

// DeleteSeason removes a season that nothing belongs to yet, such as one
// created by mistake. A season with teams, matchdays, matches or news stays.
func (s *Store) DeleteSeason(ctx context.Context, id int64, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		se, err := scanSeasonAdmin(tx.QueryRowContext(ctx, seasonAdminQuery+" WHERE s.id = ?", id))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoSeason
		}
		if err != nil {
			return err
		}
		if se.Teams+se.Matchdays+se.Matches+se.News > 0 {
			return ErrSeasonInUse
		}
		var rated bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM tournaments WHERE rating_season_id = ?)", id).Scan(&rated); err != nil {
			return err
		}
		if rated {
			return ErrSeasonInUse
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM seasons WHERE id = ?", id); err != nil {
			return err
		}
		return audit(ctx, tx, by, "season.delete", se.Name, nil)
	})
}
