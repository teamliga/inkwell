package store

import (
	"context"
	"database/sql"
	"maps"
	"slices"

	"inkwell/internal/league"
)

type Season struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Current bool   `json:"current"`
	// A season under the 2027 concept, whose levels are Liga 1 and Liga 2.
	DACH bool `json:"dach2027"`
	// The format's own in a dach2027 season, whatever its settings say.
	Rules league.Rules `json:"-"`
}

const seasonColumns = `id, name, is_current, playoff_divisions, direct_moves, competition_format,
	EXISTS (SELECT 1 FROM league_transitions lt WHERE lt.from_season_id = seasons.id AND lt.kind = 'expansion_2027')`

func scanSeason(row interface{ Scan(...any) error }) (Season, error) {
	var se Season
	var format string
	err := row.Scan(&se.ID, &se.Name, &se.Current, &se.Rules.PlayoffDivisions, &se.Rules.DirectMoves, &format, &se.Rules.Expansion)
	if format == string(league.FormatDACH2027) {
		se.DACH = true
		se.Rules = league.DACH2027Rules
	}
	return se, err
}

// Seasons lists the newest first.
func (s *Store) Seasons(ctx context.Context) ([]Season, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+seasonColumns+" FROM seasons ORDER BY starts_on DESC, id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seasons := []Season{}
	for rows.Next() {
		se, err := scanSeason(rows)
		if err != nil {
			return nil, err
		}
		seasons = append(seasons, se)
	}
	return seasons, rows.Err()
}

func (s *Store) CurrentSeason(ctx context.Context) (Season, bool, error) {
	se, err := scanSeason(s.db.QueryRowContext(ctx, "SELECT "+seasonColumns+" FROM seasons WHERE is_current"))
	if err == sql.ErrNoRows {
		return se, false, nil
	}
	return se, err == nil, err
}

type DivisionTable struct {
	Division int                  `json:"division"`
	Rows     []league.StandingRow `json:"rows"`
}

// Standings ranks a season's divisions by the rules of its format. A dach2027
// row counts duels as matches; its table columns are only in DachStandings.
func (s *Store) Standings(ctx context.Context, seasonID int64) ([]DivisionTable, error) {
	format, err := s.SeasonCompetitionFormat(ctx, seasonID)
	if err != nil {
		return nil, err
	}
	if format == league.FormatDACH2027 {
		ranked, _, err := s.DachStandings(ctx, seasonID, league.DefaultDACH2027Policy())
		if err != nil {
			return nil, err
		}
		tables := make([]DivisionTable, len(ranked))
		for i, d := range ranked {
			tables[i] = DivisionTable{Division: d.Division, Rows: make([]league.StandingRow, len(d.Rows))}
			for j, r := range d.Rows {
				tables[i].Rows[j] = r.StandingRow
			}
		}
		return tables, nil
	}
	divisions, err := s.legacyPlay(ctx, seasonID)
	if err != nil {
		return nil, err
	}
	tables := make([]DivisionTable, 0, len(divisions))
	for _, d := range slices.Sorted(maps.Keys(divisions)) {
		tables = append(tables, DivisionTable{Division: d, Rows: league.ComputeStandings(divisions[d].teams, divisions[d].played)})
	}
	return tables, nil
}

// legacyPlay is every division's teams and published results, in the order played.
func (s *Store) legacyPlay(ctx context.Context, seasonID int64) (map[int]*divisionPlay[league.MatchResult], error) {
	deductions, err := deductionsBySlug(ctx, s.db, seasonID)
	if err != nil {
		return nil, err
	}
	teamRows, err := s.db.QueryContext(ctx, `
		SELECT st.division, t.slug, t.name, t.logo_path IS NOT NULL
		FROM season_teams st JOIN teams t ON t.id = st.team_id
		WHERE st.season_id = ? AND NOT st.is_qualifier`, seasonID)
	if err != nil {
		return nil, err
	}
	defer teamRows.Close()
	divisions := map[int]*divisionPlay[league.MatchResult]{}
	for teamRows.Next() {
		var div int
		var t league.Team
		if err := teamRows.Scan(&div, &t.Slug, &t.Name, &t.HasLogo); err != nil {
			return nil, err
		}
		t.Deduction = deductions[t.Slug]
		if divisions[div] == nil {
			divisions[div] = &divisionPlay[league.MatchResult]{}
		}
		divisions[div].teams = append(divisions[div].teams, t)
	}
	if err := teamRows.Err(); err != nil {
		return nil, err
	}

	resultRows, err := s.db.QueryContext(ctx, `
		SELECT sa.division, md.no, ta.slug, tb.slug,
		       COALESCE(m.score_a, COUNT(CASE WHEN g.winner = 'a' THEN 1 END)),
		       COALESCE(m.score_b, COUNT(CASE WHEN g.winner = 'b' THEN 1 END))
		FROM matches m
		JOIN matchdays md ON md.id = m.matchday_id
		JOIN season_teams sa ON sa.season_id = m.season_id AND sa.team_id = m.team_a
		JOIN season_teams sb ON sb.season_id = m.season_id AND sb.team_id = m.team_b
		JOIN teams ta ON ta.id = m.team_a
		JOIN teams tb ON tb.id = m.team_b
		LEFT JOIN games g ON g.match_id = m.id
		WHERE m.season_id = ? AND m.has_result AND m.published AND m.stage = 'regular'
		  AND sa.division = sb.division
		GROUP BY m.id
		ORDER BY m.scheduled_at IS NULL, m.scheduled_at, md.no, m.id`, seasonID)
	if err != nil {
		return nil, err
	}
	defer resultRows.Close()
	for resultRows.Next() {
		var div, matchday int
		var r league.MatchResult
		if err := resultRows.Scan(&div, &matchday, &r.TeamA, &r.TeamB, &r.GamesA, &r.GamesB); err != nil {
			return nil, err
		}
		if d := divisions[div]; d != nil {
			d.played, d.matchdays = append(d.played, r), append(d.matchdays, matchday)
		}
	}
	return divisions, resultRows.Err()
}

// Knockout is a playoff or relegation match. The score and winner count only once
// the result is published.
type Knockout struct {
	ID          int64
	Stage       string
	Division    int
	TeamA       league.Team
	TeamB       league.Team
	ScheduledAt *string
	StreamURL   *string
	IsLive      bool
	InReview    bool
	Published   bool
	HasResult   bool
	GamesA      int
	GamesB      int
	Deciders    int
	DuelResult
}

func (k Knockout) Final() bool { return k.HasResult && k.Published }

// Winner is "a", "b" or "" while the result isn't final or nobody has won.
func (k Knockout) Winner() string {
	if !k.Final() {
		return ""
	}
	return k.winner(k.GamesA, k.GamesB)
}

func (s *Store) Knockouts(ctx context.Context, seasonID int64) ([]Knockout, error) {
	return s.knockouts(ctx, "m.season_id = ?1", seasonID)
}

// Relegations are the relegation matches after a season. A transition's duels are
// played in the season they lead into, but belong to the one whose table they follow.
func (s *Store) Relegations(ctx context.Context, seasonID int64) ([]Knockout, error) {
	return s.knockouts(ctx, `m.stage IN ('div1_relegation', 'qualifier_relegation') AND m.season_id =
		CASE WHEN EXISTS (SELECT 1 FROM transition_fixtures f WHERE f.match_id = m.id)
		     THEN (SELECT to_season_id FROM league_transitions WHERE from_season_id = ?1) ELSE ?1 END`, seasonID)
}

func (s *Store) knockouts(ctx context.Context, where string, seasonID int64) ([]Knockout, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT m.id, m.stage, sa.division,
		       ta.slug, ta.name, ta.logo_path IS NOT NULL, tb.slug, tb.name, tb.logo_path IS NOT NULL,
		       m.scheduled_at, `+matchStreamLink+`, m.is_live AND NOT m.in_review, m.is_live AND m.in_review, m.published, m.has_result,
		       COALESCE(m.score_a, COUNT(CASE WHEN g.winner = 'a' THEN 1 END)),
		       COALESCE(m.score_b, COUNT(CASE WHEN g.winner = 'b' THEN 1 END)),
		       COUNT(DISTINCT CASE WHEN g.table_no > 3 THEN g.table_no END), `+duelColumns+`
		FROM matches m
		JOIN season_teams sa ON sa.season_id = m.season_id AND sa.team_id = m.team_a
		JOIN teams ta ON ta.id = m.team_a
		JOIN teams tb ON tb.id = m.team_b
		LEFT JOIN games g ON g.match_id = m.id`+duelJoin+`
		WHERE m.stage <> 'regular' AND `+where+`
		GROUP BY m.id
		ORDER BY m.scheduled_at, m.id`, seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Knockout{}
	for rows.Next() {
		var k Knockout
		err := rows.Scan(append([]any{&k.ID, &k.Stage, &k.Division,
			&k.TeamA.Slug, &k.TeamA.Name, &k.TeamA.HasLogo, &k.TeamB.Slug, &k.TeamB.Name, &k.TeamB.HasLogo,
			&k.ScheduledAt, &k.StreamURL, &k.IsLive, &k.InReview, &k.Published, &k.HasResult,
			&k.GamesA, &k.GamesB, &k.Deciders}, k.scanInto()...)...)
		if err != nil {
			return nil, err
		}
		k.HasResult, k.GamesA, k.GamesB = k.score(k.HasResult, k.GamesA, k.GamesB)
		k.Deciders += k.captainDeciders()
		out = append(out, k)
	}
	return out, rows.Err()
}
