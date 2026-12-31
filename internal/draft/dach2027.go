package draft

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"inkwell/internal/league"
)

// The 2027 team duel (Ligakonzept 2027 §§4–5, 10): four players per team,
// four Bo3 tables in two rounds, seated A-B-B-A after a roll, no table
// judges, results confirmed by both teams. It replays the same room_events
// as the legacy room, but only for a match whose Format is FormatDACH2027.

const FormatDACH2027 = "dach2027"

const (
	DuelLineupsBefore = 60 * time.Minute
	DuelRevealBefore  = 30 * time.Minute
	DuelCheckInBefore = 15 * time.Minute
	DuelRollBefore    = 10 * time.Minute
	DuelTableTime     = 60 * time.Minute
	// Played after DuelTableTime (§4.1). The teams record each one as it
	// begins (extra_turn), and only after the last may they call a draw.
	DuelExtraTurns = 5
	DuelLineupSize = 4
	DuelTables     = 4
	// The captains' Bo1 that settles a championship duel level on matches and games.
	DeciderTable = 5
)

const (
	DuelPhaseLineup    = "lineup"
	DuelPhaseLocked    = "locked"
	DuelPhaseRevealed  = "revealed"
	DuelPhaseCheckIn   = "check_in"
	DuelPhaseRoll      = "roll"
	DuelPhaseSeating   = "seating"
	DuelPhasePlaying   = "playing"
	DuelPhaseDecider   = "decider"
	DuelPhaseReview    = "review"
	DuelPhasePublished = "published"
)

// Duel event types beyond the shared open, roll, roll_result, game,
// game_void and reset.
const (
	EvLineup  = "lineup"
	EvCheckIn = "check_in"
	// Written until teams stopped naming observers; replay skips it.
	EvObserver         = "observer"
	EvSeat             = "seat"
	EvTableStart       = "table_start"
	EvPlayChoice       = "play_choice"
	EvExtraTurn        = "extra_turn"
	EvTime             = "time"
	EvEscalate         = "escalate"
	EvEscalationTaken  = "escalation_taken"
	EvEscalationClosed = "escalation_closed"
	EvCaptain          = "captain"
	EvConfirm          = "confirm"
	EvDispute          = "dispute"
	EvDisputeClosed    = "dispute_closed"
	EvNoShow           = "no_show"
	EvNoShowVoid       = "no_show_void"
	EvPublish          = "publish"
	// The store reopened the published result (Store.ReopenDachResult): a new
	// revision both teams confirm afresh.
	EvReopen = "reopen"
	// A player gives up their Bo3: the other side wins the table, the games
	// played stay as they were.
	EvConcede     = "concede"
	EvConcedeVoid = "concede_void"
)

// DuelEventTypes is every type a duel room writes, for the room_events check.
var DuelEventTypes = []string{EvOpen, EvLineup, EvCheckIn, EvObserver, EvRoll, EvRollResult, EvSeat, EvTableStart,
	EvPlayChoice, EvGame, EvGameVoid, EvExtraTurn, EvTime, EvEscalate, EvEscalationTaken, EvEscalationClosed, EvCaptain, EvConfirm,
	EvDispute, EvDisputeClosed, EvNoShow, EvNoShowVoid, EvPublish, EvReopen, EvReset, EvConcede, EvConcedeVoid}

const (
	ActLineup          = "lineup"
	ActCheckIn         = "check_in"
	ActSeat            = "seat"
	ActStart           = "start"
	ActChoose          = "choose"
	ActExtraTurn       = "extra_turn"
	ActTime            = "time"
	ActEscalate        = "escalate"
	ActTakeEscalation  = "take_escalation"
	ActCloseEscalation = "close_escalation"
	ActCaptain         = "captain"
	ActConfirm         = "confirm"
	ActDispute         = "dispute"
	ActCloseDispute    = "close_dispute"
	ActNoShow          = "no_show"
	ActVoidNoShow      = "void_no_show"
	ActConcede         = "concede"
	ActVoidConcession  = "void_concession"
)

var duelActions = []string{ActOpen, ActLineup, ActCheckIn, ActRoll, ActSeat, ActStart, ActChoose, ActGame,
	ActVoid, ActExtraTurn, ActTime, ActEscalate, ActTakeEscalation, ActCloseEscalation, ActCaptain, ActConfirm, ActDispute, ActCloseDispute,
	ActNoShow, ActVoidNoShow, ActConcede, ActVoidConcession, ActReset}

// Right is what a team member may do for their side; the store derives it
// from the manager and the deputies' permissions. Admins hold every right.
type Right uint8

const (
	// Lineup, check-in, roll, seating, captain.
	RightManage Right = 1 << iota
	// Table start, play/draw choice, games, time, concessions, corrections,
	// dispute.
	RightReport
	// The result confirmation.
	RightConfirm
)

type DuelActor struct {
	Account int64
	Role    string
	Side    string
	Rights  Right
}

// Member is a roster player of either team as of this matchday.
type Member struct {
	TeamID, PlayerID int64
	Name, Slug       string
	// May play this matchday (§9, 13+ attestation, next-matchday rule); the
	// store decides, the room only reads it.
	Eligible bool
	// Without the attestation a lineup that already names them doesn't count.
	NotAttested bool
}

// DuelDeck is a deck a player registered for this match.
type DuelDeck struct {
	ID, TeamID, PlayerID int64
	Inks, List           string
	// Complete and Core legal, by whatever source the league settles on.
	Legal bool
}

type DuelRoom struct {
	Match        Match
	TeamA, TeamB Team
	Roster       []Member
	Decks        []DuelDeck
	Events       []Event
	// The revision of the match's current result when it is an admin's
	// correction, 0 otherwise. The correction is the official result: the
	// room publishes nothing until an admin reopens it.
	Correction int
}

// JudgeCalled says whether someone called for a judge since the last reset.
func (r DuelRoom) JudgeCalled() bool {
	for _, e := range slices.Backward(r.Events) {
		switch e.Type {
		case EvEscalate:
			return true
		case EvReset:
			return false
		}
	}
	return false
}

type LineupEntry struct {
	Player int64 `json:"player"`
	Deck   int64 `json:"deck"`
}

// DuelCommand is one action in a duel room; only the fields of its Type are
// read. Team is the side an admin acts for.
type DuelCommand struct {
	Type   string
	Team   string
	Lineup []LineupEntry
	Player int64
	Table  int
	Game   int
	Winner string
	OnPlay string
	// The die for roll; for extra_turn the number of extra turns begun.
	Value int
	// The result revision the actor saw: confirm, no_show, void_no_show,
	// concede and void_concession are refused with ErrRevision once it is
	// stale.
	Revision int64
	Note     string
	// Escalation is the seq of the escalate event to take or close.
	Escalation int64
}

var (
	ErrLineup     = errors.New("draft: a lineup is four distinct eligible players, each with their own legal deck")
	ErrLocked     = errors.New("draft: lineups are locked")
	ErrBlocked    = errors.New("draft: both teams need a lineup and a check-in first")
	ErrSeatTurn   = errors.New("draft: not this team's turn to seat")
	ErrPlayer     = errors.New("draft: player can't take this place")
	ErrStarted    = errors.New("draft: table already started")
	ErrNotReady   = errors.New("draft: table can't start yet")
	ErrChoice     = errors.New("draft: the loser of the previous game chooses play or draw first")
	ErrTooEarly   = errors.New("draft: extra turns begin after the table's 60 minutes")
	ErrExtraTurns = errors.New("draft: a table is drawn only after all five extra turns")
	ErrRevision   = errors.New("draft: that result revision is no longer current")
	ErrDisputed   = errors.New("draft: the result is disputed")
	// One account confirms the result for one side at most, an admin's too.
	ErrSameConfirmer = errors.New("draft: the other side's confirmation is by the same account")
	ErrEscalation    = errors.New("draft: no such open escalation")
	ErrTaken         = errors.New("draft: a judge took the escalation already")
	ErrPolicy        = errors.New("draft: the league hasn't decided this case; an admin acts")
	ErrNoShowLater   = errors.New("draft: a no-show is recorded only before any table starts")
	ErrNoShow        = errors.New("draft: no no-show is recorded")
	ErrCorrected     = errors.New("draft: an admin's correction is the official result; it has to be reopened first")
	ErrConcession    = errors.New("draft: only a seated, unfinished Bo3 at tables 1–4 can be conceded")
	ErrConceded      = errors.New("draft: the table is conceded; take the concession back first")
	ErrNotConceded   = errors.New("draft: the table is not conceded")
)

type lineupP struct {
	Team    string       `json:"team"`
	Entries []LineupSlot `json:"entries"`
}

// LineupSlot snapshots the deck at submission, so a later edit to the deck
// row changes neither the locked lineup nor the list published after.
type LineupSlot struct {
	Player int64  `json:"player"`
	Deck   int64  `json:"deck"`
	Inks   string `json:"inks"`
	List   string `json:"list"`
}

type sideP struct {
	Team string `json:"team"`
}

type seatEvP struct {
	Table  int    `json:"table"`
	Team   string `json:"team"`
	Player int64  `json:"player"`
	Blind  bool   `json:"blind"`
}

type duelGameP struct {
	Table  int    `json:"table"`
	Game   int    `json:"game"`
	Winner string `json:"winner"`
}

type choiceP struct {
	Table  int    `json:"table"`
	Game   int    `json:"game"`
	OnPlay string `json:"onPlay"`
}

type extraTurnP struct {
	Table int `json:"table"`
	Turn  int `json:"turn"`
}

type concedeP struct {
	Table int    `json:"table"`
	Team  string `json:"team"`
	Note  string `json:"note,omitempty"`
}

type noShowVoidP struct {
	Team string `json:"team"`
	Note string `json:"note"`
}

type noteP struct {
	Table int    `json:"table,omitempty"`
	Note  string `json:"note"`
}

type closeP struct {
	Escalation int64  `json:"escalation"`
	Note       string `json:"note,omitempty"`
}

type captainP struct {
	Team   string `json:"team"`
	Player int64  `json:"player"`
}

type confirmP struct {
	Team     string `json:"team"`
	Revision int64  `json:"revision"`
}

type publishP struct {
	Revision int64      `json:"revision"`
	Result   DuelResult `json:"result"`
}

type DuelGame struct {
	No     int
	Winner string
	OnPlay string
	By     *int64
	At     time.Time
}

type DuelTable struct {
	No int
	// The side that seats first and is on the play in game 1; "" for the decider.
	Blind            string
	PlayerA, PlayerB int64
	StartedAt        *time.Time
	// Extra turns begun after DuelTableTime, 0 to DuelExtraTurns.
	ExtraTurns int
	TimeCalled bool
	// The side whose player conceded the Bo3, "" if none did.
	Conceded string
	Games    []DuelGame
	// Play/draw chosen for a game not reported yet, by game number.
	Choices map[int]string
}

func (t DuelTable) Round() int {
	switch {
	case t.No <= 2:
		return 1
	case t.No <= DuelTables:
		return 2
	}
	return 3
}

func (t DuelTable) player(side string) int64 {
	if side == SideA {
		return t.PlayerA
	}
	return t.PlayerB
}

func (t DuelTable) Seated() bool { return t.PlayerA != 0 && t.PlayerB != 0 }

func (t DuelTable) Wins() (a, b int) {
	for _, g := range t.Games {
		switch g.Winner {
		case SideA:
			a++
		case SideB:
			b++
		}
	}
	return a, b
}

func (t DuelTable) target() int {
	if t.No == DeciderTable {
		return 1
	}
	return 2
}

func (t DuelTable) Done() bool {
	a, b := t.Wins()
	return a >= t.target() || b >= t.target() || t.TimeCalled || t.Conceded != ""
}

// ScoredWins are the games the table counts for: as played, except that a
// concession gives the other side the games it needs to win the Bo3 (two in
// total) while the conceding side keeps the ones it won.
func (t DuelTable) ScoredWins() (a, b int) {
	a, b = t.Wins()
	switch t.Conceded {
	case SideA:
		b = max(b, t.target())
	case SideB:
		a = max(a, t.target())
	}
	return a, b
}

// Outcome is "a", "b", "draw" (time called without a Bo3 winner) or "".
func (t DuelTable) Outcome() string {
	if t.Conceded != "" {
		return other(t.Conceded)
	}
	a, b := t.Wins()
	switch {
	case a >= t.target():
		return SideA
	case b >= t.target():
		return SideB
	case t.TimeCalled:
		return "draw"
	}
	return ""
}

// OnPlay is who is on the play in game no: the blind side in game 1, then
// the choice of the previous game's loser; "" while undecided.
func (t DuelTable) OnPlay(no int) string {
	if g := slices.IndexFunc(t.Games, func(g DuelGame) bool { return g.No == no }); g >= 0 {
		return t.Games[g].OnPlay
	}
	if no == 1 && t.Blind != "" {
		return t.Blind
	}
	return t.Choices[no]
}

// Chooser is the side that picks play or draw for game no, "" when nobody
// does (game 1 of a seated table) or the league hasn't decided (decider).
func (t DuelTable) Chooser(no int) string {
	if no < 2 || no > len(t.Games)+1 {
		return ""
	}
	return other(t.Games[no-2].Winner)
}

func other(side string) string {
	switch side {
	case SideA:
		return SideB
	case SideB:
		return SideA
	}
	return ""
}

type Escalation struct {
	Seq   int64
	At    time.Time
	Team  string
	Table int
	Note  string
	// Taken: a judge is on it. By is their account, 0 once it is gone.
	Taken  bool
	By     int64
	Closed bool
}

// DuelResult is a duel scored by league.ScoreDuel (§5): matches won decide,
// then games won on tables 1–4, then a draw. Winner stays "" until tables 1–4
// are done.
type DuelResult struct {
	MatchesA     int    `json:"matchesA"`
	MatchesB     int    `json:"matchesB"`
	MatchesDrawn int    `json:"matchesDrawn"`
	GamesA       int    `json:"gamesA"`
	GamesB       int    `json:"gamesB"`
	Winner       string `json:"winner"`
	PointsA      int    `json:"pointsA"`
	PointsB      int    `json:"pointsB"`
	// The captains' Bo1 winner of a level championship duel.
	Decider string `json:"decider,omitempty"`
	// A level relegation duel: the league rules on it (league.RelegationDuelWinner).
	RulingNeeded bool `json:"rulingNeeded,omitempty"`
	// The side that didn't show; matches and games stay zero, the margin
	// standings use for it is the league's to decide (league.NoShowScore).
	NoShow string `json:"noShow,omitempty"`
}

func tableResult(t DuelTable) league.TableResult {
	a, b := t.ScoredWins()
	r := league.TableResult{GamesA: a, GamesB: b}
	if o := t.Outcome(); o == SideA || o == SideB {
		r.Winner = league.Side(o)
	}
	return r
}

// scoreTables scores tables 1–4 as far as they are played.
func scoreTables(tables []DuelTable) DuelResult {
	var r DuelResult
	d := league.Duel{TeamA: SideA, TeamB: SideB}
	for _, t := range tables {
		if t.No > DuelTables {
			continue
		}
		a, b := t.ScoredWins()
		r.GamesA += a
		r.GamesB += b
		switch t.Outcome() {
		case SideA:
			r.MatchesA++
		case SideB:
			r.MatchesB++
		case "draw":
			r.MatchesDrawn++
		}
		if t.Done() {
			d.Tables = append(d.Tables, tableResult(t))
		}
	}
	if sc, err := league.ScoreDuel(d); err == nil {
		r.Winner, r.PointsA, r.PointsB = string(sc.Winner), sc.PointsA, sc.PointsB
	}
	return r
}

type DuelState struct {
	Match  Match
	Phase  string
	Seq    int64
	Opened bool
	// By side, nil until the side submitted.
	Lineups   map[string][]LineupSlot
	CheckedIn map[string]bool
	Rolls     []RollRound
	// The side that won the roll and is Team A of §4.4; "" before.
	RollWinner string
	// Tables 1–4 from the start, DeciderTable appended once seated.
	Tables   []DuelTable
	Captains map[string]int64
	// Seq of the last event that changed the result or opened a dispute;
	// confirmations name it.
	Revision  int64
	Confirmed map[string]int64
	// The account of each side's confirm event at Revision, from the event
	// the server stamped, never from a payload.
	ConfirmedBy       map[string]int64
	Disputed          bool
	PublishedRevision int64
	NoShow            string
	Escalations       []Escalation

	// The revision the no-show set; a reopened no-show isn't published
	// again by itself.
	noShowRevision int64

	room    DuelRoom
	now     time.Time
	members map[int64]Member
	decks   map[int64]DuelDeck
	events  []Event
}

func (r DuelRoom) teamOf(side string) int64 {
	if side == SideA {
		return r.Match.TeamA
	}
	return r.Match.TeamB
}

func (r DuelRoom) sideOf(team int64) string {
	switch team {
	case r.Match.TeamA:
		return SideA
	case r.Match.TeamB:
		return SideB
	}
	return ""
}

// ReplayDuel folds a duel room's events after its last reset into a state at now.
func ReplayDuel(r DuelRoom, now time.Time) (DuelState, error) {
	s := DuelState{Match: r.Match, room: r, now: now, Lineups: map[string][]LineupSlot{}, CheckedIn: map[string]bool{},
		Captains: map[string]int64{}, Confirmed: map[string]int64{}, ConfirmedBy: map[string]int64{}, members: map[int64]Member{}, decks: map[int64]DuelDeck{}}
	if r.Match.Format != FormatDACH2027 {
		return s, ErrFormat
	}
	for _, m := range r.Roster {
		s.members[m.PlayerID] = m
	}
	for _, d := range r.Decks {
		s.decks[d.ID] = d
	}
	for no := 1; no <= DuelTables; no++ {
		s.Tables = append(s.Tables, DuelTable{No: no, Choices: map[int]string{}})
	}
	start := 0
	for i, e := range r.Events {
		s.Seq = max(s.Seq, e.Seq)
		if e.Type == EvReset {
			start = i + 1
		}
	}
	s.events = r.Events[start:]
	for _, e := range s.events {
		if err := s.apply(e); err != nil {
			return s, fmt.Errorf("room %d, event %d (%s): %w", r.Match.ID, e.Seq, e.Type, err)
		}
	}
	s.Phase = s.phaseAt(now)
	return s, nil
}

func (s *DuelState) table(no int) *DuelTable {
	i := slices.IndexFunc(s.Tables, func(t DuelTable) bool { return t.No == no })
	if i < 0 {
		return nil
	}
	return &s.Tables[i]
}

func (s *DuelState) revise(seq int64) {
	s.Revision = seq
	clear(s.ConfirmedBy)
}

// confirmedByOther is whether a already confirmed the current revision for
// a side other than side ("" for any side).
func (s DuelState) confirmedByOther(a DuelActor, side string) bool {
	for _, o := range []string{SideA, SideB} {
		if o != side && a.Account != 0 && s.Confirmed[o] == s.Revision && s.ConfirmedBy[o] == a.Account {
			return true
		}
	}
	return false
}

func (s *DuelState) apply(e Event) error {
	tableOf := func(no int) (*DuelTable, error) {
		if t := s.table(no); t != nil {
			return t, nil
		}
		return nil, ErrTable
	}
	switch e.Type {
	case EvOpen:
		s.Opened = true
	case EvLineup:
		var p lineupP
		if err := decode(e, &p); err != nil {
			return err
		}
		s.Lineups[p.Team] = p.Entries
	case EvCheckIn:
		var p sideP
		if err := decode(e, &p); err != nil {
			return err
		}
		s.CheckedIn[p.Team] = true
	case EvObserver:
	case EvRoll:
		var p rollP
		if err := decode(e, &p); err != nil {
			return err
		}
		if p.Round < 1 || p.Round > len(s.Rolls)+1 {
			return ErrPayload
		}
		if p.Round > len(s.Rolls) {
			s.Rolls = append(s.Rolls, RollRound{})
		}
		v := p.Value
		if p.Team == SideA {
			s.Rolls[p.Round-1].A = &v
		} else {
			s.Rolls[p.Round-1].B = &v
		}
	case EvRollResult:
		var p rollResultP
		if err := decode(e, &p); err != nil {
			return err
		}
		if p.Round < 1 || p.Round > len(s.Rolls) {
			return ErrPayload
		}
		s.Rolls[p.Round-1].Done = true
		if p.Winner != nil {
			s.RollWinner = *p.Winner
			for i := range s.Tables {
				s.Tables[i].Blind = s.blindSide(s.Tables[i].No)
			}
		}
	case EvSeat:
		var p seatEvP
		if err := decode(e, &p); err != nil {
			return err
		}
		if p.Table == DeciderTable && s.table(DeciderTable) == nil {
			s.Tables = append(s.Tables, DuelTable{No: DeciderTable, Choices: map[int]string{}})
		}
		t, err := tableOf(p.Table)
		if err != nil {
			return err
		}
		if p.Team == SideA {
			t.PlayerA = p.Player
		} else {
			t.PlayerB = p.Player
		}
	case EvTableStart:
		var p tableP
		if err := decode(e, &p); err != nil {
			return err
		}
		t, err := tableOf(p.Table)
		if err != nil {
			return err
		}
		at := e.At
		t.StartedAt = &at
	case EvPlayChoice:
		var p choiceP
		if err := decode(e, &p); err != nil {
			return err
		}
		t, err := tableOf(p.Table)
		if err != nil {
			return err
		}
		t.Choices[p.Game] = p.OnPlay
	case EvGame:
		var p duelGameP
		if err := decode(e, &p); err != nil {
			return err
		}
		t, err := tableOf(p.Table)
		if err != nil {
			return err
		}
		g := DuelGame{No: p.Game, Winner: p.Winner, OnPlay: t.OnPlay(p.Game), By: e.Account, At: e.At}
		if p.Game <= len(t.Games) {
			g.OnPlay = t.Games[p.Game-1].OnPlay
			t.Games[p.Game-1] = g
			t.Games = t.Games[:p.Game]
		} else if p.Game == len(t.Games)+1 {
			t.Games = append(t.Games, g)
		} else {
			return ErrPayload
		}
		clear(t.Choices)
		s.revise(e.Seq)
	case EvGameVoid:
		var p voidP
		if err := decode(e, &p); err != nil {
			return err
		}
		t, err := tableOf(p.Table)
		if err != nil {
			return err
		}
		if p.Game == 0 {
			t.TimeCalled = false
		} else if p.Game == len(t.Games) {
			voided := t.Games[p.Game-1]
			t.Games = t.Games[:p.Game-1]
			clear(t.Choices)
			if p.Game > 1 || t.Blind == "" {
				t.Choices[p.Game] = voided.OnPlay
			}
		} else {
			return ErrPayload
		}
		s.revise(e.Seq)
	case EvTime:
		var p tableP
		if err := decode(e, &p); err != nil {
			return err
		}
		t, err := tableOf(p.Table)
		if err != nil {
			return err
		}
		t.TimeCalled = true
		s.revise(e.Seq)
	case EvExtraTurn:
		var p extraTurnP
		if err := decode(e, &p); err != nil {
			return err
		}
		t, err := tableOf(p.Table)
		if err != nil {
			return err
		}
		if p.Turn < 0 || p.Turn > DuelExtraTurns {
			return ErrPayload
		}
		t.ExtraTurns = p.Turn
	case EvConcede, EvConcedeVoid:
		var p concedeP
		if err := decode(e, &p); err != nil {
			return err
		}
		t, err := tableOf(p.Table)
		if err != nil {
			return err
		}
		if e.Type == EvConcede {
			if p.Team != SideA && p.Team != SideB {
				return ErrPayload
			}
			t.Conceded = p.Team
		} else {
			t.Conceded = ""
		}
		clear(t.Choices)
		s.revise(e.Seq)
	case EvEscalate:
		var p noteP
		if err := decode(e, &p); err != nil {
			return err
		}
		side := ""
		if e.Team != nil {
			side = s.room.sideOf(*e.Team)
		}
		s.Escalations = append(s.Escalations, Escalation{Seq: e.Seq, At: e.At, Team: side, Table: p.Table, Note: p.Note})
	case EvEscalationTaken:
		var p closeP
		if err := decode(e, &p); err != nil {
			return err
		}
		for i := range s.Escalations {
			if s.Escalations[i].Seq == p.Escalation {
				s.Escalations[i].Taken = true
				if e.Account != nil {
					s.Escalations[i].By = *e.Account
				}
			}
		}
	case EvEscalationClosed:
		var p closeP
		if err := decode(e, &p); err != nil {
			return err
		}
		for i := range s.Escalations {
			if s.Escalations[i].Seq == p.Escalation {
				s.Escalations[i].Closed = true
			}
		}
	case EvCaptain:
		var p captainP
		if err := decode(e, &p); err != nil {
			return err
		}
		s.Captains[p.Team] = p.Player
	case EvConfirm:
		var p confirmP
		if err := decode(e, &p); err != nil {
			return err
		}
		if e.Account == nil || *e.Account == 0 || (p.Team != SideA && p.Team != SideB) {
			return ErrPayload
		}
		if p.Revision != s.Revision || s.confirmedByOther(DuelActor{Account: *e.Account}, p.Team) {
			return ErrPayload
		}
		s.Confirmed[p.Team] = p.Revision
		s.ConfirmedBy[p.Team] = *e.Account
	case EvDispute:
		s.Disputed = true
		clear(s.Confirmed)
		// A new revision: confirmations given before can't count once the
		// dispute is closed, and each reconfirmation is its own record.
		s.revise(e.Seq)
	case EvDisputeClosed:
		s.Disputed = false
	case EvNoShow:
		var p sideP
		if err := decode(e, &p); err != nil {
			return err
		}
		s.NoShow = p.Team
		s.revise(e.Seq)
		s.noShowRevision = e.Seq
	case EvNoShowVoid:
		s.NoShow = ""
		s.revise(e.Seq)
	case EvPublish:
		var p publishP
		if err := decode(e, &p); err != nil {
			return err
		}
		s.PublishedRevision = p.Revision
	case EvReopen:
		clear(s.Confirmed)
		s.revise(e.Seq)
	case EvReset:
	default:
		return ErrUnknownEvent
	}
	return nil
}

// blindSide is the side seating first at table no by §4.4: Team A (the roll
// winner) at tables 1 and 4, Team B at 2 and 3.
func (s DuelState) blindSide(no int) string {
	if s.RollWinner == "" || no > DuelTables {
		return ""
	}
	if no == 1 || no == 4 {
		return s.RollWinner
	}
	return other(s.RollWinner)
}

func (s DuelState) passed(before time.Duration, now time.Time) bool {
	if s.Opened {
		return true
	}
	start := s.Match.ScheduledAt
	return start != nil && !now.Before(start.Add(-before))
}

func (s DuelState) mainDone() bool {
	for _, t := range s.Tables {
		if t.No <= DuelTables && !t.Done() {
			return false
		}
	}
	return true
}

func (s DuelState) allSeated() bool {
	for _, t := range s.Tables {
		if t.No <= DuelTables && !t.Seated() {
			return false
		}
	}
	return true
}

// championship: the stages whose level duels the captains' Bo1 decides
// (§6). Whether relegation ties use it too is undecided; they go to a ruling.
func (s DuelState) championship() bool {
	return slices.Contains([]string{"semi1", "semi2", "final"}, s.Match.Stage)
}

// level: tables 1–4 done and the duel level on matches and games.
func (s DuelState) level() bool {
	return s.mainDone() && scoreTables(s.Tables).Winner == ""
}

func (s DuelState) needsDecider() bool { return s.championship() && s.level() }

func (s DuelState) decider() *DuelTable {
	i := slices.IndexFunc(s.Tables, func(t DuelTable) bool { return t.No == DeciderTable })
	if i < 0 {
		return nil
	}
	return &s.Tables[i]
}

func (s DuelState) resultReady() bool {
	if s.NoShow != "" {
		return true
	}
	if !s.mainDone() {
		return false
	}
	if s.needsDecider() {
		d := s.decider()
		return d != nil && d.Done()
	}
	return true
}

func (s DuelState) phaseAt(now time.Time) string {
	switch {
	case s.room.Correction != 0, s.PublishedRevision != 0 && s.PublishedRevision == s.Revision:
		return DuelPhasePublished
	case s.resultReady():
		return DuelPhaseReview
	case s.allSeated() && s.needsDecider():
		return DuelPhaseDecider
	case s.allSeated():
		return DuelPhasePlaying
	case s.RollWinner != "":
		return DuelPhaseSeating
	case !s.passed(DuelLineupsBefore, now):
		return DuelPhaseLineup
	case !s.passed(DuelRevealBefore, now):
		return DuelPhaseLocked
	case !s.passed(DuelCheckInBefore, now):
		return DuelPhaseRevealed
	case !s.passed(DuelRollBefore, now):
		return DuelPhaseCheckIn
	}
	return DuelPhaseRoll
}

// Blockers are what keeps the roll from starting: "lineup_a", "check_in_b",
// "attestation_a" (a player's attestation was withdrawn after the lineup), …
func (s DuelState) Blockers() []string {
	out := []string{}
	for _, side := range []string{SideA, SideB} {
		if len(s.Lineups[side]) != DuelLineupSize {
			out = append(out, "lineup_"+side)
		} else if slices.ContainsFunc(s.Lineups[side], func(l LineupSlot) bool { return s.lacksAttestation(l.Player) }) {
			out = append(out, "attestation_"+side)
		}
	}
	for _, side := range []string{SideA, SideB} {
		if !s.CheckedIn[side] {
			out = append(out, "check_in_"+side)
		}
	}
	return out
}

// lacksAttestation is false from the first roll on, when a lineup can't be
// changed any more.
func (s DuelState) lacksAttestation(player int64) bool {
	return len(s.Rolls) == 0 && s.NoShow == "" && s.members[player].NotAttested
}

func (s DuelState) currentRound() int {
	if n := len(s.Rolls); n > 0 && !s.Rolls[n-1].Done {
		return n
	}
	return len(s.Rolls) + 1
}

func (s DuelState) rolled(side string) bool {
	round := s.currentRound()
	if round > len(s.Rolls) {
		return false
	}
	if side == SideA {
		return s.Rolls[round-1].A != nil
	}
	return s.Rolls[round-1].B != nil
}

// NextSeat is the table and side to seat next during seating, and whether
// that side seats blind.
func (s DuelState) NextSeat() (table int, side string, blind bool) {
	if s.RollWinner == "" {
		return 0, "", false
	}
	for _, t := range s.Tables {
		if t.No > DuelTables {
			continue
		}
		if t.player(t.Blind) == 0 {
			return t.No, t.Blind, true
		}
		if c := other(t.Blind); t.player(c) == 0 {
			return t.No, c, false
		}
	}
	return 0, "", false
}

func (s DuelState) inLineup(side string, player int64) bool {
	return slices.ContainsFunc(s.Lineups[side], func(l LineupSlot) bool { return l.Player == player })
}

func (s DuelState) seatedAnywhere(side string, player int64) bool {
	return slices.ContainsFunc(s.Tables, func(t DuelTable) bool { return t.No <= DuelTables && t.player(side) == player })
}

func (s DuelState) unseated(side string) []int64 {
	var out []int64
	for _, l := range s.Lineups[side] {
		if !s.seatedAnywhere(side, l.Player) {
			out = append(out, l.Player)
		}
	}
	return out
}

func (s DuelState) roundDone(round int) bool {
	for _, t := range s.Tables {
		if t.Round() == round && !t.Done() {
			return false
		}
	}
	return true
}

func (s DuelState) started() bool {
	return slices.ContainsFunc(s.Tables, func(t DuelTable) bool { return t.StartedAt != nil })
}

func (s DuelState) openEscalation(seq int64) bool {
	return slices.ContainsFunc(s.Escalations, func(e Escalation) bool { return e.Seq == seq && !e.Closed })
}

func (a DuelActor) may(r Right) bool {
	return a.Role == RoleAdmin || (a.Role == RoleTeam && a.Rights&r != 0)
}

func (s DuelState) allowed(act string, a DuelActor, now time.Time) error {
	phase := s.phaseAt(now)
	in := func(phases ...string) bool { return slices.Contains(phases, phase) }
	admin := a.Role == RoleAdmin
	if s.room.Correction != 0 && !slices.Contains([]string{ActTakeEscalation, ActCloseEscalation, ActCloseDispute, ActReset}, act) {
		return ErrCorrected
	}
	need := func(r Right, phases ...string) error {
		switch {
		case !a.may(r):
			return ErrForbidden
		case !in(phases...):
			return ErrPhase
		}
		return nil
	}
	switch act {
	case ActOpen:
		switch {
		case !admin:
			return ErrForbidden
		case s.Opened:
			return ErrOpened
		case !in(DuelPhaseLineup, DuelPhaseLocked, DuelPhaseRevealed, DuelPhaseCheckIn):
			return ErrPhase
		}
	case ActLineup:
		if !a.may(RightManage) {
			return ErrForbidden
		}
		// A late lineup is the league's call (season-4 decisions), so only an
		// admin enters one, and only before the roll.
		if admin {
			if s.RollWinner != "" || len(s.Rolls) > 0 || s.NoShow != "" {
				return ErrPhase
			}
		} else if phase != DuelPhaseLineup {
			return ErrLocked
		}
	case ActCheckIn:
		if err := need(RightManage, DuelPhaseCheckIn, DuelPhaseRoll); err != nil {
			return err
		}
		if len(s.Rolls) > 0 {
			return ErrPhase
		}
	case ActRoll:
		if err := need(RightManage, DuelPhaseRoll); err != nil {
			return err
		}
		if len(s.Blockers()) > 0 {
			return ErrBlocked
		}
		if a.Role == RoleTeam && s.rolled(a.Side) {
			return ErrRolled
		}
	case ActSeat:
		if err := need(RightManage, DuelPhaseSeating); err != nil {
			return err
		}
		if _, side, _ := s.NextSeat(); a.Role == RoleTeam && side != a.Side {
			return ErrSeatTurn
		}
	case ActStart, ActChoose:
		return need(RightReport, DuelPhasePlaying, DuelPhaseDecider)
	case ActGame, ActVoid:
		if admin {
			return need(RightReport, DuelPhasePlaying, DuelPhaseDecider, DuelPhaseReview, DuelPhasePublished)
		}
		return need(RightReport, DuelPhasePlaying, DuelPhaseDecider, DuelPhaseReview)
	case ActConcede, ActVoidConcession:
		if admin {
			return need(RightReport, DuelPhasePlaying, DuelPhaseDecider, DuelPhaseReview, DuelPhasePublished)
		}
		return need(RightReport, DuelPhasePlaying, DuelPhaseDecider, DuelPhaseReview)
	case ActExtraTurn, ActTime:
		return need(RightReport, DuelPhasePlaying)
	case ActEscalate:
		if a.Role != RoleTeam && !admin {
			return ErrForbidden
		}
		if in(DuelPhaseLineup, DuelPhaseLocked, DuelPhasePublished) {
			return ErrPhase
		}
	case ActTakeEscalation, ActCloseEscalation:
		if a.Role != RoleJudge && !admin {
			return ErrForbidden
		}
		if !slices.ContainsFunc(s.Escalations, func(e Escalation) bool { return !e.Closed }) {
			return ErrEscalation
		}
	case ActCaptain:
		if err := need(RightManage, DuelPhaseDecider); err != nil {
			return err
		}
		if s.decider() != nil {
			return ErrPhase
		}
	case ActConfirm:
		if err := need(RightConfirm, DuelPhaseReview); err != nil {
			return err
		}
		// A reopened no-show is decided by an admin: voided and played, or
		// corrected.
		if s.NoShow != "" {
			return ErrPhase
		}
		if s.Disputed {
			return ErrDisputed
		}
		// An admin may confirm either side, so having confirmed one leaves
		// nothing; a team member is bound to their own side.
		side := ""
		if a.Role == RoleTeam {
			side = a.Side
		}
		if s.confirmedByOther(a, side) {
			return ErrSameConfirmer
		}
	case ActDispute:
		if !a.may(RightConfirm) && !a.may(RightManage) {
			return ErrForbidden
		}
		switch {
		case !in(DuelPhaseReview):
			return ErrPhase
		case s.Disputed:
			return ErrDisputed
		}
	case ActCloseDispute:
		switch {
		case !admin:
			return ErrForbidden
		case !s.Disputed:
			return ErrPhase
		}
	case ActNoShow:
		switch {
		case !admin:
			return ErrForbidden
		case s.NoShow != "" || in(DuelPhasePublished):
			return ErrPhase
		case s.started():
			return ErrNoShowLater
		}
	case ActVoidNoShow:
		// Also after the no-show's automatic publication: that is when a
		// wrong one surfaces.
		switch {
		case !admin:
			return ErrForbidden
		case s.NoShow == "":
			return ErrNoShow
		}
	case ActReset:
		if !admin {
			return ErrForbidden
		}
	default:
		return ErrCommand
	}
	return nil
}

func (s DuelState) Allowed(act string, a DuelActor, now time.Time) error {
	return s.allowed(act, a, now)
}

func (s DuelState) Can(a DuelActor, now time.Time) []string {
	out := []string{}
	for _, act := range duelActions {
		if s.allowed(act, a, now) == nil {
			out = append(out, act)
		}
	}
	return out
}

func duelSide(cmd DuelCommand, a DuelActor) (string, error) {
	switch a.Role {
	case RoleTeam:
		if cmd.Team != "" && cmd.Team != a.Side {
			return "", ErrForbidden
		}
		return a.Side, nil
	case RoleAdmin:
		if cmd.Team != SideA && cmd.Team != SideB {
			return "", ErrTeam
		}
		return cmd.Team, nil
	}
	return "", ErrForbidden
}

// ValidateDuel turns cmd by a into the events to append, the server's own
// follow-ups (roll_result, the forced last seats, the decider's seats,
// publish) included, numbered after s.Seq.
func ValidateDuel(s DuelState, cmd DuelCommand, a DuelActor, now time.Time) ([]Event, error) {
	if err := s.allowed(cmd.Type, a, now); err != nil {
		return nil, err
	}
	e, err := s.command(cmd, a, now)
	if err != nil {
		return nil, err
	}
	evs := []Event{e}
	for {
		evs[len(evs)-1].Seq = s.Seq + int64(len(evs))
		next, err := s.with(evs, now)
		if err != nil {
			return nil, err
		}
		f := next.followUp(now)
		if f == nil {
			return evs, nil
		}
		evs = append(evs, *f)
	}
}

func (s DuelState) with(evs []Event, now time.Time) (DuelState, error) {
	r := s.room
	r.Events = append(slices.Clip(r.Events), evs...)
	return ReplayDuel(r, now)
}

func (s DuelState) command(cmd DuelCommand, a DuelActor, now time.Time) (Event, error) {
	by := &a.Account
	sided := func(typ string, f func(side string) (any, error)) (Event, error) {
		side, err := duelSide(cmd, a)
		if err != nil {
			return Event{}, err
		}
		p, err := f(side)
		if err != nil {
			return Event{}, err
		}
		return event(typ, ptr(s.room.teamOf(side)), by, now, p), nil
	}
	tableOf := func(no int) (DuelTable, error) {
		if t := s.table(no); t != nil {
			return *t, nil
		}
		return DuelTable{}, ErrTable
	}
	switch cmd.Type {
	case ActOpen:
		return event(EvOpen, nil, by, now, struct{}{}), nil
	case ActLineup:
		return sided(EvLineup, func(side string) (any, error) {
			entries, err := s.lineup(side, cmd.Lineup)
			return lineupP{side, entries}, err
		})
	case ActCheckIn:
		return sided(EvCheckIn, func(side string) (any, error) {
			if s.CheckedIn[side] {
				return nil, ErrUnchanged
			}
			return sideP{side}, nil
		})
	case ActRoll:
		return sided(EvRoll, func(side string) (any, error) {
			if s.rolled(side) {
				return nil, ErrRolled
			}
			v := cmd.Value
			if v == 0 {
				v = Roll()
			}
			if v < 1 || v > 20 {
				return nil, ErrPayload
			}
			return rollP{side, s.currentRound(), v}, nil
		})
	case ActSeat:
		return sided(EvSeat, func(side string) (any, error) {
			table, turn, blind := s.NextSeat()
			if side != turn {
				return nil, ErrSeatTurn
			}
			if !s.inLineup(side, cmd.Player) || s.seatedAnywhere(side, cmd.Player) {
				return nil, ErrPlayer
			}
			return seatEvP{table, side, cmd.Player, blind}, nil
		})
	case ActStart:
		t, err := tableOf(cmd.Table)
		if err != nil {
			return Event{}, err
		}
		switch {
		case t.StartedAt != nil:
			return Event{}, ErrStarted
		case t.Conceded != "":
			return Event{}, ErrConceded
		case !t.Seated():
			return Event{}, ErrNotReady
		case !s.passed(0, now):
			return Event{}, ErrNotReady
		case t.Round() > 1 && !s.roundDone(t.Round()-1):
			return Event{}, ErrNotReady
		}
		return event(EvTableStart, nil, by, now, tableP{t.No}), nil
	case ActChoose:
		t, err := tableOf(cmd.Table)
		if err != nil {
			return Event{}, err
		}
		no := len(t.Games) + 1
		switch {
		case t.StartedAt == nil || t.Done() || cmd.Game != no:
			return Event{}, ErrGame
		case cmd.OnPlay != SideA && cmd.OnPlay != SideB:
			return Event{}, ErrWinner
		case t.OnPlay(no) != "":
			return Event{}, ErrUnchanged
		}
		chooser := t.Chooser(no)
		switch {
		case chooser == "" && a.Role != RoleAdmin:
			// Who is on the play in the decider's one game is undecided.
			return Event{}, ErrPolicy
		case chooser != "" && a.Role == RoleTeam && a.Side != chooser:
			return Event{}, ErrForbidden
		}
		return event(EvPlayChoice, nil, by, now, choiceP{t.No, no, cmd.OnPlay}), nil
	case ActGame:
		t, err := tableOf(cmd.Table)
		if err != nil {
			return Event{}, err
		}
		if cmd.Winner != SideA && cmd.Winner != SideB {
			return Event{}, ErrWinner
		}
		if err := s.editable(t, a); err != nil {
			return Event{}, err
		}
		if t.Conceded != "" {
			return Event{}, ErrConceded
		}
		switch no := len(t.Games); {
		case cmd.Game == no && no > 0:
			if t.Games[no-1].Winner == cmd.Winner {
				return Event{}, ErrUnchanged
			}
		case cmd.Game != no+1:
			return Event{}, ErrGame
		case t.StartedAt == nil || t.Done():
			return Event{}, ErrGame
		case t.OnPlay(cmd.Game) == "":
			return Event{}, ErrChoice
		}
		return event(EvGame, nil, by, now, duelGameP{t.No, cmd.Game, cmd.Winner}), nil
	case ActVoid:
		t, err := tableOf(cmd.Table)
		if err != nil {
			return Event{}, err
		}
		if err := s.editable(t, a); err != nil {
			return Event{}, err
		}
		if t.Conceded != "" {
			return Event{}, ErrConceded
		}
		if (cmd.Game == 0 && !t.TimeCalled) || (cmd.Game != 0 && cmd.Game != len(t.Games)) {
			return Event{}, ErrGame
		}
		return event(EvGameVoid, nil, by, now, voidP{t.No, cmd.Game}), nil
	case ActConcede, ActVoidConcession:
		return s.concession(cmd, a, now)
	case ActExtraTurn:
		t, err := tableOf(cmd.Table)
		if err != nil {
			return Event{}, err
		}
		switch {
		case t.No > DuelTables:
			// Whether the decider has a time limit at all is undecided.
			return Event{}, ErrPolicy
		case t.StartedAt == nil || t.Done():
			return Event{}, ErrGame
		case cmd.Value == t.ExtraTurns:
			return Event{}, ErrUnchanged
		case cmd.Value < 0 || cmd.Value > DuelExtraTurns || (cmd.Value != t.ExtraTurns+1 && cmd.Value != t.ExtraTurns-1):
			return Event{}, ErrPayload
		case a.Role != RoleAdmin && now.Before(t.StartedAt.Add(DuelTableTime)):
			return Event{}, ErrTooEarly
		}
		return event(EvExtraTurn, nil, by, now, extraTurnP{t.No, cmd.Value}), nil
	case ActTime:
		t, err := tableOf(cmd.Table)
		if err != nil {
			return Event{}, err
		}
		switch {
		case t.No > DuelTables:
			// Whether a timed-out decider can end at all is undecided.
			return Event{}, ErrPolicy
		case t.StartedAt == nil || t.Done():
			return Event{}, ErrGame
		case t.ExtraTurns < DuelExtraTurns:
			return Event{}, ErrExtraTurns
		}
		return event(EvTime, nil, by, now, tableP{t.No}), nil
	case ActEscalate:
		note, ok := text(cmd.Note)
		if !ok || note == "" {
			return Event{}, ErrReason
		}
		if cmd.Table != 0 && s.table(cmd.Table) == nil {
			return Event{}, ErrTable
		}
		var team *int64
		if a.Role == RoleTeam {
			team = ptr(s.room.teamOf(a.Side))
		} else if cmd.Team != "" {
			team = ptr(s.room.teamOf(cmd.Team))
		}
		return event(EvEscalate, team, by, now, noteP{cmd.Table, note}), nil
	case ActTakeEscalation:
		i := slices.IndexFunc(s.Escalations, func(e Escalation) bool { return e.Seq == cmd.Escalation && !e.Closed })
		switch {
		case i < 0:
			return Event{}, ErrEscalation
		case s.Escalations[i].Taken:
			return Event{}, ErrTaken
		}
		return event(EvEscalationTaken, nil, by, now, closeP{Escalation: cmd.Escalation}), nil
	case ActCloseEscalation:
		note, ok := text(cmd.Note)
		if !ok {
			return Event{}, ErrReason
		}
		if !s.openEscalation(cmd.Escalation) {
			return Event{}, ErrEscalation
		}
		return event(EvEscalationClosed, nil, by, now, closeP{cmd.Escalation, note}), nil
	case ActCaptain:
		return sided(EvCaptain, func(side string) (any, error) {
			m, ok := s.members[cmd.Player]
			// Who may captain is undecided; any eligible roster player may.
			if !ok || m.TeamID != s.room.teamOf(side) || !m.Eligible {
				return nil, ErrPlayer
			}
			if s.Captains[side] == cmd.Player {
				return nil, ErrUnchanged
			}
			return captainP{side, cmd.Player}, nil
		})
	case ActConfirm:
		if !a.may(RightConfirm) {
			return Event{}, ErrForbidden
		}
		return sided(EvConfirm, func(side string) (any, error) {
			switch {
			case cmd.Revision != s.Revision:
				return nil, ErrRevision
			case s.Confirmed[side] == s.Revision:
				return nil, ErrUnchanged
			case s.confirmedByOther(a, side):
				return nil, ErrSameConfirmer
			}
			return confirmP{side, s.Revision}, nil
		})
	case ActDispute:
		note, ok := text(cmd.Note)
		if !ok || note == "" {
			return Event{}, ErrReason
		}
		return sided(EvDispute, func(side string) (any, error) { return noteP{Note: note}, nil })
	case ActCloseDispute:
		note, ok := text(cmd.Note)
		if !ok {
			return Event{}, ErrReason
		}
		return event(EvDisputeClosed, nil, by, now, noteP{Note: note}), nil
	case ActNoShow:
		if cmd.Revision != s.Revision {
			return Event{}, ErrRevision
		}
		return sided(EvNoShow, func(side string) (any, error) { return sideP{side}, nil })
	case ActVoidNoShow:
		note, ok := text(cmd.Note)
		switch {
		case !ok || note == "":
			return Event{}, ErrReason
		case cmd.Revision != s.Revision:
			return Event{}, ErrRevision
		}
		return event(EvNoShowVoid, ptr(s.room.teamOf(s.NoShow)), by, now, noShowVoidP{s.NoShow, note}), nil
	}
	return Event{}, ErrCommand
}

// concession records or takes back a player's concession of their Bo3. A
// team concedes for its own side only; taking a concession back needs a
// note, so the other team and the league can see why the table changed.
func (s DuelState) concession(cmd DuelCommand, a DuelActor, now time.Time) (Event, error) {
	side, err := duelSide(cmd, a)
	if err != nil {
		return Event{}, err
	}
	t := s.table(cmd.Table)
	switch {
	case t == nil:
		return Event{}, ErrTable
	case cmd.Revision != s.Revision:
		return Event{}, ErrRevision
	}
	if err := s.editable(*t, a); err != nil {
		return Event{}, err
	}
	note, ok := text(cmd.Note)
	if !ok {
		return Event{}, ErrReason
	}
	team := ptr(s.room.teamOf(side))
	if cmd.Type == ActVoidConcession {
		switch {
		case t.Conceded == "":
			return Event{}, ErrNotConceded
		case t.Conceded != side:
			return Event{}, ErrForbidden
		case note == "":
			return Event{}, ErrReason
		}
		return event(EvConcedeVoid, team, &a.Account, now, concedeP{t.No, side, note}), nil
	}
	switch {
	case t.Conceded != "":
		return Event{}, ErrUnchanged
	case t.No > DuelTables, !t.Seated(), t.Done():
		return Event{}, ErrConcession
	}
	return event(EvConcede, team, &a.Account, now, concedeP{t.No, side, note}), nil
}

func (s DuelState) lineup(side string, entries []LineupEntry) ([]LineupSlot, error) {
	if len(entries) != DuelLineupSize {
		return nil, ErrLineup
	}
	team := s.room.teamOf(side)
	var out []LineupSlot
	seen := map[int64]bool{}
	for _, l := range entries {
		m, okM := s.members[l.Player]
		d, okD := s.decks[l.Deck]
		switch {
		case !okM || !okD || seen[l.Player] || seen[-l.Deck]:
			return nil, ErrLineup
		case m.TeamID != team || !m.Eligible:
			return nil, ErrLineup
		case d.TeamID != team || d.PlayerID != l.Player || !d.Legal:
			return nil, ErrLineup
		}
		seen[l.Player], seen[-l.Deck] = true, true
		out = append(out, LineupSlot{Player: l.Player, Deck: d.ID, Inks: d.Inks, List: d.List})
	}
	if old := s.Lineups[side]; slices.Equal(old, out) {
		return nil, ErrUnchanged
	}
	return out, nil
}

// editable narrows what allowed's phases let a team change: once a captain
// is named, tables 1–4 are frozen for teams, since a correction there could
// undo the level that called the decider. Admins are not restricted here;
// allowed alone lets them correct games even after publication.
func (s DuelState) editable(t DuelTable, a DuelActor) error {
	if a.Role == RoleAdmin {
		return nil
	}
	if t.No <= DuelTables && len(s.Captains) > 0 {
		return ErrDeciderOpen
	}
	return nil
}

func (s DuelState) followUp(now time.Time) *Event {
	sys := func(typ string, team *int64, p any) *Event {
		e := event(typ, team, nil, now, p)
		return &e
	}
	if s.room.Correction != 0 {
		return nil
	}
	if s.NoShow != "" {
		if s.Revision == s.noShowRevision && s.PublishedRevision != s.Revision {
			return sys(EvPublish, nil, publishP{s.Revision, s.Result()})
		}
		return nil
	}
	switch s.phaseAt(now) {
	case DuelPhaseRoll:
		if n := len(s.Rolls); n > 0 && !s.Rolls[n-1].Done && s.Rolls[n-1].A != nil && s.Rolls[n-1].B != nil {
			r := s.Rolls[n-1]
			p := rollResultP{Round: n, A: *r.A, B: *r.B}
			if *r.A != *r.B {
				w := SideA
				if *r.B > *r.A {
					w = SideB
				}
				p.Winner = &w
			}
			return sys(EvRollResult, nil, p)
		}
	case DuelPhaseSeating:
		table, side, blind := s.NextSeat()
		if left := s.unseated(side); len(left) == 1 {
			return sys(EvSeat, ptr(s.room.teamOf(side)), seatEvP{table, side, left[0], blind})
		}
	case DuelPhaseDecider:
		if s.Captains[SideA] == 0 || s.Captains[SideB] == 0 {
			return nil
		}
		for _, side := range []string{SideA, SideB} {
			if d := s.decider(); d == nil || d.player(side) == 0 {
				return sys(EvSeat, ptr(s.room.teamOf(side)), seatEvP{Table: DeciderTable, Team: side, Player: s.Captains[side]})
			}
		}
	case DuelPhaseReview:
		if !s.Disputed && s.Confirmed[SideA] == s.Revision && s.Confirmed[SideB] == s.Revision {
			return sys(EvPublish, nil, publishP{s.Revision, s.Result()})
		}
	}
	return nil
}

// Result is the duel scored as it stands; final once PublishedRevision
// equals Revision.
func (s DuelState) Result() DuelResult {
	if s.NoShow != "" {
		r := DuelResult{NoShow: s.NoShow, Winner: other(s.NoShow)}
		if r.Winner == SideA {
			r.PointsA = 3
		} else {
			r.PointsB = 3
		}
		return r
	}
	r := scoreTables(s.Tables)
	if !s.Match.Knockout() {
		return r
	}
	r.PointsA, r.PointsB = 0, 0
	switch {
	case !s.level():
	case s.championship():
		if d := s.decider(); d != nil && (d.Outcome() == SideA || d.Outcome() == SideB) {
			r.Decider, r.Winner = d.Outcome(), d.Outcome()
		}
	default:
		r.RulingNeeded = true
	}
	return r
}

// Gates are the times the room moves on by itself; nil for an undated match.
type DuelGates struct {
	Lineups, Reveal, CheckIn, Roll, Start *time.Time
}

func (s DuelState) Gates() DuelGates {
	start := s.Match.ScheduledAt
	if start == nil {
		return DuelGates{}
	}
	at := func(d time.Duration) *time.Time {
		t := start.Add(-d)
		return &t
	}
	return DuelGates{at(DuelLineupsBefore), at(DuelRevealBefore), at(DuelCheckInBefore), at(DuelRollBefore), at(0)}
}

// NextChange is the next time after the replay's now when views change
// without an event: a gate, or a table's 60 minutes running out.
func (s DuelState) NextChange() *time.Time {
	var out *time.Time
	consider := func(t *time.Time) {
		if t != nil && t.After(s.now) && (out == nil || t.Before(*out)) {
			out = t
		}
	}
	if !s.Opened && !s.started() {
		g := s.Gates()
		for _, t := range []*time.Time{g.Lineups, g.Reveal, g.CheckIn, g.Roll, g.Start} {
			consider(t)
		}
	}
	for _, t := range s.Tables {
		if t.StartedAt != nil && !t.Done() {
			consider(ptr(t.StartedAt.Add(DuelTableTime)))
		}
	}
	return out
}

func (s DuelState) Events() []Event { return s.events }

// LeagueDuel is the duel for league scoring and standings: tables 1–4, or
// none for a no-show. The captains' Bo1 is not a table (see Result.Decider).
func (s DuelState) LeagueDuel() league.Duel {
	d := league.Duel{TeamA: s.room.TeamA.Slug, TeamB: s.room.TeamB.Slug, NoShow: league.Side(s.NoShow)}
	if s.NoShow != "" {
		return d
	}
	for _, t := range s.Tables {
		if t.No <= DuelTables {
			d.Tables = append(d.Tables, tableResult(t))
		}
	}
	return d
}

func (s DuelState) Member(player int64) (Member, bool) {
	m, ok := s.members[player]
	return m, ok
}
