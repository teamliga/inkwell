package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"inkwell/internal/store"
)

// The streamer dashboard (/streamer, Phase 5): the public profile and its
// photo, onboarding, availability, compensation and the OBS overlay secret.
// Admins pass and pick a profile with ?streamer=<slug>.

func (a *API) routeStreamer() {
	streamer := func(h handlerFunc) http.Handler { return a.authed("streamer", h) }
	a.mux.Handle("GET /api/streamer/me", streamer(a.streamerMe))
	a.mux.Handle("POST /api/streamer/profile", streamer(a.mutation(a.streamerSaveProfile)))
	a.mux.Handle("POST /api/streamer/consent", streamer(a.mutation(a.streamerConsent)))
	a.mux.Handle("POST /api/streamer/photo", streamer(a.upload(a.streamerUploadPhoto)))
	a.mux.Handle("POST /api/streamer/photo/delete", streamer(a.mutation(a.streamerDeletePhoto)))
	a.mux.Handle("POST /api/streamer/onboarding/{step}", streamer(a.mutation(a.streamerOnboarding)))
	a.mux.Handle("GET /api/streamer/slots", streamer(a.streamerSlots))
	a.mux.Handle("POST /api/streamer/slots", streamer(a.mutation(a.streamerCreateSlot)))
	a.mux.Handle("POST /api/streamer/slots/{id}/delete", streamer(a.mutation(a.streamerDeleteSlot)))
	a.mux.Handle("GET /api/streamer/compensation", streamer(a.streamerCompensation))
	a.mux.Handle("POST /api/streamer/overlay/secret", streamer(a.mutation(a.streamerOverlaySecret)))
	a.routeStreamerMatches(streamer)
	a.mux.Handle("POST /api/overlay", a.mutation(a.overlay))
	a.routePublicStreams()
}

var (
	errStreamerNotFound = NotFound("Streamer nicht gefunden.")
	errPickStreamer     = NotFound("Wähle einen Streamer.")
)

func streamerError(err error) error {
	switch {
	case errors.Is(err, store.ErrNoStreamer):
		return errStreamerNotFound
	case errors.Is(err, store.ErrNoMatch):
		return errMatchNotFound
	case errors.Is(err, store.ErrStreamTaken):
		return Conflict("Dieses Match hat schon einen Streamer.")
	case errors.Is(err, store.ErrMatchClosed):
		return Conflict("Dieses Match ist schon vorbei, läuft schon oder gehört nicht zur laufenden Saison.")
	case errors.Is(err, store.ErrNotStreamerOf):
		return NotFound("Du streamst dieses Match nicht.")
	case errors.Is(err, store.ErrReleaseTooLate):
		return Conflict("Eine Stunde vor Beginn kannst du das Match nicht mehr abgeben. Ab dann ändert nur noch die Ligaleitung den Streamer.")
	case errors.Is(err, store.ErrChannelBusy):
		return Conflict("Auf diesem Kanal läuft dann schon ein anderer Stream (weniger als " +
			strconv.Itoa(int(store.ChannelGap.Hours())) + " Stunden Abstand).").On("channel")
	case errors.Is(err, store.ErrChannelLocked):
		return Conflict("Ab einer Stunde vor Beginn bleibt der Kanal. Ändern kann ihn dann nur noch die Ligaleitung.").On("channel")
	case errors.Is(err, store.ErrStreamNotStarted):
		return Conflict("Die Zahlen kannst du erst nach dem Beginn des Matches eintragen.")
	case errors.Is(err, store.ErrOwnChannelOnly):
		return BadRequest("In dieser Saison streamt ihr nur auf eurem eigenen Kanal.").On("channel")
	case errors.Is(err, store.ErrNoStreamStats):
		return Conflict("In dieser Saison werden keine Stream-Zahlen eingetragen.")
	case errors.Is(err, store.ErrStreamsUnpaid):
		return Conflict("In dieser Saison gibt es keine Vergütung für Streams.")
	case errors.Is(err, store.ErrNoCurrentSeason):
		return Conflict("Es gibt gerade keine laufende Saison.")
	case errors.Is(err, store.ErrNoPayout):
		return NotFound("Für diese Saison ist keine Auszahlung eingetragen.")
	}
	return judgeError(err)
}

// currentStreamer is the profile a dashboard request is about: an admin's
// pick in ?streamer=, else the caller's own, made on the first visit.
func (a *API) currentStreamer(r *http.Request) (store.Streamer, error) {
	acc := accountFrom(r)
	if slug := r.URL.Query().Get("streamer"); slug != "" && acc.HasRole("admin") {
		st, err := a.store.StreamerBySlug(r.Context(), slug)
		return st, streamerError(err)
	}
	if !acc.HasRole("streamer") {
		st, err := a.store.StreamerByAccount(r.Context(), acc.ID)
		if errors.Is(err, store.ErrNoStreamer) {
			return st, errPickStreamer
		}
		return st, err
	}
	return a.store.EnsureStreamer(r.Context(), acc, a.now())
}

type streamerProfileJSON struct {
	ID        int64   `json:"id"`
	Slug      string  `json:"slug"`
	Name      string  `json:"name"`
	Bio       *string `json:"bio"`
	PhotoURL  *string `json:"photoUrl"`
	Twitch    *string `json:"twitch"`
	YouTube   *string `json:"youtube"`
	Instagram *string `json:"instagram"`
	TwitterX  *string `json:"twitterX"`
	Facebook  *string `json:"facebook"`
	StreamURL *string `json:"streamUrl"`
	Discord   *string `json:"discord"`
	Public    bool    `json:"public"`
	// Null until the streamer agreed to publish their photo, bio and links.
	Consent    *consentJSON         `json:"consent"`
	CanConsent bool                 `json:"canConsent"`
	Onboarding []onboardingStepJSON `json:"onboarding"`
	Overlay    struct {
		HasSecret bool `json:"hasSecret"`
	} `json:"overlay"`
	// The streamer's own Twitch channel for the stream buttons: enabled
	// while the league has a Twitch app; login once connected.
	TwitchConnection struct {
		Enabled     bool    `json:"enabled"`
		Login       *string `json:"login"`
		ConnectedAt *string `json:"connectedAt"`
	} `json:"twitchConnection"`
	Paid bool `json:"paid"`
}

// streamerPhotoURL is /media/streamers/{slug} with the photo's content hash
// as ?v=, like team logos.
func streamerPhotoURL(slug string, photoPath *string) *string {
	if photoPath == nil {
		return nil
	}
	u := "/media/streamers/" + url.PathEscape(slug) + "?v=" + url.QueryEscape(logoVersion(*photoPath))
	return &u
}

func (a *API) writeStreamerProfile(w http.ResponseWriter, r *http.Request, id int64) error {
	st, err := a.store.StreamerByID(r.Context(), id)
	if err != nil {
		return streamerError(err)
	}
	ticked, err := a.store.StreamerOnboarding(r.Context(), id)
	if err != nil {
		return err
	}
	out := streamerProfileJSON{
		ID: st.ID, Slug: st.Slug, Name: st.Name, Bio: st.Bio, PhotoURL: streamerPhotoURL(st.Slug, st.PhotoPath), Twitch: st.Twitch,
		YouTube: st.YouTube, Instagram: st.Instagram, TwitterX: st.TwitterX, Facebook: st.Facebook, StreamURL: st.StreamURL,
		Discord: st.Discord, Public: st.Public, Onboarding: make([]onboardingStepJSON, len(store.StreamerSteps)),
	}
	if st.ConsentAt != nil {
		out.Consent = &consentJSON{At: *st.ConsentAt}
	}
	out.CanConsent = ownsStreamer(r, st)
	out.Overlay.HasSecret = st.HasOverlay
	out.TwitchConnection.Enabled = a.twitchEnabled(r.Context())
	if tw, err := a.store.StreamerTwitch(r.Context(), id); err == nil {
		out.TwitchConnection.Login, out.TwitchConnection.ConnectedAt = &tw.Login, &tw.ConnectedAt
	} else if !errors.Is(err, store.ErrNoTwitch) {
		return err
	}
	switch _, err := a.store.StreamerCompensation(r.Context(), id); {
	case err == nil, errors.Is(err, store.ErrNoCurrentSeason):
		out.Paid = true
	case !errors.Is(err, store.ErrStreamsUnpaid):
		return err
	}
	for i, step := range store.StreamerSteps {
		s := onboardingStepJSON{Step: step, Manual: slices.Contains(store.StreamerManualSteps, step)}
		if at, ok := ticked[step]; ok && s.Manual {
			s.Done, s.DoneAt = true, &at
		} else if !s.Manual {
			s.Done = store.StreamerStepDone(st, step)
		}
		out.Onboarding[i] = s
	}
	writeJSON(w, out)
	return nil
}

func ownsStreamer(r *http.Request, st store.Streamer) bool {
	return st.AccountID != nil && *st.AccountID == accountFrom(r).ID
}

func (a *API) streamerConsent(w http.ResponseWriter, r *http.Request) error {
	st, err := a.currentStreamer(r)
	if err != nil {
		return err
	}
	consent, err := decodeConsent(r)
	if err != nil {
		return err
	}
	if consent && !ownsStreamer(r, st) {
		return errNotOwnConsent
	}
	if err := a.store.SetStreamerConsent(r.Context(), st.ID, consent, &accountFrom(r).ID, a.now()); err != nil {
		return streamerError(err)
	}
	return a.writeStreamerProfile(w, r, st.ID)
}

func (a *API) streamerMe(w http.ResponseWriter, r *http.Request) error {
	st, err := a.currentStreamer(r)
	if err != nil {
		return err
	}
	return a.writeStreamerProfile(w, r, st.ID)
}

const (
	maxStreamerName = 100
	maxStreamerBio  = 1000
	maxStreamerLink = 300
	maxDiscordName  = 100
)

type streamerProfileRequest struct {
	Name      string  `json:"name"`
	Bio       *string `json:"bio"`
	Twitch    *string `json:"twitch"`
	YouTube   *string `json:"youtube"`
	Instagram *string `json:"instagram"`
	TwitterX  *string `json:"twitterX"`
	Facebook  *string `json:"facebook"`
	StreamURL *string `json:"streamUrl"`
	Discord   *string `json:"discord"`
	Public    *bool   `json:"public"`
}

// profile checks the request; a missing public keeps was.
func (req streamerProfileRequest) profile(was bool) (store.StreamerProfile, error) {
	p := store.StreamerProfile{
		Name: strings.TrimSpace(req.Name), Bio: optionalText(req.Bio), Twitch: optionalText(req.Twitch), YouTube: optionalText(req.YouTube),
		Instagram: optionalText(req.Instagram), TwitterX: optionalText(req.TwitterX), Facebook: optionalText(req.Facebook),
		StreamURL: optionalText(req.StreamURL), Discord: optionalText(req.Discord), Public: was,
	}
	if req.Public != nil {
		p.Public = *req.Public
	}
	switch {
	case p.Name == "":
		return p, BadRequest("Bitte gib einen Namen an.").On("name")
	case tooLong(&p.Name, maxStreamerName):
		return p, BadRequest("Der Name ist zu lang (höchstens " + strconv.Itoa(maxStreamerName) + " Zeichen).").On("name")
	case tooLong(p.Bio, maxStreamerBio):
		return p, BadRequest("Der Text ist zu lang (höchstens " + strconv.Itoa(maxStreamerBio) + " Zeichen).").On("bio")
	case tooLong(p.Discord, maxDiscordName):
		return p, BadRequest("Der Discord-Name ist zu lang (höchstens " + strconv.Itoa(maxDiscordName) + " Zeichen).").On("discord")
	}
	return p, checkLinks(maxStreamerLink, []linkField{
		{p.Twitch, "twitch", "Twitch"}, {p.YouTube, "youtube", "YouTube"}, {p.Instagram, "instagram", "Instagram"},
		{p.TwitterX, "twitterX", "X"}, {p.Facebook, "facebook", "Facebook"}, {p.StreamURL, "streamUrl", "Stream"},
	})
}

func (a *API) streamerSaveProfile(w http.ResponseWriter, r *http.Request) error {
	st, err := a.currentStreamer(r)
	if err != nil {
		return err
	}
	var req streamerProfileRequest
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	p, err := req.profile(st.Public)
	if err != nil {
		return err
	}
	if err := a.store.UpdateStreamer(r.Context(), st.ID, p, &accountFrom(r).ID); err != nil {
		return streamerError(err)
	}
	return a.writeStreamerProfile(w, r, st.ID)
}

const streamerPhotoDir = "uploads/streamers"

func (a *API) saveStreamerPhoto(r *http.Request, id int64) error {
	if a.dataDir == "" {
		return &Error{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "Uploads sind nicht eingerichtet."}
	}
	rel, err := a.saveImage(r, streamerPhotoDir, fmt.Sprintf("photo upload for streamer %d", id))
	if err != nil {
		return err
	}
	return streamerError(a.store.SetStreamerPhoto(r.Context(), id, &rel, &accountFrom(r).ID))
}

func (a *API) streamerUploadPhoto(w http.ResponseWriter, r *http.Request) error {
	st, err := a.currentStreamer(r)
	if err != nil {
		return err
	}
	if err := a.saveStreamerPhoto(r, st.ID); err != nil {
		return err
	}
	return a.writeStreamerProfile(w, r, st.ID)
}

func (a *API) streamerDeletePhoto(w http.ResponseWriter, r *http.Request) error {
	st, err := a.currentStreamer(r)
	if err != nil {
		return err
	}
	if err := a.store.SetStreamerPhoto(r.Context(), st.ID, nil, &accountFrom(r).ID); err != nil {
		return streamerError(err)
	}
	return a.writeStreamerProfile(w, r, st.ID)
}

func doneRequest(r *http.Request) (bool, error) {
	var req struct {
		Done *bool `json:"done"`
	}
	if err := decodeBody(r, &req); err != nil {
		return false, err
	}
	if req.Done == nil {
		return false, BadRequest("Es fehlt, ob der Schritt erledigt ist.").On("done")
	}
	return *req.Done, nil
}

func (a *API) streamerOnboarding(w http.ResponseWriter, r *http.Request) error {
	step := r.PathValue("step")
	if !slices.Contains(store.StreamerSteps, step) {
		return NotFound("Diesen Schritt gibt es nicht.")
	}
	st, err := a.currentStreamer(r)
	if err != nil {
		return err
	}
	if step == "call" && !accountFrom(r).HasRole("admin") {
		return Forbidden("Das Gespräch mit der Ligaleitung hakt die Ligaleitung ab.")
	}
	done, err := doneRequest(r)
	if err != nil {
		return err
	}
	err = a.store.SetStreamerStep(r.Context(), st.ID, step, done, &accountFrom(r).ID, a.now())
	if errors.Is(err, store.ErrNotManualStep) {
		return BadRequest("Diesen Schritt hakst du nicht selbst ab. Er ergibt sich aus deinem Profil.")
	}
	if err != nil {
		return streamerError(err)
	}
	return a.writeStreamerProfile(w, r, st.ID)
}

func (a *API) streamerSlots(w http.ResponseWriter, r *http.Request) error {
	st, err := a.currentStreamer(r)
	if err != nil {
		return err
	}
	slots, err := a.store.StreamerSlots(r.Context(), st.ID, a.now())
	if err != nil {
		return err
	}
	writeJSON(w, toSlots(slots))
	return nil
}

func (a *API) streamerCreateSlot(w http.ResponseWriter, r *http.Request) error {
	st, err := a.currentStreamer(r)
	if err != nil {
		return err
	}
	start, end, note, err := slotRequest(r)
	if err != nil {
		return err
	}
	if err := a.store.CreateStreamerSlot(r.Context(), st.ID, start, end, note, a.now()); err != nil {
		return streamerError(err)
	}
	return a.streamerSlots(w, r)
}

func (a *API) streamerDeleteSlot(w http.ResponseWriter, r *http.Request) error {
	st, err := a.currentStreamer(r)
	if err != nil {
		return err
	}
	id, err := pathID(r, "id", "Zeitfenster nicht gefunden.")
	if err != nil {
		return err
	}
	if err := a.store.DeleteStreamerSlot(r.Context(), st.ID, id); err != nil {
		return streamerError(err)
	}
	return a.streamerSlots(w, r)
}

type seasonRefJSON struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type compensationJSON struct {
	Season    *seasonRefJSON `json:"season"`
	RateCents int            `json:"rateCents"`
	Streams   int            `json:"streams"`
	DueCents  int            `json:"dueCents"`
	PaidCents int            `json:"paidCents"`
	PaidAt    *string        `json:"paidAt"`
}

func (a *API) streamerCompensation(w http.ResponseWriter, r *http.Request) error {
	st, err := a.currentStreamer(r)
	if err != nil {
		return err
	}
	c, err := a.store.StreamerCompensation(r.Context(), st.ID)
	if errors.Is(err, store.ErrNoCurrentSeason) || errors.Is(err, store.ErrStreamsUnpaid) {
		writeJSON(w, compensationJSON{})
		return nil
	}
	if err != nil {
		return err
	}
	writeJSON(w, compensationJSON{&seasonRefJSON{c.SeasonID, c.SeasonName}, c.RateCents, c.Streams, c.DueCents(), c.PaidCents, c.PaidAt})
	return nil
}

func (a *API) overlayURL(kind, secret string) string {
	return strings.TrimSuffix(a.publicURL, "/") + "/overlay/" + kind + "#" + secret
}

func (a *API) streamerOverlaySecret(w http.ResponseWriter, r *http.Request) error {
	st, err := a.currentStreamer(r)
	if err != nil {
		return err
	}
	secret, err := a.store.RotateOverlaySecret(r.Context(), st.ID)
	if err != nil {
		return streamerError(err)
	}
	writeJSON(w, struct {
		Secret string            `json:"secret"`
		URLs   map[string]string `json:"urls"`
	}{secret, map[string]string{
		"scoreboard": a.overlayURL("scoreboard", secret), "decks": a.overlayURL("decks", secret), "lore": a.overlayURL("lore", secret),
		"timer": a.overlayURL("timer", secret), "timerNumber": a.overlayURL("timer-zahl", secret),
	}})
	return nil
}
