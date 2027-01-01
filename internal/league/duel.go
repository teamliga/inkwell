package league

import (
	"errors"
	"fmt"
)

// Side is one team of a duel, or SideNone for a draw or no one.
type Side string

const (
	SideNone Side = ""
	SideA    Side = "a"
	SideB    Side = "b"
)

func (s Side) other() Side {
	switch s {
	case SideA:
		return SideB
	case SideB:
		return SideA
	}
	return SideNone
}

const (
	DuelTables      = 4
	gamesToWinTable = 2
)

// TableResult is one Bo3 match of a DACH 2027 duel (§4.1, §5.1). Winner is
// TableWinner of its games unless a side forfeited.
// GamesA and GamesB are the games actually played. Forfeit is the side that
// conceded or forfeited the table; the other side wins it.
type TableResult struct {
	GamesA  int  `json:"gamesA"`
	GamesB  int  `json:"gamesB"`
	Winner  Side `json:"winner"`
	Forfeit Side `json:"forfeit,omitempty"`
}

// ScoredGames is what the table adds to the duel's game totals. A conceded or
// forfeited table counts two games in total for the winner while the conceding
// side keeps the games it won (season-4.md, provisional), so the score is 2–0
// or 2–1 and no game is invented for the individual record.
func (t TableResult) ScoredGames() (a, b int) {
	switch t.Forfeit {
	case SideA:
		return t.GamesA, gamesToWinTable
	case SideB:
		return gamesToWinTable, t.GamesB
	}
	return t.GamesA, t.GamesB
}

// Duel is a DACH 2027 team duel: four tables, or none when NoShow did not turn up
// and loses the duel (§5.1). Captain deciders of knockout duels are not tables.
type Duel struct {
	TeamA, TeamB string
	Tables       []TableResult
	NoShow       Side
}

var ErrInvalidDuel = errors.New("invalid duel")

func (t TableResult) validate() error {
	if t.GamesA < 0 || t.GamesB < 0 || t.GamesA > gamesToWinTable || t.GamesB > gamesToWinTable {
		return fmt.Errorf("%w: games %d–%d out of Bo3 range", ErrInvalidDuel, t.GamesA, t.GamesB)
	}
	switch t.Forfeit {
	case SideNone:
	case SideA, SideB:
		if t.Winner != t.Forfeit.other() || t.GamesA >= gamesToWinTable || t.GamesB >= gamesToWinTable {
			return fmt.Errorf("%w: forfeit by %s with winner %q at %d–%d", ErrInvalidDuel, t.Forfeit, t.Winner, t.GamesA, t.GamesB)
		}
		return nil
	default:
		return fmt.Errorf("%w: forfeit %q", ErrInvalidDuel, t.Forfeit)
	}
	switch t.Winner {
	case SideA, SideB:
		if t.Winner != TableWinner(t.GamesA, t.GamesB) {
			return fmt.Errorf("%w: %s wins at %d–%d", ErrInvalidDuel, t.Winner, t.GamesA, t.GamesB)
		}
	case SideNone:
		// A draw at 1–0 is no longer written; results from before 1–0 on
		// time was a win keep it.
		if t.GamesA >= gamesToWinTable || t.GamesB >= gamesToWinTable {
			return fmt.Errorf("%w: draw at %d–%d", ErrInvalidDuel, t.GamesA, t.GamesB)
		}
	default:
		return fmt.Errorf("%w: winner %q", ErrInvalidDuel, t.Winner)
	}
	return nil
}

// TableWinner is who wins a finished Bo3: ahead on games, also at 1–0 when the
// time ran out, as in the official tournament rules. Level is a draw (SideNone).
func TableWinner(gamesA, gamesB int) Side { return leader(gamesA, gamesB) }

func leader(a, b int) Side {
	switch {
	case a > b:
		return SideA
	case b > a:
		return SideB
	}
	return SideNone
}

// DuelScore is a played duel's outcome. Winner is SideNone for a draw.
type DuelScore struct {
	TablesA, TablesB int
	DrawnTables      int
	GamesA, GamesB   int
	Winner           Side
	PointsA, PointsB int
}

// ScoreDuel decides a played duel by tables won (draws score nothing), then games
// won, else a draw, and awards 3/1/0 (§5.1–5.3). A no-show duel has no score of its
// own: see NoShowScore.
func ScoreDuel(d Duel) (DuelScore, error) {
	if d.TeamA == "" || d.TeamB == "" || d.TeamA == d.TeamB {
		return DuelScore{}, fmt.Errorf("%w: teams %q and %q", ErrInvalidDuel, d.TeamA, d.TeamB)
	}
	if d.NoShow != SideNone {
		return DuelScore{}, fmt.Errorf("%w: no-show duel has no table score", ErrInvalidDuel)
	}
	if len(d.Tables) != DuelTables {
		return DuelScore{}, fmt.Errorf("%w: %d tables, want %d", ErrInvalidDuel, len(d.Tables), DuelTables)
	}
	var s DuelScore
	for _, t := range d.Tables {
		if err := t.validate(); err != nil {
			return DuelScore{}, err
		}
		a, b := t.ScoredGames()
		s.GamesA += a
		s.GamesB += b
		switch t.Winner {
		case SideA:
			s.TablesA++
		case SideB:
			s.TablesB++
		default:
			s.DrawnTables++
		}
	}
	if s.Winner = leader(s.TablesA, s.TablesB); s.Winner == SideNone {
		s.Winner = leader(s.GamesA, s.GamesB)
	}
	switch s.Winner {
	case SideA:
		s.PointsA = 3
	case SideB:
		s.PointsB = 3
	default:
		s.PointsA, s.PointsB = 1, 1
	}
	return s, nil
}

// NoShowScore is what a no-show duel counts towards the present team's match and
// game differential, on top of the 3 points. It is a team result only: a no-show
// has no tables, so no individual results and no ELO.
type NoShowScore struct {
	Tables, Games int
}

// SeasonFourNoShow is the league's Season 4 decision for a single-team no-show:
// the present team wins 4–0 in matches and 8–0 in games (season-4.md).
var SeasonFourNoShow = NoShowScore{Tables: DuelTables, Games: DuelTables * gamesToWinTable}

// DACH2027Policy holds the league decisions the concept leaves open. A nil field is
// undecided: inputs that need it fail with ErrPolicyUndefined instead of guessing.
// DefaultDACH2027Policy is what the league has decided so far.
type DACH2027Policy struct {
	NoShow *NoShowScore
}

func DefaultDACH2027Policy() DACH2027Policy {
	n := SeasonFourNoShow
	return DACH2027Policy{NoShow: &n}
}

func (p DACH2027Policy) validate() error {
	if n := p.NoShow; n != nil {
		if n.Tables < 0 || n.Tables > DuelTables || n.Games < 0 || n.Games > DuelTables*gamesToWinTable || n.Games < n.Tables*gamesToWinTable {
			return fmt.Errorf("%w: no-show score %+v", ErrInvalidDuel, *n)
		}
	}
	return nil
}

var ErrCaptainDeciderNeeded = errors.New("level after tables and games: captain decider needed")

var ErrOfficialRulingNeeded = errors.New("level relegation duel: official ruling needed")

// RelegationDuelWinner leaves tied results for an audited league ruling.
func RelegationDuelWinner(d Duel) (Side, error) {
	winner, err := regulationWinner(d)
	if err == nil && winner == SideNone {
		return SideNone, ErrOfficialRulingNeeded
	}
	return winner, err
}

func regulationWinner(d Duel) (Side, error) {
	if d.NoShow == SideA || d.NoShow == SideB {
		if len(d.Tables) != 0 {
			return SideNone, fmt.Errorf("%w: no-show duel with tables", ErrInvalidDuel)
		}
		return d.NoShow.other(), nil
	}
	s, err := ScoreDuel(d)
	if err != nil {
		return SideNone, err
	}
	return s.Winner, nil
}

// ChampionshipDuelWinner applies the captain Bo1 only in semifinals and the final.
func ChampionshipDuelWinner(d Duel, captain Side) (Side, error) {
	winner, err := regulationWinner(d)
	if err != nil {
		return SideNone, err
	}
	if winner != SideNone {
		if captain != SideNone {
			return SideNone, fmt.Errorf("%w: captain decider in a decided duel", ErrInvalidDuel)
		}
		return winner, nil
	}
	switch captain {
	case SideA, SideB:
		return captain, nil
	case SideNone:
		return SideNone, ErrCaptainDeciderNeeded
	}
	return SideNone, fmt.Errorf("%w: captain %q", ErrInvalidDuel, captain)
}
