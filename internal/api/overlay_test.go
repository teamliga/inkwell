package api

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"inkwell/internal/draft"
)

type duelOverlayResp struct {
	Match struct {
		Format string `json:"format"`
	} `json:"match"`
	Lore []loreJSON      `json:"lore"`
	Duel *draft.DuelView `json:"duel"`
}

func streamedDuelAPI(t *testing.T) duelFixture {
	t.Helper()
	f := duelAPI(t)
	exec(t, f.a.store, `INSERT INTO streamers (id, slug, name, created_at, overlay_hash)
		VALUES (1, 's', 'S', '2027-01-01T00:00:00Z', X'8ec095da85abb26a83b5cdf73c8a24b98d7d363b320f67ef5bc7324f31b0c6f2');
		INSERT INTO streams (match_id, streamer_id, channel, claimed_at) VALUES (1, 1, 'own', '2027-03-20T12:00:00Z')`)
	return f
}

func TestOverlayFollowsADuel(t *testing.T) {
	f := streamedDuelAPI(t)
	do := func(who []string, cmds ...string) {
		t.Helper()
		for _, c := range cmds {
			wantStatus(t, post(t, f.a, "/api/duel/1", c, who...), http.StatusOK, "")
		}
	}
	// Even the manager's own browser gets no more than any spectator.
	overlay := func() (duelOverlayResp, string) {
		t.Helper()
		body := post(t, f.a, "/api/overlay", `{"secret":"inkwell-demo-overlay"}`, f.ma...).Body.String()
		return decode[duelOverlayResp](t, []byte(body)), body
	}
	timers := func() []tableTimerJSON {
		t.Helper()
		out := getJSON[timerJSON](t, f.a, "/api/public/match/1/timer")
		if out.Tables == nil || out.DurationMs != time.Hour.Milliseconds() {
			t.Fatalf("duel timer %+v", out)
		}
		return *out.Tables
	}
	do(f.ma, duelLineupJSON(0))
	do(f.mb, duelLineupJSON(10))
	at(f.a, duelKickoff.Add(-20*time.Minute))
	o, body := overlay()
	if o.Match.Format != "dach2027" || len(o.Lore) != 4 || o.Duel == nil || o.Duel.Viewer.Role != draft.RoleSpectator || len(o.Duel.Tables) != 0 {
		t.Fatalf("before the seating: %s", body)
	}
	noneOf(t, "overlay before the seating", body, "Spieler 1", "SECRET")
	if got := timers(); len(got) != 0 {
		t.Errorf("clocks before the seating: %+v", got)
	}

	at(f.a, duelKickoff.Add(-10*time.Minute))
	do(f.ma, `{"type":"check_in"}`)
	do(f.mb, `{"type":"check_in"}`)
	do(f.ma, `{"type":"roll","value":15}`)
	do(f.mb, `{"type":"roll","value":3}`)
	do(f.ma, `{"type":"seat","player":1}`)
	if o, body = overlay(); len(o.Duel.Tables) != 4 || o.Duel.Tables[0].A.Player == nil || o.Duel.Tables[0].B.Player != nil {
		t.Fatalf("after the first seat: %s", body)
	}
	do(f.mb, `{"type":"seat","player":11}`, `{"type":"seat","player":12}`)
	do(f.ma, `{"type":"seat","player":2}`)
	do(f.mb, `{"type":"seat","player":13}`)
	do(f.ma, `{"type":"seat","player":3}`)

	at(f.a, duelKickoff)
	do(f.ma, `{"type":"start","table":1}`)
	at(f.a, duelKickoff.Add(10*time.Minute))
	do(f.ma, `{"type":"start","table":2}`, `{"type":"game","table":1,"game":1,"winner":"a"}`)
	at(f.a, duelKickoff.Add(15*time.Minute))
	if o, body = overlay(); len(o.Duel.Tables[0].Games) != 1 || strings.Contains(body, "SECRET") {
		t.Errorf("while playing: %s", body)
	}
	got := timers()
	if len(got) != 2 || !got[0].Running || got[0].ElapsedMs != (15*time.Minute).Milliseconds() || got[1].Table != 2 ||
		got[1].ElapsedMs != (5*time.Minute).Milliseconds() || got[0].ExtraTurnsTotal != 5 {
		t.Errorf("clocks of round 1: %+v", got)
	}
	do(f.mb, `{"type":"choose","table":1,"game":2,"onPlay":"b"}`)
	do(f.ma, `{"type":"game","table":1,"game":2,"winner":"a"}`)
	if got := timers(); len(got) != 1 || got[0].Table != 2 {
		t.Errorf("clocks once table 1 is done: %+v", got)
	}
}

func TestOverlayFollowsASemifinalToTheCaptainsGame(t *testing.T) {
	f := streamedDuelAPI(t)
	exec(t, f.a.store, `UPDATE matches SET stage = 'semi1', matchday_id = NULL WHERE id = 1;
		INSERT INTO season_events (season_id, kind, name, date_from, date_to) VALUES (4, 'finals', 'Finalwochenende', '2027-11-27', '2027-11-28')`)
	do := func(who []string, cmds ...string) {
		t.Helper()
		for _, c := range cmds {
			wantStatus(t, post(t, f.a, "/api/duel/1", c, who...), http.StatusOK, "")
		}
	}
	clocks := func(when string, want ...int) []tableTimerJSON {
		t.Helper()
		got := *getJSON[timerJSON](t, f.a, "/api/public/match/1/timer").Tables
		tables := []int{}
		for _, x := range got {
			tables = append(tables, x.Table)
		}
		if !slices.Equal(tables, want) {
			t.Fatalf("%s: clocks of tables %v, want %v", when, tables, want)
		}
		return got
	}
	do(f.ma, duelLineupJSON(0))
	do(f.mb, duelLineupJSON(10))
	at(f.a, duelKickoff.Add(-10*time.Minute))
	do(f.ma, `{"type":"check_in"}`)
	do(f.mb, `{"type":"check_in"}`)
	do(f.ma, `{"type":"roll","value":15}`)
	do(f.mb, `{"type":"roll","value":3}`)
	do(f.ma, `{"type":"seat","player":1}`)
	do(f.mb, `{"type":"seat","player":11}`, `{"type":"seat","player":12}`)
	do(f.ma, `{"type":"seat","player":2}`)
	do(f.mb, `{"type":"seat","player":13}`)
	do(f.ma, `{"type":"seat","player":3}`)
	sweep := func(table int, winner, loser string) {
		t.Helper()
		who := f.ma
		if loser == "b" {
			who = f.mb
		}
		do(f.ma, fmt.Sprintf(`{"type":"game","table":%d,"game":1,"winner":%q}`, table, winner))
		do(who, fmt.Sprintf(`{"type":"choose","table":%d,"game":2,"onPlay":%q}`, table, loser))
		do(f.ma, fmt.Sprintf(`{"type":"game","table":%d,"game":2,"winner":%q}`, table, winner))
	}
	at(f.a, duelKickoff)
	do(f.ma, `{"type":"start","table":1}`, `{"type":"start","table":2}`)
	at(f.a, duelKickoff.Add(30*time.Minute))
	sweep(1, "a", "b")
	sweep(2, "a", "b")
	if clocks("round 2 not started", 3, 4)[0].Running {
		t.Error("table 3 runs before its start")
	}
	do(f.ma, `{"type":"start","table":3}`, `{"type":"start","table":4}`)
	do(f.admin, `{"type":"void","table":1,"game":2,"note":"Tippfehler"}`)
	clocks("a game of round 1 corrected", 3, 4)
	do(f.ma, `{"type":"game","table":1,"game":2,"winner":"a"}`)
	sweep(3, "b", "a")
	sweep(4, "b", "a")

	do(f.ma, `{"type":"captain","player":1}`)
	do(f.mb, `{"type":"captain","player":12}`)
	if got := clocks("captains named", 5); got[0].Running || got[0].ExtraTurnsTotal != 0 {
		t.Errorf("clock of the captains' game: %+v", got[0])
	}
	o := decode[duelOverlayResp](t, post(t, f.a, "/api/overlay", `{"secret":"inkwell-demo-overlay"}`).Body.Bytes())
	if len(o.Lore) != 5 || o.Duel.Phase != draft.DuelPhaseDecider || len(o.Duel.Tables) != 5 || o.Duel.Tables[4].A.Player == nil {
		t.Errorf("overlay of the captains' game: %+v, lore %v", o.Duel, o.Lore)
	}
}

func TestOverlayStaysUpWithoutTheDuelRoom(t *testing.T) {
	f := streamedDuelAPI(t)
	exec(t, f.a.store, "DROP TABLE team_deputies")
	rec := post(t, f.a, "/api/overlay", `{"secret":"inkwell-demo-overlay"}`)
	wantStatus(t, rec, http.StatusOK, "")
	if o := decode[duelOverlayResp](t, rec.Body.Bytes()); o.Match.Format != "dach2027" || o.Duel != nil {
		t.Errorf("overlay without a room: %s", rec.Body)
	}
	if got := getJSON[timerJSON](t, f.a, "/api/public/match/1/timer"); got.Tables == nil || len(*got.Tables) != 0 {
		t.Errorf("timer without a room: %+v", got)
	}
}
