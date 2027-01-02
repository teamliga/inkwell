package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"inkwell/internal/league"
)

// The admin's players (Phase 2 step 3): a player's details and photo, and the team they play for in each season (rosters). Every change
// goes through Store.Write and is audited in the same transaction.

// PlayerSettings is what an admin sets on a player. Optional texts are nil when empty.
type PlayerSettings struct {
	Slug     string
	Name     string
	Nickname *string
	Discord  *string
}

// PlayerRoster is a player's place on a team in one season.
type PlayerRoster struct {
	TeamID int64
	Team   string
	Role   string
}

// PlayerAdmin is a player as the admin page lists them, with their roster
// entry in the season asked for (nil if they aren't on a roster then).
type PlayerAdmin struct {
	ID int64
	PlayerSettings
	// Relative to the data directory, e.g. "private/players/<hash>.jpg".
	ImagePath    *string
	PhotoConsent bool
	// Imported from the original site; a later import run updates the details
	// and the photo, each until an admin has changed it.
	Imported bool
	// Old slugs that lead to this player (player_aliases).
	Aliases []string
	Erased  bool
	// Rosters in any season, tables played and decks submitted. A player with
	// none of them can be deleted.
	Seasons, Games, Decks int
	Roster                *PlayerRoster
	// Tables played in the season asked for.
	SeasonGames int
	// Tables played and decks submitted in the season asked for. A roster entry
	// with any keeps its team.
	SeasonPlayed int
}

var (
	ErrNoPlayer        = errors.New("no such player")
	ErrPlayerErased    = errors.New("player was erased")
	ErrPlayerUnused    = errors.New("player has no results to keep; delete them instead")
	ErrPlayerSlugTaken = errors.New("another player has this slug")
	ErrPlayerInUse     = errors.New("player is on a roster or has played")
	// Both are ErrPlayerInUse too; erasing stays open for them.
	ErrPlayerRostered       = fmt.Errorf("%w: on a dach2027 roster or deputy history", ErrPlayerInUse)
	ErrPlayerAccountHistory = fmt.Errorf("%w: has account link or attestation history", ErrPlayerInUse)
	ErrNoRoster             = errors.New("player isn't on a roster this season")
	ErrRosterInUse          = errors.New("player has played for the team this season")
	ErrTeamNotEntered       = errors.New("team doesn't play this season")
	ErrDACHSeason           = errors.New("season keeps dach2027 rosters")
	ErrSeasonImported       = errors.New("season was imported; the importer owns its rosters")
)

const playerAdminQuery = `
	SELECT p.id, p.slug, p.name, p.nickname, p.discord, p.image_path, EXISTS (SELECT 1 FROM player_photo_consents pc WHERE pc.player_id = p.id), p.source_id IS NOT NULL, p.erased_at IS NOT NULL,
	       coalesce((SELECT group_concat(alias, ' ') FROM (SELECT alias FROM player_aliases WHERE slug = p.slug ORDER BY alias)), ''),
	       (SELECT count(*) FROM rosters WHERE player_id = p.id),
	       (SELECT count(*) FROM pairings WHERE p.id IN (player_a, player_b)),
	       (SELECT count(*) FROM deck_submissions WHERE player_id = p.id),
	       r.team_id, t.name, r.role,
	       (SELECT count(*) FROM pairings pa JOIN matches m ON m.id = pa.match_id
	        WHERE m.season_id = ?1 AND p.id IN (pa.player_a, pa.player_b)),
	       (SELECT count(*) FROM deck_submissions d JOIN matches m ON m.id = d.match_id
	        WHERE m.season_id = ?1 AND d.player_id = p.id)
	FROM players p
	LEFT JOIN rosters r ON r.player_id = p.id AND r.season_id = ?1
	LEFT JOIN teams t ON t.id = r.team_id`

func scanPlayerAdmin(row interface{ Scan(...any) error }) (PlayerAdmin, error) {
	var p PlayerAdmin
	var aliases string
	var teamID sql.NullInt64
	var team, role sql.NullString
	var seasonDecks int
	err := row.Scan(&p.ID, &p.Slug, &p.Name, &p.Nickname, &p.Discord, &p.ImagePath, &p.PhotoConsent, &p.Imported, &p.Erased,
		&aliases, &p.Seasons, &p.Games, &p.Decks, &teamID, &team, &role, &p.SeasonGames, &seasonDecks)
	p.SeasonPlayed = p.SeasonGames + seasonDecks
	p.Aliases = strings.Fields(aliases)
	if teamID.Valid {
		p.Roster = &PlayerRoster{teamID.Int64, team.String, role.String}
	}
	return p, err
}

// PlayersAdmin lists every player by name, with their roster entry in the
// season (none if seasonID is 0).
func (s *Store) PlayersAdmin(ctx context.Context, seasonID int64) ([]PlayerAdmin, error) {
	rows, err := s.db.QueryContext(ctx, playerAdminQuery+" ORDER BY lower(p.name), p.slug", seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PlayerAdmin{}
	for rows.Next() {
		p, err := scanPlayerAdmin(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func playerAdmin(ctx context.Context, q querier, id, seasonID int64) (PlayerAdmin, error) {
	p, err := scanPlayerAdmin(q.QueryRowContext(ctx, playerAdminQuery+" WHERE p.id = ?2", seasonID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNoPlayer
	}
	return p, err
}

// PlayerAdmin is one player with their roster entry in the season (none if
// seasonID is 0).
func (s *Store) PlayerAdmin(ctx context.Context, id, seasonID int64) (PlayerAdmin, error) {
	return playerAdmin(ctx, s.db, id, seasonID)
}

// PhotoInUse says whether any player still has this photo file; files are
// named by content, so two players can share one.
func (s *Store) PhotoInUse(ctx context.Context, path string) (bool, error) {
	var used bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM players WHERE image_path = ?)", path).Scan(&used)
	return used, err
}

// A slug is taken by another player, and also by an old slug (alias): the
// alias would then point at its own target.
func playerSlugTaken(ctx context.Context, tx *sql.Tx, slug string, except int64) error {
	var taken bool
	err := tx.QueryRowContext(ctx, `SELECT
		EXISTS (SELECT 1 FROM players WHERE slug = ?1 AND id <> ?2)
		OR EXISTS (SELECT 1 FROM player_aliases WHERE alias = ?1)`, slug, except).Scan(&taken)
	if err == nil && taken {
		return ErrPlayerSlugTaken
	}
	return err
}

func auditPlayer(p PlayerSettings) map[string]any {
	return map[string]any{"slug": p.Slug, "name": p.Name, "nickname": text(p.Nickname), "discord": text(p.Discord)}
}

// CreatePlayer adds a player; they are on no roster yet.
func (s *Store) CreatePlayer(ctx context.Context, p PlayerSettings, by *int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) (err error) {
		id, err = createPlayer(ctx, tx, p, by)
		return err
	})
	return id, err
}

func createPlayer(ctx context.Context, tx *sql.Tx, p PlayerSettings, by *int64) (int64, error) {
	if err := playerSlugTaken(ctx, tx, p.Slug, 0); err != nil {
		return 0, err
	}
	var id int64
	err := tx.QueryRowContext(ctx, "INSERT INTO players (slug, name, nickname, discord) VALUES (?, ?, ?, ?) RETURNING id",
		p.Slug, p.Name, p.Nickname, p.Discord).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, auditPlayerEntry(ctx, tx, by, &id, "player.create", p.Name, auditPlayer(p))
}

// UpdatePlayer replaces a player's details. Old slugs that led to the player
// follow a new slug; the slug being replaced itself doesn't become one.
func (s *Store) UpdatePlayer(ctx context.Context, id int64, p PlayerSettings, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error { return updatePlayer(ctx, tx, id, p, by) })
}

func updatePlayer(ctx context.Context, tx *sql.Tx, id int64, p PlayerSettings, by *int64) error {
	old, err := playerAdmin(ctx, tx, id, 0)
	if err != nil {
		return err
	}
	if old.Erased {
		return ErrPlayerErased
	}
	if err := playerSlugTaken(ctx, tx, p.Slug, id); err != nil {
		return err
	}
	diff := changed(auditPlayer(old.PlayerSettings), auditPlayer(p))
	if len(diff["to"].(map[string]any)) == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE players SET slug = ?, name = ?, nickname = ?, discord = ?,
		edited_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now') WHERE id = ?`,
		p.Slug, p.Name, p.Nickname, p.Discord, id); err != nil {
		return err
	}
	if p.Slug != old.Slug {
		if _, err := tx.ExecContext(ctx, "UPDATE player_aliases SET slug = ? WHERE slug = ?", p.Slug, old.Slug); err != nil {
			return err
		}
	}
	return auditPlayerEntry(ctx, tx, by, &id, "player.update", p.Name, diff)
}

// DeletePlayer removes a player who is on no roster and has neither played
// nor submitted a deck, with the old slugs that led to them. Their photo file,
// once unused, is left to the file sweep (internal/jobs).
func (s *Store) DeletePlayer(ctx context.Context, id int64, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error { return deletePlayer(ctx, tx, id, by) })
}

func deletePlayer(ctx context.Context, tx *sql.Tx, id int64, by *int64) error {
	p, err := playerAdmin(ctx, tx, id, 0)
	if err != nil {
		return err
	}
	if p.Seasons > 0 || p.Games > 0 || p.Decks > 0 {
		return ErrPlayerInUse
	}
	warned, err := hasWarnings(ctx, tx, id)
	if err != nil {
		return err
	}
	if warned {
		return ErrPlayerInUse
	}
	captured, err := hasCapturedTables(ctx, tx, id)
	if err != nil {
		return err
	}
	if captured {
		return ErrPlayerInUse
	}
	rostered, err := hasDACHRosterHistory(ctx, tx, id)
	if err != nil {
		return err
	}
	if rostered {
		return ErrPlayerRostered
	}
	linked, err := hasAccountHistory(ctx, tx, id)
	if err != nil {
		return err
	}
	if linked {
		return ErrPlayerAccountHistory
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM player_aliases WHERE slug = ?", p.Slug); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM players WHERE id = ?", id); err != nil {
		return err
	}
	return auditPlayerEntry(ctx, tx, by, &id, "player.delete", p.Name, nil)
}

// hasCapturedTables says whether a dach2027 duel result or a qualifier Bo3
// capture names the player, in any revision, superseded or reopened ones too.
func hasCapturedTables(ctx context.Context, tx *sql.Tx, id int64) (bool, error) {
	var captured bool
	err := tx.QueryRowContext(ctx, `SELECT
		EXISTS (SELECT 1 FROM dach_result_tables WHERE player_a = ?1)
		OR EXISTS (SELECT 1 FROM dach_result_tables WHERE player_b = ?1)
		OR EXISTS (SELECT 1 FROM qualifier_bo3_tables WHERE player_a = ?1)
		OR EXISTS (SELECT 1 FROM qualifier_bo3_tables WHERE player_b = ?1)`, id).Scan(&captured)
	return captured, err
}

// hasDACHRosterHistory says whether a dach2027 roster stint or deputy grant
// names the player, left or revoked ones too.
func hasDACHRosterHistory(ctx context.Context, tx *sql.Tx, id int64) (bool, error) {
	var found bool
	err := tx.QueryRowContext(ctx, `SELECT
		EXISTS (SELECT 1 FROM roster_memberships WHERE player_id = ?1)
		OR EXISTS (SELECT 1 FROM team_deputies WHERE player_id = ?1)`, id).Scan(&found)
	return found, err
}

// hasAccountHistory says whether an account was ever linked to the player or
// attested for them.
func hasAccountHistory(ctx context.Context, tx *sql.Tx, id int64) (bool, error) {
	var found bool
	err := tx.QueryRowContext(ctx, `SELECT
		EXISTS (SELECT 1 FROM player_accounts WHERE player_id = ?1)
		OR EXISTS (SELECT 1 FROM player_attestations WHERE player_id = ?1)`, id).Scan(&found)
	return found, err
}

// hasDACHTraces says whether anything DeletePlayer refuses beyond the legacy
// counts of playerAdmin names the player, so erasing is the way out.
func hasDACHTraces(ctx context.Context, tx *sql.Tx, id int64) (bool, error) {
	for _, has := range []func(context.Context, *sql.Tx, int64) (bool, error){hasDACHRosterHistory, hasCapturedTables, hasAccountHistory} {
		if found, err := has(ctx, tx, id); err != nil || found {
			return found, err
		}
	}
	return false, nil
}

// ErasedName is the name an erased player's results show.
const ErasedName = "Gelöschte Person"

// ErasePlayer anonymises a player who has results, at their request: name
// and slug become placeholders, the source id a hash, and their nickname,
// Discord name, photo, old slugs, decks' names, account links
// (revokeErasedPlayerLinks) and the mentions of them in the activity log and in
// draft rooms' warnings go. Rosters, tables and decks stay, as they are the
// teams' results. Log entries without a player keep the name. It returns the
// photo file, which the caller removes at once if no other player uses it.
func (s *Store) ErasePlayer(ctx context.Context, id int64, by *int64) (photo *string, err error) {
	err = s.Write(ctx, func(tx *sql.Tx) error {
		p, err := playerAdmin(ctx, tx, id, 0)
		if err != nil {
			return err
		}
		if p.Erased {
			return ErrPlayerErased
		}
		warned, err := hasWarnings(ctx, tx, id)
		if err != nil {
			return err
		}
		dach, err := hasDACHTraces(ctx, tx, id)
		if err != nil {
			return err
		}
		if p.Seasons == 0 && p.Games == 0 && p.Decks == 0 && !warned && !dach {
			return ErrPlayerUnused
		}
		slug := fmt.Sprintf("geloescht-%d", id)
		var erasedSource *string
		if err := tx.QueryRowContext(ctx, "SELECT source_id FROM players WHERE id = ?", id).Scan(&erasedSource); err != nil {
			return err
		}
		if erasedSource != nil {
			*erasedSource = ErasedSourceID(*erasedSource)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE players SET slug = ?, name = ?, nickname = NULL, discord = NULL, role = NULL,
			source_id = ?, image_path = NULL, image_set_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now'),
			erased_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now') WHERE id = ?`, slug, ErasedName, erasedSource, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM player_aliases WHERE slug = ?", p.Slug); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM player_photo_consents WHERE player_id = ?", id); err != nil {
			return err
		}
		// Entries name the player as they were called then; roster entries as
		// "name, season", which keeps the season.
		if _, err := tx.ExecContext(ctx, `UPDATE audit_log SET detail = NULL, target = ?2 || iif(action LIKE 'roster.%',
				coalesce((SELECT ', ' || s.name FROM seasons s WHERE substr(audit_log.target, -length(s.name) - 2) = ', ' || s.name
					ORDER BY length(s.name) DESC LIMIT 1), ''), '')
			WHERE player_id = ?1`, id, ErasedName); err != nil {
			return err
		}
		if err := scrubWarnings(ctx, tx, id); err != nil {
			return err
		}
		for _, table := range []string{"deck_submissions", "t_decks"} {
			if _, err := tx.ExecContext(ctx, "UPDATE "+table+" SET name = NULL WHERE player_id = ?", id); err != nil {
				return err
			}
		}
		links, grants, err := revokeErasedPlayerLinks(ctx, tx, id, by)
		if err != nil {
			return err
		}
		var detail map[string]any
		if links > 0 || grants > 0 {
			detail = map[string]any{"account_links_revoked": links, "deputy_grants_revoked": grants}
		}
		photo = p.ImagePath
		return auditPlayerEntry(ctx, tx, by, &id, "player.erase", ErasedName, detail)
	})
	return photo, err
}

// SetPlayerPhoto sets (path non-nil) or removes a player's photo and returns
// the one they had; the caller removes a removed photo's file at once if no
// other player uses it. The importer leaves the photo alone from now on.
func (s *Store) SetPlayerPhoto(ctx context.Context, id int64, path *string, by *int64) (old *string, err error) {
	err = s.Write(ctx, func(tx *sql.Tx) (err error) {
		old, err = setPlayerPhoto(ctx, tx, id, path, by)
		return err
	})
	return old, err
}

func setPlayerPhoto(ctx context.Context, tx *sql.Tx, id int64, path *string, by *int64) (*string, error) {
	p, err := playerAdmin(ctx, tx, id, 0)
	if err != nil {
		return nil, err
	}
	if p.Erased && path != nil {
		return nil, ErrPlayerErased
	}
	old := p.ImagePath
	if (old == nil && path == nil) || (old != nil && path != nil && *old == *path) {
		return old, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE players SET image_path = ?,
		image_set_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now') WHERE id = ?`, path, id); err != nil {
		return nil, err
	}
	action := "player.photo"
	if path == nil {
		action = "player.photo_delete"
	}
	return old, auditPlayerEntry(ctx, tx, by, &id, action, p.Name, nil)
}

// PlayerPhoto is the photo file of a player, relative to the data directory;
// ok is false if the player or their photo doesn't exist.
func (s *Store) PlayerPhoto(ctx context.Context, id int64) (path string, ok bool, err error) {
	var p sql.NullString
	err = s.db.QueryRowContext(ctx, "SELECT image_path FROM players WHERE id = ?", id).Scan(&p)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return p.String, p.Valid, err
}

// ErasedSourceID replaces an erased player's source id, which holds their
// name: the importer still recognises them by it.
func ErasedSourceID(sourceID string) string { return "erased:" + erasedHash(sourceID) }

// ErasedPlayers recognises the erased players by their source id in data from
// outside.
type ErasedPlayers map[string]bool

func (e ErasedPlayers) Has(sourceID string) bool { return e[ErasedSourceID(sourceID)] }

func (s *Store) ErasedPlayers(ctx context.Context) (ErasedPlayers, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT source_id FROM players WHERE erased_at IS NOT NULL AND source_id IS NOT NULL")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := ErasedPlayers{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// markRoster records that an admin changed the teams' rosters in the season,
// which the importer then keeps.
func markRoster(ctx context.Context, tx *sql.Tx, seasonID int64, teamIDs ...int64) error {
	for _, team := range teamIDs {
		if _, err := tx.ExecContext(ctx, "UPDATE season_teams SET roster_edited_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now') WHERE season_id = ? AND team_id = ?",
			seasonID, team); err != nil {
			return err
		}
	}
	return nil
}

func auditRoster(team, role string) map[string]any { return map[string]any{"team": team, "role": role} }

// SetRoster puts a player on a team's roster in a season, or changes their
// team or role there. Once they have played or submitted a deck in the season,
// they keep their team: those results are the team's.
func (s *Store) SetRoster(ctx context.Context, playerID, seasonID, teamID int64, role string, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error { return setRoster(ctx, tx, playerID, seasonID, teamID, role, by) })
}

// legacyRosters refuses a season whose rosters are memberships (dach_roster.go).
func legacyRosters(ctx context.Context, tx *sql.Tx, seasonID int64) error {
	format, err := seasonCompetitionFormat(ctx, tx, seasonID)
	if err == nil && format == league.FormatDACH2027 {
		return ErrDACHSeason
	}
	return err
}

func setRoster(ctx context.Context, tx *sql.Tx, playerID, seasonID, teamID int64, role string, by *int64) error {
	if err := legacyRosters(ctx, tx, seasonID); err != nil {
		return err
	}
	season, err := seasonName(ctx, tx, seasonID)
	if err != nil {
		return err
	}
	p, err := playerAdmin(ctx, tx, playerID, seasonID)
	if err != nil {
		return err
	}
	var team string
	err = tx.QueryRowContext(ctx, `SELECT t.name FROM season_teams st JOIN teams t ON t.id = st.team_id
		WHERE st.season_id = ? AND st.team_id = ?`, seasonID, teamID).Scan(&team)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrTeamNotEntered
	}
	if err != nil {
		return err
	}
	target := entryTarget(p.Name, season)
	if p.Roster == nil {
		if _, err := tx.ExecContext(ctx, "INSERT INTO rosters (season_id, player_id, team_id, role) VALUES (?, ?, ?, ?)",
			seasonID, playerID, teamID, role); err != nil {
			return err
		}
		if err := markRoster(ctx, tx, seasonID, teamID); err != nil {
			return err
		}
		return auditPlayerEntry(ctx, tx, by, &playerID, "roster.create", target, auditRoster(team, role))
	}
	if p.Roster.TeamID == teamID && p.Roster.Role == role {
		return nil
	}
	if p.Roster.TeamID != teamID && p.SeasonPlayed > 0 {
		return ErrRosterInUse
	}
	if _, err := tx.ExecContext(ctx, "UPDATE rosters SET team_id = ?, role = ? WHERE season_id = ? AND player_id = ?",
		teamID, role, seasonID, playerID); err != nil {
		return err
	}
	if err := markRoster(ctx, tx, seasonID, p.Roster.TeamID, teamID); err != nil {
		return err
	}
	return auditPlayerEntry(ctx, tx, by, &playerID, "roster.update", target, changed(auditRoster(p.Roster.Team, p.Roster.Role), auditRoster(team, role)))
}

// RemoveRoster takes a player off their team's roster in a season they
// haven't played or submitted a deck in.
func (s *Store) RemoveRoster(ctx context.Context, playerID, seasonID int64, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error { return removeRoster(ctx, tx, playerID, seasonID, by) })
}

func removeRoster(ctx context.Context, tx *sql.Tx, playerID, seasonID int64, by *int64) error {
	season, err := seasonName(ctx, tx, seasonID)
	if err != nil {
		return err
	}
	p, err := playerAdmin(ctx, tx, playerID, seasonID)
	if err != nil {
		return err
	}
	switch {
	case p.Roster == nil:
		return ErrNoRoster
	case p.SeasonPlayed > 0:
		return ErrRosterInUse
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM rosters WHERE season_id = ? AND player_id = ?", seasonID, playerID); err != nil {
		return err
	}
	if err := markRoster(ctx, tx, seasonID, p.Roster.TeamID); err != nil {
		return err
	}
	return auditPlayerEntry(ctx, tx, by, &playerID, "roster.delete", entryTarget(p.Name, season), auditRoster(p.Roster.Team, p.Roster.Role))
}

// RosterCopy is what CopyRosters did: players put on a roster, and players
// left out because they already play for another team in the season.
type RosterCopy struct {
	Copied, Skipped int
}

// CopyRosters fills a season's rosters from earlier seasons. Each team entered
// in the season (only teamID, unless it is 0) gets the players and roles of its
// roster in the latest earlier season that had one. Players already on a
// roster in the season stay where they are.
func (s *Store) CopyRosters(ctx context.Context, seasonID, teamID int64, by *int64) (RosterCopy, error) {
	var out RosterCopy
	err := s.Write(ctx, func(tx *sql.Tx) error {
		out = RosterCopy{}
		if err := legacyRosters(ctx, tx, seasonID); err != nil {
			return err
		}
		season, err := seasonName(ctx, tx, seasonID)
		if err != nil {
			return err
		}
		var imported bool
		if err := tx.QueryRowContext(ctx, "SELECT source_id IS NOT NULL FROM seasons WHERE id = ?", seasonID).Scan(&imported); err != nil {
			return err
		}
		if imported {
			return ErrSeasonImported
		}
		type entry struct {
			id   int64
			name string
		}
		rows, err := tx.QueryContext(ctx, `SELECT t.id, t.name FROM season_teams st JOIN teams t ON t.id = st.team_id
			WHERE st.season_id = ?1 AND (?2 = 0 OR t.id = ?2) ORDER BY st.division, t.sort_order, lower(t.name)`, seasonID, teamID)
		if err != nil {
			return err
		}
		var teams []entry
		for rows.Next() {
			var e entry
			if err := rows.Scan(&e.id, &e.name); err != nil {
				rows.Close()
				return err
			}
			teams = append(teams, e)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if teamID != 0 && len(teams) == 0 {
			return ErrTeamNotEntered
		}
		for _, tm := range teams {
			var fromID int64
			var from string
			err := tx.QueryRowContext(ctx, `SELECT s.id, s.name FROM seasons s, seasons cur
				WHERE cur.id = ?1 AND (coalesce(s.starts_on, ''), s.id) < (coalesce(cur.starts_on, ''), cur.id)
				  AND EXISTS (SELECT 1 FROM rosters WHERE season_id = s.id AND team_id = ?2)
				ORDER BY coalesce(s.starts_on, '') DESC, s.id DESC LIMIT 1`, seasonID, tm.id).Scan(&fromID, &from)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			// Who played elsewhere since the source season has left the team, so
			// they stay off it like those already on another roster now.
			const leftTeam = `(EXISTS (SELECT 1 FROM rosters now WHERE now.season_id = ?1 AND now.player_id = r.player_id AND now.team_id <> r.team_id)
				OR EXISTS (SELECT 1 FROM rosters b JOIN seasons bs ON bs.id = b.season_id, seasons src, seasons cur
					WHERE b.player_id = r.player_id AND src.id = ?2 AND cur.id = ?1
					  AND (coalesce(bs.starts_on, ''), bs.id) > (coalesce(src.starts_on, ''), src.id)
					  AND (coalesce(bs.starts_on, ''), bs.id) < (coalesce(cur.starts_on, ''), cur.id)))`
			var skipped int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM rosters r
				WHERE r.season_id = ?2 AND r.team_id = ?3
				  AND NOT EXISTS (SELECT 1 FROM rosters now WHERE now.season_id = ?1 AND now.player_id = r.player_id AND now.team_id = r.team_id)
				  AND `+leftTeam, seasonID, fromID, tm.id).Scan(&skipped); err != nil {
				return err
			}
			// A team keeps the captain an admin already set; the old one comes back as a player.
			res, err := tx.ExecContext(ctx, `INSERT INTO rosters (season_id, player_id, team_id, role)
				SELECT ?1, r.player_id, r.team_id,
				       CASE WHEN r.role = 'captain' AND EXISTS (SELECT 1 FROM rosters c
				            WHERE c.season_id = ?1 AND c.team_id = r.team_id AND c.role = 'captain') THEN 'player' ELSE r.role END
				FROM rosters r
				WHERE r.season_id = ?2 AND r.team_id = ?3
				  AND NOT EXISTS (SELECT 1 FROM rosters now WHERE now.season_id = ?1 AND now.player_id = r.player_id)
				  AND NOT `+leftTeam, seasonID, fromID, tm.id)
			if err != nil {
				return err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return err
			}
			out.Copied += int(n)
			out.Skipped += skipped
			if n > 0 {
				if err := markRoster(ctx, tx, seasonID, tm.id); err != nil {
					return err
				}
			}
			if n > 0 || skipped > 0 {
				detail := map[string]any{"from": from, "players": n}
				if skipped > 0 {
					detail["skipped"] = skipped
				}
				if err := audit(ctx, tx, by, "roster.copy", entryTarget(tm.name, season), detail); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return out, err
}
