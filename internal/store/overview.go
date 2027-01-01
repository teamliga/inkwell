package store

import (
	"context"
	"time"

	"inkwell/internal/draft"
	"inkwell/internal/league"
	"inkwell/internal/roster"
)

// The admin overview (/admin): what still needs doing, so an admin doesn't have
// to look through every section to find it.

// MinRoster and MaxRoster bound a team's playing members (Regelwerk §1.0:
// 5–8, and at most 10 people with manager and captain).
const (
	MinRoster = 5
	MaxRoster = 8
)

// minRosterOf is the fewest players a team registers in a season of format f.
func minRosterOf(f league.CompetitionFormat) int {
	if f == league.FormatDACH2027 {
		return roster.DACH2027.MinPlayers
	}
	return MinRoster
}

// Named is a team or player as the overview lists it.
type Named struct {
	ID   int64
	Slug string
	Name string
}

// ShortRoster is a team whose roster is below its season's minimum.
type ShortRoster struct {
	Named
	Players int
}

// Overview is the overview's to-do lists. The season ones are for seasonID
// and empty when it is 0.
type Overview struct {
	// Teams entered in the season without a logo.
	TeamsWithoutLogo []Named
	// Teams entered in the season with fewer than MinRoster on the roster.
	ShortRosters []ShortRoster
	MinRoster    int
	// The season keeps dach2027 rosters.
	DACH bool
	// Numbers of the season's matchdays that lack a start or end date.
	MatchdaysWithoutDates []int
	// Matches whose time or matchday is past without a result, not running.
	ResultsMissing []OpenMatch
	// Matches with a result that isn't public yet.
	Unpublished []OpenMatch
	// Contact messages not handled yet, oldest first (all seasons).
	OpenMessages []OpenMessage
	// Qualifier registrations waiting for a decision, oldest first.
	PendingRegistrations []PendingRegistration
	// Duels with an open dispute, oldest first.
	DisputedResults []DisputedResult
}

// DisputedResult is a duel whose result Team disputes until an admin closes
// the dispute in the room.
type DisputedResult struct {
	OpenMatch
	Team string
}

type PendingRegistration struct {
	ID         int64
	TeamName   string
	Tournament string
}

type OpenMessage struct {
	ID          int64
	Name, Topic string
}

// OpenMatch is a match on one of the overview's lists. Matchday is 0 for a
// knockout or relegation match, whose Stage says which it is.
type OpenMatch struct {
	ID           int64
	TeamA, TeamB string
	Matchday     int
	Stage        string
}

func (s *Store) Overview(ctx context.Context, seasonID int64, now time.Time) (Overview, error) {
	o := Overview{[]Named{}, []ShortRoster{}, MinRoster, false, []int{}, []OpenMatch{}, []OpenMatch{}, []OpenMessage{}, []PendingRegistration{}, []DisputedResult{}}
	msgs, err := s.db.QueryContext(ctx, "SELECT id, name, topic FROM contact_messages WHERE handled_at IS NULL ORDER BY created_at, id")
	if err != nil {
		return o, err
	}
	defer msgs.Close()
	for msgs.Next() {
		var m OpenMessage
		if err := msgs.Scan(&m.ID, &m.Name, &m.Topic); err != nil {
			return o, err
		}
		o.OpenMessages = append(o.OpenMessages, m)
	}
	if err := msgs.Err(); err != nil {
		return o, err
	}
	regs, err := s.db.QueryContext(ctx, `SELECT r.id, r.team_name, t.name FROM quali_registrations r JOIN tournaments t ON t.id = r.tournament_id
		WHERE r.status = 'pending' ORDER BY r.created_at, r.id`)
	if err != nil {
		return o, err
	}
	defer regs.Close()
	for regs.Next() {
		var r PendingRegistration
		if err := regs.Scan(&r.ID, &r.TeamName, &r.Tournament); err != nil {
			return o, err
		}
		o.PendingRegistrations = append(o.PendingRegistrations, r)
	}
	if err := regs.Err(); err != nil {
		return o, err
	}
	if seasonID == 0 {
		return o, nil
	}
	format, err := seasonCompetitionFormat(ctx, s.db, seasonID)
	if err != nil {
		return o, err
	}
	o.MinRoster, o.DACH = minRosterOf(format), format == league.FormatDACH2027
	if o.TeamsWithoutLogo, err = named(ctx, s.db, `
		SELECT t.id, t.slug, t.name FROM season_teams st JOIN teams t ON t.id = st.team_id
		WHERE st.season_id = ? AND t.logo_path IS NULL
		ORDER BY st.division, t.sort_order, lower(t.name)`, seasonID); err != nil {
		return o, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT t.id, t.slug, t.name,
		       (SELECT count(*) FROM `+seasonRosters+` r WHERE r.season_id = st.season_id AND r.team_id = t.id) AS n
		FROM season_teams st JOIN teams t ON t.id = st.team_id
		WHERE st.season_id = ? AND n < ?
		ORDER BY st.division, t.sort_order, lower(t.name)`, seasonID, o.MinRoster)
	if err != nil {
		return o, err
	}
	defer rows.Close()
	for rows.Next() {
		var r ShortRoster
		if err := rows.Scan(&r.ID, &r.Slug, &r.Name, &r.Players); err != nil {
			return o, err
		}
		o.ShortRosters = append(o.ShortRosters, r)
	}
	if err := rows.Err(); err != nil {
		return o, err
	}
	md, err := s.db.QueryContext(ctx, `
		SELECT no FROM matchdays WHERE season_id = ? AND (date_from IS NULL OR date_to IS NULL) ORDER BY no`, seasonID)
	if err != nil {
		return o, err
	}
	defer md.Close()
	for md.Next() {
		var no int
		if err := md.Scan(&no); err != nil {
			return o, err
		}
		o.MatchdaysWithoutDates = append(o.MatchdaysWithoutDates, no)
	}
	if err := md.Err(); err != nil {
		return o, err
	}
	// A matchday's last day counts as past only once it is over in Germany.
	today := now.In(berlin).Format(time.DateOnly)
	if o.ResultsMissing, err = openMatches(ctx, s.db, `m.season_id = ?1 AND NOT m.has_result AND NOT m.is_live AND (
		(m.scheduled_at IS NOT NULL AND julianday(m.scheduled_at) < julianday(?2)) OR
		(m.scheduled_at IS NULL AND md.date_to < ?3))`, seasonID, now.UTC().Format(time.RFC3339), today); err != nil {
		return o, err
	}
	if o.Unpublished, err = openMatches(ctx, s.db, "m.season_id = ?1 AND m.has_result AND NOT m.published", seasonID); err != nil {
		return o, err
	}
	o.DisputedResults, err = disputedResults(ctx, s.db, seasonID)
	return o, err
}

// disputedResults mirrors draft.DuelState.Disputed: a dispute stands until
// the room's next dispute_closed, no_show_void or reset.
func disputedResults(ctx context.Context, q querier, seasonID int64) ([]DisputedResult, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT m.id, ta.name, tb.name, coalesce(md.no, 0), m.stage, coalesce(t.name, '')
		FROM room_events e
		JOIN matches m ON m.id = e.match_id AND m.competition_format = 'dach2027'
		JOIN teams ta ON ta.id = m.team_a JOIN teams tb ON tb.id = m.team_b
		LEFT JOIN matchdays md ON md.id = m.matchday_id
		LEFT JOIN teams t ON t.id = e.team_id
		WHERE m.season_id = ?1 AND e.type = ?2 AND e.seq = (
			SELECT max(seq) FROM room_events WHERE match_id = e.match_id AND type IN (?2, ?3, ?4, ?5))
		ORDER BY e.created_at, m.id`, seasonID, draft.EvDispute, draft.EvDisputeClosed, draft.EvNoShowVoid, draft.EvReset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DisputedResult{}
	for rows.Next() {
		var d DisputedResult
		if err := rows.Scan(&d.ID, &d.TeamA, &d.TeamB, &d.Matchday, &d.Stage, &d.Team); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

var berlin = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		return time.UTC
	}
	return loc
}()

func openMatches(ctx context.Context, q querier, where string, args ...any) ([]OpenMatch, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT m.id, ta.name, tb.name, coalesce(md.no, 0), m.stage
		FROM matches m JOIN teams ta ON ta.id = m.team_a JOIN teams tb ON tb.id = m.team_b
		LEFT JOIN matchdays md ON md.id = m.matchday_id
		WHERE `+where+`
		ORDER BY coalesce(md.no, 1000), coalesce(m.scheduled_at, md.date_from), m.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpenMatch{}
	for rows.Next() {
		var m OpenMatch
		if err := rows.Scan(&m.ID, &m.TeamA, &m.TeamB, &m.Matchday, &m.Stage); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func named(ctx context.Context, q querier, query string, args ...any) ([]Named, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Named{}
	for rows.Next() {
		var n Named
		if err := rows.Scan(&n.ID, &n.Slug, &n.Name); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}
