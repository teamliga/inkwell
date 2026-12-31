package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"inkwell/internal/draft"
	"inkwell/internal/roster"
)

// stakeholderLeague adds to dachLeague: players 1–6 on team 1 and 13–18 on
// team 2, account 4 a result deputy for player 2, accounts 6 and 7 nobody.
func stakeholderLeague(t *testing.T) *Store {
	t.Helper()
	s := dachLeague(t)
	mustJoin(t, s, 1, preseason, span(1, 6)...)
	mustJoin(t, s, 2, preseason, span(13, 18)...)
	linkAccount(t, s, 4, 2)
	if _, err := s.GrantDeputy(context.Background(), 4, 1, 4, 2, []roster.Permission{roster.PermResult}, ptr[int64](2), preseason); err != nil {
		t.Fatal(err)
	}
	mustExec(t, s, `INSERT INTO accounts (id, email, name, password_hash) VALUES
		(6, 'six@example.org', 'Six', 'x'), (7, 'seven@example.org', 'Seven', 'x')`)
	return s
}

// linkAccount verifies the account as the player's, which deputy grants
// need once player_accounts is migrated.
func linkAccount(t *testing.T, s *Store, account, player int64) {
	t.Helper()
	if ok, err := stakeholderTable(context.Background(), s.db, "player_accounts"); err != nil || !ok {
		return
	}
	mustExec(t, s, `INSERT INTO player_accounts (player_id, account_id, reason, verified_at) VALUES (?, ?, 'test', '2027-01-01T00:00:00Z')`, player, account)
}

func TestDuelAdminConfirmation(t *testing.T) {
	s := stakeholderLeague(t)
	ctx := context.Background()
	mustExec(t, s, `INSERT INTO room_events (match_id, seq, type, team_id, account_id, payload, created_at) VALUES
		(10, 1, 'open', NULL, NULL, '{}', '2027-02-20T11:00:00Z'),
		(10, 2, 'confirm', 1, 1, '{"team":"a","revision":1}', '2027-02-20T12:00:00Z'),
		(10, 3, 'check_in', NULL, 2, '{"team":"a"}', '2027-02-20T12:00:00Z')`)
	adminActor := draft.DuelActor{Account: 1, Role: draft.RoleAdmin}
	teamActor := draft.DuelActor{Account: 2, Role: draft.RoleTeam, Side: draft.SideA, Rights: draft.RightConfirm}
	confirm := draft.DuelCommand{Type: draft.ActConfirm, Team: draft.SideA, Revision: 1}

	for _, note := range []string{"", " \t\n", strings.Repeat("x", 1001), "\u200b", "\u3164\u2800", "ok\u202egnorw", "a\x07b", "a\u2028b", "\xff"} {
		cmd := confirm
		cmd.Note = note
		if _, err := DuelAdminConfirmReason(adminActor, cmd); !errors.Is(err, ErrConfirmReason) {
			t.Fatalf("note %q: %v", note, err)
		}
	}
	cmd := confirm
	cmd.Note = "  Manager offline, confirmed by phone  "
	reason, err := DuelAdminConfirmReason(adminActor, cmd)
	if err != nil || reason != "Manager offline, confirmed by phone" {
		t.Fatalf("reason: %q %v", reason, err)
	}
	if r, err := DuelAdminConfirmReason(teamActor, confirm); r != "" || err != nil {
		t.Fatalf("team confirmation needs no reason: %q %v", r, err)
	}
	if r, err := DuelAdminConfirmReason(adminActor, draft.DuelCommand{Type: draft.ActCheckIn}); r != "" || err != nil {
		t.Fatalf("other command: %q %v", r, err)
	}

	room := draft.DuelRoom{Match: draft.Match{ID: 10, SeasonID: 4, TeamA: 1, TeamB: 2}}
	confirmEv := draft.Event{Seq: 2, Type: draft.EvConfirm, Payload: []byte(`{"team":"a","revision":1}`)}
	checkIn := draft.Event{Seq: 3, Type: draft.EvCheckIn, Payload: []byte(`{"team":"a"}`)}
	record := func(actor draft.DuelActor, reason string, evs ...draft.Event) error {
		return s.Write(ctx, func(tx *sql.Tx) error {
			return recordDuelAdminConfirmations(ctx, tx, room, actor, reason, evs, inMD1)
		})
	}
	if err := record(teamActor, "", confirmEv); err != nil {
		t.Fatal(err)
	}
	if err := record(adminActor, reason, checkIn, confirmEv); err != nil {
		t.Fatal(err)
	}
	got, err := s.DuelAdminConfirmations(ctx, 10)
	if err != nil || len(got) != 1 {
		t.Fatalf("confirmations: %+v %v", got, err)
	}
	if c := got[0]; c.TeamID != 1 || c.Revision != 1 || c.EventSeq != 2 || c.AccountID == nil || *c.AccountID != 1 ||
		c.Reason != reason || c.ConfirmedAt != stamp(inMD1) {
		t.Fatalf("confirmation: %+v", c)
	}
	var detail string
	if err := s.db.QueryRow("SELECT detail FROM audit_log WHERE action = 'duel.admin_confirm' AND account_id = 1").Scan(&detail); err != nil ||
		!strings.Contains(detail, `"reason":"Manager offline`) || !strings.Contains(detail, `"revision":1`) || !strings.Contains(detail, `"team":1`) {
		t.Fatalf("audit: %s %v", detail, err)
	}
	if err := record(adminActor, reason, confirmEv); err == nil {
		t.Fatal("same confirm event recorded twice")
	}

	// Without a valid exception the confirm event is rolled back with it.
	appendAndRecord := func(c DuelAdminConfirmation) error {
		return s.Write(ctx, func(tx *sql.Tx) error {
			ev := draft.Event{Type: draft.EvConfirm, Team: ptr[int64](2), Account: ptr[int64](1), Payload: []byte(`{"team":"b","revision":1}`), At: inMD1}
			if err := appendRoomEvents(ctx, tx, 10, ev); err != nil {
				return err
			}
			c.EventSeq = 4
			return recordDuelAdminConfirmation(ctx, tx, c, inMD1)
		})
	}
	mustExec(t, s, "INSERT INTO account_roles (account_id, role) VALUES (7, 'admin')")
	for _, tc := range []struct {
		c   DuelAdminConfirmation
		err error
	}{
		{DuelAdminConfirmation{MatchID: 10, TeamID: 2, Revision: 1, AccountID: ptr[int64](1), Reason: "  "}, ErrConfirmReason},
		{DuelAdminConfirmation{MatchID: 10, TeamID: 2, Revision: 1, AccountID: ptr[int64](2), Reason: "why"}, ErrNotAdmin},
		{DuelAdminConfirmation{MatchID: 10, TeamID: 2, Revision: 1, Reason: "why"}, ErrNotAdmin},
		{DuelAdminConfirmation{MatchID: 10, TeamID: 3, Revision: 1, AccountID: ptr[int64](1), Reason: "why"}, ErrNotInMatch},
		{DuelAdminConfirmation{MatchID: 10, TeamID: 2, Revision: 1, AccountID: ptr[int64](1), Reason: "a\u200bb"}, ErrConfirmReason},
		// The exception must name the event's actor, team and revision.
		{DuelAdminConfirmation{MatchID: 10, TeamID: 1, Revision: 1, AccountID: ptr[int64](1), Reason: "why"}, ErrConfirmEvent},
		{DuelAdminConfirmation{MatchID: 10, TeamID: 2, Revision: 2, AccountID: ptr[int64](1), Reason: "why"}, ErrConfirmEvent},
		{DuelAdminConfirmation{MatchID: 10, TeamID: 2, Revision: 1, AccountID: ptr[int64](7), Reason: "why"}, ErrConfirmEvent},
	} {
		if err := appendAndRecord(tc.c); !errors.Is(err, tc.err) {
			t.Fatalf("%+v: %v, want %v", tc.c, err, tc.err)
		}
	}
	var events int
	if err := s.db.QueryRow("SELECT count(*) FROM room_events WHERE match_id = 10").Scan(&events); err != nil || events != 3 {
		t.Fatalf("rolled back confirm events remain: %d %v", events, err)
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		return recordDuelAdminConfirmation(ctx, tx, DuelAdminConfirmation{MatchID: 10, EventSeq: 3, TeamID: 1, Revision: 1, AccountID: ptr[int64](1), Reason: "why"}, inMD1)
	}); err == nil {
		t.Fatal("recorded against a check-in event")
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		return recordDuelAdminConfirmation(ctx, tx, DuelAdminConfirmation{MatchID: 10, EventSeq: 99, TeamID: 1, Revision: 1, AccountID: ptr[int64](1), Reason: "why"}, inMD1)
	}); !errors.Is(err, ErrConfirmEvent) {
		t.Fatalf("recorded against a missing event: %v", err)
	}
	if err := appendAndRecord(DuelAdminConfirmation{MatchID: 10, TeamID: 2, Revision: 1, AccountID: ptr[int64](1), Reason: "Team B unreachable"}); err != nil {
		t.Fatal(err)
	}
	hist, err := s.DuelAdminConfirmationHistory(ctx, 4)
	if err != nil || len(hist) != 2 || hist[0].TeamID != 2 || hist[0].Reason != "Team B unreachable" || hist[1].EventSeq != 2 ||
		hist[0].TeamA.ID != 1 || hist[0].TeamB.ID != 2 || hist[0].TeamA.Name == "" || strings.Contains(hist[0].Admin, "@") {
		t.Fatalf("history: %+v %v", hist, err)
	}
	if other, err := s.DuelAdminConfirmationHistory(ctx, 3); err != nil || len(other) != 0 {
		t.Fatalf("history of another season: %+v %v", other, err)
	}
	if _, err := s.db.Exec(`INSERT INTO duel_admin_confirmations (match_id, event_seq, team_id, revision, account_id, reason, confirmed_at)
		VALUES (10, 2, 1, 2, 1, '   ', '2027-02-20T12:00:00Z')`); err == nil {
		t.Fatal("schema accepted a blank reason")
	}
}
