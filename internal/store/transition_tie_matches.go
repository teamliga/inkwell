package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"inkwell/internal/league"
)

// A relegation tie may be played as a match: a dach2027 relegation duel, or a
// legacy relegation match, between the tie's two teams: in the source season
// (where the qualifier team is entered for it), or the duel
// CreateTransitionFixture created for the tie in the target season, so it
// counts toward that season's ratings and rosters (transition_fixtures).
// Another relegation-stage match of the target season is not the tie's. Nor is
// one of a dach2027 source season: its relegation duels decided the entry
// into that season. Its published result is then the tie's only source:
// what an admin enters is checked against it, a dach2027 duel's totals and
// official ruling are taken from its current revision, and PublishTransition
// checks every tie again in its own transaction, so a result reopened,
// corrected or still awaiting its ruling can't reach next season's divisions.
// A tie without a match is entered by hand as before.

var (
	ErrTieMatchInvalid   = errors.New("inconsistent relegation result")
	ErrTieMatchOpen      = errors.New("the relegation tie's match has no current result")
	ErrTieMatchRuling    = errors.New("the relegation tie's match awaits a league official's ruling")
	ErrTieMatchMismatch  = errors.New("the entered result differs from the published result of the tie's match")
	ErrTieMatchStale     = errors.New("the result of the tie's match changed after the tie was recorded")
	ErrTieMatchAmbiguous = errors.New("more than one match plays the relegation tie")
	ErrTieMatchTeams     = errors.New("a dach2027 or target season relegation match pairs other teams than the tie")
	ErrNoTieMatch        = errors.New("no dach2027 match plays the relegation tie")
)

var tieStages = map[string]string{
	league.TieDivision1Division2: "div1_relegation",
	league.TieDivision2Qualifier: "qualifier_relegation",
}

type tieMatch struct {
	id       int64
	format   league.CompetitionFormat
	upperIsA bool
}

// tieOfficial is what the tie's match decided. score is set only for a
// dach2027 duel; a legacy match's totals don't fit four Bo3 tables.
type tieOfficial struct {
	match    tieMatch
	revision int
	score    *league.TieScore
	winner   string
	ruling   string
}

func findTieMatch(ctx context.Context, q querier, t TransitionAdmin, tie TransitionTie) (*tieMatch, error) {
	upper, lower := t.teams[tie.Upper.Team].ID, t.teams[tie.Lower.Team].ID
	rows, err := q.QueryContext(ctx, `SELECT id, competition_format, season_id, team_a, team_b FROM matches
		WHERE stage = ?1 AND CASE season_id
		      WHEN ?3 THEN EXISTS (SELECT 1 FROM transition_fixtures f WHERE f.match_id = matches.id AND f.season_id = ?3)
		      WHEN ?2 THEN (SELECT competition_format FROM seasons WHERE id = ?2) = 'legacy'
		                   AND NOT EXISTS (SELECT 1 FROM transition_fixtures f WHERE f.match_id = matches.id)
		      ELSE 0 END ORDER BY id`, tieStages[tie.ID], t.From.ID, t.To.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []tieMatch
	var stray int64
	for rows.Next() {
		var m tieMatch
		var format string
		var season, a, b int64
		if err := rows.Scan(&m.id, &format, &season, &a, &b); err != nil {
			return nil, err
		}
		if m.format, err = league.ParseCompetitionFormat(format); err != nil {
			return nil, err
		}
		switch {
		case a == upper && b == lower, a == lower && b == upper:
			m.upperIsA = a == upper
			found = append(found, m)
		case season == t.To.ID:
			stray = m.id
		case m.format == league.FormatDACH2027:
			return nil, fmt.Errorf("%w: match %d, tie %s", ErrTieMatchTeams, m.id, tie.ID)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if stray != 0 {
		started, err := fixtureStarted(ctx, q, stray)
		if err != nil {
			return nil, err
		}
		if started {
			return nil, fmt.Errorf("%w: match %d, tie %s", ErrTieFixturePlayedTeams, stray, tie.ID)
		}
		return nil, fmt.Errorf("%w: match %d, tie %s", ErrTieFixtureStray, stray, tie.ID)
	}
	switch len(found) {
	case 0:
		return nil, nil
	case 1:
		return &found[0], nil
	}
	return nil, fmt.Errorf("%w: tie %s", ErrTieMatchAmbiguous, tie.ID)
}

func tieOfficialResult(ctx context.Context, q querier, t TransitionAdmin, tie TransitionTie, m tieMatch) (tieOfficial, error) {
	off := tieOfficial{match: m}
	side := func(s string) string {
		if (s == "a") == m.upperIsA {
			return tie.Upper.Team
		}
		return tie.Lower.Team
	}
	if m.format != league.FormatDACH2027 {
		var open bool
		var a, b int
		err := q.QueryRowContext(ctx, `SELECT NOT m.has_result AND m.score_a IS NULL,
			COALESCE(m.score_a, (SELECT COUNT(*) FROM games g WHERE g.match_id = m.id AND g.winner = 'a')),
			COALESCE(m.score_b, (SELECT COUNT(*) FROM games g WHERE g.match_id = m.id AND g.winner = 'b'))
			FROM matches m WHERE m.id = ?`, m.id).Scan(&open, &a, &b)
		if err != nil {
			return off, err
		}
		w := league.KnockoutWinner(a, b)
		if open || w == "" {
			return off, fmt.Errorf("%w: match %d", ErrTieMatchOpen, m.id)
		}
		off.winner = side(w)
		return off, nil
	}

	var tablesA, tablesB, gamesA, gamesB int
	var noShow, winner, note sql.NullString
	var decided DachDecision
	err := q.QueryRowContext(ctx, `SELECT revision, tables_a, tables_b, games_a, games_b, no_show, winner, decided_by, ruling_note
		FROM dach_results WHERE match_id = ? AND superseded_at IS NULL`, m.id).
		Scan(&off.revision, &tablesA, &tablesB, &gamesA, &gamesB, &noShow, &winner, &decided, &note)
	if errors.Is(err, sql.ErrNoRows) {
		return off, fmt.Errorf("%w: match %d", ErrTieMatchOpen, m.id)
	}
	if err != nil {
		return off, err
	}
	if decided == DachPendingRuling {
		return off, fmt.Errorf("%w: match %d revision %d", ErrTieMatchRuling, m.id, off.revision)
	}
	if !winner.Valid {
		return off, fmt.Errorf("%w: match %d revision %d: relegation duel without a winner (%s)", ErrTieMatchInvalid, m.id, off.revision, decided)
	}
	score := league.TieScore{TablesUpper: tablesA, TablesLower: tablesB, GamesUpper: gamesA, GamesLower: gamesB}
	if !m.upperIsA {
		score = league.TieScore{TablesUpper: tablesB, TablesLower: tablesA, GamesUpper: gamesB, GamesLower: gamesA}
	}
	if noShow.Valid {
		score.NoShow = side(noShow.String)
	}
	off.score, off.winner = &score, side(winner.String)
	var ruling *league.TieRuling
	if decided == DachByRuling {
		off.ruling = strings.TrimSpace(note.String)
		ruling = &league.TieRuling{Winner: off.winner, Reason: off.ruling}
	}
	// A revision published before conceded tables counted two games for the
	// winner can store totals Decide refuses as invalid; the duel's own scoring
	// decided it, by the same order.
	if w, _, err := tie.Decide(score, ruling); err == nil && w != off.winner {
		return off, fmt.Errorf("%w: match %d revision %d: the duel's winner %s differs from the tie's %s", ErrTieMatchInvalid, m.id, off.revision, off.winner, w)
	} else if err != nil && !errors.Is(err, league.ErrInvalidTie) {
		return off, fmt.Errorf("%w: match %d revision %d: %w", ErrTieMatchInvalid, m.id, off.revision, err)
	}
	return off, nil
}

func (off tieOfficial) agrees(tie TransitionTie) bool {
	return tie.Recorded && off.winner == tie.Winner &&
		(off.score == nil || (*off.score == tie.Score && sameRuling(off.ruling, tie.Ruling)))
}

// sameRuling compares a duel's ruling with the transition's copy; the prune
// can have emptied one before the other.
func sameRuling(a, b string) bool {
	return a == b || a != "" && b != "" && (a == PrunedText || b == PrunedText)
}

// tieDecision is a tie's result as RecordTransitionTie stores it.
type tieDecision struct {
	score  league.TieScore
	winner string
	// The ruling's reason, trimmed, when a ruling decided the tie.
	reason *string
	audit  map[string]any
}

// decideTransitionTie decides a tie from what the admin entered: by hand when
// no match plays it, otherwise only if it agrees with the match's current
// result, whose totals and ruling are then stored.
func decideTransitionTie(ctx context.Context, q querier, t TransitionAdmin, tie TransitionTie,
	score league.TieScore, ruling *league.TieRuling) (tieDecision, error) {
	d := tieDecision{score: score, audit: map[string]any{"source": "manual"}}
	m, err := findTieMatch(ctx, q, t, tie)
	if err != nil {
		return d, err
	}
	if m == nil || m.format != league.FormatDACH2027 {
		winner, ruled, err := tie.Decide(score, ruling)
		if err != nil {
			return d, err
		}
		d.winner = winner
		if ruled {
			r := strings.TrimSpace(ruling.Reason)
			d.reason = &r
		}
		if m == nil {
			return d, nil
		}
		off, err := tieOfficialResult(ctx, q, t, tie, *m)
		if err != nil {
			return d, err
		}
		if off.winner != winner {
			return d, fmt.Errorf("%w: match %d was won by %s", ErrTieMatchMismatch, m.id, off.winner)
		}
		d.audit = map[string]any{"source": "legacy_match", "match": m.id}
		return d, nil
	}

	off, err := tieOfficialResult(ctx, q, t, tie, *m)
	if err != nil {
		return d, err
	}
	switch {
	case score != *off.score:
		return d, fmt.Errorf("%w: match %d revision %d", ErrTieMatchMismatch, m.id, off.revision)
	case ruling != nil && (off.ruling == "" || ruling.Winner != off.winner):
		return d, fmt.Errorf("%w: match %d revision %d is not ruled for %s", ErrTieMatchMismatch, m.id, off.revision, ruling.Winner)
	}
	d.winner = off.winner
	if off.ruling != "" {
		d.reason = &off.ruling
	}
	d.audit = map[string]any{"source": "match", "match": m.id, "revision": off.revision}
	return d, nil
}

// checkTransitionTieMatches refuses a publication while any recorded tie no
// longer agrees with the current result of the match that plays it.
func checkTransitionTieMatches(ctx context.Context, q querier, t TransitionAdmin) error {
	for _, tie := range t.Ties {
		m, err := findTieMatch(ctx, q, t, tie)
		if err != nil {
			return err
		}
		if m == nil {
			continue
		}
		off, err := tieOfficialResult(ctx, q, t, tie, *m)
		if err != nil {
			return fmt.Errorf("%w: tie %s: %w", ErrTieMatchStale, tie.ID, err)
		}
		if !off.agrees(tie) {
			return fmt.Errorf("%w: tie %s, match %d", ErrTieMatchStale, tie.ID, m.id)
		}
	}
	return nil
}

// SyncTransitionTie records a tie from the current result of the dach2027
// duel that plays it, its official ruling included.
func (s *Store) SyncTransitionTie(ctx context.Context, id int64, tieID string, by *int64) error {
	t, err := s.Transition(ctx, id)
	if err != nil {
		return err
	}
	switch {
	case t.Published != nil:
		return ErrTransitionPublished
	case slices.Contains(t.Blockers, BlockAmbiguous):
		return ErrTransitionAmbiguous
	case t.Preview == nil:
		return ErrQualifierNotFinal
	}
	i := slices.IndexFunc(t.Ties, func(tie TransitionTie) bool { return tie.ID == tieID })
	if i < 0 {
		return ErrUnknownTie
	}
	m, err := findTieMatch(ctx, s.db, t, t.Ties[i])
	if err != nil {
		return err
	}
	if m == nil || m.format != league.FormatDACH2027 {
		return ErrNoTieMatch
	}
	off, err := tieOfficialResult(ctx, s.db, t, t.Ties[i], *m)
	if err != nil {
		return err
	}
	var ruling *league.TieRuling
	if off.ruling != "" {
		ruling = &league.TieRuling{Winner: off.winner, Reason: off.ruling}
	}
	// RecordTransitionTie checks the result against the match again in its own
	// transaction, so a correction in between is refused, not recorded.
	return s.RecordTransitionTie(ctx, id, tieID, *off.score, ruling, by)
}

// TransitionTieMatch is the match that plays a relegation tie, as the
// transition page shows it.
type TransitionTieMatch struct {
	TieID    string
	MatchID  int64
	Format   league.CompetitionFormat
	Revision int
	UpperIsA bool
	// nil when the match's result can be recorded or is; otherwise why not:
	// ErrTieMatchOpen or ErrTieMatchRuling, or ErrTieMatchAmbiguous or
	// ErrTieMatchTeams, which leave MatchID zero.
	Waiting error
	// The recorded tie differs from the match's current result.
	Stale bool
}

// TransitionTieMatches are the matches that play the transition's ties; a tie
// entered by hand has none.
func (s *Store) TransitionTieMatches(ctx context.Context, id int64) ([]TransitionTieMatch, error) {
	t, err := s.Transition(ctx, id)
	if err != nil {
		return nil, err
	}
	var out []TransitionTieMatch
	for _, tie := range t.Ties {
		m, err := findTieMatch(ctx, s.db, t, tie)
		if errors.Is(err, ErrTieMatchAmbiguous) || errors.Is(err, ErrTieMatchTeams) {
			out = append(out, TransitionTieMatch{TieID: tie.ID, Waiting: err, Stale: t.Published == nil && tie.Recorded})
			continue
		}
		if err != nil {
			return nil, err
		}
		if m == nil {
			continue
		}
		tm := TransitionTieMatch{TieID: tie.ID, MatchID: m.id, Format: m.format, UpperIsA: m.upperIsA}
		off, err := tieOfficialResult(ctx, s.db, t, tie, *m)
		tm.Revision = off.revision
		switch {
		case errors.Is(err, ErrTieMatchOpen), errors.Is(err, ErrTieMatchRuling), errors.Is(err, ErrTieMatchInvalid):
			tm.Waiting, tm.Stale = err, tie.Recorded
		case err != nil:
			return nil, err
		default:
			tm.Stale = tie.Recorded && !off.agrees(tie)
		}
		if t.Published != nil {
			tm.Stale = false
		}
		out = append(out, tm)
	}
	return out, nil
}

// RuleTransitionTie records a league official's ruling on the current revision
// of the level dach2027 duel that plays a tie, for winner, a team slug of the
// tie. The tie itself follows with SyncTransitionTie.
func (s *Store) RuleTransitionTie(ctx context.Context, id int64, tieID string, revision int, winner, note string, by int64) error {
	t, err := s.Transition(ctx, id)
	if err != nil {
		return err
	}
	switch {
	case t.Published != nil:
		return ErrTransitionPublished
	case t.Preview == nil:
		return ErrQualifierNotFinal
	}
	i := slices.IndexFunc(t.Ties, func(tie TransitionTie) bool { return tie.ID == tieID })
	if i < 0 {
		return ErrUnknownTie
	}
	tie := t.Ties[i]
	m, err := findTieMatch(ctx, s.db, t, tie)
	if err != nil {
		return err
	}
	if m == nil || m.format != league.FormatDACH2027 {
		return ErrNoTieMatch
	}
	if winner != tie.Upper.Team && winner != tie.Lower.Team {
		return invalid("the ruling's winner %q plays no part in tie %s", winner, tie.ID)
	}
	side := "b"
	if (winner == tie.Upper.Team) == m.upperIsA {
		side = "a"
	}
	_, err = s.RecordDachRuling(ctx, m.id, revision, DachRuling{Winner: side, Note: note, By: by})
	return err
}
