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

var extrasNow = time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)

func extrasAPI(t *testing.T) (*API, *store.Store, []string) {
	t.Helper()
	a, s := newTestAPI(t)
	a.WithSetChamps()
	a.now = func() time.Time { return extrasNow }
	_, session := loggedIn(t, s, "admin@example.org", "admin")
	return a, s, cookieOf(session)
}

type setChampsEventsResp struct {
	Events []struct {
		ID             int64   `json:"id"`
		SetNumber      int     `json:"setNumber"`
		Name           string  `json:"name"`
		StoreName      *string `json:"storeName"`
		Country        string  `json:"country"`
		EventDate      string  `json:"eventDate"`
		PlayerCount    *int    `json:"playerCount"`
		EventURL       *string `json:"eventUrl"`
		WinnerName     *string `json:"winnerName"`
		WinnerGamertag *string `json:"winnerGamertag"`
		Top8           []struct {
			Place      int     `json:"place"`
			Gamertag   *string `json:"gamertag"`
			PlayerName string  `json:"playerName"`
			Wins       *int    `json:"wins"`
		} `json:"top8"`
	} `json:"events"`
	Sets        []int `json:"sets"`
	GeneratedAt int64 `json:"generatedAt"`
}

type setChampsRankingResp struct {
	Players []struct {
		Name      string  `json:"name"`
		Gamertag  *string `json:"gamertag"`
		Events    int     `json:"events"`
		Top8      int     `json:"top8"`
		Wins      int     `json:"wins"`
		BestPlace int     `json:"bestPlace"`
		Points    int     `json:"points"`
		Rank      int     `json:"rank"`
	} `json:"players"`
	Sets                []int `json:"sets"`
	TotalEvents         int   `json:"totalEvents"`
	UniquePlayers       int   `json:"uniquePlayers"`
	TotalParticipations int   `json:"totalParticipations"`
	EventsInFilter      int   `json:"eventsInFilter"`
	Points              []int `json:"points"`
}

const setChampsCSV = `setNumber,eventName,eventDate,storeName,city,region,country,playerCount,eventUrl,place,playerName,gamertag,wins,losses,draws
9,Set Champs Köln,2026-10-04,Spielwiese,Köln,NRW,DE,24,https://play.example/events/4711,1,Mia K,Sternchen,6,1,0
9,Set Champs Köln,2026-10-04,Spielwiese,Köln,NRW,DE,24,https://play.example/events/4711,2,Ole B,,5,2,0
10,Set Champs Bonn,2026-11-01,Kartenhaus,Bonn,NRW,DE,16,,1,Ole B,,5,0,0
10,Set Champs Bonn,2026-11-01,Kartenhaus,Bonn,NRW,DE,16,,2,Mia K,sternchen,4,1,0
`

type importResp struct {
	Items []struct {
		Action string `json:"action"`
		Event  struct {
			Name string `json:"name"`
		} `json:"event"`
	} `json:"items"`
	Errors []struct {
		Line    int    `json:"line"`
		Message string `json:"message"`
	} `json:"errors"`
	Saved bool `json:"saved"`
}

func TestSetChampsImportAndRanking(t *testing.T) {
	a, s, admin := extrasAPI(t)
	body := func(text string, save bool) string {
		return `{"text":` + strconv.Quote(text) + `,"save":` + strconv.FormatBool(save) + `}`
	}
	wantStatus(t, post(t, a, "/api/admin/set-champs/import", body(setChampsCSV, false)), http.StatusUnauthorized, "unauthorized")

	bad := strings.Replace(setChampsCSV, ",2,Ole B,,5,2,0", ",9,Ole B,,5,2,0", 1)
	bad = strings.Replace(bad, "2026-11-01", "1.11.2026", 2)
	rec := post(t, a, "/api/admin/set-champs/import", body(bad, true), admin...)
	wantStatus(t, rec, http.StatusOK, "")
	resp := decode[importResp](t, rec.Body.Bytes())
	if resp.Saved || len(resp.Errors) < 2 || resp.Errors[0].Line != 3 || !strings.Contains(resp.Errors[0].Message, "Platz") {
		t.Fatalf("invalid import = %+v", resp)
	}
	if list, _ := s.SetChampsEvents(context.Background(), 0); len(list) != 0 {
		t.Fatalf("an invalid import stored %+v", list)
	}

	rec = post(t, a, "/api/admin/set-champs/import", body(setChampsCSV, false), admin...)
	resp = decode[importResp](t, rec.Body.Bytes())
	if resp.Saved || len(resp.Errors) != 0 || len(resp.Items) != 2 || resp.Items[0].Action != "create" {
		t.Fatalf("preview = %s", rec.Body)
	}
	if list, _ := s.SetChampsEvents(context.Background(), 0); len(list) != 0 {
		t.Fatal("the preview stored events")
	}
	resp = decode[importResp](t, post(t, a, "/api/admin/set-champs/import", body(setChampsCSV, true), admin...).Body.Bytes())
	if !resp.Saved || len(resp.Items) != 2 {
		t.Fatalf("import = %+v", resp)
	}
	if hasAudit(t, s, "set_champs.import") == nil {
		t.Fatal("import not audited")
	}

	events := getJSON[setChampsEventsResp](t, a, "/api/set-champs/events")
	if len(events.Events) != 2 || events.Events[0].Name != "Set Champs Bonn" || events.Sets[0] != 10 || events.GeneratedAt == 0 {
		t.Fatalf("events = %+v", events)
	}
	köln := events.Events[1]
	if köln.WinnerName == nil || *köln.WinnerName != "Mia K" || *köln.WinnerGamertag != "Sternchen" || len(köln.Top8) != 2 ||
		*köln.EventURL != "https://play.example/events/4711" || *köln.PlayerCount != 24 || köln.Country != "DE" {
		t.Fatalf("Köln = %+v", köln)
	}
	if only := getJSON[setChampsEventsResp](t, a, "/api/set-champs/events?set=9"); len(only.Events) != 1 {
		t.Fatalf("set 9 = %+v", only)
	}

	ranking := getJSON[setChampsRankingResp](t, a, "/api/set-champs/ranking")
	if ranking.TotalEvents != 2 || ranking.UniquePlayers != 2 || ranking.TotalParticipations != 4 || len(ranking.Points) != 8 ||
		len(ranking.Players) != 2 || ranking.Players[0].Points != 17 || ranking.Players[0].Rank != 1 || ranking.Players[1].Rank != 1 {
		t.Fatalf("ranking = %+v", ranking)
	}
	wantStatus(t, post(t, a, "/api/admin/set-champs/points", `{"points":[12,7,5,5,3,3,3]}`, admin...), http.StatusBadRequest, "bad_request")
	wantStatus(t, post(t, a, "/api/admin/set-champs/points", `{"points":[12,7,5,5,3,3,3,-1]}`, admin...), http.StatusBadRequest, "bad_request")
	wantStatus(t, post(t, a, "/api/admin/set-champs/points", `{"points":[12,7,5,5,3,3,3,3]}`, admin...), http.StatusOK, "")
	ranking = getJSON[setChampsRankingResp](t, a, "/api/set-champs/ranking?set=10")
	if ranking.EventsInFilter != 1 || ranking.TotalEvents != 2 || ranking.Players[0].Name != "Ole B" || ranking.Players[0].Points != 12 ||
		ranking.Players[1].Points != 7 {
		t.Fatalf("set 10 ranking = %+v", ranking)
	}
	wantStatus(t, get(t, a, "/api/set-champs/ranking?set=x"), http.StatusBadRequest, "bad_request")

	json := `{"events":[{"id":4711,"setNumber":9,"name":"Set Champs Köln","storeName":"Spielwiese","city":"Köln","country":"DE",
		"eventDate":"2026-10-04","playerCount":25,"eventUrl":"https://play.example/events/4711",
		"top8":[{"place":1,"gamertag":"Sternchen","playerName":"Mia K","wins":6,"losses":1,"draws":0}]}]}`
	resp = decode[importResp](t, post(t, a, "/api/admin/set-champs/import", body(json, false), admin...).Body.Bytes())
	if len(resp.Errors) != 0 || len(resp.Items) != 1 || resp.Items[0].Action != "update" {
		t.Fatalf("JSON preview = %+v", resp)
	}
}

func TestSetChampsEventCRUD(t *testing.T) {
	a, _, admin := extrasAPI(t)
	ev := `{"setNumber":10,"name":"Set Champs Aachen","eventDate":"2026-12-06","country":"DE","storeName":"Drachenhort",
		"top8":[{"place":1,"playerName":"Ida F"},{"place":2,"playerName":"Ben"}]}`
	rec := post(t, a, "/api/admin/set-champs/events", ev, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	wantStatus(t, post(t, a, "/api/admin/set-champs/events", `{"setNumber":10,"name":"","eventDate":"2026-12-06"}`, admin...), http.StatusBadRequest, "bad_request")
	dup := `{"setNumber":10,"name":"X","eventDate":"2026-12-06","top8":[{"place":1,"playerName":"A"},{"place":1,"playerName":"B"}]}`
	rec = post(t, a, "/api/admin/set-champs/events", dup, admin...)
	wantStatus(t, rec, http.StatusBadRequest, "bad_request")
	if !strings.Contains(rec.Body.String(), `"field":"top8"`) {
		t.Fatal(rec.Body)
	}
	list := getJSON[setChampsEventsResp](t, a, "/api/set-champs/events")
	id := strconv.FormatInt(list.Events[0].ID, 10)
	wantStatus(t, post(t, a, "/api/admin/set-champs/events/"+id, strings.Replace(ev, "Aachen", "Aachen Nord", 1), admin...), http.StatusOK, "")
	if list = getJSON[setChampsEventsResp](t, a, "/api/set-champs/events"); list.Events[0].Name != "Set Champs Aachen Nord" {
		t.Fatalf("after update = %+v", list)
	}
	wantStatus(t, post(t, a, "/api/admin/set-champs/events/"+id+"/delete", `{}`, admin...), http.StatusOK, "")
	wantStatus(t, post(t, a, "/api/admin/set-champs/events/"+id+"/delete", `{}`, admin...), http.StatusNotFound, "not_found")
}

type sponsorsResp struct {
	Sponsors []struct {
		Slug    string  `json:"slug"`
		Name    string  `json:"name"`
		Tier    string  `json:"tier"`
		LogoURL *string `json:"logoUrl"`
	} `json:"sponsors"`
}

func TestSponsorsAPI(t *testing.T) {
	a, _, admin := extrasAPI(t)
	a.WithDataDir(t.TempDir())
	rec := post(t, a, "/api/admin/sponsors", `{"slug":"spielwiese","name":"Spielwiese","tier":"main","tagline":"Dein Laden",
		"description":"Seit **2019**.","url":"https://spielwiese.example","active":true}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	wantStatus(t, post(t, a, "/api/admin/sponsors", `{"slug":"x","name":"X","tier":"bronze","active":true}`, admin...), http.StatusBadRequest, "bad_request")
	wantStatus(t, post(t, a, "/api/admin/sponsors", `{"slug":"x","name":"X","tier":"gold","url":"javascript:alert(1)","active":true}`, admin...), http.StatusBadRequest, "bad_request")
	wantStatus(t, post(t, a, "/api/admin/sponsors", `{"slug":"kartenhaus","name":"Kartenhaus","tier":"gold","active":true}`, admin...), http.StatusOK, "")
	wantStatus(t, post(t, a, "/api/admin/sponsors", `{"slug":"verborgen","name":"Verborgen","tier":"gold","active":false}`, admin...), http.StatusOK, "")
	wantStatus(t, post(t, a, "/api/admin/sponsors", `{"slug":"kartenhaus","name":"Doppelt","tier":"gold","active":true}`, admin...), http.StatusConflict, "conflict")

	list := getJSON[sponsorsResp](t, a, "/api/public/sponsors")
	if len(list.Sponsors) != 2 || list.Sponsors[0].Slug != "spielwiese" || list.Sponsors[0].LogoURL != nil {
		t.Fatalf("sponsors = %+v", list)
	}
	admins := decode[struct {
		Sponsors []struct {
			ID   int64  `json:"id"`
			Slug string `json:"slug"`
		} `json:"sponsors"`
	}](t, get(t, a, "/api/admin/sponsors", admin...).Body.Bytes())
	ids := []string{}
	for i := len(admins.Sponsors) - 1; i >= 0; i-- {
		ids = append(ids, strconv.FormatInt(admins.Sponsors[i].ID, 10))
	}
	wantStatus(t, post(t, a, "/api/admin/sponsors/order", `{"ids":[`+strings.Join(ids, ",")+`]}`, admin...), http.StatusOK, "")
	if list = getJSON[sponsorsResp](t, a, "/api/public/sponsors"); list.Sponsors[0].Slug != "kartenhaus" {
		t.Fatalf("after ordering: %+v", list)
	}

	first := strconv.FormatInt(admins.Sponsors[0].ID, 10)
	wantStatus(t, postImage(t, a, "/api/admin/sponsors/"+first+"/logo", "image/png", pngBytes(t, 40, 20), admin...), http.StatusOK, "")
	list = getJSON[sponsorsResp](t, a, "/api/public/sponsors")
	var logo string
	for _, sp := range list.Sponsors {
		if sp.Slug == "spielwiese" && sp.LogoURL != nil {
			logo = *sp.LogoURL
		}
	}
	if !strings.HasPrefix(logo, "/media/sponsors/spielwiese?v=") {
		t.Fatalf("logo = %q", logo)
	}
	if rec := get(t, a, "/media/sponsors/spielwiese"); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("logo = %d %v", rec.Code, rec.Header())
	}
	if rec := get(t, a, "/media/sponsors/verborgen"); rec.Code != http.StatusNotFound {
		t.Fatalf("hidden sponsor's logo = %d", rec.Code)
	}

	detail := get(t, a, "/api/public/sponsors/spielwiese")
	wantStatus(t, detail, http.StatusOK, "")
	if !strings.Contains(detail.Body.String(), `"description":"Seit **2019**."`) {
		t.Fatal(detail.Body)
	}
	wantStatus(t, get(t, a, "/api/public/sponsors/verborgen"), http.StatusNotFound, "not_found")
}

func TestRecruitAPI(t *testing.T) {
	a, s, admin := extrasAPI(t)
	exec(t, s, `INSERT INTO judge_questions (prompt, options, correct, points, active, created_at)
		VALUES ('Wer entscheidet?', '["Ich","Der Judge"]', '[1]', 2, 1, '2026-11-01T00:00:00Z')`)
	wantStatus(t, post(t, a, "/api/admin/recruit/links", `{"kind":"judge","label":"Discord","days":30}`), http.StatusUnauthorized, "unauthorized")
	wantStatus(t, post(t, a, "/api/admin/recruit/links", `{"kind":"admin","label":"Discord","days":30}`, admin...), http.StatusBadRequest, "bad_request")
	rec := post(t, a, "/api/admin/recruit/links", `{"kind":"judge","label":"Discord","days":30,"maxUses":5}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	created := decode[struct {
		URL string `json:"url"`
	}](t, rec.Body.Bytes())
	token, ok := strings.CutPrefix(created.URL, "https://liga.example/r#")
	if !ok {
		t.Fatalf("url = %q", created.URL)
	}
	wantStatus(t, post(t, a, "/api/recruit", `{"token":"nope"}`), http.StatusNotFound, "not_found")
	rec = post(t, a, "/api/recruit", `{"token":"`+token+`"}`)
	wantStatus(t, rec, http.StatusOK, "")
	if !strings.Contains(rec.Body.String(), `"kind":"judge"`) {
		t.Fatal(rec.Body)
	}
	apply := `{"token":"` + token + `","name":"Jo","email":"jo@example.org","discordUsername":"jo.judge","message":"Ich judge gern."}`
	wantStatus(t, post(t, a, "/api/recruit/streamer", apply), http.StatusNotFound, "not_found")
	wantStatus(t, post(t, a, "/api/recruit/judge", strings.Replace(apply, "jo.judge", "", 1)), http.StatusBadRequest, "bad_request")
	rec = post(t, a, "/api/recruit/judge", apply)
	wantStatus(t, rec, http.StatusOK, "")
	applied := decode[struct {
		TestToken *string `json:"testToken"`
	}](t, rec.Body.Bytes())
	if applied.TestToken == nil {
		t.Fatalf("apply = %s", rec.Body)
	}
	wantStatus(t, post(t, a, "/api/judge-test", `{"token":"`+*applied.TestToken+`"}`), http.StatusOK, "")

	list := decode[struct {
		Links []struct {
			Uses int `json:"uses"`
		} `json:"links"`
		Applications []struct {
			ID      int64  `json:"id"`
			Email   string `json:"email"`
			Discord string `json:"discord"`
			Status  string `json:"status"`
			Test    *struct {
				MaxScore int `json:"maxScore"`
			} `json:"test"`
		} `json:"applications"`
	}](t, get(t, a, "/api/admin/recruit", admin...).Body.Bytes())
	if len(list.Links) != 1 || list.Links[0].Uses != 1 || len(list.Applications) != 1 || list.Applications[0].Discord != "jo.judge" ||
		list.Applications[0].Test == nil || list.Applications[0].Status != "open" {
		t.Fatalf("admin recruit = %+v", list)
	}
	appPath := "/api/admin/recruit/applications/" + strconv.FormatInt(list.Applications[0].ID, 10)
	rec = post(t, a, appPath+"/invite", `{}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	if !strings.Contains(rec.Body.String(), "/account-signup#") {
		t.Fatal(rec.Body)
	}
	if acc, err := s.AccountByEmail(context.Background(), "jo@example.org"); err != nil || !acc.HasRole("judge") {
		t.Fatalf("account = %+v, %v", acc, err)
	}
	wantStatus(t, post(t, a, appPath+"/invite", `{}`, admin...), http.StatusConflict, "conflict")
	wantStatus(t, post(t, a, appPath+"/delete", `{}`, admin...), http.StatusOK, "")
}

func TestSetChampsNeedsTheSwitch(t *testing.T) {
	a, s := seeded(t)
	_, session := loggedIn(t, s, "switch@example.org", "admin")
	admin := cookieOf(session)
	for _, path := range []string{"/api/set-champs/events", "/api/set-champs/ranking"} {
		if rec := get(t, a, path); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d with the area off", path, rec.Code)
		}
	}
	if rec := get(t, a, "/api/admin/set-champs", admin...); rec.Code != http.StatusNotFound {
		t.Errorf("GET /api/admin/set-champs = %d with the area off", rec.Code)
	}
	for _, path := range []string{"/api/admin/set-champs/events", "/api/admin/set-champs/events/1", "/api/admin/set-champs/events/1/delete",
		"/api/admin/set-champs/points", "/api/admin/set-champs/import"} {
		if rec := post(t, a, path, `{}`, admin...); rec.Code != http.StatusNotFound {
			t.Errorf("POST %s = %d with the area off", path, rec.Code)
		}
	}
	site := siteOf(t, a)
	if site.Areas["setChamps"] || site.Features["setChamps"] {
		t.Errorf("the site offers Set Champs with the area off: %v %v", site.Areas, site.Features)
	}

	a.WithSetChamps()
	if rec := get(t, a, "/api/admin/set-champs", admin...); rec.Code != http.StatusOK {
		t.Errorf("GET /api/admin/set-champs = %d with the area on", rec.Code)
	}
	if site = siteOf(t, a); !site.Areas["setChamps"] || !site.Features["setChamps"] {
		t.Errorf("the site hides Set Champs with the area on: %v %v", site.Areas, site.Features)
	}
}

func TestExtrasDemoSeed(t *testing.T) {
	a, _ := seeded(t)
	a.WithSetChamps()
	a.now = func() time.Time { return extrasNow }
	if events := getJSON[setChampsEventsResp](t, a, "/api/set-champs/events"); len(events.Events) < 3 {
		t.Fatalf("demo set champs = %+v", events)
	}
	if sponsors := getJSON[sponsorsResp](t, a, "/api/public/sponsors"); len(sponsors.Sponsors) < 2 {
		t.Fatalf("demo sponsors = %+v", sponsors)
	}
	wantStatus(t, post(t, a, "/api/recruit", `{"token":"inkwell-demo-recruit"}`), http.StatusOK, "")
}
