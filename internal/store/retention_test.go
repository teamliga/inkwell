package store

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"inkwell/internal/draft"
	"inkwell/internal/elo"
	"inkwell/internal/league"
)

var pruneNow = time.Date(2029, 6, 15, 3, 0, 0, 0, time.UTC)

func pruned(t *testing.T, prune func(context.Context, time.Time) (int64, error), now time.Time, want int64) {
	t.Helper()
	if n, err := prune(context.Background(), now); err != nil || n != want {
		t.Fatalf("pruned %d, %v, want %d", n, err, want)
	}
}

func TestPruneChatOfAMatchWithoutADate(t *testing.T) {
	s := dachResultStore(t)
	last := pruneNow.AddDate(0, -ChatUndatedMonths, 0)
	// Match 7 has no date, its matchday no end and no result yet.
	mustExec(t, s, "INSERT INTO match_chat (match_id, body, created_at) VALUES (7, 'alt', ?), (7, 'neu', ?)",
		stamp(last.AddDate(0, 0, -30)), stamp(last))
	pruned(t, s.PruneMatchChat, pruneNow, 0)
	pruned(t, s.PruneMatchChat, pruneNow.Add(time.Second), 2)
}

func TestPruneSurveyAnswers(t *testing.T) {
	s := dachResultStore(t)
	mustExec(t, s, `INSERT INTO surveys (id, title, created_at) VALUES (1, 'Termine', '2027-01-01T00:00:00Z');
		INSERT INTO survey_responses (survey_id, team_id, answers, submitted_at) VALUES
			(1, 1, '{}', '2027-06-14T00:00:00Z'), (1, 2, '{}', '2027-06-16T00:00:00Z')`)
	pruned(t, s.PruneSurveyAnswers, pruneNow, 1)
	if got := names(t, s.db, "SELECT s.title || r.team_id FROM surveys s JOIN survey_responses r ON r.survey_id = s.id"); len(got) != 1 || got[0] != "Termine2" {
		t.Errorf("left %v", got)
	}
}

func TestPruneSlots(t *testing.T) {
	s := dachResultStore(t)
	mustExec(t, s, `INSERT INTO streamers (id, slug, name, created_at) VALUES (1, 'sol', 'Sol', '2027-01-01T00:00:00Z');
		INSERT INTO judge_slots (account_id, starts_at, ends_at, created_at) VALUES
			(102, '2029-05-14T10:00:00Z', '2029-05-14T12:00:00Z', '2029-01-01T00:00:00Z'),
			(102, '2029-05-14T22:00:00Z', '2029-05-15T12:00:00Z', '2029-01-01T00:00:00Z');
		INSERT INTO streamer_slots (streamer_id, starts_at, ends_at, created_at) VALUES
			(1, '2029-05-14T10:00:00Z', '2029-05-14T12:00:00Z', '2029-01-01T00:00:00Z')`)
	pruned(t, s.PruneSlots, pruneNow, 2)
	if n := count(t, s, "SELECT count(*) FROM judge_slots"); n != 1 {
		t.Errorf("%d judge windows left", n)
	}
}

func TestPruneWarnings(t *testing.T) {
	s, _ := warningLeague(t)
	mustExec(t, s, `INSERT INTO warnings (id, season_id, team_id, player_id, category_id, note, issued_at) VALUES
			(1, 1, 1, 1, 1, 'alt', '2027-06-14T00:00:00Z'), (2, 1, 1, 1, 1, 'neu', '2027-06-16T00:00:00Z');
		INSERT INTO point_deductions (id, season_id, team_id, points, reason, warning_id) VALUES (1, 1, 1, 2, 'Kim war zu spät', 1), (2, 1, 1, 1, 'Kamera aus', 2);
		INSERT INTO point_deductions (id, season_id, team_id, points, reason, created_at) VALUES
			(3, 1, 1, 1, 'Kim fehlte', '2027-06-14T00:00:00Z'), (4, 1, 1, 1, 'Später', '2027-06-16T00:00:00Z');
		INSERT INTO room_events (match_id, seq, type, payload, created_at) VALUES
			(1, 1, 'open', '{}', '2027-06-14T00:00:00Z'), (1, 2, 'warning', '{"playerName":"Kim"}', '2027-06-14T00:00:00Z'),
			(1, 3, 'warning', '{"playerName":"Kim"}', '2027-06-16T00:00:00Z')`)
	pruned(t, s.PruneWarnings, pruneNow, 1)
	if got := strings.Join(names(t, s.db, `SELECT id || ':' || points || ':' || reason || ':' || coalesce(warning_id, '-') FROM point_deductions ORDER BY id`), " "); got != "1:2::- 2:1:Kamera aus:2 3:1::- 4:1:Später:-" {
		t.Errorf("deductions %s", got)
	}
	if got := strings.Join(names(t, s.db, "SELECT seq || type FROM room_events ORDER BY seq"), " "); got != "1open 3warning" {
		t.Errorf("room %s", got)
	}
	if _, err := s.Room(context.Background(), 1); err != nil {
		t.Errorf("room with a gap: %v", err)
	}
}

func TestPruneDuelTexts(t *testing.T) {
	s, ctx := duelLeague(t), context.Background()
	duelToReview(t, s)
	rev := duelRevision(t, s, duelAfter)
	duelDo(t, s, duelMgrB, duelAfter, draft.DuelCommand{Type: draft.ActDispute, Note: "SECRET dispute"})
	duelDo(t, s, duelAdmin, duelAfter, draft.DuelCommand{Type: draft.ActCloseDispute, Note: "SECRET closed"})
	rev = duelRevision(t, s, duelAfter)
	duelDo(t, s, duelAdmin, duelAfter, draft.DuelCommand{Type: draft.ActConfirm, Team: draft.SideA, Revision: rev, Note: "SECRET by phone"})
	duelDo(t, s, duelMgrB, duelAfter, draft.DuelCommand{Type: draft.ActConfirm, Revision: rev})
	if err := s.ReopenDachResult(ctx, 10, 1, "SECRET reopened", i64(1)); err != nil {
		t.Fatal(err)
	}
	// The result's own stamps are the real time, the room's the test's.
	mustExec(t, s, "UPDATE dach_results SET published_at = ?1, superseded_at = ?1, reason = 'SECRET reason'", stamp(duelAfter))
	mustExec(t, s, "UPDATE audit_log SET at = ?", stamp(duelAfter))
	before, err := s.DuelRoom(ctx, 10, duelAfter)
	if err != nil {
		t.Fatal(err)
	}

	secrets := func() int {
		return count(t, s, `SELECT (SELECT count(*) FROM room_events WHERE payload LIKE '%SECRET %') + (SELECT count(*) FROM duel_admin_confirmations WHERE reason LIKE '%SECRET%')
			+ (SELECT count(*) FROM dach_results WHERE reason || reopen_reason LIKE '%SECRET%') + (SELECT count(*) FROM audit_log WHERE detail LIKE '%SECRET %')`)
	}
	held := secrets()
	later := duelAfter.AddDate(0, DuelTextMonths, 0)
	pruned(t, s.PruneDuelTexts, later, 0)
	// A matchday that ended later keeps what the room and the results hold.
	mustExec(t, s, "INSERT INTO matchdays (id, season_id, no, date_from, date_to) SELECT 900, season_id, 90, '2027-04-01', '2027-04-30' FROM matches WHERE id = 10")
	mustExec(t, s, "UPDATE matches SET matchday_id = 900 WHERE id = 10")
	if _, err := s.PruneDuelTexts(ctx, later.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := secrets(); n == 0 || n >= held {
		t.Fatalf("%d of %d texts left before the matchday's two months are over", n, held)
	}
	if _, err := s.PruneDuelTexts(ctx, time.Date(2027, 7, 1, 3, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if n := secrets(); n != 0 {
		t.Errorf("%d texts left", n)
	}
	after, err := s.DuelRoom(ctx, 10, duelAfter)
	if err != nil || len(after.Events) != len(before.Events) {
		t.Fatalf("%d events, %v, want %d", len(after.Events), err, len(before.Events))
	}
	if _, err := draft.ReplayDuel(after, duelAfter); err != nil {
		t.Errorf("replay without the texts: %v", err)
	}
	pruned(t, s.PruneDuelTexts, pruneNow, 0)
}

func TestPruneDuelRulings(t *testing.T) {
	s, ctx := dachResultStore(t), context.Background()
	if _, err := s.PublishDachResult(ctx, fromRoom(t, s, 4, 10, levelDuel(10, 30))); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordDachRuling(ctx, 4, 1, DachRuling{Winner: "a", Note: "SECRET", By: 102}); err != nil {
		t.Fatal(err)
	}
	pruned(t, s.PruneDuelTexts, pruneNow, 2)
	if got := names(t, s.db, "SELECT winner || decided_by || ruling_note FROM dach_results"); got[0] != "aruling"+PrunedText {
		t.Errorf("result %s", got)
	}
	if n := count(t, s, "SELECT count(*) FROM audit_log WHERE detail LIKE '%SECRET%'"); n != 0 {
		t.Errorf("%d log entries with the ruling", n)
	}
}

func TestPruneRulingsOfAPublishedTransition(t *testing.T) {
	s, ctx := transitionFixture(t), context.Background()
	id := readyTransition(t, s)
	level := league.TieScore{TablesUpper: 2, TablesLower: 2, GamesUpper: 4, GamesLower: 4}
	tr, err := s.Transition(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, tie := range tr.Ties {
		if err := s.RecordTransitionTie(ctx, id, tie.ID, level, &league.TieRuling{Winner: tie.Upper.Team, Reason: "SECRET"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.PublishTransition(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{
		"ruling = 'x'", "ruling = NULL", "tables_upper = 3, ruling = '" + PrunedText + "'",
		"winner_team_id = (SELECT min(id) FROM teams), ruling = '" + PrunedText + "'", "recorded_by = NULL",
	} {
		if _, err := s.db.Exec("UPDATE transition_ties SET " + change); err == nil {
			t.Errorf("a published tie took %s", change)
		}
	}
	// Two ties and their two log entries.
	pruned(t, s.PruneDuelTexts, pruneNow, 4)
	if n := count(t, s, "SELECT count(*) FROM transition_ties WHERE ruling = ?", PrunedText); n != 2 {
		t.Errorf("%d rulings pruned", n)
	}
	if n := count(t, s, "SELECT count(*) FROM audit_log WHERE detail LIKE '%SECRET%'"); n != 0 {
		t.Errorf("%d log entries with a ruling", n)
	}
}

func TestPruneAccounts(t *testing.T) {
	s, ctx := openTest(t), context.Background()
	admin, _ := signUp(t, s, "admin@example.org", "admin")
	signUp(t, s, "active@example.org", "judge")
	disabled, _ := signUp(t, s, "disabled@example.org", "judge")
	recent, _ := signUp(t, s, "recent@example.org", "judge")
	invite := func(email string, at time.Time) {
		t.Helper()
		if _, err := s.Invite(ctx, email, []string{"judge"}, nil, at); err != nil {
			t.Fatal(err)
		}
	}
	limit := pruneNow.AddDate(0, -UnusedAccountMonths, 0)
	invite("unused@example.org", limit.AddDate(0, 0, -1))
	invite("again@example.org", limit.AddDate(0, 0, -30))
	mustExec(t, s, "UPDATE accounts SET disabled_at = ? WHERE id = ?", stamp(limit.AddDate(0, 0, -1)), disabled.ID)
	mustExec(t, s, "UPDATE accounts SET disabled_at = ? WHERE id = ?", stamp(limit.AddDate(0, 0, 1)), recent.ID)
	// Invites are logged with the real time.
	mustExec(t, s, "UPDATE audit_log SET at = (SELECT created_at FROM accounts WHERE email = target) WHERE action = 'account.invite'")
	invite("again@example.org", limit.AddDate(0, 0, 1))
	mustExec(t, s, "UPDATE audit_log SET at = ? WHERE id = (SELECT max(id) FROM audit_log)", stamp(limit.AddDate(0, 0, 1)))

	mustExec(t, s, `INSERT INTO streamers (id, slug, name, bio, public, created_at, account_id) SELECT 1, 'sol', 'Sol', 'Hallo', 1, '2027-01-01T00:00:00Z', id
		FROM accounts WHERE email = 'unused@example.org'`)
	mustExec(t, s, `INSERT INTO contact_messages (topic, name, email, message, created_at) VALUES ('other', 'U', 'unused@example.org', 'Bitte ein neuer Link', '2029-06-14T00:00:00Z')`)

	pruned(t, s.PruneAccounts, pruneNow, 2)
	if got := names(t, s.db, "SELECT slug || name || bio || public || coalesce(account_id, '-') FROM streamers"); got[0] != "solSolHallo1-" {
		t.Errorf("streamer profile %v", got)
	}
	if n := count(t, s, "SELECT count(*) FROM contact_messages"); n != 1 {
		t.Error("the message about the lost invite is gone")
	}
	if got := strings.Join(names(t, s.db, "SELECT email FROM accounts WHERE erased_at IS NULL ORDER BY id"), " "); got != "admin@example.org active@example.org recent@example.org again@example.org" {
		t.Errorf("left %s", got)
	}
	if n := count(t, s, "SELECT count(*) FROM audit_log WHERE target LIKE 'unused@%' OR target LIKE 'disabled@%'"); n != 0 {
		t.Errorf("%d log entries with an erased address", n)
	}
	pruned(t, s.PruneAccounts, pruneNow, 0)

	mustExec(t, s, "UPDATE accounts SET disabled_at = '2029-01-01T00:00:00Z' WHERE id = ?", admin.ID)
	pruned(t, s.PruneAccounts, pruneNow, 0)
}

func TestPruneOfficeNotes(t *testing.T) {
	s := dachResultStore(t)
	mustExec(t, s, `INSERT INTO team_cost_shares (season_id, team_id, status, paid_on, note, updated_at) VALUES
			(4, 1, 'paid', '2027-03-01', 'SECRET', '2027-06-14T00:00:00Z'), (4, 2, 'waived', NULL, 'neu', '2027-06-16T00:00:00Z');
		INSERT INTO audit_log (at, action, detail) VALUES
			('2027-06-14T00:00:00Z', 'cost_share.update', '{"from":{"note":null,"status":"open"},"to":{"note":"SECRET","status":"paid"}}'),
			('2027-06-14T00:00:00Z', 'quali.bo3s', '{"pairing":1,"reason":"SECRET"}'),
			('2027-06-16T00:00:00Z', 'quali.bo3s', '{"pairing":1,"reason":"neu"}')`)
	pruned(t, s.PruneOfficeNotes, pruneNow, 3)
	if got := strings.Join(names(t, s.db, "SELECT status || ':' || coalesce(note, '-') FROM team_cost_shares ORDER BY team_id"), " "); got != "paid:- waived:neu" {
		t.Errorf("cost shares %s", got)
	}
	if got := strings.Join(names(t, s.db, "SELECT detail FROM audit_log ORDER BY id"), " "); got != `{"from":{"status":"open"},"to":{"status":"paid"}} {"pairing":1} {"pairing":1,"reason":"neu"}` {
		t.Errorf("log %s", got)
	}
	pruned(t, s.PruneOfficeNotes, pruneNow, 0)
}

func TestPruneQualifierReasons(t *testing.T) {
	s, ctx := qualifierRatingStore(t), context.Background()
	entry := QualifierBo3Entry{Tournament: 7, Pairing: 1, Reason: "SECRET", Tables: []QualifierBo3Table{qt(1, elo.StatusCompleted, 11, 21, 2, 1, elo.OutcomeA)}}
	if _, _, err := s.SubmitQualifierBo3s(ctx, entry, nil, qualiNow); err != nil {
		t.Fatal(err)
	}
	entry.BaseRevision, entry.Tables = 1, []QualifierBo3Table{qt(1, elo.StatusCompleted, 11, 21, 0, 2, elo.OutcomeB)}
	if _, _, err := s.SubmitQualifierBo3s(ctx, entry, nil, qualiNow); err != nil {
		t.Fatal(err)
	}
	mustExec(t, s, "UPDATE audit_log SET at = ?", stamp(qualiNow))
	rated := rate(t, s)
	pruned(t, s.PruneOfficeNotes, qualiNow.AddDate(OfficeNoteYears, 0, 0), 0)
	pruned(t, s.PruneOfficeNotes, pruneNow, 4)
	p, err := s.QualifierBo3s(ctx, 1)
	if err != nil || len(p.Revisions) != 2 || p.Revisions[0].Reason != nil || *p.Revisions[1].Reason != PrunedText {
		t.Fatalf("revisions %+v, %v", p.Revisions, err)
	}
	if got := rate(t, s); !slices.Equal(got, rated) {
		t.Errorf("games %v, want %v", got, rated)
	}
	if n := count(t, s, "SELECT count(*) FROM audit_log WHERE detail LIKE '%SECRET%'"); n != 0 {
		t.Errorf("%d log entries with a reason", n)
	}
}
