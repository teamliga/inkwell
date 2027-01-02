package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// How long data is kept that has no end of its own. The privacy draft
// (internal/legal) prints these.
const (
	// ChatUndatedMonths is how long the chat of a match without a date, a
	// matchday's end or a result is kept after its last message.
	ChatUndatedMonths   = 2
	SurveyAnswerYears   = 2
	WarningKeepYears    = 2
	OfficeNoteYears     = 2
	SlotKeepMonths      = 1
	DuelTextMonths      = 2
	UnusedAccountMonths = 2
)

// PrunedText stands where a text is gone but the schema wants one. Migration
// 002 names it too.
const PrunedText = "(nach Fristablauf gelöscht)"

func (s *Store) pruneRows(ctx context.Context, query string, args ...any) (int64, error) {
	var n int64
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		var err error
		n, err = execRows(ctx, tx, query, args...)
		return err
	})
	return n, err
}

func execRows(ctx context.Context, tx *sql.Tx, query string, args ...any) (int64, error) {
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) PruneSurveyAnswers(ctx context.Context, now time.Time) (int64, error) {
	return s.pruneRows(ctx, "DELETE FROM survey_responses WHERE submitted_at < ?", stamp(now.AddDate(-SurveyAnswerYears, 0, 0)))
}

func (s *Store) PruneSlots(ctx context.Context, now time.Time) (int64, error) {
	before := stamp(now.AddDate(0, -SlotKeepMonths, 0))
	var n int64
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		for _, t := range []slotTable{judgeSlots, streamerSlots} {
			deleted, err := execRows(ctx, tx, "DELETE FROM "+t.table+" WHERE ends_at < ?", before)
			if err != nil {
				return err
			}
			n += deleted
		}
		return nil
	})
	return n, err
}

// PruneWarnings deletes the warnings issued more than WarningKeepYears ago, in
// the draft rooms too. Deductions stay, as the table counts them, but lose
// their reason with the warning, or at the same age without one. The log's
// entries about them go with PruneAuditLog.
func (s *Store) PruneWarnings(ctx context.Context, now time.Time) (int64, error) {
	before := stamp(now.AddDate(-WarningKeepYears, 0, 0))
	var n int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE point_deductions SET reason = ''
			WHERE reason <> '' AND (warning_id IN (SELECT id FROM warnings WHERE issued_at < ?1) OR warning_id IS NULL AND created_at < ?1)`, before); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM room_events WHERE type = 'warning' AND created_at < ?", before); err != nil {
			return err
		}
		var err error
		n, err = execRows(ctx, tx, "DELETE FROM warnings WHERE issued_at < ?", before)
		return err
	})
	return n, err
}

// PruneDuelTexts takes the free texts about dach2027 duels away
// DuelTextMonths after the matchday, or after they were written if that was
// later: notes in the room, rulings and reasons of results. Their copies in the
// log and the rulings on relegation ties go by their own age alone. What was
// decided stays.
func (s *Store) PruneDuelTexts(ctx context.Context, now time.Time) (int64, error) {
	before := stamp(now.AddDate(0, -DuelTextMonths, 0))
	const over = `match_id IN (SELECT m.id FROM matches m LEFT JOIN matchdays md ON md.id = m.matchday_id
		WHERE m.competition_format = 'dach2027' AND coalesce(md.date_to || 'T23:59:59Z', '') < ?1 AND coalesce(m.scheduled_at, '') < ?1)`
	var n int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			`UPDATE room_events SET payload = json_remove(payload, '$.note')
				WHERE created_at < ?1 AND json_type(payload, '$.note') IS NOT NULL AND ` + over,
			`UPDATE dach_results SET ruling_note = '` + PrunedText + `'
				WHERE ruling_note <> '` + PrunedText + `' AND ruling_at < ?1 AND ` + over,
			"UPDATE dach_results SET reason = NULL WHERE reason IS NOT NULL AND published_at < ?1 AND " + over,
			"UPDATE dach_results SET reopen_reason = NULL WHERE reopen_reason IS NOT NULL AND superseded_at < ?1 AND " + over,
			`UPDATE duel_admin_confirmations SET reason = '` + PrunedText + `'
				WHERE reason <> '` + PrunedText + `' AND confirmed_at < ?1 AND ` + over,
			`UPDATE transition_ties SET ruling = '` + PrunedText + `'
				WHERE ruling <> '` + PrunedText + `' AND recorded_at < ?1`,
			`UPDATE audit_log SET detail = json_remove(detail, '$.note', '$.reason', '$.ruling') WHERE at < ?1
				AND (action GLOB 'duel.*' OR action IN ('match.dach_result', 'match.dach_ruling', 'match.dach_reopen', 'match.dach_withdrawn', 'transition.tie'))
				AND coalesce(json_type(detail, '$.note'), json_type(detail, '$.reason'), json_type(detail, '$.ruling')) IS NOT NULL`,
		} {
			changed, err := execRows(ctx, tx, q, before)
			if err != nil {
				return err
			}
			n += changed
		}
		return nil
	})
	return n, err
}

// PruneOfficeNotes takes the notes on cost shares and the reasons for entered or
// corrected qualifier results away OfficeNoteYears after they were last saved,
// and their copies in the log. The status and the results stay.
func (s *Store) PruneOfficeNotes(ctx context.Context, now time.Time) (int64, error) {
	before := stamp(now.AddDate(-OfficeNoteYears, 0, 0))
	var n int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			"UPDATE team_cost_shares SET note = NULL WHERE note IS NOT NULL AND updated_at < ?1",
			`UPDATE qualifier_bo3_submissions SET reason = CASE WHEN revision > 1 THEN '` + PrunedText + `' END
				WHERE reason <> '` + PrunedText + `' AND entered_at < ?1`,
			`UPDATE audit_log SET detail = json_remove(detail, '$.from.note', '$.to.note', '$.reason') WHERE at < ?1
				AND action IN ('cost_share.update', 'quali.bo3s')
				AND coalesce(json_type(detail, '$.from.note'), json_type(detail, '$.to.note'), json_type(detail, '$.reason')) IS NOT NULL`,
		} {
			changed, err := execRows(ctx, tx, q, before)
			if err != nil {
				return err
			}
			n += changed
		}
		return nil
	})
	return n, err
}

// unusedAccounts is the accounts invited or disabled before ?1 and not in use
// since. An invite sent again counts from then.
const unusedAccounts = `SELECT a.id FROM accounts a WHERE a.erased_at IS NULL AND (a.disabled_at < ?1
	OR a.password_hash IS NULL AND a.created_at < ?1 AND NOT EXISTS (
		SELECT 1 FROM audit_log l WHERE l.action = 'account.invite' AND l.target = a.email AND l.at >= ?1))`

// PruneAccounts erases the accounts whose invite nobody used and those disabled
// for UnusedAccountMonths. Nobody asked for it, so unlike EraseAccount it
// leaves the streamer profile, which can come from an import, and what was
// sent under the address, which has its own retention. Without another active
// admin an admin's account stays.
func (s *Store) PruneAccounts(ctx context.Context, now time.Time) (int64, error) {
	before := stamp(now.AddDate(0, -UnusedAccountMonths, 0))
	ids, err := column[int64](ctx, s.db, unusedAccounts, before)
	if err != nil {
		return 0, err
	}
	var n int64
	var errs []error
	for _, id := range ids {
		err := s.Write(ctx, func(tx *sql.Tx) error {
			still, err := column[int64](ctx, tx, unusedAccounts+" AND a.id = ?2", before, id)
			if err != nil || len(still) == 0 {
				return err
			}
			a, err := scanAccount(ctx, tx, "id = ?", id)
			if err != nil {
				return err
			}
			if err := releaseStreamer(ctx, tx, id); err != nil {
				return err
			}
			if err := eraseAccount(ctx, tx, a, nil, now); err != nil {
				return err
			}
			n++
			return nil
		})
		if !errors.Is(err, ErrLastAdmin) {
			errs = append(errs, err)
		}
	}
	return n, errors.Join(errs...)
}

// releaseStreamer leaves the account's streamer profile without an account and
// without access to the person's Twitch channel.
func releaseStreamer(ctx context.Context, tx *sql.Tx, accountID int64) error {
	var id int64
	var name string
	err := tx.QueryRowContext(ctx, "SELECT id, name FROM streamers WHERE account_id = ?", accountID).Scan(&id, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM streamer_twitch WHERE streamer_id = ?", id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE streamers SET account_id = NULL WHERE id = ?", id); err != nil {
		return err
	}
	return audit(ctx, tx, nil, "streamer.link", name, map[string]any{"account": nil})
}
