package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"inkwell/internal/store"
)

// scheduleLeague is a current season of crows, bears and ducks with matchday 1
// from 30.11. to 13.12.2026; match 20 is crows v bears on it, undated, and
// match 21 the undated final. It is 8.11.2026, 12:00 UTC. It returns the
// cookie headers of a crows and a bears manager.
func scheduleLeague(t *testing.T) (a *API, s *store.Store, crows, bears []string) {
	t.Helper()
	a, s = newTestAPI(t)
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	exec(t, s, `
		INSERT INTO seasons (id, name, starts_on, is_current) VALUES (1, 'Saison 2', '2026-09-01', 1);
		INSERT INTO teams (id, slug, name) VALUES (1, 'crows', 'Soot Crows'), (2, 'bears', 'Bramble Badgers'), (3, 'ducks', 'Puddle Ducks');
		INSERT INTO season_teams (season_id, team_id, division) VALUES (1, 1, 1), (1, 2, 1), (1, 3, 1);
		INSERT INTO matchdays (id, season_id, no, date_from, date_to) VALUES (1, 1, 1, '2026-11-30', '2026-12-13');
		INSERT INTO matches (id, season_id, stage, matchday_id, team_a, team_b, scheduled_at) VALUES
			(20, 1, 'regular', 1, 1, 2, NULL),
			(21, 1, 'final', NULL, 1, 2, NULL),
			(23, 1, 'regular', 1, 3, 2, '2026-12-02T18:00:00Z');`)
	manager := func(email string, team int64) []string {
		acc, session := loggedIn(t, s, email, "manager")
		if _, _, err := s.AddManager(context.Background(), team, acc.Email, nil, now); err != nil {
			t.Fatal(err)
		}
		return []string{"Cookie", cookie + "=" + session}
	}
	return a, s, manager("crows@example.org", 1), manager("bears@example.org", 2)
}

type scheduleDetail struct {
	Match struct {
		ID       int64  `json:"id"`
		Label    string `json:"label"`
		IsA      bool   `json:"isA"`
		Opponent struct {
			Slug string `json:"slug"`
		} `json:"opponent"`
	} `json:"match"`
	Window *struct {
		From string `json:"from"`
		To   string `json:"to"`
	} `json:"window"`
	RespondBy   *string `json:"respondBy"`
	ScheduledAt *string `json:"scheduledAt"`
	CanPropose  bool    `json:"canPropose"`
	Proposals   []struct {
		ID        int64   `json:"id"`
		StartsAt  string  `json:"startsAt"`
		Status    string  `json:"status"`
		Mine      bool    `json:"mine"`
		ByDefault bool    `json:"byDefault"`
		CreatedBy *string `json:"createdBy"`
	} `json:"proposals"`
	OwnSlots      []struct{ ID int64 } `json:"ownSlots"`
	OpponentSlots []struct {
		ID   int64   `json:"id"`
		Note *string `json:"note"`
	} `json:"opponentSlots"`
	Busy []struct {
		MatchID int64  `json:"matchId"`
		Label   string `json:"label"`
	} `json:"busy"`
	League struct {
		PerDay  int `json:"perDay"`
		Matches []struct {
			MatchID     int64  `json:"matchId"`
			ScheduledAt string `json:"scheduledAt"`
		} `json:"matches"`
		Proposals []struct {
			MatchID  int64  `json:"matchId"`
			StartsAt string `json:"startsAt"`
		} `json:"proposals"`
		Streamers []struct {
			Streamer *string `json:"streamer"`
		} `json:"streamers"`
	} `json:"league"`
}

// A day takes two matches of the season, whatever the division; managers see
// the league's dates, other matches' proposals and the streamers' windows.
func TestManagerLeagueSlotsAndFullDays(t *testing.T) {
	a, s, crows, bears := scheduleLeague(t)
	const path = "/api/manager/team/crows/matches/20/schedule"
	// Without a limit on the season, a day takes any number of matches.
	if d := decode[scheduleDetail](t, get(t, a, path, crows...).Body.Bytes()); d.League.PerDay != 0 {
		t.Fatalf("perDay = %d on a season without a limit", d.League.PerDay)
	}
	exec(t, s, `
		UPDATE seasons SET max_matches_per_day = 2 WHERE id = 1;
		INSERT INTO teams (id, slug, name) VALUES (4, 'owls', 'Ink Owls'), (5, 'foxes', 'Fen Foxes');
		INSERT INTO season_teams (season_id, team_id, division) VALUES (1, 4, 2), (1, 5, 2);
		INSERT INTO matches (id, season_id, stage, matchday_id, team_a, team_b, scheduled_at) VALUES
			(24, 1, 'regular', 1, 4, 5, '2026-12-02T19:30:00Z'),
			(25, 1, 'regular', 1, 5, 4, NULL);
		INSERT INTO schedule_proposals (match_id, team_id, starts_at, respond_by, created_at) VALUES
			(25, 4, '2026-12-04T18:00:00Z', '2026-11-25T00:00:00Z', '2026-11-08T10:00:00Z');
		INSERT INTO streamers (id, slug, name, public, created_at) VALUES (1, 'lumi', 'Lumi', 1, '2026-11-01T00:00:00Z'),
			(2, 'shy', 'Shy Streamer', 0, '2026-11-01T00:00:00Z');
		INSERT INTO streamer_slots (streamer_id, starts_at, ends_at, created_at) VALUES
			(1, '2026-12-03T17:00:00Z', '2026-12-03T22:00:00Z', '2026-11-08T10:00:00Z'),
			(2, '2026-12-04T17:00:00Z', '2026-12-04T22:00:00Z', '2026-11-08T10:00:00Z');`)
	rec := get(t, a, path, crows...)
	wantStatus(t, rec, http.StatusOK, "")
	d := decode[scheduleDetail](t, rec.Body.Bytes())
	if d.League.PerDay != 2 || len(d.League.Matches) != 2 || len(d.League.Proposals) != 1 || d.League.Proposals[0].MatchID != 25 ||
		len(d.League.Streamers) != 2 || d.League.Streamers[0].Streamer == nil || *d.League.Streamers[0].Streamer != "Lumi" ||
		d.League.Streamers[1].Streamer != nil || strings.Contains(rec.Body.String(), "Shy") {
		t.Fatalf("league slots = %s", rec.Body)
	}
	// 2.12. already has matches 23 and 24.
	rec = post(t, a, path+"/propose", `{"startsAt":"2026-12-02T20:00"}`, crows...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), "so viele Spiele terminiert") || !strings.Contains(rec.Body.String(), `"field":"startsAt"`) {
		t.Fatal(rec.Body)
	}
	// A day that fills up after the proposal can't be accepted any more.
	rec = post(t, a, path+"/propose", `{"startsAt":"2026-12-05T18:00"}`, crows...)
	wantStatus(t, rec, http.StatusOK, "")
	id := decode[scheduleDetail](t, rec.Body.Bytes()).Proposals[0].ID
	exec(t, s, "UPDATE matches SET scheduled_at = '2026-12-05T17:00:00Z' WHERE id IN (23, 24)")
	accept := "/api/manager/team/bears/matches/20/schedule/" + strconv.FormatInt(id, 10) + "/accept"
	wantStatus(t, post(t, a, accept, `{}`, bears...), http.StatusConflict, "conflict")
	exec(t, s, "UPDATE matches SET scheduled_at = '2026-12-06T17:00:00Z' WHERE id = 24")
	wantStatus(t, post(t, a, accept, `{}`, bears...), http.StatusOK, "")
	// The limit is the season's: lifting it frees the full day again.
	exec(t, s, "UPDATE seasons SET max_matches_per_day = 0 WHERE id = 1; UPDATE matches SET scheduled_at = NULL WHERE id = 20")
	wantStatus(t, post(t, a, path+"/propose", `{"startsAt":"2026-12-02T20:00"}`, crows...), http.StatusOK, "")
}

func TestManagerProposeAndAccept(t *testing.T) {
	a, s, crows, bears := scheduleLeague(t)
	base := "/api/manager/team/crows/matches/20/schedule"

	d := decode[scheduleDetail](t, get(t, a, base, crows...).Body.Bytes())
	if d.Match.ID != 20 || !d.Match.IsA || d.Match.Opponent.Slug != "bears" || !d.CanPropose || d.Window == nil ||
		d.Window.From != "2026-11-29T23:00:00Z" || d.Window.To != "2026-12-13T23:00:00Z" || *d.RespondBy != "2026-11-24T23:00:00Z" ||
		len(d.Busy) != 1 || d.Busy[0].MatchID != 23 || d.Match.Label != "Soot Crows vs Bramble Badgers · Spieltag 1" {
		t.Fatalf("detail = %+v", d)
	}

	for _, c := range []struct{ body, field, msg string }{
		{`{}`, "startsAt", ""},
		{`{"startsAt":"morgen"}`, "startsAt", ""},
	} {
		rec := post(t, a, base+"/propose", c.body, crows...)
		wantStatus(t, rec, http.StatusBadRequest, "bad_request")
		if !strings.Contains(rec.Body.String(), `"field":"`+c.field+`"`) {
			t.Fatalf("%s: %s", c.body, rec.Body)
		}
	}
	rec := post(t, a, base+"/propose", `{"startsAt":"2026-12-20T19:00"}`, crows...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), "Spieltag") {
		t.Fatalf("outside: %s", rec.Body)
	}
	rec = post(t, a, "/api/manager/team/crows/matches/21/schedule/propose", `{"startsAt":"2026-11-10T19:00"}`, crows...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), "5 Tage") {
		t.Fatalf("too soon: %s", rec.Body)
	}

	rec = post(t, a, base+"/propose", `{"startsAt":"2026-12-03T19:00"}`, crows...)
	wantStatus(t, rec, http.StatusOK, "")
	d = decode[scheduleDetail](t, rec.Body.Bytes())
	if len(d.Proposals) != 1 || !d.Proposals[0].Mine || d.Proposals[0].StartsAt != "2026-12-03T18:00:00Z" || d.Proposals[0].Status != "pending" ||
		d.Proposals[0].CreatedBy == nil || *d.Proposals[0].CreatedBy != "Name crows@example.org" {
		t.Fatalf("after proposing = %+v", d.Proposals)
	}
	id := strconv.FormatInt(d.Proposals[0].ID, 10)
	rec = post(t, a, base+"/"+id+"/accept", `{}`, crows...)
	wantStatus(t, rec, http.StatusConflict, "conflict")

	v0, _ := s.DataVersion(context.Background())
	rec = post(t, a, "/api/manager/team/bears/matches/20/schedule/"+id+"/accept", `{}`, bears...)
	wantStatus(t, rec, http.StatusOK, "")
	d = decode[scheduleDetail](t, rec.Body.Bytes())
	if d.ScheduledAt == nil || *d.ScheduledAt != "2026-12-03T18:00:00Z" || d.Proposals[0].Mine || d.Proposals[0].Status != "accepted" {
		t.Fatalf("accepted = %+v", d)
	}
	if v1, _ := s.DataVersion(context.Background()); v1 <= v0 {
		t.Fatal("data_version not bumped")
	}
	wantStatus(t, post(t, a, "/api/manager/team/bears/matches/20/schedule/"+id+"/decline", `{}`, bears...), http.StatusConflict, "conflict")
	wantStatus(t, post(t, a, "/api/manager/team/bears/matches/20/schedule/999/decline", `{}`, bears...), http.StatusNotFound, "not_found")
}

func TestManagerScheduleBindsLazily(t *testing.T) {
	a, s, crows, bears := scheduleLeague(t)
	wantStatus(t, post(t, a, "/api/manager/team/crows/matches/20/schedule/propose", `{"startsAt":"2026-12-03T19:00"}`, crows...), http.StatusOK, "")
	// Sessions follow a.now, so the matchday and deadline move instead of the clock.
	exec(t, s, `UPDATE matchdays SET date_from = '2026-11-13' WHERE id = 1;
		UPDATE schedule_proposals SET respond_by = '2026-11-07T23:00:00Z';`)
	rec := get(t, a, "/api/manager/team/bears/matches/20/schedule", bears...)
	wantStatus(t, rec, http.StatusOK, "")
	d := decode[scheduleDetail](t, rec.Body.Bytes())
	if d.ScheduledAt == nil || *d.ScheduledAt != "2026-12-03T18:00:00Z" || len(d.Proposals) != 1 || !d.Proposals[0].ByDefault {
		t.Fatalf("detail = %+v", d)
	}
}

func TestManagerScheduleAccess(t *testing.T) {
	a, s, crows, _ := scheduleLeague(t)
	acc, session := loggedIn(t, s, "ducks@example.org", "manager")
	if _, _, err := s.AddManager(context.Background(), 3, acc.Email, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	ducks := []string{"Cookie", cookie + "=" + session}
	for _, path := range []string{"/api/manager/team/ducks/matches/20/schedule", "/api/manager/team/crows/matches/20/schedule", "/api/manager/team/ducks/matches/20/chat"} {
		wantStatus(t, get(t, a, path, ducks...), http.StatusNotFound, "not_found")
	}
	_, admin := loggedIn(t, s, "admin@example.org", "admin")
	wantStatus(t, get(t, a, "/api/manager/team/bears/matches/20/schedule", "Cookie", cookie+"="+admin), http.StatusOK, "")
	wantStatus(t, get(t, a, "/api/manager/team/crows/matches/23/schedule", crows...), http.StatusNotFound, "not_found")
}

func TestManagerSlots(t *testing.T) {
	a, _, crows, bears := scheduleLeague(t)
	rec := post(t, a, "/api/manager/team/bears/schedule/slots", `{"startsAt":"2026-12-02T18:00","endsAt":"2026-12-02T22:00","note":"ab 18 Uhr"}`, bears...)
	wantStatus(t, rec, http.StatusOK, "")
	post(t, a, "/api/manager/team/bears/schedule/slots", `{"startsAt":"2027-01-02T18:00","endsAt":"2027-01-02T22:00"}`, bears...)
	for _, c := range []struct{ body, field string }{
		{`{"startsAt":"2026-12-02T18:00","endsAt":"2026-12-02T17:00"}`, "endsAt"},
		{`{"startsAt":"2026-12-02T06:00","endsAt":"2026-12-02T19:00"}`, "endsAt"},
		{`{"startsAt":"2026-11-01T18:00","endsAt":"2026-11-01T19:00"}`, "startsAt"},
		{`{"startsAt":"2026-12-02T18:00","endsAt":"x"}`, "endsAt"},
		{`{"startsAt":"2026-12-02T18:00","endsAt":"2026-12-02T19:00","note":"` + strings.Repeat("x", 201) + `"}`, "note"},
	} {
		rec := post(t, a, "/api/manager/team/bears/schedule/slots", c.body, bears...)
		wantStatus(t, rec, http.StatusBadRequest, "bad_request")
		if !strings.Contains(rec.Body.String(), `"field":"`+c.field+`"`) {
			t.Fatalf("%s: %s", c.body, rec.Body)
		}
	}
	list := decode[struct {
		CalendarURL string `json:"calendarUrl"`
		Slots       []struct {
			ID       int64  `json:"id"`
			StartsAt string `json:"startsAt"`
		} `json:"slots"`
		Matches []struct {
			ID     int64  `json:"id"`
			Status string `json:"status"`
		} `json:"matches"`
	}](t, rec.Body.Bytes())
	if len(list.Slots) != 1 || list.Slots[0].StartsAt != "2026-12-02T17:00:00Z" || list.CalendarURL != "https://liga.example/calendar.ics?team=bears" ||
		len(list.Matches) != 3 {
		t.Fatalf("schedule = %+v", list)
	}

	d := decode[scheduleDetail](t, get(t, a, "/api/manager/team/crows/matches/20/schedule", crows...).Body.Bytes())
	if len(d.OpponentSlots) != 1 || *d.OpponentSlots[0].Note != "ab 18 Uhr" || len(d.OwnSlots) != 0 {
		t.Fatalf("crows see %+v / %+v", d.OpponentSlots, d.OwnSlots)
	}
	slot := strconv.FormatInt(list.Slots[0].ID, 10)
	wantStatus(t, post(t, a, "/api/manager/team/crows/schedule/slots/"+slot+"/delete", `{}`, crows...), http.StatusNotFound, "not_found")
	wantStatus(t, post(t, a, "/api/manager/team/bears/schedule/slots/"+slot+"/delete", `{}`, bears...), http.StatusOK, "")
}

func TestManagerScheduleStatuses(t *testing.T) {
	a, _, crows, bears := scheduleLeague(t)
	post(t, a, "/api/manager/team/bears/matches/20/schedule/propose", `{"startsAt":"2026-12-03T19:00"}`, bears...)
	type list struct {
		Season  *struct{ Name string } `json:"season"`
		Matches []struct {
			ID        int64   `json:"id"`
			Status    string  `json:"status"`
			RespondBy *string `json:"respondBy"`
		} `json:"matches"`
	}
	status := func(slug string, c []string) map[int64]string {
		out := map[int64]string{}
		for _, m := range decode[list](t, get(t, a, "/api/manager/team/"+slug+"/schedule", c...).Body.Bytes()).Matches {
			out[m.ID] = m.Status
		}
		return out
	}
	if got := status("crows", crows); got[20] != "awaiting_us" || got[21] != "open" {
		t.Fatalf("crows = %v", got)
	}
	if got := status("bears", bears); got[20] != "proposed" || got[23] != "fixed" {
		t.Fatalf("bears = %v", got)
	}
}

// dachScheduleLeague turns scheduleLeague's season into Saison 4 (dach2027):
// match 20 on matchday 11 (25.10.–14.11.2027, reported by 31.10.) and the
// makeup week 15.–21.11.
func dachScheduleLeague(t *testing.T) (a *API, s *store.Store, crows, bears []string) {
	t.Helper()
	a, s, crows, bears = scheduleLeague(t)
	exec(t, s, `
		UPDATE seasons SET competition_format = 'dach2027', starts_on = '2027-02-15' WHERE id = 1;
		UPDATE matches SET competition_format = 'dach2027' WHERE season_id = 1;
		UPDATE matchdays SET no = 11, date_from = '2027-10-25', date_to = '2027-11-14', report_by = '2027-10-31' WHERE id = 1;
		UPDATE matches SET scheduled_at = NULL WHERE id = 23;
		INSERT INTO season_events (season_id, kind, name, date_from, date_to) VALUES (1, 'makeup', 'Nachholwoche', '2027-11-15', '2027-11-21');`)
	keepSessions(t, s)
	return a, s, crows, bears
}

// keepSessions keeps the test sessions valid once the clock jumps into 2027.
func keepSessions(t *testing.T, s *store.Store) {
	t.Helper()
	exec(t, s, "UPDATE sessions SET last_seen_at = '2027-12-31T00:00:00Z', expires_at = '2099-01-01T00:00:00Z'")
}

type dachScheduleDetail struct {
	Match struct {
		AgreementOnly bool    `json:"agreementOnly"`
		Provisional   bool    `json:"provisional"`
		RespondBy     *string `json:"respondBy"`
	} `json:"match"`
	RespondBy      *string `json:"respondBy"`
	ScheduledAt    *string `json:"scheduledAt"`
	CanPropose     bool    `json:"canPropose"`
	Postponed      bool    `json:"postponed"`
	AwaitingRuling bool    `json:"awaitingRuling"`
	Makeup         *struct {
		From string `json:"from"`
		To   string `json:"to"`
	} `json:"makeup"`
	Proposals []struct {
		ID        int64  `json:"id"`
		Status    string `json:"status"`
		ByDefault bool   `json:"byDefault"`
	} `json:"proposals"`
}

func TestManagerDACHScheduleNeedsAgreement(t *testing.T) {
	a, s, crows, bears := dachScheduleLeague(t)
	const path = "/api/manager/team/crows/matches/20/schedule"
	now := time.Date(2027, 10, 20, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	rec := post(t, a, path+"/propose", `{"startsAt":"2027-11-03T19:00"}`, crows...)
	wantStatus(t, rec, http.StatusOK, "")
	d := decode[dachScheduleDetail](t, rec.Body.Bytes())
	overview := decode[struct {
		AgreementOnly bool `json:"agreementOnly"`
		Provisional   bool `json:"provisional"`
	}](t, get(t, a, "/api/manager/team/crows/schedule", crows...).Body.Bytes())
	if !overview.AgreementOnly || !overview.Provisional {
		t.Errorf("list = %+v", overview)
	}
	if !d.Match.AgreementOnly || !d.Match.Provisional || d.RespondBy == nil || *d.RespondBy != "2027-10-31T23:00:00Z" {
		t.Fatalf("detail = %s", rec.Body)
	}

	// Reading the schedule after the deadline lets the proposal lapse, never binds it.
	now = time.Date(2027, 10, 31, 23, 0, 0, 0, time.UTC)
	keepSessions(t, s)
	rec = get(t, a, "/api/manager/team/bears/matches/20/schedule", bears...)
	wantStatus(t, rec, http.StatusOK, "")
	d = decode[dachScheduleDetail](t, rec.Body.Bytes())
	if d.ScheduledAt != nil || len(d.Proposals) != 1 || d.Proposals[0].Status != "superseded" || d.Proposals[0].ByDefault ||
		!d.AwaitingRuling || d.CanPropose {
		t.Fatalf("after the deadline = %s", rec.Body)
	}
	rec = post(t, a, path+"/propose", `{"startsAt":"2027-11-10T19:00"}`, crows...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), "Meldefrist") {
		t.Fatal(rec.Body)
	}
	list := get(t, a, "/api/manager/team/crows/schedule", crows...)
	if !strings.Contains(list.Body.String(), `"status":"ruling","makeup":null`) {
		t.Fatalf("list = %s", list.Body)
	}

	// Once the window can't take it, the match is postponed into the makeup week.
	now = time.Date(2027, 11, 10, 12, 0, 0, 0, time.UTC)
	keepSessions(t, s)
	rec = get(t, a, path, crows...)
	d = decode[dachScheduleDetail](t, rec.Body.Bytes())
	if !d.Postponed || d.Makeup == nil || d.Makeup.From != "2027-11-14T23:00:00Z" || d.Makeup.To != "2027-11-21T23:00:00Z" ||
		!d.CanPropose || d.RespondBy != nil || d.Match.RespondBy != nil {
		t.Fatalf("postponed = %s", rec.Body)
	}
	if list := get(t, a, "/api/manager/team/crows/schedule", crows...); !strings.Contains(list.Body.String(), `"status":"postponed","makeup":{"from":"2027-11-14T23:00:00Z","to":"2027-11-21T23:00:00Z"}`) {
		t.Fatalf("list = %s", list.Body)
	}
	rec = post(t, a, path+"/propose", `{"startsAt":"2027-11-22T19:00"}`, crows...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	rec = post(t, a, path+"/propose", `{"startsAt":"2027-11-18T19:00"}`, crows...)
	wantStatus(t, rec, http.StatusOK, "")
	id := decode[dachScheduleDetail](t, rec.Body.Bytes()).Proposals[0].ID
	rec = post(t, a, "/api/manager/team/bears/matches/20/schedule/"+strconv.FormatInt(id, 10)+"/accept", `{}`, bears...)
	wantStatus(t, rec, http.StatusOK, "")
	if d := decode[dachScheduleDetail](t, rec.Body.Bytes()); d.ScheduledAt == nil || *d.ScheduledAt != "2027-11-18T18:00:00Z" {
		t.Fatalf("accepted = %s", rec.Body)
	}
}

func TestManagerDACHMakeupWeekOnlyForPostponed(t *testing.T) {
	a, _, crows, _ := dachScheduleLeague(t)
	a.now = func() time.Time { return time.Date(2027, 10, 20, 12, 0, 0, 0, time.UTC) }
	rec := post(t, a, "/api/manager/team/crows/matches/20/schedule/propose", `{"startsAt":"2027-11-18T19:00"}`, crows...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), "Nachholwoche") || !strings.Contains(rec.Body.String(), `"field":"startsAt"`) {
		t.Fatal(rec.Body)
	}
}
