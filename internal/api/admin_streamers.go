package api

import (
	"encoding/csv"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"inkwell/internal/store"
)

// The admin's streamer pages (/admin/streamer): the profiles with their
// accounts, onboarding and pay, the season's rate per stream, and the season's
// streams with their stats (also as CSV).

func (a *API) routeAdminStreamers(admin func(handlerFunc) http.Handler) {
	a.mux.Handle("GET /api/admin/streamers", admin(a.adminStreamers))
	a.mux.Handle("POST /api/admin/streamers", admin(a.mutation(a.adminCreateStreamer)))
	a.mux.Handle("POST /api/admin/streamers/rate", admin(a.mutation(a.adminStreamRate)))
	a.mux.Handle("POST /api/admin/streamers/{id}", admin(a.mutation(a.adminUpdateStreamer)))
	a.mux.Handle("POST /api/admin/streamers/{id}/delete", admin(a.mutation(a.adminDeleteStreamer)))
	a.mux.Handle("POST /api/admin/streamers/{id}/link", admin(a.mutation(a.adminLinkStreamer)))
	a.mux.Handle("POST /api/admin/streamers/{id}/unlink", admin(a.mutation(a.adminUnlinkStreamer)))
	a.mux.Handle("POST /api/admin/streamers/{id}/photo", admin(a.upload(a.adminUploadStreamerPhoto)))
	a.mux.Handle("POST /api/admin/streamers/{id}/photo/delete", admin(a.mutation(a.adminDeleteStreamerPhoto)))
	a.mux.Handle("POST /api/admin/streamers/{id}/call", admin(a.mutation(a.adminStreamerCall)))
	a.mux.Handle("POST /api/admin/streamers/{id}/payout", admin(a.mutation(a.adminStreamerPayout)))
	a.mux.Handle("POST /api/admin/streamers/{id}/payout/delete", admin(a.mutation(a.adminDeleteStreamerPayout)))
	a.mux.Handle("GET /api/admin/streams", admin(a.adminStreams))
	a.mux.Handle("POST /api/admin/streams/{matchId}", admin(a.mutation(a.adminAssignStream)))
	a.mux.Handle("GET /api/admin/streams.csv", admin(a.adminStreamsCSV))
}

type adminStreamerAccountJSON struct {
	ID     int64  `json:"id"`
	Email  string `json:"email"`
	Status string `json:"status"`
}

type adminStreamerJSON struct {
	ID           int64                     `json:"id"`
	Slug         string                    `json:"slug"`
	Name         string                    `json:"name"`
	Public       bool                      `json:"public"`
	Account      *adminStreamerAccountJSON `json:"account"`
	Upcoming     int                       `json:"upcoming"`
	Streams      int                       `json:"streams"`
	StatsMissing int                       `json:"statsMissing"`
	DueCents     int                       `json:"dueCents"`
	PaidCents    int                       `json:"paidCents"`
	PaidAt       *string                   `json:"paidAt"`
	Onboarding   struct {
		Done  int `json:"done"`
		Total int `json:"total"`
	} `json:"onboarding"`
	CallDone bool `json:"callDone"`
}

type adminStreamerSeasonJSON struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	RateCents int    `json:"rateCents"`
}

// adminStreamersJSON carries an invite link after a create or link that
// needed one, like adminManagerAddResponse.
type adminStreamersJSON struct {
	// The season with the rate and pay; null without a running one. Paid is
	// false while the running season pays nothing and no earlier one did.
	Season    *adminStreamerSeasonJSON `json:"season"`
	Paid      bool                     `json:"paid"`
	Streamers []adminStreamerJSON      `json:"streamers"`
	Link      string                   `json:"link,omitempty"`
	Mailed    bool                     `json:"mailed,omitempty"`
}

func (a *API) streamerList(r *http.Request) (adminStreamersJSON, error) {
	out := adminStreamersJSON{Streamers: []adminStreamerJSON{}}
	pay, err := a.store.StreamPaySeason(r.Context())
	switch {
	case err == nil:
		out.Season, out.Paid = &adminStreamerSeasonJSON{pay.ID, pay.Name, pay.RateCents}, true
	case errors.Is(err, store.ErrNoCurrentSeason):
		out.Paid = true
	case !errors.Is(err, store.ErrStreamsUnpaid):
		return out, err
	}
	list, err := a.store.StreamerSummaries(r.Context(), a.now())
	if err != nil {
		return out, err
	}
	for _, x := range list {
		j := adminStreamerJSON{
			ID: x.ID, Slug: x.Slug, Name: x.Name, Public: x.Public, Upcoming: x.Upcoming, Streams: x.Streams,
			StatsMissing: x.StatsMissing, DueCents: x.DueCents(), PaidCents: x.PaidCents, PaidAt: x.PaidAt,
			CallDone: x.ManualDone["call"],
		}
		if x.Account != nil {
			j.Account = &adminStreamerAccountJSON{x.Account.ID, x.Account.Email, x.Account.Status}
		}
		j.Onboarding.Done, j.Onboarding.Total = x.OnboardingDone, len(store.StreamerSteps)
		out.Streamers = append(out.Streamers, j)
	}
	return out, nil
}

func (a *API) adminStreamers(w http.ResponseWriter, r *http.Request) error {
	out, err := a.streamerList(r)
	if err != nil {
		return err
	}
	writeJSON(w, out)
	return nil
}

func adminStreamerError(err error) error {
	switch {
	case errors.Is(err, store.ErrBadEmail):
		return BadRequest("Bitte gib eine E-Mail-Adresse ein.").On("email")
	case errors.Is(err, store.ErrAccountDisabled):
		return Conflict("Dieses Konto ist gesperrt. Entsperre es zuerst.").On("email")
	case errors.Is(err, store.ErrAccountHasStreamer):
		return Conflict("Dieses Konto hat schon ein Streamer-Profil.").On("email")
	case errors.Is(err, store.ErrStreamerHasStreams):
		return Conflict("Dieser Streamer hat schon Streams. Das Profil bleibt; du kannst es verbergen.")
	}
	return streamerError(err)
}

// writeStreamerList answers with the list and, if one was needed, the invite
// link for the streamer's account.
func (a *API) writeStreamerList(w http.ResponseWriter, r *http.Request, streamerID int64, token string) error {
	out, err := a.streamerList(r)
	if err != nil {
		return err
	}
	if token != "" {
		st, err := a.store.StreamerByID(r.Context(), streamerID)
		if err != nil {
			return err
		}
		acc, err := a.store.AccountByID(r.Context(), *st.AccountID)
		if err != nil {
			return err
		}
		out.Link = a.InviteURL(token)
		out.Mailed = a.sendLink(r.Context(), acc, StreamerInviteMailSubject, StreamerInviteMailBody(accountFrom(r).Name, out.Link))
	}
	writeJSON(w, out)
	return nil
}

func (a *API) adminCreateStreamer(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Name  string  `json:"name"`
		Email *string `json:"email"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	name := strings.TrimSpace(req.Name)
	switch {
	case name == "":
		return BadRequest("Bitte gib einen Namen an.").On("name")
	case tooLong(&name, maxStreamerName):
		return BadRequest("Der Name ist zu lang (höchstens " + strconv.Itoa(maxStreamerName) + " Zeichen).").On("name")
	}
	email := ""
	if e := optionalText(req.Email); e != nil {
		email = *e
	}
	id, token, err := a.store.CreateStreamer(r.Context(), name, email, &accountFrom(r).ID, a.now())
	if err != nil {
		return adminStreamerError(err)
	}
	return a.writeStreamerList(w, r, id, token)
}

func pathStreamer(r *http.Request) (int64, error) {
	return pathID(r, "id", errStreamerNotFound.Message)
}

func (a *API) adminUpdateStreamer(w http.ResponseWriter, r *http.Request) error {
	id, err := pathStreamer(r)
	if err != nil {
		return err
	}
	st, err := a.store.StreamerByID(r.Context(), id)
	if err != nil {
		return adminStreamerError(err)
	}
	var req streamerProfileRequest
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	req.Discord = st.Discord
	p, err := req.profile(st.Public)
	if err != nil {
		return err
	}
	if err := a.store.UpdateStreamer(r.Context(), id, p, &accountFrom(r).ID); err != nil {
		return adminStreamerError(err)
	}
	return a.adminStreamers(w, r)
}

func (a *API) adminDeleteStreamer(w http.ResponseWriter, r *http.Request) error {
	id, err := pathStreamer(r)
	if err != nil {
		return err
	}
	if err := a.store.DeleteStreamer(r.Context(), id, &accountFrom(r).ID); err != nil {
		return adminStreamerError(err)
	}
	return a.adminStreamers(w, r)
}

func (a *API) adminLinkStreamer(w http.ResponseWriter, r *http.Request) error {
	id, err := pathStreamer(r)
	if err != nil {
		return err
	}
	var req struct {
		Email string `json:"email"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	token, err := a.store.LinkStreamer(r.Context(), id, req.Email, &accountFrom(r).ID, a.now())
	if err != nil {
		return adminStreamerError(err)
	}
	return a.writeStreamerList(w, r, id, token)
}

func (a *API) adminUnlinkStreamer(w http.ResponseWriter, r *http.Request) error {
	id, err := pathStreamer(r)
	if err != nil {
		return err
	}
	if err := a.store.UnlinkStreamer(r.Context(), id, &accountFrom(r).ID); err != nil {
		return adminStreamerError(err)
	}
	return a.adminStreamers(w, r)
}

func (a *API) adminUploadStreamerPhoto(w http.ResponseWriter, r *http.Request) error {
	id, err := pathStreamer(r)
	if err != nil {
		return err
	}
	if _, err := a.store.StreamerByID(r.Context(), id); err != nil {
		return adminStreamerError(err)
	}
	if err := a.saveStreamerPhoto(r, id); err != nil {
		return err
	}
	return a.adminStreamers(w, r)
}

func (a *API) adminDeleteStreamerPhoto(w http.ResponseWriter, r *http.Request) error {
	id, err := pathStreamer(r)
	if err != nil {
		return err
	}
	if err := a.store.SetStreamerPhoto(r.Context(), id, nil, &accountFrom(r).ID); err != nil {
		return adminStreamerError(err)
	}
	return a.adminStreamers(w, r)
}

func (a *API) adminStreamerCall(w http.ResponseWriter, r *http.Request) error {
	id, err := pathStreamer(r)
	if err != nil {
		return err
	}
	done, err := doneRequest(r)
	if err != nil {
		return err
	}
	if err := a.store.SetStreamerStep(r.Context(), id, "call", done, &accountFrom(r).ID, a.now()); err != nil {
		return adminStreamerError(err)
	}
	return a.adminStreamers(w, r)
}

const (
	maxPayoutCents = 100_000_00
	maxPayoutNote  = 200
)

func centsRequest(v *int, field string) (int, error) {
	if v == nil || *v < 0 || *v > maxPayoutCents {
		return 0, BadRequest("Der Betrag muss zwischen 0 und " + strconv.Itoa(maxPayoutCents/100) + " Euro liegen.").On(field)
	}
	return *v, nil
}

func (a *API) adminStreamerPayout(w http.ResponseWriter, r *http.Request) error {
	id, err := pathStreamer(r)
	if err != nil {
		return err
	}
	var req struct {
		PaidCents *int    `json:"paidCents"`
		Note      *string `json:"note"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	cents, err := centsRequest(req.PaidCents, "paidCents")
	if err != nil {
		return err
	}
	note := optionalText(req.Note)
	if tooLong(note, maxPayoutNote) {
		return BadRequest("Die Notiz ist zu lang (höchstens " + strconv.Itoa(maxPayoutNote) + " Zeichen).").On("note")
	}
	if err := a.store.SetStreamerPayout(r.Context(), id, cents, note, &accountFrom(r).ID, a.now()); err != nil {
		return adminStreamerError(err)
	}
	return a.adminStreamers(w, r)
}

func (a *API) adminDeleteStreamerPayout(w http.ResponseWriter, r *http.Request) error {
	id, err := pathStreamer(r)
	if err != nil {
		return err
	}
	if err := a.store.DeleteStreamerPayout(r.Context(), id, &accountFrom(r).ID); err != nil {
		return adminStreamerError(err)
	}
	return a.adminStreamers(w, r)
}

func (a *API) adminStreamRate(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		RateCents *int `json:"rateCents"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	cents, err := centsRequest(req.RateCents, "rateCents")
	if err != nil {
		return err
	}
	if err := a.store.SetStreamRate(r.Context(), cents, &accountFrom(r).ID); err != nil {
		return adminStreamerError(err)
	}
	return a.adminStreamers(w, r)
}

type streamerRefJSON struct {
	ID   int64  `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type adminStreamJSON struct {
	MatchID     int64            `json:"matchId"`
	Format      string           `json:"format,omitempty"`
	ScheduledAt *string          `json:"scheduledAt"`
	Stage       string           `json:"stage"`
	Matchday    *string          `json:"matchday"`
	Division    *int             `json:"division"`
	TeamA       teamRefJSON      `json:"teamA"`
	TeamB       teamRefJSON      `json:"teamB"`
	Streamer    streamerRefJSON  `json:"streamer"`
	Channel     *string          `json:"channel"`
	CoStreamer  *string          `json:"coStreamer"`
	Stats       *streamStatsJSON `json:"stats"`
}

func (a *API) seasonStreams(r *http.Request) ([]store.AdminStream, error) {
	seasons, err := a.store.Seasons(r.Context())
	if err != nil {
		return nil, err
	}
	season, err := adminSeason(r, seasons)
	if err != nil || season == nil {
		return []store.AdminStream{}, err
	}
	return a.store.AdminStreams(r.Context(), season.ID)
}

func (a *API) adminStreams(w http.ResponseWriter, r *http.Request) error {
	list, err := a.seasonStreams(r)
	if err != nil {
		return err
	}
	refs, err := a.store.StreamerRefs(r.Context())
	if err != nil {
		return err
	}
	out := struct {
		Streams   []adminStreamJSON `json:"streams"`
		Streamers []streamerRefJSON `json:"streamers"`
	}{make([]adminStreamJSON, len(list)), make([]streamerRefJSON, len(refs))}
	for i, x := range list {
		out.Streams[i] = adminStreamJSON{x.MatchID, streamFormat(x.DACH), x.ScheduledAt, x.Stage, matchdayLabel(x.MatchdayNo), x.Division,
			teamRefJSON{x.TeamA.Slug, x.TeamA.Name}, teamRefJSON{x.TeamB.Slug, x.TeamB.Name},
			streamerRefJSON{x.Streamer.ID, x.Streamer.Slug, x.Streamer.Name}, x.Channel, x.CoStreamer, toStreamStats(x.Stats)}
	}
	for i, s := range refs {
		out.Streamers[i] = streamerRefJSON{s.ID, s.Slug, s.Name}
	}
	writeJSON(w, out)
	return nil
}

func (a *API) adminAssignStream(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "matchId", errMatchNotFound.Message)
	if err != nil {
		return err
	}
	var req struct {
		StreamerID *int64  `json:"streamerId"`
		Channel    *string `json:"channel"`
		CoStreamer *string `json:"coStreamer"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	var channel *string
	if req.Channel != nil && *req.Channel != "" {
		c, err := channelRequest(req.Channel)
		if err != nil {
			return err
		}
		channel = &c
	}
	co, err := coStreamerRequest(req.CoStreamer)
	if err != nil {
		return err
	}
	err = a.store.AssignStream(r.Context(), id, req.StreamerID, channel, co, &accountFrom(r).ID, a.now())
	if errors.Is(err, store.ErrNoStreamer) {
		return BadRequest("Diesen Streamer gibt es nicht.").On("streamerId")
	}
	if err != nil {
		return streamerError(err)
	}
	return a.adminStreams(w, r)
}

func (a *API) adminStreamsCSV(w http.ResponseWriter, r *http.Request) error {
	list, err := a.seasonStreams(r)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="streams.csv"`)
	out := csv.NewWriter(w)
	out.Write([]string{"matchId", "scheduledAt", "stage", "matchday", "division", "teamA", "teamB", "streamer", "channel", "coStreamer",
		"startedAt", "endedAt", "peakViewers", "uniqueViewers", "uniqueChatters", "liveViews", "followers", "subs"})
	for _, x := range list {
		row := []string{strconv.FormatInt(x.MatchID, 10), deref(x.ScheduledAt), x.Stage, deref(itoaPtr(x.MatchdayNo)), deref(itoaPtr(x.Division)),
			csvCell(x.TeamA.Name), csvCell(x.TeamB.Name), csvCell(x.Streamer.Name), deref(x.Channel), csvCell(deref(x.CoStreamer))}
		if st := x.Stats; st != nil {
			row = append(row, st.StartedAt, st.EndedAt)
			for _, n := range []int{st.PeakViewers, st.UniqueViewers, st.UniqueChatters, st.LiveViews, st.Followers, st.Subs} {
				row = append(row, strconv.Itoa(n))
			}
		} else {
			row = append(row, make([]string, 8)...)
		}
		out.Write(row)
	}
	out.Flush()
	return out.Error()
}

const StreamerInviteMailSubject = "Inkwell: Einladung als Streamer"

func StreamerInviteMailBody(inviter, link string) string {
	who := "Du wurdest"
	if inviter != "" {
		who = inviter + " hat dich"
	}
	return "Hallo,\n\n" + who + ` als Streamer der Teamliga zu Inkwell eingeladen. Über diesen Link
legst du deinen Namen und dein Passwort fest; er gilt sieben Tage und nur einmal:

` + link + `

Danach findest du dein Profil und die Matches zum Streamen unter „Streamer“ in
deinem Konto.

Wenn du damit nichts anfangen kannst, ignoriere diese Mail einfach.
`
}
