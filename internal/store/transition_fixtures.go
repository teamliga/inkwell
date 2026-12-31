package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"inkwell/internal/league"
)

// A relegation tie into a dach2027 season is played as a duel of that target
// season (season-4.md §2): its Bo3s count toward the target season's ELO, and
// rosters and deputies are the target season's. The matches table
// needs both teams entered in the match's season, so CreateTransitionFixture
// enters a tie team that has no entry yet for the relegation alone
// (is_qualifier, outside every division table) and remembers it in
// transition_fixture_entries. Deleting an untouched duel removes such an entry
// again once nothing of the season uses it; an entry that existed before is
// never removed. A duel that was played or prepared is never deleted or
// re-paired: a transition frozen anew with other teams is blocked until the
// league sorts it out. PublishTransition moves the teams that stay in the
// league into their division; a team that leaves the league keeps its
// relegation entry, so its duel, roster and results stay.

var (
	ErrTieFixtureExists    = errors.New("a match plays the relegation tie already")
	ErrTieFixtureRecorded  = errors.New("the relegation tie has a result already")
	ErrTieFixtureFormat    = errors.New("relegation duels are created only for a dach2027 target season")
	ErrQualifierFixture    = errors.New("the qualifier relegation's duel exists; delete it before reopening the ranking")
	ErrNoTransitionFixture = errors.New("the relegation tie has no duel in the target season")
	// The duel has decks, room events, games or a result.
	ErrTieFixtureStarted = errors.New("the relegation duel was played or prepared already")
	// The target season's duel for the tie pairs other teams than the tie.
	// Unplayed it can be deleted; played it blocks the tie.
	ErrTieFixtureStray       = fmt.Errorf("%w: the unplayed duel of the target season pairs other teams; delete it", ErrTieMatchTeams)
	ErrTieFixturePlayedTeams = fmt.Errorf("%w: the played duel of the target season pairs other teams", ErrTieMatchTeams)
)

// tieTeamIDs are the teams of the transition's ties, whose target season
// entries may stand for their relegation duel alone until publication.
func (t TransitionAdmin) tieTeamIDs() map[int64]bool {
	out := map[int64]bool{}
	for _, tie := range t.Ties {
		out[t.teams[tie.Upper.Team].ID] = true
		out[t.teams[tie.Lower.Team].ID] = true
	}
	return out
}

// CreateTransitionFixture creates the dach2027 duel that plays a relegation
// tie in the target season, the tie's upper team as team A, and returns its id.
func (s *Store) CreateTransitionFixture(ctx context.Context, id int64, tieID string, by *int64) (int64, error) {
	var matchID int64
	err := s.writeTransition(ctx, id, func(tx *sql.Tx, t TransitionAdmin) error {
		if t.Preview == nil {
			if slices.Contains(t.Blockers, BlockAmbiguous) {
				return ErrTransitionAmbiguous
			}
			return ErrQualifierNotFinal
		}
		if f, err := seasonCompetitionFormat(ctx, tx, t.To.ID); err != nil {
			return err
		} else if f != league.FormatDACH2027 {
			return ErrTieFixtureFormat
		}
		if err := s.checkTransitionFresh(ctx, tx, t); err != nil {
			return err
		}
		i := slices.IndexFunc(t.Ties, func(tie TransitionTie) bool { return tie.ID == tieID })
		if i < 0 {
			return ErrUnknownTie
		}
		tie := t.Ties[i]
		if tie.Recorded {
			return ErrTieFixtureRecorded
		}
		m, err := findTieMatch(ctx, tx, t, tie)
		if err != nil {
			return err
		}
		if m != nil {
			return fmt.Errorf("%w: match %d", ErrTieFixtureExists, m.id)
		}

		entered := []string{}
		for _, slug := range []string{tie.Upper.Team, tie.Lower.Team} {
			tt := t.teams[slug]
			r, err := tx.ExecContext(ctx, `INSERT INTO season_teams (season_id, team_id, division, is_qualifier, edited_at)
				VALUES (?, ?, 2, 1, strftime('%Y-%m-%dT%H:%M:%SZ', 'now')) ON CONFLICT DO NOTHING`, t.To.ID, tt.ID)
			if err != nil {
				return err
			}
			if n, err := r.RowsAffected(); err != nil {
				return err
			} else if n == 1 {
				if err := checkEntryManagers(ctx, tx, t.To.ID, tt.ID, tt.Name, time.Now()); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO transition_fixture_entries (season_id, team_id, tie) VALUES (?, ?, ?)`,
					t.To.ID, tt.ID, tie.ID); err != nil {
					return err
				}
				entered = append(entered, slug)
			}
		}
		upper, lower := t.teams[tie.Upper.Team], t.teams[tie.Lower.Team]
		res, err := tx.ExecContext(ctx, `INSERT INTO matches (season_id, stage, team_a, team_b, competition_format, edited_at)
			VALUES (?, ?, ?, ?, 'dach2027', strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))`, t.To.ID, tieStages[tie.ID], upper.ID, lower.ID)
		if err != nil {
			return err
		}
		if matchID, err = res.LastInsertId(); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO transition_fixtures (season_id, tie, match_id, created_by)
			VALUES (?, ?, ?, ?)`, t.To.ID, tie.ID, matchID, by); err != nil {
			return err
		}
		return audit(ctx, tx, by, "transition.fixture", t.target(), map[string]any{
			"tie": tie.ID, "match": matchID, "season": t.To.Name,
			"upper": tie.Upper.Team, "lower": tie.Lower.Team, "entered": entered,
		})
	})
	return matchID, err
}

// qualifierFixture refuses to reopen the ranking while the target season holds
// the qualifier relegation's duel, which pairs the ranking's team.
func qualifierFixture(ctx context.Context, q querier, t TransitionAdmin) error {
	var exists bool
	if err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM transition_fixtures WHERE season_id = ? AND tie = ?)`,
		t.To.ID, league.TieDivision2Qualifier).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return ErrQualifierFixture
	}
	return nil
}

// ErrRelegationByTransition: the season's relegation ties come from a league
// transition, so the legacy relegation plan creates no match for them.
var ErrRelegationByTransition = errors.New("the season's relegation ties are created from its league transition")

// refuseTransitionRelegation keeps CreateRelegation's legacy plan off a
// dach2027 season and off a season whose transition is frozen: its pairing
// rules differ from the transition's ties, and a legacy match pairing the
// tie's teams would decide the tie by legacy scoring.
func refuseTransitionRelegation(ctx context.Context, q querier, seasonID int64) error {
	f, err := seasonCompetitionFormat(ctx, q, seasonID)
	if err != nil {
		return err
	}
	var frozen bool
	if err := q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM league_transitions WHERE from_season_id = ?)", seasonID).Scan(&frozen); err != nil {
		return err
	}
	if f == league.FormatDACH2027 || frozen {
		return ErrRelegationByTransition
	}
	return nil
}

// fixtureStarted: the match has anything a deletion would lose, from a
// submitted deck to a published result.
func fixtureStarted(ctx context.Context, q querier, matchID int64) (bool, error) {
	var started bool
	err := q.QueryRowContext(ctx, `SELECT has_result OR score_a IS NOT NULL OR is_live
		OR EXISTS (SELECT 1 FROM games WHERE match_id = ?1)
		OR EXISTS (SELECT 1 FROM deck_submissions WHERE match_id = ?1)
		OR EXISTS (SELECT 1 FROM room_events WHERE match_id = ?1)
		OR EXISTS (SELECT 1 FROM dach_results WHERE match_id = ?1)
		FROM matches WHERE id = ?1`, matchID).Scan(&started)
	return started, err
}

// TransitionFixture is a duel CreateTransitionFixture made in the target
// season, as the transition page lists it for deletion.
type TransitionFixture struct {
	TieID        string
	MatchID      int64
	TeamA, TeamB TransitionTeam
	Started      bool
	// The duel pairs the teams of the transition's tie, as currently frozen.
	PairsTie bool
}

// TransitionFixtures are the target season's relegation duels, those of a
// transition discarded and frozen anew with other ties included.
func (s *Store) TransitionFixtures(ctx context.Context, id int64) ([]TransitionFixture, error) {
	t, err := s.Transition(ctx, id)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT f.tie, m.id, a.id, a.slug, a.name, b.id, b.slug, b.name
		FROM transition_fixtures f JOIN matches m ON m.id = f.match_id
		JOIN teams a ON a.id = m.team_a JOIN teams b ON b.id = m.team_b
		WHERE f.season_id = ? ORDER BY f.tie`, t.To.ID)
	if err != nil {
		return nil, err
	}
	var out []TransitionFixture
	for rows.Next() {
		var f TransitionFixture
		if err := rows.Scan(&f.TieID, &f.MatchID, &f.TeamA.ID, &f.TeamA.Slug, &f.TeamA.Name,
			&f.TeamB.ID, &f.TeamB.Slug, &f.TeamB.Name); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		f := &out[i]
		if f.Started, err = fixtureStarted(ctx, s.db, f.MatchID); err != nil {
			return nil, err
		}
		for _, tie := range t.Ties {
			if tie.ID == f.TieID {
				upper, lower := t.teams[tie.Upper.Team].ID, t.teams[tie.Lower.Team].ID
				f.PairsTie = f.TeamA.ID == upper && f.TeamB.ID == lower || f.TeamA.ID == lower && f.TeamB.ID == upper
			}
		}
	}
	return out, nil
}

// DeleteTransitionFixture deletes the target season's untouched duel for a
// tie, whichever teams it pairs, and the relegation entries it made that
// nothing else uses. A duel with decks, room events or a result stays.
func (s *Store) DeleteTransitionFixture(ctx context.Context, id int64, tieID string, by *int64) error {
	if _, ok := tieStages[tieID]; !ok {
		return ErrUnknownTie
	}
	return s.writeTransition(ctx, id, func(tx *sql.Tx, t TransitionAdmin) error {
		var matchID int64
		err := tx.QueryRowContext(ctx, "SELECT match_id FROM transition_fixtures WHERE season_id = ? AND tie = ?", t.To.ID, tieID).Scan(&matchID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoTransitionFixture
		}
		if err != nil {
			return err
		}
		if started, err := fixtureStarted(ctx, tx, matchID); err != nil {
			return err
		} else if started {
			return fmt.Errorf("%w: match %d", ErrTieFixtureStarted, matchID)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM matches WHERE id = ?", matchID); err != nil {
			return err
		}
		released, err := releaseFixtureEntries(ctx, tx, t.To.ID)
		if err != nil {
			return err
		}
		return audit(ctx, tx, by, "transition.fixture.delete", t.target(), map[string]any{
			"tie": tieID, "match": matchID, "season": t.To.Name, "released": released,
		})
	})
}

// releaseFixtureEntries removes the season's relegation entries a fixture
// made that are still relegation entries and that no row of the season refers
// to any more (any table with a foreign key to season_teams), and returns
// their teams' slugs. Called after a fixture's match was deleted.
func releaseFixtureEntries(ctx context.Context, tx *sql.Tx, seasonID int64) ([]string, error) {
	refs, err := seasonTeamRefs(ctx, tx)
	if err != nil {
		return nil, err
	}
	used := make([]string, len(refs))
	for i, r := range refs {
		used[i] = fmt.Sprintf(`EXISTS (SELECT 1 FROM %q x WHERE x.%q = e.season_id AND x.%q = e.team_id)`, r.table, r.season, r.team)
	}
	cond := "0"
	if len(used) > 0 {
		cond = strings.Join(used, " OR ")
	}
	rows, err := tx.QueryContext(ctx, `SELECT e.team_id, t.slug FROM transition_fixture_entries e
		JOIN season_teams st ON st.season_id = e.season_id AND st.team_id = e.team_id
		JOIN teams t ON t.id = e.team_id
		WHERE e.season_id = ? AND st.is_qualifier AND NOT (`+cond+`) ORDER BY t.slug`, seasonID)
	if err != nil {
		return nil, err
	}
	var ids []int64
	released := []string{}
	for rows.Next() {
		var teamID int64
		var slug string
		if err := rows.Scan(&teamID, &slug); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, teamID)
		released = append(released, slug)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, teamID := range ids {
		if _, err := tx.ExecContext(ctx, "DELETE FROM season_teams WHERE season_id = ? AND team_id = ?", seasonID, teamID); err != nil {
			return nil, err
		}
	}
	return released, nil
}

type seasonTeamRef struct{ table, season, team string }

// seasonTeamRefs are the columns of every foreign key to season_teams, from
// the schema itself, so a table added later counts as a use too.
func seasonTeamRefs(ctx context.Context, q querier) ([]seasonTeamRef, error) {
	rows, err := q.QueryContext(ctx, `SELECT m.name, p.id, p."from", p."to" FROM sqlite_master m, pragma_foreign_key_list(m.name) p
		WHERE m.type = 'table' AND p."table" = 'season_teams' AND m.name <> 'transition_fixture_entries' ORDER BY m.name, p.id, p.seq`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type key struct {
		table string
		id    int
	}
	byKey := map[key]*seasonTeamRef{}
	var order []key
	for rows.Next() {
		var k key
		var from, to string
		if err := rows.Scan(&k.table, &k.id, &from, &to); err != nil {
			return nil, err
		}
		r, ok := byKey[k]
		if !ok {
			r = &seasonTeamRef{table: k.table}
			byKey[k] = r
			order = append(order, k)
		}
		switch to {
		case "season_id":
			r.season = from
		case "team_id":
			r.team = from
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]seasonTeamRef, 0, len(order))
	for _, k := range order {
		r := byKey[k]
		if r.season == "" || r.team == "" {
			return nil, fmt.Errorf("foreign key %d of %s to season_teams lacks season or team", k.id, k.table)
		}
		out = append(out, *r)
	}
	return out, nil
}
