package api

import (
	"context"
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

type adminStreamerResp struct {
	ID      int64  `json:"id"`
	Slug    string `json:"slug"`
	Name    string `json:"name"`
	Public  bool   `json:"public"`
	Account *struct {
		ID     int64  `json:"id"`
		Email  string `json:"email"`
		Status string `json:"status"`
	} `json:"account"`
	Upcoming     int     `json:"upcoming"`
	Streams      int     `json:"streams"`
	StatsMissing int     `json:"statsMissing"`
	DueCents     int     `json:"dueCents"`
	PaidCents    int     `json:"paidCents"`
	PaidAt       *string `json:"paidAt"`
	Onboarding   struct {
		Done  int `json:"done"`
		Total int `json:"total"`
	} `json:"onboarding"`
	CallDone bool `json:"callDone"`
}

type adminStreamersResp struct {
	Season *struct {
		ID        int64  `json:"id"`
		Name      string `json:"name"`
		RateCents int    `json:"rateCents"`
	} `json:"season"`
	Paid      bool                `json:"paid"`
	Streamers []adminStreamerResp `json:"streamers"`
	Link      string              `json:"link"`
	Mailed    bool                `json:"mailed"`
}

func (r adminStreamersResp) find(slug string) adminStreamerResp {
	for _, s := range r.Streamers {
		if s.Slug == slug {
			return s
		}
	}
	return adminStreamerResp{}
}

func TestAdminStreamers(t *testing.T) {
	a, s, streamer, admin, manager, _ := streamerAPI(t)
	wantStatus(t, get(t, a, "/api/admin/streamers"), http.StatusUnauthorized, "unauthorized")
	wantStatus(t, get(t, a, "/api/admin/streamers", streamer...), http.StatusForbidden, "forbidden")
	wantStatus(t, get(t, a, "/api/admin/streamers", manager...), http.StatusForbidden, "forbidden")

	list := decode[adminStreamersResp](t, get(t, a, "/api/admin/streamers", admin...).Body.Bytes())
	if list.Season == nil || list.Season.RateCents != 1500 || len(list.Streamers) != 2 {
		t.Fatalf("list = %+v", list)
	}
	d := list.find("demo-streamer")
	if d.Account == nil || d.Account.Email != "streamer@example.org" || d.Account.Status != "active" || d.Upcoming != 1 || d.Streams != 2 ||
		d.StatsMissing != 0 || d.DueCents != 1500 || d.Onboarding.Total != 7 || d.Onboarding.Done != 3 || d.CallDone {
		t.Fatalf("demo streamer = %+v", d)
	}
	if f := list.find("funkenfee"); f.Account != nil || f.Streams != 1 || f.StatsMissing != 1 {
		t.Fatalf("funkenfee = %+v", f)
	}

	wantStatus(t, post(t, a, "/api/admin/streamers", `{"name":""}`, admin...), http.StatusBadRequest, "bad_request")
	rec := post(t, a, "/api/admin/streamers", `{"name":"Neue Stimme","email":"Neu@Example.org"}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	list = decode[adminStreamersResp](t, rec.Body.Bytes())
	n := list.find("neue-stimme")
	if n.ID == 0 || n.Account == nil || n.Account.Email != "neu@example.org" || n.Account.Status != "pending" ||
		!strings.Contains(list.Link, "/account-signup#") {
		t.Fatalf("created = %+v (%s)", n, list.Link)
	}
	acc, err := s.AccountByEmail(context.Background(), "neu@example.org")
	if err != nil || !acc.HasRole("streamer") {
		t.Fatalf("invited account = %+v, %v", acc, err)
	}
	if hasAudit(t, s, "streamer.create") == nil || hasAudit(t, s, "streamer.link") == nil {
		t.Fatal("no create/link audit")
	}

	rec = post(t, a, "/api/admin/streamers", `{"name":"Zweitprofil","email":"streamer@example.org"}`, admin...)
	wantStatus(t, rec, http.StatusConflict, "conflict")

	rec = post(t, a, "/api/admin/streamers", `{"name":"Judge streamt","email":"judge@example.org"}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	list = decode[adminStreamersResp](t, rec.Body.Bytes())
	if j := list.find("judge-streamt"); j.Account == nil || j.Account.Status != "active" || list.Link != "" {
		t.Fatalf("linked active account = %+v (%q)", j, list.Link)
	}
	if acc, _ := s.AccountByEmail(context.Background(), "judge@example.org"); !acc.HasRole("streamer") || !acc.HasRole("judge") {
		t.Fatalf("judge's roles = %v", acc.Roles)
	}

	path := "/api/admin/streamers/" + strconv.FormatInt(n.ID, 10)
	wantStatus(t, post(t, a, path, `{"name":"Neue Stimme","twitch":"twitch.tv/x","public":true}`, admin...), http.StatusBadRequest, "bad_request")
	rec = post(t, a, path, `{"name":"Neue Stimme","bio":"Bio","twitch":"https://www.twitch.tv/neu","public":false}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	if u := decode[adminStreamersResp](t, rec.Body.Bytes()).find("neue-stimme"); u.Public {
		t.Fatalf("updated = %+v", u)
	}
	rec = post(t, a, path+"/call", `{"done":true}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	if u := decode[adminStreamersResp](t, rec.Body.Bytes()).find("neue-stimme"); !u.CallDone || u.Onboarding.Done != 3 {
		t.Fatalf("after the call = %+v", u)
	}
	rec = post(t, a, path+"/unlink", `{}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	if u := decode[adminStreamersResp](t, rec.Body.Bytes()).find("neue-stimme"); u.Account != nil {
		t.Fatalf("after unlink = %+v", u)
	}
	if acc, err := s.AccountByEmail(context.Background(), "neu@example.org"); err == nil && acc.HasRole("streamer") {
		t.Fatalf("pending account kept the streamer role: %v", acc.Roles)
	}
	rec = post(t, a, path+"/link", `{"email":"neu2@example.org"}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	if u := decode[adminStreamersResp](t, rec.Body.Bytes()); u.find("neue-stimme").Account == nil || u.Link == "" {
		t.Fatalf("after link = %+v", u)
	}
	wantStatus(t, post(t, a, path+"/link", `{"email":"streamer@example.org"}`, admin...), http.StatusConflict, "conflict")

	wantStatus(t, post(t, a, "/api/admin/streamers/1/delete", `{}`, admin...), http.StatusConflict, "conflict")
	rec = post(t, a, path+"/delete", `{}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	if u := decode[adminStreamersResp](t, rec.Body.Bytes()); u.find("neue-stimme").ID != 0 {
		t.Fatal("deleted streamer still listed")
	}
	wantStatus(t, post(t, a, path+"/delete", `{}`, admin...), http.StatusNotFound, "not_found")

	rec = post(t, a, "/api/admin/streamers/rate", `{"rateCents":2000}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	if u := decode[adminStreamersResp](t, rec.Body.Bytes()); u.Season.RateCents != 2000 || u.find("demo-streamer").DueCents != 2000 {
		t.Fatalf("after the rate = %+v", u)
	}
	wantStatus(t, post(t, a, "/api/admin/streamers/rate", `{"rateCents":-1}`, admin...), http.StatusBadRequest, "bad_request")
	if hasAudit(t, s, "season.stream_rate") == nil {
		t.Fatal("no rate audit")
	}

	a.WithDataDir(t.TempDir())
	rec = postImage(t, a, "/api/admin/streamers/2/photo", "image/png", pngBytes(t, 8, 8), admin...)
	wantStatus(t, rec, http.StatusOK, "")
	if get(t, a, "/media/streamers/funkenfee", admin...).Code != http.StatusOK {
		t.Fatal("photo not served")
	}
	wantStatus(t, get(t, a, "/media/streamers/funkenfee"), http.StatusNotFound, "")
	wantStatus(t, post(t, a, "/api/admin/streamers/2/photo/delete", `{}`, admin...), http.StatusOK, "")
}

type adminStreamsResp struct {
	Streams []struct {
		MatchID  int64 `json:"matchId"`
		Streamer struct {
			ID   int64  `json:"id"`
			Slug string `json:"slug"`
		} `json:"streamer"`
		Channel    *string          `json:"channel"`
		CoStreamer *string          `json:"coStreamer"`
		Stats      *streamStatsResp `json:"stats"`
	} `json:"streams"`
	Streamers []struct {
		ID   int64  `json:"id"`
		Slug string `json:"slug"`
		Name string `json:"name"`
	} `json:"streamers"`
}

func TestAdminStreams(t *testing.T) {
	a, s, _, admin, _, _ := streamerAPI(t)
	list := decode[adminStreamsResp](t, get(t, a, "/api/admin/streams", admin...).Body.Bytes())
	if len(list.Streams) != 3 || len(list.Streamers) != 2 || list.Streams[0].MatchID != 122 || list.Streams[0].Stats == nil {
		t.Fatalf("streams = %+v", list)
	}

	rec := post(t, a, "/api/admin/streams/172", `{"streamerId":2,"channel":"ltd1"}`, admin...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	rec = post(t, a, "/api/admin/streams/121", `{"streamerId":2,"channel":"ltd1","coStreamer":"Hilfe"}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	list = decode[adminStreamsResp](t, rec.Body.Bytes())
	if len(list.Streams) != 4 || list.Streams[0].MatchID != 121 || list.Streams[0].Streamer.Slug != "funkenfee" || *list.Streams[0].CoStreamer != "Hilfe" {
		t.Fatalf("after assigning = %+v", list.Streams)
	}
	if e := hasAudit(t, s, "stream.assign"); e == nil {
		t.Fatal("no assign audit")
	}
	wantStatus(t, post(t, a, "/api/admin/streams/121", `{"streamerId":99,"channel":"ltd1"}`, admin...), http.StatusBadRequest, "bad_request")
	rec = post(t, a, "/api/admin/streams/121", `{"streamerId":null}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	if l := decode[adminStreamsResp](t, rec.Body.Bytes()); len(l.Streams) != 3 {
		t.Fatalf("after unassigning = %+v", l.Streams)
	}
	wantStatus(t, post(t, a, "/api/admin/streams/99999", `{"streamerId":1}`, admin...), http.StatusNotFound, "not_found")

	rec = get(t, a, "/api/admin/streams.csv", admin...)
	wantStatus(t, rec, http.StatusOK, "")
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("csv headers = %v", rec.Header())
	}
	rows, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 || rows[0][0] != "matchId" || rows[1][0] != "122" || !strings.Contains(strings.Join(rows[1], ","), "87") {
		t.Fatalf("csv = %v", rows)
	}
	wantStatus(t, get(t, a, "/api/admin/streams.csv?season=1", admin...), http.StatusOK, "")
}
