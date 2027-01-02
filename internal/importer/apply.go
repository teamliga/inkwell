package importer

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"inkwell/internal/store"
)

var ErrDemoDatabase = errors.New("the database holds the demo seed (meta.demo_seed); import into a database without it")

var errNoChange = errors.New("import changes nothing")

// Apply writes plan into st in one transaction and reports what changed. Rows
// are found again by source_id; an imported match's pairings and games, an
// imported season's rosters and an imported tournament's participants and
// pairings are replaced; a player imported under a slug that is now an alias is
// merged into the canonical player (mergeAliases). Nothing else is deleted. A
// team an admin took out of a season stays out, unless the source has matches
// for it there. Rows an admin has changed (edited_at), and a team's roster in a
// season an admin has changed (season_teams.roster_edited_at), are kept as
// they are and reported as kept; results still refer to them. An edited match
// keeps its id, tables, games, decks and stream, and a match the source numbers with
// the id of one an admin edited or created gets another. An edited
// player's photo still follows players.image_set_at (keepPhoto). Files are saved
// through sink first (nil: no files), and with dry set the sink writes none. A
// plan that changes nothing leaves data_version as it was.
func Apply(ctx context.Context, st *store.Store, plan *Plan, sink FileSink, dry bool) (*Diff, error) {
	if err := checkUnique(plan); err != nil {
		return nil, err
	}
	demo, err := st.HasDemoSeed(ctx)
	if err != nil {
		return nil, err
	}
	if demo {
		return nil, ErrDemoDatabase
	}
	diff := &Diff{Warnings: slices.Clone(plan.Warnings)}
	erased, err := st.ErasedPlayers(ctx)
	if err != nil {
		return nil, err
	}
	streamers, err := st.ErasedStreamers(ctx)
	if err != nil {
		return nil, err
	}
	plan = withoutStreamers(plan, streamers, diff)
	paths, err := saveFiles(ctx, plan, sink, dry, diff, erased)
	if err != nil {
		return nil, err
	}
	err = st.Write(ctx, func(tx *sql.Tx) error {
		w := &writer{ctx: ctx, tx: tx, plan: plan, paths: paths, diff: diff,
			teams: map[string]int64{}, players: map[string]int64{}, matchdays: map[string]int64{}, matches: map[string]int64{},
			streamers: map[string]int64{}, editedMatches: map[string]bool{}, teamKeys: map[string]string{}, erasedPlayers: map[string]string{},
			kept: map[string]map[string]string{}, removed: map[seasonTeam]bool{}, now: time.Now().UTC().Format(time.RFC3339)}
		demo, err := store.DemoSeeded(ctx, tx)
		if err != nil {
			return err
		}
		if demo {
			return ErrDemoDatabase
		}
		before, err := snapshotAll(ctx, tx)
		if err != nil {
			return err
		}
		for _, step := range []func() error{w.writeSeasons, w.writeTeams, w.writeSeasonTeams, w.writePlayers,
			w.writeRosters, w.writeMatchdays, w.writeMatches, w.writeDecks, w.writeTables, w.writeStreamers, w.writeStreams,
			w.writeTournaments, w.mergeAliases} {
			if err := step(); err != nil {
				return err
			}
		}
		after, err := snapshotAll(ctx, tx)
		if err != nil {
			return err
		}
		compare(diff, plan, w.teamKeys, w.erasedPlayers, w.kept, before, after)
		if diff.Empty() {
			return errNoChange
		}
		return nil
	})
	if err != nil && !errors.Is(err, errNoChange) {
		return nil, err
	}
	return diff, nil
}

// withoutStreamers is the plan without the streamers erased here: their
// profile, photo and streams, and their name and links on other rows. What is
// here of their streams stays as the erase left it.
func withoutStreamers(plan *Plan, erased store.ErasedStreamers, diff *Diff) *Plan {
	if len(erased) == 0 {
		return plan
	}
	has := func(s *string) bool { return s != nil && erased.Has(*s) }
	out, gone := *plan, map[string]bool{}
	out.Streamers, out.Streams, out.Files, out.Matches = nil, nil, nil, slices.Clone(plan.Matches)
	for _, s := range plan.Streamers {
		if erased.Has(s.SourceID) || erased.Has(s.Slug) || erased.Has(s.Name) {
			gone[s.SourceID] = true
			diff.Warnings = append(diff.Warnings, s.SourceID+" not imported: erased here")
			continue
		}
		out.Streamers = append(out.Streamers, s)
	}
	for _, s := range plan.Streams {
		if gone[s.StreamerSourceID] {
			continue
		}
		if has(s.CoStreamer) {
			s.CoStreamer = nil
		}
		if has(s.StreamURL) || has(s.VodURL) {
			s.StreamURL, s.VodURL = nil, nil
		}
		out.Streams = append(out.Streams, s)
	}
	for _, f := range plan.Files {
		if !gone[f.OwnerSourceID] {
			out.Files = append(out.Files, f)
		}
	}
	for i := range out.Matches {
		if has(out.Matches[i].StreamURL) {
			out.Matches[i].StreamURL = nil
		}
	}
	return &out
}

func checkUnique(plan *Plan) error {
	seen := map[string]bool{}
	var dup []string
	add := func(id string) {
		if seen[id] {
			dup = append(dup, id)
		}
		seen[id] = true
	}
	for _, r := range plan.Seasons {
		add(r.SourceID)
	}
	for _, r := range plan.Teams {
		add(r.SourceID)
	}
	for _, r := range plan.Players {
		add(r.SourceID)
	}
	for _, r := range plan.Matches {
		add(r.SourceID)
	}
	for _, r := range plan.Decks {
		add(r.SourceID)
	}
	for _, r := range plan.Streamers {
		add(r.SourceID)
	}
	for _, r := range plan.Streams {
		add(r.SourceID)
	}
	for _, r := range plan.Tournaments {
		add(r.SourceID)
	}
	if len(dup) > 0 {
		slices.Sort(dup)
		return fmt.Errorf("the plan has these source_ids more than once: %s", strings.Join(slices.Compact(dup), ", "))
	}
	return nil
}

type fileKey struct{ kind, owner string }

// saveFiles fetches the plan's files, except the photos of players erased on
// request: those must not come back, not even unused on disk.
func saveFiles(ctx context.Context, plan *Plan, sink FileSink, dry bool, diff *Diff, erased store.ErasedPlayers) (map[fileKey]string, error) {
	paths := map[fileKey]string{}
	if sink == nil {
		return paths, nil
	}
	seen := map[string]bool{}
	for _, f := range plan.Files {
		if f.Kind == FilePhoto && erased.Has(f.OwnerSourceID) {
			continue
		}
		saved, err := sink.Save(ctx, f, dry)
		var problem *FileProblem
		if errors.As(err, &problem) {
			diff.Warnings = append(diff.Warnings, fmt.Sprintf("%s %s %s: %s", f.OwnerSourceID, f.Kind, problem.URL, problem.Reason))
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s of %s: %w", f.Kind, f.OwnerSourceID, err)
		}
		paths[fileKey{f.Kind, f.OwnerSourceID}] = saved.Path
		if seen[saved.Path] {
			continue
		}
		seen[saved.Path] = true
		if saved.New {
			diff.Files.New = append(diff.Files.New, saved.Path)
		} else {
			diff.Files.Existing++
		}
	}
	slices.Sort(diff.Files.New)
	return paths, nil
}

type writer struct {
	ctx   context.Context
	tx    *sql.Tx
	plan  *Plan
	paths map[fileKey]string
	diff  *Diff

	teams, players, matchdays, matches, streamers map[string]int64
	editedMatches                                 map[string]bool
	nextFreeMatchID                               int64
	// A plan team's source_id → the one its row keeps (see adoptTeam).
	teamKeys map[string]string
	// The source_id of a plan player erased here → the one their row has now.
	erasedPlayers map[string]string
	// Table → the diff key of a row not written → why.
	kept map[string]map[string]string
	// The plan's teams an admin took out of a season.
	removed map[seasonTeam]bool
	now     string
}

const (
	keptByAdmin    = "admin edit"
	removedByAdmin = "taken out by an admin"
)

type seasonTeam struct{ season, team int64 }

func (w *writer) keep(table, key, reason string) {
	if w.kept[table] == nil {
		w.kept[table] = map[string]string{}
	}
	if have := w.kept[table][key]; have != "" {
		reason = have + "; " + reason
	}
	w.kept[table][key] = reason
}

// edited finds the row with sourceID (id 0 if there is none) and says whether
// an admin has changed it.
func (w *writer) edited(table, sourceID string) (id int64, edited bool, err error) {
	err = w.tx.QueryRowContext(w.ctx, "SELECT id, edited_at IS NOT NULL FROM "+table+" WHERE source_id = ?", sourceID).Scan(&id, &edited)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return id, edited, err
}

func (w *writer) teamKey(sourceID string) string {
	if k, ok := w.teamKeys[sourceID]; ok {
		return k
	}
	return sourceID
}

func (w *writer) exec(query string, args ...any) error {
	_, err := w.tx.ExecContext(w.ctx, query, args...)
	return err
}

// upsert writes the row with sourceID and returns its id. id is the row's
// fixed id, or 0 to let the database assign one.
func (w *writer) upsert(table, sourceID string, id int64, cols []string, vals []any) (int64, error) {
	var have int64
	err := w.tx.QueryRowContext(w.ctx, "SELECT id FROM "+table+" WHERE source_id = ?", sourceID).Scan(&have)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if id != 0 {
			var taken bool
			if err := w.tx.QueryRowContext(w.ctx, "SELECT EXISTS (SELECT 1 FROM "+table+" WHERE id = ?)", id).Scan(&taken); err != nil {
				return 0, err
			}
			if taken {
				return 0, fmt.Errorf("%s %s: id %d belongs to a row the import didn't write", table, sourceID, id)
			}
			cols = append([]string{"id"}, cols...)
			vals = append([]any{id}, vals...)
		}
		marks := strings.Repeat(", ?", len(cols))
		query := fmt.Sprintf("INSERT INTO %s (source_id, %s) VALUES (?%s) RETURNING id", table, strings.Join(cols, ", "), marks)
		if err := w.tx.QueryRowContext(w.ctx, query, append([]any{sourceID}, vals...)...).Scan(&have); err != nil {
			return 0, fmt.Errorf("%s %s: %w", table, sourceID, err)
		}
		return have, nil
	case err != nil:
		return 0, err
	}
	if id != 0 && have != id {
		return 0, fmt.Errorf("%s %s: is row %d here, but the source says %d", table, sourceID, have, id)
	}
	set := make([]string, len(cols))
	for i, c := range cols {
		set[i] = c + " = ?"
	}
	query := fmt.Sprintf("UPDATE %s SET %s WHERE id = ?", table, strings.Join(set, ", "))
	if err := w.exec(query, append(vals, have)...); err != nil {
		return 0, fmt.Errorf("%s %s: %w", table, sourceID, err)
	}
	return have, nil
}

func (w *writer) writeSeasons() error {
	edited := map[string]bool{}
	for _, s := range w.plan.Seasons {
		_, e, err := w.edited("seasons", s.SourceID)
		if err != nil {
			return err
		}
		edited[s.SourceID] = e
	}
	current, passedOver, err := w.currentSeason()
	if err != nil {
		return err
	}
	if err := w.exec("UPDATE seasons SET is_current = 0 WHERE is_current AND id <> ?", current); err != nil {
		return err
	}
	for _, s := range w.plan.Seasons {
		if why, ok := passedOver[s.SourceID]; ok && !edited[s.SourceID] {
			w.diff.Warnings = append(w.diff.Warnings, s.SourceID+" "+why)
		}
		if edited[s.SourceID] {
			w.keep("seasons", s.SourceID, keptByAdmin)
			if why, ok := passedOver[s.SourceID]; ok {
				w.keep("seasons", s.SourceID, why)
			}
			if s.ID == current {
				if err := w.exec("UPDATE seasons SET is_current = 1 WHERE id = ?", s.ID); err != nil {
					return err
				}
			}
			continue
		}
		_, err := w.upsert("seasons", s.SourceID, s.ID,
			[]string{"name", "starts_on", "is_current", "playoff_divisions", "direct_moves", "start_elo", "k_factor",
				"elo_includes_playoffs"},
			[]any{s.Name, s.StartsOn, s.ID == current, s.PlayoffDivisions, s.DirectMoves, s.StartElo, s.KFactor,
				s.EloIncludesPlayoffs})
		if err != nil {
			return err
		}
	}
	return nil
}

// currentSeason is the id of the season to be current after the import (0 for
// none): the plan's, edited or not, unless an admin chose the current season
// (made one current, created it or edited it). passedOver says why the plan's
// current season, by source_id, isn't made current.
func (w *writer) currentSeason() (id int64, passedOver map[string]string, err error) {
	var current int64
	var name string
	var adminChose bool
	err = w.tx.QueryRowContext(w.ctx, "SELECT id, name, source_id IS NULL OR edited_at IS NOT NULL FROM seasons WHERE is_current").
		Scan(&current, &name, &adminChose)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, nil, err
	}
	inPlan := false
	for _, s := range w.plan.Seasons {
		switch {
		case s.IsCurrent && adminChose && s.ID != current:
			return current, map[string]string{s.SourceID: "not made current: an admin chose " + name}, nil
		case s.IsCurrent && !adminChose:
			return s.ID, nil, nil
		}
		inPlan = inPlan || s.ID == current
	}
	if inPlan && !adminChose {
		return 0, nil, nil
	}
	return current, nil, nil
}

func (w *writer) writeTeams() error {
	for _, t := range w.plan.Teams {
		cols := []string{"slug", "name", "short", "logo_scale", "active", "sort_order"}
		vals := []any{t.Slug, t.Name, t.Short, t.LogoScale, t.Active, t.SortOrder}
		if t.HasLinks {
			cols = append(cols, "homepage", "instagram", "twitch", "youtube", "twitter_x")
			vals = append(vals, t.Homepage, t.Instagram, t.Twitch, t.YouTube, t.TwitterX)
		}
		if p, ok := w.paths[fileKey{FileLogo, t.SourceID}]; ok {
			cols, vals = append(cols, "logo_path"), append(vals, p)
		}
		key, err := w.adoptTeam(t)
		if err != nil {
			return err
		}
		id, edited, err := w.edited("teams", key)
		if err != nil {
			return err
		}
		if edited {
			w.teams[t.SourceID] = id
			w.keep("teams", key, keptByAdmin)
			continue
		}
		id, err = w.upsert("teams", key, 0, cols, vals)
		if err != nil {
			return err
		}
		w.teams[t.SourceID] = id
	}
	return nil
}

// adoptTeam returns the source_id to write t under. A team is "team:<id>" while
// /api/teams lists it and "team:name:<name>" otherwise, so it can switch between
// imports: its row is found by slug then. It takes "team:<id>" once known and
// keeps it when the team drops out of /api/teams. A team whose slug an admin
// changed is found by its name, or by the source_id its name gives.
func (w *writer) adoptTeam(t TeamRow) (string, error) {
	var exists bool
	if err := w.tx.QueryRowContext(w.ctx, "SELECT EXISTS (SELECT 1 FROM teams WHERE source_id = ?)", t.SourceID).Scan(&exists); err != nil || exists {
		return t.SourceID, err
	}
	id, have, err := store.AdoptableTeam(w.ctx, w.tx, t.Slug, t.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return t.SourceID, nil
	}
	if err != nil {
		return "", err
	}
	byName := func(s string) bool { return strings.HasPrefix(s, "team:name:") }
	switch {
	case !have.Valid || !strings.HasPrefix(have.String, "team:"):
		return t.SourceID, nil
	case byName(t.SourceID) && !byName(have.String):
		w.teamKeys[t.SourceID] = have.String
		return have.String, nil
	case byName(have.String) && !byName(t.SourceID):
		if err := w.exec("UPDATE teams SET source_id = ? WHERE id = ?", t.SourceID, id); err != nil {
			return "", err
		}
		// A removal already under the new source_id is from a team deleted since.
		if err := w.exec("DELETE FROM removed_season_teams WHERE team_source_id = ?", t.SourceID); err != nil {
			return "", err
		}
		if err := w.exec("UPDATE removed_season_teams SET team_source_id = ? WHERE team_source_id = ?", t.SourceID, have.String); err != nil {
			return "", err
		}
		w.diff.Warnings = append(w.diff.Warnings, fmt.Sprintf("%s is %s now", have.String, t.SourceID))
	}
	return t.SourceID, nil
}

func (w *writer) team(sourceID string) (int64, error) {
	id, ok := w.teams[sourceID]
	if !ok {
		return 0, fmt.Errorf("the plan refers to team %s, which it doesn't have", sourceID)
	}
	return id, nil
}

func (w *writer) player(sourceID string) (int64, error) {
	id, ok := w.players[sourceID]
	if !ok {
		return 0, fmt.Errorf("the plan refers to player %s, which it doesn't have", sourceID)
	}
	return id, nil
}

func (w *writer) optionalPlayer(sourceID *string) (*int64, error) {
	if sourceID == nil {
		return nil, nil
	}
	id, err := w.player(*sourceID)
	return &id, err
}

func (w *writer) writeSeasonTeams() error {
	kept := map[string]bool{}
	if err := eachRow(w.ctx, w.tx, "SELECT source_id FROM matches WHERE edited_at IS NOT NULL AND source_id IS NOT NULL",
		func(v []string) { kept[v[0]] = true }); err != nil {
		return err
	}
	plays := map[string]bool{}
	for _, m := range w.plan.Matches {
		if kept[m.SourceID] {
			continue
		}
		for _, t := range []string{m.TeamASourceID, m.TeamBSourceID} {
			plays[fmt.Sprintf("%d %s", m.SeasonID, w.teamKey(t))] = true
		}
	}
	for _, st := range w.plan.SeasonTeams {
		team, err := w.team(st.TeamSourceID)
		if err != nil {
			return err
		}
		key := fmt.Sprintf("%d %s", st.SeasonID, w.teamKey(st.TeamSourceID))
		var removed bool
		if err := w.tx.QueryRowContext(w.ctx, "SELECT EXISTS (SELECT 1 FROM removed_season_teams WHERE season_id = ? AND team_source_id = ?)",
			st.SeasonID, w.teamKey(st.TeamSourceID)).Scan(&removed); err != nil {
			return err
		}
		switch {
		case removed && plays[key]:
			w.diff.Warnings = append(w.diff.Warnings,
				fmt.Sprintf("%s: an admin took this team out of the season, but the source has matches for it: entered again", key))
			if err := w.exec("DELETE FROM removed_season_teams WHERE season_id = ? AND team_source_id = ?", st.SeasonID, w.teamKey(st.TeamSourceID)); err != nil {
				return err
			}
		case removed:
			w.removed[seasonTeam{st.SeasonID, team}] = true
			w.keep("season_teams", key, removedByAdmin)
			w.keep("rosters", key, removedByAdmin)
			continue
		}
		var edited bool
		err = w.tx.QueryRowContext(w.ctx, "SELECT edited_at IS NOT NULL FROM season_teams WHERE season_id = ? AND team_id = ?",
			st.SeasonID, team).Scan(&edited)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if edited {
			w.keep("season_teams", key, keptByAdmin)
			continue
		}
		err = w.exec(`INSERT INTO season_teams (season_id, team_id, division, is_qualifier) VALUES (?, ?, ?, ?)
			ON CONFLICT (season_id, team_id) DO UPDATE SET division = excluded.division, is_qualifier = excluded.is_qualifier`,
			st.SeasonID, team, st.Division, st.IsQualifier)
		if err != nil {
			return fmt.Errorf("season_teams %d %s: %w", st.SeasonID, st.TeamSourceID, err)
		}
	}
	return nil
}

func (w *writer) writePlayers() error {
	for _, p := range w.plan.Players {
		var erased int64
		key := store.ErasedSourceID(p.SourceID)
		err := w.tx.QueryRowContext(w.ctx, "SELECT id FROM players WHERE source_id = ?", key).Scan(&erased)
		switch {
		case err == nil:
			// Erased on request: the results stay theirs, the details stay gone.
			w.players[p.SourceID] = erased
			w.erasedPlayers[p.SourceID] = key
			w.keep("players", key, "erased")
			continue
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		id, edited, err := w.edited("players", p.SourceID)
		if err != nil {
			return err
		}
		var cols []string
		var vals []any
		if edited {
			w.keep("players", p.SourceID, keptByAdmin)
		} else {
			cols, vals = []string{"slug", "name", "nickname"}, []any{p.Slug, p.Name, p.Nickname}
		}
		if path, ok := w.paths[fileKey{FilePhoto, p.SourceID}]; ok {
			keep, err := w.keepPhoto(p.SourceID, path)
			if err != nil {
				return err
			}
			if !keep {
				cols, vals = append(cols, "image_path"), append(vals, path)
			}
		}
		if edited && len(cols) == 0 {
			w.players[p.SourceID] = id
			continue
		}
		id, err = w.upsert("players", p.SourceID, 0, cols, vals)
		if err != nil {
			return err
		}
		w.players[p.SourceID] = id
	}
	return nil
}

// keepPhoto says whether a player keeps the photo they have instead of the
// imported one at path: it is the same file, or an admin has uploaded or removed
// their photo (players.image_set_at), which the import doesn't undo.
func (w *writer) keepPhoto(sourceID, path string) (bool, error) {
	var have sql.NullString
	var setByAdmin bool
	err := w.tx.QueryRowContext(w.ctx, "SELECT image_path, image_set_at IS NOT NULL FROM players WHERE source_id = ?", sourceID).
		Scan(&have, &setByAdmin)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	case err != nil:
		return false, err
	}
	return setByAdmin || (have.Valid && have.String == path), nil
}

// writeRosters replaces the plan seasons' rosters, except those of teams whose
// roster an admin changed or that an admin took out of the season. A player an admin put on such a roster stays there.
func (w *writer) writeRosters() error {
	kept := map[seasonTeam]bool{}
	for _, s := range w.plan.Seasons {
		err := eachRow(w.ctx, w.tx, fmt.Sprintf(`SELECT st.team_id, coalesce(t.source_id, 'teams#' || t.id)
			FROM season_teams st JOIN teams t ON t.id = st.team_id
			WHERE st.season_id = %d AND st.roster_edited_at IS NOT NULL`, s.ID), func(v []string) {
			team, _ := strconv.ParseInt(v[0], 10, 64)
			kept[seasonTeam{s.ID, team}] = true
			w.keep("rosters", fmt.Sprintf("%d %s", s.ID, v[1]), keptByAdmin)
		})
		if err != nil {
			return err
		}
		if err := w.exec(`DELETE FROM rosters WHERE season_id = ?1 AND team_id NOT IN
			(SELECT team_id FROM season_teams WHERE season_id = ?1 AND roster_edited_at IS NOT NULL)`, s.ID); err != nil {
			return err
		}
	}
	for _, r := range w.plan.Rosters {
		player, err := w.player(r.PlayerSourceID)
		if err != nil {
			return err
		}
		team, err := w.team(r.TeamSourceID)
		if err != nil {
			return err
		}
		if key := (seasonTeam{r.SeasonID, team}); kept[key] || w.removed[key] {
			continue
		}
		if err := w.exec(`INSERT INTO rosters (season_id, player_id, team_id, role) VALUES (?, ?, ?, ?)
			ON CONFLICT (season_id, player_id) DO NOTHING`, r.SeasonID, player, team, r.Role); err != nil {
			return fmt.Errorf("rosters %d %s: %w", r.SeasonID, r.PlayerSourceID, err)
		}
	}
	return nil
}

func (w *writer) writeMatchdays() error {
	for _, md := range w.plan.Matchdays {
		id, edited, err := w.edited("matchdays", md.SourceID)
		if err != nil {
			return err
		}
		if edited {
			w.matchdays[md.SourceID] = id
			w.keep("matchdays", md.SourceID, keptByAdmin)
			continue
		}
		id, err = w.upsert("matchdays", md.SourceID, 0, []string{"season_id", "no", "date_from", "date_to", "set_no"},
			[]any{md.SeasonID, md.No, md.DateFrom, md.DateTo, md.SetNo})
		if err != nil {
			return err
		}
		w.matchdays[md.SourceID] = id
	}
	return nil
}

func (w *writer) writeMatches() error {
	ordered := slices.Clone(w.plan.Matches)
	// Matches with the original's ids first: a relegation match inserted after
	// them gets an id none of them has.
	slices.SortStableFunc(ordered, func(a, b MatchRow) int {
		return boolOrder(a.ID == 0) - boolOrder(b.ID == 0)
	})
	for _, m := range ordered {
		have, edited, err := w.edited("matches", m.SourceID)
		if err != nil {
			return err
		}
		if edited {
			w.matches[m.SourceID] = have
			w.editedMatches[m.SourceID] = true
			w.keep("matches", m.SourceID, keptByAdmin)
			continue
		}
		id := m.ID
		if m.ID != 0 {
			if err := w.freeMatchID(m.ID, m.SourceID); err != nil {
				return err
			}
			if id, err = w.placeMatch(m, have); err != nil {
				return err
			}
		}
		var matchday *int64
		if m.MatchdaySourceID != nil {
			id, ok := w.matchdays[*m.MatchdaySourceID]
			if !ok {
				return fmt.Errorf("match %s: the plan has no matchday %s", m.SourceID, *m.MatchdaySourceID)
			}
			matchday = &id
		}
		a, err := w.team(m.TeamASourceID)
		if err != nil {
			return err
		}
		b, err := w.team(m.TeamBSourceID)
		if err != nil {
			return err
		}
		id, err = w.upsert("matches", m.SourceID, id,
			[]string{"season_id", "matchday_id", "stage", "team_a", "team_b", "scheduled_at", "published", "has_result",
				"score_a", "score_b", "stream_url", "featured", "is_live"},
			[]any{m.SeasonID, matchday, m.Stage, a, b, m.ScheduledAt, m.Published, m.HasResult,
				m.ScoreA, m.ScoreB, m.StreamURL, m.Featured, false})
		if err != nil {
			return err
		}
		w.matches[m.SourceID] = id
		if err := w.exec("DELETE FROM pairings WHERE match_id = ?", id); err != nil {
			return err
		}
	}
	inPlan := map[string]bool{}
	for _, m := range w.plan.Matches {
		inPlan[m.SourceID] = true
	}
	return eachRow(w.ctx, w.tx, "SELECT source_id FROM matches WHERE edited_at IS NOT NULL AND source_id IS NOT NULL", func(v []string) {
		if !inPlan[v[0]] {
			w.keep("matches", v[0], keptByAdmin)
		}
	})
}

func boolOrder(b bool) int {
	if b {
		return 1
	}
	return 0
}

// freeMatchID moves an imported match out of the way of a match the source
// numbers id: the ids of relegation matches and of matches kept off theirs
// (placeMatch) are assigned here, and the source may later reach them with its
// own matches. It moves past every id of the plan, so a match moves at most
// once. A match an admin created or edited keeps its id.
func (w *writer) freeMatchID(id int64, sourceID string) error {
	var holder sql.NullString
	var edited bool
	err := w.tx.QueryRowContext(w.ctx, "SELECT source_id, edited_at IS NOT NULL FROM matches WHERE id = ?", id).Scan(&holder, &edited)
	if errors.Is(err, sql.ErrNoRows) || err == nil && holder.String == sourceID {
		return nil
	}
	if err != nil {
		return err
	}
	if !holder.Valid || edited {
		return nil
	}
	moved, err := w.unusedMatchID()
	if err != nil {
		return err
	}
	if err := w.moveMatch(id, moved); err != nil {
		return fmt.Errorf("move %s out of the way of %s: %w", holder.String, sourceID, err)
	}
	w.diff.Warnings = append(w.diff.Warnings, fmt.Sprintf("%s moved from id %d to %d for %s", holder.String, id, moved, sourceID))
	return nil
}

func (w *writer) unusedMatchID() (int64, error) {
	if w.nextFreeMatchID == 0 {
		if err := w.tx.QueryRowContext(w.ctx, "SELECT coalesce(max(id), 0) FROM matches").Scan(&w.nextFreeMatchID); err != nil {
			return 0, err
		}
		for _, m := range w.plan.Matches {
			w.nextFreeMatchID = max(w.nextFreeMatchID, m.ID)
		}
	}
	w.nextFreeMatchID++
	return w.nextFreeMatchID, nil
}

// placeMatch is the id to write m with, which is at have (0: not here yet):
// the original's, to which m moves from another id (a relegation match the
// source numbers now), unless a match an admin created or edited holds it.
// Then m stays where it is or gets an unused id.
func (w *writer) placeMatch(m MatchRow, have int64) (int64, error) {
	var held bool
	err := w.tx.QueryRowContext(w.ctx, "SELECT EXISTS (SELECT 1 FROM matches WHERE id = ? AND source_id IS NOT ?)", m.ID, m.SourceID).
		Scan(&held)
	if err != nil {
		return 0, err
	}
	if held {
		id := have
		if id == 0 {
			if id, err = w.unusedMatchID(); err != nil {
				return 0, err
			}
		}
		w.diff.Warnings = append(w.diff.Warnings, fmt.Sprintf("%s has id %d, not the original's %d: an admin's match holds it", m.SourceID, id, m.ID))
		return id, nil
	}
	if have != 0 && have != m.ID {
		if err := w.moveMatch(have, m.ID); err != nil {
			return 0, fmt.Errorf("move %s to id %d: %w", m.SourceID, m.ID, err)
		}
		w.diff.Warnings = append(w.diff.Warnings, fmt.Sprintf("%s moved from id %d to %d, the original's", m.SourceID, have, m.ID))
	}
	return m.ID, nil
}

// moveMatch renumbers a match with its tables, games and decks. The foreign
// keys can't hold between the statements, so they are checked at commit.
func (w *writer) moveMatch(from, to int64) error {
	for _, q := range []string{
		"PRAGMA defer_foreign_keys = ON",
		"UPDATE matches SET id = ?2 WHERE id = ?1",
		"UPDATE pairings SET match_id = ?2 WHERE match_id = ?1",
		"UPDATE games SET match_id = ?2 WHERE match_id = ?1",
		"UPDATE deck_submissions SET match_id = ?2 WHERE match_id = ?1",
	} {
		if err := w.exec(q, from, to); err != nil {
			return err
		}
	}
	return nil
}

func (w *writer) writeDecks() error {
	matchSources := map[int64]string{}
	for _, m := range w.plan.Matches {
		if m.ID != 0 {
			matchSources[m.ID] = m.SourceID
		}
	}
	for _, d := range w.plan.Decks {
		match, ok := matchSources[d.MatchID]
		if !ok {
			return fmt.Errorf("deck %s: the plan has no match %d", d.SourceID, d.MatchID)
		}
		// The admin's tables refer to the decks the match has.
		if w.editedMatches[match] {
			w.keep("decks", d.SourceID, keptByAdmin+" of "+match)
			continue
		}
		team, err := w.team(d.TeamSourceID)
		if err != nil {
			return err
		}
		player, err := w.player(d.PlayerSourceID)
		if err != nil {
			return err
		}
		name := d.Name
		if _, erased := w.erasedPlayers[d.PlayerSourceID]; erased {
			name = nil
		}
		_, err = w.upsert("deck_submissions", d.SourceID, d.ID,
			[]string{"match_id", "team_id", "slot", "player_id", "name", "inks", "list"},
			[]any{w.matches[match], team, d.Slot, player, name, d.Inks, d.List})
		if err != nil {
			return err
		}
	}
	return nil
}

func (w *writer) writeTables() error {
	for _, m := range w.plan.Matches {
		if len(m.Tables) == 0 || w.editedMatches[m.SourceID] {
			continue
		}
		id := w.matches[m.SourceID]
		for _, t := range m.Tables {
			a, err := w.optionalPlayer(t.PlayerASourceID)
			if err != nil {
				return err
			}
			b, err := w.optionalPlayer(t.PlayerBSourceID)
			if err != nil {
				return err
			}
			if err := w.exec(`INSERT INTO pairings (match_id, table_no, player_a, player_b, deck_a, deck_b, ink_a, ink_b)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, t.TableNo, a, b, t.DeckA, t.DeckB, t.InkA, t.InkB); err != nil {
				return fmt.Errorf("%s table %d: %w", m.SourceID, t.TableNo, err)
			}
			for _, g := range t.Games {
				if err := w.exec(`INSERT INTO games (match_id, table_no, game_no, winner, awarded, overtime)
					VALUES (?, ?, ?, ?, 0, ?)`, id, t.TableNo, g.GameNo, g.Winner, g.Overtime); err != nil {
					return fmt.Errorf("%s table %d game %d: %w", m.SourceID, t.TableNo, g.GameNo, err)
				}
			}
		}
	}
	return nil
}

// writeStreamers writes the plan's streamers. One whose slug a streamer created
// here has is not imported: its streams go to that streamer.
func (w *writer) writeStreamers() error {
	for _, s := range w.plan.Streamers {
		id, edited, err := w.edited("streamers", s.SourceID)
		if err != nil {
			return err
		}
		if edited {
			w.streamers[s.SourceID] = id
			w.keep("streamers", s.SourceID, keptByAdmin)
			continue
		}
		cols := []string{"slug", "name", "bio", "twitch", "youtube", "instagram", "twitter_x", "facebook", "stream_url", "public"}
		vals := []any{s.Slug, s.Name, s.Bio, s.Twitch, s.YouTube, s.Instagram, s.TwitterX, s.Facebook, s.StreamURL, true}
		if p, ok := w.paths[fileKey{FileStreamerPhoto, s.SourceID}]; ok {
			cols, vals = append(cols, "photo_path"), append(vals, p)
		}
		if id == 0 {
			var ours int64
			err := w.tx.QueryRowContext(w.ctx, "SELECT id FROM streamers WHERE slug = ? AND source_id IS NULL", s.Slug).Scan(&ours)
			switch {
			case err == nil:
				w.streamers[s.SourceID] = ours
				w.diff.Warnings = append(w.diff.Warnings,
					fmt.Sprintf("%s not imported: a streamer created here has the slug %s and gets its streams", s.SourceID, s.Slug))
				continue
			case !errors.Is(err, sql.ErrNoRows):
				return err
			}
			cols, vals = append(cols, "created_at"), append(vals, w.now)
		}
		if w.streamers[s.SourceID], err = w.upsert("streamers", s.SourceID, 0, cols, vals); err != nil {
			return err
		}
	}
	return nil
}

// writeStreams writes the plan's streams, except on a match an admin edited or
// one with another stream (claimed here, say). A stream's URLs fill in the
// match's where it has none.
func (w *writer) writeStreams() error {
	for _, s := range w.plan.Streams {
		match, ok := w.matches[s.MatchSourceID]
		if !ok {
			return fmt.Errorf("stream %s: the plan has no match %s", s.SourceID, s.MatchSourceID)
		}
		if w.editedMatches[s.MatchSourceID] {
			w.keep("streams", s.SourceID, keptByAdmin+" of "+s.MatchSourceID)
			continue
		}
		streamer, ok := w.streamers[s.StreamerSourceID]
		if !ok {
			return fmt.Errorf("stream %s: the plan has no streamer %s", s.SourceID, s.StreamerSourceID)
		}
		var holder sql.NullString
		err := w.tx.QueryRowContext(w.ctx, "SELECT source_id FROM streams WHERE match_id = ?", match).Scan(&holder)
		switch {
		case err == nil && holder.String != s.SourceID:
			w.keep("streams", s.SourceID, "another stream of "+s.MatchSourceID+" is here")
			continue
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return err
		}
		if err := w.exec("DELETE FROM streams WHERE source_id = ? AND match_id <> ?", s.SourceID, match); err != nil {
			return err
		}
		err = w.exec(`INSERT INTO streams (match_id, streamer_id, co_streamer, channel, source_id, claimed_at) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (match_id) DO UPDATE SET streamer_id = excluded.streamer_id, co_streamer = excluded.co_streamer,
				channel = excluded.channel`, match, streamer, s.CoStreamer, s.Channel, s.SourceID, w.now)
		if err != nil {
			return fmt.Errorf("streams %s: %w", s.SourceID, err)
		}
		if err := w.exec(`UPDATE matches SET stream_url = coalesce(nullif(stream_url, ''), ?),
			vod_url = coalesce(nullif(vod_url, ''), ?) WHERE id = ?`, s.StreamURL, s.VodURL, match); err != nil {
			return err
		}
	}
	return nil
}

const keptSettings = "settings differ from the original's"

// writeTournaments writes the plan's tournaments and replaces their
// participants, rounds and pairings, which can't be changed here once a
// tournament is complete. The settings an admin can change (name, season,
// start, visibility, rounds) are written only with a new tournament; one whose
// settings differ from the plan's is reported as kept.
func (w *writer) writeTournaments() error {
	for _, t := range w.plan.Tournaments {
		var id int64
		err := w.tx.QueryRowContext(w.ctx, "SELECT id FROM tournaments WHERE source_id = ?", t.SourceID).Scan(&id)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			slug, err := w.freeTournamentSlug(t.Slug)
			if err != nil {
				return err
			}
			err = w.tx.QueryRowContext(w.ctx, `INSERT INTO tournaments (source_id, slug, name, season_id, starts_at, public,
				rounds_total, status, created_at, finished_at) VALUES (?, ?, ?, ?, ?, ?, ?, 'complete', ?, ?) RETURNING id`,
				t.SourceID, slug, t.Name, t.SeasonID, t.StartsAt, t.Public, t.RoundsTotal, t.StartsAt, t.FinishedAt).Scan(&id)
			if err != nil {
				return fmt.Errorf("tournaments %s: %w", t.SourceID, err)
			}
		case err != nil:
			return err
		default:
			if err := w.exec("UPDATE tournaments SET status = 'complete', created_at = ?, finished_at = ? WHERE id = ?",
				t.StartsAt, t.FinishedAt, id); err != nil {
				return fmt.Errorf("tournaments %s: %w", t.SourceID, err)
			}
			var same bool
			err := w.tx.QueryRowContext(w.ctx, `SELECT name = ? AND season_id IS ? AND starts_at IS ? AND public = ? AND rounds_total = ?
				FROM tournaments WHERE id = ?`, t.Name, t.SeasonID, t.StartsAt, t.Public, t.RoundsTotal, id).Scan(&same)
			if err != nil {
				return err
			}
			if !same {
				w.keep("tournaments", t.SourceID, keptSettings)
			}
		}
		if err := w.replaceTournamentPlay(id, t); err != nil {
			return fmt.Errorf("tournaments %s: %w", t.SourceID, err)
		}
	}
	return nil
}

func (w *writer) replaceTournamentPlay(id int64, t TournamentRow) error {
	for _, q := range []string{"DELETE FROM t_pairings WHERE tournament_id = ?", "DELETE FROM participants WHERE tournament_id = ?",
		"DELETE FROM rounds WHERE tournament_id = ?"} {
		if err := w.exec(q, id); err != nil {
			return err
		}
	}
	participants := map[string]int64{}
	for _, p := range t.Participants {
		team, err := w.team(p.TeamSourceID)
		if err != nil {
			return err
		}
		var dropped *string
		if p.DroppedAfter != nil {
			dropped = &t.StartsAt
		}
		var pid int64
		if err := w.tx.QueryRowContext(w.ctx, `INSERT INTO participants (tournament_id, team_id, seed, dropped_at, dropped_after, created_at)
			VALUES (?, ?, ?, ?, ?, ?) RETURNING id`, id, team, p.Seed, dropped, p.DroppedAfter, t.StartsAt).Scan(&pid); err != nil {
			return fmt.Errorf("participant %s: %w", p.TeamSourceID, err)
		}
		participants[p.TeamSourceID] = pid
	}
	for no := 1; no <= t.Rounds; no++ {
		if err := w.exec("INSERT INTO rounds (tournament_id, no, started_at) VALUES (?, ?, ?)", id, no, t.StartsAt); err != nil {
			return err
		}
	}
	for _, p := range t.Pairings {
		var b *int64
		if p.TeamBSourceID != nil {
			pid := participants[*p.TeamBSourceID]
			b = &pid
		}
		if err := w.exec(`INSERT INTO t_pairings (tournament_id, round_no, table_no, a_participant, b_participant, games_a, games_b,
			intentional_draw, status, confirmed_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'confirmed', ?)`,
			id, p.Round, p.TableNo, participants[p.TeamASourceID], b, p.GamesA, p.GamesB, p.IntentionalDraw, t.StartsAt); err != nil {
			return fmt.Errorf("round %d %s: %w", p.Round, p.TeamASourceID, err)
		}
	}
	return nil
}

// freeTournamentSlug is slug, or slug-2, -3, … if a tournament created here
// has it.
func (w *writer) freeTournamentSlug(slug string) (string, error) {
	candidate := slug
	for n := 2; ; n++ {
		var taken bool
		if err := w.tx.QueryRowContext(w.ctx, "SELECT EXISTS (SELECT 1 FROM tournaments WHERE slug = ?)", candidate).Scan(&taken); err != nil || !taken {
			return candidate, err
		}
		candidate = fmt.Sprintf("%s-%d", slug, n)
	}
}

// mergeAliases folds every imported player whose slug is now an alias into the
// canonical player, then deletes it. A duplicate with data of its own, which
// would be lost with it, stays without its results for an admin to look at.
func (w *writer) mergeAliases() error {
	rows, err := w.tx.QueryContext(w.ctx, `SELECT p.id, p.source_id, a.slug, (SELECT id FROM players WHERE slug = a.slug),
			p.edited_at IS NOT NULL OR p.image_set_at IS NOT NULL
		FROM players p JOIN player_aliases a ON a.alias = p.slug
		WHERE p.source_id = 'player:' || p.slug ORDER BY p.slug`)
	if err != nil {
		return err
	}
	type merge struct {
		alias     int64
		sourceID  string
		slug      string
		canonical sql.NullInt64
		edited    bool
	}
	var merges []merge
	for rows.Next() {
		var m merge
		if err := rows.Scan(&m.alias, &m.sourceID, &m.slug, &m.canonical, &m.edited); err != nil {
			rows.Close()
			return err
		}
		merges = append(merges, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, m := range merges {
		if !m.canonical.Valid {
			w.diff.Warnings = append(w.diff.Warnings, fmt.Sprintf("%s is an alias of %s, who isn't here: kept", m.sourceID, m.slug))
			continue
		}
		a, c := m.alias, m.canonical.Int64
		for _, q := range []string{
			"UPDATE rosters SET player_id = ?2 WHERE player_id = ?1 AND season_id NOT IN (SELECT season_id FROM rosters WHERE player_id = ?2)",
			"DELETE FROM rosters WHERE player_id = ?1",
			"UPDATE pairings SET player_a = ?2 WHERE player_a = ?1",
			"UPDATE pairings SET player_b = ?2 WHERE player_b = ?1",
			"UPDATE deck_submissions SET player_id = ?2 WHERE player_id = ?1",
			"UPDATE warnings SET player_id = ?2 WHERE player_id = ?1",
		} {
			if err := w.exec(q, a, c); err != nil {
				return fmt.Errorf("merge %s into %s: %w", m.sourceID, m.slug, err)
			}
		}
		var left int
		err := w.tx.QueryRowContext(w.ctx, `SELECT (SELECT count(*) FROM rosters WHERE player_id = ?1)
			+ (SELECT count(*) FROM pairings WHERE ?1 IN (player_a, player_b))
			+ (SELECT count(*) FROM deck_submissions WHERE player_id = ?1)`, a).Scan(&left)
		if err != nil {
			return err
		}
		if left != 0 {
			return fmt.Errorf("merge %s into %s: %d references left", m.sourceID, m.slug, left)
		}
		own, err := w.ownData(a)
		if err != nil {
			return err
		}
		if m.edited {
			own = append([]string{keptByAdmin}, own...)
		}
		if len(own) > 0 {
			reason := strings.Join(own, ", ")
			w.keep("players", m.sourceID, reason)
			w.diff.Warnings = append(w.diff.Warnings, fmt.Sprintf(
				"%s is an alias of %s: its results moved over, but it stays because of data entered here (%s)", m.sourceID, m.slug, reason))
			continue
		}
		if err := w.exec("DELETE FROM players WHERE id = ?", a); err != nil {
			return fmt.Errorf("merge %s into %s: %w", m.sourceID, m.slug, err)
		}
	}
	return nil
}

// ownData names the tables that still refer to a player whose results have moved.
// It asks the schema, so a new table can't be forgotten here.
func (w *writer) ownData(player int64) ([]string, error) {
	var refs [][]string
	if err := eachRow(w.ctx, w.tx, `SELECT m.name, f."from" FROM sqlite_schema m JOIN pragma_foreign_key_list(m.name) f
		WHERE m.type = 'table' AND f."table" = 'players' ORDER BY m.name`, func(v []string) { refs = append(refs, v) }); err != nil {
		return nil, err
	}
	var out []string
	for _, r := range refs {
		var found bool
		if err := w.tx.QueryRowContext(w.ctx, fmt.Sprintf("SELECT EXISTS (SELECT 1 FROM %s WHERE %s = ?)", r[0], r[1]), player).Scan(&found); err != nil {
			return nil, err
		}
		if found && !slices.Contains(out, r[0]) {
			out = append(out, r[0])
		}
	}
	return out, nil
}

type tableSpec struct {
	name    string
	columns []string
	query   string
}

var diffTables = []tableSpec{
	{"seasons", []string{"id", "name", "starts_on", "is_current", "playoff_divisions", "direct_moves", "start_elo",
		"k_factor", "elo_includes_playoffs"},
		`SELECT coalesce(source_id, 'seasons#' || id), name, id, name, starts_on, is_current, playoff_divisions,
			direct_moves, start_elo, k_factor, elo_includes_playoffs FROM seasons`},
	{"teams", []string{"slug", "name", "short", "logo_path", "logo_scale", "active", "sort_order",
		"homepage", "instagram", "twitch", "youtube", "twitter_x"},
		`SELECT coalesce(source_id, 'teams#' || id), name, slug, name, short, logo_path, logo_scale, active, sort_order,
			homepage, instagram, twitch, youtube, twitter_x FROM teams`},
	{"season_teams", []string{"division", "is_qualifier"},
		`SELECT st.season_id || ' ' || coalesce(t.source_id, 'teams#' || t.id), t.name, st.division, st.is_qualifier
			FROM season_teams st JOIN teams t ON t.id = st.team_id`},
	{"players", []string{"slug", "name", "nickname", "image_path"},
		`SELECT coalesce(source_id, 'players#' || id), name, slug, name, nickname, image_path FROM players`},
	{"rosters", []string{"team", "role"},
		`SELECT r.season_id || ' ' || coalesce(p.source_id, 'players#' || p.id), p.name || ', ' || t.name,
			coalesce(t.source_id, 'teams#' || t.id), r.role
			FROM rosters r JOIN players p ON p.id = r.player_id JOIN teams t ON t.id = r.team_id`},
	{"matchdays", []string{"season_id", "no", "date_from", "date_to", "set_no"},
		`SELECT coalesce(source_id, 'matchdays#' || id), 'Saison ' || season_id || ', Spieltag ' || no,
			season_id, no, date_from, date_to, set_no FROM matchdays`},
	{"matches", []string{"id", "season_id", "matchday", "stage", "team_a", "team_b", "scheduled_at", "published",
		"has_result", "score_a", "score_b", "stream_url", "featured", "is_live", "vod_url"},
		`SELECT coalesce(m.source_id, 'matches#' || m.id),
			coalesce(substr(m.scheduled_at, 1, 10) || ' ', '') || ta.name || ' – ' || tb.name
				|| ' (' || m.stage || coalesce(', Spieltag ' || md.no, '') || ')',
			m.id, m.season_id, coalesce(md.source_id, md.id), m.stage, ta.slug, tb.slug, m.scheduled_at, m.published,
			m.has_result, m.score_a, m.score_b, m.stream_url, m.featured, m.is_live, m.vod_url
			FROM matches m JOIN teams ta ON ta.id = m.team_a JOIN teams tb ON tb.id = m.team_b
			LEFT JOIN matchdays md ON md.id = m.matchday_id`},
	{"decks", []string{"id", "match_id", "team", "slot", "player", "name", "inks", "list"},
		`SELECT coalesce(d.source_id, 'deck_submissions#' || d.id), p.name || coalesce(': ' || d.name, ''),
			d.id, d.match_id, t.slug, d.slot, p.slug, d.name, d.inks, d.list
			FROM deck_submissions d JOIN teams t ON t.id = d.team_id JOIN players p ON p.id = d.player_id`},
	{"streamers", []string{"slug", "name", "bio", "photo_path", "twitch", "youtube", "instagram", "twitter_x", "facebook",
		"stream_url", "public"},
		`SELECT coalesce(source_id, 'streamers#' || id), name, slug, name, bio, photo_path, twitch, youtube, instagram,
			twitter_x, facebook, stream_url, public FROM streamers`},
	{"streams", []string{"match", "streamer", "co_streamer", "channel"},
		`SELECT coalesce(s.source_id, 'streams#' || s.match_id), st.name || ', ' || ta.name || ' – ' || tb.name,
			coalesce(m.source_id, m.id), st.slug, s.co_streamer, s.channel
			FROM streams s JOIN streamers st ON st.id = s.streamer_id JOIN matches m ON m.id = s.match_id
			JOIN teams ta ON ta.id = m.team_a JOIN teams tb ON tb.id = m.team_b`},
	{"tournaments", []string{"slug", "name", "season_id", "status", "rounds_total", "public", "starts_at", "created_at",
		"finished_at", "participants", "pairings"},
		`SELECT coalesce(tn.source_id, 'tournaments#' || tn.id), tn.name, tn.slug, tn.name, tn.season_id, tn.status,
			tn.rounds_total, tn.public, tn.starts_at, tn.created_at, tn.finished_at,
			(SELECT group_concat(v, char(10)) FROM (SELECT p.seed || ' ' || t.slug || coalesce(' dropped after ' || p.dropped_after, '') AS v
				FROM participants p JOIN teams t ON t.id = p.team_id WHERE p.tournament_id = tn.id ORDER BY p.seed, t.slug)),
			(SELECT group_concat(v, char(10)) FROM (SELECT pr.round_no || '.' || coalesce(pr.table_no, 'bye') || ' ' || ta.slug
					|| coalesce(' – ' || tb.slug, '') || ' ' || coalesce(pr.games_a || ':' || pr.games_b, '-')
					|| iif(pr.intentional_draw, ' ID', '') || ' ' || pr.status AS v
				FROM t_pairings pr JOIN participants pa ON pa.id = pr.a_participant JOIN teams ta ON ta.id = pa.team_id
				LEFT JOIN participants pb ON pb.id = pr.b_participant LEFT JOIN teams tb ON tb.id = pb.team_id
				WHERE pr.tournament_id = tn.id ORDER BY pr.round_no, pr.table_no IS NULL, pr.table_no, ta.slug))
			FROM tournaments tn`},
}

type snapRow struct {
	label  string
	values []string
}

type matchTables struct{ pairings, games []string }

type dbSnapshot struct {
	tables map[string]map[string]snapRow
	games  map[string]matchTables
}

func snapshotAll(ctx context.Context, tx *sql.Tx) (*dbSnapshot, error) {
	s := &dbSnapshot{tables: map[string]map[string]snapRow{}, games: map[string]matchTables{}}
	for _, spec := range diffTables {
		rows, err := snapshotTable(ctx, tx, spec)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", spec.name, err)
		}
		s.tables[spec.name] = rows
	}
	err := eachRow(ctx, tx, `SELECT coalesce(m.source_id, 'matches#' || m.id), 'p', pr.table_no || ' ' || coalesce(pa.slug, '-')
			|| ' ' || coalesce(pb.slug, '-') || ' ' || coalesce(pr.deck_a, '-') || ' ' || coalesce(pr.deck_b, '-')
			|| ' ' || coalesce(pr.ink_a, '-') || ' ' || coalesce(pr.ink_b, '-')
		FROM pairings pr JOIN matches m ON m.id = pr.match_id
		LEFT JOIN players pa ON pa.id = pr.player_a LEFT JOIN players pb ON pb.id = pr.player_b
		UNION ALL
		SELECT coalesce(m.source_id, 'matches#' || m.id), 'g', g.table_no || '.' || g.game_no || ' ' || g.winner
			|| ' ' || g.overtime || ' ' || g.awarded || ' ' || coalesce(g.a_on_play, '-')
		FROM games g JOIN matches m ON m.id = g.match_id`, func(v []string) {
		t := s.games[v[0]]
		if v[1] == "p" {
			t.pairings = append(t.pairings, v[2])
		} else {
			t.games = append(t.games, v[2])
		}
		s.games[v[0]] = t
	})
	if err != nil {
		return nil, fmt.Errorf("pairings and games: %w", err)
	}
	for k, t := range s.games {
		slices.Sort(t.pairings)
		slices.Sort(t.games)
		s.games[k] = t
	}
	return s, nil
}

func snapshotTable(ctx context.Context, tx *sql.Tx, spec tableSpec) (map[string]snapRow, error) {
	out := map[string]snapRow{}
	err := eachRow(ctx, tx, spec.query, func(v []string) {
		out[v[0]] = snapRow{label: v[1], values: v[2:]}
	})
	return out, err
}

func eachRow(ctx context.Context, tx *sql.Tx, query string, fn func([]string)) error {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return err
	}
	raw := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range raw {
		ptrs[i] = &raw[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		v := make([]string, len(raw))
		for i, r := range raw {
			v[i] = formatValue(r)
		}
		fn(v)
	}
	return rows.Err()
}

func formatValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case []byte:
		return string(x)
	case string:
		return x
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case bool:
		if x {
			return "1"
		}
		return "0"
	}
	return fmt.Sprint(v)
}

func planKeys(plan *Plan, teamKeys, erasedPlayers map[string]string) map[string]map[string]bool {
	team := func(sourceID string) string { return cmp.Or(teamKeys[sourceID], sourceID) }
	player := func(sourceID string) string { return cmp.Or(erasedPlayers[sourceID], sourceID) }
	keys := map[string]map[string]bool{}
	add := func(table, key string) {
		if keys[table] == nil {
			keys[table] = map[string]bool{}
		}
		keys[table][key] = true
	}
	for _, s := range plan.Seasons {
		add("seasons", s.SourceID)
	}
	for _, t := range plan.Teams {
		add("teams", team(t.SourceID))
	}
	for _, st := range plan.SeasonTeams {
		add("season_teams", fmt.Sprintf("%d %s", st.SeasonID, team(st.TeamSourceID)))
	}
	for _, p := range plan.Players {
		add("players", player(p.SourceID))
	}
	for _, r := range plan.Rosters {
		add("rosters", fmt.Sprintf("%d %s", r.SeasonID, player(r.PlayerSourceID)))
	}
	for _, md := range plan.Matchdays {
		add("matchdays", md.SourceID)
	}
	for _, m := range plan.Matches {
		add("matches", m.SourceID)
	}
	for _, d := range plan.Decks {
		add("decks", d.SourceID)
	}
	for _, s := range plan.Streamers {
		add("streamers", s.SourceID)
	}
	for _, s := range plan.Streams {
		add("streams", s.SourceID)
	}
	for _, t := range plan.Tournaments {
		add("tournaments", t.SourceID)
	}
	return keys
}

// compare fills diff from the snapshots. kept is what the writer didn't write
// (see writer.kept); a roster is kept per season and team, as season_teams keys.
func compare(diff *Diff, plan *Plan, teamKeys, erasedPlayers map[string]string, kept map[string]map[string]string, before, after *dbSnapshot) {
	keys := planKeys(plan, teamKeys, erasedPlayers)
	for _, spec := range diffTables {
		b, a, inPlan := before.tables[spec.name], after.tables[spec.name], keys[spec.name]
		td := TableDiff{Table: spec.name}
		labels := a
		if spec.name == "rosters" {
			labels = after.tables["season_teams"]
		}
		for key, reason := range kept[spec.name] {
			if _, ok := a[key]; ok && !inPlan[key] {
				continue
			}
			row, here := labels[key]
			if !here {
				row.label = "not here"
			}
			td.Kept = append(td.Kept, RowChange{Key: key, Label: fmt.Sprintf("%s (%s)", row.label, reason)})
		}
		isKept := func(key string, row snapRow) bool {
			if spec.name == "rosters" {
				season, _, _ := strings.Cut(key, " ")
				key = season + " " + row.values[0]
			}
			_, ok := kept[spec.name][key]
			return ok
		}
		for key, row := range a {
			old, existed := b[key]
			switch {
			case !existed:
				td.Added = append(td.Added, RowChange{Key: key, Label: row.label})
			case !slices.Equal(old.values, row.values):
				ch := RowChange{Key: key, Label: row.label}
				for i, col := range spec.columns {
					if old.values[i] != row.values[i] {
						ch.Columns = append(ch.Columns, ColumnChange{col, old.values[i], row.values[i]})
					}
				}
				td.Changed = append(td.Changed, ch)
			case inPlan[key] && !isKept(key, row):
				td.Unchanged++
			}
			if !inPlan[key] {
				label := row.label
				if reason, ok := kept[spec.name][key]; ok {
					label += " (" + reason + ")"
				}
				td.Stale = append(td.Stale, RowChange{Key: key, Label: label})
			}
		}
		for key, row := range b {
			if _, ok := a[key]; !ok {
				td.Removed = append(td.Removed, RowChange{Key: key, Label: row.label})
			}
		}
		for _, rows := range [][]RowChange{td.Added, td.Changed, td.Removed, td.Stale, td.Kept} {
			sortRows(rows)
		}
		diff.Tables = append(diff.Tables, td)
	}

	for _, key := range slices.SortedFunc(maps.Keys(keys["matches"]), naturalCompare) {
		old, cur := before.games[key], after.games[key]
		if slices.Equal(old.pairings, cur.pairings) && slices.Equal(old.games, cur.games) {
			continue
		}
		diff.Games.Matches = append(diff.Games.Matches, key)
		diff.Games.Added += countMissing(cur.games, old.games)
		diff.Games.Removed += countMissing(old.games, cur.games)
	}
}

// countMissing counts the entries of xs that aren't in ys; both are sorted.
func countMissing(xs, ys []string) int {
	n := 0
	for _, x := range xs {
		if _, found := slices.BinarySearch(ys, x); !found {
			n++
		}
	}
	return n
}
