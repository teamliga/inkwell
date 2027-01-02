package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// The teams share the league's running costs: one amount per team and season,
// and whether a team has contributed. No fee, nothing invoiced or due, and
// nothing is paid through Inkwell.

var CostShareStatuses = []string{"open", "paid", "waived"}

type CostShareSettings struct {
	Status string
	PaidOn *string
	Note   *string
}

type TeamCostShare struct {
	Team      MatchTeam
	Division  int
	Status    string
	PaidOn    *string
	Note      *string
	UpdatedAt *string
}

const costShareQuery = `
	SELECT t.id, t.slug, t.name, st.division, coalesce(c.status, 'open'), c.paid_on, c.note, c.updated_at
	FROM season_teams st
	JOIN teams t ON t.id = st.team_id
	LEFT JOIN team_cost_shares c ON c.season_id = st.season_id AND c.team_id = st.team_id
	WHERE st.season_id = ?1 AND NOT st.is_qualifier`

func scanCostShare(row interface{ Scan(...any) error }) (TeamCostShare, error) {
	var c TeamCostShare
	err := row.Scan(&c.Team.ID, &c.Team.Slug, &c.Team.Name, &c.Division, &c.Status, &c.PaidOn, &c.Note, &c.UpdatedAt)
	return c, err
}

// CostShareAmount is what each team is asked to contribute in the season, nil
// until an admin sets it.
func (s *Store) CostShareAmount(ctx context.Context, seasonID int64) (*int, error) {
	var cents *int
	err := s.db.QueryRowContext(ctx, "SELECT cost_share_cents FROM seasons WHERE id = ?", seasonID).Scan(&cents)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoSeason
	}
	return cents, err
}

func (s *Store) SetCostShareAmount(ctx context.Context, seasonID int64, cents *int, by *int64) error {
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		var season string
		var old *int
		err := tx.QueryRowContext(ctx, "SELECT name, cost_share_cents FROM seasons WHERE id = ?", seasonID).Scan(&season, &old)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoSeason
		}
		if err != nil {
			return err
		}
		if (old == nil) == (cents == nil) && (old == nil || *old == *cents) {
			return nil
		}
		if _, err := tx.ExecContext(ctx, "UPDATE seasons SET cost_share_cents = ? WHERE id = ?", cents, seasonID); err != nil {
			return err
		}
		amount := func(c *int) string {
			if c == nil {
				return "–"
			}
			return fmt.Sprintf("%d,%02d €", *c/100, *c%100)
		}
		return audit(ctx, tx, by, "cost_share_amount.update", season,
			map[string]any{"from": map[string]any{"amount": amount(old)}, "to": map[string]any{"amount": amount(cents)}})
	})
}

func (s *Store) SeasonCostShares(ctx context.Context, seasonID int64) ([]TeamCostShare, error) {
	rows, err := s.db.QueryContext(ctx, costShareQuery+" ORDER BY st.division, lower(t.name), t.id", seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TeamCostShare{}
	for rows.Next() {
		c, err := scanCostShare(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// TeamCostShareFor is the team's share in the season, ErrNoEntry if it isn't entered (or only as qualifier).
func (s *Store) TeamCostShareFor(ctx context.Context, seasonID, teamID int64) (TeamCostShare, error) {
	c, err := scanCostShare(s.db.QueryRowContext(ctx, costShareQuery+" AND st.team_id = ?2", seasonID, teamID))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNoEntry
	}
	return c, err
}

func auditCostShare(c CostShareSettings) map[string]any {
	d := map[string]any{"status": c.Status, "paidOn": nil, "note": nil}
	if c.PaidOn != nil {
		d["paidOn"] = *c.PaidOn
	}
	if c.Note != nil {
		d["note"] = *c.Note
	}
	return d
}

func (s *Store) SetCostShare(ctx context.Context, seasonID, teamID int64, c CostShareSettings, by *int64, now time.Time) (TeamCostShare, error) {
	if c.Status != "paid" {
		c.PaidOn = nil
	}
	var out TeamCostShare
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		old, err := scanCostShare(tx.QueryRowContext(ctx, costShareQuery+" AND st.team_id = ?2", seasonID, teamID))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoEntry
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO team_cost_shares (season_id, team_id, status, paid_on, note, updated_at, updated_by)
			VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)
			ON CONFLICT (season_id, team_id) DO UPDATE SET status = excluded.status, paid_on = excluded.paid_on,
				note = excluded.note, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
			seasonID, teamID, c.Status, c.PaidOn, c.Note, stamp(now), by); err != nil {
			return err
		}
		var season string
		if err := tx.QueryRowContext(ctx, "SELECT name FROM seasons WHERE id = ?", seasonID).Scan(&season); err != nil {
			return err
		}
		diff := changed(auditCostShare(CostShareSettings{old.Status, old.PaidOn, old.Note}), auditCostShare(c))
		if len(diff["to"].(map[string]any)) > 0 {
			if err := audit(ctx, tx, by, "cost_share.update", old.Team.Name+" · "+season, diff); err != nil {
				return err
			}
		}
		out, err = scanCostShare(tx.QueryRowContext(ctx, costShareQuery+" AND st.team_id = ?2", seasonID, teamID))
		return err
	})
	return out, err
}
