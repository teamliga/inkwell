package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"inkwell/internal/elo"
)

var qualiNow = time.Date(2027, 2, 6, 14, 0, 0, 0, time.UTC)

func qt(table int, status elo.Status, a, b int64, ga, gb int, winner elo.Outcome) QualifierBo3Table {
	return QualifierBo3Table{Table: table, Kind: elo.KindTable, Status: status, PlayerA: a, PlayerB: b,
		GamesA: ga, GamesB: gb, Winner: winner}
}

func rate(t *testing.T, s *Store) []elo.Game {
	t.Helper()
	rows, err := s.DachQualifierEloTables(context.Background(), 4, s)
	if err != nil {
		t.Fatal(err)
	}
	games, _, err := elo.PlanBo3(rows)
	if err != nil {
		t.Fatal(err)
	}
	return games
}

func TestQualifierBo3sMissingAreSignalled(t *testing.T) {
	s := qualifierRatingStore(t)
	_, err := s.DachQualifierEloTables(context.Background(), 4, s)
	var missing *QualifierBo3sMissingError
	if !errors.As(err, &missing) || !slices.Equal(missing.Pairings, []int64{1}) {
		t.Fatalf("err = %v, want pairing 1 missing", err)
	}
	if !errors.Is(err, ErrQualifierBo3sMissing) || !errors.Is(err, ErrQualifierBo3sUnavailable) {
		t.Fatalf("err = %v: want both ErrQualifierBo3sMissing and ErrQualifierBo3sUnavailable", err)
	}
	if rows, err := s.DachQualifierEloTables(context.Background(), 5, s); err != nil || len(rows) != 0 {
		t.Fatalf("season without a qualifier: %v, %v", rows, err)
	}
}

func TestQualifierBo3sSubmitAndCorrect(t *testing.T) {
	s := qualifierRatingStore(t)
	ctx := context.Background()
	first := QualifierBo3Entry{Tournament: 7, Pairing: 1, Tables: []QualifierBo3Table{
		qt(2, elo.StatusCompleted, 12, 22, 0, 1, elo.OutcomeB),
		qt(1, elo.StatusCompleted, 11, 21, 2, 1, elo.OutcomeA),
	}}
	rev, created, err := s.SubmitQualifierBo3s(ctx, first, nil, qualiNow)
	if err != nil || rev != 1 || !created {
		t.Fatalf("first entry: %d, %v, %v", rev, created, err)
	}
	if action, target, detail := lastAudit(t, s); action != "quali.bo3s" || target != "Crows – Bears (Runde 1)" || !strings.Contains(detail, `"revision":1`) {
		t.Fatalf("audit %q %q %q", action, target, detail)
	}
	if got, want := rate(t, s), []elo.Game{{A: 11, B: 21, Score: 1}, {A: 12, B: 22, Score: 0}}; !slices.Equal(got, want) {
		t.Fatalf("games %v, want %v", got, want)
	}

	// The same request again, e.g. a double click: nothing new.
	if rev, created, err := s.SubmitQualifierBo3s(ctx, first, nil, qualiNow); err != nil || rev != 1 || created {
		t.Fatalf("repeat: %d, %v, %v", rev, created, err)
	}

	correction := QualifierBo3Entry{Tournament: 7, Pairing: 1, BaseRevision: 1, Tables: []QualifierBo3Table{
		qt(1, elo.StatusCompleted, 11, 21, 0, 2, elo.OutcomeB),
	}}
	if _, _, err := s.SubmitQualifierBo3s(ctx, correction, nil, qualiNow); !errors.Is(err, ErrQualifierBo3ReasonRequired) {
		t.Fatalf("correction without reason: %v", err)
	}
	stale := correction
	stale.BaseRevision, stale.Reason = 0, "Ergebnis vertauscht"
	if _, _, err := s.SubmitQualifierBo3s(ctx, stale, nil, qualiNow); !errors.Is(err, ErrQualifierBo3Stale) {
		t.Fatalf("correction of an old revision: %v", err)
	}
	correction.Reason = "  Ergebnis vertauscht, Tisch 2 nie gespielt "
	if rev, created, err := s.SubmitQualifierBo3s(ctx, correction, nil, qualiNow); err != nil || rev != 2 || !created {
		t.Fatalf("correction: %d, %v, %v", rev, created, err)
	}
	// A concurrent correction of revision 1 loses.
	other := correction
	other.Tables = []QualifierBo3Table{qt(1, elo.StatusCompleted, 11, 21, 2, 0, elo.OutcomeA)}
	if _, _, err := s.SubmitQualifierBo3s(ctx, other, nil, qualiNow); !errors.Is(err, ErrQualifierBo3Stale) {
		t.Fatalf("concurrent correction: %v", err)
	}

	// Table 2 is gone from the rating, table 1 counts as corrected.
	if got, want := rate(t, s), []elo.Game{{A: 11, B: 21, Score: 0}}; !slices.Equal(got, want) {
		t.Fatalf("games after correction %v, want %v", got, want)
	}
	p, err := s.QualifierBo3s(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if p.Current() != 2 || *p.Revisions[1].Reason != "Ergebnis vertauscht, Tisch 2 nie gespielt" || len(p.Revisions[0].Tables) != 2 {
		t.Fatalf("pairing %+v", p)
	}
	if len(p.A.Roster) != 2 || p.B == nil || len(p.B.Roster) != 2 || *p.GamesA != 3 {
		t.Fatalf("sides %+v %+v", p.A, p.B)
	}
}

func TestQualifierBo3sUnconfirmedPairingIsNotRated(t *testing.T) {
	s := qualifierRatingStore(t)
	ctx := context.Background()
	for _, e := range []QualifierBo3Entry{
		{Tournament: 7, Pairing: 1, Tables: []QualifierBo3Table{qt(1, elo.StatusCompleted, 11, 21, 2, 0, elo.OutcomeA)}},
		{Tournament: 7, Pairing: 3, Tables: []QualifierBo3Table{qt(1, elo.StatusCompleted, 21, 11, 2, 0, elo.OutcomeA)}},
	} {
		if _, _, err := s.SubmitQualifierBo3s(ctx, e, nil, qualiNow); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := rate(t, s), []elo.Game{{A: 11, B: 21, Score: 1}}; !slices.Equal(got, want) {
		t.Fatalf("games %v, want %v", got, want)
	}
}

func TestQualifierBo3sForfeitsAreRecordedNotRated(t *testing.T) {
	s := qualifierRatingStore(t)
	forfeit := qt(1, elo.StatusForfeit, 11, 21, 1, 0, elo.OutcomeNone)
	forfeit.ForfeitBy = "b"
	noShow := qt(2, elo.StatusConceded, 0, 0, 0, 0, elo.OutcomeNone)
	noShow.ForfeitBy = "both"
	e := QualifierBo3Entry{Tournament: 7, Pairing: 1, Tables: []QualifierBo3Table{forfeit, noShow}}
	if _, _, err := s.SubmitQualifierBo3s(context.Background(), e, nil, qualiNow); err != nil {
		t.Fatal(err)
	}
	if got := rate(t, s); len(got) != 0 {
		t.Fatalf("games %v, want none", got)
	}
}

func TestQualifierBo3sRefusesMistakes(t *testing.T) {
	s := qualifierRatingStore(t)
	if _, err := s.db.Exec(`INSERT INTO t_pairings (id, tournament_id, round_no, table_no, a_participant, b_participant, status)
		VALUES (5, 7, 2, 2, 73, 71, 'pending')`); err != nil {
		t.Fatal(err)
	}
	ok := qt(1, elo.StatusCompleted, 11, 21, 2, 0, elo.OutcomeA)
	with := func(change func(*QualifierBo3Table)) []QualifierBo3Table {
		t := ok
		change(&t)
		return []QualifierBo3Table{t}
	}
	forfeitNoSide := qt(1, elo.StatusForfeit, 0, 0, 0, 0, elo.OutcomeNone)
	forfeitPlayed := qt(1, elo.StatusForfeit, 11, 0, 1, 0, elo.OutcomeNone)
	forfeitPlayed.ForfeitBy = "b"
	cases := map[string]struct {
		e    QualifierBo3Entry
		want error
	}{
		"unknown pairing":            {QualifierBo3Entry{Tournament: 7, Pairing: 99, Tables: []QualifierBo3Table{ok}}, ErrQualifierPairingNotFound},
		"other tournament":           {QualifierBo3Entry{Tournament: 8, Pairing: 1, Tables: []QualifierBo3Table{ok}}, ErrQualifierWrongTournament},
		"legacy tournament":          {QualifierBo3Entry{Tournament: 8, Pairing: 4, Tables: []QualifierBo3Table{ok}}, ErrQualifierNotRated},
		"bye":                        {QualifierBo3Entry{Tournament: 7, Pairing: 2, Tables: []QualifierBo3Table{ok}}, ErrQualifierBye},
		"not played yet":             {QualifierBo3Entry{Tournament: 7, Pairing: 5, Tables: []QualifierBo3Table{ok}}, ErrQualifierNotPlayed},
		"no tables":                  {QualifierBo3Entry{Tournament: 7, Pairing: 1}, ErrInvalidQualifierBo3},
		"player off the roster":      {QualifierBo3Entry{Tournament: 7, Pairing: 1, Tables: with(func(t *QualifierBo3Table) { t.PlayerB = 31 })}, ErrInvalidQualifierBo3},
		"sides swapped":              {QualifierBo3Entry{Tournament: 7, Pairing: 1, Tables: with(func(t *QualifierBo3Table) { t.PlayerA, t.PlayerB = 21, 11 })}, ErrInvalidQualifierBo3},
		"missing player":             {QualifierBo3Entry{Tournament: 7, Pairing: 1, Tables: with(func(t *QualifierBo3Table) { t.PlayerB = 0 })}, ErrInvalidQualifierBo3},
		"winner when level":          {QualifierBo3Entry{Tournament: 7, Pairing: 1, Tables: with(func(t *QualifierBo3Table) { t.GamesA, t.GamesB = 1, 1 })}, ErrInvalidQualifierBo3},
		"winner from behind":         {QualifierBo3Entry{Tournament: 7, Pairing: 1, Tables: with(func(t *QualifierBo3Table) { t.GamesA, t.GamesB = 0, 1 })}, ErrInvalidQualifierBo3},
		"draw when ahead":            {QualifierBo3Entry{Tournament: 7, Pairing: 1, Tables: with(func(t *QualifierBo3Table) { t.GamesA, t.Winner = 1, elo.OutcomeDraw })}, ErrInvalidQualifierBo3},
		"draw at 2–2":                {QualifierBo3Entry{Tournament: 7, Pairing: 1, Tables: with(func(t *QualifierBo3Table) { t.GamesB, t.Winner = 2, elo.OutcomeDraw })}, ErrInvalidQualifierBo3},
		"three games":                {QualifierBo3Entry{Tournament: 7, Pairing: 1, Tables: with(func(t *QualifierBo3Table) { t.GamesA = 3 })}, ErrInvalidQualifierBo3},
		"captains' decider":          {QualifierBo3Entry{Tournament: 7, Pairing: 1, Tables: with(func(t *QualifierBo3Table) { t.Kind = elo.KindCaptainDecider })}, ErrInvalidQualifierBo3},
		"pending table":              {QualifierBo3Entry{Tournament: 7, Pairing: 1, Tables: with(func(t *QualifierBo3Table) { t.Status = elo.StatusPending })}, ErrInvalidQualifierBo3},
		"table 2 without 1":          {QualifierBo3Entry{Tournament: 7, Pairing: 1, Tables: with(func(t *QualifierBo3Table) { t.Table = 2 })}, ErrInvalidQualifierBo3},
		"table twice":                {QualifierBo3Entry{Tournament: 7, Pairing: 1, Tables: []QualifierBo3Table{ok, ok}}, ErrInvalidQualifierBo3},
		"forfeit without side":       {QualifierBo3Entry{Tournament: 7, Pairing: 1, Tables: []QualifierBo3Table{forfeitNoSide}}, ErrInvalidQualifierBo3},
		"played forfeit, one player": {QualifierBo3Entry{Tournament: 7, Pairing: 1, Tables: []QualifierBo3Table{forfeitPlayed}}, ErrInvalidQualifierBo3},
		"reason too long":            {QualifierBo3Entry{Tournament: 7, Pairing: 1, Reason: strings.Repeat("x", 1001), Tables: []QualifierBo3Table{ok}}, ErrInvalidQualifierBo3},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if _, _, err := s.SubmitQualifierBo3s(context.Background(), c.e, nil, qualiNow); !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
		})
	}
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM qualifier_bo3_submissions").Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d submissions stored, %v", n, err)
	}
}
