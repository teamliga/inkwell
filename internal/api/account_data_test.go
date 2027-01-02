package api

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func TestAccountExport(t *testing.T) {
	a, s := newTestAPI(t)
	_, session := loggedIn(t, s, "judge@example.org", "judge")
	loggedIn(t, s, "other@example.org", "judge")
	judge := cookieOf(session)
	wantStatus(t, get(t, a, "/api/auth/export"), http.StatusUnauthorized, "unauthorized")

	rec := get(t, a, "/api/auth/export", judge...)
	wantStatus(t, rec, http.StatusOK, "")
	if cd := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, `attachment; filename="inkwell-datenauskunft-`) {
		t.Errorf("Content-Disposition = %q", cd)
	}
	body := rec.Body.String()
	for _, want := range []string{"judge@example.org", "account.signup"} {
		if !strings.Contains(body, want) {
			t.Errorf("export lacks %s", want)
		}
	}
	for _, hidden := range []string{"other@example.org", "password_hash", "token_hash"} {
		if strings.Contains(body, hidden) {
			t.Errorf("export holds %s", hidden)
		}
	}
	if hasAudit(t, s, "account.data_export") == nil {
		t.Error("the export isn't audited")
	}
}

func TestAdminEraseAccount(t *testing.T) {
	a, s := newTestAPI(t)
	me, session := loggedIn(t, s, "admin@example.org", "admin")
	judge, judgeSession := loggedIn(t, s, "judge@example.org", "judge")
	admin := cookieOf(session)
	path := func(id int64) string { return "/api/admin/accounts/" + strconv.FormatInt(id, 10) + "/erase" }
	wantStatus(t, post(t, a, path(me.ID), `{}`, cookieOf(judgeSession)...), http.StatusForbidden, "forbidden")
	wantStatus(t, post(t, a, path(me.ID), `{}`, admin...), http.StatusConflict, "conflict")
	wantStatus(t, post(t, a, path(judge.ID), `{}`, admin...), http.StatusOK, "")
	wantStatus(t, post(t, a, path(judge.ID), `{}`, admin...), http.StatusNotFound, "not_found")
	wantStatus(t, get(t, a, "/api/auth/export", cookieOf(judgeSession)...), http.StatusUnauthorized, "unauthorized")

	log := get(t, a, "/api/admin/audit", admin...).Body.String()
	if strings.Contains(log, "judge@example.org") || !strings.Contains(log, `"name":"Gelöschtes Konto"`) {
		t.Errorf("activity log after erasing: %s", log)
	}
}

func TestAdminPageDraft(t *testing.T) {
	a, c := contentAdmin(t)
	wantStatus(t, get(t, a, "/api/admin/pages/regelwerk/draft", c...), http.StatusNotFound, "not_found")
	rec := get(t, a, "/api/admin/pages/datenschutz/draft", c...)
	wantStatus(t, rec, http.StatusOK, "")
	draft := decode[struct{ Body string }](t, rec.Body.Bytes()).Body
	if !strings.Contains(draft, "**"+a.cookieName()+"** (Cookie)") {
		t.Errorf("the draft doesn't name the session cookie:\n%s", draft)
	}
	rec = post(t, a, "/api/admin/pages/impressum", `{"title":"Impressum","body":"[[Name]]\n[[Ort]]"}`, c...)
	wantStatus(t, rec, http.StatusBadRequest, "bad_request")
	if !strings.Contains(rec.Body.String(), `"field":"body"`) || !strings.Contains(rec.Body.String(), "[[Name]]") {
		t.Errorf("error = %s", rec.Body)
	}
	wantStatus(t, post(t, a, "/api/admin/pages/impressum", `{"title":"Impressum","body":"Kim Muster"}`, c...), http.StatusOK, "")
	wantStatus(t, post(t, a, "/api/admin/pages/regelwerk", `{"title":"Regelwerk","body":"[[x]]"}`, c...), http.StatusOK, "")
}
