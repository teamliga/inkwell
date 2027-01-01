package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"inkwell/internal/elo"
	"inkwell/internal/league"
)

// Tournament 9 is the February qualifier: created for Season 3, whose
// relegation it decides, with Crows (participant 91, players 11 and 12) and
// Bears (92: 21 and 22). The base fixture's tournament 7 belongs to Season 4.
func februaryQualifier(t *testing.T, s *Store) int64 {
	t.Helper()
	ctx := context.Background()
	s3 := int64(3)
	id, err := s.CreateTournament(ctx, TournamentSettings{SeasonID: &s3, Name: "Qualifikation Februar 2027",
		RoundsTotal: 1, RoundMinutes: 90}, nil, qualiNow)
	if err != nil {
		t.Fatal(err)
	}
	if id != 9 {
		t.Fatalf("tournament id %d, the fixture expects 9", id)
	}
	return id
}

func startFebruaryQualifier(t *testing.T, s *Store) {
	t.Helper()
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`
			INSERT INTO participants (id, tournament_id, team_id, seed, created_at) VALUES
				(91, 9, 1, 1, '2027-01-20T00:00:00Z'), (92, 9, 2, 2, '2027-01-20T00:00:00Z');
			INSERT INTO t_roster (participant_id, player_id, added_at) VALUES
				(91, 11, '2027-01-20T00:00:00Z'), (91, 12, '2027-01-20T00:00:00Z'),
				(92, 21, '2027-01-20T00:00:00Z'), (92, 22, '2027-01-20T00:00:00Z');
			INSERT INTO rounds (tournament_id, no, started_at) VALUES (9, 1, '2027-02-06T09:00:00Z');
			INSERT INTO t_pairings (id, tournament_id, round_no, table_no, a_participant, b_participant, games_a, games_b, status)
				VALUES (9, 9, 1, 1, 91, 92, 4, 2, 'confirmed');
			UPDATE tournaments SET status = 'running' WHERE id = 9;`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func exec1(t *testing.T, s *Store, q string, args ...any) error {
	t.Helper()
	return s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(q, args...)
		return err
	})
}

func TestRatingSeasonMigrationKeepsExistingQualifiers(t *testing.T) {
	s := qualifierRatingStore(t)
	ctx := context.Background()
	r, err := s.TournamentRatingSeason(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if r.RatingSeasonID == nil || *r.RatingSeasonID != 4 || r.Format != "dach2027" || !r.Locked {
		t.Fatalf("Season 4's qualifier: %+v, want rated for 4 and locked", r)
	}
	legacy, err := s.TournamentRatingSeason(ctx, 8)
	if err != nil {
		t.Fatal(err)
	}
	if legacy.RatingSeasonID != nil || legacy.Format != "legacy" {
		t.Fatalf("legacy qualifier: %+v, want rated for no season", legacy)
	}
	if err := s.SetTournamentRatingSeason(ctx, 8, ptr(int64(4)), "nachträglich", nil); !errors.Is(err, ErrRatingSeasonLocked) {
		t.Fatalf("rating a finished legacy qualifier: err = %v, want ErrRatingSeasonLocked", err)
	}
	if err := exec1(t, s, "UPDATE tournaments SET rating_season_id = 5 WHERE id = 7"); err == nil {
		t.Fatal("moving a started qualifier to another rating season in SQL succeeded")
	}
}

func TestRatingSeasonAssignment(t *testing.T) {
	s := qualifierRatingStore(t)
	ctx := context.Background()
	id := februaryQualifier(t, s)
	r, err := s.TournamentRatingSeason(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if r.RatingSeasonID != nil || r.Format != "legacy" || r.Locked || r.Assignment != nil {
		t.Fatalf("new qualifier of legacy Season 3: %+v, want unrated legacy, open, never assigned", r)
	}

	if err := s.SetTournamentRatingSeason(ctx, id, ptr(int64(4)), "  ", nil); !errors.Is(err, ErrRatingSeasonReasonRequired) {
		t.Fatalf("no reason: err = %v", err)
	}
	if err := s.SetTournamentRatingSeason(ctx, id, ptr(int64(3)), "Saison 3", nil); !errors.Is(err, ErrRatingSeasonNotDach) {
		t.Fatalf("legacy rating season: err = %v", err)
	}
	if err := s.SetTournamentRatingSeason(ctx, id, ptr(int64(99)), "unbekannt", nil); !errors.Is(err, ErrNoSeason) {
		t.Fatalf("unknown season: err = %v", err)
	}
	if err := s.SetTournamentRatingSeason(ctx, 404, ptr(int64(4)), "unbekannt", nil); !errors.Is(err, ErrNoTournament) {
		t.Fatalf("unknown tournament: err = %v", err)
	}
	if err := exec1(t, s, "UPDATE tournaments SET rating_season_id = 3, competition_format = 'dach2027' WHERE id = 9"); err == nil {
		t.Fatal("rating for a legacy season in SQL succeeded")
	}

	if err := s.SetTournamentRatingSeason(ctx, id, ptr(int64(5)), "erst falsch", nil); err != nil {
		t.Fatal(err)
	}
	// Season 5 has a qualifier of Season 3 rated for it: it can't leave
	// dach2027 until that is undone.
	if err := s.SetCompetitionFormat(ctx, 5, league.FormatLegacy, nil); !errors.Is(err, ErrFormatPinned) {
		t.Fatalf("Season 5 to legacy: err = %v, want ErrFormatPinned", err)
	}
	if err := s.SetTournamentRatingSeason(ctx, id, nil, "doch nicht", nil); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.TournamentRatingSeason(ctx, id); r.RatingSeasonID != nil || r.Format != "legacy" {
		t.Fatalf("unassigned: %+v, want back to Season 3's legacy format", r)
	}
	if err := s.SetTournamentRatingSeason(ctx, id, ptr(int64(4)), "Ratsvorschlag: zählt für S4", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTournamentRatingSeason(ctx, id, ptr(int64(4)), "noch einmal", nil); err != nil {
		t.Fatal(err)
	}
	var audits int
	var last string
	if err := s.db.QueryRow(`SELECT count(*), (SELECT detail FROM audit_log WHERE action = 'tournament.rating_season' ORDER BY id DESC LIMIT 1)
		FROM audit_log WHERE action = 'tournament.rating_season'`).Scan(&audits, &last); err != nil {
		t.Fatal(err)
	}
	if audits != 3 {
		t.Fatalf("%d audit entries, want 3 (a repeated assignment adds none)", audits)
	}
	if !strings.Contains(last, `"reason":"Ratsvorschlag: zählt für S4"`) || !strings.Contains(last, `"ratingSeason":4`) {
		t.Fatalf("last audit entry %s, want the reason and the new rating season", last)
	}
	if r, _ := s.TournamentRatingSeason(ctx, id); r.Assignment == nil || r.Assignment.Reason != "Ratsvorschlag: zählt für S4" {
		t.Fatalf("assignment read back: %+v, want the latest reason", r.Assignment)
	}

	startFebruaryQualifier(t, s)
	r, _ = s.TournamentRatingSeason(ctx, id)
	if !r.Locked || r.SeasonID == nil || *r.SeasonID != 3 || *r.RatingSeasonID != 4 || r.Format != "dach2027" {
		t.Fatalf("after the first round: %+v", r)
	}
	if err := s.SetTournamentRatingSeason(ctx, id, ptr(int64(5)), "zu spät", nil); !errors.Is(err, ErrRatingSeasonLocked) {
		t.Fatalf("after play: err = %v, want ErrRatingSeasonLocked", err)
	}
	if err := exec1(t, s, "UPDATE tournaments SET competition_format = 'legacy' WHERE id = 9"); err == nil {
		t.Fatal("changing a started qualifier's format in SQL succeeded")
	}
}

func TestCaptureNeedsARatingSeason(t *testing.T) {
	s := qualifierRatingStore(t)
	ctx := context.Background()
	febr := februaryQualifier(t, s)
	startFebruaryQualifier(t, s)
	_, _, err := s.SubmitQualifierBo3s(ctx, QualifierBo3Entry{Tournament: febr, Pairing: 9,
		Tables: []QualifierBo3Table{qt(1, elo.StatusCompleted, 11, 21, 2, 0, elo.OutcomeA)}}, nil, qualiNow)
	if !errors.Is(err, ErrQualifierNotRated) {
		t.Fatalf("unassigned February qualifier: err = %v, want ErrQualifierNotRated", err)
	}

	// A dach2027 tournament an admin unassigned before play.
	if err := exec1(t, s, `INSERT INTO tournaments (id, season_id, slug, name, rounds_total, status, created_at)
		VALUES (10, 5, 'quali-s5', 'Qualifikation S5', 1, 'setup', '2027-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTournamentRatingSeason(ctx, 10, nil, "zählt nicht", nil); err != nil {
		t.Fatal(err)
	}
	if err := exec1(t, s, `
		INSERT INTO participants (id, tournament_id, team_id, seed, created_at) VALUES
			(101, 10, 1, 1, '2027-12-01T00:00:00Z'), (102, 10, 2, 2, '2027-12-01T00:00:00Z');
		INSERT INTO t_roster (participant_id, player_id, added_at) VALUES (101, 11, '2027-12-01T00:00:00Z'), (102, 21, '2027-12-01T00:00:00Z');
		INSERT INTO rounds (tournament_id, no, started_at) VALUES (10, 1, '2028-02-05T10:00:00Z');
		INSERT INTO t_pairings (id, tournament_id, round_no, table_no, a_participant, b_participant, games_a, games_b, status)
			VALUES (10, 10, 1, 1, 101, 102, 2, 0, 'confirmed')`); err != nil {
		t.Fatal(err)
	}
	_, _, err = s.SubmitQualifierBo3s(ctx, QualifierBo3Entry{Tournament: 10, Pairing: 10,
		Tables: []QualifierBo3Table{qt(1, elo.StatusCompleted, 11, 21, 2, 0, elo.OutcomeA)}}, nil, qualiNow)
	if !errors.Is(err, ErrQualifierNotRated) {
		t.Fatalf("unrated dach2027 qualifier: err = %v, want ErrQualifierNotRated", err)
	}
}

// The February qualifier, decided for Season 3 and rated for Season 4, is
// captured, then a captured player leaves the qualifier roster: the Bo3 still
// counts once, for Season 4 only, and Season 3's relegation still reads it.
func TestFebruaryQualifierRatesSeason4AndDecidesSeason3(t *testing.T) {
	s := qualifierRatingStore(t)
	ctx := context.Background()
	febr := februaryQualifier(t, s)
	if err := s.SetTournamentRatingSeason(ctx, febr, ptr(int64(4)), "Ratsvorschlag: zählt für S4", nil); err != nil {
		t.Fatal(err)
	}
	startFebruaryQualifier(t, s)
	for _, e := range []QualifierBo3Entry{
		{Tournament: 7, Pairing: 1, Tables: []QualifierBo3Table{qt(1, elo.StatusCompleted, 12, 22, 2, 1, elo.OutcomeA)}},
		{Tournament: febr, Pairing: 9, Tables: []QualifierBo3Table{
			qt(1, elo.StatusCompleted, 11, 21, 2, 0, elo.OutcomeA),
			qt(2, elo.StatusCompleted, 12, 22, 1, 1, elo.OutcomeDraw),
		}},
	} {
		if _, _, err := s.SubmitQualifierBo3s(ctx, e, nil, qualiNow); err != nil {
			t.Fatal(err)
		}
	}
	if err := exec1(t, s, "DELETE FROM t_roster WHERE participant_id = 92 AND player_id = 21"); err != nil {
		t.Fatal(err)
	}
	if err := exec1(t, s, "UPDATE t_roster SET participant_id = 92 WHERE participant_id = 91 AND player_id = 11"); err != nil {
		t.Fatal(err)
	}

	got := map[elo.Game]int{}
	for _, g := range rate(t, s) {
		got[g]++
	}
	want := map[elo.Game]int{{A: 12, B: 22, Score: 1}: 1, {A: 11, B: 21, Score: 1}: 1, {A: 12, B: 22, Score: 0.5}: 1}
	if len(got) != len(want) {
		t.Fatalf("Season 4 games %v, want %v", got, want)
	}
	for g, n := range want {
		if got[g] != n {
			t.Fatalf("Season 4 games %v, want %v", got, want)
		}
	}
	for _, season := range []int64{3, 5} {
		rows, err := s.DachQualifierEloTables(ctx, season, s)
		if err != nil || len(rows) != 0 {
			t.Fatalf("season %d: %v, %v; want nothing", season, rows, err)
		}
	}

	if err := exec1(t, s, "UPDATE tournaments SET status = 'complete', finished_at = '2027-02-06T18:00:00Z' WHERE id = 9"); err != nil {
		t.Fatal(err)
	}
	w, err := s.QualifierWinner(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	if w == nil || w.Tournament != "Qualifikation Februar 2027" || w.TeamID != 1 {
		t.Fatalf("Season 3's qualifier winner %+v, want Crows from the February qualifier", w)
	}
	if w, err := s.QualifierWinner(ctx, 4); err != nil || w != nil {
		t.Fatalf("Season 4's qualifier winner %+v, %v: the February qualifier decides Season 3", w, err)
	}
}

func TestCapturedSidesAreBound(t *testing.T) {
	s := qualifierRatingStore(t)
	ctx := context.Background()
	if _, _, err := s.SubmitQualifierBo3s(ctx, QualifierBo3Entry{Tournament: 7, Pairing: 1,
		Tables: []QualifierBo3Table{qt(1, elo.StatusCompleted, 11, 21, 2, 0, elo.OutcomeA)}}, nil, qualiNow); err != nil {
		t.Fatal(err)
	}
	rows, err := s.DachQualifierBo3s(ctx, []int64{7})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Evidence != qualifierCaptureEvidence(rows[0], 71, 72) {
		t.Fatalf("captured rows %+v, want evidence for participants 71 and 72", rows)
	}

	if err := exec1(t, s, "UPDATE t_pairings SET a_participant = 72, b_participant = 71 WHERE id = 1"); err == nil {
		t.Fatal("swapping a captured pairing's sides succeeded")
	}
	if err := exec1(t, s, "UPDATE t_pairings SET b_participant = 73 WHERE id = 1"); err == nil {
		t.Fatal("re-pairing a captured pairing succeeded")
	}
	if err := exec1(t, s, "UPDATE qualifier_bo3_submissions SET participant_a = 72, participant_b = 71"); err == nil {
		t.Fatal("rewriting a submission's sides succeeded")
	}
	if err := exec1(t, s, `INSERT INTO qualifier_bo3_submissions
		(pairing_id, revision, base_revision, digest, reason, entered_at, participant_a, participant_b)
		VALUES (1, 2, 1, 'x', 'vertauscht', '2027-02-06T15:00:00Z', 72, 71)`); err == nil {
		t.Fatal("a submission naming the sides the other way round was stored")
	}
}

// Rows stored without sides have no evidence: their players are judged by
// the rosters as they stand.
func TestUncapturedRowsGetNoEvidence(t *testing.T) {
	s := qualifierRatingStore(t)
	ctx := context.Background()
	if err := exec1(t, s, `
		INSERT INTO qualifier_bo3_submissions (id, pairing_id, revision, base_revision, digest, entered_at)
			VALUES (1, 1, 1, 0, 'alt', '2027-02-06T15:00:00Z');
		INSERT INTO qualifier_bo3_tables (submission_id, table_no, kind, status, player_a, player_b, games_a, games_b, outcome)
			VALUES (1, 1, 'table', 'completed', 11, 21, 2, 0, 'a')`); err != nil {
		t.Fatal(err)
	}
	rows, err := s.DachQualifierBo3s(ctx, []int64{7})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Evidence.present() {
		t.Fatalf("rows %+v, want one without evidence", rows)
	}
	if games := rate(t, s); len(games) != 1 {
		t.Fatalf("games %v, want the Bo3 while both players are on the rosters", games)
	}
	if err := exec1(t, s, "DELETE FROM t_roster WHERE participant_id = 72 AND player_id = 21"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DachQualifierEloTables(ctx, 4, s); !errors.Is(err, ErrInvalidQualifierBo3) {
		t.Fatalf("player since off the roster, no evidence: err = %v, want ErrInvalidQualifierBo3", err)
	}
}

func TestSeasonFormatChangeCarriesItsQualifierRating(t *testing.T) {
	s := qualifierRatingStore(t)
	ctx := context.Background()
	if err := exec1(t, s, `
		INSERT INTO seasons (id, name, starts_on, is_current) VALUES (6, 'Saison 6', '2029-02-15', 0);
		INSERT INTO tournaments (id, season_id, slug, name, rounds_total, created_at)
			VALUES (11, 6, 'quali-s6', 'Qualifikation S6', 1, '2028-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCompetitionFormat(ctx, 6, league.FormatDACH2027, nil); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.TournamentRatingSeason(ctx, 11); r.RatingSeasonID == nil || *r.RatingSeasonID != 6 || r.Format != "dach2027" {
		t.Fatalf("after Season 6 moved to dach2027: %+v, want rated for 6", r)
	}
	if err := s.SetCompetitionFormat(ctx, 6, league.FormatLegacy, nil); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.TournamentRatingSeason(ctx, 11); r.RatingSeasonID != nil || r.Format != "legacy" {
		t.Fatalf("after Season 6 moved back: %+v, want unrated legacy", r)
	}
	if err := s.SetCompetitionFormat(ctx, 6, league.FormatDACH2027, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTournamentRatingSeason(ctx, 11, nil, "Ausgenommen", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCompetitionFormat(ctx, 6, league.FormatLegacy, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCompetitionFormat(ctx, 6, league.FormatDACH2027, nil); err != nil {
		t.Fatal(err)
	}
	if r, err := s.TournamentRatingSeason(ctx, 11); err != nil || r.RatingSeasonID != nil || r.Assignment == nil {
		t.Fatalf("explicit exclusion lost: %+v %v", r, err)
	}
	id := int64(6)
	if err := s.SetTournamentRatingSeason(ctx, 11, &id, "Gewertet", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCompetitionFormat(ctx, 6, league.FormatLegacy, nil); err != nil {
		t.Fatal(err)
	}
	if r, err := s.TournamentRatingSeason(ctx, 11); err != nil || r.Assignment != nil {
		t.Fatalf("stale assignment: %+v %v", r, err)
	}

}

func TestRatedSeasonStaysAndRatedTournamentStaysDach(t *testing.T) {
	s := qualifierRatingStore(t)
	ctx := context.Background()
	if err := exec1(t, s, `INSERT INTO tournaments (id, season_id, slug, name, rounds_total, created_at)
		VALUES (10, 5, 'quali-s5', 'Qualifikation S5', 1, '2027-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := exec1(t, s, "UPDATE tournaments SET competition_format = 'legacy' WHERE id = 10"); err == nil {
		t.Fatal("a rated tournament left dach2027 in SQL")
	}
	if err := s.DeleteSeason(ctx, 5, nil); !errors.Is(err, ErrSeasonInUse) {
		t.Fatalf("deleting a season a qualifier is rated for: err = %v, want ErrSeasonInUse", err)
	}
	if err := s.SetTournamentRatingSeason(ctx, 10, nil, "zählt nicht", nil); err != nil {
		t.Fatal(err)
	}
	if err := exec1(t, s, "UPDATE tournaments SET season_id = NULL WHERE id = 10"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSeason(ctx, 5, nil); err != nil {
		t.Fatal(err)
	}
}
