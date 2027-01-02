package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"inkwell/internal/draft"
)

var roomStart = time.Date(2026, 11, 16, 18, 30, 0, 0, time.UTC)

type roomActors struct {
	admin, judge, a, b draft.Actor
}

// roomLeague: season 1 with teams 1 (a) and 2 (b), players 1-3 and 4-6, and
// match 1 at roomStart (stage) judged by judge@example.org, with decks
// 7101-7103 for a and 7201-7203 for b, all handed in two hours before.
func roomLeague(t *testing.T, stage string) (*Store, roomActors) {
	t.Helper()
	s := openTest(t)
	admin, _ := signUp(t, s, "admin@example.org", "admin")
	judge, _ := signUp(t, s, "judge@example.org", "judge")
	ma, _ := signUp(t, s, "a@example.org", "manager")
	mb, _ := signUp(t, s, "b@example.org", "manager")
	matchday := "1"
	if stage != "regular" {
		matchday = "NULL"
	}
	mustExec(t, s, fmt.Sprintf(`
		INSERT INTO seasons (id, name, is_current) VALUES (1, 'Saison 3', 1);
		INSERT INTO teams (id, slug, name) VALUES (1, 'a', 'A'), (2, 'b', 'B');
		INSERT INTO season_teams (season_id, team_id, division) VALUES (1, 1, 1), (1, 2, 1);
		INSERT INTO matchdays (id, season_id, no, date_from, date_to) VALUES (1, 1, 1, '2026-11-16', '2026-11-29');
		INSERT INTO players (id, slug, name) VALUES (1, 'p1', 'P1'), (2, 'p2', 'P2'), (3, 'p3', 'P3'), (4, 'p4', 'P4'), (5, 'p5', 'P5'), (6, 'p6', 'P6');
		INSERT INTO rosters (season_id, player_id, team_id, role) VALUES (1, 1, 1, 'player'), (1, 2, 1, 'player'), (1, 3, 1, 'player'),
			(1, 4, 2, 'player'), (1, 5, 2, 'player'), (1, 6, 2, 'player');
		INSERT INTO team_managers (team_id, account_id, added_at) VALUES (1, %d, '2026-11-01T00:00:00Z'), (2, %d, '2026-11-01T00:00:00Z');
		INSERT INTO matches (id, season_id, matchday_id, stage, team_a, team_b, scheduled_at, judge_id)
			VALUES (1, 1, %s, '%s', 1, 2, '2026-11-16T18:30:00Z', %d);
		INSERT INTO deck_submissions (id, match_id, team_id, slot, player_id, inks, list, submitted_at) VALUES
			(7101, 1, 1, 1, 1, 'amber_steel', '4 SECRET-A1', '2026-11-16T16:30:00Z'),
			(7102, 1, 1, 2, 2, 'ruby_sapphire', '4 SECRET-A2', '2026-11-16T16:30:00Z'),
			(7103, 1, 1, 3, 3, 'emerald', '4 SECRET-A3', '2026-11-16T16:30:00Z'),
			(7201, 1, 2, 1, 4, 'amethyst', '4 SECRET-B1', '2026-11-16T16:30:00Z'),
			(7202, 1, 2, 2, 5, 'ruby_steel', '4 SECRET-B2', '2026-11-16T16:30:00Z'),
			(7203, 1, 2, 3, 6, 'emerald_sapphire', '4 SECRET-B3', '2026-11-16T16:30:00Z');`,
		ma.ID, mb.ID, matchday, stage, judge.ID))
	return s, roomActors{
		admin: draft.Actor{Account: admin.ID, Viewer: draft.Viewer{Role: draft.RoleAdmin}},
		judge: draft.Actor{Account: judge.ID, Viewer: draft.Viewer{Role: draft.RoleJudge}},
		a:     draft.Actor{Account: ma.ID, Viewer: draft.Viewer{Role: draft.RoleTeam, Side: draft.SideA}},
		b:     draft.Actor{Account: mb.ID, Viewer: draft.Viewer{Role: draft.RoleTeam, Side: draft.SideB}},
	}
}

func roomDo(t *testing.T, s *Store, a draft.Actor, now time.Time, cmds ...draft.Command) {
	t.Helper()
	for _, c := range cmds {
		if _, err := s.RoomCommand(context.Background(), 1, c, a, now); err != nil {
			t.Fatalf("%s by %s: %v", c.Type, a.Role, err)
		}
	}
}

var (
	roomCheck   = roomStart.Add(-50 * time.Minute)
	roomPrep    = roomStart.Add(-20 * time.Minute)
	roomSeeding = roomStart.Add(-5 * time.Minute)
)

func roomGame(table, no int, winner string) draft.Command {
	return draft.Command{Type: draft.ActGame, Table: table, Game: no, Winner: winner}
}

// roomSeated: all approved, a wins the roll, tables 7101 v 7202, 7102 v 7201, 7103 v 7203.
func roomSeated(t *testing.T, s *Store, r roomActors) {
	t.Helper()
	for _, id := range []int64{7101, 7102, 7103, 7201, 7202, 7203} {
		roomDo(t, s, r.judge, roomCheck, draft.Command{Type: draft.ActApprove, Deck: id})
	}
	roomDo(t, s, r.a, roomSeeding, draft.Command{Type: draft.ActRoll, Value: 12})
	roomDo(t, s, r.b, roomSeeding, draft.Command{Type: draft.ActRoll, Value: 4})
	roomDo(t, s, r.a, roomSeeding, draft.Command{Type: draft.ActPick, Round: draft.RoundStart, Deck: 7101})
	roomDo(t, s, r.b, roomSeeding, draft.Command{Type: draft.ActPick, Round: draft.RoundStart, Deck: 7201})
	roomDo(t, s, r.a, roomSeeding, draft.Command{Type: draft.ActPick, Round: draft.RoundCounter, Deck: 7102})
	roomDo(t, s, r.b, roomSeeding, draft.Command{Type: draft.ActPick, Round: draft.RoundCounter, Deck: 7202})
}

func rows(t *testing.T, s *Store, query string) string {
	t.Helper()
	rs, err := s.db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	cols, _ := rs.Columns()
	var out []string
	for rs.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rs.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		parts := make([]string, len(vals))
		for i, v := range vals {
			if b, ok := v.([]byte); ok {
				v = string(b)
			}
			parts[i] = fmt.Sprint(v)
		}
		out = append(out, strings.Join(parts, " "))
	}
	return strings.Join(out, "\n")
}

// roomRows is everything a room writes outside room_events.
func roomRows(t *testing.T, s *Store) string {
	t.Helper()
	return strings.Join([]string{
		rows(t, s, "SELECT table_no, player_a, player_b, deck_a, deck_b, ink_a, ink_b FROM pairings WHERE match_id = 1 ORDER BY table_no"),
		rows(t, s, "SELECT table_no, game_no, a_on_play, winner, awarded, overtime, recorded_by, recorded_at FROM games WHERE match_id = 1 ORDER BY 1, 2"),
		rows(t, s, "SELECT published, has_result, is_live, score_a, score_b FROM matches WHERE id = 1"),
		rows(t, s, "SELECT id, approved_by, approved_at, rejected_by, rejected_at, rejected_reason FROM deck_submissions WHERE match_id = 1 ORDER BY id"),
	}, "\n--\n")
}

func TestRoomSeatsAndPublishes(t *testing.T) {
	s, r := roomLeague(t, "regular")
	ctx := context.Background()
	roomDo(t, s, r.judge, roomCheck, draft.Command{Type: draft.ActReject, Deck: 7103, Reason: "Zu wenige Karten"})
	var reason string
	mustQuery(t, s, "SELECT rejected_reason FROM deck_submissions WHERE id = 7103", &reason)
	if reason != "Zu wenige Karten" {
		t.Errorf("rejected_reason = %q", reason)
	}
	decks, err := s.TeamDecks(ctx, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if d := decks[2]; !d.Rejected || d.Approved || d.Reason == nil || *d.Reason != "Zu wenige Karten" {
		t.Errorf("TeamDeck after reject: %+v", d)
	}
	if got := rows(t, s, "SELECT count(*) FROM pairings WHERE match_id = 1"); got != "0" {
		t.Errorf("pairings before seating: %s", got)
	}
	roomSeated(t, s, r)
	if got := rows(t, s, "SELECT table_no, deck_a, deck_b, player_a, player_b, ink_a, ink_b FROM pairings WHERE match_id = 1 ORDER BY 1"); got !=
		"1 7101 7202 1 5 amber_steel ruby_steel\n2 7102 7201 2 4 ruby_sapphire amethyst\n3 7103 7203 3 6 emerald emerald_sapphire" {
		t.Errorf("pairings:\n%s", got)
	}
	if got := rows(t, s, "SELECT published, is_live, has_result FROM matches WHERE id = 1"); got != "1 1 0" {
		t.Errorf("match after seating: %s, want published and live", got)
	}
	roomDo(t, s, r.b, roomStart, roomGame(1, 1, "b"))
	if got := rows(t, s, "SELECT table_no, game_no, a_on_play, winner, recorded_by FROM games WHERE match_id = 1"); got != fmt.Sprintf("1 1 1 b %d", r.b.Account) {
		t.Errorf("games: %s", got)
	}
	var n int
	mustQuery(t, s, "SELECT count(*) FROM room_events WHERE match_id = 1", &n)
	room, err := s.Room(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(room.Events) != n || room.Match.JudgeID == nil || len(room.Decks) != 6 || room.TeamA.Slug != "a" || !room.Match.IsLive {
		t.Errorf("Room: %d events of %d, %+v", len(room.Events), n, room.Match)
	}
	if action, _, _ := lastAudit(t, s); action != "room.game" {
		t.Errorf("last audit %s, want room.game", action)
	}
	if _, err := s.RoomCommand(ctx, 1, roomGame(1, 1, "a"), r.a, roomStart); !errors.Is(err, draft.ErrReported) {
		t.Errorf("second report: %v", err)
	}
}

func TestRoomFinishWritesWhatSaveResultWrites(t *testing.T) {
	s, r := roomLeague(t, "regular")
	ctx := context.Background()
	roomSeated(t, s, r)
	roomDo(t, s, r.a, roomStart, roomGame(1, 1, "a"), roomGame(1, 2, "b"), roomGame(2, 1, "a"), roomGame(2, 2, "a"))
	roomDo(t, s, r.b, roomStart, draft.Command{Type: draft.ActGame, Table: 3, Game: 1, Winner: "draw", Overtime: true},
		draft.Command{Type: draft.ActTableEnd, Table: 3})
	roomDo(t, s, r.judge, roomStart, draft.Command{Type: draft.ActFinish})
	finished := roomRows(t, s)
	if !strings.Contains(finished, "1 1 0 <nil> <nil>") {
		t.Fatalf("after finish:\n%s\nwant published, has_result, not live", finished)
	}
	m, err := s.ResultMatch(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveResult(ctx, 1, Result{Tables: m.Tables, Complete: true}, &r.admin.Account); err != nil {
		t.Fatal(err)
	}
	if again := roomRows(t, s); again != finished {
		t.Errorf("SaveResult of the same result changed rows:\n%s\nvs room finish:\n%s", again, finished)
	}
	var finish string
	mustQuery(t, s, "SELECT payload FROM room_events WHERE match_id = 1 AND type = 'finish'", &finish)
	if finish != `{"scoreA":3,"scoreB":1}` {
		t.Errorf("finish payload %s", finish)
	}
}

func TestRoomKnockoutStillLevelIsRefused(t *testing.T) {
	s, r := roomLeague(t, "final")
	ctx := context.Background()
	roomSeated(t, s, r)
	roomDo(t, s, r.a, roomStart, roomGame(1, 1, "a"), roomGame(1, 2, "b"), roomGame(2, 1, "a"), roomGame(2, 2, "b"),
		roomGame(3, 1, "a"), roomGame(3, 2, "b"))
	if _, err := s.RoomCommand(ctx, 1, draft.Command{Type: draft.ActFinish}, r.judge, roomStart); !errors.Is(err, draft.ErrPhase) {
		t.Errorf("finish 3:3 in a final: %v, want refused", err)
	}
	if got := rows(t, s, "SELECT type FROM room_events WHERE match_id = 1 ORDER BY seq DESC LIMIT 1"); got != "decider_open" {
		t.Errorf("last event %s, want decider_open", got)
	}
	if got := rows(t, s, "SELECT has_result, is_live FROM matches WHERE id = 1"); got != "0 1" {
		t.Errorf("match: %s", got)
	}
	roomDo(t, s, r.a, roomStart, draft.Command{Type: draft.ActPick, Round: draft.RoundDecider, Deck: 7103})
	roomDo(t, s, r.b, roomStart, draft.Command{Type: draft.ActPick, Round: draft.RoundDecider, Deck: 7203})
	roomDo(t, s, r.b, roomStart, roomGame(4, 1, "b"))
	roomDo(t, s, r.judge, roomStart, draft.Command{Type: draft.ActFinish})
	if got := rows(t, s, "SELECT has_result, is_live, published FROM matches WHERE id = 1"); got != "1 0 1" {
		t.Errorf("after the decider: %s", got)
	}
}

func TestReconstructDraftsWritesTheSameRows(t *testing.T) {
	s, r := roomLeague(t, "regular")
	ctx := context.Background()
	roomDo(t, s, r.judge, roomCheck, draft.Command{Type: draft.ActReject, Deck: 7103, Reason: "Falsch"})
	roomSeatedOverride(t, s, r)
	roomDo(t, s, r.a, roomStart, roomGame(1, 1, "a"), roomGame(2, 1, "b"))
	roomDo(t, s, r.judge, roomStart, roomGame(2, 1, "a"))
	live := roomRows(t, s)
	mustExec(t, s, `DELETE FROM pairings WHERE match_id = 1;
		UPDATE matches SET is_live = 0, published = 0 WHERE id = 1;
		UPDATE deck_submissions SET approved_by = NULL, approved_at = NULL, rejected_by = NULL, rejected_at = NULL, rejected_reason = NULL;
		INSERT INTO matches (id, season_id, matchday_id, team_a, team_b, published, has_result) VALUES (2, 1, 1, 2, 1, 1, 1);
		INSERT INTO room_events (match_id, seq, type, payload, created_at) VALUES (2, 1, 'open', '{}', '2026-11-01T00:00:00Z');`)
	rebuilt, skipped, err := s.ReconstructDrafts(ctx, nil, &r.admin.Account)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(rebuilt, skipped) != "[1] [2]" {
		t.Errorf("rebuilt %v, skipped %v", rebuilt, skipped)
	}
	if got := roomRows(t, s); got != live {
		t.Errorf("reconstructed:\n%s\nlive:\n%s", got, live)
	}
	one := int64(1)
	if rebuilt, _, err := s.ReconstructDrafts(ctx, &one, nil); err != nil || len(rebuilt) != 1 {
		t.Errorf("one match: %v, %v", rebuilt, err)
	}
	mustExec(t, s, `INSERT INTO matches (id, season_id, matchday_id, team_a, team_b) VALUES (3, 1, 1, 1, 2);
		INSERT INTO room_events (match_id, seq, type, payload, created_at) VALUES (3, 1, 'game', '{"table":9}', '2026-11-01T00:00:00Z');`)
	_, _, err = s.ReconstructDrafts(ctx, nil, nil)
	var failed ReconstructErrors
	if !errors.As(err, &failed) || len(failed) != 1 || failed[0].Match != 3 {
		t.Errorf("broken room: %v", err)
	}
}

// roomSeatedOverride seats with deck 7103 rejected: the judge overrides.
func roomSeatedOverride(t *testing.T, s *Store, r roomActors) {
	t.Helper()
	for _, id := range []int64{7101, 7102, 7201, 7202, 7203} {
		roomDo(t, s, r.judge, roomCheck, draft.Command{Type: draft.ActApprove, Deck: id})
	}
	roomDo(t, s, r.judge, roomSeeding, draft.Command{Type: draft.ActOverride, Note: "Liste nachgereicht"})
	roomDo(t, s, r.a, roomSeeding, draft.Command{Type: draft.ActRoll, Value: 2})
	roomDo(t, s, r.b, roomSeeding, draft.Command{Type: draft.ActRoll, Value: 19})
	roomDo(t, s, r.b, roomSeeding, draft.Command{Type: draft.ActPick, Round: draft.RoundStart, Deck: 7203})
	roomDo(t, s, r.a, roomSeeding, draft.Command{Type: draft.ActPick, Round: draft.RoundStart, Deck: 7102})
	roomDo(t, s, r.b, roomSeeding, draft.Command{Type: draft.ActPick, Round: draft.RoundCounter, Deck: 7201})
	roomDo(t, s, r.a, roomSeeding, draft.Command{Type: draft.ActPick, Round: draft.RoundCounter, Deck: 7103})
}

func TestResetResultStartsTheRoomOver(t *testing.T) {
	s, r := roomLeague(t, "regular")
	ctx := context.Background()
	roomSeated(t, s, r)
	if err := s.ResetResult(ctx, 1, &r.admin.Account); err != nil {
		t.Fatal(err)
	}
	room, err := s.Room(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if last := room.Events[len(room.Events)-1]; last.Type != draft.EvReset || last.Account == nil || *last.Account != r.admin.Account {
		t.Errorf("last event %+v, want the admin's reset", last)
	}
	st, err := draft.Replay(room, roomCheck)
	if err != nil || st.Phase != draft.PhaseCheck {
		t.Errorf("after reset: %s, %v", st.Phase, err)
	}
	if got := rows(t, s, "SELECT count(*) FROM deck_submissions WHERE approved_at IS NOT NULL OR rejected_at IS NOT NULL"); got != "0" {
		t.Errorf("%s decks keep their review after the reset", got)
	}
	roomDo(t, s, r.judge, roomCheck, draft.Command{Type: draft.ActApprove, Deck: 7101})
}

func TestResubmitRejectedSlot(t *testing.T) {
	s, r := roomLeague(t, "regular")
	ctx := context.Background()
	roomDo(t, s, r.judge, roomCheck, draft.Command{Type: draft.ActReject, Deck: 7101, Reason: "Illegal"},
		draft.Command{Type: draft.ActApprove, Deck: 7102})
	w := DeckWrite{MatchID: 1, TeamID: 1, Slot: 1, PlayerID: 1, Inks: "amber", List: "4 NEU", At: roomPrep, Open: true}
	if _, err := s.SaveDeck(ctx, w, &r.a.Account); err != nil {
		t.Fatalf("resubmitting a rejected slot after the ink reveal: %v", err)
	}
	if got := rows(t, s, "SELECT inks, list, approved_at IS NULL, rejected_at IS NULL, rejected_reason IS NULL FROM deck_submissions WHERE id = 7101"); got != "amber 4 NEU 1 1 1" {
		t.Errorf("resubmitted deck: %s", got)
	}
	var payload string
	mustQuery(t, s, "SELECT payload FROM room_events WHERE match_id = 1 AND type = 'deck_resubmit'", &payload)
	if payload != `{"deck":7101,"team":"a","slot":1,"inks":"amber","late":true}` {
		t.Errorf("deck_resubmit payload %s", payload)
	}
	w.Slot, w.PlayerID = 2, 2
	if _, err := s.SaveDeck(ctx, w, &r.a.Account); !errors.Is(err, ErrDeckSlotTaken) {
		t.Errorf("replacing an approved deck after the reveal: %v", err)
	}
	room, _ := s.Room(ctx, 1)
	st, _ := draft.Replay(room, roomPrep)
	if st.Review(7101).Status != draft.StatusPending || st.Review(7102).Status != draft.StatusApproved {
		t.Errorf("reviews after resubmit: %+v, %+v", st.Review(7101), st.Review(7102))
	}
}

func TestOpenRoomCountsAsInkReveal(t *testing.T) {
	s, r := roomLeague(t, "regular")
	ctx := context.Background()
	early := roomStart.Add(-3 * time.Hour)
	mustExec(t, s, "DELETE FROM deck_submissions WHERE id = 7103")
	roomDo(t, s, r.judge, early, draft.Command{Type: draft.ActOpen})
	if open, err := s.RoomOpened(ctx, 1); err != nil || !open {
		t.Errorf("RoomOpened = %v, %v", open, err)
	}
	w := DeckWrite{MatchID: 1, TeamID: 1, Slot: 1, PlayerID: 1, Inks: "amber", List: "4 NEU", At: early, Open: true}
	if _, err := s.SaveDeck(ctx, w, &r.a.Account); !errors.Is(err, ErrDeckSlotTaken) {
		t.Errorf("changing a deck in an open room: %v", err)
	}
	w.Slot, w.PlayerID = 3, 3
	if _, err := s.SaveDeck(ctx, w, &r.a.Account); err != nil {
		t.Errorf("filling an empty slot in an open room: %v", err)
	}
	if err := s.DeleteDeck(ctx, 1, 1, 3, true, early, &r.a.Account); !errors.Is(err, ErrDeckSlotTaken) {
		t.Errorf("deleting in an open room: %v", err)
	}
}

func TestRoomWarning(t *testing.T) {
	s, r := roomLeague(t, "regular")
	ctx := context.Background()
	var category int64
	mustQuery(t, s, "SELECT id FROM warning_categories WHERE penalty = 'warning' ORDER BY sort_order LIMIT 1", &category)
	player := int64(4)
	_, err := s.RoomCommand(ctx, 1, draft.Command{Type: draft.ActWarn, Team: draft.SideB, Player: &player, Category: category, Note: "zu spät"}, r.judge, roomStart)
	if err != nil {
		t.Fatal(err)
	}
	if got := rows(t, s, "SELECT team_id, player_id, match_id, note FROM warnings"); got != "2 4 1 zu spät" {
		t.Errorf("warning row: %s", got)
	}
	room, _ := s.Room(ctx, 1)
	st, _ := draft.Replay(room, roomStart)
	if len(st.Warnings) != 1 || st.Warnings[0].PlayerName == nil || *st.Warnings[0].PlayerName != "P4" || st.Warnings[0].CategoryName == "" {
		t.Errorf("room warnings %+v", st.Warnings)
	}
	for _, other := range []int64{5, 6} {
		if _, err := s.RoomCommand(ctx, 1, draft.Command{Type: draft.ActWarn, Team: draft.SideB, Player: &other, Category: category}, r.judge, roomStart); err != nil {
			t.Fatal(err)
		}
	}
	// An import that merges P5 into P4 moves the warning, not the room's event.
	mustExec(t, s, "UPDATE warnings SET player_id = 4 WHERE player_id = 5")
	if _, err := s.ErasePlayer(ctx, player, nil); err != nil {
		t.Fatal(err)
	}
	room, _ = s.Room(ctx, 1)
	st, _ = draft.Replay(room, roomStart)
	if len(st.Warnings) != 3 || *st.Warnings[0].PlayerName != ErasedName || *st.Warnings[1].PlayerName != ErasedName || *st.Warnings[2].PlayerName != "P6" {
		t.Errorf("room warnings after erasing P4: %s", rows(t, s, "SELECT payload FROM room_events WHERE type = 'warning' ORDER BY seq"))
	}
	if got := rows(t, s, "SELECT count(*) FROM room_events WHERE instr(payload, 'P4') + instr(payload, 'P5') > 0"); got != "0" {
		t.Errorf("%s room events still name the erased player", got)
	}
	if _, err := s.RoomCommand(ctx, 1, draft.Command{Type: draft.ActWarn, Team: draft.SideB, Category: category}, r.a, roomStart); !errors.Is(err, draft.ErrForbidden) {
		t.Errorf("a team warns: %v", err)
	}
	if got := rows(t, s, "SELECT count(*) FROM warnings"); got != "3" {
		t.Errorf("%s warnings after a refused one", got)
	}
}

func TestLiveRoomGamesDontCountYet(t *testing.T) {
	s, r := roomLeague(t, "regular")
	ctx := context.Background()
	snapshot := func() string {
		standings, err := s.Standings(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		elo, err := s.EloGames(ctx, 1, true)
		if err != nil {
			t.Fatal(err)
		}
		apps, err := s.Appearances(ctx, AppearanceFilter{})
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%+v\n%+v\n%+v", standings, elo, apps)
	}
	before := snapshot()
	roomSeated(t, s, r)
	roomDo(t, s, r.a, roomStart, roomGame(1, 1, "a"), roomGame(1, 2, "a"), roomGame(2, 1, "a"))
	if got := rows(t, s, "SELECT published, is_live FROM matches WHERE id = 1"); got != "1 1" {
		t.Fatalf("match isn't live and published: %s", got)
	}
	if after := snapshot(); after != before {
		t.Errorf("live games count:\nbefore %s\nafter %s", before, after)
	}
}

func TestDemoSeedHasADraftRoom(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	if got := rows(t, s, "PRAGMA foreign_key_check"); got != "" {
		t.Errorf("foreign_key_check: %s", got)
	}
	room, err := s.Room(ctx, 126)
	if err != nil {
		t.Fatal(err)
	}
	if room.Match.JudgeID == nil || room.Match.ScheduledAt == nil || len(room.Decks) != 6 || room.Match.HasResult {
		t.Fatalf("demo room 126: %+v, %d decks", room.Match, len(room.Decks))
	}
	if got := rows(t, s, `SELECT r.role FROM accounts a JOIN account_roles r ON r.account_id = a.id WHERE a.email = 'judge@example.org'`); got != "judge" {
		t.Errorf("demo judge roles: %q", got)
	}
	if got := rows(t, s, fmt.Sprintf(`SELECT a.id = %d FROM accounts a WHERE a.email = 'judge@example.org'`, *room.Match.JudgeID)); got != "1" {
		t.Error("match 126 isn't judged by the demo judge")
	}
	if got := rows(t, s, `SELECT tm.team_id FROM team_managers tm JOIN accounts a ON a.id = tm.account_id WHERE a.email = 'manager2@example.org'`); got != fmt.Sprint(room.Match.TeamB) {
		t.Errorf("manager2 manages %q, want team %d", got, room.Match.TeamB)
	}
	if _, err := draft.Replay(room, time.Now()); err != nil {
		t.Error(err)
	}
}

func TestRoomRefusesReportsOnceAnAdminStoppedIt(t *testing.T) {
	s, r := roomLeague(t, "regular")
	ctx := context.Background()
	roomSeated(t, s, r)
	roomDo(t, s, r.a, roomStart, roomGame(1, 1, "a"))
	if err := s.SetResultLive(ctx, 1, false, &r.admin.Account); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RoomCommand(ctx, 1, roomGame(1, 2, "b"), r.b, roomStart); !errors.Is(err, draft.ErrStopped) {
		t.Errorf("report after the admin stopped the match: %v", err)
	}
	if got := rows(t, s, "SELECT published, is_live FROM matches WHERE id = 1"); got != "0 0" {
		t.Errorf("match after the refused report: %s, want it to stay unpublished", got)
	}
}

func TestNoResubmitOnceTheSeedingBegan(t *testing.T) {
	s, r := roomLeague(t, "regular")
	ctx := context.Background()
	roomDo(t, s, r.judge, roomCheck, draft.Command{Type: draft.ActReject, Deck: 7103, Reason: "Falsch"})
	roomSeatedOverride(t, s, r)
	mustExec(t, s, "DELETE FROM pairings; UPDATE matches SET is_live = 0, published = 0")
	w := DeckWrite{MatchID: 1, TeamID: 1, Slot: 3, PlayerID: 3, Inks: "amber", List: "4 NEU", At: roomSeeding, Open: true}
	if _, err := s.SaveDeck(ctx, w, &r.a.Account); !errors.Is(err, ErrDeckSeeded) {
		t.Errorf("resubmitting after the roll: %v", err)
	}
}

func TestConcurrentRollsAndPicksFollowUpOnce(t *testing.T) {
	s, r := roomLeague(t, "regular")
	ctx := context.Background()
	for _, id := range []int64{7101, 7102, 7103, 7201, 7202, 7203} {
		roomDo(t, s, r.judge, roomCheck, draft.Command{Type: draft.ActApprove, Deck: id})
	}
	both := func(ca, cb draft.Command) {
		t.Helper()
		errs := make(chan error, 2)
		for _, c := range []struct {
			a   draft.Actor
			cmd draft.Command
		}{{r.a, ca}, {r.b, cb}} {
			go func() {
				_, err := s.RoomCommand(ctx, 1, c.cmd, c.a, roomSeeding)
				errs <- err
			}()
		}
		for range 2 {
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
		}
	}
	both(draft.Command{Type: draft.ActRoll, Value: 9}, draft.Command{Type: draft.ActRoll, Value: 2})
	both(draft.Command{Type: draft.ActPick, Round: draft.RoundStart, Deck: 7101}, draft.Command{Type: draft.ActPick, Round: draft.RoundStart, Deck: 7201})
	both(draft.Command{Type: draft.ActPick, Round: draft.RoundCounter, Deck: 7102}, draft.Command{Type: draft.ActPick, Round: draft.RoundCounter, Deck: 7202})
	if got := rows(t, s, "SELECT type, count(*) FROM room_events WHERE type IN ('roll_result', 'reveal', 'seated') GROUP BY type ORDER BY type"); got != "reveal 1\nroll_result 1\nseated 1" {
		t.Errorf("follow-ups:\n%s", got)
	}
	if got := rows(t, s, "SELECT count(*), count(DISTINCT seq), max(seq) FROM room_events"); got != "15 15 15" {
		t.Errorf("events: %s", got)
	}
}

func TestRoomAwardWritesAnAwardedGame(t *testing.T) {
	s, r := roomLeague(t, "final")
	roomSeated(t, s, r)
	roomDo(t, s, r.a, roomStart, roomGame(1, 1, "a"), roomGame(1, 2, "b"), roomGame(2, 1, "a"), roomGame(2, 2, "b"),
		roomGame(3, 1, "a"), roomGame(3, 2, "b"))
	for no := 4; no <= draft.MaxTables; no++ {
		roomDo(t, s, r.a, roomStart, draft.Command{Type: draft.ActPick, Round: draft.RoundDecider, Deck: 7101})
		roomDo(t, s, r.b, roomStart, draft.Command{Type: draft.ActPick, Round: draft.RoundDecider, Deck: 7201})
		roomDo(t, s, r.a, roomStart, draft.Command{Type: draft.ActGame, Table: no, Game: 1, Winner: "draw", Overtime: true})
	}
	roomDo(t, s, r.judge, roomStart, draft.Command{Type: draft.ActAward, Team: draft.SideA})
	if got := rows(t, s, "SELECT winner, awarded, overtime FROM games WHERE match_id = 1 AND table_no = 9"); got != "a 1 1" {
		t.Errorf("table 9: %s", got)
	}
	if got := rows(t, s, "SELECT has_result, is_live, published FROM matches WHERE id = 1"); got != "1 0 1" {
		t.Errorf("match: %s", got)
	}
}

func TestEditorLeavesTheRoomsGamesToTheRoom(t *testing.T) {
	s, r := roomLeague(t, "regular")
	ctx := context.Background()
	roomSeated(t, s, r)
	roomDo(t, s, r.a, roomStart, roomGame(1, 1, "a"))
	before := roomRows(t, s)
	m, err := s.ResultMatch(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !m.RoomSeated {
		t.Fatal("seated match isn't RoomSeated")
	}
	res := Result{Tables: m.Tables}
	res.Tables[0].Games[0].Winner = "b"
	if err := s.SaveResult(ctx, 1, res, &r.admin.Account); !errors.Is(err, ErrRoomHoldsGames) {
		t.Fatalf("incomplete edit of a seated room: %v, want ErrRoomHoldsGames", err)
	}
	if got := roomRows(t, s); got != before {
		t.Errorf("the refused edit changed rows:\n%s\nwas:\n%s", got, before)
	}

	// Stopped, the room still holds the games: going live again replays them.
	if err := s.SetResultLive(ctx, 1, false, &r.admin.Account); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveResult(ctx, 1, res, &r.admin.Account); !errors.Is(err, ErrRoomHoldsGames) {
		t.Errorf("incomplete edit of a stopped room: %v, want ErrRoomHoldsGames", err)
	}

	// A complete result ends the match; the room has nothing left to report.
	res.Complete = true
	if err := s.SaveResult(ctx, 1, res, &r.admin.Account); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RoomCommand(ctx, 1, roomGame(2, 1, "b"), r.b, roomStart); !errors.Is(err, draft.ErrPhase) {
		t.Errorf("report after the editor ended the match: %v, want ErrPhase", err)
	}
	if got := rows(t, s, "SELECT winner FROM games WHERE match_id = 1 AND table_no = 1 AND game_no = 1"); got != "b" {
		t.Errorf("table 1 game 1 = %s, want the editor's b", got)
	}

	// After a reset the editor is free again.
	if err := s.ResetResult(ctx, 1, &r.admin.Account); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveResult(ctx, 1, Result{Tables: res.Tables}, &r.admin.Account); err != nil {
		t.Errorf("incomplete edit after a reset: %v", err)
	}
}

func TestRoomKeepsAnAdminsUnpublish(t *testing.T) {
	s, r := roomLeague(t, "regular")
	ctx := context.Background()
	roomSeated(t, s, r)
	if got := rows(t, s, "SELECT published, is_live FROM matches WHERE id = 1"); got != "1 1" {
		t.Fatalf("seated: %s, want published and live", got)
	}
	if err := s.SetResultPublished(ctx, 1, false, &r.admin.Account); err != nil {
		t.Fatal(err)
	}
	roomDo(t, s, r.a, roomStart, roomGame(1, 1, "a"), roomGame(1, 2, "b"), roomGame(2, 1, "a"), roomGame(2, 2, "a"))
	if got := rows(t, s, "SELECT published, is_live FROM matches WHERE id = 1"); got != "0 1" {
		t.Errorf("after reports: %s, want still unpublished and live", got)
	}
	roomDo(t, s, r.b, roomStart, draft.Command{Type: draft.ActGame, Table: 3, Game: 1, Winner: "draw", Overtime: true},
		draft.Command{Type: draft.ActTableEnd, Table: 3})
	roomDo(t, s, r.judge, roomStart, draft.Command{Type: draft.ActFinish})
	if got := rows(t, s, "SELECT published, is_live, has_result FROM matches WHERE id = 1"); got != "0 0 1" {
		t.Errorf("after finish: %s, want a result waiting to be published", got)
	}
}

func TestRoomMatchBackOnIsPublishedAgain(t *testing.T) {
	s, r := roomLeague(t, "regular")
	ctx := context.Background()
	roomSeated(t, s, r)
	if err := s.SetResultLive(ctx, 1, false, &r.admin.Account); err != nil {
		t.Fatal(err)
	}
	if err := s.SetResultLive(ctx, 1, true, &r.admin.Account); err != nil {
		t.Fatal(err)
	}
	if got := rows(t, s, "SELECT published, is_live FROM matches WHERE id = 1"); got != "1 1" {
		t.Errorf("back on: %s, want published and live", got)
	}
	roomDo(t, s, r.a, roomStart, roomGame(1, 1, "a"))
}
