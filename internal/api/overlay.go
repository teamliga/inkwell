package api

import (
	"context"
	"errors"
	"net/http"

	"inkwell/internal/draft"
	"inkwell/internal/league"
	"inkwell/internal/store"
)

// POST /api/overlay: what a streamer's OBS overlays (/overlay/*#<secret>)
// show, polled every few seconds. The secret travels in the body, like link
// tokens, so it stays out of access logs.

type overlayTeamJSON struct {
	Slug    string  `json:"slug"`
	Name    string  `json:"name"`
	LogoURL *string `json:"logoUrl"`
}

type overlayMatchJSON struct {
	ID          int64                    `json:"id"`
	Format      league.CompetitionFormat `json:"format,omitempty"`
	Stage       string                   `json:"stage"`
	Matchday    *string                  `json:"matchday"`
	Division    *int                     `json:"division"`
	ScheduledAt *string                  `json:"scheduledAt"`
	TeamA       overlayTeamJSON          `json:"teamA"`
	TeamB       overlayTeamJSON          `json:"teamB"`
}

type overlayJSON struct {
	Streamer struct {
		Name string `json:"name"`
	} `json:"streamer"`
	Match *overlayMatchJSON `json:"match"`
	Lore  []loreJSON        `json:"lore"`
	// The duel room of a dach2027 match, as any spectator sees it.
	Duel *draft.DuelView `json:"duel,omitempty"`
}

var errNoOverlay = NotFound("Diese Overlay-Adresse gilt nicht (mehr).")

func (a *API) overlay(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Secret string `json:"secret"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	if req.Secret == "" {
		return errNoOverlay
	}
	st, err := a.store.StreamerByOverlay(r.Context(), req.Secret)
	if errors.Is(err, store.ErrNoStreamer) {
		return errNoOverlay
	}
	if err != nil {
		return err
	}
	out := overlayJSON{Lore: []loreJSON{}}
	out.Streamer.Name = st.Name
	id, err := a.store.ActiveStream(r.Context(), st, a.now())
	if err != nil || id == 0 {
		writeJSON(w, out)
		return err
	}
	m, err := a.store.OverlayMatch(r.Context(), id)
	if err != nil {
		return err
	}
	format, err := a.store.MatchCompetitionFormat(r.Context(), id)
	if err != nil {
		return err
	}
	team := func(t store.OverlayTeam) overlayTeamJSON {
		return overlayTeamJSON{t.Slug, t.Name, teamLogoURL(t.Slug, t.LogoPath)}
	}
	out.Match = &overlayMatchJSON{m.ID, format, m.Stage, matchdayLabel(m.MatchdayNo), m.Division, m.ScheduledAt, team(m.TeamA), team(m.TeamB)}
	out.Lore = toLore(m.Lore)
	if format == league.FormatDACH2027 {
		if out.Duel, err = a.spectatorDuel(r.Context(), m.ID); err != nil {
			return err
		}
	}
	writeJSON(w, out)
	return nil
}

// spectatorDuel is the duel as someone without an account sees it, whoever
// asks: a stream must not show more. Nil while the room can't be played yet.
func (a *API) spectatorDuel(ctx context.Context, id int64) (*draft.DuelView, error) {
	dr, err := a.store.DuelRoom(ctx, id, a.now())
	if errors.Is(err, store.ErrNoRoom) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	view, err := a.projectDuel(dr, draft.DuelActor{Role: draft.RoleSpectator})
	// Polled, a clock set by whole seconds would jump by up to one each time.
	view.ServerNow = a.now().UTC().Format(timerStamp)
	return &view, err
}
