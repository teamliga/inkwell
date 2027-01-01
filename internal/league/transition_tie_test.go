package league

import (
	"errors"
	"strings"
	"testing"
)

func TestTieDecide(t *testing.T) {
	tie := RelegationTie{ID: TieDivision1Division2, Upper: Placement{LevelDivision1, 10, "a10"}, Lower: Placement{LevelDivision2, 3, "b3"}}
	rule := func(w string) *TieRuling { return &TieRuling{Winner: w, Reason: "Ratsbeschluss vom 7.2."} }
	for name, tc := range map[string]struct {
		score  TieScore
		ruling *TieRuling
		winner string
		ruled  bool
		err    error
	}{
		"upper on tables":            {TieScore{3, 1, 6, 3, ""}, nil, "a10", false, nil},
		"lower on tables":            {TieScore{1, 2, 4, 5, ""}, nil, "b3", false, nil},
		"tables level, upper games":  {TieScore{2, 2, 5, 4, ""}, nil, "a10", false, nil},
		"tables level, lower games":  {TieScore{1, 1, 3, 4, ""}, nil, "b3", false, nil},
		"all drawn, no ruling":       {TieScore{0, 0, 2, 2, ""}, nil, "", false, ErrTieLevel},
		"level, no ruling":           {TieScore{2, 2, 5, 5, ""}, nil, "", false, ErrTieLevel},
		"level, ruled for lower":     {TieScore{2, 2, 5, 5, ""}, rule("b3"), "b3", true, nil},
		"level, ruled for upper":     {TieScore{0, 0, 0, 0, ""}, rule("a10"), "a10", true, nil},
		"level, ruled for outsider":  {TieScore{2, 2, 5, 5, ""}, rule("q5"), "", false, ErrInvalidTie},
		"level, ruling without text": {TieScore{2, 2, 5, 5, ""}, &TieRuling{Winner: "b3", Reason: "  "}, "", false, ErrInvalidTie},
		"level, ruling too long":     {TieScore{2, 2, 5, 5, ""}, &TieRuling{Winner: "b3", Reason: strings.Repeat("x", MaxRulingLength+1)}, "", false, ErrInvalidTie},
		"decided, ruling refused":    {TieScore{3, 1, 6, 3, ""}, rule("b3"), "", false, ErrTieDecided},
		"upper no-show":              {TieScore{NoShow: "a10"}, nil, "b3", false, nil},
		"lower no-show":              {TieScore{NoShow: "b3"}, nil, "a10", false, nil},
		"no-show with games":         {TieScore{0, 1, 0, 2, "a10"}, nil, "", false, ErrInvalidTie},
		"no-show of outsider":        {TieScore{NoShow: "q5"}, nil, "", false, ErrInvalidTie},
		"no-show with ruling":        {TieScore{NoShow: "a10"}, rule("a10"), "", false, ErrTieDecided},
		"five tables":                {TieScore{3, 2, 6, 4, ""}, nil, "", false, ErrInvalidTie},
		"negative":                   {TieScore{-1, 0, 0, 0, ""}, nil, "", false, ErrInvalidTie},
		"too few games for tables":   {TieScore{3, 0, 2, 0, ""}, nil, "", false, ErrInvalidTie},
		"a table won 1–0 on time":    {TieScore{2, 1, 3, 2, ""}, nil, "a10", false, nil},
		"too many games for tables":  {TieScore{0, 0, 5, 0, ""}, nil, "", false, ErrInvalidTie},
		"sweep":                      {TieScore{4, 0, 8, 0, ""}, nil, "a10", false, nil},
		"max games without a table":  {TieScore{0, 1, 3, 3, ""}, nil, "b3", false, nil},
	} {
		w, ruled, err := tie.Decide(tc.score, tc.ruling)
		if w != tc.winner || ruled != tc.ruled || !errors.Is(err, tc.err) || (tc.err == nil) != (err == nil) {
			t.Errorf("%s: = %q, %v, %v; want %q, %v, %v", name, w, ruled, err, tc.winner, tc.ruled, tc.err)
		}
	}
}

func TestCheckTransitionTables(t *testing.T) {
	tied := rows("b", 10)
	tied[3].Rank = 3
	tiedBelow := rows("b", 10)
	tiedBelow[5].Rank = 5
	for name, tc := range map[string]struct {
		d1, d2 []StandingRow
		err    error
	}{
		"ok":           {rows("a", 10), rows("b", 10), nil},
		"tie at #3/#4": {rows("a", 10), tied, ErrAmbiguousPosition},
		"tie at #5/#6": {rows("a", 10), tiedBelow, nil},
		"short":        {rows("a", 9), rows("b", 10), ErrInvalidTransition},
		"twelve teams": {rows("a", 12), rows("b", 12), ErrInvalidTransition},
	} {
		err := CheckTransitionTables(TransitionExpansion2027, tc.d1, tc.d2)
		if !errors.Is(err, tc.err) || (tc.err == nil) != (err == nil) {
			t.Errorf("%s: %v, want %v", name, err, tc.err)
		}
	}
	if TransitionExpansion2027.QualifierPlaces() != 5 || TransitionRegular.QualifierPlaces() != 3 ||
		TransitionExpansion2027.TeamsPerDivision() != 10 || TransitionRegular.TeamsPerDivision() != 12 {
		t.Error("spec sizes")
	}
}
