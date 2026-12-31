package api

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"inkwell/internal/store"
)

func TestManagerDACHDeputies(t *testing.T) {
	f := dachRosterAPI(t)
	ctx := context.Background()
	for id := int64(1); id <= 6; id++ {
		if _, err := f.s.JoinDACHRoster(ctx, store.DACHJoin{SeasonID: 4, TeamID: 1, PlayerID: id}, nil, dachRosterNow); err != nil {
			t.Fatal(err)
		}
	}
	dep, depSession := loggedInAt(t, f.s, dachRosterNow, "d@example.org")
	deputy := []string{"Cookie", cookie + "=" + depSession}
	if _, err := f.s.VerifyPlayerAccount(ctx, dep.ID, 1, "Discord-Abgleich", nil, dachRosterNow); err != nil {
		t.Fatal(err)
	}
	const base = "/api/manager/team/crows/dach-deputies"
	const rosterPath = "/api/manager/team/crows/dach-roster"

	wantStatus(t, get(t, f.a, base), http.StatusUnauthorized, "unauthorized")
	wantStatus(t, get(t, f.a, rosterPath, deputy...), http.StatusForbidden, "forbidden")
	wantStatus(t, get(t, f.a, base, f.rival...), http.StatusNotFound, "not_found")
	if got := decode[[]managerTeamJSON](t, get(t, f.a, "/api/deputy/teams", deputy...).Body.Bytes()); len(got) != 0 {
		t.Fatalf("deputy teams before a grant = %+v", got)
	}

	got := decode[dachDeputiesResponse](t, get(t, f.a, base, f.manager...).Body.Bytes())
	if !got.CanEdit || len(got.Deputies) != 0 || len(got.Candidates) != 6 || len(got.Permissions) != 4 {
		t.Fatalf("manager's empty deputies = %+v", got)
	}
	for _, c := range got.Candidates {
		if c.Verified != (c.PlayerID == 1) {
			t.Fatalf("candidate %+v", c)
		}
	}

	for _, tc := range []struct {
		body, status, field string
	}{
		{`{"permissions":["roster"]}`, "bad_request", "player"},
		{`{"player":1,"permissions":[]}`, "bad_request", "permissions"},
		{`{"player":1,"permissions":["captain"]}`, "bad_request", "permissions"},
		{`{"player":2,"permissions":["roster"]}`, "conflict", "player"},
		{`{"player":9,"permissions":["roster"]}`, "not_found", "player"},
	} {
		rec := post(t, f.a, base, tc.body, f.manager...)
		code := map[string]int{"bad_request": http.StatusBadRequest, "conflict": http.StatusConflict, "not_found": http.StatusNotFound}[tc.status]
		wantStatus(t, rec, code, tc.status)
		if !strings.Contains(rec.Body.String(), `"field":"`+tc.field+`"`) {
			t.Fatalf("%s: %s", tc.body, rec.Body.String())
		}
	}
	wantStatus(t, post(t, f.a, base, `{"player":1,"permissions":["roster"]}`, f.rival...), http.StatusNotFound, "not_found")

	rec := post(t, f.a, base, `{"player":1,"permissions":["roster","schedule","roster"]}`, f.manager...)
	wantStatus(t, rec, http.StatusOK, "")
	got = decode[dachDeputiesResponse](t, rec.Body.Bytes())
	if len(got.Deputies) != 1 || got.Deputies[0].AccountID != dep.ID || got.Deputies[0].PlayerID != 1 || !got.Deputies[0].Active ||
		!slices.Equal(got.Deputies[0].Permissions, []string{"roster", "schedule"}) {
		t.Fatalf("granted = %+v", got)
	}
	if strings.Contains(rec.Body.String(), "@") {
		t.Fatalf("deputy list shows an email: %s", rec.Body.String())
	}

	// The deputy reaches the team's roster and nothing else of the team area.
	teams := decode[[]managerTeamJSON](t, get(t, f.a, "/api/deputy/teams", deputy...).Body.Bytes())
	if len(teams) != 1 || teams[0].Slug != "crows" {
		t.Fatalf("deputy teams = %+v", teams)
	}
	ro := decode[dachRosterResponse](t, get(t, f.a, rosterPath, deputy...).Body.Bytes())
	if !ro.CanEdit || ro.CanSetCountry || ro.CanAttest || len(ro.Active) != 6 {
		t.Fatalf("deputy's roster = %+v", ro)
	}
	wantStatus(t, get(t, f.a, "/api/manager/team/badgers/dach-roster", deputy...), http.StatusForbidden, "forbidden")
	wantStatus(t, get(t, f.a, "/api/manager/team/nobody/dach-roster", deputy...), http.StatusForbidden, "forbidden")
	wantStatus(t, get(t, f.a, "/api/manager/teams", deputy...), http.StatusForbidden, "forbidden")
	wantStatus(t, get(t, f.a, "/api/manager/team/crows", deputy...), http.StatusForbidden, "forbidden")
	wantStatus(t, get(t, f.a, "/api/manager/team/crows/roster", deputy...), http.StatusForbidden, "forbidden")
	wantStatus(t, get(t, f.a, rosterPath+"/candidates?q=Person", deputy...), http.StatusOK, "")
	wantStatus(t, post(t, f.a, rosterPath+"/join", `{"player":7}`, deputy...), http.StatusOK, "")
	wantStatus(t, post(t, f.a, rosterPath+"/country", `{"country":"AT"}`, deputy...), http.StatusForbidden, "forbidden")
	wantStatus(t, post(t, f.a, rosterPath+"/7/photo/delete", `{}`, deputy...), http.StatusOK, "")

	mine := decode[dachDeputiesResponse](t, get(t, f.a, base, deputy...).Body.Bytes())
	if mine.CanEdit || len(mine.Candidates) != 0 || !slices.Equal(mine.Mine, []string{"roster", "schedule"}) || len(mine.Deputies) != 1 {
		t.Fatalf("deputy's own view = %+v", mine)
	}
	wantStatus(t, post(t, f.a, base, `{"player":2,"permissions":["roster"]}`, deputy...), http.StatusForbidden, "forbidden")
	wantStatus(t, post(t, f.a, base+"/"+strconv.FormatInt(dep.ID, 10)+"/revoke", `{}`, deputy...), http.StatusForbidden, "forbidden")

	// A new grant replaces the old one, and without the roster right the
	// roster is read-only.
	wantStatus(t, post(t, f.a, base, `{"player":1,"permissions":["lineup"]}`, f.manager...), http.StatusOK, "")
	if ro := decode[dachRosterResponse](t, get(t, f.a, rosterPath, deputy...).Body.Bytes()); ro.CanEdit {
		t.Fatalf("lineup deputy may edit the roster: %+v", ro)
	}
	wantStatus(t, get(t, f.a, rosterPath+"/candidates?q=Person", deputy...), http.StatusForbidden, "forbidden")
	wantStatus(t, post(t, f.a, rosterPath+"/join", `{"player":8}`, deputy...), http.StatusForbidden, "forbidden")
	wantStatus(t, post(t, f.a, rosterPath+"/7/photo/delete", `{}`, deputy...), http.StatusForbidden, "forbidden")

	wantStatus(t, post(t, f.a, base+"/x/revoke", `{}`, f.manager...), http.StatusNotFound, "not_found")
	rec = post(t, f.a, base+"/"+strconv.FormatInt(dep.ID, 10)+"/revoke", `{}`, f.manager...)
	wantStatus(t, rec, http.StatusOK, "")
	if got := decode[dachDeputiesResponse](t, rec.Body.Bytes()); len(got.Deputies) != 0 {
		t.Fatalf("after revocation = %+v", got)
	}
	wantStatus(t, post(t, f.a, base+"/"+strconv.FormatInt(dep.ID, 10)+"/revoke", `{}`, f.manager...), http.StatusNotFound, "not_found")
	wantStatus(t, get(t, f.a, rosterPath, deputy...), http.StatusForbidden, "forbidden")
	if got := decode[[]managerTeamJSON](t, get(t, f.a, "/api/deputy/teams", deputy...).Body.Bytes()); len(got) != 0 {
		t.Fatalf("deputy teams after revocation = %+v", got)
	}

	if got := decode[dachDeputiesResponse](t, get(t, f.a, base, f.admin...).Body.Bytes()); !got.CanEdit {
		t.Fatalf("admin's deputies = %+v", got)
	}
}

// A grant counts only while its player is on the roster, so a departed
// deputy loses the roster at once.
func TestManagerDACHDeputyLapsesWithRoster(t *testing.T) {
	f := dachRosterAPI(t)
	ctx := context.Background()
	if _, err := f.s.JoinDACHRoster(ctx, store.DACHJoin{SeasonID: 4, TeamID: 1, PlayerID: 1}, nil, dachRosterNow); err != nil {
		t.Fatal(err)
	}
	dep, depSession := loggedInAt(t, f.s, dachRosterNow, "d@example.org")
	deputy := []string{"Cookie", cookie + "=" + depSession}
	if _, err := f.s.VerifyPlayerAccount(ctx, dep.ID, 1, "Discord-Abgleich", nil, dachRosterNow); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, post(t, f.a, "/api/manager/team/crows/dach-deputies", `{"player":1,"permissions":["result"]}`, f.manager...), http.StatusOK, "")
	wantStatus(t, get(t, f.a, "/api/manager/team/crows/dach-roster", deputy...), http.StatusOK, "")
	if err := f.s.LeaveDACHRoster(ctx, 4, 1, 1, nil, dachRosterNow); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, get(t, f.a, "/api/manager/team/crows/dach-roster", deputy...), http.StatusForbidden, "forbidden")
}

func TestManagerDACHDeputiesNeedDACHSeason(t *testing.T) {
	f := dachRosterAPI(t)
	exec(t, f.s, "UPDATE seasons SET competition_format = 'legacy' WHERE id = 4")
	wantStatus(t, get(t, f.a, "/api/manager/team/crows/dach-deputies", f.manager...), http.StatusConflict, "conflict")
	_, other := loggedInAt(t, f.s, dachRosterNow, "x@example.org")
	wantStatus(t, get(t, f.a, "/api/manager/team/crows/dach-deputies", "Cookie", cookie+"="+other), http.StatusForbidden, "forbidden")
	if got := decode[[]managerTeamJSON](t, get(t, f.a, "/api/deputy/teams", "Cookie", cookie+"="+other).Body.Bytes()); len(got) != 0 {
		t.Fatalf("deputy teams in a legacy season = %+v", got)
	}
}

func TestDisabledDeputyCandidate(t *testing.T) {
	f := dachRosterAPI(t)
	ctx := context.Background()
	if _, err := f.s.JoinDACHRoster(ctx, store.DACHJoin{SeasonID: 4, TeamID: 1, PlayerID: 1}, nil, dachRosterNow); err != nil {
		t.Fatal(err)
	}
	dep, _ := loggedInAt(t, f.s, dachRosterNow, "d@example.org")
	if _, err := f.s.VerifyPlayerAccount(ctx, dep.ID, 1, "Test", nil, dachRosterNow); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetDisabled(ctx, dep.ID, true, nil, dachRosterNow); err != nil {
		t.Fatal(err)
	}
	got := decode[dachDeputiesResponse](t, get(t, f.a, "/api/manager/team/crows/dach-deputies", f.manager...).Body.Bytes())
	if len(got.Candidates) != 1 || !got.Candidates[0].Verified || !got.Candidates[0].Disabled {
		t.Fatalf("candidates: %+v", got.Candidates)
	}
}
