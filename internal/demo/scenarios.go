package demo

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"inkwell/internal/calendar"
	"inkwell/internal/league"
	"inkwell/internal/roster"
	"inkwell/internal/store"
)

// The test groups. Everything a group touches is its own; the admin, the
// tables and a reset are everybody's.
const groupCount = 3

// tester gives an account of the group a login. role is its name in the
// group, e.g. "Manager A".
func (w *world) tester(g int, email, role string) string {
	w.logins = append(w.logins, login{Email: email, Password: testerPassword, Group: groupName(g)})
	return groupName(g) + " · " + role
}

func groupName(g int) string { return fmt.Sprintf("Gruppe %d", g+1) }

func (w *world) groupEmail(g int, who string) string {
	return fmt.Sprintf("gruppe%d.%s@example.org", g+1, who)
}

func (w *world) groups() []Group { return append(slices.Clone(w.test[:]), w.league) }

func (w *world) step(g int, title, text, path string, logins ...string) {
	w.test[g].Name = groupName(g)
	w.test[g].Steps = append(w.test[g].Steps, Step{Title: title, Text: text, Path: path, Logins: logins})
}

func (w *world) adminStep(title, text, path string) {
	w.league.Steps = append(w.league.Steps, Step{Title: title, Text: text, Path: path, Logins: []string{adminEmail}})
}

// takeOver makes the team's manager a tester's account.
func (w *world) takeOver(g int, t *team, letter string) (string, error) {
	email := w.groupEmail(g, "manager-"+letter)
	name := w.tester(g, email, "Manager "+string(letter[0]-'a'+'A'))
	return email, w.exec("UPDATE accounts SET email = ?, name = ? WHERE id = ?", email, name, t.manager)
}

func (w *world) helper(g int, who, role, title string, when time.Time) (email string, id int64, err error) {
	email = w.groupEmail(g, who)
	id, err = w.account(email, w.tester(g, email, title), role, when)
	return email, id, err
}

// deputy lets one of the team's players, by an account of their own, name
// lineups and confirm results.
func (w *world) deputy(g int, t *team, when time.Time) (string, error) {
	email, id, err := w.helper(g, "vertretung", "none", "Vertretung", when)
	if err != nil {
		return "", err
	}
	if _, err := w.st.VerifyPlayerAccount(w.ctx, id, t.players[0], "Demo: Konto gehört dem Spieler.", &w.admin, when); err != nil {
		return "", err
	}
	_, err = w.st.GrantDeputy(w.ctx, w.season, t.id, id, t.players[0], []roster.Permission{roster.PermLineup, roster.PermResult}, &t.manager, when)
	return email, err
}

func (w *world) streamer(id int64, when time.Time) (store.Streamer, error) {
	acc, err := w.st.AccountByID(w.ctx, id)
	if err != nil {
		return store.Streamer{}, err
	}
	s, err := w.st.EnsureStreamer(w.ctx, acc, when)
	if err != nil {
		return s, err
	}
	return s, w.exec(`UPDATE streamers SET bio = 'Demo-Profil der Testgruppe.', twitch = 'https://www.twitch.tv/' || slug,
		publish_consent_at = ?, publish_consent_by = ? WHERE id = ?`, stamp(when), id, s.ID)
}

// expansion freezes Saison 3 and ranks its qualifier: the state on the
// evening of the qualifier.
func (w *world) expansion() (int64, error) {
	fresh, err := w.addTeams("Funkelfeder Fulda")
	if err != nil {
		return 0, err
	}
	id, err := w.st.CreateTransition(w.ctx, fixtureS2, w.season, &w.admin)
	if err != nil {
		return 0, fmt.Errorf("transition into Saison 4: %w", err)
	}
	ranking := []string{"die-zauberlehrlinge", "spaetzuender", "wolkenschmiede-wuerzburg", "federkiel-freiburg", fresh[0]}
	return id, w.st.SetTransitionQualifier(w.ctx, id, ranking, true, &w.admin)
}

// recordTies decides both relegation duels for the upper team.
func (w *world) recordTies(id int64) error {
	for _, tie := range []string{league.TieDivision1Division2, league.TieDivision2Qualifier} {
		score := league.TieScore{TablesUpper: 3, TablesLower: 1, GamesUpper: 7, GamesLower: 3}
		if err := w.st.RecordTransitionTie(w.ctx, id, tie, score, nil, &w.admin); err != nil {
			return err
		}
	}
	return nil
}

// startSeason is Saison 4 up to its first matchday: teams, rosters, cost shares and
// a schedule without dates.
func (w *world) startSeason() ([]match, error) {
	if err := w.history(); err != nil {
		return nil, err
	}
	plan := w.plan(0)
	var err error
	if w.season, err = w.createSeason("Saison 4", plan, true); err != nil {
		return nil, err
	}
	id, err := w.expansion()
	if err != nil {
		return nil, err
	}
	if err := w.recordTies(id); err != nil {
		return nil, err
	}
	if _, err := w.st.PublishTransition(w.ctx, id, &w.admin); err != nil {
		return nil, err
	}
	joined := plan.Start.AddDate(0, 0, -6).Add(17 * time.Hour)
	if err := w.loadTeams(w.season, joined); err != nil {
		return nil, err
	}
	for _, t := range w.sorted() {
		if err := w.register(t, w.season, 7+int(t.id)%2, joined); err != nil {
			return nil, err
		}
	}
	if err := w.costShares(joined); err != nil {
		return nil, err
	}
	for _, division := range []int{1, 2} {
		if _, err := w.st.GenerateSchedule(w.ctx, w.season, division, false, &w.admin); err != nil {
			return nil, err
		}
	}
	if err := w.content(joined); err != nil {
		return nil, err
	}
	return w.regular()
}

func (w *world) sorted() []*team {
	var out []*team
	for _, t := range w.teams {
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b *team) int { return int(a.id - b.id) })
	return out
}

func (w *world) regular() ([]match, error) {
	var out []match
	return out, w.query(func(r *sql.Rows) error {
		var m match
		var a, b int64
		if err := r.Scan(&m.id, &m.matchday, &a, &b); err != nil {
			return err
		}
		m.a, m.b = w.teams[a], w.teams[b]
		out = append(out, m)
		return nil
	}, `SELECT m.id, md.no, m.team_a, m.team_b FROM matches m JOIN matchdays md ON md.id = m.matchday_id
		WHERE m.season_id = ? AND m.stage = 'regular' ORDER BY md.no, m.id`, w.season)
}

func (w *world) costShares(when time.Time) error {
	share := 1000
	if err := w.st.SetCostShareAmount(w.ctx, w.season, &share, &w.admin); err != nil {
		return err
	}
	day := when.In(berlin).Format(time.DateOnly)
	for i, t := range w.sorted() {
		if i%5 == 0 {
			continue
		}
		c := store.CostShareSettings{Status: "paid", PaidOn: &day}
		if _, err := w.st.SetCostShare(w.ctx, w.season, t.id, c, &w.admin, when); err != nil {
			return err
		}
	}
	return nil
}

// content is what runs beside the league: news, a survey, the inbox and the
// registration for the next qualifier.
func (w *world) content(start time.Time) error {
	if err := w.exec(`INSERT INTO news (slug, title, body, season_id, published_at) VALUES
		('saison-4-startet', 'Saison 4 startet', 'Zwei Ligen mit je **zwölf Teams**, vier Spieler pro Duell, elf Spieltage. Alle Termine stehen im [Kalender](/kalender).

*Demo-Beitrag der Testdaten.*', ?, ?)`, w.season, stamp(start)); err != nil {
		return err
	}
	opened := w.now.AddDate(0, 0, -3)
	if err := w.exec(`INSERT INTO surveys (season_id, title, intro, questions, opens_at, created_at, created_by) VALUES (?1,
		'Termine und Streams in Saison 4', 'Kurze Umfrage an alle Teams der Saison.',
		'[{"id":"q1","kind":"choice","label":"An welchen Wochentagen spielt ihr am liebsten?","options":["Unter der Woche","Am Wochenende","Egal"],"required":true},{"id":"q2","kind":"yesno","label":"Könnt ihr eure Duelle selbst streamen?","options":[],"required":true},{"id":"q3","kind":"text","label":"Was sollen wir an der Liga verbessern?","options":[],"required":false}]',
		?2, ?2, ?3)`, w.season, stamp(opened), w.admin); err != nil {
		return err
	}
	if _, err := w.st.AddContactMessage(w.ctx, store.ContactMessage{Topic: "question", Name: "Demo-Kontakt", Email: "kontakt@example.org",
		Message: "Hallo, können wir unser Team noch für die nächste Qualifikation anmelden?"}, w.now.Add(-5*time.Hour)); err != nil {
		return err
	}
	return w.exec("UPDATE caster_links SET match_id = (SELECT max(id) FROM matches WHERE season_id = ?)", w.season)
}

// nextQualifier takes registrations, one of them waiting for the admin.
func (w *world) nextQualifier(name string) error {
	startsAt, until := stamp(at(w.now.AddDate(0, 0, 26), 10, 0)), stamp(at(w.now.AddDate(0, 0, 19), 20, 0))
	id, err := w.st.CreateTournament(w.ctx, store.TournamentSettings{SeasonID: &w.season, Name: name, StartsAt: &startsAt,
		RegistrationUntil: &until, RegistrationOpen: true, Public: true, RoundsTotal: 3, RoundMinutes: 60}, &w.admin, w.now.AddDate(0, 0, -4))
	if err != nil {
		return err
	}
	for i, team := range []string{"Tintenklecks Trier", "Lichtungsläufer Linz"} {
		email, manager := fmt.Sprintf("quali%d@example.org", i+1), "Demo-Kontakt"
		var players []store.RegistrationPlayer
		for n := range 6 {
			players = append(players, store.RegistrationPlayer{Name: w.newName(200 + 6*i + n)})
		}
		if _, err := w.st.AddRegistration(w.ctx, id, store.QualiRegistration{TeamName: team, Email: &email, ManagerName: &manager, Players: players},
			w.now.AddDate(0, 0, -2+i)); err != nil {
			return err
		}
	}
	return nil
}

func (w *world) kickoff(win calendar.Window, i int) time.Time {
	days := int(win.To.Sub(win.From).Hours()/24) - 3
	return at(win.From.AddDate(0, 0, 2+i*days/12), 19, 30)
}

var errNoAssignment = errors.New("no way to deal the matches to the test groups")

// cast is what one group plays in the middle of the season.
type cast struct {
	duel, live, decks, undated match
	a, b, c, d                 *team
	confirm, disputed, makeup  match
	propose, answer            match
}

// deal picks each group's matches of the running matchday, so that no two
// parts need the same match on the matchday before or after.
func (w *world) deal(before, current, after []match) ([groupCount]cast, error) {
	playedBy := func(ms []match, t *team) match {
		return ms[slices.IndexFunc(ms, func(m match) bool { return m.a == t || m.b == t })]
	}
	for range 10_000 {
		order := w.rng.Perm(len(current))
		var out [groupCount]cast
		used := map[int64]bool{}
		ok := true
		take := func(m match) match {
			ok = ok && !used[m.id]
			used[m.id] = true
			return m
		}
		for g := range out {
			c := &out[g]
			c.duel, c.live, c.decks, c.undated = current[order[4*g]], current[order[4*g+1]], current[order[4*g+2]], current[order[4*g+3]]
			c.a, c.b, c.c, c.d = c.duel.a, c.duel.b, c.live.a, c.decks.a
			// duel leaves the confirmation to a match's team A.
			if playedBy(before, c.a).a != c.a {
				c.a, c.b = c.b, c.a
			}
			c.confirm, c.disputed, c.makeup = take(playedBy(before, c.a)), take(playedBy(before, c.b)), take(playedBy(before, c.c))
			c.propose, c.answer = take(playedBy(after, c.a)), take(playedBy(after, c.b))
			ok = ok && c.confirm.a == c.a
		}
		if ok {
			return out, nil
		}
	}
	return [groupCount]cast{}, errNoAssignment
}

func (w *world) midseason() error {
	windows, err := calendar.DACH2027().Windows()
	if err != nil {
		return err
	}
	// The second week of matchday 5: its reporting deadline has passed, and
	// most of its window and the next one's deadline are still ahead.
	if err := w.anchor(calendar.Format(windows[4].From.AddDate(0, 0, 7))); err != nil {
		return err
	}
	matches, err := w.startSeason()
	if err != nil {
		return err
	}
	if windows, err = w.plan(0).Windows(); err != nil {
		return err
	}
	byDay := map[int][]match{}
	for _, m := range matches {
		byDay[m.matchday] = append(byDay[m.matchday], m)
	}
	casts, err := w.deal(byDay[4], byDay[5], byDay[6])
	if err != nil {
		return err
	}
	open := map[int64]bool{}
	for _, c := range casts {
		open[c.confirm.id], open[c.disputed.id], open[c.makeup.id] = true, true, true
	}
	seen := time.Date(windows[0].From.Year(), windows[0].From.Month(), windows[0].From.Day(), 9, 0, 0, 0, time.UTC)
	var crews [groupCount]crew
	for g := range casts {
		if crews[g], err = w.crew(g, casts[g], seen); err != nil {
			return err
		}
	}
	for day := 1; day <= 4; day++ {
		for i, m := range byDay[day] {
			start := w.kickoff(windows[day-1], i)
			switch {
			case open[m.id]:
				continue
			case day == 2 && i == 0:
				if err := w.noShow(m, start); err != nil {
					return err
				}
				continue
			}
			if err := w.duel(m, start, w.tables(m), stagePublished); err != nil {
				return err
			}
		}
	}
	for g := range casts {
		if err := w.stage(g, casts[g], crews[g], windows); err != nil {
			return fmt.Errorf("%s: %w", groupName(g), err)
		}
	}
	if err := w.warn(casts[0].a); err != nil {
		return err
	}
	short := casts[0].undated.a
	for len(short.players) >= roster.DACH2027.MinPlayers {
		last := len(short.players) - 1
		if err := w.st.LeaveDACHRoster(w.ctx, w.season, short.id, short.players[last], &w.admin, w.now.AddDate(0, 0, -2)); err != nil {
			return err
		}
		short.players = short.players[:last]
	}
	if err := w.nextQualifier("Qualifikation Saison 5"); err != nil {
		return err
	}
	w.adminStep("Übersicht und offene Aufgaben", "Hier laufen fehlende Ergebnisse, offene Anteile an den Kosten und neue Anmeldungen zusammen.", "/admin")
	w.adminStep("Anmeldung zur Qualifikation annehmen", "Zwei Teams warten auf eine Entscheidung. Danach lassen sich Runden starten.", "/admin/qualifikation")
	w.adminStep("Verwarnung aussprechen", "Eine Verwarnung mit Punktabzug ändert sofort die Tabelle.", "/admin/verwarnungen")
	w.adminStep("Kader prüfen und Wechsel eintragen", short.name+" ist unter sechs Personen gefallen und zur Prüfung markiert. Wechsel zwischen den Ligen trägt nur die Liga ein.", "/admin/kader")
	w.adminStep("Kostenbeteiligung eintragen", "Bei einigen Teams ist der Anteil an den laufenden Kosten noch offen.", "/admin/kostenbeteiligung")
	return nil
}

type crew struct {
	a, b, c, d, deputy, judge, streamer string
	judgeID                             int64
	stream                              store.Streamer
}

func (w *world) crew(g int, c cast, when time.Time) (crew, error) {
	var out crew
	var err error
	for _, m := range []struct {
		email  *string
		t      *team
		letter string
	}{{&out.a, c.a, "a"}, {&out.b, c.b, "b"}, {&out.c, c.c, "c"}, {&out.d, c.d, "d"}} {
		if *m.email, err = w.takeOver(g, m.t, m.letter); err != nil {
			return out, err
		}
	}
	if out.deputy, err = w.deputy(g, c.a, when); err != nil {
		return out, err
	}
	if out.judge, out.judgeID, err = w.helper(g, "judge", "judge", "Judge", when); err != nil {
		return out, err
	}
	var id int64
	if out.streamer, id, err = w.helper(g, "streamer", "streamer", "Streamer", when); err != nil {
		return out, err
	}
	out.stream, err = w.streamer(id, when)
	return out, err
}

func (w *world) noShow(m match, start time.Time) error {
	if err := w.schedule(m, start); err != nil {
		return err
	}
	return w.st.PlayDuel(w.ctx, m.id, func(do store.DuelDo) error {
		_, err := do(noShowB(), w.adminWho(), start.Add(20*time.Minute))
		return err
	})
}

// streamed has the crew claim the match while it was open.
func (w *world) streamed(m match, start time.Time, c crew) error {
	if err := w.schedule(m, start); err != nil {
		return err
	}
	claimed := start.Add(-72 * time.Hour)
	if err := w.st.ClaimMatch(w.ctx, c.judgeID, m.id, claimed); err != nil {
		return err
	}
	return w.st.ClaimStream(w.ctx, c.stream.ID, m.id, "own", c.stream.AccountID, claimed)
}

// stage sets up a group's matches of the running season, one per phase.
func (w *world) stage(g int, c cast, crew crew, windows []calendar.Window) error {
	now, matchPath := w.now, func(m match) string { return fmt.Sprintf("/match/%d", m.id) }
	evening := at(now.In(berlin), 20, 0)
	if evening.Before(now.Add(2 * time.Hour)) {
		evening = at(now.In(berlin).AddDate(0, 0, 1), 20, 0)
	}
	if err := w.duel(c.duel, evening, w.tables(c.duel), stageOpen); err != nil {
		return err
	}
	w.step(g, "Duell komplett spielen", "Aufstellungen sind abgegeben, der Raum ist offen: einchecken, würfeln, Tische besetzen, spielen, bestätigen. "+
		"Am besten zu zweit oder in zwei Browsern. Danach kann die Liga den Raum zurücksetzen.", matchPath(c.duel), crew.a, crew.b)

	start := now.Add(-roundTwo - firstGame - 5*time.Minute)
	if err := w.streamed(c.live, start, crew); err != nil {
		return err
	}
	if err := w.duel(c.live, start, w.tables(c.live), stageRound2); err != nil {
		return err
	}
	if err := w.st.PlayDuel(w.ctx, c.live.id, func(do store.DuelDo) error {
		_, err := do(escalate(4, "Uneinigkeit über eine ausgelöste Fähigkeit, bitte kurz dazukommen."), who(c.live.b.manager), now.Add(-2*time.Minute))
		return err
	}); err != nil {
		return err
	}
	w.step(g, "Laufendes Duell zu Ende melden", "Die Tische 3 und 4 laufen. Spiele, Startspielerwahl, Aufgabe oder Zeit melden. Für das andere Team bestätigt am Ende die Liga.", matchPath(c.live), crew.c)
	w.step(g, "Judge-Ruf beantworten", "An Tisch 4 wurde ein Judge gerufen: im Judge-Bereich übernehmen, im Raum ansehen und erledigen.", "/judge", crew.judge)
	w.step(g, "Stream und Overlay", "Dieser Streamer überträgt das laufende Duell: das Overlay einrichten, die Lore mitzählen und einen Caster-Link erstellen.", "/streamer", crew.streamer)

	lastWindow := windows[3]
	played := at(lastWindow.To.AddDate(0, 0, -2), 19, 30)
	if err := w.streamed(c.confirm, played, crew); err != nil {
		return err
	}
	if err := w.duel(c.confirm, played, w.tables(c.confirm), stageConfirm); err != nil {
		return err
	}
	w.step(g, "Ergebnis bestätigen", "Der Gegner hat schon bestätigt. Mit der zweiten Bestätigung erscheint das Ergebnis in der Tabelle.", matchPath(c.confirm), crew.a, crew.deputy)

	if err := w.duel(c.disputed, at(lastWindow.To.AddDate(0, 0, -1), 17, 0), w.tables(c.disputed), stageDisputed); err != nil {
		return err
	}
	w.step(g, "Widerspruch klären", "Ein Team widerspricht dem Ergebnis. Die Liga korrigiert oder schließt den Widerspruch, dann bestätigen beide neu.", matchPath(c.disputed), adminEmail, crew.b)

	w.step(g, "Nachholtermin vorschlagen", "Das Duell von Spieltag 4 fand nicht statt und muss in die Nachholwoche.", fmt.Sprintf("/manager/termine/%d", c.makeup.id), crew.c)
	w.step(g, "Termin vorschlagen", "Für Spieltag 6 gibt es noch keinen Termin.", fmt.Sprintf("/manager/termine/%d", c.propose.id), crew.a)
	if err := w.propose(c.answer, c.answer.other(c.b), at(windows[5].From.AddDate(0, 0, 3), 19, 30)); err != nil {
		return err
	}
	w.step(g, "Terminvorschlag beantworten", "Der Gegner hat für Spieltag 6 einen Abend vorgeschlagen: annehmen oder ablehnen.", fmt.Sprintf("/manager/termine/%d", c.answer.id), crew.b)

	due := at(now.In(berlin).AddDate(0, 0, 3), 19, 30)
	if err := w.schedule(c.decks, due); err != nil {
		return err
	}
	if err := w.submitDecks(c.decks, c.decks.b, now.Add(-3*time.Hour)); err != nil {
		return err
	}
	w.step(g, "Decks und Aufstellung abgeben", "In drei Tagen wird gespielt. Der Gegner hat seine Decks schon abgegeben.", fmt.Sprintf("/manager/decks/%d", c.decks.id), crew.d)
	if err := w.st.CreateJudgeSlot(w.ctx, crew.judgeID, due.Add(-time.Hour), due.Add(4*time.Hour), nil, now.Add(-time.Hour)); err != nil {
		return err
	}
	if err := w.st.CreateStreamerSlot(w.ctx, crew.stream.ID, due.Add(-time.Hour), due.Add(4*time.Hour), nil, now.Add(-time.Hour)); err != nil {
		return err
	}
	w.step(g, "Duell als Judge übernehmen", "Offene Duelle, die zur eigenen Verfügbarkeit passen, sind markiert.", "/judge/matches", crew.judge)
	w.step(g, "Duell zum Streamen übernehmen", "Ein offenes Duell übernehmen. Gestreamt wird auf dem eigenen Kanal.", "/streamer/matches", crew.streamer)
	w.step(g, "Termin durch die Liga festlegen", fmt.Sprintf("%s – %s haben sich bis zum Meldeschluss nicht geeinigt, jetzt setzt die Liga den Termin.", c.undated.a.name, c.undated.b.name),
		"/admin/spielplan", adminEmail)
	w.step(g, "Kader und Vertretung", "Einen Spieler nachmelden oder abmelden und eine Vertretung mit Rechten ernennen.", "/manager/kader", crew.a)
	return nil
}

func (w *world) propose(m match, by *team, start time.Time) error {
	ref, err := w.st.ManagerMatch(w.ctx, by.id, m.id)
	if err != nil {
		return err
	}
	_, err = w.st.ProposeDate(w.ctx, by.id, ref, start, &by.manager, w.now.Add(-20*time.Hour))
	return err
}

func (w *world) warn(t *team) error {
	category, err := w.id("SELECT id FROM warning_categories WHERE name = 'Verspätung'")
	if err != nil {
		return err
	}
	_, err = w.st.CreateWarning(w.ctx, w.season, store.WarningSettings{TeamID: t.id, PlayerID: &t.players[1], CategoryID: category,
		Note: "Zehn Minuten nach Beginn noch nicht im Voice."}, nil, &w.admin)
	return err
}

// relegate prepares both relegation duels of the transition, rooms open, and
// deals them to the groups.
func (w *world) relegate(transition, target int64, day time.Time, groups []int) error {
	t, err := w.st.Transition(w.ctx, transition)
	if err != nil {
		return err
	}
	joined := w.now.Add(-48 * time.Hour)
	for i, tie := range t.Ties {
		id, err := w.st.CreateTransitionFixture(w.ctx, transition, tie.ID, &w.admin)
		if err != nil {
			return err
		}
		m := match{id: id}
		for _, side := range []struct {
			slug string
			to   **team
		}{{tie.Upper.Team, &m.a}, {tie.Lower.Team, &m.b}} {
			teamID, err := w.st.TeamID(w.ctx, side.slug)
			if err != nil {
				return err
			}
			entry := w.teams[teamID]
			if entry == nil {
				tt := t.Team(side.slug)
				entry = &team{id: teamID, slug: tt.Slug, name: tt.Name}
				if entry.manager, err = w.manage(entry, "leitung."+tt.Slug+"@example.org", "Teamleitung "+tt.Name, joined); err != nil {
					return err
				}
				w.teams[teamID] = entry
			}
			if err := w.register(entry, target, 7, joined); err != nil {
				return err
			}
			*side.to = entry
		}
		start := later(at(day, 14+4*i, 0), w.now.Add(3*time.Hour))
		if err := w.duel(m, start, [4]string{}, stageOpen); err != nil {
			return err
		}
		g, letters := groups[i], [2]string{"a", "b"}
		if i > 0 && groups[0] == groups[1] {
			letters = [2]string{"c", "d"}
		}
		a, err := w.takeOver(g, m.a, letters[0])
		if err != nil {
			return err
		}
		b, err := w.takeOver(g, m.b, letters[1])
		if err != nil {
			return err
		}
		w.step(g, "Relegationsduell spielen", fmt.Sprintf("%s gegen %s, der Raum ist offen. Bei Gleichstand entscheidet die Liga.", m.a.name, m.b.name),
			fmt.Sprintf("/match/%d", m.id), a, b)
	}
	return nil
}

func (w *world) preseason() error {
	// The week whose Sunday has the relegation duels.
	if err := w.anchor("2027-02-01"); err != nil {
		return err
	}
	if err := w.history(); err != nil {
		return err
	}
	plan := w.plan(0)
	var err error
	if w.season, err = w.createSeason("Saison 4", plan, true); err != nil {
		return err
	}
	transition, err := w.expansion()
	if err != nil {
		return err
	}
	t, err := w.st.Transition(w.ctx, transition)
	if err != nil {
		return err
	}
	for division, places := range map[int][]league.Placement{1: t.Preview.Division1, 2: t.Preview.Division2} {
		for _, p := range places {
			if err := w.exec("INSERT INTO season_teams (season_id, team_id, division) SELECT ?, id, ? FROM teams WHERE slug = ?", w.season, division, p.Team); err != nil {
				return err
			}
		}
	}
	joined := w.now.Add(-72 * time.Hour)
	if err := w.loadTeams(w.season, joined); err != nil {
		return err
	}
	// Three teams per group still have to register their players.
	teams := w.sorted()
	for i, tm := range teams {
		if g := i / 2; g < groupCount {
			letter := []string{"c", "d"}[i%2]
			email, err := w.takeOver(g, tm, letter)
			if err != nil {
				return err
			}
			w.step(g, "Kader melden", fmt.Sprintf("%s hat noch keinen Kader: Land angeben, 6 bis 12 Personen melden, Mindestalter bestätigen, Vertretung ernennen.", tm.name), "/manager/kader", email)
			continue
		}
		if err := w.register(tm, w.season, 7+int(tm.id)%2, joined); err != nil {
			return err
		}
	}
	if err := w.costShares(joined); err != nil {
		return err
	}
	if err := w.relegate(transition, w.season, w.event(plan, calendar.KindRelegation).From, []int{0, 1}); err != nil {
		return err
	}
	if err := w.content(joined); err != nil {
		return err
	}
	w.adminStep("Relegation übernehmen und Übergang veröffentlichen", "Wenn beide Duelle bestätigt sind: Ergebnisse übernehmen und die Teams der Saison 4 veröffentlichen.", fmt.Sprintf("/admin/uebergang?saison=%d", fixtureS2))
	w.adminStep("Kalender prüfen", "Elf Spieltage mit Meldeschluss, Nachholwoche und Finalwochenende.", "/admin/spieltage")
	w.adminStep("Spielplan erstellen", "Nach dem Übergang für beide Ligen den Spielplan erzeugen.", "/admin/spielplan")
	w.adminStep("Kader prüfen", "Zeigt Teams ohne vollständigen Kader, ohne Land oder ohne Manager.", "/admin/kader")
	return nil
}

func (w *world) finals() error {
	// The week of the finals weekend, after the makeup week.
	if err := w.anchor("2027-11-22"); err != nil {
		return err
	}
	matches, err := w.startSeason()
	if err != nil {
		return err
	}
	plan := w.plan(0)
	windows, err := plan.Windows()
	if err != nil {
		return err
	}
	for i, m := range matches {
		if err := w.duel(m, w.kickoff(windows[m.matchday-1], i%12), w.tables(m), stagePublished); err != nil {
			return err
		}
	}
	ch, err := w.st.DachChampionship(w.ctx, w.season, w.now)
	if err != nil {
		return err
	}
	if ch.Proposal == nil {
		return fmt.Errorf("championship can't be seeded: %s", ch.SeedBlock)
	}
	if err := w.st.SeedDachChampionship(w.ctx, w.season, *ch.Proposal, w.now, &w.admin); err != nil {
		return err
	}
	semis := w.event(plan, calendar.KindFinals).From
	for g, stage := range []string{"semi1", "semi2"} {
		m := match{}
		var a, b int64
		if err := w.query(func(r *sql.Rows) error { return r.Scan(&m.id, &a, &b) },
			"SELECT id, team_a, team_b FROM matches WHERE season_id = ? AND stage = ?", w.season, stage); err != nil {
			return err
		}
		m.a, m.b = w.teams[a], w.teams[b]
		if err := w.duel(m, later(at(semis, 14+4*g, 0), w.now.Add(3*time.Hour)), [4]string{}, stageOpen); err != nil {
			return err
		}
		ma, err := w.takeOver(g, m.a, "a")
		if err != nil {
			return err
		}
		mb, err := w.takeOver(g, m.b, "b")
		if err != nil {
			return err
		}
		w.step(g, "Halbfinale spielen", fmt.Sprintf("%s gegen %s, der Raum ist offen. Bei Gleichstand nach Tischen und Spielen entscheidet das Bo1 der Captains.", m.a.name, m.b.name),
			fmt.Sprintf("/match/%d", m.id), ma, mb)
	}
	current := w.season
	next, err := w.createSeason("Saison 5", w.plan(52), false)
	if err != nil {
		return err
	}
	fresh, err := w.addTeams("Tintenklecks Trier", "Lichtungsläufer Linz", "Glutfunken Graz")
	if err != nil {
		return err
	}
	transition, err := w.st.CreateTransition(w.ctx, current, next, &w.admin)
	if err != nil {
		return fmt.Errorf("transition into Saison 5: %w", err)
	}
	if err := w.st.SetTransitionQualifier(w.ctx, transition, fresh, true, &w.admin); err != nil {
		return err
	}
	if err := w.relegate(transition, next, w.event(w.plan(52), calendar.KindRelegation).From, []int{2, 2}); err != nil {
		return err
	}
	w.adminStep("Finale ansetzen", "Wenn beide Halbfinale bestätigt sind, wird daraus das Finale.", "/admin/playoffs")
	w.adminStep("Relegation übernehmen und Übergang veröffentlichen", "Die Relegationsduelle der Gruppe 3 übernehmen und die Teams der Saison 5 veröffentlichen.", "/admin/uebergang")
	w.adminStep("Ergebnis korrigieren", "Ein veröffentlichtes Ergebnis wieder öffnen: Die Tabelle passt sich sofort an.", "/admin/ergebnisse")
	return nil
}
