package demo

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"inkwell/internal/decks"
	"inkwell/internal/draft"
	"inkwell/internal/store"
)

type match struct {
	id       int64
	matchday int
	a, b     *team
}

func (m match) side(t *team) string {
	if m.a == t {
		return draft.SideA
	}
	return draft.SideB
}

func (m match) other(t *team) *team {
	if m.a == t {
		return m.b
	}
	return m.a
}

type deck struct{ inks, list string }

var errNoDecks = errors.New("no legal decks for the match")

// pool are decks that are legal for the match: the fixture league's that
// still are, then ones made from the legal cards.
func (w *world) pool(matchID int64) ([]deck, error) {
	md, err := w.st.MatchDecks(w.ctx, matchID)
	if err != nil {
		return nil, err
	}
	if md.SetNo == nil {
		return nil, fmt.Errorf("match %d: %w: no card set is out at its cutoff", matchID, errNoDecks)
	}
	if p, ok := w.decks[*md.SetNo]; ok {
		return p, nil
	}
	var lists []string
	if err := w.query(func(r *sql.Rows) error {
		var l string
		err := r.Scan(&l)
		lists = append(lists, l)
		return err
	}, "SELECT DISTINCT list FROM deck_submissions ORDER BY list"); err != nil {
		return nil, err
	}
	made, err := w.madeLists(md.Format)
	if err != nil {
		return nil, err
	}
	var out []deck
	for _, l := range append(lists, made...) {
		c, err := w.check(l, md.Format)
		if err != nil {
			return nil, err
		}
		if c.Valid && len(out) < 24 {
			out = append(out, deck{c.Ink, l})
		}
	}
	if len(out) < draft.DuelLineupSize {
		return nil, fmt.Errorf("match %d: %w: %d found", matchID, errNoDecks, len(out))
	}
	w.decks[*md.SetNo] = out
	return out, nil
}

func (w *world) check(list string, f decks.Format) (decks.Check, error) {
	l := decks.Parse(list)
	keys := make([]string, len(l.Lines))
	for i, line := range l.Lines {
		keys[i] = line.Key
	}
	known, err := w.st.CardsByKey(w.ctx, keys)
	if err != nil {
		return decks.Check{}, err
	}
	printings, err := w.st.Printings(w.ctx, keys)
	if err != nil {
		return decks.Check{}, err
	}
	return decks.Validate(l, known, printings, f), nil
}

// madeLists are lists of 15 cards, four of each, for every pair of inks with enough legal cards.
func (w *world) madeLists(f decks.Format) ([]string, error) {
	byInk := map[string][]string{}
	seen := map[string]bool{}
	if err := w.query(func(r *sql.Rows) error {
		var ink, name, key string
		if err := r.Scan(&ink, &name, &key); err != nil {
			return err
		}
		if !seen[key] {
			seen[key] = true
			byInk[ink] = append(byInk[ink], name)
		}
		return nil
	}, `SELECT ink, name || coalesce(' - ' || version, ''), match_key FROM cards
		WHERE core_legality = 'legal' AND ink IN ('amber', 'amethyst', 'emerald', 'ruby', 'sapphire', 'steel')
		ORDER BY set_code, length(collector_number), collector_number`); err != nil {
		return nil, err
	}
	for ink, names := range byInk {
		var legal []string
		for _, n := range names {
			c, err := w.check("4 "+n, f)
			if err != nil {
				return nil, err
			}
			if len(c.Cards) == 1 && c.Cards[0].Legal {
				legal = append(legal, n)
			}
			// Enough for a few different decks of this ink.
			if len(legal) == 30 {
				break
			}
		}
		byInk[ink] = legal
	}
	inks := []string{"amber", "amethyst", "emerald", "ruby", "sapphire", "steel"}
	var out []string
	for i, a := range inks {
		for _, b := range inks[i+1:] {
			names := slices.Concat(byInk[a], byInk[b])
			if len(names) < 15 {
				continue
			}
			w.rng.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
			var l strings.Builder
			for _, n := range names[:15] {
				fmt.Fprintf(&l, "4 %s\n", n)
			}
			out = append(out, strings.TrimSpace(l.String()))
		}
	}
	return out, nil
}

func (w *world) submitDecks(m match, t *team, when time.Time) error {
	pool, err := w.pool(m.id)
	if err != nil {
		return err
	}
	first := w.rng.IntN(len(pool))
	for i := range draft.DuelLineupSize {
		d := pool[(first+i)%len(pool)]
		if _, err := w.st.SaveDeck(w.ctx, store.DeckWrite{MatchID: m.id, TeamID: t.id, Slot: i + 1, PlayerID: t.players[i],
			Inks: d.inks, List: d.list, At: when}, &t.manager); err != nil {
			return fmt.Errorf("deck %d of %s in match %d: %w", i+1, t.slug, m.id, err)
		}
	}
	return nil
}

func (w *world) lineup(m match, t *team) (draft.DuelCommand, error) {
	cmd := draft.DuelCommand{Type: draft.ActLineup}
	return cmd, w.query(func(r *sql.Rows) error {
		var e draft.LineupEntry
		err := r.Scan(&e.Player, &e.Deck)
		cmd.Lineup = append(cmd.Lineup, e)
		return err
	}, "SELECT player_id, id FROM deck_submissions WHERE match_id = ? AND team_id = ? ORDER BY slot", m.id, t.id)
}

func (w *world) schedule(m match, start time.Time) error {
	return w.exec("UPDATE matches SET scheduled_at = ? WHERE id = ?", stamp(start), m.id)
}

func who(account int64) store.DuelWho { return store.DuelWho{Account: &account} }

func (w *world) adminWho() store.DuelWho { return store.DuelWho{Account: &w.admin, Admin: true} }

// How far a duel has got.
type stage int

const (
	// Both lineups in and the room open: check-in is next.
	stageOpen stage = iota
	// Tables 1 and 2 done, 3 and 4 being played.
	stageRound2
	// All played, team B has confirmed.
	stageConfirm
	// All played, team B disputes the result.
	stageDisputed
	stagePublished
)

const (
	roundTwo  = 75 * time.Minute
	duelEnd   = 160 * time.Minute
	firstGame = 20 * time.Minute
)

// tables draws the four Bo3s: the winner of each game, and "t" for a time
// draw after one game each.
func (w *world) tables(m match) [4]string {
	p := min(max(0.5+0.05*float64(m.a.strength-m.b.strength), 0.15), 0.85)
	game := func() string {
		if w.rng.Float64() < p {
			return draft.SideA
		}
		return draft.SideB
	}
	var out [4]string
	for i := range out {
		g := game() + game()
		if g[0] != g[1] {
			if w.rng.IntN(5) == 0 {
				g += "t"
			} else {
				g += game()
			}
		}
		out[i] = g
	}
	return out
}

// duel plays the match, starting at start, as far as to, both managers acting.
func (w *world) duel(m match, start time.Time, tables [4]string, to stage) error {
	prepared := start.Add(-26 * time.Hour)
	if prepared.After(w.now) {
		prepared = w.now.Add(-20 * time.Hour)
	}
	if err := w.schedule(m, start); err != nil {
		return err
	}
	lineups := map[*team]draft.DuelCommand{}
	for _, t := range []*team{m.a, m.b} {
		if err := w.submitDecks(m, t, prepared); err != nil {
			return err
		}
		var err error
		if lineups[t], err = w.lineup(m, t); err != nil {
			return err
		}
	}
	err := w.st.PlayDuel(w.ctx, m.id, func(do store.DuelDo) error { return w.play(m, do, lineups, start, prepared, tables, to) })
	if err != nil {
		return fmt.Errorf("match %d (%s – %s): %w", m.id, m.a.slug, m.b.slug, err)
	}
	return nil
}

func (w *world) play(m match, do store.DuelDo, lineups map[*team]draft.DuelCommand, start, prepared time.Time, tables [4]string, to stage) error {
	teams := map[string]*team{draft.SideA: m.a, draft.SideB: m.b}
	var st draft.DuelState
	act := func(side string, when time.Time, cmd draft.DuelCommand) (err error) {
		if st, err = do(cmd, who(teams[side].manager), when); err != nil {
			err = fmt.Errorf("%s by %s: %w", cmd.Type, side, err)
		}
		return err
	}
	for side, t := range teams {
		if err := act(side, prepared, lineups[t]); err != nil {
			return err
		}
	}
	if to == stageOpen {
		_, err := do(draft.DuelCommand{Type: draft.ActOpen}, w.adminWho(), w.now)
		return err
	}
	before := start.Add(-draft.DuelRollBefore)
	for _, side := range []string{draft.SideA, draft.SideB} {
		if err := act(side, before, draft.DuelCommand{Type: draft.ActCheckIn}); err != nil {
			return err
		}
	}
	roll := map[string]int{draft.SideA: 14, draft.SideB: 5}
	if w.rng.IntN(2) == 0 {
		roll = map[string]int{draft.SideA: 3, draft.SideB: 17}
	}
	for _, side := range []string{draft.SideA, draft.SideB} {
		if err := act(side, before, draft.DuelCommand{Type: draft.ActRoll, Value: roll[side]}); err != nil {
			return err
		}
	}
	for {
		table, side, _ := st.NextSeat()
		if table == 0 {
			break
		}
		var player int64
		for _, e := range lineups[teams[side]].Lineup {
			if !slices.ContainsFunc(st.Tables, func(t draft.DuelTable) bool { return t.PlayerA == e.Player || t.PlayerB == e.Player }) {
				player = e.Player
				break
			}
		}
		if err := act(side, before, draft.DuelCommand{Type: draft.ActSeat, Player: player}); err != nil {
			return err
		}
	}
	table := func(no int, begin time.Time, games string) error {
		if err := act(draft.SideA, begin, draft.DuelCommand{Type: draft.ActStart, Table: no}); err != nil {
			return err
		}
		for g, winner := range strings.Split(games, "") {
			when := begin.Add(firstGame + time.Duration(g)*17*time.Minute)
			if winner == "t" {
				over := begin.Add(draft.DuelTableTime + time.Minute)
				for turn := 1; turn <= draft.DuelExtraTurns; turn++ {
					if err := act(draft.SideA, over, draft.DuelCommand{Type: draft.ActExtraTurn, Table: no, Value: turn}); err != nil {
						return err
					}
				}
				return act(draft.SideA, over.Add(5*time.Minute), draft.DuelCommand{Type: draft.ActTime, Table: no})
			}
			if g > 0 {
				loser := st.Tables[no-1].Chooser(g + 1)
				if err := act(loser, when.Add(-15*time.Minute), draft.DuelCommand{Type: draft.ActChoose, Table: no, Game: g + 1, OnPlay: loser}); err != nil {
					return err
				}
			}
			if err := act(draft.SideA, when, draft.DuelCommand{Type: draft.ActGame, Table: no, Game: g + 1, Winner: winner}); err != nil {
				return err
			}
		}
		return nil
	}
	for i, games := range tables {
		begin := start
		if i >= 2 {
			begin = start.Add(roundTwo)
			if to == stageRound2 {
				games = games[:1]
			}
		}
		if err := table(i+1, begin, games); err != nil {
			return err
		}
	}
	end := start.Add(duelEnd)
	switch to {
	case stageRound2:
		return nil
	case stageDisputed:
		return act(draft.SideB, end, draft.DuelCommand{Type: draft.ActDispute, Note: "Tisch 4 war beim Aufruf der Zeit schon entschieden, bitte prüfen."})
	}
	confirm := draft.DuelCommand{Type: draft.ActConfirm, Revision: st.Revision}
	if err := act(draft.SideB, end, confirm); err != nil || to == stageConfirm {
		return err
	}
	return act(draft.SideA, end.Add(5*time.Minute), confirm)
}

func noShowB() draft.DuelCommand {
	return draft.DuelCommand{Type: draft.ActNoShow, Team: draft.SideB}
}

func escalate(table int, note string) draft.DuelCommand {
	return draft.DuelCommand{Type: draft.ActEscalate, Table: table, Note: note}
}
