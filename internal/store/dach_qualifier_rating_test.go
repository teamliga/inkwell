package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"inkwell/internal/elo"
)

// Season 4 (dach2027) has qualifier tournament 7: Crows (participant 71,
// players 11 and 12) and Bears (72: 21 and 22) meet in pairing 1 of round 1,
// Ducks (73: 31) have a bye (pairing 2), and pairing 3 in round 2 is still
// being reported. Season 3's legacy tournament 8 has a pairing 4 of its own.
const qualifierRatingFixture = `
	INSERT INTO seasons (id, name, starts_on, is_current) VALUES (3, 'Saison 3', '2026-09-01', 0);
	INSERT INTO seasons (id, name, starts_on, is_current, competition_format) VALUES (4, 'Saison 4', '2027-02-15', 1, 'dach2027');
	INSERT INTO seasons (id, name, starts_on, is_current, competition_format) VALUES (5, 'Saison 5', '2028-02-15', 0, 'dach2027');
	INSERT INTO teams (id, slug, name) VALUES (1, 'crows', 'Crows'), (2, 'bears', 'Bears'), (3, 'ducks', 'Ducks');
	INSERT INTO players (id, slug, name) VALUES (11, 'p11', 'P11'), (12, 'p12', 'P12'), (21, 'p21', 'P21'),
		(22, 'p22', 'P22'), (31, 'p31', 'P31');
	INSERT INTO tournaments (id, season_id, slug, name, rounds_total, status, created_at)
		VALUES (7, 4, 'quali-s4', 'Qualifikation S4', 3, 'running', '2027-01-01T00:00:00Z'),
		       (8, 3, 'quali-s3', 'Qualifikation S3', 3, 'complete', '2026-08-01T00:00:00Z');
	INSERT INTO participants (id, tournament_id, team_id, seed, created_at) VALUES
		(71, 7, 1, 1, '2027-01-01T00:00:00Z'), (72, 7, 2, 2, '2027-01-01T00:00:00Z'), (73, 7, 3, 3, '2027-01-01T00:00:00Z'),
		(81, 8, 1, 1, '2026-08-01T00:00:00Z'), (82, 8, 2, 2, '2026-08-01T00:00:00Z');
	INSERT INTO t_roster (participant_id, player_id, added_at) VALUES
		(71, 11, '2027-01-01T00:00:00Z'), (71, 12, '2027-01-01T00:00:00Z'),
		(72, 21, '2027-01-01T00:00:00Z'), (72, 22, '2027-01-01T00:00:00Z'), (73, 31, '2027-01-01T00:00:00Z'),
		(81, 11, '2026-08-01T00:00:00Z'), (82, 21, '2026-08-01T00:00:00Z');
	INSERT INTO rounds (tournament_id, no, started_at) VALUES
		(7, 1, '2027-02-06T10:00:00Z'), (7, 2, '2027-02-06T12:00:00Z'), (8, 1, '2026-08-08T10:00:00Z');
	INSERT INTO t_pairings (id, tournament_id, round_no, table_no, a_participant, b_participant, games_a, games_b, status) VALUES
		(1, 7, 1, 1, 71, 72, 3, 3, 'confirmed'),
		(2, 7, 1, NULL, 73, NULL, 6, 0, 'confirmed'),
		(3, 7, 2, 1, 72, 71, NULL, NULL, 'reported'),
		(4, 8, 1, 1, 81, 82, 4, 2, 'confirmed');`

func qualifierRatingStore(t *testing.T) *Store {
	t.Helper()
	s := open(t, filepath.Join(t.TempDir(), "test.db"))
	t.Cleanup(func() { s.Close() })
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(qualifierRatingFixture)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return s
}

type fakeQualifierSource struct {
	rows []DachQualifierBo3
	got  []int64
}

func (f *fakeQualifierSource) DachQualifierBo3s(_ context.Context, tournaments []int64) ([]DachQualifierBo3, error) {
	f.got = tournaments
	return f.rows, nil
}

func qb(pairing int64, table, revision int, status elo.Status, a, b int64, ga, gb int, winner elo.Outcome) DachQualifierBo3 {
	return DachQualifierBo3{Tournament: 7, Pairing: pairing, Table: table, Kind: elo.KindTable, Revision: revision,
		Status: status, PlayerA: a, PlayerB: b, GamesA: ga, GamesB: gb, Winner: winner}
}

func TestDachQualifierEloTablesWithoutSource(t *testing.T) {
	s := qualifierRatingStore(t)
	ctx := context.Background()
	if _, err := s.DachQualifierEloTables(ctx, 4, nil); !errors.Is(err, ErrQualifierBo3sUnavailable) {
		t.Fatalf("season with a played pairing: err = %v, want ErrQualifierBo3sUnavailable", err)
	}
	for _, season := range []int64{3, 5} {
		rows, err := s.DachQualifierEloTables(ctx, season, nil)
		if err != nil || len(rows) != 0 {
			t.Fatalf("season %d: %v, %v; want nothing", season, rows, err)
		}
	}
}

func TestDachQualifierEloTablesRatesOnlyCompletedBo3s(t *testing.T) {
	s := qualifierRatingStore(t)
	ctx := context.Background()
	captain := qb(1, 5, 1, elo.StatusCompleted, 11, 21, 1, 0, elo.OutcomeA)
	captain.Kind = elo.KindCaptainDecider
	src := &fakeQualifierSource{rows: []DachQualifierBo3{
		qb(1, 1, 1, elo.StatusCompleted, 11, 21, 2, 1, elo.OutcomeA),
		qb(1, 2, 1, elo.StatusCompleted, 12, 22, 1, 1, elo.OutcomeDraw),
		qb(1, 3, 1, elo.StatusForfeit, 11, 22, 1, 0, elo.OutcomeNone),
		qb(1, 4, 1, elo.StatusConceded, 12, 21, 0, 1, elo.OutcomeNone),
		// Corrected from a win into a forfeit after play: not rated at all.
		qb(1, 6, 1, elo.StatusCompleted, 11, 21, 2, 0, elo.OutcomeA),
		qb(1, 6, 2, elo.StatusForfeit, 11, 21, 1, 0, elo.OutcomeNone),
		// Corrected from A's win into B's.
		qb(1, 7, 1, elo.StatusCompleted, 12, 21, 2, 0, elo.OutcomeA),
		qb(1, 7, 2, elo.StatusCompleted, 12, 21, 0, 2, elo.OutcomeB),
		// The same submission twice.
		qb(1, 8, 1, elo.StatusCompleted, 11, 22, 0, 2, elo.OutcomeB),
		qb(1, 8, 1, elo.StatusCompleted, 11, 22, 0, 2, elo.OutcomeB),
		captain,
		// The pairing's team result isn't confirmed yet.
		{Tournament: 7, Pairing: 3, Table: 1, Kind: elo.KindTable, Revision: 1, Status: elo.StatusCompleted,
			PlayerA: 21, PlayerB: 11, GamesA: 2, GamesB: 0, Winner: elo.OutcomeA},
	}}
	rows, err := s.DachQualifierEloTables(ctx, 4, src)
	if err != nil {
		t.Fatal(err)
	}
	if len(src.got) != 1 || src.got[0] != 7 {
		t.Fatalf("source asked for tournaments %v, want [7]", src.got)
	}
	round1 := time.Date(2027, 2, 6, 10, 0, 0, 0, time.UTC)
	for _, r := range rows {
		if r.Duel != QualifierDuel(1) || !r.Scheduled.Equal(round1) {
			t.Fatalf("row %+v: want duel %d scheduled %v", r, QualifierDuel(1), round1)
		}
		if r.Status != elo.StatusCompleted && r.Winner != elo.OutcomeNone {
			t.Fatalf("row %+v carries a winner", r)
		}
	}
	games, held, err := elo.PlanBo3(rows)
	if err != nil {
		t.Fatal(err)
	}
	if len(held) != 0 {
		t.Fatalf("held %v, want none", held)
	}
	want := []elo.Game{{A: 11, B: 21, Score: 1}, {A: 12, B: 22, Score: 0.5}, {A: 12, B: 21, Score: 0}, {A: 11, B: 22, Score: 0}}
	if len(games) != len(want) {
		t.Fatalf("games %v, want %v", games, want)
	}
	for i := range want {
		if games[i] != want[i] {
			t.Fatalf("games %v, want %v", games, want)
		}
	}
}

func TestDachQualifierEloTablesRejectsRowsOutsideTheQualifier(t *testing.T) {
	s := qualifierRatingStore(t)
	ctx := context.Background()
	other := qb(4, 1, 1, elo.StatusCompleted, 11, 21, 2, 0, elo.OutcomeA)
	other.Tournament = 8
	wrongTournament := qb(4, 1, 1, elo.StatusCompleted, 11, 21, 2, 0, elo.OutcomeA)
	cases := map[string]DachQualifierBo3{
		"legacy tournament":          other,
		"pairing of another event":   wrongTournament,
		"unknown pairing":            qb(99, 1, 1, elo.StatusCompleted, 11, 21, 2, 0, elo.OutcomeA),
		"bye":                        qb(2, 1, 1, elo.StatusCompleted, 31, 11, 2, 0, elo.OutcomeA),
		"player off the roster":      qb(1, 1, 1, elo.StatusCompleted, 11, 31, 2, 0, elo.OutcomeA),
		"sides swapped":              qb(1, 1, 1, elo.StatusCompleted, 21, 11, 2, 0, elo.OutcomeA),
		"unconfirmed, wrong event":   {Tournament: 8, Pairing: 3, Table: 1, Kind: elo.KindTable, Revision: 1, Status: elo.StatusCompleted, PlayerA: 21, PlayerB: 11, GamesA: 2, Winner: elo.OutcomeA},
		"forfeit, player off roster": qb(1, 1, 1, elo.StatusForfeit, 0, 31, 0, 0, elo.OutcomeNone),
	}
	for name, row := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := s.DachQualifierEloTables(ctx, 4, &fakeQualifierSource{rows: []DachQualifierBo3{row}})
			if !errors.Is(err, ErrInvalidQualifierBo3) {
				t.Fatalf("err = %v, want ErrInvalidQualifierBo3", err)
			}
		})
	}
}

func TestCombineDachEloTablesKeepsSourcesApart(t *testing.T) {
	s := qualifierRatingStore(t)
	src := &fakeQualifierSource{rows: []DachQualifierBo3{qb(1, 1, 1, elo.StatusCompleted, 11, 21, 2, 0, elo.OutcomeA)}}
	quali, err := s.DachQualifierEloTables(context.Background(), 4, src)
	if err != nil {
		t.Fatal(err)
	}
	// League match 1, table 1 shares its numbers with qualifier pairing 1,
	// table 1: both must be rated.
	league := []elo.Bo3{{Duel: 1, Table: 1, Kind: elo.KindTable, Revision: 1, Status: elo.StatusCompleted,
		Scheduled: time.Date(2027, 2, 16, 19, 0, 0, 0, time.UTC), PlayerA: 12, PlayerB: 22, GamesA: 0, GamesB: 2, Winner: elo.OutcomeB}}
	all, err := CombineDachEloTables(league, quali)
	if err != nil {
		t.Fatal(err)
	}
	games, _, err := elo.PlanBo3(all)
	if err != nil {
		t.Fatal(err)
	}
	if len(games) != 2 || games[0] != (elo.Game{A: 11, B: 21, Score: 1}) || games[1] != (elo.Game{A: 12, B: 22, Score: 0}) {
		t.Fatalf("games %v: want the qualifier Bo3, then the league one", games)
	}

	if _, err := CombineDachEloTables(quali, nil); !errors.Is(err, ErrDuplicateDuel) {
		t.Fatalf("qualifier rows as league ones: err = %v, want ErrDuplicateDuel", err)
	}
	if _, err := CombineDachEloTables(nil, league); !errors.Is(err, ErrDuplicateDuel) {
		t.Fatalf("league rows as qualifier ones: err = %v, want ErrDuplicateDuel", err)
	}
}

func qualifierGames(t *testing.T, s *Store, rows ...DachQualifierBo3) ([]elo.Game, error) {
	t.Helper()
	bo3s, err := s.DachQualifierEloTables(context.Background(), 4, &fakeQualifierSource{rows: rows})
	if err != nil {
		return nil, err
	}
	games, _, err := elo.PlanBo3(bo3s)
	return games, err
}

func TestDachQualifierEloTablesChecksPlayersAtTheNewestRevisionOnly(t *testing.T) {
	s := qualifierRatingStore(t)
	pending := qb(1, 2, 2, elo.StatusPending, 31, 11, 0, 0, elo.OutcomeNone)
	games, err := qualifierGames(t, s,
		// Player 31 of the Ducks entered by mistake, then corrected.
		qb(1, 1, 1, elo.StatusCompleted, 11, 31, 2, 0, elo.OutcomeA),
		qb(1, 1, 2, elo.StatusCompleted, 11, 21, 2, 1, elo.OutcomeA),
		// Reopened with a wrong lineup that nobody has confirmed yet.
		qb(1, 2, 1, elo.StatusCompleted, 12, 22, 2, 0, elo.OutcomeA),
		pending,
		// Pairing 3 isn't confirmed: its sides are the other way round and a
		// player is off both rosters, but it isn't checked or rated yet.
		DachQualifierBo3{Tournament: 7, Pairing: 3, Table: 1, Kind: elo.KindTable, Revision: 1, Status: elo.StatusCompleted,
			PlayerA: 11, PlayerB: 31, GamesA: 2, Winner: elo.OutcomeA},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(games) != 1 || games[0] != (elo.Game{A: 11, B: 21, Score: 1}) {
		t.Fatalf("games %v, want only the corrected table 1", games)
	}

	_, err = qualifierGames(t, s,
		qb(1, 1, 1, elo.StatusCompleted, 11, 21, 2, 0, elo.OutcomeA),
		qb(1, 1, 2, elo.StatusCompleted, 11, 31, 2, 0, elo.OutcomeA))
	if !errors.Is(err, ErrInvalidQualifierBo3) {
		t.Fatalf("corrected to a player off the roster: err = %v, want ErrInvalidQualifierBo3", err)
	}
}

func TestDachQualifierEloTablesKeepsConflicts(t *testing.T) {
	s := qualifierRatingStore(t)
	_, err := qualifierGames(t, s,
		qb(1, 1, 1, elo.StatusCompleted, 11, 21, 2, 0, elo.OutcomeA),
		qb(1, 1, 2, elo.StatusCompleted, 11, 21, 2, 0, elo.OutcomeA),
		qb(1, 1, 2, elo.StatusCompleted, 11, 21, 0, 2, elo.OutcomeB))
	if !errors.Is(err, elo.ErrConflictingRevision) {
		t.Fatalf("two results at revision 2: err = %v, want ErrConflictingRevision", err)
	}
	_, err = qualifierGames(t, s,
		qb(1, 1, 2, elo.StatusCompleted, 11, 21, 2, 0, elo.OutcomeA),
		qb(1, 1, 2, elo.StatusPending, 0, 0, 0, 0, elo.OutcomeNone))
	if !errors.Is(err, elo.ErrConflictingRevision) {
		t.Fatalf("a result and a pending table at revision 2: err = %v, want ErrConflictingRevision", err)
	}
}

func TestDachQualifierEloTablesTrustsCaptureEvidenceAfterRosterChanges(t *testing.T) {
	s := qualifierRatingStore(t)
	captured := qb(1, 1, 1, elo.StatusCompleted, 11, 21, 2, 0, elo.OutcomeA)
	captured.Evidence = qualifierCaptureEvidence(captured, 71, 72)
	plain := qb(1, 1, 1, elo.StatusCompleted, 11, 21, 2, 0, elo.OutcomeA)
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("DELETE FROM t_roster WHERE participant_id = 72 AND player_id = 21")
		return err
	}); err != nil {
		t.Fatal(err)
	}

	games, err := qualifierGames(t, s, captured)
	if err != nil {
		t.Fatal(err)
	}
	if len(games) != 1 || games[0] != (elo.Game{A: 11, B: 21, Score: 1}) {
		t.Fatalf("games %v, want the captured Bo3", games)
	}
	if _, err := qualifierGames(t, s, plain); !errors.Is(err, ErrInvalidQualifierBo3) {
		t.Fatalf("no evidence, player since off the roster: err = %v, want ErrInvalidQualifierBo3", err)
	}

	borrowed := qb(1, 1, 2, elo.StatusCompleted, 11, 21, 0, 2, elo.OutcomeB)
	borrowed.Evidence = captured.Evidence
	otherPlayer := qb(1, 1, 1, elo.StatusCompleted, 11, 31, 2, 0, elo.OutcomeA)
	otherPlayer.Evidence = captured.Evidence
	swapped := qb(1, 1, 1, elo.StatusCompleted, 21, 11, 2, 0, elo.OutcomeA)
	swapped.Evidence = qualifierCaptureEvidence(swapped, 72, 71)
	// Captured for a pairing whose id was since given to other teams.
	repaired := qb(1, 1, 1, elo.StatusCompleted, 11, 31, 2, 0, elo.OutcomeA)
	repaired.Evidence = qualifierCaptureEvidence(repaired, 71, 73)
	for name, row := range map[string]DachQualifierBo3{
		"evidence of another revision": borrowed,
		"evidence of other players":    otherPlayer,
		"sides swapped":                swapped,
		"pairing re-paired":            repaired,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := qualifierGames(t, s, captured, row); !errors.Is(err, ErrInvalidQualifierBo3) {
				t.Fatalf("err = %v, want ErrInvalidQualifierBo3", err)
			}
		})
	}
}

func TestDachQualifierEloTablesWantsEveryConfirmedPairing(t *testing.T) {
	s := qualifierRatingStore(t)
	_, err := qualifierGames(t, s, DachQualifierBo3{Tournament: 7, Pairing: 3, Table: 1, Kind: elo.KindTable, Revision: 1,
		Status: elo.StatusCompleted, PlayerA: 21, PlayerB: 11, GamesA: 2, Winner: elo.OutcomeA})
	if !errors.Is(err, ErrQualifierBo3sUnavailable) {
		t.Fatalf("confirmed pairing 1 without rows: err = %v, want ErrQualifierBo3sUnavailable", err)
	}
	if _, err := qualifierGames(t, s); !errors.Is(err, ErrQualifierBo3sUnavailable) {
		t.Fatalf("source with nothing: err = %v, want ErrQualifierBo3sUnavailable", err)
	}
	// Two forfeits still say the pairing's tables were recorded.
	games, err := qualifierGames(t, s, qb(1, 1, 1, elo.StatusForfeit, 0, 0, 0, 0, elo.OutcomeNone),
		qb(1, 2, 1, elo.StatusForfeit, 0, 0, 0, 0, elo.OutcomeNone))
	if err != nil || len(games) != 0 {
		t.Fatalf("forfeits only: %v, %v; want no games", games, err)
	}
}

func TestDachQualifierEloTablesIgnoresSourceOrder(t *testing.T) {
	s := qualifierRatingStore(t)
	rows := []DachQualifierBo3{
		qb(1, 2, 2, elo.StatusCompleted, 12, 22, 0, 2, elo.OutcomeB),
		qb(1, 1, 1, elo.StatusCompleted, 11, 31, 2, 0, elo.OutcomeA),
		qb(1, 2, 1, elo.StatusCompleted, 12, 31, 2, 0, elo.OutcomeA),
		qb(1, 1, 2, elo.StatusCompleted, 11, 21, 2, 0, elo.OutcomeA),
	}
	reversed := slices.Clone(rows)
	slices.Reverse(reversed)
	a, err := s.DachQualifierEloTables(context.Background(), 4, &fakeQualifierSource{rows: rows})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.DachQualifierEloTables(context.Background(), 4, &fakeQualifierSource{rows: reversed})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("source order changed the rows:\n%v\n%v", a, b)
	}

	bad := append(slices.Clone(rows), qb(1, 3, 1, elo.StatusCompleted, 31, 21, 2, 0, elo.OutcomeA),
		qb(1, 4, 1, elo.StatusCompleted, 11, 31, 2, 0, elo.OutcomeA))
	_, errA := s.DachQualifierEloTables(context.Background(), 4, &fakeQualifierSource{rows: bad})
	slices.Reverse(bad)
	_, errB := s.DachQualifierEloTables(context.Background(), 4, &fakeQualifierSource{rows: bad})
	if errA == nil || errB == nil || errA.Error() != errB.Error() {
		t.Fatalf("errors depend on source order:\n%v\n%v", errA, errB)
	}
}
