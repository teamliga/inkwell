package draft

import (
	"slices"
	"strings"
	"time"

	"inkwell/internal/league"
)

type DuelGatesJSON struct {
	Lineups *string `json:"lineups"`
	Reveal  *string `json:"reveal"`
	CheckIn *string `json:"checkIn"`
	Roll    *string `json:"roll"`
	Start   *string `json:"start"`
}

type DuelViewerJSON struct {
	Role string   `json:"role"`
	Side *string  `json:"side"`
	Can  []string `json:"can"`
}

type LineupPlayerJSON struct {
	Player PlayerJSON `json:"player"`
	Deck   *int64     `json:"deck,omitempty"`
	Ink    string     `json:"ink"`
	Inks   []string   `json:"inks"`
	List   *string    `json:"list,omitempty"`
	// Only for the player's own side: they need a new age attestation or a
	// replacement before the roll.
	NotAttested bool `json:"notAttested,omitempty"`
}

type LineupJSON struct {
	Submitted bool `json:"submitted"`
	// Nil while v may not see who plays.
	Players *[]LineupPlayerJSON `json:"players"`
}

type DuelSideJSON struct {
	Player *PlayerJSON `json:"player"`
	Ink    *string     `json:"ink,omitempty"`
	Inks   []string    `json:"inks,omitempty"`
	List   *string     `json:"list,omitempty"`
}

type DuelGameJSON struct {
	No int `json:"no"`
	// nil when not recorded, see DuelTable.OnPlay.
	OnPlay *string `json:"onPlay"`
	Winner string  `json:"winner"`
}

type DuelTableJSON struct {
	No     int          `json:"no"`
	Round  int          `json:"round"`
	Blind  *string      `json:"blind"`
	A      DuelSideJSON `json:"a"`
	B      DuelSideJSON `json:"b"`
	Start  *string      `json:"startedAt"`
	TimeAt *string      `json:"timeAt"`
	// The 60 minutes ran out and the table isn't done: the extra turns are
	// played at the table, then a game or the end on time is reported.
	Overtime   bool `json:"overtime"`
	TimeCalled bool `json:"timeCalled"`
	// The side that conceded the Bo3; Games stay as played, Score counts
	// the concession.
	Conceded *string        `json:"conceded"`
	Games    []DuelGameJSON `json:"games"`
	Score    ScoreJSON      `json:"score"`
	Done     bool           `json:"done"`
	Outcome  *string        `json:"outcome"`
	// Who is on the play in the next game; nil once done, from game 2 on (the
	// loser chooses at the table) and while the decider's is undecided.
	NextOnPlay *string `json:"nextOnPlay"`
}

type SeatTurnJSON struct {
	Table int    `json:"table"`
	Side  string `json:"side"`
	Blind bool   `json:"blind"`
}

type ConfirmJSON struct {
	A *int64 `json:"a"`
	B *int64 `json:"b"`
}

type DuelResultJSON struct {
	DuelResult
	Revision  int64       `json:"revision"`
	Final     bool        `json:"final"`
	Published *int64      `json:"publishedRevision"`
	Confirmed ConfirmJSON `json:"confirmed"`
	Disputed  bool        `json:"disputed"`
	// Who disputed and why, for the room's participants.
	Dispute *DisputeJSON `json:"dispute,omitempty"`
	// The revision of an admin's correction that is the official result in
	// place of the room's.
	Correction *int `json:"correction,omitempty"`
}

type DisputeJSON struct {
	At   string  `json:"at"`
	Team *string `json:"team"`
	Note string  `json:"note"`
}

type EscalationJSON struct {
	Seq   int64   `json:"seq"`
	At    string  `json:"at"`
	Team  *string `json:"team"`
	Table *int    `json:"table"`
	Note  string  `json:"note"`
	Taken bool    `json:"taken"`
	// The viewer took it.
	Mine   bool `json:"mine"`
	Closed bool `json:"closed"`
}

type DuelView struct {
	MatchID   int64          `json:"matchId"`
	Format    string         `json:"format"`
	Seq       int64          `json:"seq"`
	ServerNow string         `json:"serverNow"`
	Phase     string         `json:"phase"`
	Gates     DuelGatesJSON  `json:"gates"`
	Opened    bool           `json:"opened"`
	Viewer    DuelViewerJSON `json:"viewer"`
	Teams     struct {
		A TeamJSON `json:"a"`
		B TeamJSON `json:"b"`
	} `json:"teams"`
	Lineups struct {
		A LineupJSON `json:"a"`
		B LineupJSON `json:"b"`
	} `json:"lineups"`
	CheckedIn struct {
		A bool `json:"a"`
		B bool `json:"b"`
	} `json:"checkedIn"`
	Blockers []string  `json:"blockers"`
	Roll     RollsJSON `json:"roll"`
	// The side that is Team A of §4.4, once rolled.
	TeamA       *string           `json:"teamA"`
	NextSeat    *SeatTurnJSON     `json:"nextSeat"`
	Tables      []DuelTableJSON   `json:"tables"`
	Captains    *map[string]bool  `json:"captainsNamed,omitempty"`
	Result      *DuelResultJSON   `json:"result"`
	Escalations *[]EscalationJSON `json:"escalations,omitempty"`
	Log         []LogEntry        `json:"log"`
}

func (a DuelActor) team() bool { return a.Role == RoleTeam }

// own: a's own side, or an admin, sees side's hidden things.
func (a DuelActor) own(side string) bool {
	return a.Role == RoleAdmin || (a.Role == RoleTeam && a.Side == side)
}

func (a DuelActor) participant() bool {
	return a.Role == RoleTeam || a.Role == RoleJudge || a.Role == RoleAdmin
}

func (s DuelState) player(id int64) *PlayerJSON {
	if id == 0 {
		return nil
	}
	m := s.members[id]
	return &PlayerJSON{m.Slug, m.Name}
}

func (s DuelState) slot(side string, player int64) (LineupSlot, bool) {
	for _, l := range s.Lineups[side] {
		if l.Player == player {
			return l, true
		}
	}
	return LineupSlot{}, false
}

// ProjectDuel is s as a may see it at now. Opposing lists stay hidden from
// teams and judges until the result is published; players and colours open
// to the other team and the judges at the reveal, to spectators table by
// table as they are seated.
func ProjectDuel(r DuelRoom, s DuelState, a DuelActor, now time.Time) DuelView {
	phase := s.phaseAt(now)
	// Opposing lists are public only while the room's published result is
	// the official one, as on the store's deck pages: a withdrawn, reopened
	// or corrected one takes them back.
	lists := r.Correction == 0 && phase == DuelPhasePublished
	reveal := s.passed(DuelRevealBefore, now)
	out := DuelView{MatchID: r.Match.ID, Format: FormatDACH2027, Seq: s.Seq, ServerNow: now.UTC().Format(time.RFC3339),
		Phase: phase, Opened: s.Opened, Blockers: s.blockersFor(a), Tables: []DuelTableJSON{}, Log: []LogEntry{}}
	g := s.Gates()
	out.Gates = DuelGatesJSON{rfc(g.Lineups), rfc(g.Reveal), rfc(g.CheckIn), rfc(g.Roll), rfc(g.Start)}
	out.Viewer = DuelViewerJSON{Role: a.Role, Can: s.Can(a, now)}
	if a.team() {
		out.Viewer.Side = ptr(a.Side)
	}
	out.Teams.A = TeamJSON{r.TeamA.Slug, r.TeamA.Name}
	out.Teams.B = TeamJSON{r.TeamB.Slug, r.TeamB.Name}
	out.Lineups.A = s.lineupJSON(SideA, a, reveal, lists)
	out.Lineups.B = s.lineupJSON(SideB, a, reveal, lists)
	out.CheckedIn.A, out.CheckedIn.B = s.CheckedIn[SideA], s.CheckedIn[SideB]

	out.Roll.Rounds = []RollJSON{}
	for _, rr := range s.Rolls {
		out.Roll.Rounds = append(out.Roll.Rounds, RollJSON{rr.A, rr.B})
	}
	if s.RollWinner != "" {
		out.Roll.Winner = ptr(s.RollWinner)
		out.TeamA = ptr(s.RollWinner)
	}
	if phase == DuelPhaseSeating {
		if table, side, blind := s.NextSeat(); table != 0 {
			out.NextSeat = &SeatTurnJSON{table, side, blind}
		}
	}

	results := a.participant() || r.Match.Published || lists
	for _, t := range s.Tables {
		if !results {
			break
		}
		if t.No <= DuelTables && t.player(SideA) == 0 && t.player(SideB) == 0 && t.Blind == "" {
			continue
		}
		out.Tables = append(out.Tables, s.tableJSON(t, a, now, lists))
	}
	if phase == DuelPhaseDecider && a.participant() {
		out.Captains = &map[string]bool{SideA: s.Captains[SideA] != 0, SideB: s.Captains[SideB] != 0}
	}
	if results {
		res := &DuelResultJSON{DuelResult: s.Result(), Revision: s.Revision, Final: phase == DuelPhasePublished,
			Disputed: s.Disputed}
		if s.PublishedRevision != 0 {
			res.Published = ptr(s.PublishedRevision)
		}
		if r.Correction != 0 {
			res.Correction = ptr(r.Correction)
		}
		if a.participant() && s.Disputed {
			res.Dispute = &DisputeJSON{At: s.Dispute.At.UTC().Format(time.RFC3339), Note: s.Dispute.Note}
			if s.Dispute.Team != "" {
				res.Dispute.Team = ptr(s.Dispute.Team)
			}
		}
		if a.participant() {
			if c := s.Confirmed[SideA]; c != 0 {
				res.Confirmed.A = ptr(c)
			}
			if c := s.Confirmed[SideB]; c != 0 {
				res.Confirmed.B = ptr(c)
			}
		}
		out.Result = res
	}
	if a.participant() {
		list := []EscalationJSON{}
		for _, e := range s.Escalations {
			ej := EscalationJSON{Seq: e.Seq, At: e.At.UTC().Format(time.RFC3339), Note: e.Note, Taken: e.Taken,
				Mine: e.Taken && e.By != 0 && e.By == a.Account, Closed: e.Closed}
			if e.Team != "" {
				ej.Team = ptr(e.Team)
			}
			if e.Table != 0 {
				ej.Table = ptr(e.Table)
			}
			list = append(list, ej)
		}
		out.Escalations = &list
	}
	for _, e := range s.events {
		if entry, ok := s.duelLogEntry(e, a, results); ok {
			out.Log = append(out.Log, entry)
		}
	}
	return out
}

// blockersFor hides from everyone else that a side's player lacks the age
// attestation: to them the lineup is missing.
func (s DuelState) blockersFor(a DuelActor) []string {
	out := s.Blockers()
	for i, b := range out {
		if side, ok := strings.CutPrefix(b, "attestation_"); ok && !a.own(side) {
			out[i] = "lineup_" + side
		}
	}
	return out
}

func (s DuelState) lineupJSON(side string, a DuelActor, reveal, lists bool) LineupJSON {
	l := s.Lineups[side]
	own := a.own(side)
	if !own && slices.ContainsFunc(l, func(e LineupSlot) bool { return s.lacksAttestation(e.Player) }) {
		return LineupJSON{}
	}
	out := LineupJSON{Submitted: len(l) == DuelLineupSize}
	if !own && !lists && !(reveal && a.participant()) {
		return out
	}
	players := []LineupPlayerJSON{}
	for _, e := range l {
		p := LineupPlayerJSON{Player: *s.player(e.Player), Ink: e.Inks, Inks: league.Inks(e.Inks)}
		if own {
			p.Deck = ptr(e.Deck)
			p.NotAttested = s.lacksAttestation(e.Player)
		}
		if own || lists {
			p.List = ptr(e.List)
		}
		players = append(players, p)
	}
	out.Players = &players
	return out
}

func (s DuelState) sideJSON(t DuelTable, side string, a DuelActor, lists bool) DuelSideJSON {
	var out DuelSideJSON
	if p := t.player(side); p != 0 {
		out.Player = s.player(p)
		if l, ok := s.slot(side, p); ok {
			out.Ink, out.Inks = ptr(l.Inks), league.Inks(l.Inks)
			if a.own(side) || lists {
				out.List = ptr(l.List)
			}
		}
	}
	return out
}

func (s DuelState) tableJSON(t DuelTable, a DuelActor, now time.Time, lists bool) DuelTableJSON {
	tj := DuelTableJSON{No: t.No, Round: t.Round(), Games: []DuelGameJSON{},
		A: s.sideJSON(t, SideA, a, lists), B: s.sideJSON(t, SideB, a, lists)}
	if t.Blind != "" {
		tj.Blind = ptr(t.Blind)
	}
	if t.StartedAt != nil {
		tj.Start = rfc(t.StartedAt)
		end := t.StartedAt.Add(DuelTableTime)
		tj.TimeAt = rfc(&end)
		tj.Overtime = !now.Before(end) && !t.Done()
	}
	tj.TimeCalled, tj.Done = t.TimeCalled, t.Done()
	if t.Conceded != "" {
		tj.Conceded = ptr(t.Conceded)
	}
	tj.Score.A, tj.Score.B = t.ScoredWins()
	for _, g := range t.Games {
		gj := DuelGameJSON{No: g.No, Winner: g.Winner}
		if g.OnPlay != "" {
			gj.OnPlay = ptr(g.OnPlay)
		}
		tj.Games = append(tj.Games, gj)
	}
	if o := t.Outcome(); o != "" {
		tj.Outcome = ptr(o)
	}
	if !tj.Done && t.Seated() {
		if on := t.OnPlay(len(t.Games) + 1); on != "" {
			tj.NextOnPlay = ptr(on)
		}
	}
	return tj
}

func (s DuelState) duelLogEntry(e Event, a DuelActor, results bool) (LogEntry, bool) {
	entry := LogEntry{Seq: e.Seq, Type: e.Type, At: e.At.UTC().Format(time.RFC3339), Data: map[string]any{}}
	if e.Team != nil {
		if side := s.room.sideOf(*e.Team); side != "" {
			entry.Team = ptr(side)
		}
	}
	full := payloadMap(e)
	keep := func(keys ...string) {
		for _, k := range keys {
			if val, ok := full[k]; ok {
				entry.Data[k] = val
			}
		}
	}
	switch e.Type {
	case EvOpen, EvReset:
	case EvDisputeClosed:
		if a.participant() {
			keep("note")
		}
	case EvNoShowVoid:
		keep("team")
		if a.participant() {
			keep("note")
		}
	case EvLineup:
		keep("team")
	case EvCheckIn, EvRoll, EvRollResult, EvNoShow:
		entry.Data = full
	case EvConfirm:
		if !a.participant() {
			return entry, false
		}
		entry.Data = full
	case EvSeat:
		// A seat, the captains' at the decider too, names a table's player:
		// shown to whoever sees the tables.
		if !results {
			return entry, false
		}
		entry.Data = full
	case EvCaptain:
		if !a.participant() {
			return entry, false
		}
		keep("team")
		if team, _ := full["team"].(string); a.own(team) {
			keep("player")
		}
	case EvTableStart, EvPlayChoice, EvGame, EvGameVoid, EvTime:
		if !results {
			return entry, false
		}
		entry.Data = full
	case EvConcede, EvConcedeVoid:
		if !results {
			return entry, false
		}
		keep("table", "team")
		if a.participant() {
			keep("note")
		}
	case EvEscalate, EvEscalationTaken, EvEscalationClosed, EvDispute:
		if !a.participant() {
			return entry, false
		}
		entry.Data = full
	case EvPublish:
		keep("revision", "result")
	case EvReopen:
		keep("revision")
	default:
		return entry, false
	}
	return entry, true
}
