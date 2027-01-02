package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestPublicStreams(t *testing.T) {
	a, s, _, _, _, _ := streamerAPI(t)
	rec := get(t, a, "/api/public/streams")
	wantStatus(t, rec, http.StatusOK, "")
	if rec.Header().Get("ETag") == "" {
		t.Fatal("no ETag")
	}
	var raw struct {
		Streams []map[string]any `json:"streams"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw.Streams) != 3 {
		t.Fatalf("streams = %v", raw.Streams)
	}
	var keys []string
	for k := range raw.Streams[0] {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	want := []string{"channelType", "coStreamer", "dach2027", "division", "hasResult", "id", "isLive", "mainStreamer", "matchId", "pairing",
		"scheduledAt", "spieltag", "streamDate", "streamUrl", "streamer", "teamA", "teamAName", "teamB", "teamBName", "vodUrl"}
	if !slices.Equal(keys, want) {
		t.Fatalf("keys = %v\nwant %v", keys, want)
	}
	first := raw.Streams[0]
	if first["matchId"] != float64(127) || first["id"] != float64(127) || first["streamDate"] != "2026-11-17" || first["division"] != "1" ||
		first["spieltag"] != "6" || first["pairing"] != "Kartenkobolde - Die Wandelnden Laternen" || first["mainStreamer"] != "Demo-Streamer" ||
		first["coStreamer"] != "Demo-Co" || first["channelType"] != "ltd1" || first["isLive"] != false {
		t.Fatalf("first = %v", first)
	}
	if st := first["streamer"].(map[string]any); st["slug"] != "demo-streamer" {
		t.Fatalf("streamer = %v", st)
	}
	last := raw.Streams[2]
	if last["matchId"] != float64(122) || last["vodUrl"] != "https://vod.example/inkwell/s2-spieltag5-tintenfische-glimmer" || last["hasResult"] != true {
		t.Fatalf("last = %v", last)
	}
	if live := raw.Streams[1]; live["matchId"] != float64(123) || live["isLive"] != true || live["streamUrl"] != "https://twitch.example/inkwell" {
		t.Fatalf("live = %v", live)
	}
	if strings.Contains(rec.Body.String(), "discord") || strings.Contains(rec.Body.String(), "peak") {
		t.Fatal(rec.Body)
	}
	old := decode[struct {
		Streams []any `json:"streams"`
	}](t, get(t, a, "/api/public/streams?season=1").Body.Bytes())
	if len(old.Streams) != 0 {
		t.Fatalf("Saison 1 = %v", old.Streams)
	}

	exec(t, s, "UPDATE streamers SET public = 0 WHERE id = 2; UPDATE streams SET co_streamer = 'Kim' WHERE match_id = 123")
	rec = get(t, a, "/api/public/streams")
	var hidden struct {
		Streams []struct {
			MatchID      int64        `json:"matchId"`
			MainStreamer *string      `json:"mainStreamer"`
			CoStreamer   *string      `json:"coStreamer"`
			Streamer     *teamRefJSON `json:"streamer"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &hidden); err != nil {
		t.Fatal(err)
	}
	if h := hidden.Streams[1]; h.MatchID != 123 || h.Streamer != nil || h.MainStreamer != nil || h.CoStreamer != nil {
		t.Fatalf("stream of a hidden profile = %+v", h)
	}
	if strings.Contains(rec.Body.String(), "Funkenfee") {
		t.Fatalf("a hidden streamer is named: %s", rec.Body)
	}
}

type publicStreamerResp struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	Slug       string  `json:"slug"`
	PhotoURL   *string `json:"photoUrl"`
	Bio        *string `json:"bio"`
	Twitch     *string `json:"twitch"`
	YouTube    *string `json:"youtube"`
	Streams    int     `json:"streams"`
	LtdStreams int     `json:"ltdStreams"`
	Stats      *struct {
		Streams    int `json:"streams"`
		LtdStreams int `json:"ltdStreams"`
		Matches    []struct {
			MatchID   int64   `json:"matchId"`
			Date      *string `json:"date"`
			TeamA     string  `json:"teamA"`
			TeamB     string  `json:"teamB"`
			Division  *string `json:"division"`
			Spieltag  *string `json:"spieltag"`
			Channel   *string `json:"channel"`
			VodURL    *string `json:"vodUrl"`
			TeamASlug string  `json:"teamASlug"`
			TeamBSlug string  `json:"teamBSlug"`
		} `json:"matches"`
	} `json:"stats"`
}

func TestPublicStreamers(t *testing.T) {
	a, s, streamer, _, _, _ := streamerAPI(t)
	wantStatus(t, post(t, a, "/api/streamer/profile", `{"name":"Demo-Streamer","bio":"Hi","twitch":"https://www.twitch.tv/demo","discord":"geheim#1","public":true}`, streamer...), http.StatusOK, "")
	rec := get(t, a, "/api/public/streamers")
	wantStatus(t, rec, http.StatusOK, "")
	if rec.Header().Get("ETag") == "" || strings.Contains(rec.Body.String(), "geheim") || strings.Contains(rec.Body.String(), "discord") {
		t.Fatalf("%v %s", rec.Header(), rec.Body)
	}
	list := decode[struct {
		Streamers []publicStreamerResp `json:"streamers"`
	}](t, rec.Body.Bytes())
	if len(list.Streamers) != 2 || list.Streamers[0].Slug != "demo-streamer" || list.Streamers[1].Slug != "funkenfee" {
		t.Fatalf("streamers = %+v", list.Streamers)
	}
	if d := list.Streamers[0]; d.Streams != 2 || d.LtdStreams != 2 || d.PhotoURL != nil || d.Twitch == nil {
		t.Fatalf("demo streamer = %+v", d)
	}
	// Funkenfee hasn't agreed to show her bio and links.
	if f := list.Streamers[1]; f.Streams != 1 || f.YouTube != nil || f.Bio != nil {
		t.Fatalf("funkenfee = %+v", f)
	}

	rec = get(t, a, "/api/public/streamers/demo-streamer")
	wantStatus(t, rec, http.StatusOK, "")
	if strings.Contains(rec.Body.String(), "geheim") {
		t.Fatal(rec.Body)
	}
	p := decode[publicStreamerResp](t, rec.Body.Bytes())
	if p.Name != "Demo-Streamer" || p.Stats == nil || p.Stats.Streams != 2 || p.Stats.LtdStreams != 2 || len(p.Stats.Matches) != 2 {
		t.Fatalf("profile = %+v", p)
	}
	m := p.Stats.Matches[1]
	if m.MatchID != 122 || m.Date == nil || *m.Date != "2026-11-03" || m.TeamA != "Tintenfische Köln" || m.TeamASlug == "" ||
		m.Channel == nil || *m.Channel != "ltd1" || m.VodURL == nil || m.Spieltag == nil || *m.Spieltag != "5" {
		t.Fatalf("past match = %+v", m)
	}

	exec(t, s, "UPDATE streamers SET public = 0 WHERE id = 2")
	wantStatus(t, get(t, a, "/api/public/streamers/funkenfee"), http.StatusNotFound, "not_found")
	wantStatus(t, get(t, a, "/api/public/streamers/nobody"), http.StatusNotFound, "not_found")
	if l := decode[struct {
		Streamers []publicStreamerResp `json:"streamers"`
	}](t, get(t, a, "/api/public/streamers").Body.Bytes()); len(l.Streamers) != 1 {
		t.Fatalf("with a hidden profile = %+v", l.Streamers)
	}
}

func TestPublicStreamsETagFollowsClaims(t *testing.T) {
	a, _, streamer, _, _, _ := streamerAPI(t)
	before := get(t, a, "/api/public/streams").Header().Get("ETag")
	wantStatus(t, post(t, a, "/api/streamer/matches/128/claim", `{"channel":"own"}`, streamer...), http.StatusOK, "")
	if after := get(t, a, "/api/public/streams").Header().Get("ETag"); after == before {
		t.Fatal("claiming kept the ETag")
	}
}

func TestPublicStreamsHideAHiddenProfilesLinks(t *testing.T) {
	a, s, _, _, _, _ := streamerAPI(t)
	exec(t, s, `UPDATE matches SET stream_url = NULL WHERE id = 123;
		UPDATE streams SET channel = 'own' WHERE match_id = 123;
		UPDATE streamers SET stream_url = 'https://funkenfee.example/live' WHERE id = 2`)
	url := func() any {
		var raw struct {
			Streams []map[string]any `json:"streams"`
		}
		if err := json.Unmarshal(get(t, a, "/api/public/streams").Body.Bytes(), &raw); err != nil {
			t.Fatal(err)
		}
		return raw.Streams[1]["streamUrl"]
	}
	if got := url(); got != "https://funkenfee.example/live" {
		t.Fatalf("public profile's own channel = %v", got)
	}
	exec(t, s, "UPDATE streamers SET public = 0 WHERE id = 2")
	if got := url(); got != nil {
		t.Fatalf("hidden profile's own channel = %v", got)
	}
}

// A claim on the streamer's own channel links their public profile wherever
// the match is shown, until it has a result.
func TestOwnChannelLinksTheMatch(t *testing.T) {
	a, s, _, _, _, _ := streamerAPI(t)
	const profile, entered = "https://www.twitch.tv/demo", "https://stream.example/eingetragen"
	exec(t, s, "UPDATE streams SET channel = 'own' WHERE match_id = 127; UPDATE streamers SET public = 1, stream_url = NULL, twitch = '"+profile+"' WHERE id = 1")
	type link struct {
		ID        int64   `json:"id"`
		StreamURL *string `json:"streamUrl"`
	}
	check := func(when, want string) {
		t.Helper()
		if m := decode[link](t, get(t, a, "/api/public/match/127").Body.Bytes()); deref(m.StreamURL) != want {
			t.Errorf("%s: match page links %q, want %q", when, deref(m.StreamURL), want)
		}
		list := decode[struct {
			Matches []link `json:"matches"`
		}](t, get(t, a, "/api/public/matches").Body.Bytes())
		i := slices.IndexFunc(list.Matches, func(m link) bool { return m.ID == 127 })
		if i < 0 || deref(list.Matches[i].StreamURL) != want {
			t.Errorf("%s: match card (index %d) doesn't link %q", when, i, want)
		}
		feed := strings.ReplaceAll(get(t, a, "/calendar.ics").Body.String(), "\r\n ", "")
		_, event, _ := strings.Cut(feed, "UID:match-127@inkwell")
		event, _, _ = strings.Cut(event, "END:VEVENT")
		if event == "" || strings.Contains(event, "Stream: ") != (want != "") || !strings.Contains(event, want) {
			t.Errorf("%s: calendar doesn't link %q: %s", when, want, event)
		}
	}
	check("claimed on the own channel", profile)
	exec(t, s, "UPDATE matches SET stream_url = '"+entered+"' WHERE id = 127")
	check("with a link entered", entered)
	exec(t, s, "UPDATE matches SET stream_url = NULL WHERE id = 127; UPDATE streamers SET public = 0 WHERE id = 1")
	check("with a hidden profile", "")
	exec(t, s, "UPDATE streamers SET public = 1 WHERE id = 1; UPDATE streams SET channel = 'ltd1' WHERE match_id = 127")
	check("on a league channel", "")
	exec(t, s, "UPDATE streams SET channel = 'own' WHERE match_id = 127; UPDATE matches SET has_result = 1 WHERE id = 127")
	check("with a result", "")
	exec(t, s, "UPDATE matches SET stream_url = '"+entered+"' WHERE id = 127")
	check("with a link entered and a result", entered)
}
