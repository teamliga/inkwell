package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"inkwell/internal/league"
)

// Managers agree match dates here (Regelwerk §2.1, §2.5): a team proposes, the
// other accepts or declines, and a proposal left unanswered at its deadline
// becomes binding. Teams also list when they can play.
//
// A match pinned to dach2027 never binds by default (season-4.md, provisional
// pending the league council): its date needs both teams' agreement or a
// league ruling, so an unanswered proposal lapses at its deadline. Dates in
// its window are agreed by the window's reporting day (Ligakonzept §3.1), and
// a postponed match may be agreed into the season's makeup week (§6), keeping
// its matchday and so its eligibility and set.

var (
	ErrMatchPlayed      = errors.New("match has a result")
	ErrMatchFixed       = errors.New("match is fixed within the lead time")
	ErrOutsideWindow    = errors.New("date is outside the matchday")
	ErrTooSoon          = errors.New("date is within the lead time")
	ErrDeadlinePassed   = errors.New("scheduling deadline passed")
	ErrTooManyProposals = errors.New("too many pending proposals")
	ErrNoProposal       = errors.New("no such proposal for the match")
	ErrOwnProposal      = errors.New("a team can't answer its own proposal")
	ErrNotProposer      = errors.New("only the proposing team withdraws a proposal")
	ErrNotPending       = errors.New("proposal isn't pending")
	ErrNoSlot           = errors.New("no such slot of the team")
	ErrSlotPast         = errors.New("slot starts in the past")
	ErrSlotTooLong      = errors.New("slot is too long")
	ErrTooManySlots     = errors.New("team has too many slots")
	ErrEveningFull      = errors.New("the league already plays its most matches that day")
	ErrReportDeadline   = errors.New("the matchday's reporting deadline passed")
	ErrMakeupNotAllowed = errors.New("only a postponed match is dated in the makeup week")

	errNoDefaultBinding = errors.New("a dach2027 match never binds a proposal by default")
)

const (
	// ScheduleLead is how far ahead a date must be agreed (§2.1 (4), §2.5 (2)).
	ScheduleLead = 5 * 24 * time.Hour
	// AnswerTime is the least the other team gets to answer a proposal.
	AnswerTime          = 24 * time.Hour
	MaxPendingProposals = 3
	MaxSlots            = 50
	MaxSlotLength       = 12 * time.Hour
	knockoutSlotDays    = 30
)

// dayOf is the German calendar day t falls on, as from (inclusive) and to.
func dayOf(t time.Time) (from, to time.Time) {
	l := t.In(scheduleZone)
	from = time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, scheduleZone)
	return from, from.AddDate(0, 0, 1)
}

// matchesPerDay is the limit of the match's season (seasons.max_matches_per_day):
// how many matches, over all divisions, managers may put on one day (German
// time). 0 is no limit; admins set dates beyond it in the Spielplan.
func matchesPerDay(ctx context.Context, q querier, matchID int64) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, "SELECT se.max_matches_per_day FROM matches m JOIN seasons se ON se.id = m.season_id WHERE m.id = ?", matchID).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNoMatch
	}
	return n, err
}

// checkDayFree is ErrEveningFull when the season limits its days and its
// other matches already fill the day of start.
func checkDayFree(ctx context.Context, q querier, matchID int64, start time.Time) error {
	limit, err := matchesPerDay(ctx, q, matchID)
	if err != nil || limit == 0 {
		return err
	}
	from, to := dayOf(start)
	var n int
	err = q.QueryRowContext(ctx, `SELECT count(*) FROM matches o JOIN matches m ON m.id = ?1 AND o.season_id = m.season_id
		WHERE o.id <> ?1 AND o.scheduled_at >= ?2 AND o.scheduled_at < ?3`, matchID, stamp(from), stamp(to)).Scan(&n)
	if err != nil {
		return err
	}
	if n >= limit {
		return ErrEveningFull
	}
	return nil
}

type TimeWindow struct{ From, To time.Time }

// ScheduleWindow is when a regular match is played: its matchday, from the
// first day's start to the last day's end in German time. Knockout matches,
// and imported matchdays without dates, have none.
func ScheduleWindow(m MatchRef) *TimeWindow {
	if m.Stage != "regular" || m.MatchdayFrom == nil || m.MatchdayTo == nil {
		return nil
	}
	from, err := time.ParseInLocation(time.DateOnly, *m.MatchdayFrom, scheduleZone)
	if err != nil {
		return nil
	}
	to, err := time.ParseInLocation(time.DateOnly, *m.MatchdayTo, scheduleZone)
	if err != nil {
		return nil
	}
	return &TimeWindow{from, to.AddDate(0, 0, 1)}
}

// DACHSchedulingProvisional marks the dach2027 scheduling rules as the
// stakeholders' proposal the league council hasn't sanctioned yet.
const DACHSchedulingProvisional = true

// AgreementOnly is whether the match's date needs both teams or the league:
// it is pinned to dach2027, where no proposal binds by default.
func AgreementOnly(m MatchRef) bool { return m.Format == league.FormatDACH2027 }

func (w TimeWindow) holds(t time.Time) bool { return !t.Before(w.From) && t.Before(w.To) }

// reportDeadline is when a dach2027 regular match's date must be agreed: the
// end of its window's reporting day in German time, by default the window's
// seventh day.
func reportDeadline(m MatchRef) *time.Time {
	w := ScheduleWindow(m)
	if w == nil || !AgreementOnly(m) {
		return nil
	}
	day := w.From.AddDate(0, 0, 6)
	if m.MatchdayReportBy != nil {
		if d, err := time.ParseInLocation(time.DateOnly, *m.MatchdayReportBy, scheduleZone); err == nil {
			day = d
		}
	}
	by := day.AddDate(0, 0, 1)
	return &by
}

// Postponed is whether a dach2027 regular match, unplayed, can no longer be
// dated in its window, which leaves it the makeup week.
func Postponed(m MatchRef, now time.Time) bool {
	w := ScheduleWindow(m)
	return AgreementOnly(m) && w != nil && !m.HasResult && !m.IsLive && !w.To.After(now.Add(ScheduleLead))
}

// AwaitingRuling is whether a dach2027 regular match's reporting deadline
// passed without a date while its window still could take one: the league
// sets it (Ligakonzept §3.1).
func AwaitingRuling(m MatchRef, now time.Time) bool {
	by := reportDeadline(m)
	return by != nil && !m.HasResult && !m.IsLive && m.ScheduledAt == nil && !now.Before(*by) && !Postponed(m, now)
}

// matchRespondBy is the deadline of every proposal for a match with a window:
// five days before its matchday starts, or its reporting deadline in dach2027.
func matchRespondBy(m MatchRef) *time.Time {
	if AgreementOnly(m) {
		return reportDeadline(m)
	}
	w := ScheduleWindow(m)
	if w == nil {
		return nil
	}
	by := w.From.AddDate(0, 0, -5)
	return &by
}

// RespondBy is when a proposal to play at startsAt must be answered.
func RespondBy(m MatchRef, startsAt time.Time) time.Time {
	if AgreementOnly(m) {
		if w := ScheduleWindow(m); w != nil && w.holds(startsAt) {
			return *reportDeadline(m)
		}
		return startsAt.Add(-ScheduleLead)
	}
	if by := matchRespondBy(m); by != nil {
		return *by
	}
	return startsAt.Add(-ScheduleLead)
}

// answerTime is the least time a proposal leaves to answer it. Without
// binding by default, dach2027 needs none.
func answerTime(m MatchRef) time.Duration {
	if AgreementOnly(m) {
		return 0
	}
	return AnswerTime
}

func deadlineError(m MatchRef, start time.Time) error {
	if w := ScheduleWindow(m); AgreementOnly(m) && w != nil && w.holds(start) {
		return ErrReportDeadline
	}
	return ErrDeadlinePassed
}

func fixedSoon(m MatchRef, now time.Time) bool {
	if m.ScheduledAt == nil {
		return false
	}
	at, err := time.Parse(time.RFC3339, *m.ScheduledAt)
	if err != nil {
		return false
	}
	// A date that passed unplayed doesn't hold a postponed match.
	if Postponed(m, now) && !at.After(now) {
		return false
	}
	return at.Before(now.Add(ScheduleLead))
}

// makeupWeeks are the makeup weeks of a dach2027 match's season, from the
// first day's start to the last day's end in German time.
func makeupWeeks(ctx context.Context, q querier, m MatchRef) ([]TimeWindow, error) {
	if !AgreementOnly(m) || ScheduleWindow(m) == nil {
		return nil, nil
	}
	ranges, err := seasonMakeups(ctx, q, m.SeasonID)
	if err != nil {
		return nil, err
	}
	var out []TimeWindow
	for _, r := range ranges {
		from, err1 := time.ParseInLocation(time.DateOnly, r[0], scheduleZone)
		to, err2 := time.ParseInLocation(time.DateOnly, r[1], scheduleZone)
		if err1 == nil && err2 == nil {
			out = append(out, TimeWindow{from, to.AddDate(0, 0, 1)})
		}
	}
	return out, nil
}

// makeupFor is the first makeup week after the match's window.
func makeupFor(m MatchRef, weeks []TimeWindow) *TimeWindow {
	w := ScheduleWindow(m)
	if w == nil || !AgreementOnly(m) {
		return nil
	}
	var best *TimeWindow
	for i := range weeks {
		if !weeks[i].From.Before(w.To) && (best == nil || weeks[i].From.Before(best.From)) {
			best = &weeks[i]
		}
	}
	return best
}

// MakeupWeek is the makeup week a postponed match is left with; nil for any
// other match, and without one in the season's calendar.
func (s *Store) MakeupWeek(ctx context.Context, m MatchRef, now time.Time) (*TimeWindow, error) {
	if !Postponed(m, now) {
		return nil, nil
	}
	weeks, err := makeupWeeks(ctx, s.db, m)
	return makeupFor(m, weeks), err
}

// checkDate is whether start fits the match's window, or as a postponed
// match the makeup week.
func checkDate(m MatchRef, start, now time.Time, weeks []TimeWindow) error {
	w := ScheduleWindow(m)
	if w == nil || w.holds(start) {
		return nil
	}
	if mk := makeupFor(m, weeks); mk != nil && mk.holds(start) {
		if Postponed(m, now) {
			return nil
		}
		return ErrMakeupNotAllowed
	}
	return ErrOutsideWindow
}

// CanPropose is whether the team, with pending proposals of its own open,
// may propose some date for the match now; weeks are the season's makeup
// weeks (MatchSchedule).
func CanPropose(m MatchRef, now time.Time, pending int, weeks []TimeWindow) bool {
	if m.HasResult || m.IsLive || fixedSoon(m, now) || pending >= MaxPendingProposals {
		return false
	}
	w := ScheduleWindow(m)
	if w == nil {
		return true
	}
	if now.Before(RespondBy(m, w.From).Add(-answerTime(m))) && w.To.After(now.Add(ScheduleLead)) {
		return true
	}
	mk := makeupFor(m, weeks)
	return mk != nil && Postponed(m, now) && mk.To.After(now.Add(ScheduleLead))
}

func checkProposal(m MatchRef, start, now time.Time, weeks []TimeWindow) error {
	switch {
	case m.HasResult || m.IsLive:
		return ErrMatchPlayed
	case fixedSoon(m, now):
		return ErrMatchFixed
	}
	if err := checkDate(m, start, now, weeks); err != nil {
		return err
	}
	switch {
	case start.Before(now.Add(ScheduleLead)):
		return ErrTooSoon
	case !now.Before(RespondBy(m, start).Add(-answerTime(m))):
		return deadlineError(m, start)
	}
	return nil
}

// refresh reloads what may have changed about a match since m was read.
func refresh(ctx context.Context, tx *sql.Tx, m *MatchRef) error {
	err := tx.QueryRowContext(ctx, `SELECT m.season_id, m.scheduled_at, m.has_result, m.is_live, m.stage, md.date_from, md.date_to, `+matchFormatColumns+`
		FROM matches m LEFT JOIN matchdays md ON md.id = m.matchday_id WHERE m.id = ?`, m.ID).
		Scan(&m.SeasonID, &m.ScheduledAt, &m.HasResult, &m.IsLive, &m.Stage, &m.MatchdayFrom, &m.MatchdayTo, &m.Format, &m.MatchdayReportBy)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoMatch
	}
	return err
}

// supersedeProposals ends the pending proposals of the matches in where once
// an admin changes a date or matchday they were made against, so none of them
// can overwrite the admin's change by default.
func supersedeProposals(ctx context.Context, tx *sql.Tx, where string, args ...any) error {
	_, err := tx.ExecContext(ctx, `UPDATE schedule_proposals SET status = 'superseded', decided_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
		WHERE status = 'pending' AND match_id IN (SELECT m.id FROM matches m WHERE `+where+`)`, args...)
	return err
}

// matchTarget is a match as audit entries name it, e.g. "Saison 2, Spieltag
// 3: Team A – Team B".
func matchTarget(ctx context.Context, q querier, matchID int64) (string, error) {
	var season, stage, a, b string
	var no *int
	err := q.QueryRowContext(ctx, `SELECT s.name, m.stage, md.no, ta.name, tb.name FROM matches m
		JOIN seasons s ON s.id = m.season_id LEFT JOIN matchdays md ON md.id = m.matchday_id
		JOIN teams ta ON ta.id = m.team_a JOIN teams tb ON tb.id = m.team_b WHERE m.id = ?`, matchID).Scan(&season, &stage, &no, &a, &b)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoMatch
	}
	if err != nil {
		return "", err
	}
	where := stageNames[stage]
	if no != nil {
		where = "Spieltag " + strconv.Itoa(*no)
	}
	return season + ", " + where + ": " + a + " – " + b, nil
}

func auditSchedule(ctx context.Context, tx *sql.Tx, by *int64, action string, matchID int64, team, startsAt string) error {
	target, err := matchTarget(ctx, tx, matchID)
	if err != nil {
		return err
	}
	return audit(ctx, tx, by, action, target, map[string]any{"team": team, "startsAt": startsAt})
}

func (m MatchRef) teamName(id int64) string {
	if id == m.TeamA.ID {
		return m.TeamA.Name
	}
	return m.TeamB.Name
}

func (m MatchRef) opponentOf(id int64) int64 {
	if id == m.TeamA.ID {
		return m.TeamB.ID
	}
	return m.TeamA.ID
}

func pendingOf(ctx context.Context, q querier, matchID, teamID int64) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM schedule_proposals WHERE match_id = ? AND team_id = ? AND status = 'pending'",
		matchID, teamID).Scan(&n)
	return n, err
}

// ProposeDate has the team propose to play the match at startsAt.
func (s *Store) ProposeDate(ctx context.Context, teamID int64, m MatchRef, startsAt time.Time, by *int64, now time.Time) (int64, error) {
	var id int64
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		if err := refresh(ctx, tx, &m); err != nil {
			return err
		}
		weeks, err := makeupWeeks(ctx, tx, m)
		if err != nil {
			return err
		}
		if err := checkProposal(m, startsAt, now, weeks); err != nil {
			return err
		}
		n, err := pendingOf(ctx, tx, m.ID, teamID)
		if err != nil {
			return err
		}
		if n >= MaxPendingProposals {
			return ErrTooManyProposals
		}
		if err := checkDayFree(ctx, tx, m.ID, startsAt); err != nil {
			return err
		}
		start := stamp(startsAt)
		if err := tx.QueryRowContext(ctx, `INSERT INTO schedule_proposals (match_id, team_id, starts_at, respond_by, created_at, created_by)
			VALUES (?, ?, ?, ?, ?, ?) RETURNING id`, m.ID, teamID, start, stamp(RespondBy(m, startsAt)), stamp(now), by).Scan(&id); err != nil {
			return err
		}
		return auditSchedule(ctx, tx, by, "schedule.propose", m.ID, m.teamName(teamID), start)
	})
	return id, err
}

type proposalRow struct {
	teamID              int64
	startsAt, respondBy string
	status              string
}

func proposalOf(ctx context.Context, tx *sql.Tx, matchID, id int64) (proposalRow, error) {
	var p proposalRow
	err := tx.QueryRowContext(ctx, "SELECT team_id, starts_at, respond_by, status FROM schedule_proposals WHERE id = ? AND match_id = ?", id, matchID).
		Scan(&p.teamID, &p.startsAt, &p.respondBy, &p.status)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNoProposal
	}
	return p, err
}

func decide(ctx context.Context, tx *sql.Tx, id int64, status string, byDefault bool, by *int64, now time.Time) error {
	_, err := tx.ExecContext(ctx, "UPDATE schedule_proposals SET status = ?, by_default = ?, decided_at = ?, decided_by = ? WHERE id = ?",
		status, byDefault, stamp(now), by, id)
	return err
}

// fix makes a proposal the match's date, superseding the match's other
// pending proposals.
func fix(ctx context.Context, tx *sql.Tx, matchID, id int64, startsAt string, byDefault bool, by *int64, now time.Time) error {
	if byDefault {
		f, err := matchCompetitionFormat(ctx, tx, matchID)
		if err != nil {
			return err
		}
		if f == league.FormatDACH2027 {
			return errNoDefaultBinding
		}
	}
	if err := decide(ctx, tx, id, "accepted", byDefault, by, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE schedule_proposals SET status = 'superseded', decided_at = ?, decided_by = ?
		WHERE match_id = ? AND status = 'pending'`, stamp(now), by, matchID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE matches SET scheduled_at = ?, edited_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now') WHERE id = ?",
		startsAt, matchID)
	return err
}

// AnswerProposal has the team accept or decline the other team's proposal.
// Accepting sets the match's date.
func (s *Store) AnswerProposal(ctx context.Context, teamID int64, m MatchRef, id int64, accept bool, by *int64, now time.Time) error {
	write := s.writeAuth
	if accept {
		write = s.Write
	}
	return write(ctx, func(tx *sql.Tx) error {
		if err := refresh(ctx, tx, &m); err != nil {
			return err
		}
		p, err := proposalOf(ctx, tx, m.ID, id)
		if err != nil {
			return err
		}
		start, err := time.Parse(time.RFC3339, p.startsAt)
		if err != nil {
			return err
		}
		weeks, err := makeupWeeks(ctx, tx, m)
		if err != nil {
			return err
		}
		switch {
		case p.teamID == teamID:
			return ErrOwnProposal
		case p.status != "pending":
			return ErrNotPending
		case m.HasResult || m.IsLive:
			return ErrMatchPlayed
		}
		if err := checkDate(m, start, now, weeks); err != nil {
			return err
		}
		if !now.Before(RespondBy(m, start)) {
			return deadlineError(m, start)
		}
		action := "schedule.decline"
		if accept {
			if err := checkDayFree(ctx, tx, m.ID, start); err != nil {
				return err
			}
			action = "schedule.accept"
			err = fix(ctx, tx, m.ID, id, p.startsAt, false, by, now)
		} else {
			err = decide(ctx, tx, id, "declined", false, by, now)
		}
		if err != nil {
			return err
		}
		return auditSchedule(ctx, tx, by, action, m.ID, m.teamName(teamID), p.startsAt)
	})
}

// WithdrawProposal takes back the team's own pending proposal.
func (s *Store) WithdrawProposal(ctx context.Context, teamID int64, m MatchRef, id int64, by *int64, now time.Time) error {
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		p, err := proposalOf(ctx, tx, m.ID, id)
		if err != nil {
			return err
		}
		switch {
		case p.teamID != teamID:
			return ErrNotProposer
		case p.status != "pending":
			return ErrNotPending
		}
		if err := decide(ctx, tx, id, "withdrawn", false, by, now); err != nil {
			return err
		}
		return auditSchedule(ctx, tx, by, "schedule.withdraw", m.ID, m.teamName(teamID), p.startsAt)
	})
}

// BindDueProposals makes proposals nobody answered by their deadline binding
// (§2.5 (1)): per match, the earliest made of those due is accepted, the
// others are superseded. Due proposals of a match that was played, or whose
// date has passed, are superseded too. A dach2027 match's due proposals lapse
// (superseded, audited as schedule.lapse) instead of binding. It returns how
// many matches got a date.
func (s *Store) BindDueProposals(ctx context.Context, now time.Time) (int, error) {
	ids, err := s.bindDue(ctx, 0, now)
	return len(ids), err
}

// BindDueProposalMatches is BindDueProposals returning the matches that got a date.
func (s *Store) BindDueProposalMatches(ctx context.Context, now time.Time) ([]int64, error) {
	return s.bindDue(ctx, 0, now)
}

// BindDueProposalsFor is BindDueProposals for one match.
func (s *Store) BindDueProposalsFor(ctx context.Context, matchID int64, now time.Time) (int, error) {
	ids, err := s.bindDue(ctx, matchID, now)
	return len(ids), err
}

const dueProposals = `SELECT DISTINCT match_id FROM schedule_proposals WHERE status = 'pending' AND respond_by <= ?1 AND (?2 = 0 OR match_id = ?2)`

func (s *Store) bindDue(ctx context.Context, matchID int64, now time.Time) ([]int64, error) {
	var due bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS ("+dueProposals+")", stamp(now), matchID).Scan(&due); err != nil || !due {
		return nil, err
	}
	var bound []int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, dueProposals, stamp(now), matchID)
		if err != nil {
			return err
		}
		var matches []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			matches = append(matches, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range matches {
			ok, err := bindMatch(ctx, tx, id, now)
			if err != nil {
				return err
			}
			if ok {
				bound = append(bound, id)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return bound, nil
}

// bindMatch judges the match's pending proposals by its current matchday,
// which may have moved since they were made: ones that no longer fit are
// superseded, and the earliest made of those now due is bound, or in
// dach2027 every one due lapses.
func bindMatch(ctx context.Context, tx *sql.Tx, matchID int64, now time.Time) (bool, error) {
	m := MatchRef{ID: matchID}
	if err := refresh(ctx, tx, &m); err != nil {
		return false, err
	}
	weeks, err := makeupWeeks(ctx, tx, m)
	if err != nil {
		return false, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT p.id, p.starts_at, t.name FROM schedule_proposals p JOIN teams t ON t.id = p.team_id
		WHERE p.match_id = ? AND p.status = 'pending' ORDER BY p.created_at, p.id`, matchID)
	if err != nil {
		return false, err
	}
	type pending struct {
		id          int64
		start, team string
	}
	var list []pending
	for rows.Next() {
		var p pending
		if err := rows.Scan(&p.id, &p.start, &p.team); err != nil {
			rows.Close()
			return false, err
		}
		list = append(list, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	var misfits []int64
	var lapsed []pending
	for _, p := range list {
		start, err := time.Parse(time.RFC3339, p.start)
		if err != nil {
			return false, err
		}
		if m.HasResult || m.IsLive || !start.After(now) || checkDate(m, start, now, weeks) != nil {
			misfits = append(misfits, p.id)
			continue
		}
		if !now.Before(RespondBy(m, start)) {
			if AgreementOnly(m) {
				lapsed = append(lapsed, p)
				continue
			}
			if err := fix(ctx, tx, matchID, p.id, p.start, true, nil, now); err != nil {
				return false, err
			}
			return true, auditSchedule(ctx, tx, nil, "schedule.default", matchID, p.team, p.start)
		}
	}
	for _, p := range lapsed {
		misfits = append(misfits, p.id)
		if err := auditSchedule(ctx, tx, nil, "schedule.lapse", matchID, p.team, p.start); err != nil {
			return false, err
		}
	}
	for _, id := range misfits {
		if _, err := tx.ExecContext(ctx, "UPDATE schedule_proposals SET status = 'superseded', decided_at = ? WHERE id = ?", stamp(now), id); err != nil {
			return false, err
		}
	}
	return false, nil
}

type ScheduleProposal struct {
	ID        int64
	TeamID    int64
	StartsAt  string
	RespondBy string
	Status    string
	ByDefault bool
	CreatedAt string
	// The account's name; nil once it is gone.
	CreatedBy *string
	DecidedAt *string
}

type ScheduleSlot struct {
	ID               int64
	StartsAt, EndsAt string
	Note             *string
}

// BusyMatch is another dated match of one of the two teams.
type BusyMatch struct {
	ID           int64
	Stage        string
	MatchdayNo   *int
	TeamA, TeamB string
	ScheduledAt  string
}

// MatchSchedule is what a team sees while it looks for a match's date.
type MatchSchedule struct {
	Window *TimeWindow
	// Nil for a match without a window, whose proposals each have their own.
	RespondBy  *time.Time
	CanPropose bool
	// dach2027 (provisional): no proposal binds by default; a postponed
	// match may be dated in Makeup; AwaitingRuling as AwaitingRuling says.
	AgreementOnly  bool
	Postponed      bool
	Makeup         *TimeWindow
	AwaitingRuling bool
	Proposals      []ScheduleProposal
	OwnSlots       []ScheduleSlot
	OpponentSlots  []ScheduleSlot
	Busy           []BusyMatch
	League         LeagueSlots
}

// LeagueProposal is a date another match's teams are still talking about.
type LeagueProposal struct {
	MatchID      int64
	Stage        string
	MatchdayNo   *int
	TeamA, TeamB string
	StartsAt     string
}

// StreamerSlot is when a streamer said they can stream. Streamer is nil for
// one without a public profile, who isn't named to managers.
type StreamerSlot struct {
	Streamer         *string
	StartsAt, EndsAt string
}

// LeagueSlots is what the whole league has in a period: the season's dated
// matches of every division, the dates other matches have proposed, and when
// streamers can.
type LeagueSlots struct {
	// The season's limit of matches on a day; 0 is none.
	PerDay    int
	Matches   []BusyMatch
	Proposals []LeagueProposal
	Streamers []StreamerSlot
}

func leagueSlots(ctx context.Context, q querier, matchID int64, from, to time.Time) (LeagueSlots, error) {
	l := LeagueSlots{Matches: []BusyMatch{}, Proposals: []LeagueProposal{}, Streamers: []StreamerSlot{}}
	var err error
	if l.PerDay, err = matchesPerDay(ctx, q, matchID); err != nil {
		return l, err
	}
	matches, err := q.QueryContext(ctx, `SELECT o.id, o.stage, md.no, ta.name, tb.name, o.scheduled_at
		FROM matches o JOIN matches m ON m.id = ?1 AND o.season_id = m.season_id
		LEFT JOIN matchdays md ON md.id = o.matchday_id JOIN teams ta ON ta.id = o.team_a JOIN teams tb ON tb.id = o.team_b
		WHERE o.id <> ?1 AND o.scheduled_at >= ?2 AND o.scheduled_at < ?3
		ORDER BY o.scheduled_at, o.id`, matchID, stamp(from), stamp(to))
	if err != nil {
		return l, err
	}
	defer matches.Close()
	for matches.Next() {
		var b BusyMatch
		if err := matches.Scan(&b.ID, &b.Stage, &b.MatchdayNo, &b.TeamA, &b.TeamB, &b.ScheduledAt); err != nil {
			return l, err
		}
		l.Matches = append(l.Matches, b)
	}
	if err := matches.Err(); err != nil {
		return l, err
	}
	proposals, err := q.QueryContext(ctx, `SELECT DISTINCT o.id, o.stage, md.no, ta.name, tb.name, p.starts_at
		FROM schedule_proposals p JOIN matches o ON o.id = p.match_id JOIN matches m ON m.id = ?1 AND o.season_id = m.season_id
		LEFT JOIN matchdays md ON md.id = o.matchday_id JOIN teams ta ON ta.id = o.team_a JOIN teams tb ON tb.id = o.team_b
		WHERE o.id <> ?1 AND p.status = 'pending' AND p.starts_at >= ?2 AND p.starts_at < ?3
		ORDER BY p.starts_at, o.id`, matchID, stamp(from), stamp(to))
	if err != nil {
		return l, err
	}
	defer proposals.Close()
	for proposals.Next() {
		var p LeagueProposal
		if err := proposals.Scan(&p.MatchID, &p.Stage, &p.MatchdayNo, &p.TeamA, &p.TeamB, &p.StartsAt); err != nil {
			return l, err
		}
		l.Proposals = append(l.Proposals, p)
	}
	if err := proposals.Err(); err != nil {
		return l, err
	}
	streamers, err := q.QueryContext(ctx, `SELECT CASE WHEN st.public THEN st.name END, sl.starts_at, sl.ends_at FROM streamer_slots sl
		JOIN streamers st ON st.id = sl.streamer_id
		WHERE sl.ends_at > ?1 AND sl.starts_at < ?2 ORDER BY sl.starts_at, st.name COLLATE NOCASE LIMIT 200`, stamp(from), stamp(to))
	if err != nil {
		return l, err
	}
	defer streamers.Close()
	for streamers.Next() {
		var sl StreamerSlot
		if err := streamers.Scan(&sl.Streamer, &sl.StartsAt, &sl.EndsAt); err != nil {
			return l, err
		}
		l.Streamers = append(l.Streamers, sl)
	}
	return l, streamers.Err()
}

func (s *Store) MatchSchedule(ctx context.Context, teamID int64, m MatchRef, now time.Time) (*MatchSchedule, error) {
	d := &MatchSchedule{Window: ScheduleWindow(m), RespondBy: matchRespondBy(m), Proposals: []ScheduleProposal{}, Busy: []BusyMatch{},
		AgreementOnly: AgreementOnly(m), Postponed: Postponed(m, now), AwaitingRuling: AwaitingRuling(m, now)}
	pending, err := pendingOf(ctx, s.db, m.ID, teamID)
	if err != nil {
		return nil, err
	}
	weeks, err := makeupWeeks(ctx, s.db, m)
	if err != nil {
		return nil, err
	}
	d.CanPropose = CanPropose(m, now, pending, weeks)
	if d.Postponed {
		d.RespondBy = nil
		d.Makeup = makeupFor(m, weeks)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT p.id, p.team_id, p.starts_at, p.respond_by, p.status, p.by_default, p.created_at,
		nullif(a.name, ''), p.decided_at
		FROM schedule_proposals p LEFT JOIN accounts a ON a.id = p.created_by
		WHERE p.match_id = ? ORDER BY p.created_at DESC, p.id DESC`, m.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p ScheduleProposal
		if err := rows.Scan(&p.ID, &p.TeamID, &p.StartsAt, &p.RespondBy, &p.Status, &p.ByDefault, &p.CreatedAt, &p.CreatedBy, &p.DecidedAt); err != nil {
			return nil, err
		}
		d.Proposals = append(d.Proposals, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	from, to := now, now.AddDate(0, 0, knockoutSlotDays)
	switch {
	case d.Makeup != nil:
		from, to = d.Makeup.From, d.Makeup.To
	case d.Window != nil:
		from, to = d.Window.From, d.Window.To
	}
	if from.Before(now) {
		from = now
	}
	if d.OwnSlots, err = slots(ctx, s.db, teamID, from, to); err != nil {
		return nil, err
	}
	if d.OpponentSlots, err = slots(ctx, s.db, m.opponentOf(teamID), from, to); err != nil {
		return nil, err
	}
	busy, err := s.db.QueryContext(ctx, `SELECT m.id, m.stage, md.no, ta.name, tb.name, m.scheduled_at FROM matches m
		LEFT JOIN matchdays md ON md.id = m.matchday_id JOIN teams ta ON ta.id = m.team_a JOIN teams tb ON tb.id = m.team_b
		WHERE m.id <> ?1 AND (m.team_a IN (?2, ?3) OR m.team_b IN (?2, ?3)) AND m.scheduled_at >= ?4 AND m.scheduled_at < ?5
		ORDER BY m.scheduled_at, m.id`, m.ID, m.TeamA.ID, m.TeamB.ID, stamp(from), stamp(to))
	if err != nil {
		return nil, err
	}
	defer busy.Close()
	for busy.Next() {
		var b BusyMatch
		if err := busy.Scan(&b.ID, &b.Stage, &b.MatchdayNo, &b.TeamA, &b.TeamB, &b.ScheduledAt); err != nil {
			return nil, err
		}
		d.Busy = append(d.Busy, b)
	}
	if err := busy.Err(); err != nil {
		return nil, err
	}
	d.League, err = leagueSlots(ctx, s.db, m.ID, from, to)
	return d, err
}

// slots are the team's slots that overlap from–to.
func slots(ctx context.Context, q querier, teamID int64, from, to time.Time) ([]ScheduleSlot, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, starts_at, ends_at, note FROM schedule_slots
		WHERE team_id = ? AND ends_at > ? AND starts_at < ? ORDER BY starts_at, id`, teamID, stamp(from), stamp(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScheduleSlot{}
	for rows.Next() {
		var sl ScheduleSlot
		if err := rows.Scan(&sl.ID, &sl.StartsAt, &sl.EndsAt, &sl.Note); err != nil {
			return nil, err
		}
		out = append(out, sl)
	}
	return out, rows.Err()
}

// TeamSlots are the team's slots that haven't ended.
func (s *Store) TeamSlots(ctx context.Context, teamID int64, now time.Time) ([]ScheduleSlot, error) {
	return slots(ctx, s.db, teamID, now, time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC))
}

func teamName(ctx context.Context, q querier, id int64) (string, error) {
	var name string
	err := q.QueryRowContext(ctx, "SELECT name FROM teams WHERE id = ?", id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoTeam
	}
	return name, err
}

func (s *Store) CreateSlot(ctx context.Context, teamID int64, start, end time.Time, note *string, by *int64, now time.Time) (int64, error) {
	switch {
	case !start.After(now):
		return 0, ErrSlotPast
	case end.Sub(start) > MaxSlotLength:
		return 0, ErrSlotTooLong
	}
	var id int64
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		name, err := teamName(ctx, tx, teamID)
		if err != nil {
			return err
		}
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM schedule_slots WHERE team_id = ? AND ends_at > ?", teamID, stamp(now)).Scan(&n); err != nil {
			return err
		}
		if n >= MaxSlots {
			return ErrTooManySlots
		}
		if err := tx.QueryRowContext(ctx, `INSERT INTO schedule_slots (team_id, starts_at, ends_at, note, created_at, created_by)
			VALUES (?, ?, ?, ?, ?, ?) RETURNING id`, teamID, stamp(start), stamp(end), note, stamp(now), by).Scan(&id); err != nil {
			return err
		}
		return audit(ctx, tx, by, "schedule.slot_create", name, map[string]any{"startsAt": stamp(start), "endsAt": stamp(end)})
	})
	return id, err
}

func (s *Store) DeleteSlot(ctx context.Context, teamID, id int64, by *int64) error {
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		name, err := teamName(ctx, tx, teamID)
		if err != nil {
			return err
		}
		var start, end string
		err = tx.QueryRowContext(ctx, "DELETE FROM schedule_slots WHERE id = ? AND team_id = ? RETURNING starts_at, ends_at", id, teamID).Scan(&start, &end)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoSlot
		}
		if err != nil {
			return err
		}
		return audit(ctx, tx, by, "schedule.slot_delete", name, map[string]any{"startsAt": start, "endsAt": end})
	})
}

// TeamScheduleMatch is one of a team's matches with its open proposals.
type TeamScheduleMatch struct {
	MatchRef
	PendingOwn, PendingOpponent int
}

// TeamSchedule lists the team's matches in a season by date, undated last.
func (s *Store) TeamSchedule(ctx context.Context, teamID, seasonID int64) ([]TeamScheduleMatch, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT m.id, m.season_id, m.stage, md.no, md.date_from, md.date_to,
		       ta.id, ta.slug, ta.name, tb.id, tb.slug, tb.name,
		       m.scheduled_at, m.published, m.has_result, m.is_live, `+matchFormatColumns+`,
		       (SELECT count(*) FROM schedule_proposals p WHERE p.match_id = m.id AND p.status = 'pending' AND p.team_id = ?1),
		       (SELECT count(*) FROM schedule_proposals p WHERE p.match_id = m.id AND p.status = 'pending' AND p.team_id <> ?1)
		FROM matches m
		LEFT JOIN matchdays md ON md.id = m.matchday_id
		JOIN teams ta ON ta.id = m.team_a
		JOIN teams tb ON tb.id = m.team_b
		WHERE m.season_id = ?2 AND ?1 IN (m.team_a, m.team_b)
		ORDER BY coalesce(m.scheduled_at, md.date_from) IS NULL, coalesce(m.scheduled_at, md.date_from), m.id`, teamID, seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TeamScheduleMatch{}
	for rows.Next() {
		var m TeamScheduleMatch
		if err := rows.Scan(&m.ID, &m.SeasonID, &m.Stage, &m.MatchdayNo, &m.MatchdayFrom, &m.MatchdayTo,
			&m.TeamA.ID, &m.TeamA.Slug, &m.TeamA.Name, &m.TeamB.ID, &m.TeamB.Slug, &m.TeamB.Name,
			&m.ScheduledAt, &m.Published, &m.HasResult, &m.IsLive, &m.Format, &m.MatchdayReportBy, &m.PendingOwn, &m.PendingOpponent); err != nil {
			return nil, err
		}
		m.IsA = m.TeamA.ID == teamID
		out = append(out, m)
	}
	return out, rows.Err()
}
