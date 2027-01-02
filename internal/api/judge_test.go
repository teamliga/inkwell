package api

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"inkwell/internal/store"
)

type judgeMatchesResp struct {
	Mine []judgeMatchResp `json:"mine"`
	Open []judgeMatchResp `json:"open"`
	All  []judgeMatchResp `json:"all"`
}

type judgeMatchResp struct {
	ID            int64         `json:"id"`
	Stage         string        `json:"stage"`
	Matchday      *string       `json:"matchday"`
	MatchdayDates *dayRangeJSON `json:"matchdayDates"`
	Division      *int          `json:"division"`
	ScheduledAt   *string       `json:"scheduledAt"`
	TeamA         struct {
		Slug string `json:"slug"`
		Name string `json:"name"`
	} `json:"teamA"`
	HasResult  bool `json:"hasResult"`
	Fits       bool `json:"fits"`
	CanRelease bool `json:"canRelease"`
	Published  bool `json:"published"`
	Claimable  bool `json:"claimable"`
	Judge      *struct {
		Name *string `json:"name"`
		Mine bool    `json:"mine"`
	} `json:"judge"`
	Streamer  *string `json:"streamer"`
	StreamURL *string `json:"streamUrl"`
}

func (r judgeMatchesResp) inAll(id int64) *judgeMatchResp {
	for i := range r.All {
		if r.All[i].ID == id {
			return &r.All[i]
		}
	}
	return nil
}

// The board lists the whole season: who judges and streams what, and which
// matches are still to claim.
func TestJudgeBoard(t *testing.T) {
	a, s, judge, _, _ := judgeAPI(t)
	list := judgeMatches(t, a, judge)
	if len(list.All) <= len(list.Mine)+len(list.Open) {
		t.Fatalf("board has %d matches, mine %d, open %d", len(list.All), len(list.Mine), len(list.Open))
	}
	if m := list.inAll(126); m == nil || m.Judge == nil || !m.Judge.Mine || m.Claimable {
		t.Fatalf("own match 126 on the board = %+v", m)
	}
	if m := list.inAll(127); m == nil || m.Judge != nil || !m.Claimable {
		t.Fatalf("open match 127 on the board = %+v", m)
	}
	if m := list.inAll(121); m == nil || !m.HasResult || !m.Published || m.Claimable {
		t.Fatalf("played match 121 on the board = %+v", m)
	}
	streamed := false
	for _, m := range list.All {
		streamed = streamed || m.Streamer != nil
	}
	if !streamed {
		t.Fatal("no match on the board names its streamer")
	}
	other, _ := loggedInAt(t, s, judgeNow, "judge2@example.org", "judge")
	exec(t, s, "UPDATE matches SET judge_id = "+strconv.FormatInt(other.ID, 10)+" WHERE id = 127")
	if m := judgeMatches(t, a, judge).inAll(127); m.Judge == nil || m.Judge.Mine || m.Judge.Name == nil || m.Claimable {
		t.Fatalf("match 127 claimed by another judge = %+v", m)
	}
}

func (r judgeMatchesResp) find(id int64) (mine, open *judgeMatchResp) {
	for i := range r.Mine {
		if r.Mine[i].ID == id {
			mine = &r.Mine[i]
		}
	}
	for i := range r.Open {
		if r.Open[i].ID == id {
			open = &r.Open[i]
		}
	}
	return mine, open
}

var judgeNow = time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)

// judgeAPI is the demo league on 10.11.2026, 12:00 UTC, with sessions for the
// demo judge, admin and manager.
func judgeAPI(t *testing.T) (a *API, s *store.Store, judge, admin, manager []string) {
	t.Helper()
	a, s = seeded(t)
	now := judgeNow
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
	return a, s, session("judge@example.org"), session("admin@example.org"), session("manager@example.org")
}

func judgeMatches(t *testing.T, a *API, who []string) judgeMatchesResp {
	t.Helper()
	rec := get(t, a, "/api/judge/matches", who...)
	wantStatus(t, rec, http.StatusOK, "")
	return decode[judgeMatchesResp](t, rec.Body.Bytes())
}

func hasAudit(t *testing.T, s *store.Store, action string) *store.AuditEntry {
	t.Helper()
	log, err := s.AuditLog(context.Background(), 200, 0)
	if err != nil {
		t.Fatal(err)
	}
	for i := range log {
		if log[i].Action == action {
			return &log[i]
		}
	}
	return nil
}

func TestJudgeClaim(t *testing.T) {
	a, s, judge, _, manager := judgeAPI(t)
	wantStatus(t, get(t, a, "/api/judge/matches"), http.StatusUnauthorized, "unauthorized")
	wantStatus(t, get(t, a, "/api/judge/matches", manager...), http.StatusForbidden, "forbidden")
	wantStatus(t, post(t, a, "/api/judge/matches/127/claim", `{}`, manager...), http.StatusForbidden, "forbidden")

	list := judgeMatches(t, a, judge)
	if mine, _ := list.find(126); mine == nil || !mine.CanRelease || mine.Matchday == nil || *mine.Matchday != "Spieltag 6" {
		t.Fatalf("demo judge's match 126 = %+v", mine)
	}
	if _, open := list.find(126); open != nil {
		t.Fatal("a judged match is open")
	}
	for _, id := range []int64{121, 123} {
		if _, open := list.find(id); open != nil {
			t.Fatalf("past match %d is open", id)
		}
	}
	_, open := list.find(127)
	if open == nil || !open.Fits || open.TeamA.Slug != "kartenkobolde" || open.Division == nil {
		t.Fatalf("open match 127 = %+v", open)
	}
	if _, open := list.find(128); open == nil || open.Fits {
		t.Fatalf("open match 128 = %+v", open)
	}

	rec := post(t, a, "/api/judge/matches/127/claim", `{}`, judge...)
	wantStatus(t, rec, http.StatusOK, "")
	after := decode[judgeMatchesResp](t, rec.Body.Bytes())
	if mine, open := after.find(127); mine == nil || open != nil || !mine.CanRelease {
		t.Fatalf("after claiming: mine %+v, open %+v", mine, open)
	}
	if e := hasAudit(t, s, "judge.claim"); e == nil || e.Target == nil || !strings.Contains(*e.Target, "Kartenkobolde") {
		t.Fatalf("judge_claim audit = %+v", e)
	}

	_, other := loggedInAt(t, s, judgeNow, "judge2@example.org", "judge")
	rec = post(t, a, "/api/judge/matches/127/claim", `{}`, cookieOf(other)...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), "Dieses Match hat schon einen Judge.") {
		t.Fatal(rec.Body)
	}
	wantStatus(t, post(t, a, "/api/judge/matches/123/claim", `{}`, judge...), http.StatusConflict, "conflict")
	wantStatus(t, post(t, a, "/api/judge/matches/121/claim", `{}`, judge...), http.StatusConflict, "conflict")
	wantStatus(t, post(t, a, "/api/judge/matches/99999/claim", `{}`, judge...), http.StatusNotFound, "not_found")
}

func TestJudgeRelease(t *testing.T) {
	a, s, judge, _, _ := judgeAPI(t)
	wantStatus(t, post(t, a, "/api/judge/matches/127/claim", `{}`, judge...), http.StatusOK, "")
	rec := post(t, a, "/api/judge/matches/127/release", `{}`, judge...)
	wantStatus(t, rec, http.StatusOK, "")
	if mine, open := decode[judgeMatchesResp](t, rec.Body.Bytes()).find(127); mine != nil || open == nil {
		t.Fatalf("after releasing: mine %+v, open %+v", mine, open)
	}
	if hasAudit(t, s, "judge.release") == nil {
		t.Fatal("no judge_release audit")
	}

	_, other := loggedInAt(t, s, judgeNow, "judge2@example.org", "judge")
	wantStatus(t, post(t, a, "/api/judge/matches/126/release", `{}`, cookieOf(other)...), http.StatusNotFound, "not_found")

	wantStatus(t, post(t, a, "/api/judge/matches/127/claim", `{}`, judge...), http.StatusOK, "")
	a.now = func() time.Time { return time.Date(2026, 11, 17, 17, 29, 59, 0, time.UTC) }
	if mine, _ := judgeMatches(t, a, judge).find(127); mine == nil || !mine.CanRelease {
		t.Fatalf("a second before S-60: %+v", mine)
	}
	a.now = func() time.Time { return time.Date(2026, 11, 17, 17, 30, 0, 0, time.UTC) }
	if mine, _ := judgeMatches(t, a, judge).find(127); mine == nil || mine.CanRelease {
		t.Fatalf("at S-60: %+v", mine)
	}
	wantStatus(t, post(t, a, "/api/judge/matches/127/release", `{}`, judge...), http.StatusConflict, "conflict")
}

func TestJudgeUndatedClaim(t *testing.T) {
	a, s, judge, admin, _ := judgeAPI(t)
	wantStatus(t, post(t, a, "/api/judge/matches/127/claim", `{}`, judge...), http.StatusOK, "")
	acc, err := s.AccountByEmail(context.Background(), "judge@example.org")
	if err != nil {
		t.Fatal(err)
	}
	var m scheduleMatchJSON
	for _, sm := range decode[adminScheduleResponse](t, get(t, a, "/api/admin/schedule?season=2", admin...).Body.Bytes()).Matches {
		if sm.ID == 127 {
			m = sm
		}
	}
	body := fmt.Sprintf(`{"matchday":%d,"teamA":%d,"teamB":%d,"scheduledAt":"","judge":%d}`, *m.MatchdayID, m.TeamA.ID, m.TeamB.ID, acc.ID)
	wantStatus(t, post(t, a, "/api/admin/schedule/127", body, admin...), http.StatusOK, "")

	if mine, open := judgeMatches(t, a, judge).find(127); mine == nil || mine.ScheduledAt != nil || !mine.CanRelease || mine.MatchdayDates == nil || mine.MatchdayDates.From >= mine.MatchdayDates.To || open != nil {
		t.Fatalf("undated claim: mine %+v, open %+v", mine, open)
	}
	rec := post(t, a, "/api/judge/matches/127/release", `{}`, judge...)
	wantStatus(t, rec, http.StatusOK, "")
	if mine, open := decode[judgeMatchesResp](t, rec.Body.Bytes()).find(127); mine != nil || open != nil {
		t.Fatalf("after releasing: mine %+v, open %+v", mine, open)
	}
}

type judgeSlotResp struct {
	ID       int64   `json:"id"`
	StartsAt string  `json:"startsAt"`
	EndsAt   string  `json:"endsAt"`
	Note     *string `json:"note"`
}

func TestJudgeSlots(t *testing.T) {
	a, s, judge, _, _ := judgeAPI(t)
	rec := get(t, a, "/api/judge/slots", judge...)
	wantStatus(t, rec, http.StatusOK, "")
	demo := decode[[]judgeSlotResp](t, rec.Body.Bytes())
	if len(demo) < 2 {
		t.Fatalf("demo slots = %+v", demo)
	}

	for _, tc := range []struct{ body, field string }{
		{`{"startsAt":"2026-11-09T18:00:00Z","endsAt":"2026-11-09T20:00:00Z"}`, "startsAt"},
		{`{"startsAt":"2026-11-18T18:00:00Z","endsAt":"2026-11-18T18:00:00Z"}`, "endsAt"},
		{`{"startsAt":"2026-11-18T18:00:00Z","endsAt":"2026-11-19T18:00:01Z"}`, "endsAt"},
		{`{"startsAt":"2026-11-18T18:00:00Z","endsAt":"2026-11-18T20:00:00Z","note":"` + strings.Repeat("x", 201) + `"}`, "note"},
	} {
		rec := post(t, a, "/api/judge/slots", tc.body, judge...)
		wantStatus(t, rec, http.StatusBadRequest, "bad_request")
		if !strings.Contains(rec.Body.String(), `"field":"`+tc.field+`"`) {
			t.Fatalf("%s: %s", tc.body, rec.Body)
		}
	}

	rec = post(t, a, "/api/judge/slots", `{"startsAt":"2026-11-18T18:00:00Z","endsAt":"2026-11-18T22:00:00Z","note":" nur online "}`, judge...)
	wantStatus(t, rec, http.StatusOK, "")
	slots := decode[[]judgeSlotResp](t, rec.Body.Bytes())
	var created *judgeSlotResp
	for i := range slots {
		if slots[i].StartsAt == "2026-11-18T18:00:00Z" {
			created = &slots[i]
		}
	}
	if len(slots) != len(demo)+1 || created == nil || created.Note == nil || *created.Note != "nur online" {
		t.Fatalf("after creating: %+v", slots)
	}
	if _, open := judgeMatches(t, a, judge).find(128); open == nil || !open.Fits {
		t.Fatalf("match 128 in the new slot = %+v", open)
	}

	_, other := loggedInAt(t, s, judgeNow, "judge2@example.org", "judge")
	path := "/api/judge/slots/" + strconv.FormatInt(created.ID, 10) + "/delete"
	wantStatus(t, post(t, a, path, `{}`, cookieOf(other)...), http.StatusNotFound, "not_found")
	rec = post(t, a, path, `{}`, judge...)
	wantStatus(t, rec, http.StatusOK, "")
	if got := decode[[]judgeSlotResp](t, rec.Body.Bytes()); len(got) != len(demo) {
		t.Fatalf("after deleting: %+v", got)
	}
	if _, open := judgeMatches(t, a, judge).find(128); open == nil || open.Fits {
		t.Fatalf("match 128 without the slot = %+v", open)
	}
}

func TestJudgeWarnings(t *testing.T) {
	a, s, judge, _, _ := judgeAPI(t)
	acc, err := s.AccountByEmail(context.Background(), "judge@example.org")
	if err != nil {
		t.Fatal(err)
	}
	exec(t, s, `INSERT INTO warnings (season_id, team_id, player_id, match_id, category_id, note, issued_by, issued_at)
		SELECT 2, 1, NULL, 126, 2, 'Liste zu spät', `+strconv.FormatInt(acc.ID, 10)+`, '2026-11-09T19:00:00Z'`)
	rec := get(t, a, "/api/judge/warnings", judge...)
	wantStatus(t, rec, http.StatusOK, "")
	got := decode[[]struct {
		ID       int64  `json:"id"`
		IssuedAt string `json:"issuedAt"`
		MatchID  *int64 `json:"matchId"`
		Team     struct {
			Slug string `json:"slug"`
		} `json:"team"`
		Player   *struct{ Slug string } `json:"player"`
		Category struct {
			Name  string `json:"name"`
			Level string `json:"level"`
		} `json:"category"`
		Note     string  `json:"note"`
		IssuedBy *string `json:"issuedBy"`
		Mine     bool    `json:"mine"`
	}](t, rec.Body.Bytes())
	// Judges see the league's whole record, newest first, and who issued each.
	if len(got) != 5 || !got[0].Mine || got[0].IssuedBy == nil || got[1].Mine {
		t.Fatalf("all warnings = %s", rec.Body)
	}
	if got[0].Note != "Liste zu spät" || got[0].MatchID == nil || *got[0].MatchID != 126 ||
		got[0].Team.Slug != "tintenfische-koeln" || got[0].Player != nil || got[0].Category.Name != "Deckliste" || got[0].Category.Level != "warning" {
		t.Fatalf("judge's warnings = %s", rec.Body)
	}
}

func TestJudgeCallsAPI(t *testing.T) {
	f := duelAPI(t)
	login := duelKickoff.Add(-24 * time.Hour)
	_, session := loggedInAt(t, f.a.store, login, "judge@example.org", "judge")
	partial, partialSession := loggedInAt(t, f.a.store, login, "partial@example.org", "judge")
	exec(t, f.a.store, fmt.Sprintf(`UPDATE accounts SET name = 'Jo' WHERE email = 'judge@example.org';
		INSERT INTO player_accounts (player_id, account_id, reason, verified_at) VALUES (4, %d, 'Test', '2027-01-01T00:00:00Z')`, partial.ID))
	judge, own := cookieOf(session), cookieOf(partialSession)

	wantStatus(t, post(t, f.a, "/api/duel/1", duelLineupJSON(0), f.ma...), http.StatusOK, "")
	wantStatus(t, post(t, f.a, "/api/duel/1", duelLineupJSON(10), f.mb...), http.StatusOK, "")
	at(f.a, duelKickoff.Add(-15*time.Minute))
	wantStatus(t, post(t, f.a, "/api/duel/1", `{"type":"escalate","table":2,"note":"Regelfrage"}`, f.ma...), http.StatusOK, "")

	const path = "/api/judge/calls"
	wantStatus(t, get(t, f.a, path), http.StatusUnauthorized, "")
	wantStatus(t, get(t, f.a, path, f.ma...), http.StatusForbidden, "")
	list := func(c []string) []judgeCallJSON {
		t.Helper()
		rec := get(t, f.a, path, c...)
		wantStatus(t, rec, http.StatusOK, "")
		return decode[[]judgeCallJSON](t, rec.Body.Bytes())
	}
	for name, c := range map[string][]string{"judge": judge, "admin": f.admin} {
		got := list(c)
		if len(got) != 1 || got[0].MatchID != 1 || *got[0].Team != "Crows" || *got[0].Table != 2 || *got[0].Note != "Regelfrage" || got[0].Conflict || got[0].TakenBy != nil {
			t.Fatalf("%s sees %+v", name, got)
		}
	}
	if got := list(own); len(got) != 1 || !got[0].Conflict || got[0].Note != nil {
		t.Fatalf("a judge on one of the teams sees %+v", got)
	}

	take := fmt.Sprintf(`{"type":"take_escalation","escalation":%d}`, list(judge)[0].Seq)
	wantStatus(t, post(t, f.a, "/api/duel/1", take, own...), http.StatusForbidden, "")
	wantStatus(t, post(t, f.a, "/api/duel/1", take, judge...), http.StatusOK, "")
	rec := post(t, f.a, "/api/duel/1", take, f.admin...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), "kümmert sich schon jemand") {
		t.Errorf("taking the only call twice: %s", rec.Body)
	}
	if got := list(judge); got[0].TakenBy == nil || !got[0].TakenBy.Mine || *got[0].TakenBy.Name != "Jo" {
		t.Errorf("the judge sees %+v", got[0].TakenBy)
	}
	if got := list(f.admin); got[0].TakenBy == nil || got[0].TakenBy.Mine {
		t.Errorf("the admin sees %+v", got[0].TakenBy)
	}
}
