package demo

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"

	"inkwell/internal/auth"
	"inkwell/internal/calendar"
	"inkwell/internal/cards"
	"inkwell/internal/league"
	"inkwell/internal/store"
)

// Everyone in the test groups logs in with this; the demo admin keeps the
// fixture's password. Public like the fixture's (testdata/demo/003_admin.sql).
const testerPassword = "inkwell-demo-tester"

const (
	adminEmail    = "admin@example.org"
	adminPassword = "inkwell-demo-admin"
)

// The fixture league's seasons and the weekday it was written for.
const (
	fixtureS1 = 1
	fixtureS2 = 2
)

var fixtureNow = time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC)

var berlin = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		panic(err)
	}
	return loc
}()

// The same league every time: only its dates follow the clock.
func newRand() *rand.Rand { return rand.New(rand.NewPCG(4, 2027)) }

type team struct {
	id       int64
	slug     string
	name     string
	division int
	strength int
	players  []int64
	manager  int64
}

type login struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Group    string `json:"group,omitempty"`
}

type world struct {
	ctx context.Context
	st  *store.Store
	now time.Time
	rng *rand.Rand

	admin  int64
	hash   string
	season int64
	// Weeks the adopted 2027 calendar is moved by to put now where the
	// scenario wants it.
	weeks int
	teams map[int64]*team
	// Legal decks by the set they are played with.
	decks  map[int][]deck
	logins []login
	test   [groupCount]Group
	league Group
}

func (w *world) exec(query string, args ...any) error {
	return w.st.Write(w.ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(w.ctx, query, args...); err != nil {
			return fmt.Errorf("%.60s…: %w", strings.TrimSpace(query), err)
		}
		return nil
	})
}

func (w *world) query(scan func(*sql.Rows) error, query string, args ...any) error {
	return w.st.Write(w.ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(w.ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := scan(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	})
}

func (w *world) id(query string, args ...any) (id int64, err error) {
	err = w.st.Write(w.ctx, func(tx *sql.Tx) error { return tx.QueryRowContext(w.ctx, query, args...).Scan(&id) })
	if err != nil {
		return 0, fmt.Errorf("%.60s…: %w", strings.TrimSpace(query), err)
	}
	return id, nil
}

func (w *world) ensureCards(src cards.Source) error {
	n, err := w.id("SELECT count(*) FROM cards")
	if err != nil || n > 0 {
		return err
	}
	if _, err := cards.Sync(w.ctx, w.st, src); err != nil {
		return err
	}
	// The fixture's few cards mustn't pass for a fresh catalogue.
	return w.exec("UPDATE meta SET value = 0 WHERE key = 'cards_synced_at'")
}

func monday(t time.Time) time.Time {
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return d.AddDate(0, 0, -(int(d.Weekday())+6)%7)
}

func weeksBetween(from, to time.Time) int { return int(to.Sub(from).Hours()) / (24 * 7) }

// anchor moves the 2027 calendar so that this week becomes the calendar's
// week of day.
func (w *world) anchor(day string) error {
	d, err := calendar.Day(day)
	if err != nil {
		return err
	}
	w.weeks = weeksBetween(monday(d), monday(w.now.In(berlin)))
	return nil
}

// plan is the 2027 calendar as moved, and later further years of it.
func (w *world) plan(moreWeeks int) calendar.Plan {
	days := 7 * (w.weeks + moreWeeks)
	p := calendar.DACH2027()
	p.Start = p.Start.AddDate(0, 0, days)
	for i := range p.Events {
		p.Events[i].From = p.Events[i].From.AddDate(0, 0, days)
		p.Events[i].To = p.Events[i].To.AddDate(0, 0, days)
	}
	return p
}

func (w *world) event(p calendar.Plan, k calendar.Kind) calendar.Event {
	return p.Events[slices.IndexFunc(p.Events, func(e calendar.Event) bool { return e.Kind == k })]
}

func at(day time.Time, hour, minute int) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, berlin).UTC()
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// Tables whose dates belong to today rather than to the seasons played.
var currentTables = []string{"calendar_events", "contest_entries", "contests", "judge_questions", "judge_tests",
	"recruit_applications", "recruit_links", "set_champs_events", "sponsors"}

// moveDates shifts every date in the fixture league: its seasons to before
// Season 4, what runs beside them to around now.
func (w *world) moveDates() error {
	columns := map[string][]string{}
	err := w.query(func(r *sql.Rows) error {
		var table, column string
		if err := r.Scan(&table, &column); err != nil {
			return err
		}
		columns[table] = append(columns[table], column)
		return nil
	}, `SELECT t.name, c.name FROM sqlite_master t, pragma_table_info(t.name) c
		WHERE t.type = 'table' AND t.name NOT LIKE 'sqlite_%' AND t.name NOT IN ('meta', 'sets', 'cards') AND c.type = 'TEXT'`)
	if err != nil {
		return err
	}
	current := weeksBetween(fixtureNow, monday(w.now))
	return w.st.Write(w.ctx, func(tx *sql.Tx) error {
		for table, names := range columns {
			weeks := w.weeks
			if slices.Contains(currentTables, table) {
				weeks = current
			}
			// All of a row at once: its dates may have to keep an order.
			var set, dated []string
			for _, c := range names {
				is := fmt.Sprintf(`(length("%[1]s") IN (10, 20) AND "%[1]s" GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]*' AND date("%[1]s") IS NOT NULL)`, c)
				set = append(set, fmt.Sprintf(`"%[1]s" = CASE WHEN NOT coalesce(%[2]s, 0) THEN "%[1]s" WHEN length("%[1]s") = 10 THEN date("%[1]s", ?1)
					ELSE strftime('%%Y-%%m-%%dT%%H:%%M:%%SZ', "%[1]s", ?1) END`, c, is))
				dated = append(dated, is)
			}
			q := fmt.Sprintf(`UPDATE "%s" SET %s WHERE %s`, table, strings.Join(set, ", "), strings.Join(dated, " OR "))
			if _, err := tx.ExecContext(w.ctx, q, fmt.Sprintf("%+d days", 7*weeks)); err != nil {
				return fmt.Errorf("dates of %s: %w", table, err)
			}
		}
		return nil
	})
}

// history turns the fixture league into Saison 2 and a finished Saison 3, and
// empties what belonged to its test accounts.
func (w *world) history() error {
	var err error
	if w.admin, err = w.id("SELECT id FROM accounts WHERE email = ?", adminEmail); err != nil {
		return err
	}
	w.logins = []login{{Email: adminEmail, Password: adminPassword}}
	w.league.Name = "Liga-Orga"
	if w.hash, err = auth.Hash(w.ctx, testerPassword); err != nil {
		return err
	}
	if err := w.moveDates(); err != nil {
		return err
	}
	for _, q := range []string{
		"UPDATE seasons SET name = CASE id WHEN 1 THEN 'Saison 2' ELSE 'Saison 3' END",
		"DELETE FROM schedule_proposals", "DELETE FROM match_chat", "DELETE FROM schedule_slots",
		"DELETE FROM judge_slots", "DELETE FROM streamer_slots", "DELETE FROM team_managers", "DELETE FROM onboarding_steps",
		"DELETE FROM quali_registrations", "DELETE FROM t_decks", "DELETE FROM t_roster", "DELETE FROM participants", "DELETE FROM tournaments",
		"DELETE FROM calendar_events WHERE title = 'Winterpause'",
		"DELETE FROM surveys", "DELETE FROM news WHERE slug <> 'willkommen'",
		"UPDATE matches SET judge_id = NULL WHERE NOT has_result",
		"DELETE FROM streams WHERE match_id IN (SELECT id FROM matches WHERE NOT has_result)",
		"UPDATE streamers SET active_match_id = NULL",
		"UPDATE matches SET is_live = 0, featured = 0, scheduled_at = coalesce(scheduled_at, (SELECT date_to || 'T17:00:00Z' FROM matchdays WHERE id = matchday_id)) WHERE season_id = 2",
		"INSERT OR REPLACE INTO team_billing (season_id, team_id, status, paid_on, updated_at) SELECT season_id, team_id, 'paid', (SELECT starts_on FROM seasons WHERE id = season_id), (SELECT starts_on || 'T10:00:00Z' FROM seasons WHERE id = season_id) FROM season_teams WHERE season_id = 2 AND NOT is_qualifier",
		"UPDATE accounts SET password_hash = NULL WHERE email <> 'admin@example.org'",
	} {
		if err := w.exec(q); err != nil {
			return err
		}
	}
	return w.finishLegacySeason()
}

// finishLegacySeason plays what the fixture's running season has left, with
// results that leave no position of the table to a tie the transition needs.
func (w *world) finishLegacySeason() error {
	rows, err := w.st.ResultMatches(w.ctx, fixtureS2)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if !r.HasResult {
			m, err := w.st.ResultMatch(w.ctx, r.ID)
			if err != nil {
				return err
			}
			// Lower ids are the stronger teams, by a margin of games that differs.
			margin := 1 + int(r.TeamA.ID+r.TeamB.ID)%3
			var res store.Result
			for t := range 3 {
				inks := []string{"amber_steel", "amethyst_ruby", "emerald_sapphire"}
				table := store.ResultTable{No: t + 1, PlayerA: &m.A.Players[t].ID, PlayerB: &m.B.Players[t].ID,
					InkA: &inks[(int(r.ID)+t)%3], InkB: &inks[(int(r.ID)+2*t+1)%3]}
				for g := range 2 {
					winner := "a"
					if (r.TeamA.ID < r.TeamB.ID) == (2*t+g >= 3+margin) {
						winner = "b"
					}
					onPlay := g == 0
					table.Games = append(table.Games, store.ResultGame{No: g + 1, Winner: winner, AOnPlay: &onPlay})
				}
				res.Tables = append(res.Tables, table)
			}
			res.Complete = true
			if err := w.st.SaveResult(w.ctx, r.ID, res, &w.admin); err != nil {
				return fmt.Errorf("legacy match %d: %w", r.ID, err)
			}
		}
		if !r.Published {
			if err := w.st.SetResultPublished(w.ctx, r.ID, true, &w.admin); err != nil {
				return fmt.Errorf("legacy match %d: %w", r.ID, err)
			}
		}
	}
	return nil
}

func (w *world) createSeason(name string, p calendar.Plan, current bool) (int64, error) {
	id, err := w.st.CreateSeason(w.ctx, store.SeasonSettings{Name: name, StartsOn: calendar.Format(p.Start), PlayoffDivisions: 1,
		DirectMoves: 2, StartElo: 1200, KFactor: 32, EloIncludesPlayoffs: true,
		CompetitionFormat: league.FormatDACH2027}, current, &w.admin)
	if err != nil {
		return 0, err
	}
	// Laid out before the first window opened, whenever now is.
	_, err = w.st.ApplySeasonCalendar(w.ctx, id, store.CalendarRequestOf(p), p.Start.AddDate(0, 0, -21), &w.admin)
	return id, err
}

func (w *world) addTeams(names ...string) ([]string, error) {
	var slugs []string
	for _, name := range names {
		slug := strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", " ", "-").Replace(strings.ToLower(name))
		slugs = append(slugs, slug)
		if err := w.exec("INSERT INTO teams (slug, name, active, founded) VALUES (?, ?, 0, ?)", slug, name, w.now.Year()); err != nil {
			return nil, err
		}
	}
	return slugs, nil
}

// Drawn from for the players the dach2027 rosters need beyond the fixture's.
var (
	firstNames = []string{"Ada", "Bela", "Carla", "Dario", "Elif", "Finn", "Greta", "Hannes", "Ida", "Jaro", "Kira", "Luan", "Malin",
		"Noel", "Oda", "Pepe", "Runa", "Sami", "Thea", "Uli", "Vera", "Wim", "Yara", "Zoe"}
	lastNames = []string{"Ahorn", "Birke", "Distel", "Esche", "Farn", "Ginster", "Hasel", "Iris", "Klee", "Linde", "Mohn"}
)

func (w *world) newName(n int) string {
	return firstNames[n%len(firstNames)] + " " + lastNames[(n+n/len(firstNames))%len(lastNames)]
}

// loadTeams reads the season's teams and gives each a manager without a login.
func (w *world) loadTeams(seasonID int64, joined time.Time) error {
	w.teams = map[int64]*team{}
	var order []*team
	err := w.query(func(r *sql.Rows) error {
		t := &team{}
		if err := r.Scan(&t.id, &t.slug, &t.name, &t.division); err != nil {
			return err
		}
		w.teams[t.id] = t
		order = append(order, t)
		return nil
	}, `SELECT t.id, t.slug, t.name, st.division FROM season_teams st JOIN teams t ON t.id = st.team_id
		WHERE st.season_id = ? ORDER BY st.division, t.id`, seasonID)
	if err != nil {
		return err
	}
	for i, t := range order {
		t.strength = 6 - i%12
		if t.manager, err = w.manage(t, "leitung."+t.slug+"@example.org", "Teamleitung "+t.name, joined); err != nil {
			return err
		}
	}
	return nil
}

// manage makes email the team's only manager, with an account that nobody can
// log in to until it becomes a tester's.
func (w *world) manage(t *team, email, name string, when time.Time) (int64, error) {
	id, err := w.account(email, name, "", when)
	if err != nil {
		return 0, err
	}
	return id, w.exec("INSERT INTO team_managers (team_id, account_id, added_at, added_by) VALUES (?, ?, ?, ?)", t.id, id, stamp(when), w.admin)
}

func (w *world) account(email, name, role string, when time.Time) (int64, error) {
	if role == "" {
		role = "manager"
	}
	id, err := w.id(`INSERT INTO accounts (email, name, password_hash, created_at, password_at) VALUES (?, ?, ?, ?, ?) RETURNING id`,
		email, name, w.hash, stamp(when), stamp(when))
	if err != nil || role == "none" {
		return id, err
	}
	return id, w.exec("INSERT INTO account_roles (account_id, role) VALUES (?, ?)", id, role)
}

// register puts size players on the team's roster: who played for it before,
// then new ones.
func (w *world) register(t *team, seasonID int64, size int, when time.Time) error {
	var known []int64
	err := w.query(func(r *sql.Rows) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		known = append(known, id)
		return nil
	}, `SELECT p.id FROM rosters r JOIN players p ON p.id = r.player_id
		WHERE r.team_id = ?1 AND r.season_id = (SELECT max(season_id) FROM rosters WHERE team_id = ?1)
		AND NOT EXISTS (SELECT 1 FROM roster_memberships m WHERE m.season_id = ?2 AND m.player_id = p.id) ORDER BY p.id`, t.id, seasonID)
	if err != nil {
		return err
	}
	countries := []string{"DE", "DE", "AT", "DE", "CH"}
	if err := w.exec("UPDATE teams SET country = coalesce(country, ?), active = 1, publish_consent_at = coalesce(publish_consent_at, ?), publish_consent_by = ? WHERE id = ?",
		countries[t.id%5], stamp(when), t.manager, t.id); err != nil {
		return err
	}
	if err := w.exec("UPDATE season_teams SET country = (SELECT country FROM teams WHERE id = team_id) WHERE season_id = ? AND team_id = ?", seasonID, t.id); err != nil {
		return err
	}
	t.players = nil
	for len(t.players) < size {
		join := store.DACHJoin{SeasonID: seasonID, TeamID: t.id, AttestMinAge: true}
		if n := len(t.players); n < len(known) {
			join.PlayerID = known[n]
			if _, err := w.st.JoinDACHRoster(w.ctx, join, &w.admin, when); err != nil {
				return fmt.Errorf("roster of %s: %w", t.slug, err)
			}
			t.players = append(t.players, join.PlayerID)
			continue
		}
		n, err := w.id("SELECT count(*) FROM players")
		if err != nil {
			return err
		}
		id, _, err := w.st.CreateDACHPlayer(w.ctx, join, store.RosterPlayerData{Name: w.newName(int(n))}, &w.admin, when)
		if err != nil {
			return fmt.Errorf("roster of %s: %w", t.slug, err)
		}
		t.players = append(t.players, id)
	}
	return nil
}

// finish dates what the store stamped with the wall clock, and stores the logins.
func (w *world) finish() error {
	slices.SortStableFunc(w.logins[1:], func(a, b login) int { return strings.Compare(a.Email, b.Email) })
	logins, err := json.Marshal(w.logins)
	if err != nil {
		return err
	}
	for _, q := range []struct {
		query string
		args  []any
	}{
		{"UPDATE accounts SET password_hash = NULL WHERE email NOT IN (SELECT value ->> 'email' FROM json_each(?))", []any{string(logins)}},
		{"INSERT OR REPLACE INTO meta (key, value) VALUES ('demo_logins', ?)", []any{string(logins)}},
		{`UPDATE dach_results SET published_at = min(?, coalesce((SELECT max(created_at) FROM room_events e WHERE e.match_id = dach_results.match_id), published_at))`,
			[]any{stamp(w.now)}},
		{"DELETE FROM audit_log", nil},
	} {
		if err := w.exec(q.query, q.args...); err != nil {
			return err
		}
	}
	return w.st.Audit(w.ctx, nil, "demo.reset", "Demo-Liga", nil)
}
