package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"
)

const (
	PenaltyWarning          = "warning"
	PenaltyGameLoss         = "game_loss"
	PenaltyMatchLoss        = "match_loss"
	PenaltyPointDeduction   = "point_deduction"
	PenaltyDisqualification = "disqualification"
	PenaltyTeamBan          = "team_ban"
)

var Penalties = []string{PenaltyWarning, PenaltyGameLoss, PenaltyMatchLoss, PenaltyPointDeduction, PenaltyDisqualification, PenaltyTeamBan}

// A warning issued by mistake can be deleted this long; after that it can
// only be revoked, which keeps it on record.
const WarningDeleteWindow = 24 * time.Hour

var (
	ErrNoWarningCategory = errors.New("no such warning category")
	ErrCategoryNameTaken = errors.New("another warning category has this name")
	ErrCategoryInUse     = errors.New("warning category has warnings")
	ErrCategoryInactive  = errors.New("warning category is inactive")
	ErrNoWarning         = errors.New("no such warning")
	ErrWarningTooOld     = errors.New("warning is too old to delete; revoke it")
	ErrNotOnTeam         = errors.New("player isn't on the team's roster this season")
	ErrMatchNotTeams     = errors.New("match isn't one of the team's in this season")
	ErrNotADeduction     = errors.New("warning category carries no point deduction")
	ErrNoDeduction       = errors.New("no such point deduction")
	ErrDeductionTeam     = errors.New("a deduction issued with a warning keeps the warning's team")
)

// CategorySettings is what an admin sets on a warning category. Points is
// set exactly for a point deduction.
type CategorySettings struct {
	Name        string
	Description string
	Penalty     string
	Points      *int
	SortOrder   int
	Active      bool
}

type WarningCategory struct {
	ID int64
	CategorySettings
	// Warnings in this category, in any season; a category with none can be deleted.
	Uses int
}

// WarningSettings is what an admin sets on a warning. PlayerID is nil for a
// warning to the whole team.
type WarningSettings struct {
	TeamID     int64
	PlayerID   *int64
	MatchID    *int64
	CategoryID int64
	Note       string
}

type Warning struct {
	ID       int64
	SeasonID int64
	WarningSettings
	TeamName        string
	PlayerName      *string
	CategoryName    string
	Penalty         string
	IssuedByName    *string
	IssuedAt        string
	RevokedAt       *string
	DeductionID     *int64
	DeductionPoints *int
}

type DeductionSettings struct {
	TeamID int64
	Points int
	Reason string
}

type PointDeduction struct {
	ID       int64
	SeasonID int64
	DeductionSettings
	TeamName      string
	WarningID     *int64
	CreatedByName *string
	CreatedAt     string
}

const categoryQuery = `
	SELECT c.id, c.name, c.description, c.penalty, c.points, c.sort_order, c.active,
	       (SELECT count(*) FROM warnings WHERE category_id = c.id)
	FROM warning_categories c`

func scanCategory(row interface{ Scan(...any) error }) (WarningCategory, error) {
	var c WarningCategory
	var points sql.NullInt64
	err := row.Scan(&c.ID, &c.Name, &c.Description, &c.Penalty, &points, &c.SortOrder, &c.Active, &c.Uses)
	if points.Valid {
		n := int(points.Int64)
		c.Points = &n
	}
	return c, err
}

func (s *Store) WarningCategories(ctx context.Context) ([]WarningCategory, error) {
	rows, err := s.db.QueryContext(ctx, categoryQuery+" ORDER BY c.sort_order, c.name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WarningCategory{}
	for rows.Next() {
		c, err := scanCategory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) WarningCategory(ctx context.Context, id int64) (WarningCategory, error) {
	return warningCategory(ctx, s.db, id)
}

func warningCategory(ctx context.Context, q querier, id int64) (WarningCategory, error) {
	c, err := scanCategory(q.QueryRowContext(ctx, categoryQuery+" WHERE c.id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNoWarningCategory
	}
	return c, err
}

func categoryNameTaken(ctx context.Context, tx *sql.Tx, name string, except int64) error {
	var taken bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM warning_categories WHERE name = ? AND id <> ?)", name, except).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return ErrCategoryNameTaken
	}
	return nil
}

func auditCategory(c CategorySettings) map[string]any {
	points := "–"
	if c.Points != nil {
		points = strconv.Itoa(*c.Points)
	}
	return map[string]any{"name": c.Name, "description": c.Description, "penalty": c.Penalty, "points": points, "sortOrder": c.SortOrder, "active": c.Active}
}

func (s *Store) CreateWarningCategory(ctx context.Context, c CategorySettings, by *int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		if err := categoryNameTaken(ctx, tx, c.Name, 0); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "INSERT INTO warning_categories (name, description, penalty, points, sort_order, active) VALUES (?, ?, ?, ?, ?, ?)",
			c.Name, c.Description, c.Penalty, c.Points, c.SortOrder, c.Active)
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		return audit(ctx, tx, by, "warning_category.create", c.Name, auditCategory(c))
	})
	return id, err
}

func (s *Store) UpdateWarningCategory(ctx context.Context, id int64, c CategorySettings, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		old, err := warningCategory(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := categoryNameTaken(ctx, tx, c.Name, id); err != nil {
			return err
		}
		diff := changed(auditCategory(old.CategorySettings), auditCategory(c))
		if len(diff["to"].(map[string]any)) == 0 {
			return nil
		}
		if _, err := tx.ExecContext(ctx, "UPDATE warning_categories SET name = ?, description = ?, penalty = ?, points = ?, sort_order = ?, active = ? WHERE id = ?",
			c.Name, c.Description, c.Penalty, c.Points, c.SortOrder, c.Active, id); err != nil {
			return err
		}
		return audit(ctx, tx, by, "warning_category.update", c.Name, diff)
	})
}

// DeleteWarningCategory removes a category no warning uses; one in use can
// be deactivated instead.
func (s *Store) DeleteWarningCategory(ctx context.Context, id int64, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		c, err := warningCategory(ctx, tx, id)
		if err != nil {
			return err
		}
		if c.Uses > 0 {
			return ErrCategoryInUse
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM warning_categories WHERE id = ?", id); err != nil {
			return err
		}
		return audit(ctx, tx, by, "warning_category.delete", c.Name, nil)
	})
}

const warningQuery = `
	SELECT w.id, w.season_id, w.team_id, w.player_id, w.match_id, w.category_id, w.note,
	       t.name, p.name, c.name, c.penalty, a.name, w.issued_at, w.revoked_at, d.id, d.points
	FROM warnings w
	JOIN teams t ON t.id = w.team_id
	JOIN warning_categories c ON c.id = w.category_id
	LEFT JOIN players p ON p.id = w.player_id
	LEFT JOIN accounts a ON a.id = w.issued_by
	LEFT JOIN point_deductions d ON d.warning_id = w.id`

func scanWarning(row interface{ Scan(...any) error }) (Warning, error) {
	var w Warning
	var player, match, deduction, points sql.NullInt64
	var playerName, issuedBy, revoked sql.NullString
	err := row.Scan(&w.ID, &w.SeasonID, &w.TeamID, &player, &match, &w.CategoryID, &w.Note,
		&w.TeamName, &playerName, &w.CategoryName, &w.Penalty, &issuedBy, &w.IssuedAt, &revoked, &deduction, &points)
	w.PlayerID, w.MatchID, w.DeductionID = nullID(player), nullID(match), nullID(deduction)
	w.PlayerName, w.IssuedByName, w.RevokedAt = nullText(playerName), nullText(issuedBy), nullText(revoked)
	if points.Valid {
		n := int(points.Int64)
		w.DeductionPoints = &n
	}
	return w, err
}

func nullID(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	return &v.Int64
}

func nullText(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	return &v.String
}

func (s *Store) Warnings(ctx context.Context, seasonID int64) ([]Warning, error) {
	rows, err := s.db.QueryContext(ctx, warningQuery+" WHERE w.season_id = ? ORDER BY w.issued_at DESC, w.id DESC", seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Warning{}
	for rows.Next() {
		w, err := scanWarning(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *Store) Warning(ctx context.Context, id int64) (Warning, error) {
	return warning(ctx, s.db, id)
}

func warning(ctx context.Context, q querier, id int64) (Warning, error) {
	w, err := scanWarning(q.QueryRowContext(ctx, warningQuery+" WHERE w.id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return w, ErrNoWarning
	}
	return w, err
}

func teamInSeason(ctx context.Context, tx *sql.Tx, seasonID, teamID int64) (string, error) {
	var name string
	err := tx.QueryRowContext(ctx, `SELECT t.name FROM season_teams st JOIN teams t ON t.id = st.team_id
		WHERE st.season_id = ? AND st.team_id = ?`, seasonID, teamID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrTeamNotEntered
	}
	return name, err
}

func matchLabel(ctx context.Context, q querier, id int64) (string, error) {
	var no sql.NullInt64
	var stage, a, b string
	err := q.QueryRowContext(ctx, `SELECT md.no, m.stage, ta.name, tb.name FROM matches m
		JOIN teams ta ON ta.id = m.team_a JOIN teams tb ON tb.id = m.team_b
		LEFT JOIN matchdays md ON md.id = m.matchday_id WHERE m.id = ?`, id).Scan(&no, &stage, &a, &b)
	if err != nil {
		return "", err
	}
	when := stage
	if no.Valid {
		when = "Spieltag " + strconv.FormatInt(no.Int64, 10)
	}
	return when + ": " + a + " – " + b, nil
}

// auditWarning is a stored warning as its log entries name it. The player is
// an id: an entry links only one player, whom ErasePlayer scrubs it for, and
// an edit can move the warning to someone else.
func auditWarning(ctx context.Context, q querier, w Warning) (map[string]any, error) {
	out := map[string]any{"team": w.TeamName, "category": w.CategoryName, "player": "–", "match": "–", "note": w.Note}
	if w.PlayerID != nil {
		out["player"] = *w.PlayerID
	}
	if w.MatchID != nil {
		label, err := matchLabel(ctx, q, *w.MatchID)
		if err != nil {
			return nil, err
		}
		out["match"] = label
	}
	return out, nil
}

// checkWarning checks a warning's team, player, match and category against
// the season. An edited warning (old) may keep an inactive category, and a
// player who has left the team since.
func checkWarning(ctx context.Context, tx *sql.Tx, seasonID int64, w WarningSettings, old *Warning) (WarningCategory, error) {
	if _, err := teamInSeason(ctx, tx, seasonID, w.TeamID); err != nil {
		return WarningCategory{}, err
	}
	c, err := warningCategory(ctx, tx, w.CategoryID)
	if err != nil {
		return c, err
	}
	if !c.Active && (old == nil || old.CategoryID != c.ID) {
		return c, ErrCategoryInactive
	}
	samePlayer := old != nil && old.TeamID == w.TeamID && old.PlayerID != nil && w.PlayerID != nil && *old.PlayerID == *w.PlayerID
	if w.PlayerID != nil && !samePlayer {
		var ok bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM "+seasonRosters+" WHERE season_id = ? AND team_id = ? AND player_id = ?)",
			seasonID, w.TeamID, *w.PlayerID).Scan(&ok); err != nil {
			return c, err
		}
		if !ok {
			return c, ErrNotOnTeam
		}
	}
	if w.MatchID != nil {
		var ok bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM matches WHERE id = ? AND season_id = ? AND ? IN (team_a, team_b))",
			*w.MatchID, seasonID, w.TeamID).Scan(&ok); err != nil {
			return c, err
		}
		if !ok {
			return c, ErrMatchNotTeams
		}
	}
	return c, nil
}

func warningTarget(w Warning, season string) string {
	if w.PlayerName != nil {
		return *w.PlayerName + " (" + w.TeamName + "), " + season
	}
	return w.TeamName + ", " + season
}

func sameWarning(a, b WarningSettings) bool {
	return a.TeamID == b.TeamID && a.CategoryID == b.CategoryID && a.Note == b.Note && sameID(a.PlayerID, b.PlayerID) && sameID(a.MatchID, b.MatchID)
}

func warningEntry(ctx context.Context, tx *sql.Tx, id int64) (Warning, string, string, error) {
	w, err := warning(ctx, tx, id)
	if err != nil {
		return w, "", "", err
	}
	season, err := seasonName(ctx, tx, w.SeasonID)
	return w, season, warningTarget(w, season), err
}

func deductionTarget(team, season string) string { return team + ", " + season }

// CreateWarning issues a warning; with a deduction (only for a category that
// carries one) the team loses those points in the same step.
func (s *Store) CreateWarning(ctx context.Context, seasonID int64, w WarningSettings, deduction *DeductionSettings, by *int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		var err error
		id, err = createWarning(ctx, tx, seasonID, w, deduction, by)
		return err
	})
	return id, err
}

func createWarning(ctx context.Context, tx *sql.Tx, seasonID int64, w WarningSettings, deduction *DeductionSettings, by *int64) (int64, error) {
	season, err := seasonName(ctx, tx, seasonID)
	if err != nil {
		return 0, err
	}
	c, err := checkWarning(ctx, tx, seasonID, w, nil)
	if err != nil {
		return 0, err
	}
	if deduction != nil && c.Penalty != PenaltyPointDeduction {
		return 0, ErrNotADeduction
	}
	res, err := tx.ExecContext(ctx, "INSERT INTO warnings (season_id, team_id, player_id, match_id, category_id, note, issued_by) VALUES (?, ?, ?, ?, ?, ?, ?)",
		seasonID, w.TeamID, w.PlayerID, w.MatchID, w.CategoryID, w.Note, by)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	created, err := warning(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	detail, err := auditWarning(ctx, tx, created)
	if err != nil {
		return 0, err
	}
	if err := auditPlayerEntry(ctx, tx, by, w.PlayerID, "warning.create", warningTarget(created, season), detail); err != nil {
		return 0, err
	}
	if deduction == nil {
		return id, nil
	}
	d := DeductionSettings{TeamID: w.TeamID, Points: deduction.Points, Reason: deduction.Reason}
	_, err = insertDeduction(ctx, tx, seasonID, season, d, &id, w.PlayerID, by)
	return id, err
}

func insertDeduction(ctx context.Context, tx *sql.Tx, seasonID int64, season string, d DeductionSettings, warningID, player, by *int64) (int64, error) {
	team, err := teamInSeason(ctx, tx, seasonID, d.TeamID)
	if err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, "INSERT INTO point_deductions (season_id, team_id, points, reason, warning_id, created_by) VALUES (?, ?, ?, ?, ?, ?)",
		seasonID, d.TeamID, d.Points, d.Reason, warningID, by)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	detail := map[string]any{"points": d.Points, "reason": d.Reason}
	if warningID != nil {
		detail["warning"] = *warningID
	}
	return id, auditPlayerEntry(ctx, tx, by, player, "deduction.create", deductionTarget(team, season), detail)
}

// UpdateWarning changes what a warning is about. A deduction issued with it
// moves along when the team changes.
func (s *Store) UpdateWarning(ctx context.Context, id int64, w WarningSettings, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		old, season, _, err := warningEntry(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := checkWarning(ctx, tx, old.SeasonID, w, &old); err != nil {
			return err
		}
		if sameWarning(old.WarningSettings, w) {
			return nil
		}
		before, err := auditWarning(ctx, tx, old)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE warnings SET team_id = ?, player_id = ?, match_id = ?, category_id = ?, note = ? WHERE id = ?",
			w.TeamID, w.PlayerID, w.MatchID, w.CategoryID, w.Note, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE point_deductions SET team_id = ? WHERE warning_id = ?", w.TeamID, id); err != nil {
			return err
		}
		updated, err := warning(ctx, tx, id)
		if err != nil {
			return err
		}
		after, err := auditWarning(ctx, tx, updated)
		if err != nil {
			return err
		}
		player := w.PlayerID
		if player == nil {
			player = old.PlayerID
		}
		return auditPlayerEntry(ctx, tx, by, player, "warning.update", warningTarget(updated, season), changed(before, after))
	})
}

func dropDeduction(ctx context.Context, tx *sql.Tx, w Warning, season string, by *int64) error {
	if w.DeductionID == nil {
		return nil
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM point_deductions WHERE id = ?", *w.DeductionID); err != nil {
		return err
	}
	return auditPlayerEntry(ctx, tx, by, w.PlayerID, "deduction.delete", deductionTarget(w.TeamName, season),
		map[string]any{"points": *w.DeductionPoints, "warning": w.ID})
}

// RevokeWarning takes a warning back: it stays on record but no longer
// counts. withDeduction drops the deduction issued with it too.
func (s *Store) RevokeWarning(ctx context.Context, id int64, withDeduction bool, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		w, season, target, err := warningEntry(ctx, tx, id)
		if err != nil {
			return err
		}
		if w.RevokedAt == nil {
			if _, err := tx.ExecContext(ctx, "UPDATE warnings SET revoked_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now') WHERE id = ?", id); err != nil {
				return err
			}
			if err := auditPlayerEntry(ctx, tx, by, w.PlayerID, "warning.revoke", target, map[string]any{"category": w.CategoryName}); err != nil {
				return err
			}
		}
		if !withDeduction {
			return nil
		}
		return dropDeduction(ctx, tx, w, season, by)
	})
}

// RestoreWarning makes a revoked warning count again. A deduction dropped
// with it stays dropped.
func (s *Store) RestoreWarning(ctx context.Context, id int64, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		w, _, target, err := warningEntry(ctx, tx, id)
		if err != nil || w.RevokedAt == nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE warnings SET revoked_at = NULL WHERE id = ?", id); err != nil {
			return err
		}
		return auditPlayerEntry(ctx, tx, by, w.PlayerID, "warning.restore", target, map[string]any{"category": w.CategoryName})
	})
}

func Deletable(issuedAt string, now time.Time) bool {
	at, err := time.Parse(time.RFC3339, issuedAt)
	return err == nil && now.Sub(at) < WarningDeleteWindow
}

// DeleteWarning removes a warning issued by mistake, within
// WarningDeleteWindow. withDeduction removes the deduction issued with it;
// otherwise that stays, on its own.
func (s *Store) DeleteWarning(ctx context.Context, id int64, withDeduction bool, now time.Time, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		w, season, target, err := warningEntry(ctx, tx, id)
		if err != nil {
			return err
		}
		if !Deletable(w.IssuedAt, now) {
			return ErrWarningTooOld
		}
		if withDeduction {
			if err := dropDeduction(ctx, tx, w, season, by); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM warnings WHERE id = ?", id); err != nil {
			return err
		}
		return auditPlayerEntry(ctx, tx, by, w.PlayerID, "warning.delete", target, map[string]any{"category": w.CategoryName})
	})
}

const deductionQuery = `
	SELECT d.id, d.season_id, d.team_id, d.points, d.reason, t.name, d.warning_id, a.name, d.created_at
	FROM point_deductions d
	JOIN teams t ON t.id = d.team_id
	LEFT JOIN accounts a ON a.id = d.created_by`

func scanDeduction(row interface{ Scan(...any) error }) (PointDeduction, error) {
	var d PointDeduction
	var w sql.NullInt64
	var by sql.NullString
	err := row.Scan(&d.ID, &d.SeasonID, &d.TeamID, &d.Points, &d.Reason, &d.TeamName, &w, &by, &d.CreatedAt)
	d.WarningID, d.CreatedByName = nullID(w), nullText(by)
	return d, err
}

func (s *Store) PointDeductions(ctx context.Context, seasonID int64) ([]PointDeduction, error) {
	rows, err := s.db.QueryContext(ctx, deductionQuery+" WHERE d.season_id = ? ORDER BY d.created_at DESC, d.id DESC", seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PointDeduction{}
	for rows.Next() {
		d, err := scanDeduction(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) PointDeduction(ctx context.Context, id int64) (PointDeduction, error) {
	return pointDeduction(ctx, s.db, id)
}

func pointDeduction(ctx context.Context, q querier, id int64) (PointDeduction, error) {
	d, err := scanDeduction(q.QueryRowContext(ctx, deductionQuery+" WHERE d.id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNoDeduction
	}
	return d, err
}

func (s *Store) CreatePointDeduction(ctx context.Context, seasonID int64, d DeductionSettings, by *int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		season, err := seasonName(ctx, tx, seasonID)
		if err != nil {
			return err
		}
		id, err = insertDeduction(ctx, tx, seasonID, season, d, nil, nil, by)
		return err
	})
	return id, err
}

// deductionPlayer is the player of the warning a deduction was issued with,
// so the log entry goes when they are erased.
func deductionPlayer(ctx context.Context, q querier, d PointDeduction) (*int64, error) {
	if d.WarningID == nil {
		return nil, nil
	}
	var p sql.NullInt64
	err := q.QueryRowContext(ctx, "SELECT player_id FROM warnings WHERE id = ?", *d.WarningID).Scan(&p)
	return nullID(p), err
}

func (s *Store) UpdatePointDeduction(ctx context.Context, id int64, d DeductionSettings, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		old, err := pointDeduction(ctx, tx, id)
		if err != nil {
			return err
		}
		if old.WarningID != nil && d.TeamID != old.TeamID {
			return ErrDeductionTeam
		}
		season, err := seasonName(ctx, tx, old.SeasonID)
		if err != nil {
			return err
		}
		team, err := teamInSeason(ctx, tx, old.SeasonID, d.TeamID)
		if err != nil {
			return err
		}
		diff := changed(map[string]any{"team": old.TeamName, "points": old.Points, "reason": old.Reason},
			map[string]any{"team": team, "points": d.Points, "reason": d.Reason})
		if len(diff["to"].(map[string]any)) == 0 {
			return nil
		}
		if _, err := tx.ExecContext(ctx, "UPDATE point_deductions SET team_id = ?, points = ?, reason = ? WHERE id = ?", d.TeamID, d.Points, d.Reason, id); err != nil {
			return err
		}
		player, err := deductionPlayer(ctx, tx, old)
		if err != nil {
			return err
		}
		return auditPlayerEntry(ctx, tx, by, player, "deduction.update", deductionTarget(team, season), diff)
	})
}

func (s *Store) DeletePointDeduction(ctx context.Context, id int64, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		d, err := pointDeduction(ctx, tx, id)
		if err != nil {
			return err
		}
		season, err := seasonName(ctx, tx, d.SeasonID)
		if err != nil {
			return err
		}
		player, err := deductionPlayer(ctx, tx, d)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM point_deductions WHERE id = ?", id); err != nil {
			return err
		}
		return auditPlayerEntry(ctx, tx, by, player, "deduction.delete", deductionTarget(d.TeamName, season), map[string]any{"points": d.Points, "reason": d.Reason})
	})
}

type WarningTeam struct {
	ID       int64
	Name     string
	Slug     string
	Division int
	Players  []WarningPlayer
}

type WarningPlayer struct {
	ID   int64
	Name string
}

type WarningMatch struct {
	ID          int64
	Matchday    *int
	Stage       string
	TeamA       int64
	TeamB       int64
	ScheduledAt *string
}

// WarningForm is what the warning form offers for a season: its teams (not
// the qualifier) with their rosters, and its matches in the order played.
func (s *Store) WarningForm(ctx context.Context, seasonID int64) ([]WarningTeam, []WarningMatch, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT t.id, t.name, t.slug, st.division FROM season_teams st JOIN teams t ON t.id = st.team_id
		WHERE st.season_id = ? ORDER BY st.division, t.name`, seasonID)
	if err != nil {
		return nil, nil, err
	}
	teams := []WarningTeam{}
	index := map[int64]int{}
	for rows.Next() {
		t := WarningTeam{Players: []WarningPlayer{}}
		if err := rows.Scan(&t.ID, &t.Name, &t.Slug, &t.Division); err != nil {
			rows.Close()
			return nil, nil, err
		}
		index[t.ID] = len(teams)
		teams = append(teams, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rows, err = s.db.QueryContext(ctx, `SELECT r.team_id, p.id, p.name FROM `+seasonRosters+` r JOIN players p ON p.id = r.player_id
		WHERE r.season_id = ? ORDER BY p.name`, seasonID)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var team int64
		var p WarningPlayer
		if err := rows.Scan(&team, &p.ID, &p.Name); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if i, ok := index[team]; ok {
			teams[i].Players = append(teams[i].Players, p)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rows, err = s.db.QueryContext(ctx, `SELECT m.id, md.no, m.stage, m.team_a, m.team_b, m.scheduled_at FROM matches m
		LEFT JOIN matchdays md ON md.id = m.matchday_id
		WHERE m.season_id = ? ORDER BY md.no IS NULL, md.no, m.scheduled_at, m.id`, seasonID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	matches := []WarningMatch{}
	for rows.Next() {
		var m WarningMatch
		var no sql.NullInt64
		var at sql.NullString
		if err := rows.Scan(&m.ID, &no, &m.Stage, &m.TeamA, &m.TeamB, &at); err != nil {
			return nil, nil, err
		}
		if no.Valid {
			n := int(no.Int64)
			m.Matchday = &n
		}
		m.ScheduledAt = nullText(at)
		matches = append(matches, m)
	}
	return teams, matches, rows.Err()
}

func hasWarnings(ctx context.Context, q querier, playerID int64) (bool, error) {
	var ok bool
	err := q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM warnings WHERE player_id = ?)", playerID).Scan(&ok)
	return ok, err
}

// scrubWarnings empties the free texts about a player who is being erased:
// their warnings' notes, the reasons of deductions issued with them, and the
// name in a draft room's warnings. The warnings stay, linked to the anonymised
// player.
func scrubWarnings(ctx context.Context, tx *sql.Tx, playerID int64) error {
	if _, err := tx.ExecContext(ctx, "UPDATE warnings SET note = '' WHERE player_id = ?", playerID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE point_deductions SET reason = '' WHERE warning_id IN (SELECT id FROM warnings WHERE player_id = ?)", playerID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE room_events SET payload = json_set(payload, '$.playerName', ?1)
		WHERE type = 'warning' AND (payload ->> 'player' = ?2 OR payload ->> 'warning' IN (SELECT id FROM warnings WHERE player_id = ?2))`,
		ErasedName, playerID)
	return err
}

func teamHasSanctions(ctx context.Context, q querier, seasonID, teamID int64) (bool, error) {
	var ok bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM warnings WHERE season_id = ?1 AND team_id = ?2)
		OR EXISTS (SELECT 1 FROM point_deductions WHERE season_id = ?1 AND team_id = ?2)`, seasonID, teamID).Scan(&ok)
	return ok, err
}

func deductionsBySlug(ctx context.Context, q querier, seasonID int64) (map[string]int, error) {
	rows, err := q.QueryContext(ctx, `SELECT t.slug, sum(d.points) FROM point_deductions d JOIN teams t ON t.id = d.team_id
		WHERE d.season_id = ? GROUP BY t.slug`, seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var slug string
		var n int
		if err := rows.Scan(&slug, &n); err != nil {
			return nil, err
		}
		out[slug] = n
	}
	return out, rows.Err()
}
