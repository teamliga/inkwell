package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestCostShares(t *testing.T) {
	a, admin, manager, other := surveySetup(t)

	wantStatus(t, get(t, a, "/api/admin/cost-shares", manager...), http.StatusForbidden, "forbidden")
	type shares struct {
		AmountCents *int
		Teams       []adminCostShareJSON
	}
	got := decode[shares](t, get(t, a, "/api/admin/cost-shares", admin...).Body.Bytes())
	if got.AmountCents != nil || len(got.Teams) != 2 || got.Teams[0].Team.Slug != "bears" || got.Teams[0].Status != "open" {
		t.Fatalf("cost shares = %+v", got)
	}
	type view struct {
		Season      *managerSeasonJSON
		AmountCents *int
		Status      *string
		PaidOn      *string
		Note        *string
	}
	if v := decode[view](t, get(t, a, "/api/manager/team/crows/cost-share", manager...).Body.Bytes()); v.Season == nil || v.AmountCents != nil || *v.Status != "open" {
		t.Fatalf("manager's view without an amount = %+v", v)
	}

	for _, body := range []string{`{"amountCents":-1}`, `{"amountCents":1000001}`} {
		rec := post(t, a, "/api/admin/cost-shares/1", body, admin...)
		wantStatus(t, rec, http.StatusBadRequest, "bad_request")
		if !strings.Contains(rec.Body.String(), `"field":"amountCents"`) {
			t.Errorf("%s: %s", body, rec.Body)
		}
	}
	wantStatus(t, post(t, a, "/api/admin/cost-shares/9", `{"amountCents":1000}`, admin...), http.StatusNotFound, "not_found")
	wantStatus(t, post(t, a, "/api/admin/cost-shares/1", `{"amountCents":1000}`, manager...), http.StatusForbidden, "forbidden")
	rec := post(t, a, "/api/admin/cost-shares/1", `{"amountCents":1000}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	if rec.Body.String() != `{"amountCents":1000}`+"\n" && rec.Body.String() != `{"amountCents":1000}` {
		t.Fatalf("amount = %s", rec.Body)
	}

	path := "/api/admin/cost-shares/1/1"
	for name, body := range map[string]string{
		"status": `{"status":"invoiced"}`,
		"paidOn": `{"status":"paid","paidOn":"morgen"}`,
		"note":   `{"status":"paid","note":"` + strings.Repeat("x", 501) + `"}`,
	} {
		rec := post(t, a, path, body, admin...)
		wantStatus(t, rec, http.StatusBadRequest, "bad_request")
		if !strings.Contains(rec.Body.String(), `"field":"`+name+`"`) {
			t.Errorf("%s: %s", name, rec.Body)
		}
	}
	wantStatus(t, post(t, a, "/api/admin/cost-shares/1/3", `{"status":"paid"}`, admin...), http.StatusNotFound, "not_found")
	wantStatus(t, post(t, a, path, `{"status":"paid"}`, manager...), http.StatusForbidden, "forbidden")

	rec = post(t, a, path, `{"status":"paid","paidOn":"2026-11-07","note":" bar "}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	if row := decode[adminCostShareJSON](t, rec.Body.Bytes()); row.Status != "paid" || *row.PaidOn != "2026-11-07" || *row.Note != "bar" {
		t.Fatalf("row = %+v", row)
	}

	mine := decode[view](t, get(t, a, "/api/manager/team/crows/cost-share", manager...).Body.Bytes())
	if *mine.AmountCents != 1000 || *mine.Status != "paid" || *mine.PaidOn != "2026-11-07" || *mine.Note != "bar" {
		t.Fatalf("manager's view = %+v", mine)
	}
	wantStatus(t, get(t, a, "/api/manager/team/bears/cost-share", manager...), http.StatusNotFound, "not_found")
	theirs := decode[view](t, get(t, a, "/api/manager/team/bears/cost-share", other...).Body.Bytes())
	if *theirs.AmountCents != 1000 || *theirs.Status != "open" || theirs.PaidOn != nil {
		t.Fatalf("other team's view = %+v", theirs)
	}

	rec = post(t, a, path, `{"status":"waived","paidOn":"2026-11-07"}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	if row := decode[adminCostShareJSON](t, rec.Body.Bytes()); row.Status != "waived" || row.PaidOn != nil || row.Note != nil {
		t.Fatalf("waived = %+v", row)
	}
	wantStatus(t, post(t, a, "/api/admin/cost-shares/1", `{"amountCents":null}`, admin...), http.StatusOK, "")
	if got := decode[shares](t, get(t, a, "/api/admin/cost-shares", admin...).Body.Bytes()); got.AmountCents != nil {
		t.Fatalf("cleared amount = %v", *got.AmountCents)
	}
}
