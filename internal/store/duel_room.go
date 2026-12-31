package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"inkwell/internal/decks"
	"inkwell/internal/draft"
	"inkwell/internal/roster"
)

// The 2027 duel room (season-4.md §3): the same room_events as the legacy
// room, replayed by draft.ReplayDuel for matches pinned to dach2027. Its
// result is written to dach_results in the transaction that appends the
// room's publish event, so a room is never published without its result or
// the other way round.

var (
	ErrNotDuel = errors.New("match is not a dach2027 duel")
	// The dach2027 roster tables (migration 029) are missing: nobody's
	// eligibility or deputy rights can be known.
	ErrDuelRosterUnavailable = errors.New("dach2027 rosters are not set up")
	// A published result has to be reopened (ReopenDachResult) before the
	// room is reset.
	ErrDuelPublished = errors.New("the duel's result is published")
)

// DuelRefusal is a command the room's rules refuse (draft.ValidateDuel);
// nothing was written.
type DuelRefusal struct{ Err error }

func (e *DuelRefusal) Error() string { return e.Err.Error() }
func (e *DuelRefusal) Unwrap() error { return e.Err }

// DuelWho is the account acting or viewing; nil Account for logged out.
type DuelWho struct {
	Account *int64
	Admin   bool
	// Holds the judge role; the room makes them its judge only for the
	// match they are assigned to.
	Judge bool
}

// DuelDone is what a command did beyond appending its events.
type DuelDone struct {
	Room draft.DuelRoom
	// Set when the command published a result.
	Published *DachPublished
}

func (s *Store) DuelRoom(ctx context.Context, matchID int64, now time.Time) (draft.DuelRoom, error) {
	return duelRoom(ctx, s.db, matchID, now, nil)
}

type deckLegality func(ctx context.Context, q querier, matchID int64, lists []string) ([]bool, error)

// legality checks lists against the match's deck rules, its matchday's
// pinned set included.
func (s *Store) legality(ctx context.Context, q querier, matchID int64, lists []string) ([]bool, error) {
	md, err := matchDecks(ctx, q, matchID)
	if err != nil {
		return nil, err
	}
	f := md.Format
	parsed := make([]decks.List, len(lists))
	var keys []string
	for i, l := range lists {
		parsed[i] = decks.Parse(l)
		for _, line := range parsed[i].Lines {
			keys = append(keys, line.Key)
		}
	}
	// Card data is reference data, not the match's: reading it outside the
	// room's transaction can't make the room inconsistent.
	cards, err := s.CardsByKey(ctx, keys)
	if err != nil {
		return nil, err
	}
	printings, err := s.Printings(ctx, keys)
	if err != nil {
		return nil, err
	}
	out := make([]bool, len(lists))
	for i, l := range parsed {
		out[i] = decks.Validate(l, cards, printings, f).Valid
	}
	return out, nil
}

func dachRosterReady(ctx context.Context, q querier) error {
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table'
		AND name IN ('roster_memberships', 'player_attestations', 'team_deputies')`).Scan(&n)
	if err != nil {
		return err
	}
	if n != 3 {
		return ErrDuelRosterUnavailable
	}
	return nil
}

// duelRoom loads a duel at now: its roster with each player's eligibility
// then, its registered decks and its events. Decks are legal only when
// legal is given; nothing but a lineup reads it.
func duelRoom(ctx context.Context, q querier, id int64, now time.Time, legal deckLegality) (draft.DuelRoom, error) {
	var r draft.DuelRoom
	if err := roomMatch(ctx, q, id, &r.Match, &r.TeamA, &r.TeamB); err != nil {
		return r, err
	}
	if r.Match.Format != draft.FormatDACH2027 {
		return r, ErrNotDuel
	}
	if err := dachRosterReady(ctx, q); err != nil {
		return r, err
	}
	ms, err := duelRoster(ctx, q, r.Match, now)
	if err != nil {
		return r, err
	}
	r.Roster = members(ms)
	if r.Decks, err = duelDecks(ctx, q, r.Match, legal); err != nil {
		return r, err
	}
	if r.Events, err = roomEvents(ctx, q, id); err != nil {
		return r, err
	}
	err = q.QueryRowContext(ctx, `SELECT revision FROM dach_results WHERE match_id = ? AND superseded_at IS NULL AND source = ?`,
		id, DachFromAdmin).Scan(&r.Correction)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return r, err
	}
	return r, nil
}

type duelMember struct {
	draft.Member
	// On the team's roster at now, eligible or not.
	Active bool
}

func members(ms []duelMember) []draft.Member {
	out := make([]draft.Member, len(ms))
	for i, m := range ms {
		out[i] = m.Member
	}
	return out
}

// duelRoster lists every player who was on either team's roster this
// season, so former lineups keep their names; Eligible says who may be
// named for the match at now.
func duelRoster(ctx context.Context, q querier, m draft.Match, now time.Time) ([]duelMember, error) {
	slots := map[int64]int{}
	for _, team := range []int64{m.TeamA, m.TeamB} {
		_, slot, err := fixtureSlot(ctx, q, m.ID, team)
		switch {
		case errors.Is(err, roster.ErrPolicyUndefined):
			// A stage the concept gives no roster slot: nobody is eligible
			// until the league decides.
			slot = -1
		case err != nil:
			return nil, err
		}
		slots[team] = slot
	}
	rows, err := q.QueryContext(ctx, `
		SELECT rm.team_id, rm.player_id, p.slug, p.name, rm.joined_at, rm.left_at, rm.effective_matchday, p.erased_at IS NOT NULL,
		       EXISTS (SELECT 1 FROM player_attestations a WHERE a.player_id = rm.player_id AND a.kind = 'min_age_13')
		FROM roster_memberships rm JOIN players p ON p.id = rm.player_id
		WHERE rm.season_id = ?1 AND rm.team_id IN (?2, ?3)
		ORDER BY rm.joined_at, rm.id`, m.SeasonID, m.TeamA, m.TeamB)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byPlayer := map[int64]int{}
	var out []duelMember
	for rows.Next() {
		var mem duelMember
		var joined string
		var left sql.NullString
		var effective sql.NullInt64
		var erased, attested bool
		if err := rows.Scan(&mem.TeamID, &mem.PlayerID, &mem.Slug, &mem.Name, &joined, &left, &effective, &erased, &attested); err != nil {
			return nil, err
		}
		st := roster.Stint{TeamID: mem.TeamID}
		if st.JoinedAt, err = time.Parse(time.RFC3339, joined); err != nil {
			return nil, err
		}
		if left.Valid {
			t, err := time.Parse(time.RFC3339, left.String)
			if err != nil {
				return nil, err
			}
			st.LeftAt = &t
		}
		if effective.Valid {
			n := int(effective.Int64)
			st.Effective = &n
		}
		slot := slots[mem.TeamID]
		mem.Active = !erased && st.ActiveAt(now)
		mem.NotAttested = !attested
		mem.Eligible = !erased && attested && slot >= 0 && st.Eligible(mem.TeamID, slot, now) == nil
		// A player who moved teams this season appears once: on the team
		// they are on at now, else on the last one they joined.
		if i, ok := byPlayer[mem.PlayerID]; ok {
			if !out[i].Active || mem.Active {
				out[i] = mem
			}
			continue
		}
		byPlayer[mem.PlayerID] = len(out)
		out = append(out, mem)
	}
	return out, rows.Err()
}

func duelDecks(ctx context.Context, q querier, m draft.Match, legal deckLegality) ([]draft.DuelDeck, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, team_id, player_id, inks, list FROM deck_submissions
		WHERE match_id = ? AND submitted_at IS NOT NULL ORDER BY team_id, slot, id`, m.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []draft.DuelDeck
	for rows.Next() {
		var d draft.DuelDeck
		if err := rows.Scan(&d.ID, &d.TeamID, &d.PlayerID, &d.Inks, &d.List); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if legal == nil || len(out) == 0 {
		return out, nil
	}
	lists := make([]string, len(out))
	for i, d := range out {
		lists[i] = d.List
	}
	ok, err := legal(ctx, q, m.ID, lists)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Legal = ok[i]
	}
	return out, nil
}

// duelActor is who's in the room: an admin, the match's judge, a team member
// with the rights the manager role or a deputy grant gives at now, any
// neutral judge once a team called for one, or a spectator.
func duelActor(ctx context.Context, q querier, r draft.DuelRoom, who DuelWho, now time.Time) (draft.DuelActor, error) {
	m := r.Match
	a := draft.DuelActor{Role: draft.RoleSpectator}
	if who.Account == nil {
		return a, nil
	}
	a.Account = *who.Account
	switch {
	case who.Admin:
		a.Role = draft.RoleAdmin
		return a, nil
	case who.Judge && m.JudgeID != nil && *m.JudgeID == a.Account:
		a.Role = draft.RoleJudge
		return a, nil
	}
	for _, side := range []struct {
		team int64
		name string
	}{{m.TeamA, draft.SideA}, {m.TeamB, draft.SideB}} {
		ra, err := dachActor(ctx, q, a.Account, m.SeasonID, side.team, now)
		if err != nil {
			return a, err
		}
		// An admin account is handled above; dachActor's Admin would only
		// grant rights here to one whose role the caller didn't pass.
		ra.Admin = false
		var rights draft.Right
		if ra.Can(roster.PermLineup) {
			rights |= draft.RightManage
		}
		if ra.Can(roster.PermResult) {
			rights |= draft.RightReport | draft.RightConfirm
		}
		if rights != 0 {
			a.Role, a.Side, a.Rights = draft.RoleTeam, side.name, rights
			return a, nil
		}
	}
	if who.Judge && r.JudgeCalled() {
		own, err := inDuelTeam(ctx, q, a.Account, m.ID)
		if err != nil {
			return a, err
		}
		if !own {
			a.Role = draft.RoleJudge
		}
	}
	return a, nil
}

// DuelActor is who the account is in the duel at now, as far as the events in r go.
func (s *Store) DuelActor(ctx context.Context, r draft.DuelRoom, who DuelWho, now time.Time) (draft.DuelActor, error) {
	return duelActor(ctx, s.db, r, who, now)
}

// DuelCommand runs cmd in the duel at now, acting as who, and in the same
// transaction appends its events and, when they publish, the result.
func (s *Store) DuelCommand(ctx context.Context, matchID int64, cmd draft.DuelCommand, who DuelWho, now time.Time) (DuelDone, error) {
	var out DuelDone
	err := s.Write(ctx, func(tx *sql.Tx) (err error) {
		if out, _, err = s.duelCommand(ctx, tx, matchID, cmd, who, now); err != nil {
			return err
		}
		out.Room, err = duelRoom(ctx, tx, matchID, now, nil)
		return err
	})
	return out, err
}

// PlayDuel runs many commands in the duel in one transaction: each do acts at
// its own time and returns the room's state after it.
func (s *Store) PlayDuel(ctx context.Context, matchID int64, play func(do DuelDo) error) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return play(func(cmd draft.DuelCommand, who DuelWho, now time.Time) (draft.DuelState, error) {
			_, next, err := s.duelCommand(ctx, tx, matchID, cmd, who, now)
			return next, err
		})
	})
}

type DuelDo func(cmd draft.DuelCommand, who DuelWho, now time.Time) (draft.DuelState, error)

// duelCommand returns the state after cmd too; out.Room is left to the caller.
func (s *Store) duelCommand(ctx context.Context, tx *sql.Tx, matchID int64, cmd draft.DuelCommand, who DuelWho, now time.Time) (out DuelDone, next draft.DuelState, err error) {
	var legal deckLegality
	if cmd.Type == draft.ActLineup {
		legal = s.legality
	}
	r, err := duelRoom(ctx, tx, matchID, now, legal)
	if err != nil {
		return out, next, err
	}
	actor, err := duelActor(ctx, tx, r, who, now)
	if err != nil {
		return out, next, err
	}
	if cmd.Type == draft.ActReset {
		return out, next, duelReset(ctx, tx, r, actor, now)
	}
	st, err := draft.ReplayDuel(r, now)
	if err != nil {
		return out, next, err
	}
	reason, err := DuelAdminConfirmReason(actor, cmd)
	if err != nil {
		return out, next, &DuelRefusal{err}
	}
	evs, err := draft.ValidateDuel(st, cmd, actor, now)
	if err != nil {
		return out, next, &DuelRefusal{err}
	}
	if err := appendDuelEvents(ctx, tx, r, st, evs); err != nil {
		return out, next, err
	}
	if err := recordDuelAdminConfirmations(ctx, tx, r, actor, reason, evs, now); err != nil {
		return out, next, err
	}
	r.Events = append(r.Events, evs...)
	next, err = draft.ReplayDuel(r, now)
	if err != nil {
		return out, next, err
	}
	if err := withdrawChangedRoomResult(ctx, tx, r.Match.ID, st, next, evs, actor); err != nil {
		return out, next, err
	}
	if err := markDuelReview(ctx, tx, matchID, next); err != nil {
		return out, next, err
	}
	for _, e := range evs {
		switch e.Type {
		case draft.EvSeat:
			if _, err := tx.ExecContext(ctx, "UPDATE matches SET published = 1 WHERE id = ?", matchID); err != nil {
				return out, next, err
			}
		case draft.EvTableStart:
			if _, err := tx.ExecContext(ctx, "UPDATE matches SET is_live = 1 WHERE id = ? AND NOT has_result", matchID); err != nil {
				return out, next, err
			}
		case draft.EvPublish:
			p, err := duelPublication(r, next, e, actor)
			if err != nil {
				return out, next, err
			}
			res, err := publishDachResult(ctx, tx, p)
			if err != nil {
				return out, next, fmt.Errorf("publish room revision %d: %w", p.SourceRevision, err)
			}
			out.Published = &res
		}
	}
	if err := auditDuel(ctx, tx, &actor.Account, matchID, evs[0]); err != nil {
		return out, next, err
	}
	return out, next, nil
}

func markDuelReview(ctx context.Context, tx *sql.Tx, matchID int64, st draft.DuelState) error {
	_, err := tx.ExecContext(ctx, "UPDATE matches SET in_review = ?2 WHERE id = ?1 AND in_review <> ?2", matchID, st.Phase == draft.DuelPhaseReview)
	return err
}

// appendDuelEvents writes evs, which ValidateDuel numbered after st.Seq;
// the IMMEDIATE transaction makes st.Seq the room's last seq still.
func appendDuelEvents(ctx context.Context, tx *sql.Tx, r draft.DuelRoom, st draft.DuelState, evs []draft.Event) error {
	var last int64
	if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(seq), 0) FROM room_events WHERE match_id = ?", r.Match.ID).Scan(&last); err != nil {
		return err
	}
	if last != st.Seq || len(evs) == 0 || evs[0].Seq != last+1 {
		return fmt.Errorf("duel %d: events numbered from %d after seq %d", r.Match.ID, firstSeq(evs), last)
	}
	return appendRoomEvents(ctx, tx, r.Match.ID, evs...)
}

func firstSeq(evs []draft.Event) int64 {
	if len(evs) == 0 {
		return 0
	}
	return evs[0].Seq
}

// duelReset starts the room over for an admin (a reset event: the replay
// skips what came before). A published result is reopened first, so the
// result and the room can't disagree.
func duelReset(ctx context.Context, tx *sql.Tx, r draft.DuelRoom, actor draft.DuelActor, now time.Time) error {
	if actor.Role != draft.RoleAdmin {
		return &DuelRefusal{draft.ErrForbidden}
	}
	var current bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM dach_results WHERE match_id = ? AND superseded_at IS NULL)",
		r.Match.ID).Scan(&current); err != nil {
		return err
	}
	if current {
		return ErrDuelPublished
	}
	e := resetEvent(&actor.Account, now)
	if err := appendRoomEvents(ctx, tx, r.Match.ID, e); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE matches SET is_live = 0, in_review = 0, published = 0 WHERE id = ?", r.Match.ID); err != nil {
		return err
	}
	return auditDuel(ctx, tx, &actor.Account, r.Match.ID, e)
}

// withdrawChangedRoomResult withdraws the result of st's published room
// revision once evs move the room past it (a voided no-show, an admin's game
// correction after publication): the standings, ratings and the match's
// score stop counting it until both teams confirm the new revision. An admin
// correction published over the room revision stays current. The reason
// names the event, not its note: the note is for the room's participants and
// stays in that event's own audit entry.
func withdrawChangedRoomResult(ctx context.Context, tx *sql.Tx, matchID int64, st, next draft.DuelState, evs []draft.Event, actor draft.DuelActor) error {
	if st.PublishedRevision == 0 || st.PublishedRevision != st.Revision || next.Revision == st.Revision {
		return nil
	}
	var id int64
	var revision int
	err := tx.QueryRowContext(ctx, `SELECT id, revision FROM dach_results
		WHERE match_id = ? AND source = ? AND source_revision = ? AND superseded_at IS NULL`,
		matchID, DachFromRoom, st.PublishedRevision).Scan(&id, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var by *int64
	if actor.Account != 0 {
		by = duelPtr(actor.Account)
	}
	reason := fmt.Sprintf("room revision %d changed by %s (event %d)", st.PublishedRevision, evs[0].Type, evs[0].Seq)
	return withdrawDachResult(ctx, tx, matchID, id, by, reason, "match.dach_withdrawn", map[string]any{
		"revision": revision, "sourceRevision": st.PublishedRevision, "roomRevision": next.Revision,
		"event": evs[0].Type, "eventSeq": evs[0].Seq})
}

// duelPublication is the result st publishes with e: the tables as played,
// each player's deck from their lineup, and who confirmed the revision.
func duelPublication(r draft.DuelRoom, st draft.DuelState, e draft.Event, actor draft.DuelActor) (DachPublication, error) {
	var pub struct {
		Revision int64 `json:"revision"`
	}
	if err := json.Unmarshal(e.Payload, &pub); err != nil {
		return DachPublication{}, err
	}
	p := DachPublication{MatchID: r.Match.ID, Source: DachFromRoom, SourceRevision: pub.Revision, NoShow: st.NoShow}
	if actor.Account != 0 {
		p.By = duelPtr(actor.Account)
	}
	confirmedBy := map[string]*int64{}
	for _, ev := range st.Events() {
		if ev.Type != draft.EvConfirm {
			continue
		}
		var c struct {
			Team     string `json:"team"`
			Revision int64  `json:"revision"`
		}
		if err := json.Unmarshal(ev.Payload, &c); err != nil {
			return p, err
		}
		if c.Revision == pub.Revision {
			confirmedBy[c.Team] = ev.Account
		}
	}
	p.ConfirmedA, p.ConfirmedB = confirmedBy[draft.SideA], confirmedBy[draft.SideB]
	if st.NoShow != "" {
		return p, nil
	}
	deckOf := func(side string, player int64) *int64 {
		i := slices.IndexFunc(st.Lineups[side], func(l draft.LineupSlot) bool { return l.Player == player })
		if i < 0 {
			return nil
		}
		return duelPtr(st.Lineups[side][i].Deck)
	}
	for _, t := range st.Tables {
		if !t.Done() {
			continue
		}
		dt := DachTable{No: t.No, PlayerA: duelPtr(t.PlayerA), PlayerB: duelPtr(t.PlayerB), Outcome: t.Outcome(),
			Forfeit: t.Conceded}
		if t.No <= draft.DuelTables {
			dt.DeckA, dt.DeckB = deckOf(draft.SideA, t.PlayerA), deckOf(draft.SideB, t.PlayerB)
		}
		for _, g := range t.Games {
			dt.Games = append(dt.Games, DachGame{No: g.No, Winner: g.Winner, OnPlay: g.OnPlay})
		}
		p.Tables = append(p.Tables, dt)
	}
	return p, nil
}

func duelPtr[T any](v T) *T { return &v }

// auditDuel logs a command's first event. A lineup's deck lists stay out of
// the log: it names players and decks only.
func auditDuel(ctx context.Context, tx *sql.Tx, by *int64, matchID int64, e draft.Event) error {
	target, err := matchTarget(ctx, tx, matchID)
	if err != nil {
		return err
	}
	detail := map[string]any{}
	if err := json.Unmarshal(e.Payload, &detail); err != nil {
		return err
	}
	if e.Type == draft.EvLineup {
		if entries, ok := detail["entries"].([]any); ok {
			for _, en := range entries {
				if m, ok := en.(map[string]any); ok {
					delete(m, "list")
					delete(m, "inks")
				}
			}
		}
	}
	return audit(ctx, tx, by, "duel."+e.Type, target, detail)
}

// DuelOption is a roster player the actor may name, with the decks they
// registered for the match.
type DuelOption struct {
	ID         int64
	Slug, Name string
	Eligible   bool
	Decks      []DuelOptionDeck
}

type DuelOptionDeck struct {
	ID    int64
	Inks  string
	Legal bool
}

// DuelOptions lists the side's players on its roster at now, with their
// decks for the match and whether each is legal.
func (s *Store) DuelOptions(ctx context.Context, matchID int64, side string, now time.Time) ([]DuelOption, error) {
	out, err := s.DuelSidesOptions(ctx, matchID, []string{side}, now)
	return out[side], err
}

// DuelSidesOptions is DuelOptions for several sides, checking deck legality once.
func (s *Store) DuelSidesOptions(ctx context.Context, matchID int64, sides []string, now time.Time) (map[string][]DuelOption, error) {
	r, err := duelRoom(ctx, s.db, matchID, now, s.legality)
	if err != nil {
		return nil, err
	}
	ms, err := duelRoster(ctx, s.db, r.Match, now)
	if err != nil {
		return nil, err
	}
	out := map[string][]DuelOption{}
	for _, side := range sides {
		team := r.Match.TeamA
		if side == draft.SideB {
			team = r.Match.TeamB
		}
		opts := []DuelOption{}
		for _, m := range ms {
			if m.TeamID != team || !m.Active {
				continue
			}
			o := DuelOption{ID: m.PlayerID, Slug: m.Slug, Name: m.Name, Eligible: m.Eligible, Decks: []DuelOptionDeck{}}
			for _, d := range r.Decks {
				if d.TeamID == team && d.PlayerID == m.PlayerID {
					o.Decks = append(o.Decks, DuelOptionDeck{d.ID, d.Inks, d.Legal})
				}
			}
			opts = append(opts, o)
		}
		out[side] = opts
	}
	return out, nil
}
