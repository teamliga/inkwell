package store

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"inkwell/internal/elo"
	"inkwell/internal/league"
)

// Admin capture of a dach2027 qualifier pairing's individual Bo3s, the
// recorder DachQualifierBo3Source waits for (migration 030). Provisional
// pending the council (season-4.md): it records what was played and fixes no
// format, so a pairing has as many tables as the admin enters.

var (
	ErrQualifierPairingNotFound = errors.New("qualifier pairing not found")
	// The pairing's tournament isn't the one the submission names.
	ErrQualifierWrongTournament = errors.New("pairing belongs to another tournament")
	// The tournament counts toward no season's ELO (rating_season_id unset),
	// so its Bo3s would be captured for nothing.
	ErrQualifierNotRated = errors.New("qualifier is rated for no season")
	ErrQualifierBye      = errors.New("a bye has no Bo3s")
	// Nothing was reported for the pairing yet: it may still be re-paired.
	ErrQualifierNotPlayed = errors.New("pairing has no reported result yet")
	// The submission replaces a revision that is no longer the current one.
	ErrQualifierBo3Stale          = errors.New("qualifier Bo3s were changed meanwhile")
	ErrQualifierBo3ReasonRequired = errors.New("a correction needs a reason")
	// Confirmed qualifier pairings without entered Bo3s. It is also
	// ErrQualifierBo3sUnavailable, so callers that only know that one still
	// refuse to rate without them.
	ErrQualifierBo3sMissing = errors.New("qualifier pairings without entered Bo3s")
)

// QualifierBo3sMissingError lists the confirmed pairings DachQualifierBo3s
// found no submission for.
type QualifierBo3sMissingError struct{ Pairings []int64 }

func (e *QualifierBo3sMissingError) Error() string {
	return fmt.Sprintf("%v: pairings %v", ErrQualifierBo3sMissing, e.Pairings)
}

func (e *QualifierBo3sMissingError) Is(target error) bool {
	return target == ErrQualifierBo3sMissing || target == ErrQualifierBo3sUnavailable
}

const (
	maxQualifierTables = 64
	maxQualifierReason = 1000
)

// QualifierBo3Table is one individual match of a submission. ForfeitBy is
// "a", "b" or "both" for a forfeit or concession and empty otherwise.
type QualifierBo3Table struct {
	Table            int
	Kind             elo.Kind
	Status           elo.Status
	PlayerA, PlayerB int64
	GamesA, GamesB   int
	Winner           elo.Outcome
	ForfeitBy        string
}

// QualifierBo3Entry is an admin's complete set of tables for one pairing.
// BaseRevision is the revision it replaces, 0 for the first entry.
type QualifierBo3Entry struct {
	Tournament   int64
	Pairing      int64
	BaseRevision int
	Reason       string
	Tables       []QualifierBo3Table
}

type QualifierBo3Revision struct {
	Revision  int
	Reason    *string
	EnteredBy *int64
	EnteredAt string
	Tables    []QualifierBo3Table
}

type QualifierPlayer struct {
	ID   int64
	Name string
}

type QualifierSide struct {
	Participant int64
	TeamID      int64
	TeamName    string
	Roster      []QualifierPlayer
}

// QualifierBo3Pairing is a pairing with every revision of its Bo3s, oldest
// first. GamesA and GamesB are the team result, shown for reference only.
type QualifierBo3Pairing struct {
	Pairing    int64
	Tournament int64
	// SeasonID is the season whose relegation the qualifier decides,
	// RatingSeasonID the one whose ELO its Bo3s count toward.
	SeasonID       *int64
	RatingSeasonID *int64
	Format         string
	Round          int
	Status         string
	GamesA, GamesB *int
	A              QualifierSide
	B              *QualifierSide
	Revisions      []QualifierBo3Revision
}

func (p *QualifierBo3Pairing) Current() int {
	if len(p.Revisions) == 0 {
		return 0
	}
	return p.Revisions[len(p.Revisions)-1].Revision
}

func (s *Store) QualifierBo3s(ctx context.Context, pairing int64) (*QualifierBo3Pairing, error) {
	return qualifierBo3Pairing(ctx, s.db, pairing)
}

func qualifierBo3Pairing(ctx context.Context, q querier, pairing int64) (*QualifierBo3Pairing, error) {
	p := &QualifierBo3Pairing{Pairing: pairing}
	var bPart, bTeam sql.NullInt64
	var bName sql.NullString
	err := q.QueryRowContext(ctx, `
		SELECT p.tournament_id, t.season_id, t.rating_season_id, coalesce(t.competition_format, 'legacy'), p.round_no, p.status,
		       p.games_a, p.games_b, p.a_participant, pa.team_id, ta.name, p.b_participant, pb.team_id, tb.name
		FROM t_pairings p
		JOIN tournaments t ON t.id = p.tournament_id
		JOIN participants pa ON pa.id = p.a_participant
		JOIN teams ta ON ta.id = pa.team_id
		LEFT JOIN participants pb ON pb.id = p.b_participant
		LEFT JOIN teams tb ON tb.id = pb.team_id
		WHERE p.id = ?`, pairing).Scan(&p.Tournament, &p.SeasonID, &p.RatingSeasonID, &p.Format, &p.Round, &p.Status,
		&p.GamesA, &p.GamesB, &p.A.Participant, &p.A.TeamID, &p.A.TeamName, &bPart, &bTeam, &bName)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrQualifierPairingNotFound
	}
	if err != nil {
		return nil, err
	}
	if bPart.Valid {
		p.B = &QualifierSide{Participant: bPart.Int64, TeamID: bTeam.Int64, TeamName: bName.String}
	}

	rows, err := q.QueryContext(ctx, `
		SELECT tr.participant_id, pl.id, pl.name FROM t_roster tr JOIN players pl ON pl.id = tr.player_id
		WHERE tr.participant_id IN (?, ?) ORDER BY pl.name, pl.id`, p.A.Participant, bPart)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var part int64
		var pl QualifierPlayer
		if err := rows.Scan(&part, &pl.ID, &pl.Name); err != nil {
			rows.Close()
			return nil, err
		}
		if part == p.A.Participant {
			p.A.Roster = append(p.A.Roster, pl)
		} else if p.B != nil {
			p.B.Roster = append(p.B.Roster, pl)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	revs, err := qualifierRevisions(ctx, q, `s.pairing_id = ?`, pairing)
	if err != nil {
		return nil, err
	}
	for _, r := range revs {
		p.Revisions = append(p.Revisions, r.QualifierBo3Revision)
	}
	return p, nil
}

type storedQualifierRevision struct {
	QualifierBo3Revision
	pairing, tournament int64
	digest              string
	// The pairing's sides the capture checked the players against; 0 in rows
	// stored before migration 032.
	participantA, participantB int64
}

// qualifierRevisions reads submissions matching where, ordered by pairing and
// revision, with their tables.
func qualifierRevisions(ctx context.Context, q querier, where string, args ...any) ([]storedQualifierRevision, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT s.id, s.pairing_id, p.tournament_id, s.revision, s.digest, s.reason, s.entered_by, s.entered_at,
		       coalesce(s.participant_a, 0), coalesce(s.participant_b, 0), qt.table_no, qt.kind, qt.status, coalesce(qt.player_a, 0), coalesce(qt.player_b, 0),
		       qt.games_a, qt.games_b, coalesce(qt.outcome, ''), coalesce(qt.forfeit_by, '')
		FROM qualifier_bo3_submissions s
		JOIN t_pairings p ON p.id = s.pairing_id
		JOIN qualifier_bo3_tables qt ON qt.submission_id = s.id
		WHERE `+where+`
		ORDER BY s.pairing_id, s.revision, qt.table_no`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []storedQualifierRevision
	var last int64
	for rows.Next() {
		var id int64
		var r storedQualifierRevision
		var t QualifierBo3Table
		if err := rows.Scan(&id, &r.pairing, &r.tournament, &r.Revision, &r.digest, &r.Reason, &r.EnteredBy, &r.EnteredAt,
			&r.participantA, &r.participantB, &t.Table, &t.Kind, &t.Status, &t.PlayerA, &t.PlayerB, &t.GamesA, &t.GamesB, &t.Winner, &t.ForfeitBy); err != nil {
			return nil, err
		}
		if len(out) == 0 || id != last {
			out = append(out, r)
			last = id
		}
		cur := &out[len(out)-1]
		cur.Tables = append(cur.Tables, t)
	}
	return out, rows.Err()
}

// SubmitQualifierBo3s stores e as the pairing's next revision in one
// transaction, with an audit entry. Submitting exactly the current revision's
// tables again changes nothing and returns false, whatever BaseRevision says,
// so a repeated request is harmless; otherwise BaseRevision must be the
// current revision (ErrQualifierBo3Stale).
func (s *Store) SubmitQualifierBo3s(ctx context.Context, e QualifierBo3Entry, by *int64, now time.Time) (revision int, created bool, err error) {
	reason := strings.TrimSpace(e.Reason)
	if utf8.RuneCountInString(reason) > maxQualifierReason {
		return 0, false, fmt.Errorf("%w: reason longer than %d characters", ErrInvalidQualifierBo3, maxQualifierReason)
	}
	tables := slices.Clone(e.Tables)
	slices.SortFunc(tables, func(x, y QualifierBo3Table) int { return cmp.Compare(x.Table, y.Table) })
	err = s.Write(ctx, func(tx *sql.Tx) error {
		p, err := qualifierBo3Pairing(ctx, tx, e.Pairing)
		if err != nil {
			return err
		}
		switch {
		case p.Tournament != e.Tournament:
			return fmt.Errorf("%w: pairing %d is in tournament %d, not %d", ErrQualifierWrongTournament, e.Pairing, p.Tournament, e.Tournament)
		case p.RatingSeasonID == nil:
			return fmt.Errorf("%w: tournament %d", ErrQualifierNotRated, p.Tournament)
		case p.B == nil:
			return ErrQualifierBye
		case p.Status == "pending":
			return ErrQualifierNotPlayed
		}
		digest, err := qualifierDigest(tables)
		if err != nil {
			return err
		}
		current := p.Current()
		if current > 0 {
			var prior string
			if err := tx.QueryRowContext(ctx, `SELECT digest FROM qualifier_bo3_submissions WHERE pairing_id = ? AND revision = ?`,
				e.Pairing, current).Scan(&prior); err != nil {
				return err
			}
			// Before validating: a retry stays harmless after a roster change.
			if prior == digest {
				revision = current
				return nil
			}
		}
		if err := validateQualifierTables(p, tables); err != nil {
			return err
		}
		if e.BaseRevision != current {
			return fmt.Errorf("%w: pairing %d is at revision %d, the submission replaces %d", ErrQualifierBo3Stale, e.Pairing, current, e.BaseRevision)
		}
		if current > 0 && reason == "" {
			return ErrQualifierBo3ReasonRequired
		}
		var reasonArg any
		if reason != "" {
			reasonArg = reason
		}
		revision = current + 1
		// The sides validateQualifierTables checked the players against, in
		// this transaction: they back the rating's capture evidence.
		res, err := tx.ExecContext(ctx, `INSERT INTO qualifier_bo3_submissions
			(pairing_id, revision, base_revision, digest, reason, entered_by, entered_at, participant_a, participant_b)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			e.Pairing, revision, current, digest, reasonArg, by, stamp(now), p.A.Participant, p.B.Participant)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		for _, t := range tables {
			if _, err := tx.ExecContext(ctx, `INSERT INTO qualifier_bo3_tables
				(submission_id, table_no, kind, status, player_a, player_b, games_a, games_b, outcome, forfeit_by)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				id, t.Table, string(t.Kind), string(t.Status), qualifierNullID(t.PlayerA), qualifierNullID(t.PlayerB), t.GamesA, t.GamesB,
				qualifierNullText(string(t.Winner)), qualifierNullText(t.ForfeitBy)); err != nil {
				return err
			}
		}
		created = true
		return audit(ctx, tx, by, "quali.bo3s", fmt.Sprintf("%s – %s (Runde %d)", p.A.TeamName, p.B.TeamName, p.Round),
			map[string]any{"pairing": e.Pairing, "tournament": p.Tournament, "revision": revision, "reason": reasonArg,
				"tables": auditQualifierTables(tables)})
	})
	if err != nil {
		return 0, false, err
	}
	return revision, created, nil
}

func qualifierNullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

func qualifierNullText(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func validateQualifierTables(p *QualifierBo3Pairing, tables []QualifierBo3Table) error {
	if len(tables) == 0 {
		return fmt.Errorf("%w: no tables", ErrInvalidQualifierBo3)
	}
	if len(tables) > maxQualifierTables {
		return fmt.Errorf("%w: more than %d tables", ErrInvalidQualifierBo3, maxQualifierTables)
	}
	onRoster := func(side QualifierSide, id int64) bool {
		return slices.ContainsFunc(side.Roster, func(pl QualifierPlayer) bool { return pl.ID == id })
	}
	for i, t := range tables {
		bad := func(format string, args ...any) error {
			return fmt.Errorf("%w: table %d: %s", ErrInvalidQualifierBo3, t.Table, fmt.Sprintf(format, args...))
		}
		if t.Table != i+1 {
			if i > 0 && t.Table == tables[i-1].Table {
				return bad("entered twice")
			}
			return fmt.Errorf("%w: tables must be numbered 1 to %d without gaps", ErrInvalidQualifierBo3, len(tables))
		}
		// The qualifier's format has no captains' decider (yet): until the
		// council adds one, only individual Bo3s are entered.
		if t.Kind != elo.KindTable {
			return bad("kind %q", t.Kind)
		}
		if t.PlayerA != 0 && !onRoster(p.A, t.PlayerA) {
			return bad("player %d isn't on %s's roster", t.PlayerA, p.A.TeamName)
		}
		if t.PlayerB != 0 && !onRoster(*p.B, t.PlayerB) {
			return bad("player %d isn't on %s's roster", t.PlayerB, p.B.TeamName)
		}
		if t.PlayerA != 0 && t.PlayerA == t.PlayerB {
			return bad("the same player on both sides")
		}
		if t.GamesA < 0 || t.GamesB < 0 || t.GamesA > 2 || t.GamesB > 2 {
			return bad("games %d–%d", t.GamesA, t.GamesB)
		}
		switch t.Status {
		case elo.StatusCompleted:
			if t.PlayerA == 0 || t.PlayerB == 0 {
				return bad("a played Bo3 needs both players")
			}
			if t.ForfeitBy != "" {
				return bad("a played Bo3 has no forfeit")
			}
			want := elo.OutcomeDraw
			switch league.TableWinner(t.GamesA, t.GamesB) {
			case league.SideA:
				want = elo.OutcomeA
			case league.SideB:
				want = elo.OutcomeB
			}
			if t.Winner != want || t.GamesA+t.GamesB > 3 {
				return bad("winner %q at %d–%d", t.Winner, t.GamesA, t.GamesB)
			}
		case elo.StatusForfeit, elo.StatusConceded:
			if t.Winner != elo.OutcomeNone {
				return bad("a %s has no winner", t.Status)
			}
			switch t.ForfeitBy {
			case "a", "b", "both":
			default:
				return bad("say which side gave the Bo3 up")
			}
			if t.GamesA > 1 || t.GamesB > 1 {
				return bad("a %s at %d–%d was won", t.Status, t.GamesA, t.GamesB)
			}
			if (t.GamesA > 0 || t.GamesB > 0) && (t.PlayerA == 0 || t.PlayerB == 0) {
				return bad("games were played, so both players are needed")
			}
		default:
			return bad("status %q", t.Status)
		}
	}
	return nil
}

func qualifierDigest(tables []QualifierBo3Table) (string, error) {
	body, err := json.Marshal(auditQualifierTables(tables))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

func auditQualifierTables(tables []QualifierBo3Table) []map[string]any {
	out := make([]map[string]any, len(tables))
	for i, t := range tables {
		out[i] = map[string]any{"table": t.Table, "kind": t.Kind, "status": t.Status, "playerA": t.PlayerA,
			"playerB": t.PlayerB, "gamesA": t.GamesA, "gamesB": t.GamesB, "winner": t.Winner, "forfeitBy": t.ForfeitBy}
	}
	return out
}

// DachQualifierBo3s makes the Store the DachQualifierBo3Source of the
// entered Bo3s: every revision of every pairing of the tournaments. Rows
// captured since migration 032 carry capture evidence for the sides stored
// with them, so a later roster change doesn't unrate them; earlier rows carry
// none and are judged by t_roster as it stands. A table
// that an earlier revision had and the current one dropped comes again at
// the current revision as pending, so the rating forgets it. Confirmed
// pairings without any entry fail the call with *QualifierBo3sMissingError:
// rating without them would silently leave them out.
func (s *Store) DachQualifierBo3s(ctx context.Context, tournaments []int64) ([]DachQualifierBo3, error) {
	out := []DachQualifierBo3{}
	if len(tournaments) == 0 {
		return out, nil
	}
	ids, err := json.Marshal(tournaments)
	if err != nil {
		return nil, err
	}
	missing := []int64{}
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.id FROM t_pairings p
		WHERE p.tournament_id IN (SELECT value FROM json_each(?)) AND p.status = 'confirmed' AND p.b_participant IS NOT NULL
		  AND NOT EXISTS (SELECT 1 FROM qualifier_bo3_submissions s WHERE s.pairing_id = p.id)
		ORDER BY p.id`, string(ids))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		missing = append(missing, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(missing) > 0 {
		return nil, &QualifierBo3sMissingError{Pairings: missing}
	}

	revs, err := qualifierRevisions(ctx, s.db, `p.tournament_id IN (SELECT value FROM json_each(?))`, string(ids))
	if err != nil {
		return nil, err
	}
	type ident struct {
		table int
		kind  elo.Kind
	}
	for i, r := range revs {
		for _, t := range r.Tables {
			row := DachQualifierBo3{
				Tournament: r.tournament, Pairing: r.pairing, Table: t.Table, Kind: t.Kind, Revision: r.Revision,
				Status: t.Status, PlayerA: t.PlayerA, PlayerB: t.PlayerB, GamesA: t.GamesA, GamesB: t.GamesB, Winner: t.Winner,
			}
			if r.participantA != 0 && r.participantB != 0 {
				row.Evidence = qualifierCaptureEvidence(row, r.participantA, r.participantB)
			}
			out = append(out, row)
		}
		if i+1 < len(revs) && revs[i+1].pairing == r.pairing {
			continue
		}
		latest := map[ident]bool{}
		for _, t := range r.Tables {
			latest[ident{t.Table, t.Kind}] = true
		}
		dropped := map[ident]bool{}
		for j := i - 1; j >= 0 && revs[j].pairing == r.pairing; j-- {
			for _, t := range revs[j].Tables {
				if k := (ident{t.Table, t.Kind}); !latest[k] && !dropped[k] {
					dropped[k] = true
					out = append(out, DachQualifierBo3{Tournament: r.tournament, Pairing: r.pairing, Table: t.Table,
						Kind: t.Kind, Revision: r.Revision, Status: elo.StatusPending})
				}
			}
		}
	}
	return out, nil
}
