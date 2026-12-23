package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// The admin's teams (Phase 2 step 3): a team's details and logo, and which
// seasons it plays in which division. Every change goes through Store.Write and
// is audited in the same transaction.

// TeamSettings is what an admin sets on a team. Optional texts are nil when empty.
type TeamSettings struct {
	Slug      string
	Name      string
	Short     *string
	Founded   *string
	Discord   *string
	LogoScale float64
	Active    bool
	SortOrder int
	TeamLinks
}

// TeamLinks are a team's own pages, public once the team agreed.
type TeamLinks struct {
	Homepage, Instagram, Twitch, YouTube, TwitterX *string
}

// TeamEntry is a team's place in one season.
type TeamEntry struct {
	Division    int
	IsQualifier bool
}

// TeamAdmin is a team as the admin page lists it, with its entry in the season
// asked for (nil if it doesn't play that season).
type TeamAdmin struct {
	ID int64
	TeamSettings
	// Relative to the data directory, e.g. "uploads/teams/<hash>.png".
	LogoPath *string
	// Imported from the original site; a later import run updates it until an
	// admin changes it.
	Imported bool
	// Seasons the team plays; one that plays none can be deleted.
	Seasons int
	Entry   *TeamEntry
	// In the season asked for: players on the roster and matches. An entry
	// without either can be removed.
	Players, Matches int
	Managers         int
	// Nil until one of the team's managers agreed to publish its data.
	Consent *Consent
}

var (
	ErrNoTeam        = errors.New("no such team")
	ErrTeamSlugTaken = errors.New("another team has this slug")
	ErrTeamNameTaken = errors.New("another team has this name")
	ErrTeamInUse     = errors.New("team plays in a season")
	ErrNoEntry       = errors.New("team doesn't play this season")
	ErrEntryInUse    = errors.New("team has players or matches in this season")
	ErrDivisionInUse = errors.New("team has matches in this season")
)

const teamAdminQuery = `
	SELECT t.id, t.slug, t.name, t.short, t.founded, t.discord, t.logo_scale, t.active, t.sort_order,
	       t.homepage, t.instagram, t.twitch, t.youtube, t.twitter_x, ` + teamConsentColumns + `,
	       t.logo_path, t.source_id IS NOT NULL,
	       (SELECT count(*) FROM season_teams WHERE team_id = t.id),
	       st.division, coalesce(st.is_qualifier, 0),
	       (SELECT count(*) FROM ` + seasonRosters + ` r WHERE r.season_id = st.season_id AND r.team_id = t.id),
	       (SELECT count(*) FROM matches m WHERE m.season_id = st.season_id AND t.id IN (m.team_a, m.team_b)),
	       (SELECT count(*) FROM team_managers WHERE team_id = t.id)
	FROM teams t
	LEFT JOIN season_teams st ON st.team_id = t.id AND st.season_id = ?`

func scanTeamAdmin(row interface{ Scan(...any) error }) (TeamAdmin, error) {
	var t TeamAdmin
	var division sql.NullInt64
	var qualifier bool
	var consent consentScan
	dest := append([]any{&t.ID, &t.Slug, &t.Name, &t.Short, &t.Founded, &t.Discord, &t.LogoScale, &t.Active, &t.SortOrder,
		&t.Homepage, &t.Instagram, &t.Twitch, &t.YouTube, &t.TwitterX}, consent.dest()...)
	err := row.Scan(append(dest, &t.LogoPath, &t.Imported, &t.Seasons, &division, &qualifier, &t.Players, &t.Matches, &t.Managers)...)
	t.Consent = consent.consent()
	if division.Valid {
		t.Entry = &TeamEntry{int(division.Int64), qualifier}
	}
	return t, err
}

// TeamsAdmin lists every team with its entry in the season (none if seasonID
// is 0): the season's teams by division, then the others, each by sort order
// and name.
func (s *Store) TeamsAdmin(ctx context.Context, seasonID int64) ([]TeamAdmin, error) {
	rows, err := s.db.QueryContext(ctx, teamAdminQuery+`
		ORDER BY st.division IS NULL, st.division, t.sort_order, lower(t.name)`, seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TeamAdmin{}
	for rows.Next() {
		t, err := scanTeamAdmin(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func teamAdmin(ctx context.Context, q querier, id, seasonID int64) (TeamAdmin, error) {
	t, err := scanTeamAdmin(q.QueryRowContext(ctx, teamAdminQuery+" WHERE t.id = ?", seasonID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNoTeam
	}
	return t, err
}

// TeamAdmin is one team with its entry in the season (none if seasonID is 0).
func (s *Store) TeamAdmin(ctx context.Context, id, seasonID int64) (TeamAdmin, error) {
	return teamAdmin(ctx, s.db, id, seasonID)
}

// TeamLogo is the logo file of the team with this slug, relative to the data
// directory; ok is false if the team or its logo doesn't exist.
func (s *Store) TeamLogo(ctx context.Context, slug string) (path string, ok bool, err error) {
	var p sql.NullString
	err = s.db.QueryRowContext(ctx, "SELECT logo_path FROM teams WHERE slug = ?", slug).Scan(&p)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return p.String, p.Valid, err
}

type TeamLogo struct {
	Path  string
	Scale float64
}

func (s *Store) TeamLogos(ctx context.Context) (map[string]TeamLogo, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT slug, logo_path, logo_scale FROM teams WHERE logo_path IS NOT NULL")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]TeamLogo{}
	for rows.Next() {
		var slug string
		var l TeamLogo
		if err := rows.Scan(&slug, &l.Path, &l.Scale); err != nil {
			return nil, err
		}
		out[slug] = l
	}
	return out, rows.Err()
}

func teamTaken(ctx context.Context, tx *sql.Tx, t TeamSettings, except int64) error {
	var slug, name bool
	err := tx.QueryRowContext(ctx, `SELECT
		EXISTS (SELECT 1 FROM teams WHERE slug = ?1 AND id <> ?3),
		EXISTS (SELECT 1 FROM teams WHERE lower(trim(name)) = lower(trim(?2)) AND id <> ?3)`,
		t.Slug, t.Name, except).Scan(&slug, &name)
	switch {
	case err != nil:
		return err
	case slug:
		return ErrTeamSlugTaken
	case name:
		return ErrTeamNameTaken
	}
	return nil
}

func text(p *string) string {
	if p == nil {
		return "–"
	}
	return *p
}

func auditTeam(t TeamSettings) map[string]any {
	return map[string]any{
		"slug": t.Slug, "name": t.Name, "short": text(t.Short), "founded": text(t.Founded), "discord": text(t.Discord),
		"logoScale": t.LogoScale, "active": t.Active, "sortOrder": t.SortOrder,
		"homepage": text(t.Homepage), "instagram": text(t.Instagram), "twitch": text(t.Twitch), "youtube": text(t.YouTube),
		"twitterX": text(t.TwitterX),
	}
}

// CreateTeam adds a team; it plays no season yet.
func (s *Store) CreateTeam(ctx context.Context, t TeamSettings, by *int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		if err := teamTaken(ctx, tx, t, 0); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO teams (slug, name, short, founded, discord, logo_scale, active, sort_order,
			homepage, instagram, twitch, youtube, twitter_x)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, t.Slug, t.Name, t.Short, t.Founded, t.Discord, t.LogoScale, t.Active, t.SortOrder,
			t.Homepage, t.Instagram, t.Twitch, t.YouTube, t.TwitterX)
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		return audit(ctx, tx, by, "team.create", t.Name, auditTeam(t))
	})
	return id, err
}

// UpdateTeam replaces a team's details. The audit entry keeps only what changed.
func (s *Store) UpdateTeam(ctx context.Context, id int64, t TeamSettings, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		old, err := teamAdmin(ctx, tx, id, 0)
		if err != nil {
			return err
		}
		if err := teamTaken(ctx, tx, t, id); err != nil {
			return err
		}
		diff := changed(auditTeam(old.TeamSettings), auditTeam(t))
		if len(diff["to"].(map[string]any)) == 0 {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE teams SET slug = ?, name = ?, short = ?, founded = ?, discord = ?,
			logo_scale = ?, active = ?, sort_order = ?, homepage = ?, instagram = ?, twitch = ?, youtube = ?, twitter_x = ?,
			edited_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now') WHERE id = ?`,
			t.Slug, t.Name, t.Short, t.Founded, t.Discord, t.LogoScale, t.Active, t.SortOrder,
			t.Homepage, t.Instagram, t.Twitch, t.YouTube, t.TwitterX, id); err != nil {
			return err
		}
		return audit(ctx, tx, by, "team.update", t.Name, diff)
	})
}

// DeleteTeam removes a team that plays no season. Its logo file, once unused,
// is left to the file sweep (internal/jobs).
func (s *Store) DeleteTeam(ctx context.Context, id int64, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		t, err := teamAdmin(ctx, tx, id, 0)
		if err != nil {
			return err
		}
		if t.Seasons > 0 {
			return ErrTeamInUse
		}
		if in, err := inTransition(ctx, tx, id); err != nil {
			return err
		} else if in {
			return ErrTeamInTransition
		}
		// Decks belong to matches, which need a season entry, so none are left.
		if _, err := tx.ExecContext(ctx, "DELETE FROM teams WHERE id = ?", id); err != nil {
			return err
		}
		return audit(ctx, tx, by, "team.delete", t.Name, nil)
	})
}

// SetTeamLogo sets (path non-nil) or removes a team's logo file. The old file,
// once unused, is left to the file sweep (internal/jobs).
func (s *Store) SetTeamLogo(ctx context.Context, id int64, path *string, by *int64) error {
	return s.setTeamLogo(ctx, id, path, by, "team")
}

func (s *Store) SetManagedTeamLogo(ctx context.Context, id int64, path *string, by *int64) error {
	return s.setTeamLogo(ctx, id, path, by, "manager")
}

func (s *Store) setTeamLogo(ctx context.Context, id int64, path *string, by *int64, area string) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		t, err := teamAdmin(ctx, tx, id, 0)
		if err != nil {
			return err
		}
		old := t.LogoPath
		if (old == nil && path == nil) || (old != nil && path != nil && *old == *path) {
			return nil
		}
		if _, err := tx.ExecContext(ctx, "UPDATE teams SET logo_path = ?, edited_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now') WHERE id = ?", path, id); err != nil {
			return err
		}
		action := area + ".logo"
		if path == nil {
			action = area + ".logo_delete"
		}
		return audit(ctx, tx, by, action, t.Name, nil)
	})
}

func entryTarget(team, season string) string { return team + ", " + season }

func auditEntry(e TeamEntry) map[string]any {
	return map[string]any{"division": e.Division, "qualifier": e.IsQualifier}
}

// SetTeamEntry enters a team in a season or changes its division there. A team
// that has matches in the season keeps its division and whether it's a
// qualifier: its results count in that table.
func (s *Store) SetTeamEntry(ctx context.Context, id, seasonID int64, e TeamEntry, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		season, err := seasonName(ctx, tx, seasonID)
		if err != nil {
			return err
		}
		if err := lockedByTransition(ctx, tx, seasonID); err != nil {
			return err
		}
		t, err := teamAdmin(ctx, tx, id, seasonID)
		if err != nil {
			return err
		}
		target := entryTarget(t.Name, season)
		if t.Entry == nil {
			if _, err := tx.ExecContext(ctx, `INSERT INTO season_teams (season_id, team_id, division, is_qualifier, edited_at)
				VALUES (?, ?, ?, ?, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))`,
				seasonID, id, e.Division, e.IsQualifier); err != nil {
				return err
			}
			if err := checkEntryManagers(ctx, tx, seasonID, id, t.Name, time.Now()); err != nil {
				return err
			}
			return audit(ctx, tx, by, "team.entry.create", target, auditEntry(e))
		}
		if *t.Entry == e {
			return nil
		}
		if t.Matches > 0 {
			return ErrDivisionInUse
		}
		if _, err := tx.ExecContext(ctx, `UPDATE season_teams SET division = ?, is_qualifier = ?, edited_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
			WHERE season_id = ? AND team_id = ?`,
			e.Division, e.IsQualifier, seasonID, id); err != nil {
			return err
		}
		return audit(ctx, tx, by, "team.entry.update", target, changed(auditEntry(*t.Entry), auditEntry(e)))
	})
}

// RemoveTeamEntry takes a team out of a season it has no players or matches in.
// The importer then leaves it out too (removed_season_teams).
func (s *Store) RemoveTeamEntry(ctx context.Context, id, seasonID int64, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		season, err := seasonName(ctx, tx, seasonID)
		if err != nil {
			return err
		}
		if err := lockedByTransition(ctx, tx, seasonID); err != nil {
			return err
		}
		t, err := teamAdmin(ctx, tx, id, seasonID)
		if err != nil {
			return err
		}
		switch {
		case t.Entry == nil:
			return ErrNoEntry
		case t.Players > 0 || t.Matches > 0:
			return ErrEntryInUse
		}
		sanctioned, err := teamHasSanctions(ctx, tx, seasonID, id)
		if err != nil {
			return err
		}
		if sanctioned {
			return ErrEntryInUse
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO removed_season_teams (season_id, team_source_id, removed_at, roster_edited_at)
			SELECT st.season_id, t.source_id, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), st.roster_edited_at
			FROM season_teams st JOIN teams t ON t.id = st.team_id
			WHERE st.season_id = ? AND st.team_id = ? AND t.source_id IS NOT NULL`, seasonID, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM season_teams WHERE season_id = ? AND team_id = ?", seasonID, id); err != nil {
			return err
		}
		return audit(ctx, tx, by, "team.entry.delete", entryTarget(t.Name, season), auditEntry(*t.Entry))
	})
}
