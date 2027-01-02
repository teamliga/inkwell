package draft

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"inkwell/internal/league"
)

const allRights = RightManage | RightReport | RightConfirm

var (
	mgrA      = DuelActor{1001, RoleTeam, SideA, allRights}
	mgrB      = DuelActor{1002, RoleTeam, SideB, allRights}
	memberA   = DuelActor{1003, RoleTeam, SideA, 0}
	reporterB = DuelActor{1004, RoleTeam, SideB, RightReport}
	onCall    = DuelActor{5, RoleJudge, "", 0}
	duelAdmin = DuelActor{1, RoleAdmin, "", 0}
	viewer    = DuelActor{0, RoleSpectator, "", 0}
)

// duelRoom is team 10 (a) against 20 (b) at kickoff. Team a has players 1–6
// with legal decks 101–106, player 7 not yet eligible and an illegal deck
// 199 of player 1; team b has 11–16 with decks 111–116.
func duelRoom(stage string) *DuelRoom {
	start := kickoff
	r := &DuelRoom{
		Match: Match{ID: 2, SeasonID: 4, TeamA: 10, TeamB: 20, Stage: stage, ScheduledAt: &start, Format: FormatDACH2027},
		TeamA: Team{10, "a-team", "A-Team"}, TeamB: Team{20, "b-team", "B-Team"},
	}
	for i := int64(1); i <= 6; i++ {
		for _, side := range []struct{ team, base int64 }{{10, 0}, {20, 10}} {
			p := side.base + i
			r.Roster = append(r.Roster, Member{side.team, p, fmt.Sprintf("Spieler %d", p), fmt.Sprintf("spieler-%d", p), true, false})
			r.Decks = append(r.Decks, DuelDeck{100 + p, side.team, p, "amber_steel", fmt.Sprintf("4 SECRET-%d", p), true})
		}
	}
	r.Roster = append(r.Roster, Member{10, 7, "Neu", "neu", false, false})
	r.Decks = append(r.Decks, DuelDeck{107, 10, 7, "ruby", "4 SECRET-7", true}, DuelDeck{199, 10, 1, "ruby", "59 cards", false})
	return r
}

func duelDo(r *DuelRoom, a DuelActor, now time.Time, cmd DuelCommand) error {
	s, err := ReplayDuel(*r, now)
	if err != nil {
		return err
	}
	evs, err := ValidateDuel(s, cmd, a, now)
	if err != nil {
		return err
	}
	r.Events = append(r.Events, evs...)
	for _, e := range evs {
		if e.Type == EvSeat {
			r.Match.Published = true
		}
	}
	return nil
}

func duelMust(t *testing.T, r *DuelRoom, a DuelActor, now time.Time, cmds ...DuelCommand) {
	t.Helper()
	for _, c := range cmds {
		if err := duelDo(r, a, now, c); err != nil {
			t.Fatalf("%+v by %s/%s: %v", c, a.Role, a.Side, err)
		}
	}
}

func duelState(t *testing.T, r *DuelRoom, now time.Time) DuelState {
	t.Helper()
	s, err := ReplayDuel(*r, now)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func lineup(players ...int64) DuelCommand {
	c := DuelCommand{Type: ActLineup}
	for _, p := range players {
		c.Lineup = append(c.Lineup, LineupEntry{p, 100 + p})
	}
	return c
}

func duelIs(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}

var (
	early   = before(2 * time.Hour)
	checkIn = before(15 * time.Minute)
	rolling = before(10 * time.Minute)
)

func toRoll(t *testing.T, r *DuelRoom) {
	t.Helper()
	duelMust(t, r, mgrA, early, lineup(1, 2, 3, 4))
	duelMust(t, r, mgrB, early, lineup(11, 12, 13, 14))
	duelMust(t, r, mgrA, checkIn, DuelCommand{Type: ActCheckIn})
	duelMust(t, r, mgrB, checkIn, DuelCommand{Type: ActCheckIn})
}

// toSeating: a wins the roll 15:3 and is Team A.
func toSeating(t *testing.T, r *DuelRoom) {
	t.Helper()
	toRoll(t, r)
	duelMust(t, r, mgrA, rolling, DuelCommand{Type: ActRoll, Value: 15})
	duelMust(t, r, mgrB, rolling, DuelCommand{Type: ActRoll, Value: 3})
}

func seat(p int64) DuelCommand { return DuelCommand{Type: ActSeat, Player: p} }

// toDuelPlaying seats 1:11, 2:12, 3:13, 4:14 and starts round 1.
func toDuelPlaying(t *testing.T, r *DuelRoom) {
	t.Helper()
	toSeating(t, r)
	duelMust(t, r, mgrA, rolling, seat(1))
	duelMust(t, r, mgrB, rolling, seat(11), seat(12))
	duelMust(t, r, mgrA, rolling, seat(2))
	duelMust(t, r, mgrB, rolling, seat(13))
	duelMust(t, r, mgrA, rolling, seat(3))
	duelMust(t, r, mgrA, kickoff, DuelCommand{Type: ActStart, Table: 1}, DuelCommand{Type: ActStart, Table: 2})
}

func duelGame(table, no int, winner string) DuelCommand {
	return DuelCommand{Type: ActGame, Table: table, Game: no, Winner: winner}
}

func bo3(t *testing.T, r *DuelRoom, now time.Time, table int, winners ...string) {
	t.Helper()
	for i, w := range winners {
		duelMust(t, r, mgrA, now, duelGame(table, i+1, w))
	}
}

var (
	round2 = kickoff.Add(50 * time.Minute)
	after  = kickoff.Add(2 * time.Hour)
)

func playAll(t *testing.T, r *DuelRoom, results ...[]string) {
	t.Helper()
	for i, w := range results[:2] {
		bo3(t, r, round2, i+1, w...)
	}
	duelMust(t, r, mgrA, round2, DuelCommand{Type: ActStart, Table: 3}, DuelCommand{Type: ActStart, Table: 4})
	for i, w := range results[2:] {
		bo3(t, r, after, i+3, w...)
	}
}

func TestDuelFormatIsPinned(t *testing.T) {
	r := duelRoom("regular")
	if _, err := Replay(Room{Match: r.Match}, early); !errors.Is(err, ErrFormat) {
		t.Fatalf("legacy replay of a duel: %v", err)
	}
	legacy := r.Match
	legacy.Format = ""
	if _, err := ReplayDuel(DuelRoom{Match: legacy}, early); !errors.Is(err, ErrFormat) {
		t.Fatalf("duel replay of a legacy room: %v", err)
	}
}

func TestDuelClock(t *testing.T) {
	r := duelRoom("regular")
	cases := []struct {
		at    time.Time
		phase string
	}{
		{early, DuelPhaseLineup},
		{before(DuelLineupsBefore + time.Nanosecond), DuelPhaseLineup},
		{before(DuelLineupsBefore), DuelPhaseLocked},
		{before(DuelRevealBefore), DuelPhaseRevealed},
		{before(DuelCheckInBefore), DuelPhaseCheckIn},
		{before(DuelRollBefore), DuelPhaseRoll},
		{kickoff.Add(3 * time.Hour), DuelPhaseRoll},
	}
	for _, c := range cases {
		if got := duelState(t, r, c.at).Phase; got != c.phase {
			t.Errorf("at T%v: %s, want %s", c.at.Sub(kickoff), got, c.phase)
		}
	}
	if next := duelState(t, r, early).NextChange(); next == nil || !next.Equal(before(DuelLineupsBefore)) {
		t.Errorf("next change %v", next)
	}
	r.Match.ScheduledAt = nil
	if s := duelState(t, r, early); s.Phase != DuelPhaseLineup || s.NextChange() != nil {
		t.Errorf("undated: %s %v", s.Phase, s.NextChange())
	}
	duelMust(t, r, duelAdmin, early, DuelCommand{Type: ActOpen})
	if got := duelState(t, r, early).Phase; got != DuelPhaseRoll {
		t.Errorf("opened: %s", got)
	}
}

func TestDuelLineups(t *testing.T) {
	bad := []struct {
		name string
		cmd  DuelCommand
	}{
		{"three players", lineup(1, 2, 3)},
		{"five players", lineup(1, 2, 3, 4, 5)},
		{"a player twice", lineup(1, 2, 3, 3)},
		{"not yet eligible", lineup(1, 2, 3, 7)},
		{"the other team's player", lineup(1, 2, 3, 11)},
		{"an illegal deck", DuelCommand{Type: ActLineup, Lineup: []LineupEntry{{1, 199}, {2, 102}, {3, 103}, {4, 104}}}},
		{"another player's deck", DuelCommand{Type: ActLineup, Lineup: []LineupEntry{{1, 102}, {2, 101}, {3, 103}, {4, 104}}}},
		{"a deck twice", DuelCommand{Type: ActLineup, Lineup: []LineupEntry{{1, 101}, {2, 101}, {3, 103}, {4, 104}}}},
	}
	for _, c := range bad {
		t.Run(c.name, func(t *testing.T) {
			duelIs(t, duelDo(duelRoom("regular"), mgrA, early, c.cmd), ErrLineup)
		})
	}

	r := duelRoom("regular")
	duelIs(t, duelDo(r, memberA, early, lineup(1, 2, 3, 4)), ErrForbidden)
	duelIs(t, duelDo(r, viewer, early, lineup(1, 2, 3, 4)), ErrForbidden)
	duelIs(t, duelDo(r, mgrA, early, DuelCommand{Type: ActLineup, Team: SideB, Lineup: lineup(11, 12, 13, 14).Lineup}), ErrForbidden)
	duelMust(t, r, mgrA, early, lineup(1, 2, 3, 4))
	duelIs(t, duelDo(r, mgrA, early, lineup(1, 2, 3, 4)), ErrUnchanged)
	duelMust(t, r, mgrA, before(DuelLineupsBefore+time.Nanosecond), lineup(1, 2, 3, 5))
	duelIs(t, duelDo(r, mgrA, before(DuelLineupsBefore), lineup(1, 2, 3, 4)), ErrLocked)
	duelIs(t, duelDo(r, mgrB, before(DuelLineupsBefore), lineup(11, 12, 13, 14)), ErrLocked)
	duelIs(t, duelDo(r, duelAdmin, checkIn, lineup(11, 12, 13, 14)), ErrTeam)
	duelMust(t, r, duelAdmin, checkIn, DuelCommand{Type: ActLineup, Team: SideB, Lineup: lineup(11, 12, 13, 14).Lineup})

	// A deck row edited after submission doesn't change the locked lineup.
	r.Decks[0].List = "edited"
	s := duelState(t, r, checkIn)
	if l := s.Lineups[SideA][0]; l.List != "4 SECRET-1" {
		t.Errorf("snapshot list %q", l.List)
	}
}

func TestDuelCheckInAndRoll(t *testing.T) {
	r := duelRoom("regular")
	duelMust(t, r, mgrA, early, lineup(1, 2, 3, 4))
	duelIs(t, duelDo(r, mgrA, before(16*time.Minute), DuelCommand{Type: ActCheckIn}), ErrPhase)
	duelMust(t, r, mgrA, checkIn, DuelCommand{Type: ActCheckIn})
	duelIs(t, duelDo(r, mgrA, checkIn, DuelCommand{Type: ActCheckIn}), ErrUnchanged)
	duelIs(t, duelDo(r, mgrA, checkIn, DuelCommand{Type: ActRoll}), ErrPhase)
	duelIs(t, duelDo(r, mgrA, rolling, DuelCommand{Type: ActRoll}), ErrBlocked)
	if b := duelState(t, r, rolling).Blockers(); strings.Join(b, ",") != "lineup_b,check_in_b" {
		t.Errorf("blockers %v", b)
	}
	duelMust(t, r, duelAdmin, rolling, DuelCommand{Type: ActLineup, Team: SideB, Lineup: lineup(11, 12, 13, 14).Lineup},
		DuelCommand{Type: ActCheckIn, Team: SideB})
	duelIs(t, duelDo(r, memberA, rolling, DuelCommand{Type: ActRoll}), ErrForbidden)
	duelMust(t, r, mgrA, rolling, DuelCommand{Type: ActRoll, Value: 9})
	duelIs(t, duelDo(r, mgrA, rolling, DuelCommand{Type: ActRoll}), ErrRolled)
	duelIs(t, duelDo(r, duelAdmin, rolling, DuelCommand{Type: ActLineup, Team: SideA, Lineup: lineup(1, 2, 3, 5).Lineup}), ErrPhase)
	duelMust(t, r, mgrB, rolling, DuelCommand{Type: ActRoll, Value: 9})
	if s := duelState(t, r, rolling); s.Phase != DuelPhaseRoll || len(s.Rolls) != 1 || !s.Rolls[0].Done {
		t.Fatalf("tie: %s %+v", s.Phase, s.Rolls)
	}
	duelMust(t, r, mgrB, rolling, DuelCommand{Type: ActRoll, Value: 12})
	duelMust(t, r, mgrA, rolling, DuelCommand{Type: ActRoll, Value: 4})
	s := duelState(t, r, rolling)
	if s.Phase != DuelPhaseSeating || s.RollWinner != SideB {
		t.Fatalf("after reroll: %s winner %q", s.Phase, s.RollWinner)
	}
	var blind []string
	for _, tb := range s.Tables {
		blind = append(blind, tb.Blind)
	}
	if got := strings.Join(blind, ""); got != "baab" {
		t.Errorf("blind sides with b as Team A: %s, want baab (A-B-B-A)", got)
	}
}

func TestDuelSeating(t *testing.T) {
	r := duelRoom("regular")
	toSeating(t, r)
	duelIs(t, duelDo(r, mgrB, rolling, seat(11)), ErrSeatTurn)
	duelIs(t, duelDo(r, mgrA, rolling, seat(5)), ErrPlayer)
	duelMust(t, r, mgrA, rolling, seat(1))
	duelIs(t, duelDo(r, mgrA, rolling, seat(2)), ErrSeatTurn)
	duelMust(t, r, mgrB, rolling, seat(11))
	duelIs(t, duelDo(r, mgrB, rolling, seat(11)), ErrPlayer)
	duelMust(t, r, mgrB, rolling, seat(12))
	duelIs(t, duelDo(r, mgrA, rolling, seat(1)), ErrPlayer)
	duelMust(t, r, mgrA, rolling, seat(2))
	duelIs(t, duelDo(r, mgrA, rolling, seat(3)), ErrSeatTurn)

	// The last player of each team sits at table 4 by itself.
	r = duelRoom("regular")
	toSeating(t, r)
	duelMust(t, r, mgrA, rolling, seat(1))
	duelMust(t, r, mgrB, rolling, seat(11), seat(12))
	duelMust(t, r, mgrA, rolling, seat(2))
	duelMust(t, r, mgrB, rolling, seat(13))
	duelMust(t, r, mgrA, rolling, seat(3))
	s := duelState(t, r, rolling)
	if s.Phase != DuelPhasePlaying {
		t.Fatalf("phase %s", s.Phase)
	}
	want := [][2]int64{{1, 11}, {2, 12}, {3, 13}, {4, 14}}
	for i, tb := range s.Tables {
		if tb.PlayerA != want[i][0] || tb.PlayerB != want[i][1] {
			t.Errorf("table %d: %d:%d", tb.No, tb.PlayerA, tb.PlayerB)
		}
	}
	if s.Tables[0].OnPlay(1) != SideA || s.Tables[1].OnPlay(1) != SideB || s.Tables[2].OnPlay(1) != SideB ||
		s.Tables[3].OnPlay(1) != SideA {
		t.Error("blind seat is on the play in game 1")
	}
}

func TestDuelTableStartAndClock(t *testing.T) {
	r := duelRoom("regular")
	toSeating(t, r)
	duelMust(t, r, mgrA, rolling, seat(1))
	duelMust(t, r, mgrB, rolling, seat(11), seat(12))
	duelMust(t, r, mgrA, rolling, seat(2))
	duelMust(t, r, mgrB, rolling, seat(13))
	duelMust(t, r, mgrA, rolling, seat(3))
	duelIs(t, duelDo(r, mgrA, kickoff.Add(-time.Second), DuelCommand{Type: ActStart, Table: 1}), ErrNotReady)
	duelIs(t, duelDo(r, memberA, kickoff, DuelCommand{Type: ActStart, Table: 1}), ErrForbidden)
	duelMust(t, r, reporterB, kickoff, DuelCommand{Type: ActStart, Table: 1})
	duelIs(t, duelDo(r, mgrA, kickoff, DuelCommand{Type: ActStart, Table: 1}), ErrStarted)
	duelIs(t, duelDo(r, mgrA, kickoff, DuelCommand{Type: ActStart, Table: 3}), ErrNotReady)

	s := duelState(t, r, kickoff.Add(time.Minute))
	if next := s.NextChange(); next == nil || !next.Equal(kickoff.Add(DuelTableTime)) {
		t.Errorf("next change %v, want the table's time", next)
	}
	timeUp := kickoff.Add(DuelTableTime)
	callTime := func(table int) DuelCommand { return DuelCommand{Type: ActTime, Table: table} }
	duelIs(t, duelDo(r, mgrA, timeUp.Add(-time.Second), callTime(1)), ErrTooEarly)
	duelMust(t, r, mgrA, kickoff.Add(30*time.Minute), duelGame(1, 1, SideB))
	v := ProjectDuel(*r, duelState(t, r, timeUp), viewer, timeUp)
	if tj := v.Tables[0]; !tj.Overtime || tj.NextOnPlay != nil {
		t.Errorf("table 1 at time: %+v", tj)
	}
	duelIs(t, duelDo(r, viewer, timeUp, callTime(1)), ErrForbidden)
	duelIs(t, duelDo(r, mgrA, timeUp, callTime(3)), ErrGame)
	duelMust(t, r, reporterB, timeUp, callTime(1))
	s = duelState(t, r, timeUp)
	tb := s.Tables[0]
	if !tb.Done() || tb.Outcome() != SideB {
		t.Fatalf("timed table: done %v outcome %q", tb.Done(), tb.Outcome())
	}
	// Ahead 1:0 at time wins the table, with the one game it played.
	if res := s.Result(); res.MatchesA != 0 || res.MatchesB != 1 || res.MatchesDrawn != 0 || res.GamesA != 0 || res.GamesB != 1 {
		t.Errorf("1:0 at time: %+v", res)
	}
	duelIs(t, duelDo(r, mgrA, timeUp, duelGame(1, 2, SideA)), ErrGame)
	duelIs(t, duelDo(r, mgrA, timeUp, callTime(1)), ErrGame)
	duelMust(t, r, mgrA, timeUp, DuelCommand{Type: ActVoid, Table: 1})
	if s := duelState(t, r, timeUp); s.Tables[0].TimeCalled || s.Tables[0].Done() {
		t.Error("voiding the end on time reopens the table")
	}

	// An admin corrects a table without waiting for its clock.
	duelMust(t, r, duelAdmin, kickoff.Add(time.Minute), DuelCommand{Type: ActStart, Table: 2}, callTime(2))
	s = duelState(t, r, kickoff.Add(time.Minute))
	if res := s.Result(); s.Tables[1].Outcome() != "draw" || res.MatchesDrawn != 1 {
		t.Errorf("admin's draw on time at 0:0: %+v, %+v", s.Tables[1], res)
	}
}

func TestDuelGamesAfterTime(t *testing.T) {
	timeUp := kickoff.Add(DuelTableTime)
	r := duelRoom("regular")
	toDuelPlaying(t, r)
	duelMust(t, r, mgrA, kickoff.Add(40*time.Minute), duelGame(1, 1, SideA))
	// The game in progress at time is won in the extra turns.
	duelMust(t, r, mgrA, timeUp.Add(5*time.Minute), duelGame(1, 2, SideA))
	s := duelState(t, r, timeUp.Add(5*time.Minute))
	if tb := s.Tables[0]; tb.Outcome() != SideA || tb.TimeCalled {
		t.Fatalf("won in extra turns: %+v", tb)
	}
	duelIs(t, duelDo(r, mgrA, timeUp.Add(5*time.Minute), DuelCommand{Type: ActTime, Table: 1}), ErrGame)

	r = duelRoom("regular")
	toDuelPlaying(t, r)
	duelMust(t, r, mgrA, kickoff.Add(40*time.Minute), duelGame(1, 1, SideA))
	duelMust(t, r, mgrA, timeUp, duelGame(1, 2, SideB))
	s = duelState(t, r, timeUp)
	if tb := s.Tables[0]; tb.Done() || tb.Outcome() != "" {
		t.Fatalf("1:1 at time: %+v", tb)
	}
	duelMust(t, r, mgrA, timeUp, DuelCommand{Type: ActTime, Table: 1})
	s = duelState(t, r, timeUp)
	tb := s.Tables[0]
	if tb.Outcome() != "draw" || s.Revision != r.Events[len(r.Events)-1].Seq {
		t.Fatalf("drawn on time: %+v rev %d", tb, s.Revision)
	}
	a, b := tb.Wins()
	if a != 1 || b != 1 {
		t.Errorf("games %d:%d", a, b)
	}
}

func TestDuelGames(t *testing.T) {
	r := duelRoom("regular")
	toDuelPlaying(t, r)
	duelIs(t, duelDo(r, viewer, kickoff, duelGame(1, 1, SideA)), ErrForbidden)
	duelIs(t, duelDo(r, onCall, kickoff, duelGame(1, 1, SideA)), ErrForbidden)
	duelIs(t, duelDo(r, mgrA, kickoff, duelGame(1, 2, SideA)), ErrGame)
	duelIs(t, duelDo(r, mgrA, kickoff, duelGame(3, 1, SideA)), ErrGame)
	duelIs(t, duelDo(r, mgrA, kickoff, duelGame(1, 1, "draw")), ErrWinner)
	duelMust(t, r, reporterB, kickoff, duelGame(1, 1, SideA))
	duelIs(t, duelDo(r, mgrB, kickoff, duelGame(1, 1, SideA)), ErrUnchanged)
	duelMust(t, r, mgrA, kickoff, duelGame(1, 2, SideB))
	if g := ProjectDuel(*r, duelState(t, r, kickoff), mgrA, kickoff).Tables[0]; g.Games[0].OnPlay == nil || *g.Games[0].OnPlay != SideA ||
		g.Games[1].OnPlay != nil || g.NextOnPlay != nil {
		t.Errorf("only game 1 has a known start: %+v", g)
	}
	duelMust(t, r, mgrB, kickoff, duelGame(1, 2, SideA))
	s := duelState(t, r, kickoff)
	tb := s.Tables[0]
	if tb.Outcome() != SideA || len(tb.Games) != 2 || tb.Games[1].OnPlay != "" {
		t.Fatalf("after correction: %+v", tb)
	}
	duelIs(t, duelDo(r, mgrA, kickoff, duelGame(1, 3, SideA)), ErrGame)
	duelMust(t, r, mgrA, kickoff, DuelCommand{Type: ActVoid, Table: 1, Game: 2})
	duelIs(t, duelDo(r, mgrA, kickoff, DuelCommand{Type: ActVoid, Table: 1, Game: 2}), ErrGame)
	duelMust(t, r, mgrA, kickoff, DuelCommand{Type: ActVoid, Table: 1, Game: 1})
	if on := duelState(t, r, kickoff).Tables[0].OnPlay(1); on != SideA {
		t.Errorf("game 1 is the blind seat's again: %q", on)
	}
}

func TestDuelOnPlayIsOptional(t *testing.T) {
	r := duelRoom("regular")
	toDuelPlaying(t, r)
	duelMust(t, r, mgrA, kickoff, duelGame(1, 1, SideA))
	onPlay := func(table, game int, side string) DuelCommand {
		return DuelCommand{Type: ActOnPlay, Table: table, Game: game, OnPlay: side}
	}
	duelIs(t, duelDo(r, viewer, kickoff, onPlay(1, 2, SideA)), ErrForbidden)
	duelIs(t, duelDo(r, mgrA, kickoff, onPlay(1, 2, "draw")), ErrWinner)
	duelIs(t, duelDo(r, mgrA, kickoff, onPlay(1, 2, "")), ErrUnchanged)
	duelIs(t, duelDo(r, mgrA, kickoff, onPlay(1, 3, SideA)), ErrGame)
	// The seating fixes who starts game 1.
	duelIs(t, duelDo(r, mgrA, kickoff, onPlay(2, 1, SideA)), ErrGame)
	rev := duelState(t, r, kickoff).Revision
	duelMust(t, r, mgrA, kickoff, onPlay(1, 2, SideA))
	duelIs(t, duelDo(r, mgrB, kickoff, onPlay(1, 2, SideA)), ErrUnchanged)
	duelMust(t, r, reporterB, kickoff, onPlay(1, 2, ""))
	if g := ProjectDuel(*r, duelState(t, r, kickoff), mgrA, kickoff).Tables[0]; g.NextOnPlay != nil {
		t.Errorf("taken back, still %q", *g.NextOnPlay)
	}
	duelMust(t, r, reporterB, kickoff, onPlay(1, 2, SideB))
	if now := duelState(t, r, kickoff).Revision; now != rev {
		t.Errorf("who starts doesn't change the result: revision %d, was %d", now, rev)
	}
	duelMust(t, r, mgrA, kickoff, duelGame(1, 2, SideB))
	starts := func(when, want string) {
		t.Helper()
		if on := duelState(t, r, kickoff).Tables[0].OnPlay(2); on != want {
			t.Errorf("%s: game 2 on the play %q, want %q", when, on, want)
		}
	}
	starts("reported", SideB)
	duelMust(t, r, mgrA, kickoff, duelGame(1, 2, SideA))
	starts("corrected", SideB)
	duelMust(t, r, mgrA, kickoff, DuelCommand{Type: ActVoid, Table: 1, Game: 2})
	starts("voided", SideB)
	duelMust(t, r, mgrA, kickoff, duelGame(1, 1, SideB))
	starts("game 1 corrected", "")
	duelMust(t, r, duelAdmin, kickoff, onPlay(1, 2, SideA))
	starts("entered by an admin", SideA)
	duelMust(t, r, mgrA, kickoff, duelGame(1, 1, SideA))
	starts("game 1 corrected again", "")
}

func TestDuelConfirmAndPublish(t *testing.T) {
	r := duelRoom("regular")
	toDuelPlaying(t, r)
	playAll(t, r, []string{"a", "a"}, []string{"a", "b", "b"}, []string{"b", "a", "a"}, []string{"b", "b"})
	s := duelState(t, r, after)
	if s.Phase != DuelPhaseReview {
		t.Fatalf("phase %s", s.Phase)
	}
	if res := s.Result(); res.MatchesA != 2 || res.MatchesB != 2 || res.GamesA != 5 || res.GamesB != 5 || res.Winner != "" ||
		res.PointsA != 1 || res.PointsB != 1 {
		t.Fatalf("result %+v", res)
	}
	rev := s.Revision
	duelIs(t, duelDo(r, reporterB, after, DuelCommand{Type: ActConfirm, Revision: rev}), ErrForbidden)
	duelIs(t, duelDo(r, mgrA, after, DuelCommand{Type: ActConfirm, Revision: rev - 1}), ErrRevision)
	duelMust(t, r, mgrA, after, DuelCommand{Type: ActConfirm, Revision: rev})
	duelIs(t, duelDo(r, mgrA, after, DuelCommand{Type: ActConfirm, Revision: rev}), ErrUnchanged)

	// b corrects table 4 instead of confirming: a's confirmation lapses.
	duelMust(t, r, mgrB, after, duelGame(4, 2, SideA))
	duelIs(t, duelDo(r, mgrB, after, DuelCommand{Type: ActConfirm, Revision: rev}), ErrPhase)
	duelMust(t, r, mgrB, after, duelGame(4, 3, SideB))
	s = duelState(t, r, after)
	if s.Revision == rev || s.Confirmed[SideA] == s.Revision {
		t.Fatal("an edit invalidates the confirmation")
	}
	rev = s.Revision
	duelMust(t, r, mgrA, after, DuelCommand{Type: ActConfirm, Revision: rev})
	duelMust(t, r, mgrB, after, DuelCommand{Type: ActDispute, Note: "Tisch 4 war 2:1"})
	s = duelState(t, r, after)
	if len(s.Confirmed) != 0 {
		t.Fatalf("a dispute keeps confirmations: %v", s.Confirmed)
	}
	// Both teams and the league see who disputed and why, spectators don't.
	for _, a := range []DuelActor{mgrA, mgrB, duelAdmin} {
		if d := ProjectDuel(*r, s, a, after).Result.Dispute; d == nil || d.Team == nil || *d.Team != SideB || d.Note != "Tisch 4 war 2:1" {
			t.Errorf("dispute as %s sees it: %+v", a.Role, d)
		}
	}
	if res := ProjectDuel(*r, s, viewer, after).Result; res == nil || !res.Disputed || res.Dispute != nil {
		t.Errorf("dispute as a spectator sees it: %+v", res)
	}
	duelIs(t, duelDo(r, mgrA, after, DuelCommand{Type: ActConfirm, Revision: rev}), ErrDisputed)
	duelIs(t, duelDo(r, mgrA, after, DuelCommand{Type: ActCloseDispute}), ErrForbidden)
	duelMust(t, r, duelAdmin, after, DuelCommand{Type: ActCloseDispute, Note: "geklärt"})
	if res := ProjectDuel(*r, duelState(t, r, after), mgrA, after).Result; res.Disputed || res.Dispute != nil {
		t.Errorf("closed dispute: %+v", res)
	}
	// a confirmed before the dispute; closing it unchanged still needs both
	// again, at the revision the dispute began.
	duelIs(t, duelDo(r, mgrB, after, DuelCommand{Type: ActConfirm, Revision: rev}), ErrRevision)
	s = duelState(t, r, after)
	if s.Revision == rev || len(s.ConfirmedBy) != 0 {
		t.Fatalf("a dispute keeps revision %d or confirmers %v", s.Revision, s.ConfirmedBy)
	}
	rev = s.Revision
	duelMust(t, r, mgrB, after, DuelCommand{Type: ActConfirm, Revision: rev})
	if s := duelState(t, r, after); s.Phase != DuelPhaseReview {
		t.Fatalf("published on one confirmation after a dispute: %s", s.Phase)
	}
	duelMust(t, r, mgrA, after, DuelCommand{Type: ActConfirm, Revision: rev})
	s = duelState(t, r, after)
	last := r.Events[len(r.Events)-1]
	if s.Phase != DuelPhasePublished || s.PublishedRevision != rev || last.Type != EvPublish {
		t.Fatalf("not published: %s %d %s", s.Phase, s.PublishedRevision, last.Type)
	}
	var p publishP
	if err := json.Unmarshal(last.Payload, &p); err != nil || p.Result.Winner != SideA || p.Result.GamesA != 6 || p.Result.GamesB != 5 {
		t.Fatalf("publish payload %s", last.Payload)
	}
	sc, err := league.ScoreDuel(s.LeagueDuel())
	if err != nil || string(sc.Winner) != p.Result.Winner || sc.GamesA != 6 || sc.TablesA != 2 || sc.PointsA != 3 {
		t.Fatalf("league score %+v, %v", sc, err)
	}
	publishes := 0
	for _, e := range r.Events {
		if e.Type == EvPublish {
			publishes++
		}
	}
	if publishes != 1 {
		t.Errorf("%d publish events", publishes)
	}

	duelIs(t, duelDo(r, mgrA, after, duelGame(4, 3, SideA)), ErrPhase)
	duelIs(t, duelDo(r, mgrA, after, DuelCommand{Type: ActConfirm, Revision: rev}), ErrPhase)
	duelMust(t, r, duelAdmin, after, duelGame(3, 3, SideB))
	s = duelState(t, r, after)
	if s.Phase != DuelPhaseReview || s.PublishedRevision != rev || s.Result().Winner != SideB {
		t.Fatalf("admin correction: %s %+v", s.Phase, s.Result())
	}
	duelMust(t, r, mgrA, after, DuelCommand{Type: ActConfirm, Revision: s.Revision})
	duelMust(t, r, mgrB, after, DuelCommand{Type: ActConfirm, Revision: s.Revision})
	if s2 := duelState(t, r, after); s2.Phase != DuelPhasePublished || s2.PublishedRevision != s.Revision {
		t.Fatalf("republish: %s", s2.Phase)
	}
}

func TestDuelConfirmerIdentity(t *testing.T) {
	r := duelRoom("regular")
	toDuelPlaying(t, r)
	playAll(t, r, []string{"a", "a"}, []string{"a", "b", "b"}, []string{"b", "a", "a"}, []string{"b", "b"})
	rev := duelState(t, r, after).Revision

	// The confirmer is the account on the event; a payload can't name one.
	duelMust(t, r, duelAdmin, after, DuelCommand{Type: ActConfirm, Team: SideA, Revision: rev, Note: "Manager offline"})
	s := duelState(t, r, after)
	if s.ConfirmedBy[SideA] != duelAdmin.Account || s.ConfirmedBy[SideB] != 0 {
		t.Fatalf("confirmers %v", s.ConfirmedBy)
	}
	if !slices.Contains(s.Can(mgrB, after), ActConfirm) || slices.Contains(s.Can(duelAdmin, after), ActConfirm) {
		t.Fatalf("can: b %v, admin %v", s.Can(mgrB, after), s.Can(duelAdmin, after))
	}
	duelIs(t, duelDo(r, duelAdmin, after, DuelCommand{Type: ActConfirm, Team: SideB, Revision: rev, Note: "x"}), ErrSameConfirmer)
	otherAdmin := DuelActor{2, RoleAdmin, "", 0}
	s = duelState(t, r, after)
	if _, err := ValidateDuel(s, DuelCommand{Type: ActConfirm, Team: SideB, Revision: rev}, otherAdmin, after); err != nil {
		t.Fatalf("another admin: %v", err)
	}
	// A team account confirming its own side that already holds the
	// other's confirmation (rights on both sides over time) is refused too.
	dual := DuelActor{duelAdmin.Account, RoleTeam, SideB, allRights}
	duelIs(t, duelDo(r, dual, after, DuelCommand{Type: ActConfirm, Revision: rev}), ErrSameConfirmer)

	// A dispute clears the identities; after it is closed the same admin
	// may confirm the other side, but still not both.
	duelMust(t, r, mgrB, after, DuelCommand{Type: ActDispute, Note: "Tisch 4"})
	if s := duelState(t, r, after); len(s.ConfirmedBy) != 0 || len(s.Confirmed) != 0 {
		t.Fatalf("dispute keeps confirmers %v", s.ConfirmedBy)
	}
	duelMust(t, r, duelAdmin, after, DuelCommand{Type: ActCloseDispute, Note: "geklärt"})
	rev = duelState(t, r, after).Revision
	duelMust(t, r, duelAdmin, after, DuelCommand{Type: ActConfirm, Team: SideB, Revision: rev, Note: "telefonisch"})
	duelIs(t, duelDo(r, duelAdmin, after, DuelCommand{Type: ActConfirm, Team: SideA, Revision: rev, Note: "x"}), ErrSameConfirmer)

	// A correction clears them as well.
	duelMust(t, r, duelAdmin, after, duelGame(4, 2, SideA))
	if s := duelState(t, r, after); len(s.ConfirmedBy) != 0 {
		t.Fatalf("correction keeps confirmers %v", s.ConfirmedBy)
	}
	duelMust(t, r, duelAdmin, after, duelGame(4, 3, SideB))
	rev = duelState(t, r, after).Revision
	duelMust(t, r, duelAdmin, after, DuelCommand{Type: ActConfirm, Team: SideA, Revision: rev, Note: "x"})
	duelMust(t, r, mgrB, after, DuelCommand{Type: ActConfirm, Revision: rev})
	if s := duelState(t, r, after); s.Phase != DuelPhasePublished || s.ConfirmedBy[SideA] != 1 || s.ConfirmedBy[SideB] != mgrB.Account {
		t.Fatalf("published %s by %v", s.Phase, s.ConfirmedBy)
	}

	// Invalid stored events must not bypass live command checks.
	for _, stale := range []bool{false, true} {
		corrupt := *r
		corrupt.Events = slices.Clone(r.Events)
		second := &corrupt.Events[len(corrupt.Events)-2]
		if stale {
			second.Payload = []byte(`{"team":"b","revision":0}`)
		} else {
			second.Account = corrupt.Events[len(corrupt.Events)-3].Account
		}
		if _, err := ReplayDuel(corrupt, after); !errors.Is(err, ErrPayload) {
			t.Fatalf("invalid confirmation replay (stale=%v): %v", stale, err)
		}
	}

	// A stored confirm event without an account doesn't replay.
	bad := *r
	bad.Events = append(slices.Clip(r.Events), Event{Seq: r.Events[len(r.Events)-1].Seq + 1, Type: EvConfirm,
		Payload: []byte(`{"team":"a","revision":1,"account":1001}`), At: after})
	if _, err := ReplayDuel(bad, after); !errors.Is(err, ErrPayload) {
		t.Fatalf("anonymous confirm: %v", err)
	}
}

func TestDuelKnockoutDecider(t *testing.T) {
	level := [][]string{{"a", "a"}, {"b", "b"}, {"a", "b", "a"}, {"b", "a", "b"}}
	r := duelRoom("semi1")
	toDuelPlaying(t, r)
	playAll(t, r, level...)
	s := duelState(t, r, after)
	if s.Phase != DuelPhaseDecider {
		t.Fatalf("phase %s, result %+v", s.Phase, s.Result())
	}
	duelIs(t, duelDo(r, mgrA, after, DuelCommand{Type: ActConfirm, Revision: s.Revision}), ErrPhase)
	// Player 5 is eligible but wasn't in the lineup.
	duelIs(t, duelDo(r, mgrA, after, DuelCommand{Type: ActCaptain, Player: 5}), ErrPlayer)
	duelIs(t, duelDo(r, mgrA, after, DuelCommand{Type: ActCaptain, Player: 11}), ErrPlayer)
	duelMust(t, r, mgrA, after, DuelCommand{Type: ActCaptain, Player: 2})
	duelIs(t, duelDo(r, mgrA, after, duelGame(4, 3, SideA)), ErrDeciderOpen)
	frozen := *r
	frozen.Events = slices.Clone(r.Events)
	reopened := DuelCommand{Type: ActOnPlay, Table: 4, Game: 3, OnPlay: SideA}
	duelMust(t, &frozen, duelAdmin, after, DuelCommand{Type: ActVoid, Table: 4, Game: 3})
	duelIs(t, duelDo(&frozen, mgrA, after, reopened), ErrDeciderOpen)
	duelMust(t, &frozen, duelAdmin, after, reopened)
	v := ProjectDuel(*r, duelState(t, r, after), mgrB, after)
	for _, e := range v.Log {
		if _, ok := e.Data["player"]; e.Type == EvCaptain && ok {
			t.Error("b sees a's captain before naming its own")
		}
	}
	duelMust(t, r, mgrB, after, DuelCommand{Type: ActCaptain, Player: 12})
	s = duelState(t, r, after)
	d := s.decider()
	if d == nil || d.PlayerA != 2 || d.PlayerB != 12 {
		t.Fatalf("decider %+v", d)
	}
	if tb := ProjectDuel(*r, s, mgrB, after).Tables[DeciderTable-1]; tb.A.Ink == nil || tb.B.List == nil || tb.A.List != nil {
		t.Errorf("the captains play their decks of the evening: %+v", tb)
	}
	duelMust(t, r, mgrA, after, DuelCommand{Type: ActStart, Table: DeciderTable})
	duelIs(t, duelDo(r, mgrA, after, DuelCommand{Type: ActTime, Table: DeciderTable}), ErrPhase)
	duelMust(t, r, mgrB, after, duelGame(DeciderTable, 1, SideB))
	s = duelState(t, r, after)
	res := s.Result()
	if s.Phase != DuelPhaseReview || res.Winner != SideB || res.Decider != SideB || res.GamesA != 5 || res.GamesB != 5 ||
		res.PointsA != 0 {
		t.Fatalf("after decider: %s %+v", s.Phase, res)
	}
	duelIs(t, duelDo(r, mgrA, after, duelGame(DeciderTable, 2, SideA)), ErrGame)
	if g := s.decider().Games[0]; g.OnPlay != "" {
		t.Errorf("nobody entered the decider's start: %q", g.OnPlay)
	}
	duelMust(t, r, mgrB, after, DuelCommand{Type: ActVoid, Table: DeciderTable, Game: 1},
		DuelCommand{Type: ActOnPlay, Table: DeciderTable, Game: 1, OnPlay: SideA}, duelGame(DeciderTable, 1, SideB))
	if g := duelState(t, r, after).decider().Games[0]; g.OnPlay != SideA {
		t.Errorf("the decider's entered start: %q", g.OnPlay)
	}
}

// Rooms from before the lineup rule may have any roster player as captain.
func TestDuelReplaysCaptainOutsideLineup(t *testing.T) {
	r := duelRoom("semi1")
	toDuelPlaying(t, r)
	playAll(t, r, []string{"a", "a"}, []string{"b", "b"}, []string{"a", "b", "a"}, []string{"b", "a", "b"})
	r.Events = append(r.Events, Event{Seq: r.Events[len(r.Events)-1].Seq + 1, Type: EvCaptain, Account: ptr(mgrA.Account),
		Payload: []byte(`{"team":"a","player":5}`), At: after})
	duelMust(t, r, mgrB, after, DuelCommand{Type: ActCaptain, Player: 12})
	tb := ProjectDuel(*r, duelState(t, r, after), mgrA, after).Tables[DeciderTable-1]
	if tb.A.Player == nil || tb.A.Player.Slug != "spieler-5" || tb.A.Ink != nil || tb.B.Ink == nil {
		t.Errorf("captains %+v, %+v", tb.A, tb.B)
	}
}

// Seat events name a table's player, the captains' at the decider too:
// a serialized view carries them exactly when it carries the tables.
func TestDuelSeatLogFollowsTables(t *testing.T) {
	seats := func(r *DuelRoom, a DuelActor) (DuelView, []LogEntry, string) {
		t.Helper()
		v := ProjectDuel(*r, duelState(t, r, after), a, after)
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var back DuelView
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatal(err)
		}
		var out []LogEntry
		for _, e := range back.Log {
			if e.Type == EvSeat {
				out = append(out, e)
			}
		}
		return back, out, string(b)
	}
	check := func(name string, r *DuelRoom, wantTables int) {
		t.Helper()
		for _, published := range []bool{false, true} {
			r.Match.Published = published
			v, log, js := seats(r, viewer)
			if !published {
				if len(v.Tables) != 0 || len(log) != 0 || strings.Contains(js, `"type":"seat"`) {
					t.Errorf("%s: unpublished match shows spectators seats: %s", name, js)
				}
				continue
			}
			if len(v.Tables) != wantTables || len(log) == 0 {
				t.Fatalf("%s: spectator sees %d tables, %d seats", name, len(v.Tables), len(log))
			}
			seated := map[string]bool{}
			for _, tj := range v.Tables {
				for side, p := range map[string]*PlayerJSON{SideA: tj.A.Player, SideB: tj.B.Player} {
					if p != nil {
						seated[fmt.Sprintf("%d/%s/%s", tj.No, side, p.Slug)] = true
					}
				}
			}
			for _, e := range log {
				key := fmt.Sprintf("%v/%v/spieler-%v", e.Data["table"], e.Data["team"], e.Data["player"])
				if !seated[key] {
					t.Errorf("%s: seat %s isn't on a visible table", name, key)
				}
			}
		}
		r.Match.Published = false
		if _, log, _ := seats(r, mgrB); len(log) == 0 {
			t.Errorf("%s: a team doesn't see the seats of an unpublished match", name)
		}
	}

	r := duelRoom("regular")
	toSeating(t, r)
	duelMust(t, r, mgrA, rolling, seat(1))
	check("seating", r, 4)

	r = duelRoom("semi1")
	toDuelPlaying(t, r)
	playAll(t, r, []string{"a", "a"}, []string{"b", "b"}, []string{"a", "b", "a"}, []string{"b", "a", "b"})
	duelMust(t, r, mgrA, after, DuelCommand{Type: ActCaptain, Player: 2})
	duelMust(t, r, mgrB, after, DuelCommand{Type: ActCaptain, Player: 12})
	check("decider", r, DuelTables+1)
	r.Match.Published = false
	if _, _, js := seats(r, viewer); strings.Contains(js, "spieler-2") || strings.Contains(js, "spieler-12") ||
		strings.Contains(js, `"table":5`) {
		t.Errorf("an unpublished match shows spectators its captains: %s", js)
	}
}

// A relegation duel level on matches and games has no winner and no
// captains' Bo1: it is confirmed and published as pending, and the winner
// is a league official's ruling outside the room.
func TestDuelLevelRelegationAwaitsRuling(t *testing.T) {
	level := [][]string{{"a", "a"}, {"b", "b"}, {"a", "b", "a"}, {"b", "a", "b"}}
	for _, stage := range []string{"div1_relegation", "qualifier_relegation"} {
		t.Run(stage, func(t *testing.T) {
			r := duelRoom(stage)
			toDuelPlaying(t, r)
			playAll(t, r, level...)
			s := duelState(t, r, after)
			want := DuelResult{MatchesA: 2, MatchesB: 2, GamesA: 5, GamesB: 5, RulingNeeded: true}
			if res := s.Result(); s.Phase != DuelPhaseReview || res != want {
				t.Fatalf("level relegation duel: %s %+v", s.Phase, res)
			}
			if slices.Contains(s.Can(mgrA, after), ActCaptain) {
				t.Error("captain offered in a relegation duel")
			}
			duelIs(t, duelDo(r, mgrA, after, DuelCommand{Type: ActCaptain, Player: 5}), ErrPhase)
			duelIs(t, duelDo(r, duelAdmin, after, DuelCommand{Type: ActCaptain, Team: SideA, Player: 5}), ErrPhase)
			if _, err := league.RelegationDuelWinner(s.LeagueDuel()); !errors.Is(err, league.ErrOfficialRulingNeeded) {
				t.Errorf("league: %v", err)
			}

			duelMust(t, r, mgrA, after, DuelCommand{Type: ActConfirm, Revision: s.Revision})
			duelMust(t, r, mgrB, after, DuelCommand{Type: ActConfirm, Revision: s.Revision})
			s = duelState(t, r, after)
			last := r.Events[len(r.Events)-1]
			var p publishP
			if err := json.Unmarshal(last.Payload, &p); err != nil || last.Type != EvPublish || p.Result != want {
				t.Fatalf("published %s %s", last.Type, last.Payload)
			}
			v := ProjectDuel(*r, s, viewer, after)
			if v.Result == nil || !v.Result.Final || !v.Result.RulingNeeded || v.Result.Winner != "" || v.Result.Decider != "" ||
				v.Captains != nil || len(v.Tables) != DuelTables {
				t.Errorf("view %+v", v.Result)
			}
		})
	}
}

func TestDuelNoShow(t *testing.T) {
	r := duelRoom("regular")
	duelMust(t, r, mgrA, early, lineup(1, 2, 3, 4))
	duelIs(t, duelDo(r, mgrA, kickoff, DuelCommand{Type: ActNoShow, Team: SideB}), ErrForbidden)
	duelMust(t, r, duelAdmin, kickoff.Add(30*time.Minute), DuelCommand{Type: ActNoShow, Team: SideB})
	s := duelState(t, r, kickoff.Add(time.Hour))
	res := s.Result()
	if s.Phase != DuelPhasePublished || res.NoShow != SideB || res.Winner != SideA || res.PointsA != 3 || res.MatchesA != 0 {
		t.Fatalf("no-show: %s %+v", s.Phase, res)
	}
	duelIs(t, duelDo(r, duelAdmin, kickoff, DuelCommand{Type: ActNoShow, Team: SideA}), ErrPhase)

	r = duelRoom("regular")
	toDuelPlaying(t, r)
	duelIs(t, duelDo(r, duelAdmin, kickoff, DuelCommand{Type: ActNoShow, Team: SideB}), ErrNoShowLater)
	duelIs(t, duelDo(r, duelAdmin, kickoff, DuelCommand{Type: ActVoidNoShow, Note: "x"}), ErrNoShow)
}

// A no-show recorded by mistake is voided by an admin with a reason; the
// room keeps its history and goes on where it was.
func TestDuelNoShowCorrection(t *testing.T) {
	r := duelRoom("regular")
	toRoll(t, r)
	duelMust(t, r, duelAdmin, kickoff, DuelCommand{Type: ActNoShow, Team: SideB})
	s := duelState(t, r, kickoff)
	if s.Phase != DuelPhasePublished {
		t.Fatalf("phase %s", s.Phase)
	}
	rev := s.Revision
	void := DuelCommand{Type: ActVoidNoShow, Revision: rev, Note: "b war da, Admin-Fehler"}
	duelIs(t, duelDo(r, mgrA, kickoff, void), ErrForbidden)
	duelIs(t, duelDo(r, duelAdmin, kickoff, DuelCommand{Type: ActVoidNoShow, Revision: rev}), ErrReason)
	duelIs(t, duelDo(r, duelAdmin, kickoff, DuelCommand{Type: ActVoidNoShow, Revision: rev - 1, Note: "x"}), ErrRevision)
	if !slices.Contains(s.Can(duelAdmin, kickoff), ActVoidNoShow) || slices.Contains(s.Can(mgrA, kickoff), ActVoidNoShow) {
		t.Error("void_no_show offered wrongly")
	}
	n := len(r.Events)
	duelMust(t, r, duelAdmin, kickoff, void)
	if len(r.Events) != n+1 {
		t.Fatalf("void appended %d events", len(r.Events)-n)
	}
	e := r.Events[n]
	if e.Type != EvNoShowVoid || e.Account == nil || *e.Account != duelAdmin.Account || e.Team == nil || *e.Team != 20 {
		t.Fatalf("void event %+v", e)
	}
	s = duelState(t, r, kickoff)
	if s.NoShow != "" || s.Phase != DuelPhaseRoll || s.Revision <= rev || s.PublishedRevision != rev ||
		len(s.Lineups) != 2 || !s.CheckedIn[SideA] || s.Result() != (DuelResult{}) {
		t.Fatalf("after void: %s %+v", s.Phase, s)
	}
	if len(s.Events()) != len(r.Events) {
		t.Error("history lost")
	}
	duelIs(t, duelDo(r, duelAdmin, kickoff, void), ErrNoShow)
	v := ProjectDuel(*r, s, viewer, kickoff)
	if (v.Result != nil && v.Result.Final) || v.Phase != DuelPhaseRoll {
		t.Errorf("view after void: %s %+v", v.Phase, v.Result)
	}
	for _, le := range v.Log {
		if le.Type == EvNoShowVoid && (le.Data["team"] != SideB || le.Data["note"] != nil) {
			t.Errorf("spectator log entry %+v", le)
		}
	}

	// The duel goes on, and a stale revision can't record the no-show again.
	duelIs(t, duelDo(r, duelAdmin, kickoff, DuelCommand{Type: ActNoShow, Team: SideA, Revision: rev}), ErrRevision)
	duelMust(t, r, mgrA, kickoff, DuelCommand{Type: ActRoll, Value: 15})
	duelMust(t, r, mgrB, kickoff, DuelCommand{Type: ActRoll, Value: 3})
	if s := duelState(t, r, kickoff); s.Phase != DuelPhaseSeating {
		t.Fatalf("phase %s", s.Phase)
	}
}

func TestDuelEscalation(t *testing.T) {
	r := duelRoom("regular")
	toDuelPlaying(t, r)
	duelIs(t, duelDo(r, viewer, kickoff, DuelCommand{Type: ActEscalate, Table: 1, Note: "x"}), ErrForbidden)
	duelIs(t, duelDo(r, memberA, kickoff, DuelCommand{Type: ActEscalate, Table: 1}), ErrReason)
	duelMust(t, r, memberA, kickoff, DuelCommand{Type: ActEscalate, Table: 1, Note: "Shift-Timing?"})
	s := duelState(t, r, kickoff)
	if len(s.Escalations) != 1 || s.Escalations[0].Team != SideA || s.Escalations[0].Closed {
		t.Fatalf("escalations %+v", s.Escalations)
	}
	if v := ProjectDuel(*r, s, viewer, kickoff); v.Escalations != nil {
		t.Error("spectators see escalations")
	}
	call := s.Escalations[0].Seq
	take := DuelCommand{Type: ActTakeEscalation, Escalation: call}
	duelIs(t, duelDo(r, mgrA, kickoff, take), ErrForbidden)
	duelIs(t, duelDo(r, viewer, kickoff, take), ErrForbidden)
	duelIs(t, duelDo(r, onCall, kickoff, DuelCommand{Type: ActTakeEscalation, Escalation: 1}), ErrEscalation)
	duelMust(t, r, onCall, kickoff, take)
	s = duelState(t, r, kickoff)
	if e := s.Escalations[0]; !e.Taken || e.By != onCall.Account || e.Closed {
		t.Fatalf("taken %+v", e)
	}
	for _, c := range []struct {
		who  DuelActor
		mine bool
	}{{onCall, true}, {mgrA, false}, {duelAdmin, false}} {
		if e := ProjectDuel(*r, s, c.who, kickoff).Escalations; !(*e)[0].Taken || (*e)[0].Mine != c.mine {
			t.Errorf("account %d sees %+v", c.who.Account, e)
		}
	}
	for _, le := range ProjectDuel(*r, s, viewer, kickoff).Log {
		if le.Type == EvEscalationTaken || le.Type == EvEscalate {
			t.Errorf("spectators see %s in the log", le.Type)
		}
	}
	duelMust(t, r, memberA, kickoff, DuelCommand{Type: ActEscalate, Table: 2, Note: "Noch etwas"})
	duelIs(t, duelDo(r, duelAdmin, kickoff, take), ErrTaken)
	duelIs(t, duelDo(r, mgrA, kickoff, DuelCommand{Type: ActCloseEscalation, Escalation: call}), ErrForbidden)
	duelIs(t, duelDo(r, onCall, kickoff, DuelCommand{Type: ActCloseEscalation, Escalation: 1}), ErrEscalation)
	duelMust(t, r, onCall, kickoff, DuelCommand{Type: ActCloseEscalation, Escalation: s.Escalations[0].Seq, Note: "erlaubt"})
	if !duelState(t, r, kickoff).Escalations[0].Closed {
		t.Error("not closed")
	}
	duelMust(t, r, onCall, kickoff, DuelCommand{Type: ActTakeEscalation, Escalation: duelState(t, r, kickoff).Escalations[1].Seq})
	duelIs(t, duelDo(r, onCall, kickoff, take), ErrEscalation)
}

func TestDuelReplayAndReset(t *testing.T) {
	r := duelRoom("regular")
	toDuelPlaying(t, r)
	bo3(t, r, kickoff, 1, "a", "a")
	a := duelState(t, r, kickoff)
	b := duelState(t, r, kickoff)
	ja, _ := json.Marshal(ProjectDuel(*r, a, mgrA, kickoff))
	jb, _ := json.Marshal(ProjectDuel(*r, b, mgrA, kickoff))
	if string(ja) != string(jb) {
		t.Error("replay is not deterministic")
	}
	r.Events = append(r.Events, Event{Seq: a.Seq + 1, Type: EvReset, Payload: json.RawMessage("{}"), At: kickoff})
	if s := duelState(t, r, kickoff); s.Phase != DuelPhaseRoll || len(s.Lineups) != 0 || s.Seq != a.Seq+1 {
		t.Fatalf("after reset: %s %v %d", s.Phase, s.Lineups, s.Seq)
	}
	r.Events = append(r.Events, Event{Seq: a.Seq + 2, Type: "pick", Payload: json.RawMessage("{}"), At: kickoff})
	if _, err := ReplayDuel(*r, kickoff); !errors.Is(err, ErrUnknownEvent) {
		t.Errorf("legacy event in a duel: %v", err)
	}
}

func TestDuelProjection(t *testing.T) {
	r := duelRoom("regular")
	duelMust(t, r, mgrA, early, lineup(1, 2, 3, 4))
	duelMust(t, r, mgrB, early, lineup(11, 12, 13, 14))
	at := func(a DuelActor, now time.Time) (DuelView, string) {
		v := ProjectDuel(*r, duelState(t, r, now), a, now)
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return v, string(b)
	}
	v, js := at(mgrB, before(40*time.Minute))
	if !v.Lineups.A.Submitted || v.Lineups.A.Players != nil || strings.Contains(js, "Spieler 1\"") {
		t.Errorf("b sees a's lineup before the reveal: %s", js)
	}
	if v.Lineups.B.Players == nil || (*v.Lineups.B.Players)[0].List == nil {
		t.Error("b doesn't see its own list")
	}
	reveal := before(DuelRevealBefore)
	for _, a := range []DuelActor{mgrB, onCall} {
		v, js = at(a, reveal)
		if v.Lineups.A.Players == nil || (*v.Lineups.A.Players)[0].Inks == nil {
			t.Errorf("%s doesn't see a's players and colours at the reveal", a.Role)
		}
		if strings.Contains(js, `SECRET-1"`) || strings.Contains(js, `"deck":101`) {
			t.Errorf("%s sees a's list or deck ids: %s", a.Role, js)
		}
	}
	if v, _ = at(viewer, reveal); v.Lineups.A.Players != nil {
		t.Error("spectators see lineups before seating")
	}

	toDuelPlayingFrom := func() {
		duelMust(t, r, mgrA, checkIn, DuelCommand{Type: ActCheckIn})
		duelMust(t, r, mgrB, checkIn, DuelCommand{Type: ActCheckIn})
		duelMust(t, r, mgrA, rolling, DuelCommand{Type: ActRoll, Value: 15})
		duelMust(t, r, mgrB, rolling, DuelCommand{Type: ActRoll, Value: 3})
		duelMust(t, r, mgrA, rolling, seat(1))
	}
	toDuelPlayingFrom()
	v, js = at(viewer, rolling)
	if len(v.Tables) != 4 || v.Tables[0].A.Player == nil || v.Tables[0].B.Player != nil || strings.Contains(js, "SECRET") {
		t.Errorf("spectator during seating: %s", js)
	}
	if v.NextSeat == nil || v.NextSeat.Side != SideB || v.NextSeat.Blind {
		t.Errorf("next seat %+v", v.NextSeat)
	}
	if next := duelState(t, r, rolling).NextChange(); next == nil || !next.Equal(kickoff) {
		t.Errorf("seated rooms wake at kickoff, got %v", next)
	}
	r.Match.Published = false
	if v, _ = at(viewer, rolling); len(v.Tables) != 0 || v.Result != nil {
		t.Error("an unpublished match shows spectators its tables")
	}
	r.Match.Published = true

	r2 := duelRoom("regular")
	toDuelPlaying(t, r2)
	playAll(t, r2, []string{"a", "a"}, []string{"a", "a"}, []string{"a", "a"}, []string{"b", "b"})
	s := duelState(t, r2, after)
	r = r2
	_, js = at(mgrB, after)
	if strings.Contains(js, `SECRET-1"`) {
		t.Error("lists open before publication")
	}
	duelMust(t, r, mgrA, after, DuelCommand{Type: ActConfirm, Revision: s.Revision})
	duelMust(t, r, mgrB, after, DuelCommand{Type: ActConfirm, Revision: s.Revision})
	v, js = at(viewer, after)
	if !strings.Contains(js, `SECRET-1"`) || !strings.Contains(js, "SECRET-14") || v.Result == nil || !v.Result.Final ||
		v.Result.Confirmed.A != nil {
		t.Errorf("spectator after publication: %s", js)
	}
	if strings.Contains(js, `"deck":101`) {
		t.Error("deck ids leak to spectators")
	}
}

// TestScoreDuel covers every row of §5.2 and its mirror; games are 2:0
// for a won match and 1:1 for a drawn one unless the row says otherwise.
func TestDuelScoring(t *testing.T) {
	tableOf := func(no int, outcome string) DuelTable {
		t := DuelTable{No: no}
		switch outcome {
		case "w":
			t.Games = []DuelGame{{No: 1, Winner: SideA}, {No: 2, Winner: SideA}}
		case "l":
			t.Games = []DuelGame{{No: 1, Winner: SideB}, {No: 2, Winner: SideB}}
		case "d":
			t.Games, t.TimeCalled = []DuelGame{{No: 1, Winner: SideA}, {No: 2, Winner: SideB}}, true
		case "W":
			t.Games = []DuelGame{{No: 1, Winner: SideA}, {No: 2, Winner: SideB}, {No: 3, Winner: SideA}}
		case "L":
			t.Games = []DuelGame{{No: 1, Winner: SideB}, {No: 2, Winner: SideA}, {No: 3, Winner: SideB}}
		case "D":
			t.Games, t.TimeCalled = []DuelGame{{No: 1, Winner: SideA}}, true
		}
		return t
	}
	mirror := func(o string) string {
		return strings.NewReplacer("w", "l", "l", "w", "W", "L", "L", "W", "D", "E", "E", "D").Replace(o)
	}
	cases := []struct {
		row      string
		tables   string
		mA, mB   int
		winner   string
		gA, gB   int
		pts1     int
		mirrored bool
	}{
		{"1", "wwww", 4, 0, SideA, 8, 0, 3, true},
		{"2", "wwwl", 3, 1, SideA, 6, 2, 3, true},
		{"3 level", "wwll", 2, 2, "", 4, 4, 1, false},
		{"3 by games (6:4)", "wwLL", 2, 2, SideA, 6, 4, 3, true},
		{"4", "wwwd", 3, 0, SideA, 7, 1, 3, true},
		{"5", "wwdl", 2, 1, SideA, 5, 3, 3, true},
		{"6", "wwdd", 2, 0, SideA, 6, 2, 3, true},
		{"7 level", "wddl", 1, 1, "", 4, 4, 1, false},
		{"7 by games", "WddL", 1, 1, "", 5, 5, 1, false},
		{"7 by games (5:4)", "wddL", 1, 1, SideA, 5, 4, 3, true},
		{"8", "wddd", 1, 0, SideA, 5, 3, 3, true},
		{"9 level", "dddd", 0, 0, "", 4, 4, 1, false},
		{"8 won 1:0 on time", "dddD", 1, 0, SideA, 4, 3, 3, true},
	}
	for _, c := range cases {
		for _, mirrored := range []bool{false, true} {
			if mirrored && !c.mirrored {
				continue
			}
			outcomes, mA, mB, gA, gB, winner, pA, pB := c.tables, c.mA, c.mB, c.gA, c.gB, c.winner, c.pts1, 0
			if c.winner == "" {
				pB = 1
			}
			if mirrored {
				outcomes = mirror(outcomes)
				mA, mB, gA, gB, winner, pA, pB = mB, mA, gB, gA, other(winner), pB, pA
			}
			var tables []DuelTable
			for i, o := range outcomes {
				if o == 'E' {
					tb := DuelTable{No: i + 1, Games: []DuelGame{{No: 1, Winner: SideB}}, TimeCalled: true}
					tables = append(tables, tb)
					continue
				}
				tables = append(tables, tableOf(i+1, string(o)))
			}
			got := scoreTables(tables)
			draws := 4 - mA - mB
			if got.MatchesA != mA || got.MatchesB != mB || got.MatchesDrawn != draws || got.GamesA != gA || got.GamesB != gB ||
				got.Winner != winner || got.PointsA != pA || got.PointsB != pB {
				t.Errorf("row %s mirrored=%v: %+v", c.row, mirrored, got)
			}
		}
	}
}
