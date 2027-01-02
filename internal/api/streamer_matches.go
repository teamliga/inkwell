package api

import (
	"net/http"
	"slices"
	"strconv"
	"time"

	"inkwell/internal/draft"
	"inkwell/internal/league"
	"inkwell/internal/store"
)

// A streamer's matches: claiming and releasing them, the channel and
// co-streamer, the one the overlays show, the stats after the stream and the
// lore counters during it.

func (a *API) routeStreamerMatches(streamer func(handlerFunc) http.Handler) {
	a.mux.Handle("GET /api/streamer/matches", streamer(a.streamerMatches))
	a.mux.Handle("POST /api/streamer/matches/{id}/claim", streamer(a.mutation(a.streamerClaim)))
	a.mux.Handle("POST /api/streamer/matches/{id}/release", streamer(a.mutation(a.streamerRelease)))
	a.mux.Handle("POST /api/streamer/matches/{id}/update", streamer(a.mutation(a.streamerUpdateStream)))
	a.mux.Handle("POST /api/streamer/matches/{id}/activate", streamer(a.mutation(a.streamerActivate)))
	a.mux.Handle("POST /api/streamer/matches/{id}/stats", streamer(a.mutation(a.streamerStats)))
	a.mux.Handle("GET /api/streamer/matches/{id}/lore", streamer(a.streamerLore))
	a.mux.Handle("POST /api/streamer/matches/{id}/lore", streamer(a.mutation(a.streamerSetLore)))
}

type streamStatsJSON struct {
	StartedAt      string `json:"startedAt"`
	EndedAt        string `json:"endedAt"`
	PeakViewers    int    `json:"peakViewers"`
	UniqueViewers  int    `json:"uniqueViewers"`
	UniqueChatters int    `json:"uniqueChatters"`
	LiveViews      int    `json:"liveViews"`
	Followers      int    `json:"followers"`
	Subs           int    `json:"subs"`
}

func toStreamStats(st *store.StreamStats) *streamStatsJSON {
	if st == nil {
		return nil
	}
	return &streamStatsJSON{st.StartedAt, st.EndedAt, st.PeakViewers, st.UniqueViewers, st.UniqueChatters, st.LiveViews, st.Followers, st.Subs}
}

type streamMatchJSON struct {
	ID            int64            `json:"id"`
	Format        string           `json:"format,omitempty"`
	Stage         string           `json:"stage"`
	Matchday      *string          `json:"matchday"`
	MatchdayDates *dayRangeJSON    `json:"matchdayDates"`
	Division      *int             `json:"division"`
	ScheduledAt   *string          `json:"scheduledAt"`
	TeamA         teamRefJSON      `json:"teamA"`
	TeamB         teamRefJSON      `json:"teamB"`
	HasResult     bool             `json:"hasResult"`
	IsLive        bool             `json:"isLive"`
	InReview      bool             `json:"inReview,omitempty"`
	Fits          bool             `json:"fits"`
	Channel       *string          `json:"channel"`
	CoStreamer    *string          `json:"coStreamer"`
	Active        bool             `json:"active"`
	CanRelease    bool             `json:"canRelease"`
	Stats         *streamStatsJSON `json:"stats"`
	Twitch        struct {
		Connected bool `json:"connected"`
	} `json:"twitch"`
}

type streamMatchesJSON struct {
	Mine []streamMatchJSON `json:"mine"`
	Open []streamMatchJSON `json:"open"`
}

func streamFormat(dach bool) string {
	if dach {
		return string(league.FormatDACH2027)
	}
	return ""
}

type dayRangeJSON struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func toDayRange(from, to *string) *dayRangeJSON {
	if from == nil || to == nil {
		return nil
	}
	return &dayRangeJSON{*from, *to}
}

func matchdayLabel(no *int) *string {
	if no == nil {
		return nil
	}
	l := "Spieltag " + strconv.Itoa(*no)
	return &l
}

func (a *API) toStreamMatches(list []store.StreamMatch, mine bool, active int64, twitchOn bool) []streamMatchJSON {
	out := make([]streamMatchJSON, len(list))
	for i, m := range list {
		out[i] = streamMatchJSON{
			ID: m.ID, Format: streamFormat(m.DACH), Stage: m.Stage, Matchday: matchdayLabel(m.MatchdayNo), MatchdayDates: toDayRange(m.MatchdayFrom, m.MatchdayTo), Division: m.Division, ScheduledAt: m.ScheduledAt,
			TeamA: teamRefJSON{m.TeamA.Slug, m.TeamA.Name}, TeamB: teamRefJSON{m.TeamB.Slug, m.TeamB.Name},
			HasResult: m.HasResult, IsLive: m.IsLive, InReview: m.InReview, Fits: m.Fits, Channel: m.Channel, CoStreamer: m.CoStreamer,
			Active: mine && m.ID == active, CanRelease: mine && m.CanRelease(a.now()), Stats: toStreamStats(m.Stats),
		}
		out[i].Twitch.Connected = m.TwitchConnected && twitchOn
	}
	return out
}

func (a *API) writeStreamMatches(w http.ResponseWriter, r *http.Request, st store.Streamer) error {
	st, err := a.store.StreamerByID(r.Context(), st.ID)
	if err != nil {
		return streamerError(err)
	}
	mine, open, err := a.store.StreamerMatches(r.Context(), st.ID, a.now())
	if err != nil {
		return err
	}
	active, err := a.store.ActiveStream(r.Context(), st, a.now())
	if err != nil {
		return err
	}
	twitchOn := a.twitchEnabled(r.Context())
	writeJSON(w, streamMatchesJSON{a.toStreamMatches(mine, true, active, twitchOn), a.toStreamMatches(open, false, 0, twitchOn)})
	return nil
}

func (a *API) streamerMatches(w http.ResponseWriter, r *http.Request) error {
	st, err := a.currentStreamer(r)
	if err != nil {
		return err
	}
	return a.writeStreamMatches(w, r, st)
}

func (a *API) streamerMatch(r *http.Request) (store.Streamer, int64, error) {
	st, err := a.currentStreamer(r)
	if err != nil {
		return st, 0, err
	}
	id, err := pathID(r, "id", errMatchNotFound.Message)
	return st, id, err
}

func channelRequest(channel *string) (string, error) {
	if channel == nil || *channel == "" {
		return "", BadRequest("Bitte wähl einen Kanal.").On("channel")
	}
	if !slices.Contains(store.Channels, *channel) {
		return "", BadRequest("Diesen Kanal gibt es nicht.").On("channel")
	}
	return *channel, nil
}

func (a *API) streamerClaim(w http.ResponseWriter, r *http.Request) error {
	st, id, err := a.streamerMatch(r)
	if err != nil {
		return err
	}
	var req struct {
		Channel *string `json:"channel"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	channel, err := channelRequest(req.Channel)
	if err != nil {
		return err
	}
	if err := a.store.ClaimStream(r.Context(), st.ID, id, channel, &accountFrom(r).ID, a.now()); err != nil {
		return streamerError(err)
	}
	return a.writeStreamMatches(w, r, st)
}

func (a *API) streamerRelease(w http.ResponseWriter, r *http.Request) error {
	st, id, err := a.streamerMatch(r)
	if err != nil {
		return err
	}
	if err := a.store.ReleaseStream(r.Context(), st.ID, id, &accountFrom(r).ID, a.now()); err != nil {
		return streamerError(err)
	}
	return a.writeStreamMatches(w, r, st)
}

const maxCoStreamer = 100

func coStreamerRequest(p *string) (*string, error) {
	co := optionalText(p)
	if tooLong(co, maxCoStreamer) {
		return nil, BadRequest("Der Name ist zu lang (höchstens " + strconv.Itoa(maxCoStreamer) + " Zeichen).").On("coStreamer")
	}
	return co, nil
}

func (a *API) streamerUpdateStream(w http.ResponseWriter, r *http.Request) error {
	st, id, err := a.streamerMatch(r)
	if err != nil {
		return err
	}
	var req struct {
		Channel    *string `json:"channel"`
		CoStreamer *string `json:"coStreamer"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	channel, err := channelRequest(req.Channel)
	if err != nil {
		return err
	}
	co, err := coStreamerRequest(req.CoStreamer)
	if err != nil {
		return err
	}
	if err := a.store.UpdateStream(r.Context(), st.ID, id, channel, co, accountFrom(r).HasRole("admin"), &accountFrom(r).ID, a.now()); err != nil {
		return streamerError(err)
	}
	return a.writeStreamMatches(w, r, st)
}

func (a *API) streamerActivate(w http.ResponseWriter, r *http.Request) error {
	st, id, err := a.streamerMatch(r)
	if err != nil {
		return err
	}
	var req struct {
		Active *bool `json:"active"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	if req.Active == nil {
		return BadRequest("Es fehlt, ob das Match aktiv sein soll.").On("active")
	}
	if err := a.store.SetActiveStream(r.Context(), st.ID, id, *req.Active); err != nil {
		return streamerError(err)
	}
	return a.writeStreamMatches(w, r, st)
}

const maxStreamCount = 10_000_000

func (a *API) streamerStats(w http.ResponseWriter, r *http.Request) error {
	st, id, err := a.streamerMatch(r)
	if err != nil {
		return err
	}
	var req struct {
		StartedAt      *string `json:"startedAt"`
		EndedAt        *string `json:"endedAt"`
		PeakViewers    *int    `json:"peakViewers"`
		UniqueViewers  *int    `json:"uniqueViewers"`
		UniqueChatters *int    `json:"uniqueChatters"`
		LiveViews      *int    `json:"liveViews"`
		Followers      *int    `json:"followers"`
		Subs           *int    `json:"subs"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	start, err := requestTime(req.StartedAt, "startedAt", "Bitte gib an, wann der Stream begann.")
	if err != nil {
		return err
	}
	end, err := requestTime(req.EndedAt, "endedAt", "Bitte gib an, wann der Stream endete.")
	if err != nil {
		return err
	}
	if !end.After(start) {
		return BadRequest("Das Ende muss nach dem Beginn liegen.").On("endedAt")
	}
	stats := store.StreamStats{StartedAt: start.UTC().Format(time.RFC3339), EndedAt: end.UTC().Format(time.RFC3339)}
	for _, f := range []struct {
		v     *int
		to    *int
		field string
	}{
		{req.PeakViewers, &stats.PeakViewers, "peakViewers"}, {req.UniqueViewers, &stats.UniqueViewers, "uniqueViewers"},
		{req.UniqueChatters, &stats.UniqueChatters, "uniqueChatters"}, {req.LiveViews, &stats.LiveViews, "liveViews"},
		{req.Followers, &stats.Followers, "followers"}, {req.Subs, &stats.Subs, "subs"},
	} {
		if f.v == nil {
			return BadRequest("Bitte trag diese Zahl ein.").On(f.field)
		}
		if *f.v < 0 || *f.v > maxStreamCount {
			return BadRequest("Die Zahl muss zwischen 0 und " + strconv.Itoa(maxStreamCount) + " liegen.").On(f.field)
		}
		*f.to = *f.v
	}
	if err := a.store.ReportStreamStats(r.Context(), st.ID, id, stats, &accountFrom(r).ID, a.now()); err != nil {
		return streamerError(err)
	}
	return a.writeStreamMatches(w, r, st)
}

type loreJSON struct {
	Table int `json:"table"`
	A     int `json:"a"`
	B     int `json:"b"`
}

func toLore(list []store.Lore) []loreJSON {
	out := make([]loreJSON, len(list))
	for i, l := range list {
		out[i] = loreJSON{l.Table, l.A, l.B}
	}
	return out
}

func (a *API) streamerLore(w http.ResponseWriter, r *http.Request) error {
	st, id, err := a.streamerMatch(r)
	if err != nil {
		return err
	}
	lore, err := a.store.StreamLore(r.Context(), st.ID, id)
	if err != nil {
		return streamerError(err)
	}
	writeJSON(w, struct {
		Tables []loreJSON `json:"tables"`
	}{toLore(lore)})
	return nil
}

const maxLore = 20

func (a *API) streamerSetLore(w http.ResponseWriter, r *http.Request) error {
	st, id, err := a.streamerMatch(r)
	if err != nil {
		return err
	}
	var req struct {
		Table *int `json:"table"`
		A     *int `json:"a"`
		B     *int `json:"b"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	if req.Table == nil || *req.Table < 1 || *req.Table > draft.MaxTables {
		return BadRequest("Diesen Tisch gibt es nicht.").On("table")
	}
	for _, f := range []struct {
		v     *int
		field string
	}{{req.A, "a"}, {req.B, "b"}} {
		if f.v == nil || *f.v < 0 || *f.v > maxLore {
			return BadRequest("Lore liegt zwischen 0 und " + strconv.Itoa(maxLore) + ".").On(f.field)
		}
	}
	if err := a.store.SetStreamLore(r.Context(), st.ID, id, store.Lore{Table: *req.Table, A: *req.A, B: *req.B}, a.now()); err != nil {
		return streamerError(err)
	}
	return a.streamerLore(w, r)
}
