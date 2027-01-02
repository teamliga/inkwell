package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// AdminEdits is what admins changed in imported rows, which an import run keeps.
type AdminEdits struct {
	Teams []EditedTeam
	// By source_id, with the erased ones (see ErasedSourceID).
	Players map[string]string
	// Seasons whose settings, or a team's entry in which, an admin changed.
	Settings, Entries map[int64]bool
	// By season: the source_ids of the teams an admin took out of it.
	Removed map[int64][]string
	// By season: the teams whose roster an admin changed, and the slugs of the
	// players on those rosters.
	RosterTeams   map[int64][]EditedTeam
	RosterPlayers map[int64]map[string]bool
	// By season: the matches an admin changed, by source_id
	// (empty for one an admin created), with the divisions of their teams and
	// the slugs of the players who played in them.
	Matches        map[int64][]string
	MatchDivisions map[int64]map[int]bool
	MatchPlayers   map[int64]map[string]bool
}

type EditedTeam struct{ SourceID, Slug, Name string }

func (s *Store) AdminEdits(ctx context.Context) (AdminEdits, error) {
	e := AdminEdits{Players: map[string]string{}, Settings: map[int64]bool{}, Entries: map[int64]bool{}, Removed: map[int64][]string{},
		RosterTeams: map[int64][]EditedTeam{}, RosterPlayers: map[int64]map[string]bool{},
		Matches: map[int64][]string{}, MatchDivisions: map[int64]map[int]bool{}, MatchPlayers: map[int64]map[string]bool{}}
	each := func(query string, dest []any, fn func()) error {
		rows, err := s.db.QueryContext(ctx, query)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := rows.Scan(dest...); err != nil {
				return err
			}
			fn()
		}
		return rows.Err()
	}
	var season int64
	var source sql.NullString
	var slug, name string
	var entry, roster bool
	err := each("SELECT source_id, slug, name FROM teams WHERE edited_at IS NOT NULL", []any{&source, &slug, &name}, func() {
		e.Teams = append(e.Teams, EditedTeam{source.String, slug, name})
	})
	if err == nil {
		err = each("SELECT source_id, slug FROM players WHERE (edited_at IS NOT NULL OR erased_at IS NOT NULL) AND source_id IS NOT NULL",
			[]any{&source, &slug}, func() { e.Players[source.String] = slug })
	}
	if err == nil {
		err = each("SELECT id FROM seasons WHERE edited_at IS NOT NULL", []any{&season}, func() { e.Settings[season] = true })
	}
	if err == nil {
		err = each("SELECT season_id, team_source_id FROM removed_season_teams", []any{&season, &source}, func() {
			e.Removed[season] = append(e.Removed[season], source.String)
		})
	}
	if err == nil {
		err = each(`SELECT st.season_id, st.edited_at IS NOT NULL, st.roster_edited_at IS NOT NULL, t.source_id, t.slug, t.name
			FROM season_teams st JOIN teams t ON t.id = st.team_id
			WHERE st.edited_at IS NOT NULL OR st.roster_edited_at IS NOT NULL`,
			[]any{&season, &entry, &roster, &source, &slug, &name}, func() {
				if entry {
					e.Entries[season] = true
				}
				if roster {
					e.RosterTeams[season] = append(e.RosterTeams[season], EditedTeam{source.String, slug, name})
				}
			})
	}
	if err == nil {
		err = each(`SELECT r.season_id, p.slug FROM rosters r JOIN players p ON p.id = r.player_id
			JOIN season_teams st ON st.season_id = r.season_id AND st.team_id = r.team_id
			WHERE st.roster_edited_at IS NOT NULL`, []any{&season, &slug}, func() {
			if e.RosterPlayers[season] == nil {
				e.RosterPlayers[season] = map[string]bool{}
			}
			e.RosterPlayers[season][slug] = true
		})
	}
	if err == nil {
		err = each("SELECT season_id, coalesce(source_id, '') FROM matches WHERE edited_at IS NOT NULL ORDER BY id",
			[]any{&season, &source}, func() { e.Matches[season] = append(e.Matches[season], source.String) })
	}
	var division int
	if err == nil {
		err = each(`SELECT m.season_id, st.division FROM matches m
			JOIN season_teams st ON st.season_id = m.season_id AND st.team_id IN (m.team_a, m.team_b)
			WHERE m.edited_at IS NOT NULL`, []any{&season, &division}, func() {
			if e.MatchDivisions[season] == nil {
				e.MatchDivisions[season] = map[int]bool{}
			}
			e.MatchDivisions[season][division] = true
		})
	}
	if err == nil {
		err = each(`SELECT m.season_id, p.slug FROM matches m JOIN pairings pr ON pr.match_id = m.id
			JOIN players p ON p.id IN (pr.player_a, pr.player_b)
			WHERE m.edited_at IS NOT NULL`, []any{&season, &slug}, func() {
			if e.MatchPlayers[season] == nil {
				e.MatchPlayers[season] = map[string]bool{}
			}
			e.MatchPlayers[season][slug] = true
		})
	}
	return e, err
}

// AdoptableTeam is the team row an import writes a team it doesn't find by
// source_id to: the one with its slug, else one an admin edited, by the
// source_id its name gives or by its name. sql.ErrNoRows if there is none.
func AdoptableTeam(ctx context.Context, q Querier, slug, name string) (id int64, sourceID sql.NullString, err error) {
	err = q.QueryRowContext(ctx, `SELECT id, source_id FROM (
			SELECT id, source_id, 0 AS rank FROM teams WHERE slug = ?1
			UNION ALL SELECT id, source_id, 1 FROM teams
			WHERE edited_at IS NOT NULL AND (source_id = 'team:name:' || ?2 OR name = ?2 AND source_id NOT LIKE 'team:name:%'))
		ORDER BY rank LIMIT 1`, slug, name).Scan(&id, &sourceID)
	return id, sourceID, err
}

// ImportedTeamSource is the source_id of the row an import wrote the team with
// sourceID, slug and name to: its own, or for a team the original only names
// (team:name:…), the imported row it was adopted into. ok is false if there is
// none.
func (s *Store) ImportedTeamSource(ctx context.Context, sourceID, slug, name string) (string, bool, error) {
	var exists bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM teams WHERE source_id = ?)", sourceID).Scan(&exists); err != nil || exists {
		return sourceID, exists, err
	}
	_, have, err := AdoptableTeam(ctx, s.db, slug, name)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", false, nil
	case err != nil:
		return "", false, err
	case !strings.HasPrefix(sourceID, "team:name:") || !have.Valid || !strings.HasPrefix(have.String, "team:") ||
		strings.HasPrefix(have.String, "team:name:"):
		return "", false, nil
	}
	return have.String, true, nil
}
