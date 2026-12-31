package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"inkwell/internal/draft"
	"inkwell/internal/store"
)

var duelKickoff = time.Date(2027, 3, 25, 18, 0, 0, 0, time.UTC)

type duelFixture struct {
	a                *API
	admin, ma, mb    []string
	plain, anonymous []string
}

const duelLegalList = "4 Card 01\n4 Card 02\n4 Card 03\n4 Card 04\n4 Card 05\n4 Card 06\n4 Card 07\n4 Card 08\n" +
	"4 Card 09\n4 Card 10\n4 Card 11\n4 Card 12\n4 Card 13\n4 Card 14\n4 Card 15"

// duelAPI: dach2027 match 1 (crows v bears, matchday 1) at duelKickoff;
// players 1–4 on crows and 11–14 on bears, each with a legal deck 100+id.
func duelAPI(t *testing.T) duelFixture {
	t.Helper()
	a, s := newTestAPI(t)
	login := duelKickoff.Add(-24 * time.Hour)
	_, admin := loggedInAt(t, s, login, "admin@example.org", "admin")
	ma, maSession := loggedInAt(t, s, login, "crows@example.org", "manager")
	mb, mbSession := loggedInAt(t, s, login, "bears@example.org", "manager")
	_, plain := loggedInAt(t, s, login, "fan@example.org")
	exec(t, s, fmt.Sprintf(`
		INSERT INTO seasons (id, name, is_current, competition_format) VALUES (4, 'Saison 4', 1, 'dach2027');
		INSERT INTO teams (id, slug, name, country) VALUES (1, 'crows', 'Crows', 'DE'), (2, 'bears', 'Bears', 'AT');
		INSERT INTO season_teams (season_id, team_id, division) VALUES (4, 1, 1), (4, 2, 1);
		INSERT INTO matchdays (id, season_id, no, date_from, date_to) VALUES (1, 4, 1, '2027-03-22', '2027-04-04');
		INSERT INTO team_managers (team_id, account_id, added_at) VALUES (1, %d, '2027-01-01T00:00:00Z'), (2, %d, '2027-01-01T00:00:00Z');
		INSERT INTO matches (id, season_id, matchday_id, stage, team_a, team_b, scheduled_at)
			VALUES (1, 4, 1, 'regular', 1, 2, '2027-03-25T18:00:00Z');
		INSERT INTO sets (code, lorcast_id, name, released_at) VALUES ('1', 'set_1', 'One', '2023-08-18');`, ma.ID, mb.ID))
	for i := 1; i <= 15; i++ {
		exec(t, s, fmt.Sprintf(`INSERT INTO cards (id, set_code, collector_number, name, match_key, cost, ink, inkable, types, rarity, core_legality)
			VALUES ('c%d', '1', '%d', 'Card %02d', 'card %02d', 1, 'amber', 1, 'Character', 'Common', 'legal')`, i, i, i, i))
	}
	for _, side := range []struct{ team, base int64 }{{1, 0}, {2, 10}} {
		for i := int64(1); i <= 4; i++ {
			p := side.base + i
			exec(t, s, fmt.Sprintf(`
				INSERT INTO players (id, slug, name) VALUES (%[1]d, 'p%[1]d', 'Spieler %[1]d');
				INSERT INTO player_attestations (player_id, kind, attested_at) VALUES (%[1]d, 'min_age_13', '2027-01-01T00:00:00Z');
				INSERT INTO roster_memberships (season_id, team_id, player_id, kind, joined_at, effective_matchday)
					VALUES (4, %[2]d, %[1]d, 'initial', '2027-02-01T00:00:00Z', 0);
				INSERT INTO deck_submissions (id, match_id, team_id, slot, player_id, inks, list, submitted_at)
					VALUES (%[3]d, 1, %[2]d, %[4]d, %[1]d, 'amber', '%[5]s', '2027-03-25T12:00:00Z');`,
				p, side.team, 100+p, i, duelLegalList+fmt.Sprintf("\n# SECRET-%d", p)))
		}
	}
	at(a, duelKickoff.Add(-2*time.Hour))
	return duelFixture{a: a, admin: cookieOf(admin), ma: cookieOf(maSession), mb: cookieOf(mbSession), plain: cookieOf(plain)}
}

func duelLineupJSON(base int) string {
	var parts []string
	for i := 1; i <= 4; i++ {
		parts = append(parts, fmt.Sprintf(`{"player":%d,"deck":%d}`, base+i, 100+base+i))
	}
	return `{"type":"lineup","lineup":[` + strings.Join(parts, ",") + `]}`
}

func TestDuelOverHTTP(t *testing.T) {
	f := duelAPI(t)
	rec := get(t, f.a, "/api/duel/1")
	wantStatus(t, rec, http.StatusOK, "")
	if v := decode[draft.DuelView](t, rec.Body.Bytes()); v.Phase != draft.DuelPhaseLineup || v.Viewer.Role != draft.RoleSpectator {
		t.Fatalf("spectator view: %+v", v)
	}

	wantStatus(t, post(t, f.a, "/api/duel/1", duelLineupJSON(0)), http.StatusUnauthorized, "")
	wantStatus(t, post(t, f.a, "/api/duel/1", duelLineupJSON(0), f.plain...), http.StatusForbidden, "")
	wantStatus(t, post(t, f.a, "/api/duel/1", duelLineupJSON(0), f.mb...), http.StatusBadRequest, "")
	wantStatus(t, post(t, f.a, "/api/duel/1", `{"type":"nonsense"}`, f.ma...), http.StatusBadRequest, "")
	wantStatus(t, post(t, f.a, "/api/duel/1", `not json`, f.ma...), http.StatusBadRequest, "")

	rec = post(t, f.a, "/api/duel/1", duelLineupJSON(0), f.ma...)
	wantStatus(t, rec, http.StatusOK, "")
	own := decode[draft.DuelView](t, rec.Body.Bytes())
	if own.Lineups.A.Players == nil || len(*own.Lineups.A.Players) != 4 || own.Viewer.Side == nil || *own.Viewer.Side != draft.SideA {
		t.Fatalf("own view after the lineup: %+v", own.Lineups.A)
	}
	wantStatus(t, post(t, f.a, "/api/duel/1", duelLineupJSON(10), f.mb...), http.StatusOK, "")

	for name, who := range map[string][]string{"opponent": f.mb, "fan": f.plain, "anonymous": nil} {
		body := get(t, f.a, "/api/duel/1", who...).Body.String()
		noneOf(t, name, body, `SECRET-1"`, `SECRET-2"`, `Spieler 1"`, `"deck":101`)
	}
	at(f.a, duelKickoff.Add(-25*time.Minute))
	revealed := get(t, f.a, "/api/duel/1", f.mb...).Body.String()
	if !strings.Contains(revealed, "Spieler 1") {
		t.Error("no reveal for the opponent at T−30")
	}
	noneOf(t, "opponent after the reveal", revealed, `SECRET-1"`, `SECRET-4"`, `"deck":101`)
	if v := decode[draft.DuelView](t, []byte(revealed)); v.Lineups.A.Players == nil || (*v.Lineups.A.Players)[0].List != nil {
		t.Error("the opponent reads a list at the reveal")
	}

	// Nothing else serves a duel's decks before publication.
	for _, path := range []string{"/api/room/1", "/api/room/1/decks/101", "/api/room/1/decks/101/pdf"} {
		wantStatus(t, get(t, f.a, path, f.mb...), http.StatusConflict, "duel_room")
	}
	for _, path := range []string{"/api/public/deck/101", "/api/public/deck/101/pdf"} {
		wantStatus(t, get(t, f.a, path), http.StatusNotFound, "")
	}
	noneOf(t, "public decks", get(t, f.a, "/api/public/decks?season=4").Body.String(), "SECRET", "p1")

	if m := getJSON[matchDetailResponse](t, f.a, "/api/public/match/1"); m.Format != draft.FormatDACH2027 {
		t.Errorf("match detail format %q", m.Format)
	}
}

func TestDuelDecksStayHiddenUntilPublication(t *testing.T) {
	f := duelAPI(t)
	do := func(who []string, cmds ...string) {
		t.Helper()
		for _, c := range cmds {
			wantStatus(t, post(t, f.a, "/api/duel/1", c, who...), http.StatusOK, "")
		}
	}
	revision := func() int64 {
		t.Helper()
		return decode[draft.DuelView](t, get(t, f.a, "/api/duel/1").Body.Bytes()).Result.Revision
	}
	decks := func(when string, public bool) {
		t.Helper()
		want := http.StatusNotFound
		if public {
			want = http.StatusOK
		}
		// Who takes part gets no more here than anyone else.
		for name, who := range map[string][]string{"visitor": nil, "opponent": f.mb, "admin": f.admin} {
			for _, id := range []int{101, 104, 111, 114} {
				for _, path := range []string{fmt.Sprintf("/api/public/deck/%d", id), fmt.Sprintf("/api/public/deck/%d/pdf", id)} {
					if rec := get(t, f.a, path, who...); rec.Code != want {
						t.Errorf("%s: GET %s as %s = %d, want %d", when, path, name, rec.Code, want)
					}
				}
			}
		}
		if n := len(getJSON[decksResponse](t, f.a, "/api/public/decks?season=4").Decks); (n == 8) != public || !public && n != 0 {
			t.Errorf("%s: %d decks listed", when, n)
		}
		if m := getJSON[matchDetailResponse](t, f.a, "/api/public/match/1"); (len(m.Decks["a"]) == 4 && len(m.Decks["b"]) == 4) != public || !public && len(m.Decks["a"])+len(m.Decks["b"]) != 0 {
			t.Errorf("%s: match page lists %+v", when, m.Decks)
		}
		if n := len(getJSON[playerDetailResponse](t, f.a, "/api/player/p1").PlayedDecks); (n == 1) != public {
			t.Errorf("%s: player page lists %d decks", when, n)
		}
	}

	do(f.ma, duelLineupJSON(0))
	do(f.mb, duelLineupJSON(10))
	decks("lineups in", false)
	at(f.a, duelKickoff.Add(-10*time.Minute))
	do(f.ma, `{"type":"check_in"}`)
	do(f.mb, `{"type":"check_in"}`)
	do(f.ma, `{"type":"roll","value":15}`)
	do(f.mb, `{"type":"roll","value":3}`)
	do(f.ma, `{"type":"seat","player":1}`)
	decks("first seat", false)
	do(f.mb, `{"type":"seat","player":11}`, `{"type":"seat","player":12}`)
	do(f.ma, `{"type":"seat","player":2}`)
	do(f.mb, `{"type":"seat","player":13}`)
	do(f.ma, `{"type":"seat","player":3}`)
	at(f.a, duelKickoff)
	for table := 1; table <= 4; table++ {
		do(f.ma, fmt.Sprintf(`{"type":"start","table":%d}`, table), fmt.Sprintf(`{"type":"game","table":%d,"game":1,"winner":"a"}`, table))
		decks(fmt.Sprintf("table %d played", table), false)
		do(f.mb, fmt.Sprintf(`{"type":"choose","table":%d,"game":2,"onPlay":"b"}`, table))
		do(f.ma, fmt.Sprintf(`{"type":"game","table":%d,"game":2,"winner":"a"}`, table))
	}
	decks("all played", false)
	do(f.ma, fmt.Sprintf(`{"type":"confirm","revision":%d}`, revision()))
	decks("one team confirmed", false)
	do(f.mb, fmt.Sprintf(`{"type":"confirm","revision":%d}`, revision()))
	decks("published", true)

	official := getJSON[matchDetailResponse](t, f.a, "/api/public/match/1").Dach.Revision
	wantStatus(t, post(t, f.a, "/api/admin/results/1/reopen", fmt.Sprintf(`{"revision":%d,"reason":"Tippfehler"}`, official), f.admin...), http.StatusOK, "")
	decks("reopened", false)
}

func TestDuelOptions(t *testing.T) {
	f := duelAPI(t)
	wantStatus(t, get(t, f.a, "/api/duel/1/options"), http.StatusForbidden, "")
	wantStatus(t, get(t, f.a, "/api/duel/1/options", f.plain...), http.StatusForbidden, "")
	type options map[string][]duelOptionJSON
	own := decode[options](t, get(t, f.a, "/api/duel/1/options", f.ma...).Body.Bytes())
	if len(own["a"]) != 4 || len(own["b"]) != 0 || len(own["a"][0].Decks) != 1 || !own["a"][0].Decks[0].Legal || !own["a"][0].Eligible {
		t.Errorf("manager options: %+v", own)
	}
	all := decode[options](t, get(t, f.a, "/api/duel/1/options", f.admin...).Body.Bytes())
	if len(all["a"]) != 4 || len(all["b"]) != 4 {
		t.Errorf("admin options: %+v", all)
	}
	noneOf(t, "options", get(t, f.a, "/api/duel/1/options", f.ma...).Body.String(), "SECRET", "Card 01")
}

func TestDuelAndLegacyRoomsStayApart(t *testing.T) {
	f := roomAPI(t, "regular")
	wantStatus(t, get(t, f.a, "/api/duel/1"), http.StatusConflict, "legacy_room")
	wantStatus(t, post(t, f.a, "/api/duel/1", `{"type":"open"}`, f.admin...), http.StatusConflict, "legacy_room")
	wantStatus(t, get(t, f.a, "/api/room/1"), http.StatusOK, "")
	if m := getJSON[matchDetailResponse](t, f.a, "/api/public/match/1"); m.Format != "" {
		t.Errorf("legacy match format %q", m.Format)
	}
	wantStatus(t, get(t, f.a, "/api/duel/999"), http.StatusNotFound, "")
}

func TestDuelEventsStream(t *testing.T) {
	f := duelAPI(t)
	srv := httptest.NewServer(f.a)
	t.Cleanup(srv.Close)
	t.Cleanup(f.a.Close)
	open := func(who []string) <-chan sseEvent {
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/duel/1/events", nil)
		for i := 0; i+1 < len(who); i += 2 {
			req.Header.Set(who[i], who[i+1])
		}
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
			t.Fatalf("events: %d", resp.StatusCode)
		}
		return readEvents(t, resp.Body)
	}
	spectator, opponent := open(nil), open(f.mb)
	for _, ch := range []<-chan sseEvent{spectator, opponent} {
		if e := next(t, ch); e.name != "state" || e.id != "0" {
			t.Fatalf("first event: %+v", e)
		}
	}
	wantStatus(t, post(t, f.a, "/api/duel/1", duelLineupJSON(0), f.ma...), http.StatusOK, "")
	for name, ch := range map[string]<-chan sseEvent{"spectator": spectator, "opponent": opponent} {
		e := next(t, ch)
		v := decode[draft.DuelView](t, []byte(e.data))
		if e.id != "1" || !v.Lineups.A.Submitted || v.Lineups.A.Players != nil {
			t.Errorf("%s after the lineup: id %s, %+v", name, e.id, v.Lineups.A)
		}
		noneOf(t, name, e.data, "SECRET-1", "Spieler 1\"")
	}
	wantStatus(t, get(t, f.a, "/api/room/1/events"), http.StatusConflict, "duel_room")
}

func duelStream(t *testing.T, srv *httptest.Server, who []string) <-chan sseEvent {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/duel/1/events", nil)
	for i := 0; i+1 < len(who); i += 2 {
		req.Header.Set(who[i], who[i+1])
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("events: %d", resp.StatusCode)
	}
	return readEvents(t, resp.Body)
}

// awaitDuel reads ch until a state satisfies ok, for at most 3s.
func awaitDuel(t *testing.T, ch <-chan sseEvent, what string, ok func(v draft.DuelView, data string) bool) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case e, open := <-ch:
			if !open {
				t.Fatalf("%s: stream ended", what)
			}
			if e.name == "state" && ok(decode[draft.DuelView](t, []byte(e.data)), e.data) {
				return
			}
		case <-deadline:
			t.Fatalf("%s: not within 3s", what)
		}
	}
}

func TestDuelStreamStartsWithoutTheHubsRoom(t *testing.T) {
	f := duelAPI(t)
	var failing atomic.Bool
	failing.Store(true)
	load := f.a.hub.loadDuel
	f.a.hub.loadDuel = func(ctx context.Context, id int64, now time.Time) (draft.DuelRoom, error) {
		if failing.Load() {
			return draft.DuelRoom{}, context.DeadlineExceeded
		}
		return load(ctx, id, now)
	}
	srv := httptest.NewServer(f.a)
	t.Cleanup(srv.Close)
	t.Cleanup(f.a.Close)
	spectator := duelStream(t, srv, nil)
	e := next(t, spectator)
	if v := decode[draft.DuelView](t, []byte(e.data)); e.name != "state" || e.id != "0" || v.Viewer.Role != draft.RoleSpectator {
		t.Fatalf("first event while the hub can't load the room: %+v", e)
	}
	failing.Store(false)
	wantStatus(t, post(t, f.a, "/api/duel/1", duelLineupJSON(0), f.ma...), http.StatusOK, "")
	awaitDuel(t, spectator, "the lineup", func(v draft.DuelView, data string) bool {
		noneOf(t, "spectator", data, "SECRET-1", `Spieler 1"`)
		return v.Lineups.A.Submitted
	})
}

func TestDuelStreamRechecksRosterAndRights(t *testing.T) {
	f := duelAPI(t)
	old := sseViewerCheck
	sseViewerCheck = 100 * time.Millisecond
	t.Cleanup(func() { sseViewerCheck = old })
	srv := httptest.NewServer(f.a)
	t.Cleanup(srv.Close)
	t.Cleanup(f.a.Close)
	wantStatus(t, post(t, f.a, "/api/duel/1", duelLineupJSON(10), f.mb...), http.StatusOK, "")

	own := duelStream(t, srv, f.mb)
	e := next(t, own)
	if v := decode[draft.DuelView](t, []byte(e.data)); v.Viewer.Role != draft.RoleTeam || v.Lineups.B.Players == nil ||
		!strings.Contains(e.data, "SECRET-11") {
		t.Fatalf("own stream at the start: %s", e.data)
	}

	exec(t, f.a.store, "UPDATE players SET name = 'Umbenannt 11' WHERE id = 11")
	awaitDuel(t, own, "the renamed player", func(_ draft.DuelView, data string) bool {
		return strings.Contains(data, "Umbenannt 11")
	})

	exec(t, f.a.store, "DELETE FROM team_managers WHERE team_id = 2")
	awaitDuel(t, own, "the revoked manager", func(v draft.DuelView, data string) bool {
		if v.Viewer.Role == draft.RoleTeam {
			return false
		}
		if v.Lineups.B.Players != nil || len(v.Viewer.Can) != 0 {
			t.Errorf("after the revocation the stream still shows the side: %s", data)
		}
		noneOf(t, "revoked manager", data, "SECRET-11", `"deck":111`, "Umbenannt 11")
		return true
	})
	wantStatus(t, post(t, f.a, "/api/duel/1", duelLineupJSON(10), f.mb...), http.StatusForbidden, "")
}

// The first call makes a judge watching the duel its judge, a reset undoes that.
func TestDuelStreamFollowsCallsAndResets(t *testing.T) {
	f := duelAPI(t)
	srv := httptest.NewServer(f.a)
	t.Cleanup(srv.Close)
	t.Cleanup(f.a.Close)
	_, session := loggedInAt(t, f.a.store, duelKickoff.Add(-24*time.Hour), "judge@example.org", "judge")
	wantStatus(t, post(t, f.a, "/api/duel/1", duelLineupJSON(0), f.ma...), http.StatusOK, "")
	wantStatus(t, post(t, f.a, "/api/duel/1", duelLineupJSON(10), f.mb...), http.StatusOK, "")
	at(f.a, duelKickoff.Add(-15*time.Minute))
	judge := duelStream(t, srv, cookieOf(session))
	role := func(want string) func(draft.DuelView, string) bool {
		return func(v draft.DuelView, _ string) bool {
			return v.Viewer.Role == want && (v.Escalations != nil) == (want == draft.RoleJudge)
		}
	}
	awaitDuel(t, judge, "watching", role(draft.RoleSpectator))
	wantStatus(t, post(t, f.a, "/api/duel/1", `{"type":"escalate","note":"Regelfrage"}`, f.ma...), http.StatusOK, "")
	awaitDuel(t, judge, "the first call", role(draft.RoleJudge))
	wantStatus(t, post(t, f.a, "/api/duel/1", `{"type":"reset","note":"Neustart"}`, f.admin...), http.StatusOK, "")
	reset := next(t, judge)
	if v := decode[draft.DuelView](t, []byte(reset.data)); v.Viewer.Role != draft.RoleSpectator {
		t.Errorf("right after the reset the judge is %s", v.Viewer.Role)
	}
}

// A stream can load a room and be handed a newer one by the hub: a judge's
// rights fit the room that is sent.
func TestDuelStreamRightsFitTheRoomSent(t *testing.T) {
	const call, reset = `{"type":"escalate","note":"Regelfrage"}`, `{"type":"reset","note":"Neustart"}`
	for _, tc := range []struct {
		name            string
		before, between string
		want            string
	}{
		{"a call in between", "", call, draft.RoleJudge},
		{"a reset in between", call, reset, draft.RoleSpectator},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := duelAPI(t)
			_, session := loggedInAt(t, f.a.store, duelKickoff.Add(-24*time.Hour), "judge@example.org", "judge")
			command := func(body string, who []string) {
				wantStatus(t, post(t, f.a, "/api/duel/1", body, who...), http.StatusOK, "")
			}
			command(duelLineupJSON(0), f.ma)
			command(duelLineupJSON(10), f.mb)
			at(f.a, duelKickoff.Add(-15*time.Minute))
			if tc.before != "" {
				command(tc.before, f.ma)
			}
			// The hub loads its own copy after the stream loaded the room.
			load, once := f.a.hub.loadDuel, sync.Once{}
			f.a.hub.loadDuel = func(ctx context.Context, id int64, now time.Time) (draft.DuelRoom, error) {
				once.Do(func() {
					if _, err := f.a.store.DuelCommand(ctx, 1, decode[draft.DuelCommand](t, []byte(tc.between)), store.DuelWho{Account: ptrTo(int64(1)), Admin: true}, now); err != nil {
						t.Error(err)
					}
				})
				return load(ctx, id, now)
			}
			srv := httptest.NewServer(f.a)
			t.Cleanup(srv.Close)
			t.Cleanup(f.a.Close)
			e := next(t, duelStream(t, srv, cookieOf(session)))
			if v := decode[draft.DuelView](t, []byte(e.data)); v.Viewer.Role != tc.want || (v.Escalations != nil) != (tc.want == draft.RoleJudge) {
				t.Errorf("first event %s: %s, escalations %v", e.id, v.Viewer.Role, v.Escalations)
			}
		})
	}
}

func TestDuelCommandBodyLimits(t *testing.T) {
	f := duelAPI(t)
	cmd := func(typ string, note int) string {
		return fmt.Sprintf(`{"type":%q,"revision":1,"note":%q}`, typ, strings.Repeat("ä", note))
	}
	rec := post(t, f.a, "/api/duel/1", cmd("dispute", 501), f.ma...)
	wantStatus(t, rec, http.StatusBadRequest, "")
	if !strings.Contains(rec.Body.String(), `"note"`) {
		t.Errorf("a long dispute note: %s", rec.Body)
	}
	if rec = post(t, f.a, "/api/duel/1", cmd("confirm", 1000), f.ma...); strings.Contains(rec.Body.String(), "zu lang") {
		t.Errorf("a confirmation reason of 1000 characters is refused as too long: %s", rec.Body)
	}
	if rec = post(t, f.a, "/api/duel/1", cmd("confirm", 1001), f.ma...); !strings.Contains(rec.Body.String(), "zu lang") {
		t.Errorf("a confirmation reason of 1001 characters: %d %s", rec.Code, rec.Body)
	}
	// The longest reason, every character escaped, fits the body limit.
	escaped := `{"type":"confirm","revision":1,"note":"` + strings.Repeat(`\ud83d\ude00`, 1000) + `"}`
	if rec = post(t, f.a, "/api/duel/1", escaped, f.ma...); strings.Contains(rec.Body.String(), "zu groß") {
		t.Errorf("an escaped reason of 1000 characters is too large: %s", rec.Body)
	}
	wantStatus(t, post(t, f.a, "/api/duel/1", cmd("dispute", 20_000), f.ma...), http.StatusBadRequest, "")
}
