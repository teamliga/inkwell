package store

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"inkwell/internal/draft"
	"inkwell/internal/league"
)

var withdrawPolicy = league.DACH2027Policy{NoShow: &league.NoShowScore{Tables: 3, Games: 6}}

func duelConfirmBoth(t *testing.T, s *Store) DuelDone {
	t.Helper()
	confirm := draft.DuelCommand{Type: draft.ActConfirm, Revision: duelRevision(t, s, duelAfter)}
	duelDo(t, s, duelMgrA, duelAfter, confirm)
	return duelDo(t, s, duelMgrB, duelAfter, confirm)
}

// assertWithdrawn checks that match 10 has no current result anywhere a
// result is counted: the outcome, advancement, the match row, the ratings
// and the standings.
func assertWithdrawn(t *testing.T, s *Store, event string) {
	t.Helper()
	ctx := context.Background()
	if n := count(t, s, "SELECT count(*) FROM dach_results WHERE match_id = 10 AND superseded_at IS NULL"); n != 0 {
		t.Errorf("%d current results after %s", n, event)
	}
	if _, err := s.DachResultOutcome(ctx, 10); !errors.Is(err, ErrNoDachResult) {
		t.Errorf("outcome after %s: %v", event, err)
	}
	if _, err := s.DachDuelWinner(ctx, 10); !errors.Is(err, ErrNoDachResult) {
		t.Errorf("winner after %s: %v", event, err)
	}
	var hasResult bool
	var scoreA, scoreB *int
	if err := s.db.QueryRow("SELECT has_result, score_a, score_b FROM matches WHERE id = 10").Scan(&hasResult, &scoreA, &scoreB); err != nil {
		t.Fatal(err)
	}
	if hasResult || scoreA != nil || scoreB != nil {
		t.Errorf("match after %s: result %v score %v–%v", event, hasResult, scoreA, scoreB)
	}
	if _, tables := dachRatings(t, s, 4); len(tables) != 0 {
		t.Errorf("rated tables after %s: %d", event, len(tables))
	}
	tables, held, err := s.DachStandings(ctx, 4, withdrawPolicy)
	if err != nil {
		t.Fatal(err)
	}
	if len(held) != 0 {
		t.Errorf("held duels after %s: %v", event, held)
	}
	for _, d := range tables {
		for _, r := range d.Rows {
			if r.Played != 0 {
				t.Errorf("%s has %d played after %s", r.Team.Slug, r.Played, event)
			}
		}
	}
	if n := count(t, s, `SELECT count(*) FROM audit_log WHERE action = 'match.dach_withdrawn'
		AND json_extract(detail, '$.event') = ? AND account_id = 1`, event); n != 1 {
		t.Errorf("%d withdrawal audits for %s", n, event)
	}
}

func TestDuelGameCorrectionWithdrawsThePublishedResult(t *testing.T) {
	s := duelLeague(t)
	ctx := context.Background()
	duelToReview(t, s)
	oldRev := duelRevision(t, s, duelAfter)
	if d := duelConfirmBoth(t, s); d.Published == nil || d.Published.TablesA != 4 {
		t.Fatalf("publication: %+v", d.Published)
	}
	if _, tables := dachRatings(t, s, 4); len(tables) != 4 {
		t.Fatalf("rated tables %d, want 4", len(tables))
	}
	if r := division1(t, s)["crows"]; r.Played != 1 || r.Wins != 1 {
		t.Fatalf("crows before the correction: %+v", r)
	}

	// The admin corrects table 4's second game after publication.
	duelDo(t, s, duelAdmin, duelAfter, draft.DuelCommand{Type: draft.ActGame, Table: 4, Game: 2, Winner: draft.SideB})
	assertWithdrawn(t, s, draft.EvGame)
	if v := duelView(t, s, duelMgrA, duelAfter); v.Phase == draft.DuelPhasePublished {
		t.Fatalf("room still published after the correction")
	}

	duelDo(t, s, duelAdmin, duelAfter, draft.DuelCommand{Type: draft.ActGame, Table: 4, Game: 3, Winner: draft.SideB})
	if v := duelView(t, s, duelMgrA, duelAfter); v.Phase != draft.DuelPhaseReview {
		t.Fatalf("phase after the corrected table: %s", v.Phase)
	}
	if n := count(t, s, "SELECT count(*) FROM dach_results WHERE match_id = 10 AND superseded_at IS NULL"); n != 0 {
		t.Fatalf("republished without fresh confirmations: %d current", n)
	}

	// Retries of the old revision change nothing.
	duelRefused(t, s, duelMgrA, duelAfter, draft.DuelCommand{Type: draft.ActConfirm, Revision: oldRev}, draft.ErrRevision)
	if _, err := s.PublishDachResult(ctx, DachPublication{MatchID: 10, Source: DachFromRoom, SourceRevision: oldRev,
		ConfirmedA: duelPtr(int64(2)), ConfirmedB: duelPtr(int64(3)), Tables: dachSeats(1, 11, "aa", "aa", "aa", "aa")}); !errors.Is(err, ErrDachStaleRevision) && !errors.Is(err, ErrDachRevisionClash) {
		t.Fatalf("stale republication: %v", err)
	}
	assertWithdrawn(t, s, draft.EvGame)

	d := duelConfirmBoth(t, s)
	if d.Published == nil || !d.Published.Changed || d.Published.Revision != 2 || d.Published.TablesA != 3 || d.Published.TablesB != 1 {
		t.Fatalf("republication: %+v", d.Published)
	}
	if r := division1(t, s)["badgers"]; r.Played != 1 || r.Losses != 1 {
		t.Errorf("badgers after republication: %+v", r)
	}
	var scoreA, scoreB int
	if err := s.db.QueryRow("SELECT score_a, score_b FROM matches WHERE id = 10 AND has_result").Scan(&scoreA, &scoreB); err != nil || scoreA != 3 || scoreB != 1 {
		t.Errorf("match score %d–%d %v", scoreA, scoreB, err)
	}
	if _, tables := dachRatings(t, s, 4); len(tables) != 4 {
		t.Errorf("rated tables after republication %d, want 4", len(tables))
	}
	var reopenedBy int64
	var reason string
	if err := s.db.QueryRow(`SELECT reopened_by, reopen_reason FROM dach_results WHERE match_id = 10 AND revision = 1`).
		Scan(&reopenedBy, &reason); err != nil || reopenedBy != 1 || reason == "" {
		t.Errorf("withdrawn revision: by %d, reason %q, %v", reopenedBy, reason, err)
	}
}

func TestDuelVoidedNoShowWithdrawsItsResult(t *testing.T) {
	s := duelLeague(t)
	ctx := context.Background()
	rev := duelRevision(t, s, duelEarly)
	d := duelDo(t, s, duelAdmin, duelEarly, draft.DuelCommand{Type: draft.ActNoShow, Team: draft.SideB, Revision: rev})
	if d.Published == nil || d.Published.NoShow != draft.SideB {
		t.Fatalf("no-show publication: %+v", d.Published)
	}
	if w, err := s.DachDuelWinner(ctx, 10); err != nil || w != draft.SideA {
		t.Fatalf("winner after the no-show: %q %v", w, err)
	}

	noShowRev := duelRevision(t, s, duelEarly)
	void := draft.DuelCommand{Type: draft.ActVoidNoShow, Note: "Team B was there", Revision: noShowRev}
	duelDo(t, s, duelAdmin, duelEarly, void)
	assertWithdrawn(t, s, draft.EvNoShowVoid)
	var reason string
	if err := s.db.QueryRow("SELECT reopen_reason FROM dach_results WHERE match_id = 10 AND revision = 1").Scan(&reason); err != nil ||
		reason != fmt.Sprintf("room revision %d changed by no_show_void (event %d)", noShowRev,
			count(t, s, "SELECT max(seq) FROM room_events WHERE match_id = 10 AND type = ?", draft.EvNoShowVoid)) {
		t.Errorf("reopen reason %q %v", reason, err)
	}

	// A retried void is refused and writes nothing.
	duelRefused(t, s, duelAdmin, duelEarly, void, draft.ErrNoShow)
	if _, err := s.PublishDachResult(ctx, DachPublication{MatchID: 10, Source: DachFromRoom, SourceRevision: noShowRev,
		NoShow: draft.SideB, By: duelPtr(int64(1))}); !errors.Is(err, ErrDachStaleRevision) {
		t.Errorf("republishing the voided no-show: %v", err)
	}
	if n := count(t, s, "SELECT count(*) FROM audit_log WHERE action = 'match.dach_withdrawn'"); n != 1 {
		t.Errorf("%d withdrawal audits after the retry", n)
	}

	duelToReview(t, s)
	if n := count(t, s, "SELECT count(*) FROM dach_results WHERE match_id = 10 AND superseded_at IS NULL"); n != 0 {
		t.Fatalf("published before the confirmations: %d", n)
	}
	d = duelConfirmBoth(t, s)
	if d.Published == nil || d.Published.Revision != 2 || d.Published.NoShow != "" || d.Published.TablesA != 4 {
		t.Fatalf("republication: %+v", d.Published)
	}
	if r := division1(t, s)["crows"]; r.Played != 1 || r.Wins != 1 {
		t.Errorf("crows after republication: %+v", r)
	}
}
