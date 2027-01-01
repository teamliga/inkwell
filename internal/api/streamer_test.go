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

type streamerProfileResp struct {
	ID         int64   `json:"id"`
	Slug       string  `json:"slug"`
	Name       string  `json:"name"`
	Bio        *string `json:"bio"`
	PhotoURL   *string `json:"photoUrl"`
	Twitch     *string `json:"twitch"`
	Discord    *string `json:"discord"`
	Public     bool    `json:"public"`
	Onboarding []struct {
		Step   string  `json:"step"`
		Done   bool    `json:"done"`
		Manual bool    `json:"manual"`
		DoneAt *string `json:"doneAt"`
	} `json:"onboarding"`
	Overlay struct {
		HasSecret bool `json:"hasSecret"`
	} `json:"overlay"`
	Paid bool `json:"paid"`
}

func (p streamerProfileResp) step(name string) (done, manual bool) {
	for _, s := range p.Onboarding {
		if s.Step == name {
			return s.Done, s.Manual
		}
	}
	return false, false
}

type streamStatsResp struct {
	StartedAt     string `json:"startedAt"`
	EndedAt       string `json:"endedAt"`
	PeakViewers   int    `json:"peakViewers"`
	UniqueViewers int    `json:"uniqueViewers"`
	Subs          int    `json:"subs"`
}

type streamMatchResp struct {
	ID          int64            `json:"id"`
	Format      string           `json:"format"`
	Matchday    *string          `json:"matchday"`
	Division    *int             `json:"division"`
	ScheduledAt *string          `json:"scheduledAt"`
	TeamA       teamRefJSON      `json:"teamA"`
	HasResult   bool             `json:"hasResult"`
	IsLive      bool             `json:"isLive"`
	Fits        bool             `json:"fits"`
	Channel     *string          `json:"channel"`
	CoStreamer  *string          `json:"coStreamer"`
	Active      bool             `json:"active"`
	CanRelease  bool             `json:"canRelease"`
	Stats       *streamStatsResp `json:"stats"`
	Twitch      *struct {
		Connected bool `json:"connected"`
	} `json:"twitch"`
}

type streamMatchesResp struct {
	Mine []streamMatchResp `json:"mine"`
	Open []streamMatchResp `json:"open"`
}

func (r streamMatchesResp) find(id int64) (mine, open *streamMatchResp) {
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

type compensationResp struct {
	Season *struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"season"`
	RateCents int     `json:"rateCents"`
	Streams   int     `json:"streams"`
	DueCents  int     `json:"dueCents"`
	PaidCents int     `json:"paidCents"`
	PaidAt    *string `json:"paidAt"`
}

// streamerAPI is the demo league on 10.11.2026, 12:00 UTC (judgeNow), with
// sessions for the demo streamer, admin and manager; now moves the clock.
func streamerAPI(t *testing.T) (a *API, s *store.Store, streamer, admin, manager []string, now *time.Time) {
	t.Helper()
	a, s = seeded(t)
	clock := judgeNow
	a.now = func() time.Time { return clock }
	session := func(email string) []string {
		acc, err := s.AccountByEmail(context.Background(), email)
		if err != nil {
			t.Fatal(err)
		}
		token, err := s.Login(context.Background(), acc.ID, clock)
		if err != nil {
			t.Fatal(err)
		}
		return cookieOf(token)
	}
	return a, s, session("streamer@example.org"), session("admin@example.org"), session("manager@example.org"), &clock
}

func streamMatches(t *testing.T, a *API, who []string) streamMatchesResp {
	t.Helper()
	rec := get(t, a, "/api/streamer/matches", who...)
	wantStatus(t, rec, http.StatusOK, "")
	return decode[streamMatchesResp](t, rec.Body.Bytes())
}

func TestStreamerMe(t *testing.T) {
	a, s, streamer, admin, manager, _ := streamerAPI(t)
	wantStatus(t, get(t, a, "/api/streamer/me"), http.StatusUnauthorized, "unauthorized")
	wantStatus(t, get(t, a, "/api/streamer/me", manager...), http.StatusForbidden, "forbidden")

	rec := get(t, a, "/api/streamer/me", streamer...)
	wantStatus(t, rec, http.StatusOK, "")
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("dashboard answer is cacheable")
	}
	p := decode[streamerProfileResp](t, rec.Body.Bytes())
	if p.Slug != "demo-streamer" || p.Name != "Demo-Streamer" || !p.Public || !p.Overlay.HasSecret || len(p.Onboarding) != 7 {
		t.Fatalf("demo profile = %+v", p)
	}
	if done, manual := p.step("profile"); !done || manual {
		t.Fatalf("profile step = %v %v", done, manual)
	}
	if done, manual := p.step("rules"); !done || !manual {
		t.Fatalf("rules step = %v %v", done, manual)
	}
	if done, _ := p.step("discord"); done {
		t.Fatal("discord done without a discord name")
	}

	rec = get(t, a, "/api/streamer/me", admin...)
	wantStatus(t, rec, http.StatusNotFound, "not_found")
	if !strings.Contains(rec.Body.String(), "Wähle einen Streamer.") {
		t.Fatal(rec.Body)
	}
	if p := decode[streamerProfileResp](t, get(t, a, "/api/streamer/me?streamer=funkenfee", admin...).Body.Bytes()); p.Name != "Funkenfee" {
		t.Fatalf("admin's pick = %+v", p)
	}
	wantStatus(t, get(t, a, "/api/streamer/me?streamer=nobody", admin...), http.StatusNotFound, "not_found")
	if p := decode[streamerProfileResp](t, get(t, a, "/api/streamer/me?streamer=funkenfee", streamer...).Body.Bytes()); p.Slug != "demo-streamer" {
		t.Fatalf("a streamer picked another profile: %+v", p)
	}

	_, fresh := loggedIn(t, s, "neu.streamt@example.org", "streamer")
	p = decode[streamerProfileResp](t, get(t, a, "/api/streamer/me", cookieOf(fresh)...).Body.Bytes())
	if p.ID == 0 || p.Name != "Name neu.streamt@example.org" || p.Slug != "name-neu-streamt-example-org" || p.Overlay.HasSecret || p.Public {
		t.Fatalf("created profile = %+v", p)
	}
	if again := decode[streamerProfileResp](t, get(t, a, "/api/streamer/me", cookieOf(fresh)...).Body.Bytes()); again.ID != p.ID {
		t.Fatalf("second request made another profile: %+v", again)
	}
}

func TestStreamerProfile(t *testing.T) {
	a, s, streamer, _, _, _ := streamerAPI(t)
	for _, tc := range []struct{ body, field string }{
		{`{"name":""}`, "name"},
		{`{"name":"` + strings.Repeat("x", 101) + `"}`, "name"},
		{`{"name":"Demo","bio":"` + strings.Repeat("x", 1001) + `"}`, "bio"},
		{`{"name":"Demo","twitch":"http://twitch.tv/x"}`, "twitch"},
		{`{"name":"Demo","youtube":"youtube.com/x"}`, "youtube"},
		{`{"name":"Demo","discord":"` + strings.Repeat("x", 101) + `"}`, "discord"},
	} {
		rec := post(t, a, "/api/streamer/profile", tc.body, streamer...)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"field":"`+tc.field+`"`) {
			t.Errorf("%s = %d %s", tc.body, rec.Code, rec.Body)
		}
	}
	rec := post(t, a, "/api/streamer/profile", `{"name":"Demo-Streamerin","bio":"Neu","twitch":"https://www.twitch.tv/demo","discord":"demo#1234","public":false}`, streamer...)
	wantStatus(t, rec, http.StatusOK, "")
	p := decode[streamerProfileResp](t, rec.Body.Bytes())
	if p.Name != "Demo-Streamerin" || p.Slug != "demo-streamer" || p.Public || p.Discord == nil || *p.Discord != "demo#1234" {
		t.Fatalf("updated = %+v", p)
	}
	if done, _ := p.step("discord"); !done {
		t.Fatal("discord step not done")
	}
	e := hasAudit(t, s, "streamer.update")
	if e == nil || e.Detail == nil || strings.Contains(*e.Detail, "demo#1234") || !strings.Contains(*e.Detail, "Demo-Streamerin") {
		t.Fatalf("audit = %+v", e)
	}
}

func TestStreamerOnboarding(t *testing.T) {
	a, _, streamer, admin, _, _ := streamerAPI(t)
	rec := post(t, a, "/api/streamer/onboarding/obs", `{"done":true}`, streamer...)
	wantStatus(t, rec, http.StatusOK, "")
	if done, _ := decode[streamerProfileResp](t, rec.Body.Bytes()).step("obs"); !done {
		t.Fatal("obs not ticked")
	}
	wantStatus(t, post(t, a, "/api/streamer/onboarding/call", `{"done":true}`, streamer...), http.StatusForbidden, "forbidden")
	wantStatus(t, post(t, a, "/api/streamer/onboarding/photo", `{"done":true}`, streamer...), http.StatusBadRequest, "bad_request")
	wantStatus(t, post(t, a, "/api/streamer/onboarding/nope", `{"done":true}`, streamer...), http.StatusNotFound, "not_found")
	rec = post(t, a, "/api/streamer/onboarding/call?streamer=demo-streamer", `{"done":true}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	if done, _ := decode[streamerProfileResp](t, rec.Body.Bytes()).step("call"); !done {
		t.Fatal("call not ticked by the admin")
	}
}

func TestStreamerPhoto(t *testing.T) {
	a, _, streamer, _, _, _ := streamerAPI(t)
	a.WithDataDir(t.TempDir())
	rec := postImage(t, a, "/api/streamer/photo", "image/png", pngBytes(t, 8, 8), streamer...)
	wantStatus(t, rec, http.StatusOK, "")
	p := decode[streamerProfileResp](t, rec.Body.Bytes())
	if p.PhotoURL == nil || !strings.HasPrefix(*p.PhotoURL, "/media/streamers/demo-streamer") {
		t.Fatalf("after upload = %+v", p)
	}
	if done, _ := p.step("photo"); !done {
		t.Fatal("photo step not done")
	}
	img := get(t, a, "/media/streamers/demo-streamer")
	if img.Code != http.StatusOK || img.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("photo = %d %v", img.Code, img.Header())
	}
	rec = post(t, a, "/api/streamer/photo/delete", `{}`, streamer...)
	wantStatus(t, rec, http.StatusOK, "")
	if p := decode[streamerProfileResp](t, rec.Body.Bytes()); p.PhotoURL != nil {
		t.Fatalf("after delete = %+v", p)
	}
	if get(t, a, "/media/streamers/demo-streamer").Code != http.StatusNotFound {
		t.Fatal("deleted photo still served")
	}
}

func TestStreamerClaim(t *testing.T) {
	a, s, streamer, _, manager, _ := streamerAPI(t)
	wantStatus(t, get(t, a, "/api/streamer/matches"), http.StatusUnauthorized, "unauthorized")
	wantStatus(t, post(t, a, "/api/streamer/matches/128/claim", `{"channel":"ltd1"}`, manager...), http.StatusForbidden, "forbidden")

	list := streamMatches(t, a, streamer)
	mine, _ := list.find(127)
	if mine == nil || mine.Channel == nil || *mine.Channel != "ltd1" || mine.CoStreamer == nil || !mine.Fits || !mine.Active ||
		!mine.CanRelease || mine.Twitch == nil || mine.Twitch.Connected || mine.Matchday == nil || *mine.Matchday != "Spieltag 6" {
		t.Fatalf("demo claim 127 = %+v", mine)
	}
	if past, _ := list.find(122); past == nil || past.Stats == nil || past.Stats.PeakViewers != 87 || past.CanRelease || past.Active {
		t.Fatalf("demo stream 122 = %+v", past)
	}
	if _, open := list.find(128); open == nil || open.Channel != nil || open.Fits {
		t.Fatalf("open 128 = %+v", open)
	}
	if _, open := list.find(123); open != nil {
		t.Fatal("a streamed match is open")
	}

	wantStatus(t, post(t, a, "/api/streamer/matches/128/claim", `{}`, streamer...), http.StatusBadRequest, "bad_request")
	wantStatus(t, post(t, a, "/api/streamer/matches/128/claim", `{"channel":"ltd3"}`, streamer...), http.StatusBadRequest, "bad_request")
	rec := post(t, a, "/api/streamer/matches/172/claim", `{"channel":"ltd1"}`, streamer...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), `"field":"channel"`) {
		t.Fatal(rec.Body)
	}
	wantStatus(t, post(t, a, "/api/streamer/matches/172/claim", `{"channel":"ltd2"}`, streamer...), http.StatusOK, "")

	rec = post(t, a, "/api/streamer/matches/128/claim", `{"channel":"own"}`, streamer...)
	wantStatus(t, rec, http.StatusOK, "")
	if mine, open := decode[streamMatchesResp](t, rec.Body.Bytes()).find(128); mine == nil || open != nil || *mine.Channel != "own" {
		t.Fatalf("after claiming: %+v %+v", mine, open)
	}
	if e := hasAudit(t, s, "stream.claim"); e == nil || e.Target == nil || !strings.Contains(*e.Target, "Mondlicht Mainz") {
		t.Fatalf("claim audit = %+v", e)
	}

	_, other := loggedInAt(t, s, a.now(), "streamer2@example.org", "streamer")
	rec = post(t, a, "/api/streamer/matches/128/claim", `{"channel":"ltd2"}`, cookieOf(other)...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), "schon einen Streamer") {
		t.Fatal(rec.Body)
	}
	wantStatus(t, post(t, a, "/api/streamer/matches/121/claim", `{"channel":"own"}`, streamer...), http.StatusConflict, "conflict")
	wantStatus(t, post(t, a, "/api/streamer/matches/99999/claim", `{"channel":"own"}`, streamer...), http.StatusNotFound, "not_found")

	rec = post(t, a, "/api/streamer/matches/128/update", `{"channel":"ltd1","coStreamer":"  Co  "}`, streamer...)
	wantStatus(t, rec, http.StatusOK, "")
	if mine, _ := decode[streamMatchesResp](t, rec.Body.Bytes()).find(128); mine == nil || *mine.Channel != "ltd1" || mine.CoStreamer == nil || *mine.CoStreamer != "Co" {
		t.Fatalf("after update: %+v", mine)
	}
	wantStatus(t, post(t, a, "/api/streamer/matches/128/update", `{"channel":"ltd1"}`, cookieOf(other)...), http.StatusNotFound, "not_found")
}

func TestStreamerRelease(t *testing.T) {
	a, s, streamer, _, _, now := streamerAPI(t)
	wantStatus(t, post(t, a, "/api/streamer/matches/128/claim", `{"channel":"own"}`, streamer...), http.StatusOK, "")
	rec := post(t, a, "/api/streamer/matches/128/release", `{}`, streamer...)
	wantStatus(t, rec, http.StatusOK, "")
	if mine, open := decode[streamMatchesResp](t, rec.Body.Bytes()).find(128); mine != nil || open == nil {
		t.Fatalf("after release: %+v %+v", mine, open)
	}
	if hasAudit(t, s, "stream.release") == nil {
		t.Fatal("no release audit")
	}
	wantStatus(t, post(t, a, "/api/streamer/matches/128/release", `{}`, streamer...), http.StatusNotFound, "not_found")

	*now = time.Date(2026, 11, 17, 18, 0, 0, 0, time.UTC)
	rec = post(t, a, "/api/streamer/matches/127/release", `{}`, streamer...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if mine, _ := streamMatches(t, a, streamer).find(127); mine == nil || mine.CanRelease {
		t.Fatalf("127 within the hour = %+v", mine)
	}
}

const demoStats = `{"startedAt":"2026-11-17T19:20","endedAt":"2026-11-17T22:45","peakViewers":120,"uniqueViewers":500,"uniqueChatters":80,"liveViews":700,"followers":12,"subs":4}`

func TestStreamerStatsAndCompensation(t *testing.T) {
	a, s, streamer, admin, _, now := streamerAPI(t)
	c := decode[compensationResp](t, get(t, a, "/api/streamer/compensation", streamer...).Body.Bytes())
	if c.Season == nil || c.Season.Name != "Saison 2" || c.RateCents != 1500 || c.Streams != 1 || c.DueCents != 1500 || c.PaidCents != 0 || c.PaidAt != nil {
		t.Fatalf("compensation = %+v", c)
	}

	rec := post(t, a, "/api/streamer/matches/127/stats", demoStats, streamer...)
	wantStatus(t, rec, http.StatusConflict, "conflict")

	*now = time.Date(2026, 11, 17, 23, 0, 0, 0, time.UTC)
	for _, body := range []string{
		`{"startedAt":"2026-11-17T19:20","endedAt":"2026-11-17T22:45","peakViewers":120}`,
		`{"startedAt":"2026-11-17T19:20","endedAt":"2026-11-17T19:00","peakViewers":1,"uniqueViewers":1,"uniqueChatters":1,"liveViews":1,"followers":1,"subs":1}`,
		`{"startedAt":"2026-11-17T19:20","endedAt":"2026-11-17T22:45","peakViewers":-1,"uniqueViewers":1,"uniqueChatters":1,"liveViews":1,"followers":1,"subs":1}`,
	} {
		wantStatus(t, post(t, a, "/api/streamer/matches/127/stats", body, streamer...), http.StatusBadRequest, "bad_request")
	}
	rec = post(t, a, "/api/streamer/matches/127/stats", demoStats, streamer...)
	wantStatus(t, rec, http.StatusOK, "")
	mine, _ := decode[streamMatchesResp](t, rec.Body.Bytes()).find(127)
	if mine == nil || mine.Stats == nil || mine.Stats.StartedAt != "2026-11-17T18:20:00Z" || mine.Stats.Subs != 4 {
		t.Fatalf("after stats: %+v", mine)
	}
	if hasAudit(t, s, "stream.stats") == nil {
		t.Fatal("no stats audit")
	}
	c = decode[compensationResp](t, get(t, a, "/api/streamer/compensation", streamer...).Body.Bytes())
	if c.Streams != 2 || c.DueCents != 3000 {
		t.Fatalf("compensation after stats = %+v", c)
	}

	wantStatus(t, post(t, a, "/api/admin/streamers/1/payout", `{"paidCents":1500,"note":"Oktober"}`, admin...), http.StatusOK, "")
	c = decode[compensationResp](t, get(t, a, "/api/streamer/compensation", streamer...).Body.Bytes())
	if c.PaidCents != 1500 || c.PaidAt == nil {
		t.Fatalf("compensation after payout = %+v", c)
	}
	if e := hasAudit(t, s, "streamer.payout"); e == nil {
		t.Fatal("no payout audit")
	}
	wantStatus(t, post(t, a, "/api/admin/streamers/1/payout/delete", `{}`, admin...), http.StatusOK, "")
	if c := decode[compensationResp](t, get(t, a, "/api/streamer/compensation", streamer...).Body.Bytes()); c.PaidAt != nil {
		t.Fatalf("compensation after deleting the payout = %+v", c)
	}
}

func TestStreamerSlots(t *testing.T) {
	a, _, streamer, _, _, _ := streamerAPI(t)
	slots := decode[[]map[string]any](t, get(t, a, "/api/streamer/slots", streamer...).Body.Bytes())
	if len(slots) != 2 {
		t.Fatalf("demo slots = %v", slots)
	}
	rec := post(t, a, "/api/streamer/slots", `{"startsAt":"2026-11-18T18:00","endsAt":"2026-11-18T23:00"}`, streamer...)
	wantStatus(t, rec, http.StatusOK, "")
	slots = decode[[]map[string]any](t, rec.Body.Bytes())
	if len(slots) != 3 {
		t.Fatalf("after adding = %v", slots)
	}
	if _, open := streamMatches(t, a, streamer).find(128); open == nil || !open.Fits {
		t.Fatalf("128 inside the new window = %+v", open)
	}
	wantStatus(t, post(t, a, "/api/streamer/slots", `{"startsAt":"2026-11-01T18:00","endsAt":"2026-11-01T23:00"}`, streamer...), http.StatusBadRequest, "bad_request")
	id := int64(slots[2]["id"].(float64))
	wantStatus(t, post(t, a, "/api/streamer/slots/"+strconv.FormatInt(id, 10)+"/delete", `{}`, streamer...), http.StatusOK, "")
	wantStatus(t, post(t, a, "/api/streamer/slots/"+strconv.FormatInt(id, 10)+"/delete", `{}`, streamer...), http.StatusNotFound, "not_found")
}

type overlayResp struct {
	Streamer struct {
		Name string `json:"name"`
	} `json:"streamer"`
	Match *struct {
		ID    int64 `json:"id"`
		TeamA struct {
			Slug    string  `json:"slug"`
			Name    string  `json:"name"`
			LogoURL *string `json:"logoUrl"`
		} `json:"teamA"`
	} `json:"match"`
	Lore []struct {
		Table int `json:"table"`
		A     int `json:"a"`
		B     int `json:"b"`
	} `json:"lore"`
}

func TestStreamerOverlay(t *testing.T) {
	a, s, streamer, _, _, _ := streamerAPI(t)
	rec := post(t, a, "/api/overlay", `{"secret":"inkwell-demo-overlay"}`)
	wantStatus(t, rec, http.StatusOK, "")
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("overlay answer is cacheable")
	}
	o := decode[overlayResp](t, rec.Body.Bytes())
	if o.Streamer.Name != "Demo-Streamer" || o.Match == nil || o.Match.ID != 127 || o.Match.TeamA.Slug != "kartenkobolde" || len(o.Lore) != 3 {
		t.Fatalf("overlay = %+v", o)
	}
	wantStatus(t, post(t, a, "/api/overlay", `{"secret":"wrong"}`), http.StatusNotFound, "not_found")

	wantStatus(t, post(t, a, "/api/streamer/matches/128/claim", `{"channel":"own"}`, streamer...), http.StatusOK, "")
	rec = post(t, a, "/api/streamer/matches/128/activate", `{"active":true}`, streamer...)
	wantStatus(t, rec, http.StatusOK, "")
	l := decode[streamMatchesResp](t, rec.Body.Bytes())
	if m128, _ := l.find(128); m128 == nil || !m128.Active {
		t.Fatalf("128 not active: %+v", m128)
	}
	if m127, _ := l.find(127); m127 == nil || m127.Active {
		t.Fatalf("127 still active: %+v", m127)
	}
	if o := decode[overlayResp](t, post(t, a, "/api/overlay", `{"secret":"inkwell-demo-overlay"}`).Body.Bytes()); o.Match == nil || o.Match.ID != 128 {
		t.Fatalf("explicitly active = %+v", o.Match)
	}
	wantStatus(t, post(t, a, "/api/streamer/matches/126/activate", `{"active":true}`, streamer...), http.StatusNotFound, "not_found")

	rec = post(t, a, "/api/streamer/matches/128/lore", `{"table":2,"a":7,"b":19}`, streamer...)
	wantStatus(t, rec, http.StatusOK, "")
	if !strings.Contains(rec.Body.String(), `{"table":2,"a":7,"b":19}`) {
		t.Fatal(rec.Body)
	}
	wantStatus(t, post(t, a, "/api/streamer/matches/128/lore", `{"table":2,"a":21,"b":0}`, streamer...), http.StatusBadRequest, "bad_request")
	_, other := loggedInAt(t, s, a.now(), "streamer2@example.org", "streamer")
	wantStatus(t, post(t, a, "/api/streamer/matches/128/lore", `{"table":1,"a":1,"b":1}`, cookieOf(other)...), http.StatusNotFound, "not_found")
	if o := decode[overlayResp](t, post(t, a, "/api/overlay", `{"secret":"inkwell-demo-overlay"}`).Body.Bytes()); o.Lore[1].A != 7 || o.Lore[1].B != 19 {
		t.Fatalf("overlay lore = %+v", o.Lore)
	}
	if !strings.Contains(get(t, a, "/api/streamer/matches/128/lore", streamer...).Body.String(), `{"table":2,"a":7,"b":19}`) {
		t.Fatal("lore not read back")
	}

	rec = post(t, a, "/api/streamer/overlay/secret", `{}`, streamer...)
	wantStatus(t, rec, http.StatusOK, "")
	sec := decode[struct {
		Secret string            `json:"secret"`
		URLs   map[string]string `json:"urls"`
	}](t, rec.Body.Bytes())
	if len(sec.Secret) < 40 || sec.URLs["scoreboard"] != "https://liga.example/overlay/scoreboard#"+sec.Secret ||
		sec.URLs["decks"] != "https://liga.example/overlay/decks#"+sec.Secret || sec.URLs["lore"] != "https://liga.example/overlay/lore#"+sec.Secret {
		t.Fatalf("secret = %+v", sec)
	}
	wantStatus(t, post(t, a, "/api/overlay", `{"secret":"inkwell-demo-overlay"}`), http.StatusNotFound, "not_found")
	wantStatus(t, post(t, a, "/api/overlay", `{"secret":"`+sec.Secret+`"}`), http.StatusOK, "")

	wantStatus(t, post(t, a, "/api/streamer/matches/128/activate", `{"active":false}`, streamer...), http.StatusOK, "")
	if o := decode[overlayResp](t, post(t, a, "/api/overlay", `{"secret":"`+sec.Secret+`"}`).Body.Bytes()); o.Match == nil || o.Match.ID != 127 {
		t.Fatalf("after deactivating = %+v", o.Match)
	}
}

func TestOverlayRunningMatch(t *testing.T) {
	a, s, _, _, _, _ := streamerAPI(t)
	exec(t, s, `UPDATE streamers SET overlay_hash = NULL WHERE id = 1;
		UPDATE streamers SET overlay_hash = X'8ec095da85abb26a83b5cdf73c8a24b98d7d363b320f67ef5bc7324f31b0c6f2' WHERE id = 2`)
	o := decode[overlayResp](t, post(t, a, "/api/overlay", `{"secret":"inkwell-demo-overlay"}`).Body.Bytes())
	if o.Streamer.Name != "Funkenfee" || o.Match == nil || o.Match.ID != 123 {
		t.Fatalf("running match = %+v", o)
	}
}

func TestStreamerChannelFixedFromTheDeckCheck(t *testing.T) {
	a, _, streamer, admin, _, now := streamerAPI(t)
	*now = time.Date(2026, 11, 17, 17, 29, 0, 0, time.UTC)
	wantStatus(t, post(t, a, "/api/streamer/matches/127/update", `{"channel":"ltd2","coStreamer":"Demo-Co"}`, streamer...), http.StatusOK, "")
	*now = time.Date(2026, 11, 17, 17, 30, 0, 0, time.UTC)
	rec := post(t, a, "/api/streamer/matches/127/update", `{"channel":"ltd1","coStreamer":"Demo-Co"}`, streamer...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	if !strings.Contains(rec.Body.String(), `"field":"channel"`) {
		t.Fatal(rec.Body)
	}
	rec = post(t, a, "/api/streamer/matches/127/update", `{"channel":"ltd2","coStreamer":"Neu"}`, streamer...)
	wantStatus(t, rec, http.StatusOK, "")
	if m, _ := decode[streamMatchesResp](t, rec.Body.Bytes()).find(127); m == nil || *m.CoStreamer != "Neu" || *m.Channel != "ltd2" {
		t.Fatalf("co-streamer change = %+v", m)
	}
	rec = post(t, a, "/api/streamer/matches/127/update?streamer=demo-streamer", `{"channel":"ltd1","coStreamer":"Neu"}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	if m, _ := decode[streamMatchesResp](t, rec.Body.Bytes()).find(127); m == nil || *m.Channel != "ltd1" {
		t.Fatalf("admin's channel change = %+v", m)
	}
}

// During a dach2027 season streams run on the own channel, without stats or
// pay, while the season before can still be settled.
func TestStreamerDACHSeason(t *testing.T) {
	a, s, streamer, admin, _, now := streamerAPI(t)
	exec(t, s, `UPDATE seasons SET is_current = 0;
		INSERT INTO seasons (id, name, starts_on, is_current, competition_format) VALUES (40, 'Saison 4', '2027-02-15', 1, 'dach2027');
		INSERT INTO season_teams (season_id, team_id, division) SELECT 40, team_id, division FROM season_teams WHERE season_id = (SELECT season_id FROM matches WHERE id = 128);
		INSERT INTO matches (id, season_id, stage, team_a, team_b, scheduled_at) SELECT 900, 40, 'final', team_a, team_b, '2026-11-20T18:00:00Z' FROM matches WHERE id = 128`)

	if _, open := streamMatches(t, a, streamer).find(900); open == nil || open.Format != "dach2027" {
		t.Fatalf("open 900 = %+v", open)
	}
	refused := func(path, body string, who []string) {
		t.Helper()
		rec := post(t, a, path, body, who...)
		wantStatus(t, rec, http.StatusBadRequest, "bad_request")
		if !strings.Contains(rec.Body.String(), `"field":"channel"`) {
			t.Fatal(rec.Body)
		}
	}
	refused("/api/streamer/matches/900/claim", `{"channel":"ltd1"}`, streamer)
	refused("/api/admin/streams/900", `{"streamerId":1,"channel":"ltd2"}`, admin)
	rec := post(t, a, "/api/admin/streams/900", `{"streamerId":1}`, admin...)
	wantStatus(t, rec, http.StatusOK, "")
	if got := decode[adminStreamsResp](t, rec.Body.Bytes()); len(got.Streams) != 1 || got.Streams[0].Channel == nil || *got.Streams[0].Channel != "own" {
		t.Fatalf("assigned without a channel = %+v", got.Streams)
	}
	refused("/api/streamer/matches/900/update", `{"channel":"ltd1"}`, streamer)

	*now = time.Date(2026, 11, 20, 23, 0, 0, 0, time.UTC)
	wantStatus(t, post(t, a, "/api/streamer/matches/900/stats", demoStats, streamer...), http.StatusConflict, "conflict")

	pay := func() (profile streamerProfileResp, list adminStreamersResp, c compensationResp) {
		t.Helper()
		return decode[streamerProfileResp](t, get(t, a, "/api/streamer/me", streamer...).Body.Bytes()),
			decode[adminStreamersResp](t, get(t, a, "/api/admin/streamers", admin...).Body.Bytes()),
			decode[compensationResp](t, get(t, a, "/api/streamer/compensation", streamer...).Body.Bytes())
	}
	me, list, c := pay()
	if d := list.find("demo-streamer"); !me.Paid || !list.Paid || list.Season.Name != "Saison 2" || d.Streams != 1 || d.DueCents != 1500 ||
		c.Season.Name != "Saison 2" || c.DueCents != 1500 {
		t.Fatalf("before settling: %+v, %+v, %+v", me, list, c)
	}
	if f := list.find("funkenfee"); f.StatsMissing != 1 {
		t.Fatalf("a stream without numbers in the season being settled: %+v", f)
	}
	if other := decode[streamerProfileResp](t, get(t, a, "/api/streamer/me?streamer=funkenfee", admin...).Body.Bytes()); other.Paid {
		t.Fatalf("a streamer who earned nothing sees the pay page: %+v", other)
	}
	wantStatus(t, post(t, a, "/api/admin/streamers/rate", `{"rateCents":2000}`, admin...), http.StatusOK, "")
	wantStatus(t, post(t, a, "/api/admin/streamers/1/payout", `{"paidCents":1500}`, admin...), http.StatusOK, "")
	if _, _, c := pay(); c.RateCents != 2000 || c.PaidCents != 1500 || c.Season.Name != "Saison 2" {
		t.Fatalf("after settling = %+v", c)
	}

	exec(t, s, "DELETE FROM streamer_payouts; UPDATE streams SET stats_at = NULL")
	if me, list, c := pay(); me.Paid || list.Paid || list.Season != nil || c.Season != nil {
		t.Fatalf("with nothing earned: %+v, %+v, %+v", me, list, c)
	}
}
