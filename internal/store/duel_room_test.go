package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"inkwell/internal/draft"
	"inkwell/internal/roster"
)

var duelKickoff = time.Date(2027, 3, 25, 18, 0, 0, 0, time.UTC)

func duelAt(before time.Duration) time.Time { return duelKickoff.Add(-before) }

var (
	duelEarly   = duelAt(2 * time.Hour)
	duelReveal  = duelAt(25 * time.Minute)
	duelCheckIn = duelAt(15 * time.Minute)
	duelRolling = duelAt(10 * time.Minute)
	duelRound2  = duelKickoff.Add(50 * time.Minute)
	duelAfter   = duelKickoff.Add(2 * time.Hour)
)

func who(account int64) DuelWho { return DuelWho{Account: &account} }

var (
	duelAdmin = DuelWho{Account: duelPtr(int64(1)), Admin: true}
	duelMgrA  = who(2)
	duelMgrB  = who(3)
	// Player 2's account, a deputy of team 1 for results only.
	duelDeputyA = who(4)
	duelNobody  = who(5)
)

const legalList = "4 Card 01\n4 Card 02\n4 Card 03\n4 Card 04\n4 Card 05\n4 Card 06\n4 Card 07\n4 Card 08\n" +
	"4 Card 09\n4 Card 10\n4 Card 11\n4 Card 12\n4 Card 13\n4 Card 14\n4 Card 15"

// duelLeague is dachLeague's match 10 (crows 1 v badgers 2, regular,
// matchday 1) with players 1–6 on team 1 and 11–16 on team 2, each with a
// legal deck 100+player for the match, and an illegal deck 199 of player 1.
func duelLeague(t *testing.T) *Store {
	t.Helper()
	s := dachLeague(t)
	mustJoin(t, s, 1, preseason, span(1, 6)...)
	mustJoin(t, s, 2, preseason, span(11, 16)...)
	mustExec(t, s, "INSERT INTO sets (code, lorcast_id, name, released_at) VALUES ('1', 'set_1', 'One', '2023-08-18')")
	for i := 1; i <= 15; i++ {
		name := fmt.Sprintf("Card %02d", i)
		mustExec(t, s, `INSERT INTO cards (id, set_code, collector_number, name, match_key, cost, ink, inkable, types, rarity, core_legality)
			VALUES (?, '1', ?, ?, ?, 1, 'amber', 1, 'Character', 'Common', 'legal')`, fmt.Sprintf("c%d", i), fmt.Sprint(i), name, strings.ToLower(name))
	}
	for _, side := range []struct{ team, base int64 }{{1, 0}, {2, 10}} {
		for i := int64(1); i <= 6; i++ {
			p := side.base + i
			mustExec(t, s, `INSERT INTO deck_submissions (id, match_id, team_id, slot, player_id, inks, list, submitted_at)
				VALUES (?, 10, ?, ?, ?, 'amber', ?, '2027-03-25T12:00:00Z')`, 100+p, side.team, i, p, legalList+fmt.Sprintf("\n# SECRET-%d", p))
		}
	}
	mustExec(t, s, `INSERT INTO deck_submissions (id, match_id, team_id, slot, player_id, inks, list, submitted_at)
		VALUES (199, 10, 1, 7, 1, 'amber', '4 Card 01', '2027-03-25T12:00:00Z')`)
	mustExec(t, s, `INSERT INTO player_accounts (player_id, account_id, reason, verified_at) VALUES (2, 4, 'Test', '2027-01-01T00:00:00Z')`)
	if _, err := s.GrantDeputy(context.Background(), 4, 1, 4, 2, []roster.Permission{roster.PermResult}, nil, preseason); err != nil {
		t.Fatal(err)
	}
	return s
}

func duelLineup(players ...int64) draft.DuelCommand {
	c := draft.DuelCommand{Type: draft.ActLineup}
	for _, p := range players {
		c.Lineup = append(c.Lineup, draft.LineupEntry{Player: p, Deck: 100 + p})
	}
	return c
}

func duelDo(t *testing.T, s *Store, w DuelWho, now time.Time, cmds ...draft.DuelCommand) DuelDone {
	t.Helper()
	var done DuelDone
	for _, c := range cmds {
		var err error
		if done, err = s.DuelCommand(context.Background(), 10, c, w, now); err != nil {
			t.Fatalf("%+v by %v: %v", c, *w.Account, err)
		}
	}
	return done
}

func duelRefused(t *testing.T, s *Store, w DuelWho, now time.Time, cmd draft.DuelCommand, want error) {
	t.Helper()
	before := roomEventCount(t, s, 10)
	_, err := s.DuelCommand(context.Background(), 10, cmd, w, now)
	var refusal *DuelRefusal
	if !errors.Is(err, want) || (errors.Is(want, draft.ErrForbidden) && !errors.As(err, &refusal)) {
		t.Fatalf("%+v: err = %v, want %v", cmd, err, want)
	}
	if n := roomEventCount(t, s, 10); n != before {
		t.Fatalf("a refused %s wrote %d events", cmd.Type, n-before)
	}
}

func roomEventCount(t *testing.T, s *Store, match int64) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM room_events WHERE match_id = ?", match).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func duelView(t *testing.T, s *Store, w DuelWho, now time.Time) draft.DuelView {
	t.Helper()
	ctx := context.Background()
	r, err := s.DuelRoom(ctx, 10, now)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.DuelActor(ctx, r, w, now)
	if err != nil {
		t.Fatal(err)
	}
	st, err := draft.ReplayDuel(r, now)
	if err != nil {
		t.Fatal(err)
	}
	return draft.ProjectDuel(r, st, a, now)
}

// duelToReview plays match 10 to a 4–0 for team 1, both teams' managers
// acting, up to the confirmations.
func duelToReview(t *testing.T, s *Store) {
	t.Helper()
	duelDo(t, s, duelMgrA, duelEarly, duelLineup(1, 2, 3, 4))
	duelDo(t, s, duelMgrB, duelEarly, duelLineup(11, 12, 13, 14))
	duelDo(t, s, duelMgrA, duelCheckIn, draft.DuelCommand{Type: draft.ActCheckIn})
	duelDo(t, s, duelMgrB, duelCheckIn, draft.DuelCommand{Type: draft.ActCheckIn})
	duelDo(t, s, duelMgrA, duelRolling, draft.DuelCommand{Type: draft.ActRoll, Value: 15})
	duelDo(t, s, duelMgrB, duelRolling, draft.DuelCommand{Type: draft.ActRoll, Value: 3})
	seat := func(p int64) draft.DuelCommand { return draft.DuelCommand{Type: draft.ActSeat, Player: p} }
	duelDo(t, s, duelMgrA, duelRolling, seat(1))
	duelDo(t, s, duelMgrB, duelRolling, seat(11), seat(12))
	duelDo(t, s, duelMgrA, duelRolling, seat(2))
	duelDo(t, s, duelMgrB, duelRolling, seat(13))
	duelDo(t, s, duelMgrA, duelRolling, seat(3))
	sweep := func(now time.Time, table int) {
		duelDo(t, s, duelMgrA, now, draft.DuelCommand{Type: draft.ActGame, Table: table, Game: 1, Winner: draft.SideA})
		duelDo(t, s, duelMgrB, now, draft.DuelCommand{Type: draft.ActChoose, Table: table, Game: 2, OnPlay: draft.SideB})
		duelDo(t, s, duelMgrA, now, draft.DuelCommand{Type: draft.ActGame, Table: table, Game: 2, Winner: draft.SideA})
	}
	duelDo(t, s, duelMgrA, duelKickoff, draft.DuelCommand{Type: draft.ActStart, Table: 1}, draft.DuelCommand{Type: draft.ActStart, Table: 2})
	sweep(duelRound2, 1)
	sweep(duelRound2, 2)
	duelDo(t, s, duelMgrA, duelRound2, draft.DuelCommand{Type: draft.ActStart, Table: 3}, draft.DuelCommand{Type: draft.ActStart, Table: 4})
	sweep(duelAfter, 3)
	sweep(duelAfter, 4)
}

func duelRevision(t *testing.T, s *Store, now time.Time) int64 {
	t.Helper()
	r, err := s.DuelRoom(context.Background(), 10, now)
	if err != nil {
		t.Fatal(err)
	}
	st, err := draft.ReplayDuel(r, now)
	if err != nil {
		t.Fatal(err)
	}
	return st.Revision
}

func TestDuelShownLiveUntilPlayed(t *testing.T) {
	s := duelLeague(t)
	ctx := context.Background()
	shown := func(when string, live, review bool) {
		t.Helper()
		m, err := s.Match(ctx, 10)
		if err != nil {
			t.Fatal(err)
		}
		if m.IsLive != live || m.InReview != review {
			t.Errorf("%s: shown live %v, in review %v", when, m.IsLive, m.InReview)
		}
	}
	duelToReview(t, s)
	shown("all games played", false, true)
	duelDo(t, s, duelAdmin, duelAfter, draft.DuelCommand{Type: draft.ActVoid, Table: 4, Game: 2, Note: "Tippfehler"})
	shown("a game taken back", true, false)
	duelDo(t, s, duelMgrA, duelAfter, draft.DuelCommand{Type: draft.ActGame, Table: 4, Game: 2, Winner: draft.SideA})
	shown("played again", false, true)

	rev := duelRevision(t, s, duelAfter)
	confirm := draft.DuelCommand{Type: draft.ActConfirm, Revision: rev}
	duelDo(t, s, duelMgrA, duelAfter, confirm)
	done := duelDo(t, s, duelMgrB, duelAfter, confirm)
	shown("published", false, false)
	if err := s.ReopenDachResult(ctx, 10, done.Published.Revision, "Einspruch", duelPtr(int64(1))); err != nil {
		t.Fatal(err)
	}
	shown("reopened", false, true)
	duelDo(t, s, duelAdmin, duelAfter, draft.DuelCommand{Type: draft.ActReset})
	shown("reset", false, false)
}

func TestDuelRoomPublishesOnceConfirmed(t *testing.T) {
	s := duelLeague(t)
	ctx := context.Background()
	duelToReview(t, s)
	var live bool
	if err := s.db.QueryRow("SELECT is_live FROM matches WHERE id = 10").Scan(&live); err != nil || !live {
		t.Fatalf("live while playing: %v %v", live, err)
	}
	rev := duelRevision(t, s, duelAfter)
	confirm := draft.DuelCommand{Type: draft.ActConfirm, Revision: rev}
	if d := duelDo(t, s, duelDeputyA, duelAfter, confirm); d.Published != nil {
		t.Fatal("published after one confirmation")
	}
	if decks, _ := s.PublicDecks(ctx, DeckFilter{Match: duelPtr(int64(10))}); len(decks) != 0 {
		t.Fatalf("decks public before publication: %d", len(decks))
	}
	done := duelDo(t, s, duelMgrB, duelAfter, confirm)
	if done.Published == nil || !done.Published.Changed || done.Published.Winner != draft.SideA || done.Published.TablesA != 4 {
		t.Fatalf("publication: %+v", done.Published)
	}
	var source string
	var sourceRev, confirmedA, confirmedB int64
	if err := s.db.QueryRow(`SELECT source, source_revision, confirmed_a, confirmed_b FROM dach_results
		WHERE match_id = 10 AND superseded_at IS NULL`).Scan(&source, &sourceRev, &confirmedA, &confirmedB); err != nil {
		t.Fatal(err)
	}
	if source != "room" || sourceRev != rev || confirmedA != 4 || confirmedB != 3 {
		t.Errorf("stored result: %s %d by %d/%d", source, sourceRev, confirmedA, confirmedB)
	}
	var hasResult, published bool
	if err := s.db.QueryRow("SELECT has_result, published, is_live FROM matches WHERE id = 10").Scan(&hasResult, &published, &live); err != nil {
		t.Fatal(err)
	}
	if !hasResult || !published || live {
		t.Errorf("match after publication: result %v published %v live %v", hasResult, published, live)
	}
	if v := duelView(t, s, duelNobody, duelAfter); v.Phase != draft.DuelPhasePublished || v.Lineups.A.Players == nil {
		t.Errorf("spectator after publication: phase %s, lineup %v", v.Phase, v.Lineups.A.Players)
	}

	decks, err := s.PublicDecks(ctx, DeckFilter{Match: duelPtr(int64(10))})
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, d := range decks {
		ids = append(ids, d.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []int64{101, 102, 103, 104, 111, 112, 113, 114}) {
		t.Errorf("public decks %v, want the eight played", ids)
	}
	if d, _ := s.PublicDeck(ctx, 105); d != nil {
		t.Error("an unplayed deck is public")
	}

	duelRefused(t, s, duelAdmin, duelAfter, draft.DuelCommand{Type: draft.ActReset}, ErrDuelPublished)
	if err := s.ReopenDachResult(ctx, 10, 1, "Test", duelPtr(int64(1))); err != nil {
		t.Fatal(err)
	}
	if decks, _ := s.PublicDecks(ctx, DeckFilter{Match: duelPtr(int64(10))}); len(decks) != 0 {
		t.Errorf("decks of a reopened result stay public: %d", len(decks))
	}
	duelDo(t, s, duelAdmin, duelAfter, draft.DuelCommand{Type: draft.ActReset})
	if v := duelView(t, s, duelMgrA, duelAfter); len(v.Tables) != 0 && v.Tables[0].A.Player != nil {
		t.Errorf("reset kept the seats: %+v", v.Tables[0])
	}
}

func TestDuelRoomPublicationIsAtomic(t *testing.T) {
	s := duelLeague(t)
	duelToReview(t, s)
	rev := duelRevision(t, s, duelAfter)
	// A later room revision already published (say before a restore) makes
	// this one stale: the confirmation that would publish it must not stick.
	mustExec(t, s, `INSERT INTO dach_results (match_id, revision, source, source_revision, digest, tables_a, tables_b,
		tables_drawn, games_a, games_b, points_a, points_b, winner, decided_by, published_at)
		VALUES (10, 1, 'room', ?, 'x', 0, 4, 0, 0, 8, 0, 3, 'b', 'tables', '2027-03-25T21:00:00Z')`, rev+1000)
	duelDo(t, s, duelMgrA, duelAfter, draft.DuelCommand{Type: draft.ActConfirm, Revision: rev})
	before := roomEventCount(t, s, 10)
	_, err := s.DuelCommand(context.Background(), 10, draft.DuelCommand{Type: draft.ActConfirm, Revision: rev}, duelMgrB, duelAfter)
	if !errors.Is(err, ErrDachStaleRevision) {
		t.Fatalf("err = %v", err)
	}
	if n := roomEventCount(t, s, 10); n != before {
		t.Errorf("the failed publication left %d room events", n-before)
	}
	var results int
	if err := s.db.QueryRow("SELECT count(*) FROM dach_results WHERE match_id = 10").Scan(&results); err != nil || results != 1 {
		t.Errorf("dach_results rows %d %v", results, err)
	}
	if v := duelView(t, s, duelMgrB, duelAfter); v.Phase != draft.DuelPhaseReview || v.Result.Confirmed.B != nil {
		t.Errorf("room after the failed publication: %s, confirmed b %v", v.Phase, v.Result.Confirmed.B)
	}
}

func TestDuelRoomAdminConfirmation(t *testing.T) {
	s := duelLeague(t)
	ctx := context.Background()
	duelToReview(t, s)
	rev := duelRevision(t, s, duelAfter)
	confirmA := draft.DuelCommand{Type: draft.ActConfirm, Team: draft.SideA, Revision: rev}
	for _, note := range []string{"", "   "} {
		c := confirmA
		c.Note = note
		duelRefused(t, s, duelAdmin, duelAfter, c, ErrConfirmReason)
	}
	auditCount := func() int {
		t.Helper()
		var n int
		if err := s.db.QueryRow("SELECT count(*) FROM audit_log WHERE action = 'duel.admin_confirm'").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// The exception is written with the event or not at all: an account
	// whose admin role is gone in the database writes neither.
	mustExec(t, s, "DELETE FROM account_roles WHERE account_id = 1 AND role = 'admin'")
	c := confirmA
	c.Note = "Manager offline"
	before := roomEventCount(t, s, 10)
	if _, err := s.DuelCommand(ctx, 10, c, duelAdmin, duelAfter); !errors.Is(err, ErrNotAdmin) {
		t.Fatalf("err = %v", err)
	}
	if n := roomEventCount(t, s, 10); n != before || auditCount() != 0 {
		t.Fatalf("a failed exception left %d events, %d audit rows", n-before, auditCount())
	}
	mustExec(t, s, "INSERT INTO account_roles (account_id, role) VALUES (1, 'admin')")

	c.Note = "  Manager offline, confirmed by phone  "
	duelDo(t, s, duelAdmin, duelAfter, c)
	got, err := s.DuelAdminConfirmations(ctx, 10)
	if err != nil || len(got) != 1 {
		t.Fatalf("confirmations %+v %v", got, err)
	}
	var evAccount int64
	var evType string
	if err := s.db.QueryRow("SELECT type, account_id FROM room_events WHERE match_id = 10 AND seq = ?", got[0].EventSeq).
		Scan(&evType, &evAccount); err != nil {
		t.Fatal(err)
	}
	if g := got[0]; evType != draft.EvConfirm || evAccount != 1 || g.TeamID != 1 || g.Revision != rev || g.AccountID == nil || *g.AccountID != 1 ||
		g.Reason != "Manager offline, confirmed by phone" || auditCount() != 1 {
		t.Fatalf("confirmation %+v on %s by %d, %d audit rows", g, evType, evAccount, auditCount())
	}

	// Not both sides, an admin neither.
	duelRefused(t, s, duelAdmin, duelAfter, draft.DuelCommand{Type: draft.ActConfirm, Team: draft.SideB, Revision: rev, Note: "x"}, draft.ErrSameConfirmer)

	// Dispute, close, reconfirm: a new revision, so the same admin's new
	// exception for team 1 is its own row.
	duelDo(t, s, duelMgrB, duelAfter, draft.DuelCommand{Type: draft.ActDispute, Note: "Tisch 4"})
	duelDo(t, s, duelAdmin, duelAfter, draft.DuelCommand{Type: draft.ActCloseDispute, Note: "geklärt"})
	duelRefused(t, s, duelAdmin, duelAfter, c, draft.ErrRevision)
	rev2 := duelRevision(t, s, duelAfter)
	c.Revision = rev2
	duelDo(t, s, duelAdmin, duelAfter, c)
	done := duelDo(t, s, duelMgrB, duelAfter, draft.DuelCommand{Type: draft.ActConfirm, Revision: rev2})
	if done.Published == nil {
		t.Fatal("not published after both confirmations")
	}
	if got, _ := s.DuelAdminConfirmations(ctx, 10); len(got) != 2 || got[1].Revision != rev2 || auditCount() != 2 {
		t.Fatalf("after the reconfirmation: %+v, %d audit rows", got, auditCount())
	}
	var sourceRev, confirmedA, confirmedB int64
	if err := s.db.QueryRow(`SELECT source_revision, confirmed_a, confirmed_b FROM dach_results
		WHERE match_id = 10 AND superseded_at IS NULL`).Scan(&sourceRev, &confirmedA, &confirmedB); err != nil {
		t.Fatal(err)
	}
	if sourceRev != rev2 || confirmedA != 1 || confirmedB != 3 {
		t.Errorf("stored result: revision %d by %d/%d", sourceRev, confirmedA, confirmedB)
	}
}

func TestDuelRoomPermissions(t *testing.T) {
	s := duelLeague(t)
	duelRefused(t, s, duelDeputyA, duelEarly, duelLineup(1, 2, 3, 4), draft.ErrForbidden)
	duelRefused(t, s, duelNobody, duelEarly, duelLineup(1, 2, 3, 4), draft.ErrForbidden)
	duelRefused(t, s, DuelWho{}, duelEarly, duelLineup(1, 2, 3, 4), draft.ErrForbidden)
	duelRefused(t, s, duelMgrB, duelEarly, duelLineup(1, 2, 3, 4), draft.ErrLineup)
	duelRefused(t, s, duelMgrA, duelEarly, draft.DuelCommand{Type: draft.ActLineup,
		Lineup: []draft.LineupEntry{{Player: 1, Deck: 199}, {Player: 2, Deck: 102}, {Player: 3, Deck: 103}, {Player: 4, Deck: 104}}}, draft.ErrLineup)

	// Player 6 leaves: no longer eligible, so no longer in a lineup.
	if err := s.LeaveDACHRoster(context.Background(), 4, 1, 6, nil, duelEarly.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	duelRefused(t, s, duelMgrA, duelEarly, duelLineup(1, 2, 3, 6), draft.ErrLineup)
	duelDo(t, s, duelMgrA, duelEarly, duelLineup(1, 2, 3, 4))

	ctx := context.Background()
	r, err := s.DuelRoom(ctx, 10, duelEarly)
	if err != nil {
		t.Fatal(err)
	}
	for w, want := range map[*DuelWho]draft.DuelActor{
		&duelMgrA:    {Account: 2, Role: draft.RoleTeam, Side: draft.SideA, Rights: draft.RightManage | draft.RightReport | draft.RightConfirm},
		&duelDeputyA: {Account: 4, Role: draft.RoleTeam, Side: draft.SideA, Rights: draft.RightReport | draft.RightConfirm},
		&duelNobody:  {Account: 5, Role: draft.RoleSpectator},
		&duelAdmin:   {Account: 1, Role: draft.RoleAdmin},
	} {
		if a, err := s.DuelActor(ctx, r, *w, duelEarly); err != nil || a != want {
			t.Errorf("actor %d: %+v %v, want %+v", *w.Account, a, err, want)
		}
	}
	// A deputy whose player leaves the roster loses the grant's rights.
	if err := s.LeaveDACHRoster(ctx, 4, 1, 2, nil, duelEarly.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if a, err := s.DuelActor(ctx, r, duelDeputyA, duelEarly.Add(2*time.Minute)); err != nil || a.Role != draft.RoleSpectator {
		t.Errorf("lapsed deputy: %+v %v", a, err)
	}
}

func TestDuelRoomPrivacy(t *testing.T) {
	s := duelLeague(t)
	duelDo(t, s, duelMgrA, duelEarly, duelLineup(1, 2, 3, 4))
	duelDo(t, s, duelMgrB, duelEarly, duelLineup(11, 12, 13, 14))
	for _, w := range []DuelWho{duelMgrB, duelNobody, {}} {
		if v := duelView(t, s, w, duelEarly); v.Lineups.A.Players != nil || !v.Lineups.A.Submitted {
			t.Errorf("%v sees team 1's lineup before the reveal: %+v", w.Account, v.Lineups.A)
		}
	}
	own := duelView(t, s, duelMgrA, duelEarly)
	if own.Lineups.A.Players == nil || (*own.Lineups.A.Players)[0].List == nil {
		t.Fatal("a team can't read its own lineup")
	}
	revealed := duelView(t, s, duelMgrB, duelReveal)
	if revealed.Lineups.A.Players == nil {
		t.Fatal("no reveal at T−30")
	}
	for _, p := range *revealed.Lineups.A.Players {
		if p.List != nil || p.Deck != nil {
			t.Errorf("opposing list or deck id at the reveal: %+v", p)
		}
	}
	var audit string
	if err := s.db.QueryRow("SELECT group_concat(detail, '|') FROM audit_log WHERE action = 'duel.lineup'").Scan(&audit); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(audit, "SECRET") || strings.Contains(audit, "Card 01") {
		t.Errorf("the audit log holds a list: %s", audit)
	}
}

func TestDuelRoomConcurrentCommands(t *testing.T) {
	s := duelLeague(t)
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w, players := duelMgrA, []int64{1, 2, 3, 4}
			if i%2 == 1 {
				w, players = duelMgrB, []int64{11, 12, 13, 14}
			}
			_, errs[i] = s.DuelCommand(context.Background(), 10, duelLineup(players...), w, duelEarly)
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, draft.ErrUnchanged):
			t.Errorf("concurrent lineup: %v", err)
		}
	}
	if ok != 2 {
		t.Errorf("%d lineups written, want one per team", ok)
	}
	var seqs []int64
	rows, err := s.db.Query("SELECT seq FROM room_events WHERE match_id = 10 ORDER BY seq")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var n int64
		rows.Scan(&n)
		seqs = append(seqs, n)
	}
	if !slices.Equal(seqs, []int64{1, 2}) {
		t.Errorf("seqs %v", seqs)
	}
}

func TestDuelRoomOptions(t *testing.T) {
	s := duelLeague(t)
	opts, err := s.DuelOptions(context.Background(), 10, draft.SideA, duelEarly)
	if err != nil {
		t.Fatal(err)
	}
	if len(opts) != 6 || opts[0].ID != 1 || !opts[0].Eligible {
		t.Fatalf("options: %+v", opts)
	}
	legal := map[int64]bool{}
	for _, d := range opts[0].Decks {
		legal[d.ID] = d.Legal
	}
	if !legal[101] || legal[199] || len(legal) != 2 {
		t.Errorf("player 1's decks: %v", legal)
	}
}

func TestDuelRoomFormatIsolation(t *testing.T) {
	s := duelLeague(t)
	ctx := context.Background()
	mustExec(t, s, `INSERT INTO season_teams (season_id, team_id, division) VALUES (3, 2, 1);
		INSERT INTO matchdays (id, season_id, no, date_from, date_to) VALUES (31, 3, 1, '2026-02-23', '2026-03-08');
		INSERT INTO matches (id, season_id, matchday_id, stage, team_a, team_b, scheduled_at)
			VALUES (30, 3, 31, 'regular', 1, 2, '2026-03-01T18:00:00Z')`)

	if _, err := s.DuelRoom(ctx, 30, duelEarly); !errors.Is(err, ErrNotDuel) {
		t.Errorf("legacy match as duel: %v", err)
	}
	legacy, err := s.Room(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := draft.Replay(legacy, duelEarly); !errors.Is(err, draft.ErrFormat) {
		t.Errorf("duel replayed as legacy room: %v", err)
	}
	admin := draft.Actor{Account: 1, Viewer: draft.Viewer{Role: draft.RoleAdmin}}
	if _, err := s.RoomCommand(ctx, 10, draft.Command{Type: draft.ActOpen}, admin, duelEarly); !errors.Is(err, draft.ErrFormat) {
		t.Errorf("legacy command in a duel: %v", err)
	}
	if r, err := s.Room(ctx, 30); err != nil || r.Match.Format != "" {
		t.Errorf("legacy room format %q %v", r.Match.Format, err)
	}

	insert := func(match, seq int64, typ string) error {
		_, err := s.db.Exec(`INSERT INTO room_events (match_id, seq, type, created_at) VALUES (?, ?, ?, '2027-03-25T12:00:00Z')`, match, seq, typ)
		return err
	}
	for i, typ := range draft.DuelEventTypes {
		if err := insert(10, int64(1000+i), typ); err != nil {
			t.Errorf("duel event %s refused: %v", typ, err)
		}
	}
	for _, typ := range []string{draft.EvPick, draft.EvSeated, draft.EvWarning, draft.EvDeckApprove} {
		if err := insert(10, 2000, typ); err == nil {
			t.Errorf("legacy event %s in a duel", typ)
		}
	}
	for _, typ := range []string{draft.EvLineup, draft.EvSeat, draft.EvPublish, draft.EvConfirm} {
		if err := insert(30, 1, typ); err == nil {
			t.Errorf("duel event %s in a legacy room", typ)
		}
	}
	if err := insert(30, 1, draft.EvPick); err != nil {
		t.Errorf("legacy event refused: %v", err)
	}
	if _, err := s.db.Exec("UPDATE matches SET competition_format = 'legacy' WHERE id = 10"); err == nil {
		t.Error("a duel with events changed format")
	}
	rebuilt, _, err := s.ReconstructDrafts(ctx, nil, nil)
	if err != nil || slices.Contains(rebuilt, 10) {
		t.Errorf("reconstruct touched the duel: %v %v", rebuilt, err)
	}
}

func TestDuelRoomFailsClosedWithoutRosters(t *testing.T) {
	s := duelLeague(t)
	mustExec(t, s, "DROP TABLE team_deputies")
	ctx := context.Background()
	if _, err := s.DuelRoom(ctx, 10, duelEarly); !errors.Is(err, ErrDuelRosterUnavailable) {
		t.Errorf("view: %v", err)
	}
	if _, err := s.DuelCommand(ctx, 10, draft.DuelCommand{Type: draft.ActOpen}, duelAdmin, duelEarly); !errors.Is(err, ErrDuelRosterUnavailable) {
		t.Errorf("command: %v", err)
	}
	if n := roomEventCount(t, s, 10); n != 0 {
		t.Errorf("%d events written", n)
	}
}

func TestDuelOptionsExcludeErasedPlayerWithSavedDeck(t *testing.T) {
	s := duelLeague(t)
	mustExec(t, s, "UPDATE players SET erased_at='2026-01-01T00:00:00Z' WHERE id=1")
	opts, err := s.DuelOptions(context.Background(), 10, draft.SideA, duelEarly)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range opts {
		if o.ID == 1 && o.Eligible {
			t.Fatal("erased player eligible with saved deck")
		}
	}
}

func TestDuelIsPublicFromTheFirstSeat(t *testing.T) {
	s := duelLeague(t)
	want := func(when string, published bool) {
		t.Helper()
		if _, live, p := duelMatchFlags(t, s); live || p != published {
			t.Errorf("%s: live %v, published %v", when, live, p)
		}
		if n := len(duelView(t, s, duelNobody, duelRolling).Tables); (n > 0) != published {
			t.Errorf("%s: spectators see %d tables", when, n)
		}
	}
	upToSeating := func() {
		duelDo(t, s, duelMgrA, duelEarly, duelLineup(1, 2, 3, 4))
		duelDo(t, s, duelMgrB, duelEarly, duelLineup(11, 12, 13, 14))
		duelDo(t, s, duelMgrA, duelCheckIn, draft.DuelCommand{Type: draft.ActCheckIn})
		duelDo(t, s, duelMgrB, duelCheckIn, draft.DuelCommand{Type: draft.ActCheckIn})
		duelDo(t, s, duelMgrA, duelRolling, draft.DuelCommand{Type: draft.ActRoll, Value: 15})
		duelDo(t, s, duelMgrB, duelRolling, draft.DuelCommand{Type: draft.ActRoll, Value: 3})
	}
	seat := func(p int64) draft.DuelCommand { return draft.DuelCommand{Type: draft.ActSeat, Player: p} }
	upToSeating()
	want("rolled", false)
	duelDo(t, s, duelMgrA, duelRolling, seat(1))
	want("first seat", true)

	duelDo(t, s, duelAdmin, duelRolling, draft.DuelCommand{Type: draft.ActReset})
	upToSeating()
	want("after a reset", false)
	duelDo(t, s, duelMgrA, duelRolling, seat(1))
	want("seated again", true)

	duelDo(t, s, duelMgrB, duelRolling, seat(11), seat(12))
	duelDo(t, s, duelMgrA, duelRolling, seat(2))
	duelDo(t, s, duelMgrB, duelRolling, seat(13))
	duelDo(t, s, duelMgrA, duelRolling, seat(3))
	duelDo(t, s, duelAdmin, duelRolling, draft.DuelCommand{Type: draft.ActNoShow, Team: draft.SideB, Revision: duelRevision(t, s, duelRolling)})
	duelDo(t, s, duelAdmin, duelRolling, draft.DuelCommand{Type: draft.ActVoidNoShow, Note: "doch da", Revision: duelRevision(t, s, duelRolling)})
	want("voided no-show", true)

	duelDo(t, s, duelAdmin, duelRolling, draft.DuelCommand{Type: draft.ActNoShow, Team: draft.SideB, Revision: duelRevision(t, s, duelRolling)})
	if err := s.ReopenDachResult(context.Background(), 10, 2, "geprüft", duelPtr(int64(1))); err != nil {
		t.Fatal(err)
	}
	want("reopened no-show", true)
}

func TestOverviewListsDisputedResults(t *testing.T) {
	s := duelLeague(t)
	ctx := context.Background()
	var season int64
	if err := s.db.QueryRow("SELECT season_id FROM matches WHERE id = 10").Scan(&season); err != nil {
		t.Fatal(err)
	}
	disputed := func(when string) []DisputedResult {
		t.Helper()
		o, err := s.Overview(ctx, season, duelAfter)
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		return o.DisputedResults
	}
	duelToReview(t, s)
	if got := disputed("in review"); len(got) != 0 {
		t.Fatalf("in review: %+v", got)
	}
	duelDo(t, s, duelMgrB, duelAfter, draft.DuelCommand{Type: draft.ActDispute, Note: "Tisch 4"})
	got := disputed("disputed")
	if len(got) != 1 || got[0].ID != 10 || got[0].Matchday != 1 || got[0].Team != got[0].TeamB {
		t.Fatalf("disputed: %+v", got)
	}
	duelDo(t, s, duelAdmin, duelAfter, draft.DuelCommand{Type: draft.ActCloseDispute, Note: "geklärt"})
	if got := disputed("closed"); len(got) != 0 {
		t.Fatalf("closed: %+v", got)
	}
	duelDo(t, s, duelMgrA, duelAfter, draft.DuelCommand{Type: draft.ActDispute, Note: "Tisch 1"})
	if got := disputed("disputed again"); len(got) != 1 || got[0].Team != got[0].TeamA {
		t.Fatalf("disputed again: %+v", got)
	}
	duelDo(t, s, duelAdmin, duelAfter, draft.DuelCommand{Type: draft.ActReset})
	if got := disputed("reset"); len(got) != 0 {
		t.Fatalf("reset: %+v", got)
	}

	// A team disputes a reopened no-show; the admin then lets the duel be played.
	duelDo(t, s, duelAdmin, duelAfter, draft.DuelCommand{Type: draft.ActNoShow, Team: draft.SideB, Revision: duelRevision(t, s, duelAfter)})
	if err := s.ReopenDachResult(ctx, 10, 1, "Team B war da", duelPtr(int64(1))); err != nil {
		t.Fatal(err)
	}
	duelDo(t, s, duelMgrB, duelAfter, draft.DuelCommand{Type: draft.ActDispute, Note: "Wir waren da"})
	if got := disputed("disputed no-show"); len(got) != 1 {
		t.Fatalf("disputed no-show: %+v", got)
	}
	duelDo(t, s, duelAdmin, duelAfter, draft.DuelCommand{Type: draft.ActVoidNoShow, Note: "gespielt wird", Revision: duelRevision(t, s, duelAfter)})
	if got := disputed("voided no-show"); len(got) != 0 {
		t.Fatalf("voided no-show: %+v", got)
	}
	if v := duelView(t, s, duelAdmin, duelAfter); v.Result == nil || v.Result.Disputed {
		t.Error("the room is still disputed after the no-show was voided")
	}
}
