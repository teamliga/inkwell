package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"inkwell/internal/decks"
	"inkwell/internal/store"
)

var qualiNow = time.Date(2026, 11, 20, 18, 0, 0, 0, time.UTC)

type qualiSessions struct{ admin, quali, quali2 []string }

func qualiAPI(t *testing.T) (*API, *store.Store, qualiSessions) {
	t.Helper()
	a, s := seeded(t)
	now := qualiNow
	a.now = func() time.Time { return now }
	session := func(email string) []string {
		acc, err := s.AccountByEmail(context.Background(), email)
		if err != nil {
			t.Fatal(err)
		}
		token, err := s.Login(context.Background(), acc.ID, now)
		if err != nil {
			t.Fatal(err)
		}
		return cookieOf(token)
	}
	return a, s, qualiSessions{session("admin@example.org"), session("quali@example.org"), session("quali2@example.org")}
}

func registration(team string, players int) string {
	list := make([]string, players)
	for i := range list {
		list[i] = fmt.Sprintf(`{"name":"Spieler %d","nickname":null}`, i+1)
	}
	return fmt.Sprintf(`{"teamName":%q,"email":"kontakt@example.org","managerName":"Kim Kontakt","discordUsername":"kim.k","players":[%s]}`,
		team, strings.Join(list, ","))
}

func tournamentID(t *testing.T, a *API) int64 {
	t.Helper()
	cur := getJSON[tournamentCurrentJSON](t, a, "/api/public/tournament-current")
	if cur.Tournament == nil {
		t.Fatal("no current tournament")
	}
	return cur.Tournament.ID
}

func getAs[T any](t *testing.T, a *API, path string, header ...string) T {
	t.Helper()
	rec := get(t, a, path, header...)
	wantStatus(t, rec, http.StatusOK, "")
	return decode[T](t, rec.Body.Bytes())
}

func adminDetail(t *testing.T, a *API, id int64, who []string) adminTournamentDetailJSON {
	t.Helper()
	rec := get(t, a, fmt.Sprintf("/api/admin/quali/%d", id), who...)
	wantStatus(t, rec, http.StatusOK, "")
	return decode[adminTournamentDetailJSON](t, rec.Body.Bytes())
}

func TestTournamentCurrentLikeTheOriginal(t *testing.T) {
	a, _, _ := qualiAPI(t)
	rec := get(t, a, "/api/public/tournament-current")
	wantStatus(t, rec, http.StatusOK, "")
	if rec.Header().Get("ETag") == "" {
		t.Error("no ETag")
	}
	for _, field := range []string{`"gamesPerMatch":6`, `"publicVisible":true`, `"timerEndsAt":null`, `"decksPublished":false`,
		`"currentRound":0`, `"roundsTotal":3`, `"status":"setup"`, `"registrationOpen":true`, `"rounds":[]`} {
		if !strings.Contains(rec.Body.String(), field) {
			t.Errorf("tournament-current lacks %s:\n%s", field, rec.Body)
		}
	}
	cur := decode[tournamentCurrentJSON](t, rec.Body.Bytes())
	if len(cur.Standings) != 2 || cur.Standings[0].Name != "Wolkenschmiede Würzburg" || cur.Standings[0].Rank != 1 || !cur.Standings[0].CheckedIn {
		t.Errorf("standings = %+v", cur.Standings)
	}
	team := getJSON[tournamentTeamJSON](t, a, "/api/public/tournament-current/team/federkiel-freiburg")
	if team.Team.Name != "Federkiel Freiburg" || len(team.Players) != 5 || *team.Players[0].Nickname != "Feder" {
		t.Errorf("team = %+v", team)
	}
	wantStatus(t, get(t, a, "/api/public/tournament-current/team/glimmer-gang"), http.StatusNotFound, "not_found")
}

func TestQualiRegisterValidates(t *testing.T) {
	a, _, ses := qualiAPI(t)
	cases := []struct{ body, field string }{
		{`{"teamName":"X"}`, "teamName"},
		{strings.Replace(registration("Neu", 5), "kontakt@example.org", "kontakt", 1), "email"},
		{strings.Replace(registration("Neu", 5), "Kim Kontakt", " ", 1), "managerName"},
		{strings.Replace(registration("Neu", 5), "kim.k", "kim k", 1), "discordUsername"},
		{registration("Neu", 4), "players"},
		{registration("Neu", 9), "players"},
		{strings.Replace(registration("Neu", 5), "Spieler 2", "spieler 1", 1), "players.1.name"},
		{strings.Replace(registration("Neu", 5), `"Spieler 3"`, `"  "`, 1), "players.2.name"},
	}
	for _, c := range cases {
		rec := post(t, a, "/api/quali/register", c.body)
		wantStatus(t, rec, http.StatusBadRequest, "bad_request")
		if !strings.Contains(rec.Body.String(), `"field":"`+c.field+`"`) {
			t.Errorf("%s: %s, want field %s", c.body, rec.Body, c.field)
		}
	}
	rec := post(t, a, "/api/quali/register", registration("Funkelfeder Fulda", 5))
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), `"field":"teamName"`) {
		t.Errorf("taken name: %s", rec.Body)
	}
	wantStatus(t, post(t, a, "/api/quali/register", strings.Replace(registration("Bot", 5), `"players"`, `"website":"x","players"`, 1)), http.StatusOK, "")

	wantStatus(t, post(t, a, "/api/quali/register", registration("Tintenkleckse", 6)), http.StatusOK, "")
	d := adminDetail(t, a, tournamentID(t, a), ses.admin)
	if len(d.Registrations) != 2 || d.Registrations[1].TeamName != "Tintenkleckse" || len(d.Registrations[1].Players) != 6 ||
		*d.Registrations[1].Discord != "kim.k" {
		t.Fatalf("registrations = %+v (the honeypot one must not count)", d.Registrations)
	}
	for i := 0; i < 3; i++ {
		post(t, a, "/api/quali/register", registration(fmt.Sprintf("Team %d", i), 5))
	}
	wantStatus(t, post(t, a, "/api/quali/register", registration("Noch eins", 5)), http.StatusTooManyRequests, "")

	a.now = func() time.Time { return qualiNow.AddDate(0, 1, 0) }
	a.limits = limits{}
	wantStatus(t, post(t, a, "/api/quali/register", registration("Zu spät", 5)), http.StatusConflict, "conflict")
}

func TestQualiApproveInvitesTheManager(t *testing.T) {
	a, s, ses := qualiAPI(t)
	mails := &fakeMail{sent: make(chan sentMail, 4)}
	a.WithMail(mails)
	id := tournamentID(t, a)
	d := adminDetail(t, a, id, ses.admin)
	wantStatus(t, post(t, a, fmt.Sprintf("/api/admin/quali/registrations/%d/approve", d.Registrations[0].ID), `{}`, ses.quali...), http.StatusForbidden, "")
	rec := post(t, a, fmt.Sprintf("/api/admin/quali/registrations/%d/approve", d.Registrations[0].ID), `{}`, ses.admin...)
	wantStatus(t, rec, http.StatusOK, "")
	ap := decode[adminApprovalResponse](t, rec.Body.Bytes())
	if ap.Team.Slug != "funkelfeder-fulda" || !strings.HasPrefix(ap.Link, "https://liga.example/manager-signup#") || !ap.Mailed {
		t.Fatalf("approval = %+v", ap)
	}
	if m := <-mails.sent; m.to != "funkelfeder@example.org" || !strings.Contains(m.body, "Funkelfeder Fulda") {
		t.Errorf("invite mail = %+v", m)
	}
	token := ap.Link[strings.Index(ap.Link, "#")+1:]
	acc, session, err := s.UseToken(context.Background(), store.TokenInvite, token, "Kim", "hash", qualiNow)
	if err != nil || !acc.HasRole("manager") {
		t.Fatalf("signup = %+v, %v", acc, err)
	}
	q := getAs[managerQualiJSON](t, a, "/api/manager/team/funkelfeder-fulda/quali", cookieOf(session)...)
	if q.Tournament == nil || q.Participant == nil || q.Participant.Seed != 3 || !q.CanCheckIn || len(q.Players) != 5 || !q.RosterEditable {
		t.Fatalf("manager quali = %+v", q)
	}
	if cur := getJSON[tournamentCurrentJSON](t, a, "/api/public/tournament-current"); len(cur.Standings) != 3 {
		t.Errorf("standings = %+v", cur.Standings)
	}
	none := getAs[managerQualiJSON](t, a, "/api/manager/team/tintenfische-koeln/quali", ses.admin...)
	if none.Tournament != nil {
		t.Errorf("a team outside the tournament = %+v", none)
	}
}

func TestQualiApproveIntoKnownTeam(t *testing.T) {
	a, _, ses := qualiAPI(t)
	id := tournamentID(t, a)
	reg := adminDetail(t, a, id, ses.admin).Registrations[0]
	path := fmt.Sprintf("/api/admin/quali/registrations/%d/approve", reg.ID)
	teams := getAs[struct {
		Teams []struct {
			ID   int64  `json:"id"`
			Slug string `json:"slug"`
		} `json:"teams"`
	}](t, a, "/api/admin/teams", ses.admin...).Teams
	players := getAs[struct {
		Players []struct {
			ID   int64  `json:"id"`
			Slug string `json:"slug"`
		} `json:"players"`
	}](t, a, "/api/admin/players", ses.admin...).Players
	var team, player int64
	for _, x := range teams {
		if x.Slug == "glimmer-gang" {
			team = x.ID
		}
	}
	for _, x := range players {
		if x.Slug == "imke-schmitt" {
			player = x.ID
		}
	}

	wantStatus(t, post(t, a, path, fmt.Sprintf(`{"teamId":%d,"players":[%d]}`, team, player), ses.admin...), http.StatusBadRequest, "bad_request")
	wantStatus(t, post(t, a, path, fmt.Sprintf(`{"teamId":%d,"players":[%d,%d,null,null,null]}`, team, player, player), ses.admin...), http.StatusConflict, "conflict")
	wantStatus(t, post(t, a, path, `{"teamId":999999}`, ses.admin...), http.StatusBadRequest, "bad_request")

	rec := post(t, a, path, fmt.Sprintf(`{"teamId":%d,"players":[%d,null,null,null,null]}`, team, player), ses.admin...)
	wantStatus(t, rec, http.StatusOK, "")
	if ap := decode[adminApprovalResponse](t, rec.Body.Bytes()); ap.Team.Slug != "glimmer-gang" {
		t.Fatalf("approval = %+v", ap)
	}
	got := getJSON[tournamentTeamJSON](t, a, "/api/public/tournament-current/team/glimmer-gang")
	if len(got.Players) != 5 || !slices.ContainsFunc(got.Players, func(p tPlayerJSON) bool { return p.Slug == "imke-schmitt" }) {
		t.Errorf("roster = %+v", got.Players)
	}
	after := getAs[struct {
		Players []struct{} `json:"players"`
	}](t, a, "/api/admin/players", ses.admin...).Players
	if len(after) != len(players)+4 {
		t.Errorf("%d players after the approval, want 4 new ones beside %d", len(after), len(players))
	}
}

func TestQualiManagerAddsKnownPlayer(t *testing.T) {
	a, _, ses := qualiAPI(t)
	const base = "/api/manager/team/wolkenschmiede-wuerzburg/quali"
	list := getAs[[]rosterCandidateJSON](t, a, base+"/candidates?q=imke", ses.quali...)
	if len(list) != 1 || list[0].Slug != "imke-schmitt" || list[0].LastTeam == nil {
		t.Fatalf("candidates = %+v", list)
	}
	if short := getAs[[]rosterCandidateJSON](t, a, base+"/candidates?q=i", ses.quali...); len(short) != 0 {
		t.Errorf("one letter finds %+v", short)
	}
	body := fmt.Sprintf(`{"player":%d}`, list[0].ID)
	wantStatus(t, get(t, a, base+"/candidates?q=imke", ses.quali2...), http.StatusNotFound, "not_found")
	wantStatus(t, post(t, a, base+"/add", body, ses.quali2...), http.StatusNotFound, "not_found")
	wantStatus(t, post(t, a, base+"/add", `{}`, ses.quali...), http.StatusBadRequest, "bad_request")
	wantStatus(t, post(t, a, base+"/add", `{"player":999999}`, ses.quali...), http.StatusNotFound, "not_found")

	rec := post(t, a, base+"/add", body, ses.quali...)
	wantStatus(t, rec, http.StatusOK, "")
	players := decode[managerQualiJSON](t, rec.Body.Bytes()).Players
	i := slices.IndexFunc(players, func(p managerQualiPlayerJSON) bool { return p.ID == list[0].ID })
	if i < 0 || players[i].Editable {
		t.Errorf("roster = %+v, want the league player, whom their team keeps", players)
	}
	wantStatus(t, post(t, a, base+"/add", body, ses.quali...), http.StatusConflict, "conflict")
	if list = getAs[[]rosterCandidateJSON](t, a, base+"/candidates?q=imke", ses.quali...); len(list) != 0 {
		t.Errorf("a player on the roster is offered: %+v", list)
	}
}

func TestQualiRoundDualReportAndConflict(t *testing.T) {
	a, _, ses := qualiAPI(t)
	id := tournamentID(t, a)
	base := fmt.Sprintf("/api/admin/quali/%d", id)
	wantStatus(t, post(t, a, base+"/rounds", `{}`, ses.admin...), http.StatusOK, "")
	rec := post(t, a, base+"/timer", `{}`, ses.admin...)
	wantStatus(t, rec, http.StatusOK, "")

	cur := getJSON[tournamentCurrentJSON](t, a, "/api/public/tournament-current")
	if cur.Tournament.Status != "running" || cur.Tournament.CurrentRound != 1 || len(cur.Rounds) != 1 {
		t.Fatalf("tournament = %+v", cur.Tournament)
	}
	if want := qualiNow.Add(60 * time.Minute).UnixMilli(); cur.Tournament.TimerEndsAt == nil || *cur.Tournament.TimerEndsAt != want {
		t.Errorf("timerEndsAt = %v, want %d", cur.Tournament.TimerEndsAt, want)
	}
	p := cur.Rounds[0].Pairings[0]
	if p.TeamA != "Wolkenschmiede Würzburg" || *p.TeamB != "Federkiel Freiburg" || *p.Table != 1 || p.ResultStatus != "pending" || p.Outcome != nil {
		t.Fatalf("pairing = %+v", p)
	}
	report := func(team string, who []string, gamesFor, against int) *managerQualiJSON {
		rec := post(t, a, "/api/manager/team/"+team+"/quali/report",
			fmt.Sprintf(`{"pairing":%d,"gamesFor":%d,"gamesAgainst":%d}`, p.ID, gamesFor, against), who...)
		wantStatus(t, rec, http.StatusOK, "")
		q := decode[managerQualiJSON](t, rec.Body.Bytes())
		return &q
	}
	wantStatus(t, post(t, a, "/api/manager/team/federkiel-freiburg/quali/report", fmt.Sprintf(`{"pairing":%d,"gamesFor":5,"gamesAgainst":2}`, p.ID), ses.quali2...),
		http.StatusBadRequest, "bad_request")
	wantStatus(t, post(t, a, "/api/manager/team/federkiel-freiburg/quali/report", fmt.Sprintf(`{"pairing":%d,"gamesFor":1,"gamesAgainst":1}`, p.ID), ses.quali...),
		http.StatusNotFound, "not_found")

	if q := report("wolkenschmiede-wuerzburg", ses.quali, 4, 2); q.Matches[0].Status != "reported" || q.Matches[0].Own.GamesFor != 4 || q.Matches[0].TheirsIn {
		t.Fatalf("after A's report = %+v", q.Matches[0])
	}
	if hidden := getJSON[tournamentCurrentJSON](t, a, "/api/public/tournament-current").Rounds[0].Pairings[0]; hidden.AGameWins != 0 || hidden.ResultStatus != "reported" {
		t.Errorf("a single report is public: %+v", hidden)
	}
	q := report("federkiel-freiburg", ses.quali2, 4, 2)
	if m := q.Matches[0]; m.Status != "conflict" || m.Theirs == nil || m.Theirs.GamesFor != 2 || m.Own.GamesFor != 4 || m.IsA {
		t.Fatalf("after B's report = %+v", m)
	}
	cur = getJSON[tournamentCurrentJSON](t, a, "/api/public/tournament-current")
	if !cur.Rounds[0].Pairings[0].ReportConflict {
		t.Error("the conflict isn't shown")
	}
	d := adminDetail(t, a, id, ses.admin)
	if d.Conflicts != 1 || d.Rounds[0].Pairings[0].ReportB.GamesB != 4 || d.CanStartRound || *d.Blocked != blockedOpen {
		t.Fatalf("admin detail = %+v", d)
	}
	wantStatus(t, post(t, a, fmt.Sprintf("/api/admin/quali/pairings/%d/result", p.ID), `{"gamesA":4,"gamesB":2}`, ses.admin...), http.StatusOK, "")
	cur = getJSON[tournamentCurrentJSON](t, a, "/api/public/tournament-current")
	if p := cur.Rounds[0].Pairings[0]; p.AGameWins != 4 || p.BGameWins != 2 || *p.Outcome != "a" || p.ReportConflict || cur.Rounds[0].Status != "complete" {
		t.Errorf("resolved pairing = %+v", p)
	}
	if top := cur.Standings[0]; top.Name != "Wolkenschmiede Würzburg" || top.MatchPoints != 3 || top.Wins != 1 {
		t.Errorf("standings = %+v", cur.Standings)
	}
	wantStatus(t, post(t, a, "/api/manager/team/federkiel-freiburg/quali/report", fmt.Sprintf(`{"pairing":%d,"gamesFor":2,"gamesAgainst":4}`, p.ID), ses.quali2...),
		http.StatusConflict, "conflict")
}

func TestQualiDeckCheckNamesIgnoredLines(t *testing.T) {
	a, _, ses := qualiAPI(t)
	rec := post(t, a, "/api/manager/team/wolkenschmiede-wuerzburg/quali/decks/check",
		`{"list":"Characters (4)\n4 Goofy - Ghost Hunter\nAriel - On Human Legs"}`, ses.quali...)
	wantStatus(t, rec, http.StatusOK, "")
	if got := decode[deckCheckJSON](t, rec.Body.Bytes()).Ignored; !slices.Equal(got, []decks.Skipped{{LineNo: 3, Text: "Ariel - On Human Legs"}}) {
		t.Errorf("ignored = %+v", got)
	}
}

func TestQualiDecksPublicOnlyAfterTheFinish(t *testing.T) {
	a, _, ses := qualiAPI(t)
	id := tournamentID(t, a)
	closed := getJSON[tournamentDecksJSON](t, a, "/api/public/tournament-current/decks")
	if !closed.Closed || len(closed.Teams) != 0 || closed.Tournament.Slug != "qualifikation-saison-3" {
		t.Fatalf("decks before the start = %+v", closed)
	}
	wantStatus(t, post(t, a, "/api/manager/team/wolkenschmiede-wuerzburg/quali/decks/1/delete", `{}`, ses.quali...), http.StatusOK, "")
	base := fmt.Sprintf("/api/admin/quali/%d", id)
	wantStatus(t, post(t, a, base+"/rounds", `{}`, ses.admin...), http.StatusOK, "")
	wantStatus(t, post(t, a, "/api/manager/team/wolkenschmiede-wuerzburg/quali/decks/2/delete", `{}`, ses.quali...), http.StatusConflict, "conflict")

	inks := getJSON[tournamentDecksJSON](t, a, "/api/public/tournament-current/decks")
	if !inks.Closed || len(inks.Teams) != 2 || len(inks.Teams[1].Decks) != 2 {
		t.Fatalf("decks while running = %+v", inks)
	}
	for _, team := range inks.Teams {
		for _, d := range team.Decks {
			if len(d.Cards) != 0 || d.CardCount != nil || d.DeckName != nil || d.Inks == "" {
				t.Errorf("deck while running shows more than its inks: %+v", d)
			}
		}
	}

	pairing := getJSON[tournamentCurrentJSON](t, a, "/api/public/tournament-current").Rounds[0].Pairings[0].ID
	wantStatus(t, post(t, a, fmt.Sprintf("/api/admin/quali/pairings/%d/result", pairing), `{"intentionalDraw":true}`, ses.admin...), http.StatusOK, "")
	wantStatus(t, post(t, a, base+"/finish", `{}`, ses.admin...), http.StatusOK, "")
	open := getJSON[tournamentDecksJSON](t, a, "/api/public/tournament-current/decks")
	if open.Closed || len(open.Teams) != 2 {
		t.Fatalf("decks after the finish = %+v", open)
	}
	d := open.Teams[0].Decks[0]
	if d.CardCount == nil || len(d.Cards) == 0 || d.PlayerName == "" || !strings.Contains(d.Inks, ",") {
		t.Errorf("public deck = %+v", d)
	}
	cur := getJSON[tournamentCurrentJSON](t, a, "/api/public/tournament-current")
	if !cur.Tournament.DecksPublished || cur.Tournament.Status != "complete" || cur.Standings[0].Draws != 1 {
		t.Errorf("finished tournament = %+v %+v", cur.Tournament, cur.Standings)
	}
}

func TestAdminTournamentCRUD(t *testing.T) {
	a, _, ses := qualiAPI(t)
	rec := post(t, a, "/api/admin/quali", `{"name":" ","roundsTotal":3}`, ses.admin...)
	wantStatus(t, rec, http.StatusBadRequest, "bad_request")
	rec = post(t, a, "/api/admin/quali", `{"name":"Quali 4","roundsTotal":4,"roundMinutes":75,"seasonId":2,"startsAt":"2027-06-01T09:00:00+02:00"}`, ses.admin...)
	wantStatus(t, rec, http.StatusOK, "")
	d := decode[adminTournamentDetailJSON](t, rec.Body.Bytes())
	if d.Tournament.Slug != "quali-4" || *d.Tournament.StartsAt != "2027-06-01T07:00:00Z" || !d.Tournament.Public || d.Tournament.RegistrationOpen {
		t.Fatalf("created = %+v", d.Tournament)
	}
	base := fmt.Sprintf("/api/admin/quali/%d", d.Tournament.ID)
	wantStatus(t, post(t, a, base, `{"name":"Quali 4","roundsTotal":20}`, ses.admin...), http.StatusBadRequest, "bad_request")
	rec = post(t, a, base, `{"name":"Quali Vier","roundsTotal":5,"registrationOpen":true,"registrationUntil":"2027-01-10T20:00"}`, ses.admin...)
	wantStatus(t, rec, http.StatusOK, "")
	if d := decode[adminTournamentDetailJSON](t, rec.Body.Bytes()); d.Tournament.Name != "Quali Vier" || d.Tournament.RoundsTotal != 5 || d.Tournament.Slug != "quali-4" ||
		d.Tournament.RegistrationUntil == nil || *d.Tournament.RegistrationUntil != "2027-01-10T19:00:00Z" {
		t.Errorf("updated = %+v", d.Tournament)
	}
	list := getAs[struct {
		Tournaments []adminTournamentJSON `json:"tournaments"`
	}](t, a, "/api/admin/quali", ses.admin...)
	if len(list.Tournaments) != 2 || list.Tournaments[0].ID != d.Tournament.ID {
		t.Errorf("tournaments = %+v", list.Tournaments)
	}
	wantStatus(t, post(t, a, base+"/delete", `{}`, ses.admin...), http.StatusNoContent, "")
	wantStatus(t, get(t, a, base, ses.admin...), http.StatusNotFound, "not_found")
}
