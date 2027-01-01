package store

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"inkwell/internal/elo"
)

// The qualifier's individual Bo3s for the dach2027 ELO (season-4.md: every
// confirmed, completed individual Bo3 of every Season 4 event is rated once,
// draws included; forfeits, concessions and captain Bo1s are not).
//
// Inkwell records none of them yet. t_pairings holds a team pairing's game
// totals only, and the original's qualifier (imported from
// /api/public/tournament-current) has nothing else either: no players, no
// tables. A Bo3 can't be read back from a total, so neither source is used.
// Until the council decides the qualifier's format and something records its
// individual results, DachQualifierBo3Source is the contract that recorder
// must meet.
//
// A qualifier is rated for its rating_season_id, not its season_id, which
// names the season whose relegation it decides.

var (
	ErrInvalidQualifierBo3 = errors.New("invalid qualifier Bo3")
	// The season has qualifier pairings with a result but no source of their
	// individual Bo3s: rating without them would silently leave them out.
	ErrQualifierBo3sUnavailable = errors.New("qualifier individual Bo3s are not recorded")
	// A Duel id is used by two inputs of one rating.
	ErrDuplicateDuel = errors.New("duel id used twice")
)

// DachQualifierBo3 is one revision of one individual match of a qualifier
// pairing, as confirmed by both sides. Tournament, Pairing, Table and Kind
// identify it; corrections add a higher Revision, as elo.Bo3 expects.
type DachQualifierBo3 struct {
	Tournament int64
	// t_pairings.id: the team pairing the Bo3 belongs to, not a bye.
	Pairing  int64
	Table    int
	Kind     elo.Kind
	Revision int
	Status   elo.Status
	// PlayerA plays for the pairing's a_participant and must be on its
	// roster, PlayerB likewise for b_participant. Zero only in a forfeit or
	// concession.
	PlayerA, PlayerB int64
	GamesA, GamesB   int
	// Set for a completed Bo3 only; OutcomeDraw for one level when time ran
	// out, whatever the game count.
	Winner elo.Outcome
	// What the capture checked when it stored this revision; the zero value
	// when it recorded nothing, so roster membership is judged by t_roster as
	// it stands now.
	Evidence QualifierCaptureEvidence
}

// QualifierCaptureEvidence records that the capture found both players of a
// revision on their sides' t_roster when it stored it, so that a roster
// change afterwards can't unrate or reject the Bo3 on replay. Its fields are
// unexported: only package store, reading what the capture persisted, can
// make one, and a source outside it can pass on but never forge evidence.
// It names the row it was made for, so it can't vouch for another one.
type QualifierCaptureEvidence struct {
	tournament, pairing        int64
	table                      int
	kind                       elo.Kind
	revision                   int
	participantA, participantB int64
	playerA, playerB           int64
}

// qualifierCaptureEvidence is for the capture's source only, and only for a
// revision the capture stored after checking, in the same transaction, that
// both players were on the rosters of participantA and participantB, the
// pairing's sides at the time. Rows entered or imported without that check
// get no evidence.
func qualifierCaptureEvidence(r DachQualifierBo3, participantA, participantB int64) QualifierCaptureEvidence {
	return QualifierCaptureEvidence{
		tournament: r.Tournament, pairing: r.Pairing, table: r.Table, kind: r.Kind, revision: r.Revision,
		participantA: participantA, participantB: participantB, playerA: r.PlayerA, playerB: r.PlayerB,
	}
}

func (e QualifierCaptureEvidence) present() bool { return e != QualifierCaptureEvidence{} }

func (e QualifierCaptureEvidence) vouchesFor(r DachQualifierBo3, p *qualifierPairing) bool {
	return e == qualifierCaptureEvidence(r, p.participantA, p.participantB)
}

// DachQualifierBo3Source lists the stored individual Bo3s, every revision, of
// the given tournaments' pairings.
type DachQualifierBo3Source interface {
	DachQualifierBo3s(ctx context.Context, tournaments []int64) ([]DachQualifierBo3, error)
}

// QualifierDuel is the elo.Bo3 Duel id of a qualifier pairing. Negative, so
// it can't meet a league duel's match id; t_pairings ids are unique across
// tournaments, so pairings of different qualifier events can't meet either.
func QualifierDuel(pairing int64) int64 { return -pairing }

type qualifierPairing struct {
	tournament                 int64
	participantA, participantB int64
	confirmed                  bool
	bye                        bool
	started                    time.Time
	rosterA                    map[int64]bool
	rosterB                    map[int64]bool
}

type qualifierBo3Key struct {
	pairing int64
	table   int
	kind    elo.Kind
}

// DachQualifierEloTables lists the individual Bo3s of the dach2027 qualifier
// tournaments rated for a season (rating_season_id) as elo.RateBo3 takes
// them, with Duel set by QualifierDuel and Scheduled by the start of the
// pairing's round. Like DachEloTables it passes every revision, forfeits,
// concessions, pending tables and captain Bo1s on for the rating to leave
// out, so that a later revision still replaces an earlier one and two
// different rows claiming the newest revision still fail as a conflict.
//
// Replay order follows from elo.PlanBo3: Scheduled, then Duel, then Table.
// All pairings of a round share its start, and QualifierDuel is negative, so
// within a round the pairing with the higher id is rated first; a qualifier
// Bo3 at the very instant of a league duel goes before it. The rows come back
// sorted by pairing, table, kind and revision, so errors are listed in that
// order whatever order the source used.
//
// Every row must name a dach2027 qualifier rated for the season, a pairing of that
// tournament and not a bye. Rows of a pairing whose team result isn't
// confirmed are then left out unchecked: they may still be corrected. Of a
// confirmed pairing, only the newest revision of each table must name
// players of the right sides: by capture evidence made for it if it has
// any, otherwise by the current t_roster; pending tables name nobody yet. A
// confirmed pairing with no rows at all means the source is missing them.
//
// With a nil src it returns ErrQualifierBo3sUnavailable once any of those
// tournaments has a confirmed pairing, and nothing otherwise.
func (s *Store) DachQualifierEloTables(ctx context.Context, seasonID int64, src DachQualifierBo3Source) ([]elo.Bo3, error) {
	pairings, tournaments, err := qualifierPairings(ctx, s.db, seasonID)
	if err != nil {
		return nil, err
	}
	out := []elo.Bo3{}
	if len(tournaments) == 0 {
		return out, nil
	}
	if src == nil {
		for _, p := range pairings {
			if p.confirmed && !p.bye {
				return nil, fmt.Errorf("%w: season %d", ErrQualifierBo3sUnavailable, seasonID)
			}
		}
		return out, nil
	}
	rows, err := src.DachQualifierBo3s(ctx, tournaments)
	if err != nil {
		return nil, err
	}
	rows = slices.Clone(rows)
	slices.SortStableFunc(rows, func(x, y DachQualifierBo3) int {
		return cmp.Or(cmp.Compare(x.Pairing, y.Pairing), cmp.Compare(x.Table, y.Table),
			cmp.Compare(x.Kind, y.Kind), cmp.Compare(x.Revision, y.Revision))
	})

	var errs []error
	var kept []DachQualifierBo3
	newest := map[qualifierBo3Key]int{}
	for _, r := range rows {
		p, ok := pairings[r.Pairing]
		switch {
		case !slices.Contains(tournaments, r.Tournament):
			errs = append(errs, fmt.Errorf("%w: tournament %d isn't a dach2027 qualifier rated for season %d", ErrInvalidQualifierBo3, r.Tournament, seasonID))
			continue
		case !ok || p.tournament != r.Tournament:
			errs = append(errs, fmt.Errorf("%w: pairing %d isn't in tournament %d", ErrInvalidQualifierBo3, r.Pairing, r.Tournament))
			continue
		case p.bye:
			errs = append(errs, fmt.Errorf("%w: pairing %d is a bye", ErrInvalidQualifierBo3, r.Pairing))
			continue
		case !p.confirmed:
			continue
		}
		k := qualifierBo3Key{r.Pairing, r.Table, r.Kind}
		if rev, seen := newest[k]; !seen || r.Revision > rev {
			newest[k] = r.Revision
		}
		kept = append(kept, r)
	}

	reported := map[int64]bool{}
	for _, r := range kept {
		reported[r.Pairing] = true
		p := pairings[r.Pairing]
		if r.Revision == newest[qualifierBo3Key{r.Pairing, r.Table, r.Kind}] && r.Status != elo.StatusPending {
			if err := qualifierSides(r, p); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		b := elo.Bo3{
			Duel: QualifierDuel(r.Pairing), Table: r.Table, Kind: r.Kind, Revision: r.Revision,
			Scheduled: p.started, Status: r.Status, PlayerA: r.PlayerA, PlayerB: r.PlayerB,
			GamesA: r.GamesA, GamesB: r.GamesB,
		}
		if r.Status == elo.StatusCompleted {
			b.Winner = r.Winner
		}
		out = append(out, b)
	}
	for _, id := range slices.Sorted(maps.Keys(pairings)) {
		if p := pairings[id]; p.confirmed && !p.bye && !reported[id] {
			errs = append(errs, fmt.Errorf("%w: confirmed pairing %d has none", ErrQualifierBo3sUnavailable, id))
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return out, nil
}

func qualifierSides(r DachQualifierBo3, p *qualifierPairing) error {
	if r.Evidence.present() {
		if !r.Evidence.vouchesFor(r, p) {
			return fmt.Errorf("%w: pairing %d table %d revision %d: capture evidence doesn't match the row or the pairing's sides",
				ErrInvalidQualifierBo3, r.Pairing, r.Table, r.Revision)
		}
		return nil
	}
	if r.PlayerA != 0 && !p.rosterA[r.PlayerA] || r.PlayerB != 0 && !p.rosterB[r.PlayerB] {
		return fmt.Errorf("%w: pairing %d table %d revision %d: players %d and %d aren't on their sides' rosters, and no capture evidence says they were",
			ErrInvalidQualifierBo3, r.Pairing, r.Table, r.Revision, r.PlayerA, r.PlayerB)
	}
	return nil
}

func qualifierPairings(ctx context.Context, q querier, seasonID int64) (map[int64]*qualifierPairing, []int64, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT p.id, p.tournament_id, p.a_participant, coalesce(p.b_participant, 0), p.status = 'confirmed',
			p.b_participant IS NULL, r.started_at
		FROM tournaments t
		JOIN t_pairings p ON p.tournament_id = t.id
		JOIN rounds r ON r.tournament_id = p.tournament_id AND r.no = p.round_no
		WHERE t.rating_season_id = ? AND t.competition_format = 'dach2027'`, seasonID)
	if err != nil {
		return nil, nil, err
	}
	pairings := map[int64]*qualifierPairing{}
	for rows.Next() {
		var id int64
		var started string
		p := &qualifierPairing{rosterA: map[int64]bool{}, rosterB: map[int64]bool{}}
		if err := rows.Scan(&id, &p.tournament, &p.participantA, &p.participantB, &p.confirmed, &p.bye, &started); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if p.started, err = time.Parse(time.RFC3339, started); err != nil {
			rows.Close()
			return nil, nil, fmt.Errorf("rounds.started_at of pairing %d: %w", id, err)
		}
		pairings[id] = p
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	tournaments := []int64{}
	trows, err := q.QueryContext(ctx, `SELECT id FROM tournaments WHERE rating_season_id = ? AND competition_format = 'dach2027' ORDER BY id`, seasonID)
	if err != nil {
		return nil, nil, err
	}
	for trows.Next() {
		var id int64
		if err := trows.Scan(&id); err != nil {
			trows.Close()
			return nil, nil, err
		}
		tournaments = append(tournaments, id)
	}
	trows.Close()
	if err := trows.Err(); err != nil {
		return nil, nil, err
	}

	rrows, err := q.QueryContext(ctx, `
		SELECT p.id, tr.player_id, tr.participant_id = p.a_participant
		FROM tournaments t
		JOIN t_pairings p ON p.tournament_id = t.id
		JOIN t_roster tr ON tr.participant_id IN (p.a_participant, p.b_participant)
		WHERE t.rating_season_id = ? AND t.competition_format = 'dach2027'`, seasonID)
	if err != nil {
		return nil, nil, err
	}
	defer rrows.Close()
	for rrows.Next() {
		var pairing, player int64
		var sideA bool
		if err := rrows.Scan(&pairing, &player, &sideA); err != nil {
			return nil, nil, err
		}
		if p := pairings[pairing]; p != nil {
			if sideA {
				p.rosterA[player] = true
			} else {
				p.rosterB[player] = true
			}
		}
	}
	return pairings, tournaments, rrows.Err()
}

// CombineDachEloTables joins a season's league duels (DachEloTables) and its
// qualifier Bo3s (DachQualifierEloTables) into one input for elo.RateBo3. It
// fails if a league duel isn't a positive match id, a qualifier one isn't a
// QualifierDuel: elo.Bo3 would otherwise take a league duel and a qualifier
// pairing with the same id for revisions of one match.
func CombineDachEloTables(league, qualifier []elo.Bo3) ([]elo.Bo3, error) {
	for _, b := range league {
		if b.Duel <= 0 {
			return nil, fmt.Errorf("%w: league duel %d isn't a match id", ErrDuplicateDuel, b.Duel)
		}
	}
	for _, b := range qualifier {
		if b.Duel >= 0 {
			return nil, fmt.Errorf("%w: qualifier duel %d", ErrDuplicateDuel, b.Duel)
		}
	}
	return append(slices.Clip(league), qualifier...), nil
}
