package elo

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
)

// Method is what one rated result is: a single game (Regelwerk S2/S3, as the
// original site rates) or a whole individual Bo3 (provisional, see docs/season-4.md).
type Method int

const (
	PerGame Method = iota
	PerBo3
)

var ErrUnknownFormat = errors.New("unknown competition format")

// MethodFor maps a competition format, spelt as seasons.competition_format and
// league.CompetitionFormat spell it, to its rating method.
func MethodFor(format string) (Method, error) {
	switch format {
	case "", "legacy":
		return PerGame, nil
	case "dach2027":
		return PerBo3, nil
	}
	return 0, fmt.Errorf("%w: %q", ErrUnknownFormat, format)
}

type Kind string

const (
	KindTable Kind = "table"
	// The captains' Bo1 of a level knockout duel: recorded, never rated.
	KindCaptainDecider Kind = "captain_decider"
)

type Status string

const (
	StatusPending   Status = "pending"
	StatusCompleted Status = "completed"
	StatusForfeit   Status = "forfeit"
	// An explicit concession: rated exactly as a forfeit, i.e. never. The store
	// records concessions as forfeit, so either spelling may come in.
	StatusConceded Status = "conceded"
)

type Outcome string

const (
	OutcomeNone Outcome = ""
	OutcomeA    Outcome = "a"
	OutcomeB    Outcome = "b"
	// A Bo3 level when time ran out. A draw at 1–0 comes from before a lead on
	// time won the table and is still accepted.
	OutcomeDraw Outcome = "draw"
)

// Bo3 is one revision of one individual match of a duel. Duel, Table and Kind
// identify it; of several rows with the same identity only the highest Revision
// counts, so corrections and repeated submissions can be passed in as stored.
type Bo3 struct {
	Duel     int64
	Table    int
	Kind     Kind
	Revision int
	// When the duel was scheduled to start. Replay order is Scheduled, Duel,
	// Table: never the finishing time, so concurrent tables and corrections keep
	// their place.
	Scheduled        time.Time
	Status           Status
	PlayerA, PlayerB int64
	GamesA, GamesB   int
	Winner           Outcome
}

var (
	ErrInvalidBo3 = errors.New("invalid Bo3")
	// Two rows claim the newest revision of one Bo3 with different contents.
	ErrConflictingRevision = errors.New("conflicting result revision")
	// Deprecated: season-4.md now excludes every forfeit and concession, so no
	// rating policy is undefined and nothing returns this any more.
	ErrPolicyUndefined = errors.New("rating policy undefined")
)

// Deprecated: kept for callers of PolicyIssue; nothing is held any more.
type IssueReason string

// Deprecated: forfeits after play are excluded, never held.
const ReasonForfeitAfterPlay IssueReason = "forfeit_after_play"

// Deprecated: PlanBo3 and RateBo3 no longer hold tables, so Held is always
// empty. The type stays so callers keep compiling.
type PolicyIssue struct {
	Duel             int64
	Table            int
	Kind             Kind
	Revision         int
	PlayerA, PlayerB int64
	GamesA, GamesB   int
	Reason           IssueReason
	Err              error
}

const gamesToWin = 2

type bo3Key struct {
	duel  int64
	table int
	kind  Kind
}

func (b Bo3) key() bo3Key { return bo3Key{b.Duel, b.Table, b.Kind} }

func compareKeys(x, y bo3Key) int {
	return cmp.Or(cmp.Compare(x.duel, y.duel), cmp.Compare(x.table, y.table), cmp.Compare(x.kind, y.kind))
}

// validateIdentity checks what grouping rows into revisions relies on, so it
// applies to every row, superseded or not.
func (b Bo3) validateIdentity() error {
	if b.Revision < 0 {
		return fmt.Errorf("%w: duel %d table %d revision %d", ErrInvalidBo3, b.Duel, b.Table, b.Revision)
	}
	switch b.Kind {
	case KindTable, KindCaptainDecider:
		return nil
	}
	return fmt.Errorf("%w: duel %d table %d kind %q", ErrInvalidBo3, b.Duel, b.Table, b.Kind)
}

// validateResult checks the result itself, only at the newest revision: a
// superseded row may be wrong, that is what corrections are for.
func (b Bo3) validateResult() error {
	if b.Kind == KindCaptainDecider {
		switch b.Status {
		case StatusCompleted, StatusPending, StatusForfeit, StatusConceded:
			return nil
		}
		return fmt.Errorf("%w: duel %d table %d status %q", ErrInvalidBo3, b.Duel, b.Table, b.Status)
	}
	switch b.Status {
	case StatusPending:
		return nil
	case StatusForfeit, StatusConceded:
		if b.GamesA < 0 || b.GamesB < 0 || b.GamesA >= gamesToWin || b.GamesB >= gamesToWin {
			return fmt.Errorf("%w: duel %d table %d %s at %d–%d", ErrInvalidBo3, b.Duel, b.Table, b.Status, b.GamesA, b.GamesB)
		}
		if b.GamesA == 0 && b.GamesB == 0 {
			return nil
		}
		return b.validatePlayers()
	case StatusCompleted:
	default:
		return fmt.Errorf("%w: duel %d table %d status %q", ErrInvalidBo3, b.Duel, b.Table, b.Status)
	}
	if err := b.validatePlayers(); err != nil {
		return err
	}
	if b.GamesA < 0 || b.GamesB < 0 || b.GamesA > gamesToWin || b.GamesB > gamesToWin {
		return fmt.Errorf("%w: duel %d table %d games %d–%d", ErrInvalidBo3, b.Duel, b.Table, b.GamesA, b.GamesB)
	}
	ok := false
	switch b.Winner {
	case OutcomeA:
		ok = b.GamesA > b.GamesB
	case OutcomeB:
		ok = b.GamesB > b.GamesA
	case OutcomeDraw:
		ok = b.GamesA < gamesToWin && b.GamesB < gamesToWin
	}
	if !ok {
		return fmt.Errorf("%w: duel %d table %d winner %q at %d–%d", ErrInvalidBo3, b.Duel, b.Table, b.Winner, b.GamesA, b.GamesB)
	}
	return nil
}

// validatePlayers applies to any table with games played: those games were
// played by two distinct players, even when the table is then not rated.
func (b Bo3) validatePlayers() error {
	if b.PlayerA == 0 || b.PlayerB == 0 || b.PlayerA == b.PlayerB {
		return fmt.Errorf("%w: duel %d table %d players %d and %d", ErrInvalidBo3, b.Duel, b.Table, b.PlayerA, b.PlayerB)
	}
	return nil
}

func (b Bo3) same(o Bo3) bool {
	if !b.Scheduled.Equal(o.Scheduled) {
		return false
	}
	b.Scheduled = o.Scheduled
	return b == o
}

func (b Bo3) score() float64 {
	switch b.Winner {
	case OutcomeA:
		return 1
	case OutcomeB:
		return 0
	}
	return 0.5
}

// PlanBo3 turns stored Bo3 rows into the games Replay rates: one per completed
// table at its newest revision, a draw scoring half, in Scheduled, Duel, Table
// order. Pending tables, forfeits and concessions (before or after play) and
// captain deciders are left out without affecting the duel's other tables; the
// individual games inside a Bo3 never reach the rating.
//
// Rows are grouped by Duel, Table and Kind; only the newest revision of each
// group is checked and used, and every row at that revision must agree.
// Malformed rows and such conflicts fail the whole call (all of them joined,
// in Duel, Table, Kind order). The result does not depend on the input order.
// held is always nil; it remains for callers written against holding.
func PlanBo3(rows []Bo3) (games []Game, held []PolicyIssue, err error) {
	groups := map[bo3Key][]Bo3{}
	var errs []error
	for _, b := range rows {
		if err := b.validateIdentity(); err != nil {
			errs = append(errs, err)
			continue
		}
		groups[b.key()] = append(groups[b.key()], b)
	}
	if len(errs) > 0 {
		return nil, nil, errors.Join(errs...)
	}
	keys := slices.SortedFunc(maps.Keys(groups), compareKeys)
	var rated []Bo3
	for _, k := range keys {
		g := groups[k]
		newest := slices.MaxFunc(g, func(x, y Bo3) int { return cmp.Compare(x.Revision, y.Revision) })
		conflict := false
		for _, b := range g {
			if b.Revision == newest.Revision && !b.same(newest) {
				conflict = true
				break
			}
		}
		if conflict {
			errs = append(errs, fmt.Errorf("%w: duel %d table %d kind %s revision %d", ErrConflictingRevision, k.duel, k.table, newest.Kind, newest.Revision))
			continue
		}
		if err := newest.validateResult(); err != nil {
			errs = append(errs, err)
		} else if newest.Kind == KindTable && newest.Status == StatusCompleted {
			rated = append(rated, newest)
		}
	}
	if len(errs) > 0 {
		return nil, nil, errors.Join(errs...)
	}
	slices.SortFunc(rated, func(x, y Bo3) int {
		return cmp.Or(x.Scheduled.Compare(y.Scheduled), cmp.Compare(x.Duel, y.Duel), cmp.Compare(x.Table, y.Table))
	})
	games = make([]Game, len(rated))
	for i, b := range rated {
		games[i] = Game{A: b.PlayerA, B: b.PlayerB, Score: b.score()}
	}
	return games, nil, nil
}

// Bo3Games is PlanBo3 without the always-empty held list.
func Bo3Games(rows []Bo3) ([]Game, error) {
	games, _, err := PlanBo3(rows)
	return games, err
}

// ReplayBo3 rates a Ligakonzept 2027 competition from scratch. Rating.Games,
// Wins, Losses and Draws then count Bo3s, not games.
func ReplayBo3(cfg Config, rows []Bo3) (map[int64]*Rating, error) {
	games, err := Bo3Games(rows)
	if err != nil {
		return nil, err
	}
	return Replay(cfg, games), nil
}

type Bo3Rating struct {
	Ratings map[int64]*Rating
	// Deprecated: always empty; ratings are final as returned.
	Held []PolicyIssue
}

// RateBo3 is ReplayBo3 with its result in a Bo3Rating.
func RateBo3(cfg Config, rows []Bo3) (Bo3Rating, error) {
	games, err := Bo3Games(rows)
	if err != nil {
		return Bo3Rating{}, err
	}
	return Bo3Rating{Ratings: Replay(cfg, games)}, nil
}
