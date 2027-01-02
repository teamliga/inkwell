package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"inkwell/internal/league"
	"inkwell/internal/roster"
)

// Rosters of dach2027 seasons (Ligakonzept 2027 §§2, 9) live in
// roster_memberships, not in rosters.

var (
	ErrNotDACHSeason = errors.New("season doesn't play the 2027 format")
	ErrNoMembership  = errors.New("no such roster membership")
	ErrAlreadyRuled  = errors.New("membership needs no ruling")
	ErrBadSlot       = errors.New("no such fixture slot in the season")
	ErrNotInMatch    = errors.New("team doesn't play this match")
	ErrNoDeputy      = errors.New("account is no deputy of the team")
	ErrBadCountry    = roster.ErrUnknownCountry
)

// IneligibleError names the player a lineup check refused.
type IneligibleError struct {
	PlayerID int64
	Err      error
}

func (e *IneligibleError) Error() string { return fmt.Sprintf("player %d: %v", e.PlayerID, e.Err) }
func (e *IneligibleError) Unwrap() error { return e.Err }

type DACHMember struct {
	MembershipID, PlayerID int64
	Slug, Name             string
	Kind                   roster.Kind
	JoinedAt               string
	Effective              *int
	Ruling                 *string
	LeftAt                 *string
	ImagePath              *string
	PhotoConsent           bool
	Attested               bool
	// The addition or transfer was a mistake (VoidDACHAddition).
	Voided bool
}

type DACHRoster struct {
	SeasonID, TeamID int64
	// 0 for a team entered only for the qualifier relegation.
	Division      int
	Country       *string
	Active        []DACHMember
	Former        []DACHMember
	AdditionsUsed int
	AdditionsLeft int
	Managers      int
	Issues        []roster.Issue
	// The regular season's last matchday; the finals are the slot after it.
	LastMatchday int
}

type DACHJoin struct {
	SeasonID, TeamID, PlayerID int64
	// A player of the team who leaves in the same change, which a full
	// roster needs (§9).
	Departing *int64
	// The acting account attests the player's minimum age (§2) with this
	// registration. It is kept only if the player joins, so an account can't
	// attest for a player it doesn't register.
	AttestMinAge bool
	// Refuse with ErrNoTransfer what would count as an ordinary addition.
	Transfer bool
}

type DACHJoinResult struct {
	MembershipID int64
	Kind         roster.Kind
	// nil: the matchday the player may play from awaits RuleDACHEffective.
	Effective *int
	playerID  int64
}

type Deputy struct {
	ID, AccountID, PlayerID int64
	Email, PlayerName       string
	Permissions             []roster.Permission
	GrantedAt               string
	GrantedBy               *int64
}

func dachSeason(ctx context.Context, q querier, seasonID int64) error {
	f, err := seasonCompetitionFormat(ctx, q, seasonID)
	if err == nil && f != league.FormatDACH2027 {
		err = ErrNotDACHSeason
	}
	return err
}

type dachTeam struct {
	name     string
	division int
	country  *string
}

func dachTeamEntry(ctx context.Context, q querier, seasonID, teamID int64) (dachTeam, error) {
	var t dachTeam
	var qualifier bool
	err := q.QueryRowContext(ctx, `SELECT t.name, st.division, st.is_qualifier, st.country
		FROM season_teams st JOIN teams t ON t.id = st.team_id WHERE st.season_id = ? AND st.team_id = ?`,
		seasonID, teamID).Scan(&t.name, &t.division, &qualifier, &t.country)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrTeamNotEntered
	}
	if qualifier {
		t.division = 0
	}
	return t, err
}

func seasonWindows(ctx context.Context, q querier, seasonID int64) ([]roster.Window, error) {
	rows, err := q.QueryContext(ctx, "SELECT no, coalesce(date_from, ''), coalesce(date_to, '') FROM matchdays WHERE season_id = ? ORDER BY no", seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []roster.Window
	for rows.Next() {
		var w roster.Window
		if err := rows.Scan(&w.No, &w.From, &w.To); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// seasonStartStamp is the first matchday window's first moment in Berlin,
// as a stamp; "" without a dated first matchday.
func seasonStartStamp(windows []roster.Window) (string, error) {
	if len(windows) == 0 || windows[0].From == "" {
		return "", nil
	}
	day, err := time.ParseInLocation(time.DateOnly, windows[0].From, scheduleZone)
	if err != nil {
		return "", err
	}
	return stamp(day), nil
}

func dachActor(ctx context.Context, q querier, accountID, seasonID, teamID int64, now time.Time) (roster.Actor, error) {
	var a roster.Actor
	var perms sql.NullString
	err := q.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM account_roles WHERE account_id = a.id AND role = 'admin'),
		       EXISTS (SELECT 1 FROM account_roles r JOIN team_managers tm ON tm.account_id = r.account_id
		               WHERE r.account_id = a.id AND r.role = 'manager' AND tm.team_id = ?2),
		       d.permissions,
		       d.id IS NOT NULL AND EXISTS (SELECT 1 FROM roster_memberships m
		               WHERE m.season_id = ?1 AND m.team_id = ?2 AND m.player_id = d.player_id
		                 AND m.joined_at <= ?4 AND (m.left_at IS NULL OR m.left_at > ?4))
		         AND EXISTS (SELECT 1 FROM player_accounts pa
		               WHERE pa.account_id = a.id AND pa.player_id = d.player_id AND pa.revoked_at IS NULL)
		FROM accounts a
		LEFT JOIN team_deputies d ON d.account_id = a.id AND d.season_id = ?1 AND d.team_id = ?2 AND d.revoked_at IS NULL
		WHERE a.id = ?3 AND a.disabled_at IS NULL`, seasonID, teamID, accountID, stamp(now)).
		Scan(&a.Admin, &a.Manager, &perms, &a.DeputyActive)
	if errors.Is(err, sql.ErrNoRows) {
		return roster.Actor{}, nil
	}
	if err != nil {
		return a, err
	}
	if perms.Valid {
		var raw []string
		if err := json.Unmarshal([]byte(perms.String), &raw); err != nil {
			return a, err
		}
		if a.Deputy, err = roster.ParsePermissions(raw); err != nil {
			return a, err
		}
	}
	return restrictActor(ctx, q, a, accountID, seasonID, teamID, now)
}

// authorizeDACH lets by (nil: the system or the command line) act for the team.
func authorizeDACH(ctx context.Context, q querier, by *int64, seasonID, teamID int64, now time.Time, allowed func(roster.Actor) bool) error {
	if by == nil {
		return nil
	}
	a, err := dachActor(ctx, q, *by, seasonID, teamID, now)
	if err != nil {
		return err
	}
	if !allowed(a) {
		return roster.ErrForbidden
	}
	return nil
}

func can(p roster.Permission) func(roster.Actor) bool {
	return func(a roster.Actor) bool { return a.Can(p) }
}

func (s *Store) DACHActor(ctx context.Context, accountID, seasonID, teamID int64, now time.Time) (roster.Actor, error) {
	if err := dachSeason(ctx, s.db, seasonID); err != nil {
		return roster.Actor{}, err
	}
	return dachActor(ctx, s.db, accountID, seasonID, teamID, now)
}

// AuthorizeDACH is nil when the account may act for the team in p, and
// roster.ErrForbidden when it may not.
func (s *Store) AuthorizeDACH(ctx context.Context, accountID, seasonID, teamID int64, p roster.Permission, now time.Time) error {
	if err := dachSeason(ctx, s.db, seasonID); err != nil {
		return err
	}
	return authorizeDACH(ctx, s.db, &accountID, seasonID, teamID, now, can(p))
}

const memberColumns = `m.id, m.player_id, p.slug, p.name, m.kind, m.joined_at, m.effective_matchday, m.ruling, m.left_at,
	p.image_path, EXISTS (SELECT 1 FROM player_photo_consents pc WHERE pc.player_id = p.id),
	EXISTS (SELECT 1 FROM player_attestations a WHERE a.player_id = p.id AND a.kind = 'min_age_13'), m.voided_at IS NOT NULL`

func scanMember(row interface{ Scan(...any) error }) (DACHMember, error) {
	var m DACHMember
	var effective sql.NullInt64
	err := row.Scan(&m.MembershipID, &m.PlayerID, &m.Slug, &m.Name, &m.Kind, &m.JoinedAt, &effective, &m.Ruling, &m.LeftAt, &m.ImagePath, &m.PhotoConsent, &m.Attested, &m.Voided)
	if effective.Valid {
		n := int(effective.Int64)
		m.Effective = &n
	}
	return m, err
}

func additionsUsed(ctx context.Context, q querier, seasonID, teamID int64) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM roster_memberships
		WHERE season_id = ? AND team_id = ? AND kind IN ('addition', 'transfer') AND voided_at IS NULL`, seasonID, teamID).Scan(&n)
	return n, err
}

// DACHRoster is the team's roster in a dach2027 season: its active and
// former players, the additions it has used and what keeps it from §§2, 9.
func (s *Store) DACHRoster(ctx context.Context, seasonID, teamID int64) (DACHRoster, error) {
	out := DACHRoster{SeasonID: seasonID, TeamID: teamID, Active: []DACHMember{}, Former: []DACHMember{}}
	if err := dachSeason(ctx, s.db, seasonID); err != nil {
		return out, err
	}
	team, err := dachTeamEntry(ctx, s.db, seasonID, teamID)
	if err != nil {
		return out, err
	}
	out.Division, out.Country = team.division, team.country
	rows, err := s.db.QueryContext(ctx, `SELECT `+memberColumns+`
		FROM roster_memberships m JOIN players p ON p.id = m.player_id
		WHERE m.season_id = ? AND m.team_id = ?
		ORDER BY m.left_at IS NOT NULL, lower(p.name), m.joined_at, m.id`, seasonID, teamID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		m, err := scanMember(rows)
		if err != nil {
			return out, err
		}
		if m.LeftAt == nil {
			out.Active = append(out.Active, m)
		} else {
			out.Former = append(out.Former, m)
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	if out.AdditionsUsed, err = additionsUsed(ctx, s.db, seasonID, teamID); err != nil {
		return out, err
	}
	out.AdditionsLeft = max(0, roster.DACH2027.MaxAdditions-out.AdditionsUsed)
	if err := s.db.QueryRowContext(ctx, "SELECT coalesce(max(no), 0) FROM matchdays WHERE season_id = ?", seasonID).Scan(&out.LastMatchday); err != nil {
		return out, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM team_managers tm
		JOIN account_roles r ON r.account_id = tm.account_id AND r.role = 'manager'
		JOIN accounts a ON a.id = tm.account_id AND a.disabled_at IS NULL
		WHERE tm.team_id = ?`, teamID).Scan(&out.Managers); err != nil {
		return out, err
	}
	var country roster.Country
	if team.country != nil {
		country = roster.Country(*team.country)
	}
	registered, err := registeredSize(ctx, s.db, seasonID, teamID)
	if err != nil {
		return out, err
	}
	out.Issues = roster.DACH2027.Readiness(len(out.Active), registered, out.Managers, country)
	return out, nil
}

// registeredSize is how many players the team had when the first matchday
// window opened; nil without a dated first matchday. Before that day it is
// the current size, as no stint ends in the future.
func registeredSize(ctx context.Context, q querier, seasonID, teamID int64) (*int, error) {
	windows, err := seasonWindows(ctx, q, seasonID)
	if err != nil {
		return nil, err
	}
	start, err := seasonStartStamp(windows)
	if err != nil || start == "" {
		return nil, err
	}
	var n int
	err = q.QueryRowContext(ctx, `SELECT count(*) FROM roster_memberships
		WHERE season_id = ?1 AND team_id = ?2 AND joined_at < ?3 AND (left_at IS NULL OR left_at >= ?3)`,
		seasonID, teamID, start).Scan(&n)
	return &n, err
}

// origin is the player's team this season for roster.Join: the one they are
// on, or else the last one they left after seasonStart ("" before the
// season has a dated start, when no stint counts).
func origin(ctx context.Context, q querier, seasonID, playerID int64, seasonStart string) (*roster.Origin, *int64, error) {
	var o roster.Origin
	var membership int64
	var qualifier bool
	err := q.QueryRowContext(ctx, `
		SELECT m.id, m.team_id, st.division, st.is_qualifier, m.left_at IS NULL
		FROM roster_memberships m JOIN season_teams st ON st.season_id = m.season_id AND st.team_id = m.team_id
		WHERE m.season_id = ? AND m.player_id = ? AND m.voided_at IS NULL AND (m.left_at IS NULL OR (? <> '' AND m.left_at >= ?))
		ORDER BY m.left_at IS NULL DESC, m.left_at DESC, m.id DESC LIMIT 1`,
		seasonID, playerID, seasonStart, seasonStart).Scan(&membership, &o.TeamID, &o.Division, &qualifier, &o.Active)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if qualifier {
		o.Division = 0
	}
	return &o, &membership, nil
}

func playerName(ctx context.Context, q querier, playerID int64) (string, error) {
	var name string
	var erased bool
	err := q.QueryRowContext(ctx, "SELECT name, erased_at IS NOT NULL FROM players WHERE id = ?", playerID).Scan(&name, &erased)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", ErrNoPlayer
	case err != nil:
		return "", err
	case erased:
		return "", ErrPlayerErased
	}
	return name, nil
}

func activeMembership(ctx context.Context, q querier, seasonID, teamID, playerID int64) (int64, error) {
	var id int64
	err := q.QueryRowContext(ctx, `SELECT id FROM roster_memberships
		WHERE season_id = ? AND team_id = ? AND player_id = ? AND left_at IS NULL`, seasonID, teamID, playerID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNoRoster
	}
	return id, err
}

// endMembership closes a stint and the deputy grant its player held on the team.
func endMembership(ctx context.Context, tx *sql.Tx, id int64, by *int64, now time.Time) error {
	if err := guardDeputyRemoval(ctx, tx, id, by, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE roster_memberships SET left_at = ?, left_by = ? WHERE id = ?", stamp(now), by, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE team_deputies SET revoked_at = ?1, revoked_by = ?2
		WHERE revoked_at IS NULL AND (season_id, team_id, player_id) =
		      (SELECT season_id, team_id, player_id FROM roster_memberships WHERE id = ?3)`, stamp(now), by, id)
	return err
}

// JoinDACHRoster puts a player on the team's roster (§9): before the first
// matchday window as part of the initial roster, after it as one of the
// team's two additions, or as a transfer from a team of the other division.
// Only an admin account completes a transfer, also of a player their old
// team already released, and may move a player still listed, which ends that
// stint; neither a team nor the system path (by nil) can.
func (s *Store) JoinDACHRoster(ctx context.Context, j DACHJoin, by *int64, now time.Time) (DACHJoinResult, error) {
	var res DACHJoinResult
	err := s.Write(ctx, func(tx *sql.Tx) (err error) {
		res, err = joinDACH(ctx, tx, j, by, now)
		return err
	})
	return res, err
}

// CreateDACHPlayer adds a new player, with a slug made from their name, and
// puts them on the team's roster like JoinDACHRoster; j.PlayerID is ignored.
func (s *Store) CreateDACHPlayer(ctx context.Context, j DACHJoin, d RosterPlayerData, by *int64, now time.Time) (int64, DACHJoinResult, error) {
	var res DACHJoinResult
	err := s.Write(ctx, func(tx *sql.Tx) error {
		if err := dachSeason(ctx, tx, j.SeasonID); err != nil {
			return err
		}
		if _, err := dachTeamEntry(ctx, tx, j.SeasonID, j.TeamID); err != nil {
			return err
		}
		if err := authorizeDACH(ctx, tx, by, j.SeasonID, j.TeamID, now, can(roster.PermRoster)); err != nil {
			return err
		}
		slug, err := freePlayerSlug(ctx, tx, playerSlug(d.Name))
		if err != nil {
			return err
		}
		if j.PlayerID, err = createPlayer(ctx, tx, PlayerSettings{slug, d.Name, d.Nickname, d.Discord}, by); err != nil {
			return err
		}
		res, err = joinDACH(ctx, tx, j, by, now)
		return err
	})
	return res.playerID, res, err
}

func joinDACH(ctx context.Context, tx *sql.Tx, j DACHJoin, by *int64, now time.Time) (DACHJoinResult, error) {
	res := DACHJoinResult{playerID: j.PlayerID}
	err := func() error {
		if err := dachSeason(ctx, tx, j.SeasonID); err != nil {
			return err
		}
		team, err := dachTeamEntry(ctx, tx, j.SeasonID, j.TeamID)
		if err != nil {
			return err
		}
		if err := authorizeDACH(ctx, tx, by, j.SeasonID, j.TeamID, now, can(roster.PermRoster)); err != nil {
			return err
		}
		name, err := playerName(ctx, tx, j.PlayerID)
		if err != nil {
			return err
		}
		windows, err := seasonWindows(ctx, tx, j.SeasonID)
		if err != nil {
			return err
		}
		timing := roster.TimingOn(windows, now.In(scheduleZone).Format(time.DateOnly))
		start, err := seasonStartStamp(windows)
		if err != nil {
			return err
		}
		join := roster.Join{TeamID: j.TeamID, Division: team.division, Timing: timing, WithDeparture: j.Departing != nil}
		if by != nil {
			a, err := dachActor(ctx, tx, *by, j.SeasonID, j.TeamID, now)
			if err != nil {
				return err
			}
			join.Official = a.Admin
		}
		if j.AttestMinAge {
			if err := attestMinAge(ctx, tx, j.PlayerID, name, team.name, by, now); err != nil {
				return err
			}
		}
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM player_attestations WHERE player_id = ? AND kind = 'min_age_13')",
			j.PlayerID).Scan(&join.Attested); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM roster_memberships WHERE season_id = ? AND team_id = ? AND left_at IS NULL",
			j.SeasonID, j.TeamID).Scan(&join.Size); err != nil {
			return err
		}
		if join.AdditionsUsed, err = additionsUsed(ctx, tx, j.SeasonID, j.TeamID); err != nil {
			return err
		}
		var replaced *int64
		if j.Departing != nil {
			if *j.Departing == j.PlayerID {
				return ErrNoRoster
			}
			departing, err := activeMembership(ctx, tx, j.SeasonID, j.TeamID, *j.Departing)
			if err != nil {
				return err
			}
			replaced = &departing
		}
		from, fromMembership, err := origin(ctx, tx, j.SeasonID, j.PlayerID, start)
		if err != nil {
			return err
		}
		join.From = from
		if res.Kind, err = roster.DACH2027.Check(join); err != nil {
			return err
		}
		if j.Transfer && res.Kind == roster.KindAddition {
			return ErrNoTransfer
		}
		res.Effective = timing.Effective
		if replaced != nil {
			if err := endMembership(ctx, tx, *replaced, by, now); err != nil {
				return err
			}
		}
		var transferFrom *int64
		if res.Kind == roster.KindTransfer {
			transferFrom = fromMembership
			if from.Active {
				if err := endMembership(ctx, tx, *fromMembership, by, now); err != nil {
					return err
				}
			}
		}
		if err := checkJoinAuthority(ctx, tx, j.SeasonID, j.TeamID, j.PlayerID, now); err != nil {
			return err
		}
		r, err := tx.ExecContext(ctx, `INSERT INTO roster_memberships
			(season_id, team_id, player_id, kind, joined_at, effective_matchday, transfer_from, replaced_id, created_by)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			j.SeasonID, j.TeamID, j.PlayerID, res.Kind, stamp(now), res.Effective, transferFrom, replaced, by)
		if err != nil {
			return err
		}
		if res.MembershipID, err = r.LastInsertId(); err != nil {
			return err
		}
		detail := map[string]any{"team": team.name, "kind": res.Kind, "effective": res.Effective}
		if j.Departing != nil {
			detail["departing"] = *j.Departing
		}
		if from != nil && res.Kind == roster.KindTransfer {
			detail["from_team"] = from.TeamID
		}
		return auditPlayerEntry(ctx, tx, by, &j.PlayerID, "roster.join", name, detail)
	}()
	return res, err
}

// LeaveDACHRoster takes a player off the team's roster. Their stint, and so
// the lineups they played in, stay; any deputy grant they held ends.
func (s *Store) LeaveDACHRoster(ctx context.Context, seasonID, teamID, playerID int64, by *int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		if err := dachSeason(ctx, tx, seasonID); err != nil {
			return err
		}
		team, err := dachTeamEntry(ctx, tx, seasonID, teamID)
		if err != nil {
			return err
		}
		if err := authorizeDACH(ctx, tx, by, seasonID, teamID, now, can(roster.PermRoster)); err != nil {
			return err
		}
		id, err := activeMembership(ctx, tx, seasonID, teamID, playerID)
		if err != nil {
			return err
		}
		if err := endMembership(ctx, tx, id, by, now); err != nil {
			return err
		}
		var name string
		if err := tx.QueryRowContext(ctx, "SELECT name FROM players WHERE id = ?", playerID).Scan(&name); err != nil {
			return err
		}
		return auditPlayerEntry(ctx, tx, by, &playerID, "roster.leave", name, map[string]any{"team": team.name})
	})
}

// RuleDACHEffective records an admin's ruling on a stint whose first
// playable slot the concept leaves open (roster.Timing.Effective nil).
func (s *Store) RuleDACHEffective(ctx context.Context, membershipID int64, slot int, ruling string, by *int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		var seasonID, teamID, playerID int64
		var effective sql.NullInt64
		var voided bool
		err := tx.QueryRowContext(ctx, "SELECT season_id, team_id, player_id, effective_matchday, voided_at IS NOT NULL FROM roster_memberships WHERE id = ?", membershipID).
			Scan(&seasonID, &teamID, &playerID, &effective, &voided)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoMembership
		}
		if err != nil {
			return err
		}
		if voided {
			return ErrMembershipVoided
		}
		if effective.Valid {
			return ErrAlreadyRuled
		}
		if err := authorizeDACH(ctx, tx, by, seasonID, teamID, now, func(a roster.Actor) bool { return a.Admin }); err != nil {
			return err
		}
		var last int
		if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(no), 0) FROM matchdays WHERE season_id = ?", seasonID).Scan(&last); err != nil {
			return err
		}
		if slot < roster.Preseason || slot > roster.AfterRegular(last) {
			return ErrBadSlot
		}
		if _, err := tx.ExecContext(ctx, "UPDATE roster_memberships SET effective_matchday = ?, ruling = ?, ruled_by = ? WHERE id = ?",
			slot, ruling, by, membershipID); err != nil {
			return err
		}
		var name string
		if err := tx.QueryRowContext(ctx, "SELECT name FROM players WHERE id = ?", playerID).Scan(&name); err != nil {
			return err
		}
		return auditPlayerEntry(ctx, tx, by, &playerID, "roster.rule", name, map[string]any{"membership": membershipID, "effective": slot, "ruling": ruling})
	})
}

// AttestMinimumAge records that the player is 13 or older (§2) apart from a
// registration. The attestation holds for every team, so only an admin may
// give it here; a team attests with the registration (DACHJoin.AttestMinAge).
func (s *Store) AttestMinimumAge(ctx context.Context, seasonID, teamID, playerID int64, by *int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		if err := dachSeason(ctx, tx, seasonID); err != nil {
			return err
		}
		team, err := dachTeamEntry(ctx, tx, seasonID, teamID)
		if err != nil {
			return err
		}
		if err := authorizeDACH(ctx, tx, by, seasonID, teamID, now, func(a roster.Actor) bool { return a.Admin }); err != nil {
			return err
		}
		name, err := playerName(ctx, tx, playerID)
		if err != nil {
			return err
		}
		return attestMinAge(ctx, tx, playerID, name, team.name, by, now)
	})
}

func attestMinAge(ctx context.Context, tx *sql.Tx, playerID int64, name, team string, by *int64, now time.Time) error {
	r, err := tx.ExecContext(ctx, `INSERT INTO player_attestations (player_id, kind, attested_at, attested_by)
		VALUES (?, 'min_age_13', ?, ?) ON CONFLICT DO NOTHING`, playerID, stamp(now), by)
	if err != nil {
		return err
	}
	if n, err := r.RowsAffected(); err != nil || n == 0 {
		return err
	}
	return auditPlayerEntry(ctx, tx, by, &playerID, "player.attest", name, map[string]any{"kind": "min_age_13", "team": team})
}

// WithdrawAttestation takes back a wrong attestation of the player's minimum
// age. Until there is a new one, they can't be named for a duel or hand in a
// deck; results already published stay.
func (s *Store) WithdrawAttestation(ctx context.Context, seasonID, teamID, playerID int64, reason string, by *int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		if err := dachSeason(ctx, tx, seasonID); err != nil {
			return err
		}
		team, err := dachTeamEntry(ctx, tx, seasonID, teamID)
		if err != nil {
			return err
		}
		if err := authorizeDACH(ctx, tx, by, seasonID, teamID, now, func(a roster.Actor) bool { return a.Admin }); err != nil {
			return err
		}
		name, err := playerName(ctx, tx, playerID)
		if err != nil {
			return err
		}
		var at string
		var attestedBy *int64
		err = tx.QueryRowContext(ctx, "DELETE FROM player_attestations WHERE player_id = ? AND kind = 'min_age_13' RETURNING attested_at, attested_by", playerID).
			Scan(&at, &attestedBy)
		if errors.Is(err, sql.ErrNoRows) {
			return roster.ErrNotAttested
		}
		if err != nil {
			return err
		}
		return auditPlayerEntry(ctx, tx, by, &playerID, "player.attest_withdraw", name, map[string]any{"kind": "min_age_13", "team": team.name,
			"reason": reason, "attested_at": at, "attested_by": attestedBy})
	})
}

// SetTeamCountry sets where the team comes from in the season (§2); an admin
// or its manager may. Later seasons and the team itself follow unless they
// already differ; earlier seasons keep theirs.
func (s *Store) SetTeamCountry(ctx context.Context, seasonID, teamID int64, c roster.Country, by *int64, now time.Time) error {
	if _, err := roster.ParseCountry(string(c)); err != nil {
		return err
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		if err := dachSeason(ctx, tx, seasonID); err != nil {
			return err
		}
		team, err := dachTeamEntry(ctx, tx, seasonID, teamID)
		if err != nil {
			return err
		}
		if err := authorizeDACH(ctx, tx, by, seasonID, teamID, now, roster.Actor.CanAppointDeputies); err != nil {
			return err
		}
		if team.country != nil && *team.country == string(c) {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE season_teams SET country = ?1 WHERE team_id = ?2 AND (season_id = ?3 OR country IS ?4 AND season_id IN (
			SELECT later.id FROM seasons later, seasons this WHERE this.id = ?3
			  AND (coalesce(later.starts_on, '9999'), later.id) > (coalesce(this.starts_on, '9999'), this.id)))`, c, teamID, seasonID, team.country); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE teams SET country = ? WHERE id = ? AND country IS ?", c, teamID, team.country); err != nil {
			return err
		}
		return audit(ctx, tx, by, "team.country", team.name, map[string]any{"from": team.country, "to": c})
	})
}

// GrantDeputy makes the account a deputy of the team with perms, replacing
// an earlier grant. The account must be playerID's as an admin verified it
// (VerifyPlayerAccount) and serve no other team of the season. The grant
// lapses when playerID leaves the roster or the link is revoked.
func (s *Store) GrantDeputy(ctx context.Context, seasonID, teamID, accountID, playerID int64, perms []roster.Permission, by *int64, now time.Time) (int64, error) {
	raw := make([]string, len(perms))
	for i, p := range perms {
		raw[i] = string(p)
	}
	clean, err := roster.ParsePermissions(raw)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.Write(ctx, func(tx *sql.Tx) error {
		if err := dachSeason(ctx, tx, seasonID); err != nil {
			return err
		}
		team, err := dachTeamEntry(ctx, tx, seasonID, teamID)
		if err != nil {
			return err
		}
		if err := authorizeDACH(ctx, tx, by, seasonID, teamID, now, roster.Actor.CanAppointDeputies); err != nil {
			return err
		}
		var disabled bool
		err = tx.QueryRowContext(ctx, "SELECT disabled_at IS NOT NULL FROM accounts WHERE id = ?", accountID).Scan(&disabled)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoAccount
		}
		if err != nil {
			return err
		}
		if disabled {
			return ErrAccountDisabled
		}
		if _, err := activeMembership(ctx, tx, seasonID, teamID, playerID); err != nil {
			return err
		}
		if err := checkDeputyGrant(ctx, tx, seasonID, teamID, accountID, playerID, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE team_deputies SET revoked_at = ?, revoked_by = ?
			WHERE season_id = ? AND team_id = ? AND account_id = ? AND revoked_at IS NULL`, stamp(now), by, seasonID, teamID, accountID); err != nil {
			return err
		}
		b, err := json.Marshal(clean)
		if err != nil {
			return err
		}
		r, err := tx.ExecContext(ctx, `INSERT INTO team_deputies (season_id, team_id, account_id, player_id, permissions, granted_at, granted_by)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, seasonID, teamID, accountID, playerID, string(b), stamp(now), by)
		if err != nil {
			return err
		}
		if id, err = r.LastInsertId(); err != nil {
			return err
		}
		return auditPlayerEntry(ctx, tx, by, &playerID, "deputy.grant", team.name, map[string]any{"account": accountID, "player": playerID, "permissions": clean})
	})
	return id, err
}

func (s *Store) RevokeDeputy(ctx context.Context, seasonID, teamID, accountID int64, by *int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		if err := dachSeason(ctx, tx, seasonID); err != nil {
			return err
		}
		team, err := dachTeamEntry(ctx, tx, seasonID, teamID)
		if err != nil {
			return err
		}
		if err := authorizeDACH(ctx, tx, by, seasonID, teamID, now, roster.Actor.CanAppointDeputies); err != nil {
			return err
		}
		r, err := tx.ExecContext(ctx, `UPDATE team_deputies SET revoked_at = ?, revoked_by = ?
			WHERE season_id = ? AND team_id = ? AND account_id = ? AND revoked_at IS NULL`, stamp(now), by, seasonID, teamID, accountID)
		if err != nil {
			return err
		}
		if n, err := r.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrNoDeputy
		}
		return audit(ctx, tx, by, "deputy.revoke", team.name, map[string]any{"account": accountID})
	})
}

// TeamDeputies lists the team's standing grants, whether or not the deputy
// is still on the roster (DACHActor says whether a grant counts).
func (s *Store) TeamDeputies(ctx context.Context, seasonID, teamID int64) ([]Deputy, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT d.id, d.account_id, d.player_id, a.email, p.name, d.permissions, d.granted_at, d.granted_by
		FROM team_deputies d JOIN accounts a ON a.id = d.account_id JOIN players p ON p.id = d.player_id
		WHERE d.season_id = ? AND d.team_id = ? AND d.revoked_at IS NULL ORDER BY d.granted_at, d.id`, seasonID, teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Deputy{}
	for rows.Next() {
		var d Deputy
		var perms string
		if err := rows.Scan(&d.ID, &d.AccountID, &d.PlayerID, &d.Email, &d.PlayerName, &perms, &d.GrantedAt, &d.GrantedBy); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(perms), &d.Permissions); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// fixtureSlot places a dach2027 match among the season's roster slots: its
// matchday for a regular match, even when postponed; Preseason for the
// relegation ties; after the last matchday for the finals.
func fixtureSlot(ctx context.Context, q querier, matchID, teamID int64) (int64, int, error) {
	f, err := matchCompetitionFormat(ctx, q, matchID)
	if err != nil {
		return 0, 0, err
	}
	if f != league.FormatDACH2027 {
		return 0, 0, ErrNotDACHSeason
	}
	var seasonID int64
	var stage string
	var no sql.NullInt64
	var last int
	var plays bool
	err = q.QueryRowContext(ctx, `
		SELECT m.season_id, m.stage, md.no, (SELECT coalesce(max(no), 0) FROM matchdays WHERE season_id = m.season_id), ? IN (m.team_a, m.team_b)
		FROM matches m LEFT JOIN matchdays md ON md.id = m.matchday_id WHERE m.id = ?`, teamID, matchID).
		Scan(&seasonID, &stage, &no, &last, &plays)
	if err != nil {
		return 0, 0, err
	}
	if !plays {
		return 0, 0, ErrNotInMatch
	}
	switch stage {
	case "regular":
		return seasonID, int(no.Int64), nil
	case "div1_relegation", "qualifier_relegation":
		return seasonID, roster.Preseason, nil
	case "semi1", "semi2", "final", "third":
		return seasonID, roster.AfterRegular(last), nil
	}
	return 0, 0, fmt.Errorf("%w: stage %q", roster.ErrPolicyUndefined, stage)
}

func stintsAt(ctx context.Context, q querier, seasonID, teamID int64, at time.Time) (map[int64]roster.Stint, error) {
	rows, err := q.QueryContext(ctx, `SELECT player_id, joined_at, left_at, effective_matchday FROM roster_memberships
		WHERE season_id = ?1 AND team_id = ?2 AND joined_at <= ?3 AND (left_at IS NULL OR left_at > ?3)`, seasonID, teamID, stamp(at))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]roster.Stint{}
	for rows.Next() {
		var player int64
		var joined string
		var left sql.NullString
		var effective sql.NullInt64
		if err := rows.Scan(&player, &joined, &left, &effective); err != nil {
			return nil, err
		}
		st := roster.Stint{TeamID: teamID}
		if st.JoinedAt, err = time.Parse(time.RFC3339, joined); err != nil {
			return nil, err
		}
		if left.Valid {
			t, err := time.Parse(time.RFC3339, left.String)
			if err != nil {
				return nil, err
			}
			st.LeftAt = &t
		}
		if effective.Valid {
			n := int(effective.Int64)
			st.Effective = &n
		}
		out[player] = st
	}
	return out, rows.Err()
}

// CheckDACHLineup says whether the players may all be named for the team in
// the match at time at (§9): distinct, on the roster then, attested 13+ now
// and eligible from the match's matchday. A refusal is an *IneligibleError.
// Passing an earlier at checks a former lineup against the roster it was
// made from.
func (s *Store) CheckDACHLineup(ctx context.Context, matchID, teamID int64, players []int64, at time.Time) error {
	return checkDACHLineup(ctx, s.db, matchID, teamID, players, at)
}

// checkDACHLineup lets a lineup write check inside its own transaction, so a
// departure can't commit between the check and the write.
func checkDACHLineup(ctx context.Context, q querier, matchID, teamID int64, players []int64, at time.Time) error {
	eligible, err := dachDeckEligible(ctx, q, matchID, teamID, at)
	if err != nil {
		return err
	}
	seen := map[int64]bool{}
	for _, p := range players {
		if seen[p] {
			return &IneligibleError{p, roster.ErrDuplicatePlayer}
		}
		seen[p] = true
		reason, ok := eligible[p]
		if !ok {
			reason = roster.ErrNotMember
		}
		if reason != nil {
			return &IneligibleError{p, reason}
		}
	}
	return nil
}

func (s *Store) DACHEligiblePlayers(ctx context.Context, matchID, teamID int64, at time.Time) ([]int64, error) {
	eligible, err := dachDeckEligible(ctx, s.db, matchID, teamID, at)
	if err != nil {
		return nil, err
	}
	out := []int64{}
	for p, reason := range eligible {
		if reason == nil {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out, nil
}

type DACHCandidate struct {
	RosterCandidate
	Attested bool
}

// DACHCandidates are players a team may register in the dach2027 season:
// not erased, on no roster of it now, and with q in their folded name or
// nickname.
func (s *Store) DACHCandidates(ctx context.Context, seasonID int64, q string) ([]DACHCandidate, error) {
	needle := slugFold(q)
	out := []DACHCandidate{}
	if needle == "" {
		return out, nil
	}
	if err := dachSeason(ctx, s.db, seasonID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.id, p.slug, p.name, p.nickname, t.id, t.slug, t.name,
		       EXISTS (SELECT 1 FROM player_attestations a WHERE a.player_id = p.id AND a.kind = 'min_age_13')
		FROM players p
		LEFT JOIN teams t ON t.id = (SELECT r.team_id FROM rosters r JOIN seasons s ON s.id = r.season_id
		                             WHERE r.player_id = p.id ORDER BY coalesce(s.starts_on, '') DESC, s.id DESC LIMIT 1)
		WHERE p.erased_at IS NULL
		  AND NOT EXISTS (SELECT 1 FROM roster_memberships m WHERE m.player_id = p.id AND m.season_id = ? AND m.left_at IS NULL)
		ORDER BY lower(p.name), p.slug`, seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() && len(out) < maxCandidates {
		var c DACHCandidate
		var teamID sql.NullInt64
		var teamSlug, teamName sql.NullString
		if err := rows.Scan(&c.ID, &c.Slug, &c.Name, &c.Nickname, &teamID, &teamSlug, &teamName, &c.Attested); err != nil {
			return nil, err
		}
		if !strings.Contains(slugFold(c.Name), needle) && (c.Nickname == nil || !strings.Contains(slugFold(*c.Nickname), needle)) {
			continue
		}
		if teamID.Valid {
			c.LastTeam = &MatchTeam{teamID.Int64, teamSlug.String, teamName.String}
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
