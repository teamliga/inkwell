package api

import (
	"errors"
	"net/http"
	"strconv"

	"inkwell/internal/store"
)

// The manager dashboard (/manager, Phase 3): a team's profile, logo, roster,
// matches and onboarding, for the accounts linked as its managers and for admins.

func (a *API) routeManager() {
	manager := func(h handlerFunc) http.Handler { return a.authed("manager", h) }
	a.mux.Handle("GET /api/manager/teams", manager(a.managerTeams))
	a.mux.Handle("GET /api/manager/team/{slug}", manager(a.managerTeam))
	a.mux.Handle("POST /api/manager/team/{slug}/profile", manager(a.mutation(a.managerProfile)))
	a.mux.Handle("POST /api/manager/team/{slug}/consent", manager(a.mutation(a.managerConsent)))
	a.mux.Handle("POST /api/manager/team/{slug}/logo", manager(a.upload(a.managerUploadLogo)))
	a.mux.Handle("POST /api/manager/team/{slug}/logo/delete", manager(a.mutation(a.managerDeleteLogo)))
	a.mux.Handle("POST /api/manager/team/{slug}/onboarding/{step}", manager(a.mutation(a.managerOnboarding)))
	a.routeManagerRoster(manager)
	a.routeManagerDACHRoster()
	a.routeManagerDACHDeputies()
	a.routeManagerDecks()
	a.routeManagerSchedule(manager)
	a.routeManagerSurveys(manager)
	a.routeManagerQuali(manager)
	a.routeManagerData(manager)
}

var (
	errTeamNotFound = NotFound("Team nicht gefunden.")
	// DSGVO consent comes from the data's owner, so an admin can't give it.
	errNotOwnConsent = Forbidden("Zustimmen kann nur, wen die Daten betreffen: die Manager des Teams oder der Streamer selbst.")
)

// managedTeam is the team in the path, if the account may manage it. A team
// it may not manage is answered like one that doesn't exist.
func (a *API) managedTeam(r *http.Request) (int64, error) {
	id, err := a.store.TeamID(r.Context(), r.PathValue("slug"))
	if errors.Is(err, store.ErrNoTeam) {
		return 0, errTeamNotFound
	}
	if err != nil {
		return 0, err
	}
	acc := accountFrom(r)
	if acc.HasRole("admin") {
		return id, nil
	}
	ok, err := a.store.ManagesTeam(r.Context(), acc.ID, id)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, errTeamNotFound
	}
	return id, nil
}

type managerTeamJSON struct {
	Slug    string  `json:"slug"`
	Name    string  `json:"name"`
	LogoURL *string `json:"logoUrl"`
}

func (a *API) managerTeams(w http.ResponseWriter, r *http.Request) error {
	acc := accountFrom(r)
	var teams []store.ManagedTeam
	var err error
	if acc.HasRole("admin") {
		teams, err = a.store.ManageableTeams(r.Context())
	} else {
		teams, err = a.store.ManagedTeams(r.Context(), acc.ID)
	}
	if err != nil {
		return err
	}
	out := make([]managerTeamJSON, len(teams))
	for i, t := range teams {
		out[i] = managerTeamJSON{t.Slug, t.Name, teamLogoURL(t.Slug, t.LogoPath)}
	}
	writeJSON(w, out)
	return nil
}

type managerProfileJSON struct {
	Slug      string  `json:"slug"`
	Name      string  `json:"name"`
	Short     *string `json:"short"`
	Discord   string  `json:"discord"`
	Founded   string  `json:"founded"`
	LogoURL   *string `json:"logoUrl"`
	LogoScale float64 `json:"logoScale"`
	Homepage  string  `json:"homepage"`
	Instagram string  `json:"instagram"`
	Twitch    string  `json:"twitch"`
	YouTube   string  `json:"youtube"`
	TwitterX  string  `json:"twitterX"`
	// Null until one of the team's managers agreed to publish the links,
	// Discord and the players' photos.
	Consent *consentJSON `json:"consent"`
	// Only the team's own managers agree; admins may only withdraw.
	CanConsent bool `json:"canConsent"`
}

type managerSeasonJSON struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type managerRosterJSON struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
	Role string `json:"role"`
}

type managerMatchJSON struct {
	ID           int64       `json:"id"`
	Stage        string      `json:"stage"`
	Matchday     *string     `json:"matchday"`
	ScheduledAt  *string     `json:"scheduledAt"`
	Opponent     teamRefJSON `json:"opponent"`
	IsA          bool        `json:"isA"`
	Published    bool        `json:"published"`
	HasResult    bool        `json:"hasResult"`
	ScoreFor     *int        `json:"scoreFor"`
	ScoreAgainst *int        `json:"scoreAgainst"`
	// "W", "D" or "L"; null while the result isn't out or its ruling is pending.
	Result    *string            `json:"result"`
	DecidedBy store.DachDecision `json:"decidedBy,omitempty"`
	// Who judges and streams it, and where to watch: the stream, and the
	// recording once there is one.
	Judge     *string `json:"judge"`
	Streamer  *string `json:"streamer"`
	StreamURL *string `json:"streamUrl"`
	VodURL    *string `json:"vodUrl"`
}

type onboardingStepJSON struct {
	Step   string  `json:"step"`
	Done   bool    `json:"done"`
	Manual bool    `json:"manual"`
	DoneAt *string `json:"doneAt"`
}

type managerDashboardJSON struct {
	Team       managerProfileJSON   `json:"team"`
	Season     *managerSeasonJSON   `json:"season"`
	Division   *int                 `json:"division"`
	Roster     []managerRosterJSON  `json:"roster"`
	Matches    []managerMatchJSON   `json:"matches"`
	Onboarding []onboardingStepJSON `json:"onboarding"`
	// The season is under the 2027 concept, whose divisions are called Liga 1 and Liga 2.
	DACH bool `json:"dach2027"`
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func toManagerMatch(m store.MatchSummary, teamSlug string) managerMatchJSON {
	isA := m.TeamA.Slug == teamSlug
	opp, scoreFor, scoreAgainst, side := m.TeamB, m.GamesA, m.GamesB, "a"
	if !isA {
		opp, scoreFor, scoreAgainst, side = m.TeamA, m.GamesB, m.GamesA, "b"
	}
	out := managerMatchJSON{
		ID: m.ID, Stage: m.Stage, ScheduledAt: m.ScheduledAt, Opponent: teamRefJSON{opp.Slug, opp.Name},
		IsA: isA, Published: m.Published, HasResult: m.HasResult,
	}
	if m.MatchdayNo != nil {
		md := "Spieltag " + strconv.Itoa(*m.MatchdayNo)
		out.Matchday = &md
	}
	if m.Final() {
		out.ScoreFor, out.ScoreAgainst = &scoreFor, &scoreAgainst
		out.Result, out.DecidedBy = resultFor(m, side), m.DecidedBy
	}
	return out
}

func (a *API) writeManagerTeam(w http.ResponseWriter, r *http.Request, id int64) error {
	d, err := a.store.ManagerDashboard(r.Context(), id)
	if errors.Is(err, store.ErrNoTeam) {
		return errTeamNotFound
	}
	if err != nil {
		return err
	}
	t := d.Team
	out := managerDashboardJSON{
		Team: managerProfileJSON{
			Slug: t.Slug, Name: t.Name, Short: t.Short, Discord: deref(t.Discord), Founded: deref(t.Founded),
			LogoURL: teamLogoURL(t.Slug, t.LogoPath), LogoScale: t.LogoScale, Homepage: deref(t.Homepage), Instagram: deref(t.Instagram),
			Twitch: deref(t.Twitch), YouTube: deref(t.YouTube), TwitterX: deref(t.TwitterX),
		},
		Division:   d.Division,
		Roster:     make([]managerRosterJSON, len(d.Roster)),
		Matches:    make([]managerMatchJSON, len(d.Matches)),
		Onboarding: make([]onboardingStepJSON, len(d.Onboarding)),
	}
	if c := t.Consent; c != nil {
		out.Team.Consent = &consentJSON{c.At, c.ByName}
	}
	if out.Team.CanConsent, err = a.store.ManagesTeam(r.Context(), accountFrom(r).ID, id); err != nil {
		return err
	}
	if d.Season != nil {
		out.Season = &managerSeasonJSON{d.Season.ID, d.Season.Name}
		out.DACH = d.Season.DACH
	}
	for i, p := range d.Roster {
		out.Roster[i] = managerRosterJSON{p.Slug, p.Name, p.Role}
	}
	var crew map[int64]store.MatchCrew
	if d.Season != nil {
		if crew, err = a.store.TeamMatchCrew(r.Context(), id, d.Season.ID); err != nil {
			return err
		}
	}
	for i, m := range d.Matches {
		out.Matches[i] = toManagerMatch(m, t.Slug)
		c := crew[m.ID]
		out.Matches[i].Judge, out.Matches[i].Streamer, out.Matches[i].StreamURL, out.Matches[i].VodURL = c.Judge, c.Streamer, c.StreamURL, c.VodURL
	}
	for i, st := range d.Onboarding {
		out.Onboarding[i] = onboardingStepJSON{st.Step, st.Done, st.Manual, st.DoneAt}
	}
	writeJSON(w, out)
	return nil
}

func (a *API) managerTeam(w http.ResponseWriter, r *http.Request) error {
	id, err := a.managedTeam(r)
	if err != nil {
		return err
	}
	return a.writeManagerTeam(w, r, id)
}

func (a *API) managerProfile(w http.ResponseWriter, r *http.Request) error {
	id, err := a.managedTeam(r)
	if err != nil {
		return err
	}
	var req struct {
		Discord *string `json:"discord"`
		Founded *string `json:"founded"`
		teamLinksJSON
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	discord, founded, links := optionalText(req.Discord), optionalText(req.Founded), req.links()
	if err := checkTeamProfile(founded, discord, links); err != nil {
		return err
	}
	if err := a.store.UpdateTeamProfile(r.Context(), id, discord, founded, links, &accountFrom(r).ID); err != nil {
		return teamError(err)
	}
	return a.writeManagerTeam(w, r, id)
}

func decodeConsent(r *http.Request) (bool, error) {
	var req struct {
		Consent *bool `json:"consent"`
	}
	if err := decodeBody(r, &req); err != nil {
		return false, err
	}
	if req.Consent == nil {
		return false, BadRequest("Es fehlt, ob du zustimmst.").On("consent")
	}
	return *req.Consent, nil
}

func (a *API) managerConsent(w http.ResponseWriter, r *http.Request) error {
	id, err := a.managedTeam(r)
	if err != nil {
		return err
	}
	consent, err := decodeConsent(r)
	if err != nil {
		return err
	}
	if consent {
		if own, err := a.store.ManagesTeam(r.Context(), accountFrom(r).ID, id); err != nil {
			return err
		} else if !own {
			return errNotOwnConsent
		}
	}
	if err := a.store.SetTeamConsent(r.Context(), id, consent, &accountFrom(r).ID, a.now()); err != nil {
		return teamError(err)
	}
	return a.writeManagerTeam(w, r, id)
}

func (a *API) managerUploadLogo(w http.ResponseWriter, r *http.Request) error {
	id, err := a.managedTeam(r)
	if err != nil {
		return err
	}
	rel, err := a.saveLogo(r, id)
	if err != nil {
		return err
	}
	if err := a.store.SetManagedTeamLogo(r.Context(), id, &rel, &accountFrom(r).ID); err != nil {
		return teamError(err)
	}
	return a.writeManagerTeam(w, r, id)
}

func (a *API) managerDeleteLogo(w http.ResponseWriter, r *http.Request) error {
	id, err := a.managedTeam(r)
	if err != nil {
		return err
	}
	if err := a.store.SetManagedTeamLogo(r.Context(), id, nil, &accountFrom(r).ID); err != nil {
		return teamError(err)
	}
	return a.writeManagerTeam(w, r, id)
}

func (a *API) managerOnboarding(w http.ResponseWriter, r *http.Request) error {
	id, err := a.managedTeam(r)
	if err != nil {
		return err
	}
	var req struct {
		Done *bool `json:"done"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	if req.Done == nil {
		return BadRequest("Es fehlt, ob der Schritt erledigt ist.").On("done")
	}
	err = a.store.SetOnboardingStep(r.Context(), id, r.PathValue("step"), *req.Done, &accountFrom(r).ID, a.now())
	if errors.Is(err, store.ErrNotManualStep) {
		return BadRequest("Diesen Schritt hakst du nicht selbst ab. Er ergibt sich aus den Angaben zum Team.")
	}
	if err != nil {
		return teamError(err)
	}
	return a.writeManagerTeam(w, r, id)
}
