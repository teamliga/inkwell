package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"inkwell/internal/store"
)

func transitionSeasons(t *testing.T, s *store.Store) {
	t.Helper()
	exec(t, s, "INSERT INTO seasons (id, name, starts_on, is_current) VALUES (3, 'Saison 3', '2026-02-01', 1)")
	exec(t, s, "INSERT INTO seasons (id, name, starts_on, competition_format) VALUES (4, 'Saison 4', '2027-02-15', 'dach2027')")
	exec(t, s, "INSERT INTO matchdays (id, season_id, no) VALUES (1, 3, 1)")
	id := 0
	for _, prefix := range []string{"a", "b", "q"} {
		n := 10
		if prefix == "q" {
			n = 6
		}
		for i := 1; i <= n; i++ {
			id++
			exec(t, s, fmt.Sprintf("INSERT INTO teams (id, slug, name) VALUES (%d, '%s%d', 'Team %s%d')", id, prefix, i, prefix, i))
			if prefix != "q" {
				division := 1
				if prefix == "b" {
					division = 2
				}
				exec(t, s, fmt.Sprintf("INSERT INTO season_teams (season_id, team_id, division) VALUES (3, %d, %d)", id, division))
			}
		}
	}
	for base := 0; base <= 10; base += 10 {
		for i := 1; i <= 10; i++ {
			for j := i + 1; j <= 10; j++ {
				exec(t, s, fmt.Sprintf(`INSERT INTO matches (season_id, matchday_id, team_a, team_b, published, has_result, score_a, score_b)
					VALUES (3, 1, %d, %d, 1, 1, 4, 2)`, base+i, base+j))
			}
		}
	}
}

func TestAdminTransition(t *testing.T) {
	a, s := newTestAPI(t)
	transitionSeasons(t, s)
	_, session := loggedIn(t, s, "admin@example.org", "admin")
	c := []string{"Cookie", cookie + "=" + session}
	_, managerSession := loggedIn(t, s, "manager@example.org", "manager")
	wantStatus(t, get(t, a, "/api/admin/transition", "Cookie", cookie+"="+managerSession), http.StatusForbidden, "forbidden")

	resp := decode[adminTransitionResponse](t, get(t, a, "/api/admin/transition", c...).Body.Bytes())
	if resp.Season == nil || *resp.Season != 3 || resp.Transition != nil || len(resp.Seasons) != 2 || resp.Seasons[0].Format != "dach2027" ||
		len(resp.Candidates) != 6 || resp.Candidates[0].Slug != "q1" {
		t.Fatalf("before = %+v", resp)
	}

	wantStatus(t, post(t, a, "/api/admin/transition", `{"from":4,"to":3}`, c...), http.StatusBadRequest, "bad_request")
	rec := post(t, a, "/api/admin/transition", `{"from":3,"to":4}`, c...)
	wantStatus(t, rec, http.StatusOK, "")
	tr := decode[adminTransitionJSON](t, rec.Body.Bytes())
	if tr.From.Format != "legacy" || tr.To.Format != "dach2027" {
		t.Errorf("formats = %q, %q", tr.From.Format, tr.To.Format)
	}
	if tr.Kind != "expansion_2027" || tr.Needed != 5 || len(tr.Division1) != 10 || tr.Preview != nil || strings.Join(tr.Blockers, ",") != "qualifier" {
		t.Fatalf("frozen = %+v", tr)
	}
	path := fmt.Sprintf("/api/admin/transition/%d", tr.ID)
	wantStatus(t, post(t, a, "/api/admin/transition", `{"from":3,"to":4}`, c...), http.StatusConflict, "conflict")

	rec = post(t, a, path+"/qualifier", `{"teams":["q1","q2","q3","q4"],"finalize":true}`, c...)
	wantStatus(t, rec, http.StatusBadRequest, "bad_request")
	rec = post(t, a, path+"/qualifier", `{"teams":["q1","q2","q3","q4","q5"],"finalize":true}`, c...)
	wantStatus(t, rec, http.StatusOK, "")
	tr = decode[adminTransitionJSON](t, rec.Body.Bytes())
	if tr.Preview == nil || len(tr.Preview.Ties) != 2 || tr.Preview.Ties[1].Lower.Name != "Team q5" || tr.FinalAt == nil {
		t.Fatalf("preview = %+v", tr.Preview)
	}

	level := `{"tablesUpper":2,"tablesLower":2,"gamesUpper":5,"gamesLower":5}`
	rec = post(t, a, path+"/ties/division1_division2", level, c...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), `"field":"ruling"`) {
		t.Errorf("level tie: %s", rec.Body)
	}
	rec = post(t, a, path+"/ties/division1_division2",
		`{"tablesUpper":2,"tablesLower":2,"gamesUpper":5,"gamesLower":5,"ruling":{"winner":"b3","reason":"Beschluss der Ligaleitung"}}`, c...)
	wantStatus(t, rec, http.StatusOK, "")
	wantStatus(t, post(t, a, path+"/publish", `{}`, c...), http.StatusConflict, "conflict")
	wantStatus(t, post(t, a, path+"/ties/division2_qualifier", `{"noShow":"b10"}`, c...), http.StatusOK, "")

	rec = post(t, a, path+"/publish", `{}`, c...)
	wantStatus(t, rec, http.StatusOK, "")
	pub := decode[struct {
		Entered    int                 `json:"entered"`
		Transition adminTransitionJSON `json:"transition"`
	}](t, rec.Body.Bytes())
	if pub.Entered != 24 || pub.Transition.Published == nil || pub.Transition.Result == nil ||
		len(pub.Transition.Result.Out) != 1 || pub.Transition.Result.Out[0].Slug != "b10" {
		t.Fatalf("published = %+v", pub)
	}
	if r := pub.Transition.Preview.Ties[0].Result; r == nil || r.Ruling == nil || r.Winner != "b3" {
		t.Errorf("ruled tie = %+v", r)
	}
	wantStatus(t, post(t, a, path+"/publish", `{}`, c...), http.StatusConflict, "conflict")
	wantStatus(t, post(t, a, path+"/discard", `{}`, c...), http.StatusConflict, "conflict")
	wantStatus(t, post(t, a, "/api/admin/transition/999/publish", `{}`, c...), http.StatusNotFound, "not_found")
}

func TestAdminTransitionStale(t *testing.T) {
	a, s := newTestAPI(t)
	transitionSeasons(t, s)
	_, session := loggedIn(t, s, "admin@example.org", "admin")
	c := []string{"Cookie", cookie + "=" + session}
	tr := decode[adminTransitionJSON](t, post(t, a, "/api/admin/transition", `{"from":3,"to":4}`, c...).Body.Bytes())
	if tr.Stale != nil {
		t.Fatalf("fresh = %+v", tr.Stale)
	}
	path := fmt.Sprintf("/api/admin/transition/%d", tr.ID)
	wantStatus(t, post(t, a, path+"/qualifier", `{"teams":["q1","q2","q3","q4","q5"],"finalize":true}`, c...), http.StatusOK, "")
	win := `{"tablesUpper":3,"tablesLower":1,"gamesUpper":6,"gamesLower":2}`
	wantStatus(t, post(t, a, path+"/ties/division1_division2", win, c...), http.StatusOK, "")
	wantStatus(t, post(t, a, path+"/ties/division2_qualifier", win, c...), http.StatusOK, "")

	exec(t, s, "INSERT INTO point_deductions (season_id, team_id, points, reason) VALUES (3, 5, 1, 'late')")
	resp := decode[adminTransitionResponse](t, get(t, a, "/api/admin/transition", c...).Body.Bytes())
	st := resp.Transition.Stale
	if st == nil || st.Reason != "changed" || strings.Join(st.Teams, ",") != "Team a5" || !strings.Contains(strings.Join(resp.Transition.Blockers, ","), "stale") {
		t.Fatalf("stale = %+v, blockers %v", st, resp.Transition.Blockers)
	}
	rec := post(t, a, path+"/publish", `{}`, c...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), "friere die Tabelle neu ein") {
		t.Errorf("publish stale: %s", rec.Body)
	}
}

func TestAdminTransitionTieMatches(t *testing.T) {
	a, s := newTestAPI(t)
	transitionSeasons(t, s)
	admin, session := loggedIn(t, s, "admin@example.org", "admin")
	c := []string{"Cookie", cookie + "=" + session}
	// Tie 2 is b10 (20) against q5 (25), played as a dach2027 duel; tie 1 has
	// no match and is entered by hand.
	exec(t, s, "INSERT INTO season_teams (season_id, team_id, division, is_qualifier) VALUES (3, 25, 2, 1)")
	exec(t, s, "INSERT INTO matches (id, season_id, stage, team_a, team_b, competition_format) VALUES (901, 3, 'qualifier_relegation', 20, 25, 'dach2027')")
	for id := 101; id <= 108; id++ {
		exec(t, s, fmt.Sprintf("INSERT INTO players (id, slug, name) VALUES (%d, 'pl%d', 'Player %d')", id, id, id))
	}
	tr := decode[adminTransitionJSON](t, post(t, a, "/api/admin/transition", `{"from":3,"to":4}`, c...).Body.Bytes())
	path := fmt.Sprintf("/api/admin/transition/%d", tr.ID)
	wantStatus(t, post(t, a, path+"/qualifier", `{"teams":["q1","q2","q3","q4","q5"],"finalize":true}`, c...), http.StatusOK, "")
	wantStatus(t, post(t, a, path+"/ties/division1_division2", `{"tablesUpper":3,"tablesLower":1,"gamesUpper":6,"gamesLower":2}`, c...), http.StatusOK, "")

	tie := func(id string) transitionTieJSON {
		t.Helper()
		resp := decode[adminTransitionResponse](t, get(t, a, "/api/admin/transition", c...).Body.Bytes())
		for _, tie := range resp.Transition.Preview.Ties {
			if tie.ID == id {
				return tie
			}
		}
		t.Fatalf("no tie %s", id)
		return transitionTieJSON{}
	}
	if m := tie("division1_division2").Match; m != nil {
		t.Fatalf("manual tie linked to %+v", m)
	}
	if m := tie("division2_qualifier").Match; m == nil || m.ID != 901 || m.State != "open" || m.Format != "dach2027" || m.Stale {
		t.Fatalf("open duel = %+v", m)
	}
	rec := post(t, a, path+"/ties/division2_qualifier/sync", `{}`, c...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), "kein gültiges") {
		t.Errorf("sync open: %s", rec.Body)
	}
	wantStatus(t, post(t, a, path+"/ties/division1_division2/sync", `{}`, c...), http.StatusConflict, "conflict")

	ctx := context.Background()
	publish := func(rev int64, reason string, tables ...store.DachTable) {
		t.Helper()
		if _, err := s.PublishDachResult(ctx, store.DachPublication{MatchID: 901, Source: store.DachFromAdmin, SourceRevision: rev,
			Reason: reason, By: &admin.ID, Tables: tables}); err != nil {
			t.Fatal(err)
		}
	}
	publish(0, "Raum ausgefallen", dachBo3(1, 101, 105, "aa", "a"), dachBo3(2, 102, 106, "bb", "b"),
		dachBo3(3, 103, 107, "ab", "draw"), dachBo3(4, 104, 108, "ab", "draw"))
	if m := tie("division2_qualifier").Match; m == nil || m.State != "ruling" || m.Revision != 1 {
		t.Fatalf("level duel = %+v", m)
	}
	rec = post(t, a, path+"/ties/division2_qualifier/sync", `{}`, c...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), `"field":"ruling"`) {
		t.Errorf("sync awaiting ruling: %s", rec.Body)
	}
	rec = post(t, a, path+"/ties/division2_qualifier/ruling", `{"revision":1,"winner":"a10","note":"Beschluss"}`, c...)
	wantStatus(t, rec, http.StatusBadRequest, "bad_request")
	if !strings.Contains(rec.Body.String(), `"field":"note"`) {
		t.Errorf("ruling for an outsider: %s", rec.Body)
	}
	rec = post(t, a, path+"/ties/division2_qualifier/ruling", `{"revision":2,"winner":"q5","note":"Beschluss"}`, c...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), `"field":"revision"`) {
		t.Errorf("ruling an old revision: %s", rec.Body)
	}
	wantStatus(t, post(t, a, path+"/ties/division1_division2/ruling", `{"revision":1,"winner":"a10","note":"x"}`, c...), http.StatusConflict, "conflict")
	rec = post(t, a, path+"/ties/division2_qualifier/ruling", `{"revision":1,"winner":"q5","note":"Beschluss"}`, c...)
	wantStatus(t, rec, http.StatusOK, "")
	wantStatus(t, post(t, a, path+"/ties/division2_qualifier/ruling", `{"revision":1,"winner":"b10","note":"Anders"}`, c...), http.StatusConflict, "conflict")
	if got := tie("division2_qualifier"); got.Match.State != "decided" || got.Result != nil {
		t.Fatalf("ruled duel = %+v", got)
	}
	wantStatus(t, post(t, a, path+"/ties/division2_qualifier/sync", `{}`, c...), http.StatusOK, "")
	if r := tie("division2_qualifier").Result; r == nil || r.Winner != "q5" || r.Ruling == nil || *r.Ruling != "Beschluss" {
		t.Fatalf("synced tie = %+v", r)
	}
	wantStatus(t, post(t, a, path+"/ties/division2_qualifier", `{"tablesUpper":3,"tablesLower":1,"gamesUpper":6,"gamesLower":2}`, c...),
		http.StatusConflict, "conflict")

	publish(1, "Protokollfehler", dachBo3(1, 101, 105, "aa", "a"), dachBo3(2, 102, 106, "aa", "a"),
		dachBo3(3, 103, 107, "aa", "a"), dachBo3(4, 104, 108, "bb", "b"))
	resp := decode[adminTransitionResponse](t, get(t, a, "/api/admin/transition", c...).Body.Bytes())
	if m := resp.Transition.Preview.Ties[1].Match; !m.Stale || m.Revision != 2 || !strings.Contains(strings.Join(resp.Transition.Blockers, ","), "tie_stale") {
		t.Fatalf("stale tie = %+v, blockers %v", m, resp.Transition.Blockers)
	}
	rec = post(t, a, path+"/publish", `{}`, c...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), "Relegationsspiels hat sich geändert") {
		t.Errorf("publish stale tie: %s", rec.Body)
	}
	exec(t, s, "INSERT INTO point_deductions (season_id, team_id, points, reason) VALUES (3, 5, 1, 'late')")
	rec = post(t, a, path+"/publish", `{}`, c...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), "friere die Tabelle neu ein") {
		t.Errorf("publish stale table and tie: %s", rec.Body)
	}
}
