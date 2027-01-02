package api

import (
	"context"
	"net/http"
	"strconv"
	"testing"
)

type adminJudgesResp struct {
	Judges []struct {
		ID       int64  `json:"id"`
		Email    string `json:"email"`
		Status   string `json:"status"`
		Upcoming int    `json:"upcoming"`
		Judged   int    `json:"judged"`
		Slots    int    `json:"slots"`
	} `json:"judges"`
}

func TestAdminJudges(t *testing.T) {
	a, s, judge, admin, manager := judgeAPI(t)
	acc, err := s.AccountByEmail(context.Background(), "judge@example.org")
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, get(t, a, "/api/admin/judges", manager...), http.StatusForbidden, "forbidden")
	wantStatus(t, get(t, a, "/api/admin/judges", judge...), http.StatusForbidden, "forbidden")
	list := decode[adminJudgesResp](t, get(t, a, "/api/admin/judges", admin...).Body.Bytes())
	if len(list.Judges) != 1 || list.Judges[0].ID != acc.ID || list.Judges[0].Email != "judge@example.org" ||
		list.Judges[0].Status != "active" || list.Judges[0].Upcoming != 1 || list.Judges[0].Slots != 3 {
		t.Fatalf("admin judges = %+v", list)
	}

	exec(t, s, "UPDATE matches SET judge_id = NULL; UPDATE matches SET judge_id = "+strconv.FormatInt(acc.ID, 10)+" WHERE id IN (121, 127)")
	list = decode[adminJudgesResp](t, get(t, a, "/api/admin/judges", admin...).Body.Bytes())
	if list.Judges[0].Judged != 1 {
		t.Fatalf("judged = %d, want 1 (121 is played, 127 isn't)", list.Judges[0].Judged)
	}
}
