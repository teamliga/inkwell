package demo

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"inkwell/internal/cards"
	"inkwell/internal/draft"
	"inkwell/internal/jobs"
	"inkwell/internal/store"
)

var ctx = context.Background()

func files() Files {
	return Files{League: os.DirFS("../../testdata/demo"), Cards: cards.DirSource("../../testdata/lorcast")}
}

func open(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "inkwell.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// built is a new league of the scenario, with the world as a tester finds it.
func built(t *testing.T, scenario string, now time.Time) (*world, Guide) {
	t.Helper()
	st := open(t)
	if err := Reset(ctx, st, files(), scenario, now); err != nil {
		t.Fatal(err)
	}
	got, guide, err := (&Keeper{Store: st}).Status(ctx)
	if err != nil || got != scenario {
		t.Fatalf("status = %q, %v", got, err)
	}
	w := &world{ctx: ctx, st: st, now: now.UTC().Truncate(time.Second), rng: newRand(), decks: map[int][]deck{}, teams: map[int64]*team{}}
	if w.admin, err = w.id("SELECT id FROM accounts WHERE email = ?", adminEmail); err != nil {
		t.Fatal(err)
	}
	if err := w.query(func(r *sql.Rows) error {
		tm := &team{}
		err := r.Scan(&tm.id, &tm.slug, &tm.name, &tm.manager)
		w.teams[tm.id] = tm
		return err
	}, "SELECT t.id, t.slug, t.name, m.account_id FROM teams t JOIN team_managers m ON m.team_id = t.id"); err != nil {
		t.Fatal(err)
	}
	if err := w.query(func(r *sql.Rows) error {
		var teamID, player int64
		err := r.Scan(&teamID, &player)
		w.teams[teamID].players = append(w.teams[teamID].players, player)
		return err
	}, `SELECT team_id, player_id FROM roster_memberships WHERE left_at IS NULL
		AND season_id = (SELECT max(season_id) FROM roster_memberships r WHERE r.team_id = roster_memberships.team_id) ORDER BY id`); err != nil {
		t.Fatal(err)
	}
	checkLogins(t, w, guide)
	return w, guide
}

func checkLogins(t *testing.T, w *world, guide Guide) {
	t.Helper()
	logins, err := w.st.DemoLogins(ctx)
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]string{}
	for _, l := range logins {
		known[l.Email] = l.Group
		role := strings.SplitN(strings.SplitN(l.Email, "@", 2)[0], ".", 2)
		if inTeam := len(role) == 2 && (strings.HasPrefix(role[1], "manager") || role[1] == "vertretung"); inTeam != (l.Team != "") {
			t.Errorf("%s: team %q", l.Email, l.Team)
		}
	}
	if len(guide.Groups) != groupCount+1 {
		t.Errorf("%d groups", len(guide.Groups))
	}
	for _, g := range guide.Groups {
		if len(g.Steps) == 0 {
			t.Errorf("%s has nothing to do", g.Name)
		}
		for _, s := range g.Steps {
			for _, email := range s.Logins {
				if group, ok := known[email]; !ok || group != "" && group != g.Name {
					t.Errorf("%s, %s: login %s of %q", g.Name, s.Title, email, group)
				}
			}
		}
	}
}

func (w *world) match(t *testing.T, step Step) match {
	t.Helper()
	id, err := strconv.ParseInt(step.Path[strings.LastIndex(step.Path, "/")+1:], 10, 64)
	if err != nil {
		t.Fatalf("%s: %v", step.Path, err)
	}
	m := match{id: id}
	if err := w.query(func(r *sql.Rows) error {
		var a, b int64
		err := r.Scan(&a, &b)
		m.a, m.b = w.teams[a], w.teams[b]
		return err
	}, "SELECT team_a, team_b FROM matches WHERE id = ?", id); err != nil {
		t.Fatal(err)
	}
	return m
}

func (w *world) state(t *testing.T, m match) draft.DuelState {
	t.Helper()
	r, err := w.st.DuelRoom(ctx, m.id, w.now)
	if err != nil {
		t.Fatal(err)
	}
	st, err := draft.ReplayDuel(r, w.now)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// replay starts the prepared duel over and plays it to the end.
func (w *world) replay(t *testing.T, step Step) {
	t.Helper()
	m := w.match(t, step)
	if p := w.state(t, m).Phase; p != draft.DuelPhaseRoll {
		t.Errorf("%s: phase %s, want check-in to be next", step.Title, p)
	}
	if err := w.st.PlayDuel(ctx, m.id, func(do store.DuelDo) error {
		_, err := do(draft.DuelCommand{Type: draft.ActReset}, w.adminWho(), w.now)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := w.duel(m, w.now.Add(48*time.Hour), [4]string{"aa", "aa", "aba", "bb"}, stagePublished); err != nil {
		t.Fatal(err)
	}
}

func steps(guide Guide, title string) []Step {
	var out []Step
	for _, g := range guide.Groups {
		for _, s := range g.Steps {
			if s.Title == title {
				out = append(out, s)
			}
		}
	}
	return out
}

func TestMidseason(t *testing.T) {
	t.Parallel()
	w, guide := built(t, "midseason", time.Now())
	each := func(title string, check func(Step, match)) {
		t.Helper()
		found := steps(guide, title)
		if len(found) != groupCount {
			t.Errorf("%q for %d groups", title, len(found))
		}
		for _, s := range found {
			check(s, w.match(t, s))
		}
	}
	phase := func(want string) func(Step, match) {
		return func(s Step, m match) {
			if got := w.state(t, m).Phase; got != want {
				t.Errorf("%s, match %d: phase %s, want %s", s.Title, m.id, got, want)
			}
		}
	}
	each("Duell komplett spielen", phase(draft.DuelPhaseRoll))
	each("Laufendes Duell zu Ende melden", phase(draft.DuelPhasePlaying))
	each("Ergebnis bestätigen", phase(draft.DuelPhaseReview))
	each("Widerspruch klären", func(s Step, m match) {
		if st := w.state(t, m); !st.Disputed {
			t.Errorf("match %d isn't disputed", m.id)
		}
	})
	manager := func(s Step) int64 {
		id, err := w.id("SELECT id FROM accounts WHERE email = ?", s.Logins[0])
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	asked := steps(guide, "Judge-Ruf beantworten")
	if len(asked) != groupCount {
		t.Errorf("%d groups answer a call for a judge", len(asked))
	}
	for _, s := range asked {
		calls, err := w.st.JudgeCalls(ctx, manager(s))
		if err != nil {
			t.Fatal(err)
		}
		if len(calls) != groupCount || slices.ContainsFunc(calls, func(c store.JudgeCall) bool { return c.Conflict || c.Taken }) {
			t.Errorf("%s sees the calls %+v", s.Logins[0], calls)
		}
	}
	each("Ergebnis bestätigen", func(s Step, m match) {
		by, confirm := who(manager(s)), draft.DuelCommand{Type: draft.ActConfirm, Revision: w.state(t, m).Revision}
		if err := w.st.PlayDuel(ctx, m.id, func(do store.DuelDo) error {
			_, err := do(confirm, by, w.now)
			return err
		}); err != nil {
			t.Errorf("match %d: %v", m.id, err)
		}
		if p := w.state(t, m).Phase; p != draft.DuelPhasePublished {
			t.Errorf("match %d is %s after both confirmed", m.id, p)
		}
	})
	own := func(s Step, m match) *team {
		if m.a.manager == manager(s) {
			return m.a
		}
		return m.b
	}
	each("Terminvorschlag beantworten", func(s Step, m match) {
		tm := own(s, m)
		if by, err := w.id("SELECT team_id FROM schedule_proposals WHERE match_id = ? AND status = 'pending'", m.id); err != nil || by == tm.id {
			t.Errorf("match %d: proposal by %d, %v", m.id, by, err)
		}
	})
	each("Decks und Aufstellung abgeben", func(s Step, m match) {
		tm := own(s, m)
		if err := w.submitDecks(m, tm, w.now); err != nil {
			t.Error(err)
		}
	})
}

func TestPreseason(t *testing.T) {
	t.Parallel()
	w, guide := built(t, "preseason", time.Now())
	ties := steps(guide, "Relegationsduell spielen")
	if len(ties) != 2 {
		t.Fatalf("%d ties", len(ties))
	}
	for _, s := range ties {
		w.replay(t, s)
	}
	path, err := url.Parse(steps(guide, "Relegation übernehmen und Übergang veröffentlichen")[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	from, err := strconv.ParseInt(path.Query().Get("saison"), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	publish(t, w, from)
	season, _, err := w.st.CurrentSeason(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, division := range []int{1, 2} {
		if _, err := w.st.GenerateSchedule(ctx, season.ID, division, false, &w.admin); err != nil {
			t.Errorf("division %d: %v", division, err)
		}
	}
}

func publish(t *testing.T, w *world, from int64) {
	t.Helper()
	tr, err := w.st.TransitionFrom(ctx, from)
	if err != nil || tr == nil {
		t.Fatalf("transition from %d: %v", from, err)
	}
	for _, tie := range tr.Ties {
		if err := w.st.SyncTransitionTie(ctx, tr.ID, tie.ID, &w.admin); err != nil {
			t.Fatalf("%s: %v", tie.ID, err)
		}
	}
	if _, err := w.st.PublishTransition(ctx, tr.ID, &w.admin); err != nil {
		t.Fatal(err)
	}
}

func TestFinals(t *testing.T) {
	t.Parallel()
	w, guide := built(t, "finals", time.Now())
	semis := steps(guide, "Halbfinale spielen")
	if len(semis) != 2 {
		t.Fatalf("%d semifinals", len(semis))
	}
	season, _, err := w.st.CurrentSeason(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range append(semis, steps(guide, "Relegationsduell spielen")...) {
		w.replay(t, s)
	}
	after := w.now.Add(72 * time.Hour)
	if err := w.st.AdvanceDachChampionship(ctx, season.ID, 1, 1, after, &w.admin); err != nil {
		t.Error(err)
	}
	publish(t, w, season.ID)
}

// The calendar and the deadlines fall on other weekdays and hours every day.
func TestPreseasonOnAnyDay(t *testing.T) {
	t.Parallel()
	for d := range 7 {
		now := time.Now().AddDate(0, 0, d).Add(time.Duration(d*3) * time.Hour)
		t.Run(now.Format("Mon15h"), func(t *testing.T) {
			t.Parallel()
			built(t, "preseason", now)
		})
	}
}

func TestKeeper(t *testing.T) {
	t.Parallel()
	st := open(t)
	k := &Keeper{Store: st, Files: files(), Jobs: jobs.NewScheduler(st)}
	k.Jobs.Add(k.Job())
	resets := 0
	k.Done = func() { resets++ }
	if err := k.Reset("nope", 1); !errors.Is(err, ErrUnknownScenario) {
		t.Errorf("an unknown scenario: %v", err)
	}
	// Asked for by a reset, then kept by the night's.
	k.next = "preseason"
	for range 2 {
		if _, err := k.run(ctx, time.Now()); err != nil {
			t.Fatal(err)
		}
		if id, _, err := k.Status(ctx); err != nil || id != "preseason" {
			t.Fatalf("scenario %q, %v", id, err)
		}
	}
	admin, err := st.AccountByEmail(ctx, adminEmail)
	if err != nil {
		t.Fatal(err)
	}
	if err := k.Reset("preseason", admin.ID); err != nil {
		t.Fatal(err)
	}
	k.Jobs.Wait()
	runs, err := st.JobRuns(ctx, JobName, 5)
	if err != nil || len(runs) != 1 || runs[0].Status != "ok" || runs[0].TriggeredBy == nil {
		t.Errorf("runs = %+v, %v", runs, err)
	}
	if resets != 3 {
		t.Errorf("told of %d resets", resets)
	}
}

func TestKeeperLeavesRealDataAlone(t *testing.T) {
	st := open(t)
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO teams (slug, name) VALUES ('echt', 'Echtes Team')")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	done := false
	k := &Keeper{Store: st, Files: files(), Jobs: jobs.NewScheduler(st), Done: func() { done = true }}
	if _, err := k.run(ctx, time.Now()); err != nil || done {
		t.Errorf("run = %v, done %v", err, done)
	}
	if k.unbuilt(ctx) || !(&Keeper{Store: open(t)}).unbuilt(ctx) {
		t.Error("only an empty database waits for its first league")
	}
	teams, err := st.Teams(ctx, nil)
	if err != nil || len(teams) != 1 || teams[0].Team.Slug != "echt" {
		t.Errorf("teams = %+v, %v", teams, err)
	}
}
