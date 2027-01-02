package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"inkwell/internal/store"
)

// The public stream pages: the season's streams (/api/public/streams, in the
// original's shape), the streamer team and a streamer's profile, and their
// photos. Discord never shows here; photo, bio and links only once the
// streamer agreed, and nobody on a stream is named while its streamer's
// profile is hidden.

func (a *API) routePublicStreams() {
	a.mux.Handle("GET /api/public/streams", a.cached(handlerFunc(a.publicStreams)))
	a.mux.Handle("GET /api/public/streamers", a.cached(handlerFunc(a.publicStreamers)))
	a.mux.Handle("GET /api/public/streamers/{slug}", a.cached(handlerFunc(a.publicStreamer)))
	a.mux.Handle("GET /media/streamers/{slug}", handlerFunc(a.streamerPhoto))
}

type publicStreamJSON struct {
	ID           int64        `json:"id"`
	MatchID      int64        `json:"matchId"`
	StreamDate   *string      `json:"streamDate"`
	Division     *string      `json:"division"`
	Spieltag     *string      `json:"spieltag"`
	TeamAName    string       `json:"teamAName"`
	TeamBName    string       `json:"teamBName"`
	Pairing      string       `json:"pairing"`
	MainStreamer *string      `json:"mainStreamer"`
	CoStreamer   *string      `json:"coStreamer"`
	ChannelType  *string      `json:"channelType"`
	StreamURL    *string      `json:"streamUrl"`
	VodURL       *string      `json:"vodUrl"`
	ScheduledAt  *string      `json:"scheduledAt"`
	IsLive       bool         `json:"isLive"`
	InReview     bool         `json:"inReview,omitempty"`
	HasResult    bool         `json:"hasResult"`
	Streamer     *teamRefJSON `json:"streamer"`
	TeamA        teamRefJSON  `json:"teamA"`
	TeamB        teamRefJSON  `json:"teamB"`
	// A match of a dach2027 season, whose divisions are called Liga 1 and Liga 2.
	DACH bool `json:"dach2027"`
}

func berlinDate(at *string) *string {
	if at == nil {
		return nil
	}
	t, err := time.Parse(time.RFC3339, *at)
	if err != nil {
		return nil
	}
	d := t.In(berlin).Format(time.DateOnly)
	return &d
}

func itoaPtr(n *int) *string {
	if n == nil {
		return nil
	}
	s := strconv.Itoa(*n)
	return &s
}

func toPublicStream(p store.PublicStream) publicStreamJSON {
	out := publicStreamJSON{
		ID: p.MatchID, MatchID: p.MatchID, StreamDate: berlinDate(p.ScheduledAt), Division: itoaPtr(p.Division), Spieltag: itoaPtr(p.MatchdayNo),
		TeamAName: p.TeamA.Name, TeamBName: p.TeamB.Name, Pairing: p.TeamA.Name + " - " + p.TeamB.Name,
		ChannelType: p.Channel, StreamURL: p.StreamURL, VodURL: p.VodURL, ScheduledAt: p.ScheduledAt,
		DACH: p.DACH, IsLive: p.IsLive, InReview: p.InReview, HasResult: p.HasResult,
		TeamA: teamRefJSON{p.TeamA.Slug, p.TeamA.Name}, TeamB: teamRefJSON{p.TeamB.Slug, p.TeamB.Name},
	}
	if p.Public {
		out.Streamer = &teamRefJSON{p.Streamer.Slug, p.Streamer.Name}
		out.MainStreamer, out.CoStreamer = &p.Streamer.Name, p.CoStreamer
	}
	return out
}

func (a *API) publicStreams(w http.ResponseWriter, r *http.Request) error {
	sc, err := a.seasons(r)
	if err != nil {
		return err
	}
	out := struct {
		Streams []publicStreamJSON `json:"streams"`
	}{[]publicStreamJSON{}}
	if sc.selected != nil {
		list, err := a.store.PublicStreams(r.Context(), sc.selected.ID)
		if err != nil {
			return err
		}
		for _, p := range list {
			out.Streams = append(out.Streams, toPublicStream(p))
		}
	}
	writeJSON(w, out)
	return nil
}

type publicStreamerJSON struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	Slug       string  `json:"slug"`
	PhotoURL   *string `json:"photoUrl"`
	Bio        *string `json:"bio"`
	Twitch     *string `json:"twitch"`
	YouTube    *string `json:"youtube"`
	Instagram  *string `json:"instagram"`
	TwitterX   *string `json:"twitterX"`
	Facebook   *string `json:"facebook"`
	StreamURL  *string `json:"streamUrl"`
	Streams    int     `json:"streams"`
	LtdStreams int     `json:"ltdStreams"`
}

func toPublicStreamer(st store.Streamer, streams, ltd int) publicStreamerJSON {
	if st.ConsentAt == nil {
		return publicStreamerJSON{ID: st.ID, Name: st.Name, Slug: st.Slug, Streams: streams, LtdStreams: ltd}
	}
	return publicStreamerJSON{st.ID, st.Name, st.Slug, streamerPhotoURL(st.Slug, st.PhotoPath), st.Bio, st.Twitch, st.YouTube,
		st.Instagram, st.TwitterX, st.Facebook, st.StreamURL, streams, ltd}
}

func (a *API) publicStreamers(w http.ResponseWriter, r *http.Request) error {
	list, err := a.store.PublicStreamers(r.Context())
	if err != nil {
		return err
	}
	out := struct {
		Streamers []publicStreamerJSON `json:"streamers"`
	}{make([]publicStreamerJSON, len(list))}
	for i, p := range list {
		out.Streamers[i] = toPublicStreamer(p.Streamer, p.Streams, p.LtdStreams)
	}
	writeJSON(w, out)
	return nil
}

type streamerMatchJSON struct {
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
	// A match of a dach2027 season, whose divisions are called Liga 1 and Liga 2.
	DACH bool `json:"dach2027"`
}

type streamerStatsJSON struct {
	Streams    int                 `json:"streams"`
	LtdStreams int                 `json:"ltdStreams"`
	Matches    []streamerMatchJSON `json:"matches"`
}

func (a *API) publicStreamer(w http.ResponseWriter, r *http.Request) error {
	st, err := a.store.StreamerBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, store.ErrNoStreamer) || err == nil && !st.Public {
		return errStreamerNotFound
	}
	if err != nil {
		return err
	}
	list, err := a.store.StreamerStreams(r.Context(), st.ID)
	if err != nil {
		return err
	}
	stats := streamerStatsJSON{Streams: len(list), Matches: make([]streamerMatchJSON, len(list))}
	for i, p := range list {
		if p.Channel != nil && *p.Channel != "own" {
			stats.LtdStreams++
		}
		stats.Matches[i] = streamerMatchJSON{p.MatchID, berlinDate(p.ScheduledAt), p.TeamA.Name, p.TeamB.Name, itoaPtr(p.Division),
			itoaPtr(p.MatchdayNo), p.Channel, p.VodURL, p.TeamA.Slug, p.TeamB.Slug, p.DACH}
	}
	writeJSON(w, struct {
		publicStreamerJSON
		Stats streamerStatsJSON `json:"stats"`
	}{toPublicStreamer(st, stats.Streams, stats.LtdStreams), stats})
	return nil
}

// streamerPhoto serves GET /media/streamers/{slug} for public profiles whose
// streamer agreed, and to the streamer and admins. The file name is a content
// hash, which pages add as ?v=; caches still revalidate, so a withdrawn
// consent hides it at once.
func (a *API) streamerPhoto(w http.ResponseWriter, r *http.Request) error {
	accountID, admin, err := a.viewer(r)
	if err != nil {
		return err
	}
	rel, public, ok, err := a.store.StreamerPhotoFor(r.Context(), r.PathValue("slug"), accountID, admin)
	if err != nil {
		return err
	}
	full := ""
	if ok {
		full = a.storedFile(streamerPhotoDir, rel)
	}
	if full == "" {
		http.NotFound(w, r)
		return nil
	}
	if !public {
		return serveFile(w, r, full, rel, "private, no-store")
	}
	return serveFile(w, r, full, rel, "public, no-cache")
}
