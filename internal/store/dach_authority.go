package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"inkwell/internal/league"
	"inkwell/internal/roster"
)

// Operational authority over a dach2027 team (manager, roster deputy) must
// not span two teams of one season, or one account could act for both sides
// of a duel. A deputy grant counts only for the account an admin verified as
// its player's own (player_accounts, migration 031).

var (
	ErrPlayerAccountUnverified = errors.New("account isn't verified as the player's own")
	ErrPlayerAccountTaken      = errors.New("player or account is already linked to another")
	ErrNoPlayerAccount         = errors.New("no such player account link")
	ErrVerificationReason      = errors.New("verification needs a reason of 1–500 characters")
	ErrDeputyTaken             = errors.New("player already deputizes under another account")
	ErrDeputyRemoval           = fmt.Errorf("%w: only the manager or an admin may end another deputy's grant", roster.ErrForbidden)
	ErrEntryManagerConflict    = fmt.Errorf("%w: a manager of the team serves another team of the season", ErrStakeholderConflict)
)

// EntryManagerConflict names the team whose entry ErrEntryManagerConflict
// refused, as one write may enter many.
type EntryManagerConflict struct{ Team string }

func (e EntryManagerConflict) Error() string { return ErrEntryManagerConflict.Error() + ": " + e.Team }
func (e EntryManagerConflict) Unwrap() error { return ErrEntryManagerConflict }

type PlayerAccount struct {
	ID, PlayerID, AccountID int64
	Reason, VerifiedAt      string
	VerifiedBy              *int64
}

func verificationReason(reason string) (string, error) {
	clean := strings.TrimSpace(reason)
	if clean == "" || utf8.RuneCountInString(clean) > 500 {
		return "", ErrVerificationReason
	}
	return clean, nil
}

// requireAdmin lets by (nil: the system or the command line) act only if it
// is an enabled admin.
func requireAdmin(ctx context.Context, q querier, by *int64) error {
	if by == nil {
		return nil
	}
	var admin bool
	if err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM accounts a JOIN account_roles r ON r.account_id = a.id
		WHERE a.id = ? AND a.disabled_at IS NULL AND r.role = 'admin')`, *by).Scan(&admin); err != nil {
		return err
	}
	if !admin {
		return roster.ErrForbidden
	}
	return nil
}

func enabledAccount(ctx context.Context, q querier, accountID int64) error {
	var disabled bool
	err := q.QueryRowContext(ctx, "SELECT disabled_at IS NOT NULL FROM accounts WHERE id = ?", accountID).Scan(&disabled)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ErrNoAccount
	case err != nil:
		return err
	case disabled:
		return ErrAccountDisabled
	}
	return nil
}

func verifiedPlayerAccount(ctx context.Context, q querier, accountID, playerID int64) (bool, error) {
	var ok bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM player_accounts
		WHERE account_id = ? AND player_id = ? AND revoked_at IS NULL)`, accountID, playerID).Scan(&ok)
	return ok, err
}

// VerifyPlayerAccount records an admin's finding that the account is the
// player's own, with how it was established. Verifying a standing link again
// changes nothing.
func (s *Store) VerifyPlayerAccount(ctx context.Context, accountID, playerID int64, reason string, by *int64, now time.Time) (int64, error) {
	clean, err := verificationReason(reason)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.Write(ctx, func(tx *sql.Tx) error {
		if err := requireAdmin(ctx, tx, by); err != nil {
			return err
		}
		if err := enabledAccount(ctx, tx, accountID); err != nil {
			return err
		}
		name, err := playerName(ctx, tx, playerID)
		if err != nil {
			return err
		}
		var otherPlayer, otherAccount int64
		err = tx.QueryRowContext(ctx, `SELECT id, player_id, account_id FROM player_accounts
			WHERE revoked_at IS NULL AND account_id IS NOT NULL AND (account_id = ?1 OR player_id = ?2) ORDER BY id LIMIT 1`, accountID, playerID).
			Scan(&id, &otherPlayer, &otherAccount)
		switch {
		case err == nil && otherPlayer == playerID && otherAccount == accountID:
			return nil
		case err == nil:
			return ErrPlayerAccountTaken
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		if err := checkLinkAuthority(ctx, tx, accountID, playerID, now); err != nil {
			return err
		}
		r, err := tx.ExecContext(ctx, `INSERT INTO player_accounts (player_id, account_id, reason, verified_at, verified_by)
			VALUES (?, ?, ?, ?, ?)`, playerID, accountID, clean, stamp(now), by)
		if err != nil {
			return err
		}
		if id, err = r.LastInsertId(); err != nil {
			return err
		}
		return auditPlayerEntry(ctx, tx, by, &playerID, "player.account_verify", name, map[string]any{"account": accountID, "reason": clean})
	})
	return id, err
}

// RevokePlayerAccount ends the link, and with it every deputy grant that
// rested on it.
func (s *Store) RevokePlayerAccount(ctx context.Context, accountID, playerID int64, reason string, by *int64, now time.Time) error {
	clean, err := verificationReason(reason)
	if err != nil {
		return err
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		if err := requireAdmin(ctx, tx, by); err != nil {
			return err
		}
		r, err := tx.ExecContext(ctx, `UPDATE player_accounts SET revoked_at = ?, revoked_by = ?
			WHERE account_id = ? AND player_id = ? AND revoked_at IS NULL`, stamp(now), by, accountID, playerID)
		if err != nil {
			return err
		}
		if n, err := r.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrNoPlayerAccount
		}
		g, err := tx.ExecContext(ctx, `UPDATE team_deputies SET revoked_at = ?, revoked_by = ?
			WHERE account_id = ? AND player_id = ? AND revoked_at IS NULL`, stamp(now), by, accountID, playerID)
		if err != nil {
			return err
		}
		grants, err := g.RowsAffected()
		if err != nil {
			return err
		}
		var name string
		if err := tx.QueryRowContext(ctx, "SELECT name FROM players WHERE id = ?", playerID).Scan(&name); err != nil {
			return err
		}
		return auditPlayerEntry(ctx, tx, by, &playerID, "player.account_revoke", name,
			map[string]any{"account": accountID, "reason": clean, "deputy_grants_revoked": grants})
	})
}

// DeputyCandidateStatus omits the private verification reason and account identity.
func (s *Store) DeputyCandidateStatus(ctx context.Context, playerID int64) (verified, disabled bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT a.disabled_at IS NOT NULL FROM player_accounts p
 JOIN accounts a ON a.id=p.account_id WHERE p.player_id=? AND p.revoked_at IS NULL`, playerID).Scan(&disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	return err == nil, disabled, err
}

// PlayerAccountOf is the account verified as the player's own, if any.
func (s *Store) PlayerAccountOf(ctx context.Context, playerID int64) (*PlayerAccount, error) {
	var l PlayerAccount
	err := s.db.QueryRowContext(ctx, `SELECT id, player_id, account_id, reason, verified_at, verified_by FROM player_accounts
		WHERE player_id = ? AND revoked_at IS NULL AND account_id IS NOT NULL`, playerID).
		Scan(&l.ID, &l.PlayerID, &l.AccountID, &l.Reason, &l.VerifiedAt, &l.VerifiedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &l, err
}

// otherTeamAuthority says whether the account serves a team of the season
// other than teamID at now, as manager or deputy.
func otherTeamAuthority(ctx context.Context, q querier, seasonID, teamID, accountID int64, now time.Time) (bool, error) {
	serves, err := stakeholderTeams(ctx, q, seasonID, accountID, now)
	if err != nil {
		return false, err
	}
	for t := range serves {
		if t != teamID {
			return true, nil
		}
	}
	return false, nil
}

// dachManagerConflict refuses making the account the team's manager while it
// serves another team in a dach2027 season the team is entered in. Managers
// aren't per season, so every such season counts.
func dachManagerConflict(ctx context.Context, q querier, teamID, accountID int64, now time.Time) error {
	rows, err := q.QueryContext(ctx, `SELECT st.season_id FROM season_teams st JOIN seasons s ON s.id = st.season_id
		WHERE st.team_id = ? AND s.competition_format = ?`, teamID, league.FormatDACH2027)
	if err != nil {
		return err
	}
	var seasons []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		seasons = append(seasons, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, season := range seasons {
		conflict, err := otherTeamAuthority(ctx, q, season, teamID, accountID, now)
		if err != nil {
			return err
		}
		if conflict {
			return ErrStakeholderConflict
		}
	}
	return nil
}

// checkEntryManagers refuses entering the team in a dach2027 season while one
// of its managers serves another team there: dachManagerConflict only sees
// the seasons a team is already in when the manager is added. Other formats
// keep sharing managers.
func checkEntryManagers(ctx context.Context, q querier, seasonID, teamID int64, team string, now time.Time) error {
	f, err := seasonCompetitionFormat(ctx, q, seasonID)
	if err != nil || f != league.FormatDACH2027 {
		return err
	}
	rows, err := q.QueryContext(ctx, `SELECT tm.account_id FROM team_managers tm
		JOIN account_roles r ON r.account_id = tm.account_id AND r.role = 'manager'
		WHERE tm.team_id = ?`, teamID)
	if err != nil {
		return err
	}
	var managers []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		managers = append(managers, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, account := range managers {
		conflict, err := otherTeamAuthority(ctx, q, seasonID, teamID, account, now)
		if err != nil {
			return err
		}
		if conflict {
			return EntryManagerConflict{Team: team}
		}
	}
	return nil
}

// revokeErasedPlayerLinks leaves no row tying an account to the erased
// person, past ones included, and replaces link reasons, which may describe
// them. The rows stay as history of when authority existed.
func revokeErasedPlayerLinks(ctx context.Context, tx *sql.Tx, playerID int64, by *int64) (links, grants int64, err error) {
	const now = "strftime('%Y-%m-%dT%H:%M:%SZ', 'now')"
	r, err := tx.ExecContext(ctx, `UPDATE player_accounts SET revoked_at = max(verified_at, `+now+`), revoked_by = ?2
		WHERE player_id = ?1 AND revoked_at IS NULL AND account_id IS NOT NULL`, playerID, by)
	if err != nil {
		return 0, 0, err
	}
	if links, err = r.RowsAffected(); err != nil {
		return 0, 0, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE player_accounts SET account_id = NULL, reason = ?2,
		revoked_by = iif(revoked_at IS NULL, ?3, revoked_by),
		revoked_at = coalesce(revoked_at, max(verified_at, `+now+`)) WHERE player_id = ?1`, playerID, ErasedName, by); err != nil {
		return 0, 0, err
	}
	r, err = tx.ExecContext(ctx, `UPDATE team_deputies SET revoked_at = max(granted_at, `+now+`), revoked_by = ?2
		WHERE player_id = ?1 AND revoked_at IS NULL AND account_id IS NOT NULL`, playerID, by)
	if err != nil {
		return 0, 0, err
	}
	if grants, err = r.RowsAffected(); err != nil {
		return 0, 0, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE team_deputies SET account_id = NULL,
		revoked_by = iif(revoked_at IS NULL, ?2, revoked_by),
		revoked_at = coalesce(revoked_at, max(granted_at, `+now+`)) WHERE player_id = ?1`, playerID, by)
	return links, grants, err
}

// checkDeputyGrant holds what GrantDeputy needs beyond the actor's right to
// appoint: the account is the player's verified own, serves no other team of
// the season, and the player deputizes under no other account this season.
func checkDeputyGrant(ctx context.Context, q querier, seasonID, teamID, accountID, playerID int64, now time.Time) error {
	ok, err := verifiedPlayerAccount(ctx, q, accountID, playerID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrPlayerAccountUnverified
	}
	conflict, err := otherTeamAuthority(ctx, q, seasonID, teamID, accountID, now)
	if err != nil {
		return err
	}
	if conflict {
		return ErrStakeholderConflict
	}
	var taken bool
	if err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM team_deputies
		WHERE season_id = ? AND player_id = ? AND account_id <> ? AND revoked_at IS NULL)`,
		seasonID, playerID, accountID).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return ErrDeputyTaken
	}
	return nil
}

// restrictActor withdraws what an account may do for the team once its
// authority spans another team of the season; an admin keeps theirs.
func restrictActor(ctx context.Context, q querier, a roster.Actor, accountID, seasonID, teamID int64, now time.Time) (roster.Actor, error) {
	if a.Admin || (!a.Manager && !a.DeputyActive) {
		return a, nil
	}
	conflict, err := otherTeamAuthority(ctx, q, seasonID, teamID, accountID, now)
	if err != nil || !conflict {
		return a, err
	}
	return roster.Actor{}, nil
}

// guardDeputyRemoval keeps an actor who can't appoint deputies from ending
// another account's grant by taking its player off the roster.
func guardDeputyRemoval(ctx context.Context, tx *sql.Tx, membershipID int64, by *int64, now time.Time) error {
	if by == nil {
		return nil
	}
	var seasonID, teamID int64
	var others bool
	if err := tx.QueryRowContext(ctx, `SELECT m.season_id, m.team_id, EXISTS (SELECT 1 FROM team_deputies d
			WHERE d.season_id = m.season_id AND d.team_id = m.team_id AND d.player_id = m.player_id
			  AND d.revoked_at IS NULL AND d.account_id IS NOT NULL AND d.account_id <> ?2)
		FROM roster_memberships m WHERE m.id = ?1`, membershipID, *by).Scan(&seasonID, &teamID, &others); err != nil {
		return err
	}
	if !others {
		return nil
	}
	a, err := dachActor(ctx, tx, *by, seasonID, teamID, now)
	if err != nil {
		return err
	}
	if !a.CanAppointDeputies() {
		return ErrDeputyRemoval
	}
	return nil
}

// checkJoinAuthority refuses a player whose verified account serves another
// team of the season: taking them on would strip that account's authority
// there (restrictActor), so one team could disarm a rival manager.
func checkJoinAuthority(ctx context.Context, q querier, seasonID, teamID, playerID int64, now time.Time) error {
	var accountID int64
	err := q.QueryRowContext(ctx, `SELECT account_id FROM player_accounts
		WHERE player_id = ? AND revoked_at IS NULL AND account_id IS NOT NULL`, playerID).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	conflict, err := otherTeamAuthority(ctx, q, seasonID, teamID, accountID, now)
	if err != nil {
		return err
	}
	if conflict {
		return ErrStakeholderConflict
	}
	return nil
}

// checkLinkAuthority refuses a link that would tie the account to a roster
// team while it serves another team of the same dach2027 season.
func checkLinkAuthority(ctx context.Context, q querier, accountID, playerID int64, now time.Time) error {
	rows, err := q.QueryContext(ctx, `SELECT season_id, team_id FROM roster_memberships
		WHERE player_id = ?1 AND joined_at <= ?2 AND (left_at IS NULL OR left_at > ?2)`, playerID, stamp(now))
	if err != nil {
		return err
	}
	type stint struct{ season, team int64 }
	var stints []stint
	for rows.Next() {
		var st stint
		if err := rows.Scan(&st.season, &st.team); err != nil {
			rows.Close()
			return err
		}
		stints = append(stints, st)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, st := range stints {
		conflict, err := otherTeamAuthority(ctx, q, st.season, st.team, accountID, now)
		if err != nil {
			return err
		}
		if conflict {
			return ErrStakeholderConflict
		}
	}
	return nil
}
