package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"inkwell/internal/roster"
)

// Consent to publish personal data: a team's links and Discord are public
// only once one of its managers agreed; a streamer's photo,
// bio and links once the streamer did; a player's photo once the player's own
// consent is recorded. Names, results, decklists and logos
// are public regardless.

type Consent struct {
	At string
	By *int64
	// The account's name (nil if it has none) and email.
	ByName, ByEmail *string
}

// photoTeam is the team whose managers keep the photo of players row pl: its
// league team in the current season, else in its latest season on a roster;
// without any league roster, its team in the latest qualifier it played.
const photoTeam = `coalesce(
	(SELECT r.team_id FROM rosters r JOIN seasons se ON se.id = r.season_id WHERE r.player_id = pl.id
	 ORDER BY se.is_current DESC, coalesce(se.starts_on, '') DESC, se.id DESC LIMIT 1),
	(SELECT pa.team_id FROM t_roster tr JOIN participants pa ON pa.id = tr.participant_id JOIN tournaments tn ON tn.id = pa.tournament_id
	 WHERE tr.player_id = pl.id ORDER BY coalesce(tn.starts_at, tn.created_at) DESC, tn.id DESC, pa.id DESC LIMIT 1))`

// keptBy says whether the team, an SQL expression, keeps players row pl: their
// name and photo are the same wherever they play, so another team's qualifier
// entry can't change them.
func keptBy(team string) string {
	return `(coalesce(` + photoTeam + ` = ` + team + `, 0) AND NOT EXISTS (SELECT 1 FROM roster_memberships rm JOIN seasons se ON se.id = rm.season_id
		WHERE se.is_current AND rm.player_id = pl.id AND rm.left_at IS NULL AND rm.team_id <> ` + team + `))`
}

// shownPhoto is the photo a public page shows of players row pl.
const shownPhoto = `(CASE WHEN EXISTS (SELECT 1 FROM player_photo_consents pc WHERE pc.player_id = pl.id) THEN pl.image_path END)`

// Whether player ?2 is on team ?1 in the current season: on its legacy
// roster, or in a running dach2027 membership.
const (
	onLegacyRoster = `EXISTS (SELECT 1 FROM rosters r JOIN seasons se ON se.id = r.season_id
		WHERE se.is_current AND r.team_id = ?1 AND r.player_id = ?2)`
	onDACHRoster = `EXISTS (SELECT 1 FROM roster_memberships rm JOIN seasons se ON se.id = rm.season_id
		WHERE se.is_current AND rm.team_id = ?1 AND rm.player_id = ?2 AND rm.left_at IS NULL)`
)

// dachTeams are the teams with players row pl in a running membership of the
// current season.
const dachTeams = `(SELECT rm.team_id FROM roster_memberships rm JOIN seasons se ON se.id = rm.season_id
	WHERE se.is_current AND rm.player_id = pl.id AND rm.left_at IS NULL)`

// teamConsentColumns are teams row t's consent, scanned by consentScan.
const teamConsentColumns = `t.publish_consent_at, t.publish_consent_by,
	(SELECT nullif(a.name, '') FROM accounts a WHERE a.id = t.publish_consent_by),
	(SELECT a.email FROM accounts a WHERE a.id = t.publish_consent_by)`

type consentScan struct {
	at              sql.NullString
	by              *int64
	byName, byEmail *string
}

func (c *consentScan) dest() []any { return []any{&c.at, &c.by, &c.byName, &c.byEmail} }

func (c *consentScan) consent() *Consent {
	if !c.at.Valid {
		return nil
	}
	return &Consent{At: c.at.String, By: c.by, ByName: c.byName, ByEmail: c.byEmail}
}

// setConsent gives (at now, by by) or withdraws the consent of a teams or
// streamers row that exists. Giving it again keeps the first time.
func setConsent(ctx context.Context, tx *sql.Tx, table string, id int64, consent bool, by *int64, now time.Time) (changed bool, err error) {
	var given bool
	if err := tx.QueryRowContext(ctx, "SELECT publish_consent_at IS NOT NULL FROM "+table+" WHERE id = ?", id).Scan(&given); err != nil || given == consent {
		return false, err
	}
	var at any
	if consent {
		at = stamp(now)
	} else {
		by = nil
	}
	_, err = tx.ExecContext(ctx, "UPDATE "+table+" SET publish_consent_at = ?, publish_consent_by = ? WHERE id = ?", at, by, id)
	return err == nil, err
}

func consentAction(area string, consent bool) string {
	if consent {
		return area + ".consent"
	}
	return area + ".consent_withdraw"
}

// SetTeamConsent gives or withdraws the team's consent; by is the manager or
// admin doing it.
func (s *Store) SetTeamConsent(ctx context.Context, teamID int64, consent bool, by *int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		name, err := teamName(ctx, tx, teamID)
		if err != nil {
			return err
		}
		changed, err := setConsent(ctx, tx, "teams", teamID, consent, by, now)
		if err != nil || !changed {
			return err
		}
		return audit(ctx, tx, by, consentAction("team", consent), name, nil)
	})
}

func (s *Store) SetStreamerConsent(ctx context.Context, streamerID int64, consent bool, by *int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		st, err := streamerWhere(ctx, tx, "id = ?", streamerID)
		if err != nil {
			return err
		}
		changed, err := setConsent(ctx, tx, "streamers", streamerID, consent, by, now)
		if err != nil || !changed {
			return err
		}
		return audit(ctx, tx, by, consentAction("streamer", consent), st.Name, nil)
	})
}

// SetPlayerPhotoConsent records (at now, by by) or withdraws a player's
// consent to their photo being public. Whoever records it states that the
// player is 16 or older and agreed. Recording it again keeps the first time.
func (s *Store) SetPlayerPhotoConsent(ctx context.Context, playerID int64, consent bool, by *int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return setPlayerPhotoConsent(ctx, tx, playerID, consent, by, now)
	})
}

// SetTeamPlayerPhotoConsent is SetPlayerPhotoConsent for a player on the
// team's legacy roster in the current season (ErrNoRoster otherwise).
func (s *Store) SetTeamPlayerPhotoConsent(ctx context.Context, teamID, playerID int64, consent bool, by *int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		if err := checkOnRoster(ctx, tx, onLegacyRoster, teamID, playerID); err != nil {
			return err
		}
		return setPlayerPhotoConsent(ctx, tx, playerID, consent, by, now)
	})
}

// SetDACHPlayerPhotoConsent is SetPlayerPhotoConsent for a player in a
// running membership of the team in the current season.
func (s *Store) SetDACHPlayerPhotoConsent(ctx context.Context, seasonID, teamID, playerID int64, consent bool, by *int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		if err := checkDACHPhoto(ctx, tx, seasonID, teamID, playerID, by, now); err != nil {
			return err
		}
		return setPlayerPhotoConsent(ctx, tx, playerID, consent, by, now)
	})
}

// SetTournamentPlayerPhotoConsent is SetPlayerPhotoConsent for a player the
// participant's team keeps, until the tournament is over.
func (s *Store) SetTournamentPlayerPhotoConsent(ctx context.Context, participantID, playerID int64, consent bool, by *int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, part, err := writableParticipant(ctx, tx, participantID)
		if err != nil {
			return err
		}
		if err := inTRosterKept(ctx, tx, part, playerID); err != nil {
			return err
		}
		return setPlayerPhotoConsent(ctx, tx, playerID, consent, by, now)
	})
}

// SetDACHPlayerPhoto is SetPlayerPhoto for a player in a running membership
// of the team in the current season.
func (s *Store) SetDACHPlayerPhoto(ctx context.Context, seasonID, teamID, playerID int64, path *string, by *int64, now time.Time) (old *string, err error) {
	err = s.Write(ctx, func(tx *sql.Tx) error {
		if err := checkDACHPhoto(ctx, tx, seasonID, teamID, playerID, by, now); err != nil {
			return err
		}
		old, err = setPlayerPhoto(ctx, tx, playerID, path, by)
		return err
	})
	return old, err
}

func checkDACHPhoto(ctx context.Context, tx *sql.Tx, seasonID, teamID, playerID int64, by *int64, now time.Time) error {
	if err := authorizeDACH(ctx, tx, by, seasonID, teamID, now, can(roster.PermRoster)); err != nil {
		return err
	}
	return checkOnRoster(ctx, tx, onDACHRoster, teamID, playerID)
}

func checkOnRoster(ctx context.Context, q querier, on string, teamID, playerID int64) error {
	var member bool
	if err := q.QueryRowContext(ctx, "SELECT "+on, teamID, playerID).Scan(&member); err != nil {
		return err
	}
	if !member {
		return ErrNoRoster
	}
	return nil
}

func setPlayerPhotoConsent(ctx context.Context, tx *sql.Tx, playerID int64, consent bool, by *int64, now time.Time) error {
	p, err := playerAdmin(ctx, tx, playerID, 0)
	if err != nil {
		return err
	}
	if p.Erased {
		return ErrPlayerErased
	}
	var r sql.Result
	if consent {
		r, err = tx.ExecContext(ctx, `INSERT INTO player_photo_consents (player_id, consented_at, recorded_by)
			VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, playerID, stamp(now), by)
	} else {
		r, err = tx.ExecContext(ctx, "DELETE FROM player_photo_consents WHERE player_id = ?", playerID)
	}
	if err != nil {
		return err
	}
	if n, err := r.RowsAffected(); err != nil || n == 0 {
		return err
	}
	return auditPlayerEntry(ctx, tx, by, &playerID, consentAction("player.photo", consent), p.Name, nil)
}

// PlayerPhotoFor is the photo file of the player with this slug, relative to
// the data directory, if accountID (0: nobody logged in) may see it: everyone
// once it is public, else admins, the managers of the team that keeps it,
// the managers and deputies of a team with the player on its running
// dach2027 roster and the managers of a team the player plays for in a
// qualifier that isn't over (they upload its photos). ok is false
// if there is no such photo or the account may not see it.
func (s *Store) PlayerPhotoFor(ctx context.Context, slug string, accountID int64, admin bool) (path string, public, ok bool, err error) {
	var p sql.NullString
	var managed bool
	err = s.db.QueryRowContext(ctx, `
		SELECT pl.image_path, `+shownPhoto+` IS NOT NULL,
		       ?3 OR EXISTS (SELECT 1 FROM team_managers tm WHERE tm.account_id = ?2 AND (tm.team_id = `+photoTeam+`
		             OR tm.team_id IN `+dachTeams+`
		             OR tm.team_id IN (SELECT pa.team_id FROM t_roster tr JOIN participants pa ON pa.id = tr.participant_id
		                JOIN tournaments tn ON tn.id = pa.tournament_id WHERE tr.player_id = pl.id AND tn.status <> 'complete')))
		       OR EXISTS (SELECT 1 FROM team_deputies td JOIN seasons se ON se.id = td.season_id
		             WHERE se.is_current AND td.account_id = ?2 AND td.revoked_at IS NULL AND td.team_id IN `+dachTeams+`)
		FROM players pl WHERE pl.slug = ?1`, slug, accountID, admin).Scan(&p, &public, &managed)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !p.Valid {
		return "", false, false, nil
	}
	if err != nil {
		return "", false, false, err
	}
	return p.String, public, public || managed, nil
}

// StreamerPhotoFor is the stored photo of the streamer with this slug, if
// accountID (0: nobody logged in) may see it: everyone while the profile is
// public and the streamer agreed, else admins and the streamer.
func (s *Store) StreamerPhotoFor(ctx context.Context, slug string, accountID int64, admin bool) (path string, public, ok bool, err error) {
	var p *string
	var own bool
	err = s.db.QueryRowContext(ctx, `SELECT photo_path, public AND publish_consent_at IS NOT NULL, ?3 OR coalesce(account_id = ?2, 0)
		FROM streamers WHERE slug = ?1`, slug, accountID, admin).Scan(&p, &public, &own)
	if errors.Is(err, sql.ErrNoRows) || err == nil && p == nil {
		return "", false, false, nil
	}
	if err != nil {
		return "", false, false, err
	}
	return *p, public, public || own, nil
}
