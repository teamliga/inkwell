package league

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

func (k TransitionKind) QualifierPlaces() int { return transitionSpecs[k].qualifiers }

func (k TransitionKind) TeamsPerDivision() int { return transitionSpecs[k].teams }

// CheckTransitionTables refuses frozen tables PreviewTransition would refuse
// whatever the qualifier ranking: a wrong size or a shared rank at a cut.
func CheckTransitionTables(kind TransitionKind, div1, div2 []StandingRow) error {
	spec, ok := transitionSpecs[kind]
	if !ok {
		return fmt.Errorf("%w: kind %q", ErrInvalidTransition, kind)
	}
	if len(div1) != spec.teams || len(div2) != spec.teams {
		return fmt.Errorf("%w: divisions of %d and %d teams, want %d", ErrInvalidTransition, len(div1), len(div2), spec.teams)
	}
	if err := checkCuts(LevelDivision1, div1, spec.div1Stay[1], spec.div1Tie); err != nil {
		return err
	}
	return checkCuts(LevelDivision2, div2, spec.div2Up[1], spec.div2TieUp, spec.div2Stay[1], spec.div2Tie)
}

// TieScore is a relegation tie's totals, Upper's first. NoShow is the slug of a
// team that did not turn up and so lost; its tables and games stay zero.
type TieScore struct {
	TablesUpper int    `json:"tablesUpper"`
	TablesLower int    `json:"tablesLower"`
	GamesUpper  int    `json:"gamesUpper"`
	GamesLower  int    `json:"gamesLower"`
	NoShow      string `json:"noShow,omitempty"`
}

// TieRuling is a league official's decision of a tie level on tables and games.
// The concept prescribes no decider for the relegation ties (season-4.md §3), so
// there is no captain Bo1 here.
type TieRuling struct {
	Winner string `json:"winner"`
	Reason string `json:"reason"`
}

const MaxRulingLength = 2000

var (
	ErrTieLevel   = errors.New("relegation tie level on tables and games: a league official's ruling decides it")
	ErrTieDecided = errors.New("relegation tie decided by its result: no ruling")
	ErrInvalidTie = errors.New("invalid relegation tie result")
)

// Decide is the tie's winner: the no-show's opponent, else more tables won, else
// more games won, else the official ruling. ruled says the ruling decided it.
func (t RelegationTie) Decide(s TieScore, ruling *TieRuling) (winner string, ruled bool, err error) {
	upper, lower := t.Upper.Team, t.Lower.Team
	if s.NoShow != "" {
		if s.TablesUpper|s.TablesLower|s.GamesUpper|s.GamesLower != 0 {
			return "", false, fmt.Errorf("%w: no-show with tables or games", ErrInvalidTie)
		}
		if ruling != nil {
			return "", false, ErrTieDecided
		}
		switch s.NoShow {
		case upper:
			return lower, false, nil
		case lower:
			return upper, false, nil
		}
		return "", false, fmt.Errorf("%w: %s did not play tie %s", ErrInvalidTie, s.NoShow, t.ID)
	}
	if err := s.validate(); err != nil {
		return "", false, err
	}
	switch {
	case s.TablesUpper != s.TablesLower:
		winner = upper
		if s.TablesLower > s.TablesUpper {
			winner = lower
		}
	case s.GamesUpper != s.GamesLower:
		winner = upper
		if s.GamesLower > s.GamesUpper {
			winner = lower
		}
	}
	if winner != "" {
		if ruling != nil {
			return "", false, ErrTieDecided
		}
		return winner, false, nil
	}
	if ruling == nil {
		return "", false, ErrTieLevel
	}
	reason := strings.TrimSpace(ruling.Reason)
	if reason == "" || utf8.RuneCountInString(reason) > MaxRulingLength {
		return "", false, fmt.Errorf("%w: ruling needs a reason of 1–%d characters", ErrInvalidTie, MaxRulingLength)
	}
	if ruling.Winner != upper && ruling.Winner != lower {
		return "", false, fmt.Errorf("%w: %s did not play tie %s", ErrInvalidTie, ruling.Winner, t.ID)
	}
	return ruling.Winner, true, nil
}

// validate keeps the totals within what four Bo3 tables can produce: a team wins
// a table with two games, or with one when the time ran out, and takes at most
// one in a table it does not win.
func (s TieScore) validate() error {
	tu, tl, gu, gl := s.TablesUpper, s.TablesLower, s.GamesUpper, s.GamesLower
	if tu < 0 || tl < 0 || gu < 0 || gl < 0 || tu+tl > DuelTables {
		return fmt.Errorf("%w: tables %d–%d", ErrInvalidTie, tu, tl)
	}
	if gu < tu || gl < tl ||
		gu > tu*gamesToWinTable+DuelTables-tu || gl > tl*gamesToWinTable+DuelTables-tl {
		return fmt.Errorf("%w: games %d–%d with tables %d–%d", ErrInvalidTie, gu, gl, tu, tl)
	}
	return nil
}
