package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"inkwell/internal/league"
	"inkwell/internal/store"
)

// The admin's teams page (/admin/teams): every team with its details and logo,
// and which division it plays in the season shown. Logos are served from
// /media/teams/{slug}.

func (a *API) routeAdminTeams(admin func(handlerFunc) http.Handler) {
	a.mux.Handle("GET /api/admin/teams", admin(a.adminTeams))
	a.mux.Handle("POST /api/admin/teams", admin(a.mutation(a.adminCreateTeam)))
	a.mux.Handle("POST /api/admin/teams/{id}", admin(a.mutation(a.adminUpdateTeam)))
	a.mux.Handle("POST /api/admin/teams/{id}/delete", admin(a.mutation(a.adminDeleteTeam)))
	a.mux.Handle("POST /api/admin/teams/{id}/logo", admin(a.upload(a.adminUploadLogo)))
	a.mux.Handle("POST /api/admin/teams/{id}/logo/delete", admin(a.mutation(a.adminDeleteLogo)))
	a.mux.Handle("POST /api/admin/teams/{id}/seasons/{season}", admin(a.mutation(a.adminSetEntry)))
	a.mux.Handle("POST /api/admin/teams/{id}/seasons/{season}/delete", admin(a.mutation(a.adminRemoveEntry)))
	a.mux.Handle("GET /media/teams/{slug}", handlerFunc(a.teamLogo))
	a.mux.Handle("GET /api/public/logos", a.cached(handlerFunc(a.teamLogos)))
}

const (
	maxTeamName  = 60
	maxTeamSlug  = 60
	maxTeamShort = 8
	maxFounded   = 20
	maxDiscord   = 200
	maxTeamLink  = 300
	minLogoScale = 0.25
	maxLogoScale = 4
	maxSortOrder = 999
	maxDivision  = 10
	logoDir      = "uploads/teams"
)

var teamSlug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

type adminTeamJSON struct {
	ID        int64   `json:"id"`
	Slug      string  `json:"slug"`
	Name      string  `json:"name"`
	Short     *string `json:"short"`
	Founded   *string `json:"founded"`
	Discord   *string `json:"discord"`
	LogoScale float64 `json:"logoScale"`
	Active    bool    `json:"active"`
	SortOrder int     `json:"sortOrder"`
	// The logo's file name, which changes with the file; null without a logo.
	Logo     *string `json:"logo"`
	Imported bool    `json:"imported"`
	// Seasons the team plays; one that plays none can be deleted.
	Seasons int `json:"seasons"`
	// The team's place in the season shown; null if it doesn't play it.
	Entry *teamEntryJSON `json:"entry"`
	// In the season shown; an entry without either can be removed, and one
	// without matches can change division.
	Players  int `json:"players"`
	Matches  int `json:"matches"`
	Managers int `json:"managers"`
	teamLinksJSON
	// Null until one of the team's managers agreed to publish its links,
	// Discord and player photos.
	Consent *consentJSON `json:"consent"`
}

type teamLinksJSON struct {
	Homepage  *string `json:"homepage"`
	Instagram *string `json:"instagram"`
	Twitch    *string `json:"twitch"`
	YouTube   *string `json:"youtube"`
	TwitterX  *string `json:"twitterX"`
}

func (l teamLinksJSON) links() store.TeamLinks {
	return store.TeamLinks{Homepage: optionalText(l.Homepage), Instagram: optionalText(l.Instagram), Twitch: optionalText(l.Twitch),
		YouTube: optionalText(l.YouTube), TwitterX: optionalText(l.TwitterX)}
}

func toTeamLinksJSON(l store.TeamLinks) teamLinksJSON {
	return teamLinksJSON{l.Homepage, l.Instagram, l.Twitch, l.YouTube, l.TwitterX}
}

type consentJSON struct {
	At string  `json:"at"`
	By *string `json:"by"`
}

type teamEntryJSON struct {
	Division  int  `json:"division"`
	Qualifier bool `json:"qualifier"`
}

func toAdminTeam(t store.TeamAdmin) adminTeamJSON {
	out := adminTeamJSON{
		ID: t.ID, Slug: t.Slug, Name: t.Name, Short: t.Short, Founded: t.Founded, Discord: t.Discord,
		LogoScale: t.LogoScale, Active: t.Active, SortOrder: t.SortOrder, Imported: t.Imported,
		Seasons: t.Seasons, Players: t.Players, Matches: t.Matches, Managers: t.Managers, teamLinksJSON: toTeamLinksJSON(t.TeamLinks),
	}
	if c := t.Consent; c != nil {
		out.Consent = &consentJSON{c.At, c.ByName}
		if c.ByName == nil {
			out.Consent.By = c.ByEmail
		}
	}
	if t.LogoPath != nil {
		name := path.Base(*t.LogoPath)
		out.Logo = &name
	}
	if t.Entry != nil {
		out.Entry = &teamEntryJSON{t.Entry.Division, t.Entry.IsQualifier}
	}
	return out
}

type adminTeamsResponse struct {
	// The season shown: ?season=, else the current one, else the newest.
	// Null only while there is no season at all.
	Season  *store.Season   `json:"season"`
	Seasons []store.Season  `json:"seasons"`
	Teams   []adminTeamJSON `json:"teams"`
	// The season keeps its rosters in /admin/kader, not /admin/spieler.
	DACH bool `json:"dach2027"`
}

// adminSeason picks the season an admin page shows: ?season=, else the
// current one, else the newest; nil while there is none.
func adminSeason(r *http.Request, seasons []store.Season) (*store.Season, error) {
	if q := r.URL.Query().Get("season"); q != "" {
		id, _ := strconv.ParseInt(q, 10, 64)
		for i := range seasons {
			if seasons[i].ID == id {
				return &seasons[i], nil
			}
		}
		return nil, NotFound("Keine solche Saison.")
	}
	var pick *store.Season
	for i := range seasons {
		if pick == nil || seasons[i].Current {
			pick = &seasons[i]
		}
		if seasons[i].Current {
			break
		}
	}
	return pick, nil
}

func (a *API) adminTeams(w http.ResponseWriter, r *http.Request) error {
	seasons, err := a.store.Seasons(r.Context())
	if err != nil {
		return err
	}
	season, err := adminSeason(r, seasons)
	if err != nil {
		return err
	}
	var seasonID int64
	if season != nil {
		seasonID = season.ID
	}
	list, err := a.store.TeamsAdmin(r.Context(), seasonID)
	if err != nil {
		return err
	}
	resp := adminTeamsResponse{Season: season, Seasons: seasons, Teams: make([]adminTeamJSON, len(list))}
	if season != nil {
		format, err := a.store.SeasonCompetitionFormat(r.Context(), seasonID)
		if err != nil {
			return err
		}
		resp.DACH = format == league.FormatDACH2027
	}
	for i, t := range list {
		resp.Teams[i] = toAdminTeam(t)
	}
	writeJSON(w, resp)
	return nil
}

// teamRequest is the body of a create or update. Name, slug, scale, active and
// sort order are required, so an update can't reset one by leaving it out;
// an empty or missing text clears it.
type teamRequest struct {
	Slug      *string  `json:"slug"`
	Name      *string  `json:"name"`
	Short     *string  `json:"short"`
	Founded   *string  `json:"founded"`
	Discord   *string  `json:"discord"`
	LogoScale *float64 `json:"logoScale"`
	Active    *bool    `json:"active"`
	SortOrder *int     `json:"sortOrder"`
	teamLinksJSON
}

func optionalText(p *string) *string {
	if p == nil {
		return nil
	}
	if s := strings.TrimSpace(*p); s != "" {
		return &s
	}
	return nil
}

func tooLong(p *string, n int) bool { return p != nil && utf8.RuneCountInString(*p) > n }

// oneLine trims s and collapses its runs of whitespace, line breaks too, to single spaces.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func (req teamRequest) settings() (store.TeamSettings, error) {
	if req.Slug == nil || req.Name == nil || req.LogoScale == nil || req.Active == nil || req.SortOrder == nil {
		return store.TeamSettings{}, BadRequest("Es fehlen Angaben zum Team.")
	}
	t := store.TeamSettings{
		Slug: strings.TrimSpace(*req.Slug), Name: strings.TrimSpace(*req.Name),
		Short: optionalText(req.Short), Founded: optionalText(req.Founded), Discord: optionalText(req.Discord),
		LogoScale: *req.LogoScale, Active: *req.Active, SortOrder: *req.SortOrder, TeamLinks: req.links(),
	}
	switch {
	case t.Name == "":
		return t, BadRequest("Bitte gib dem Team einen Namen.").On("name")
	case tooLong(&t.Name, maxTeamName):
		return t, BadRequest("Der Name ist zu lang (höchstens " + strconv.Itoa(maxTeamName) + " Zeichen).").On("name")
	case len(t.Slug) > maxTeamSlug || !teamSlug.MatchString(t.Slug):
		return t, BadRequest("Die Adresse besteht aus Kleinbuchstaben, Ziffern und einzelnen Bindestrichen (höchstens " + strconv.Itoa(maxTeamSlug) + " Zeichen).").On("slug")
	case tooLong(t.Short, maxTeamShort):
		return t, BadRequest("Das Kürzel hat höchstens " + strconv.Itoa(maxTeamShort) + " Zeichen.").On("short")
	}
	if err := checkTeamProfile(t.Founded, t.Discord, t.TeamLinks); err != nil {
		return t, err
	}
	switch {
	case t.LogoScale < minLogoScale || t.LogoScale > maxLogoScale:
		return t, BadRequest("Die Logo-Größe muss zwischen 0,25 und 4 liegen.").On("logoScale")
	case t.SortOrder < -maxSortOrder || t.SortOrder > maxSortOrder:
		return t, BadRequest("Die Reihenfolge muss zwischen -" + strconv.Itoa(maxSortOrder) + " und " + strconv.Itoa(maxSortOrder) + " liegen.").On("sortOrder")
	}
	return t, nil
}

// checkTeamProfile checks what a team's managers may change too.
func checkTeamProfile(founded, discord *string, links store.TeamLinks) error {
	switch {
	case tooLong(founded, maxFounded):
		return BadRequest("Die Angabe zur Gründung hat höchstens " + strconv.Itoa(maxFounded) + " Zeichen.").On("founded")
	case discord != nil && !isHTTPS(*discord, maxDiscord):
		return BadRequest("Der Discord-Link muss eine https-Adresse sein (höchstens " + strconv.Itoa(maxDiscord) + " Zeichen).").On("discord")
	}
	return checkLinks(maxTeamLink, []linkField{{links.Homepage, "homepage", "Homepage"}, {links.Instagram, "instagram", "Instagram"},
		{links.Twitch, "twitch", "Twitch"}, {links.YouTube, "youtube", "YouTube"}, {links.TwitterX, "twitterX", "X"}})
}

type linkField struct {
	v            *string
	field, label string
}

// checkLinks answers the first link that isn't an https URL of at most n bytes.
func checkLinks(n int, links []linkField) error {
	for _, l := range links {
		if l.v != nil && !isHTTPS(*l.v, n) {
			return BadRequest(fmt.Sprintf("Der %s-Link muss eine https-Adresse sein (höchstens %d Zeichen).", l.label, n)).On(l.field)
		}
	}
	return nil
}

func isHTTPS(s string, n int) bool {
	if len(s) > n {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
}

const seasonTeamsPublishedMessage = "Die Teams dieser Saison stammen aus einem veröffentlichten Saisonübergang und bleiben, wie sie sind."

func teamError(err error) error {
	switch {
	case errors.Is(err, store.ErrNoTeam):
		return NotFound("Kein solches Team.")
	case errors.Is(err, store.ErrTeamSlugTaken):
		return Conflict("Ein anderes Team hat schon diese Adresse.").On("slug")
	case errors.Is(err, store.ErrTeamNameTaken):
		return Conflict("Ein anderes Team heißt schon so.").On("name")
	case errors.Is(err, store.ErrTeamInUse):
		return Conflict("Das Team spielt in einer Saison mit. Es bleibt.")
	case errors.Is(err, store.ErrTeamInTransition):
		return Conflict("Das Team steht in einem Saisonübergang: in der eingefrorenen Tabelle, der Quali-Platzierung oder einer Relegation. Es bleibt.")
	case errors.Is(err, store.ErrSeasonTeamsPublished):
		return Conflict(seasonTeamsPublishedMessage)
	case errors.Is(err, store.ErrNoEntry):
		return NotFound("Das Team spielt in dieser Saison nicht mit.")
	case errors.Is(err, store.ErrEntryInUse):
		return Conflict("Das Team hat in dieser Saison schon Spieler oder Spiele. Es bleibt dabei.")
	case errors.Is(err, store.ErrEntryManagerConflict):
		return entryManagerConflict(err)
	case errors.Is(err, store.ErrDivisionInUse):
		return Conflict("Das Team hat in dieser Saison schon Spiele. Seine Spielklasse bleibt.")
	}
	return seasonError(err)
}

func pathID(r *http.Request, name, missing string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil {
		return 0, NotFound(missing)
	}
	return id, nil
}

func pathTeam(r *http.Request) (int64, error) { return pathID(r, "id", "Kein solches Team.") }

// writeAdminTeam answers with the team as listed for a season (0: none).
func (a *API) writeAdminTeam(w http.ResponseWriter, r *http.Request, id, seasonID int64) error {
	t, err := a.store.TeamAdmin(r.Context(), id, seasonID)
	if err != nil {
		return teamError(err)
	}
	writeJSON(w, toAdminTeam(t))
	return nil
}

func (a *API) adminCreateTeam(w http.ResponseWriter, r *http.Request) error {
	var req teamRequest
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	t, err := req.settings()
	if err != nil {
		return err
	}
	id, err := a.store.CreateTeam(r.Context(), t, &accountFrom(r).ID)
	if err != nil {
		return teamError(err)
	}
	return a.writeAdminTeam(w, r, id, 0)
}

func (a *API) adminUpdateTeam(w http.ResponseWriter, r *http.Request) error {
	id, err := pathTeam(r)
	if err != nil {
		return err
	}
	var req teamRequest
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	t, err := req.settings()
	if err != nil {
		return err
	}
	if err := a.store.UpdateTeam(r.Context(), id, t, &accountFrom(r).ID); err != nil {
		return teamError(err)
	}
	return a.writeAdminTeam(w, r, id, 0)
}

func (a *API) adminDeleteTeam(w http.ResponseWriter, r *http.Request) error {
	id, err := pathTeam(r)
	if err != nil {
		return err
	}
	if err := a.store.DeleteTeam(r.Context(), id, &accountFrom(r).ID); err != nil {
		return teamError(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *API) adminSetEntry(w http.ResponseWriter, r *http.Request) error {
	id, err := pathTeam(r)
	if err != nil {
		return err
	}
	season, err := pathID(r, "season", "Keine solche Saison.")
	if err != nil {
		return err
	}
	var req struct {
		Division  *int  `json:"division"`
		Qualifier *bool `json:"qualifier"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	switch {
	case req.Division == nil || req.Qualifier == nil:
		return BadRequest("Es fehlen Angaben zur Spielklasse.")
	case *req.Division < 1 || *req.Division > maxDivision:
		return BadRequest("Die Spielklasse muss zwischen 1 und " + strconv.Itoa(maxDivision) + " liegen.").On("division")
	}
	e := store.TeamEntry{Division: *req.Division, IsQualifier: *req.Qualifier}
	if err := a.store.SetTeamEntry(r.Context(), id, season, e, &accountFrom(r).ID); err != nil {
		return teamError(err)
	}
	return a.writeAdminTeam(w, r, id, season)
}

func (a *API) adminRemoveEntry(w http.ResponseWriter, r *http.Request) error {
	id, err := pathTeam(r)
	if err != nil {
		return err
	}
	season, err := pathID(r, "season", "Keine solche Saison.")
	if err != nil {
		return err
	}
	if err := a.store.RemoveTeamEntry(r.Context(), id, season, &accountFrom(r).ID); err != nil {
		return teamError(err)
	}
	return a.writeAdminTeam(w, r, id, season)
}

func (a *API) saveLogo(r *http.Request, id int64) (string, error) {
	if a.dataDir == "" {
		return "", &Error{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "Uploads sind nicht eingerichtet."}
	}
	if _, err := a.store.TeamAdmin(r.Context(), id, 0); err != nil {
		return "", teamError(err)
	}
	return a.saveImage(r, logoDir, fmt.Sprintf("logo upload for team %d", id))
}

func (a *API) adminUploadLogo(w http.ResponseWriter, r *http.Request) error {
	id, err := pathTeam(r)
	if err != nil {
		return err
	}
	rel, err := a.saveLogo(r, id)
	if err != nil {
		return err
	}
	if err := a.store.SetTeamLogo(r.Context(), id, &rel, &accountFrom(r).ID); err != nil {
		return teamError(err)
	}
	return a.writeAdminTeam(w, r, id, 0)
}

func (a *API) adminDeleteLogo(w http.ResponseWriter, r *http.Request) error {
	id, err := pathTeam(r)
	if err != nil {
		return err
	}
	if err := a.store.SetTeamLogo(r.Context(), id, nil, &accountFrom(r).ID); err != nil {
		return teamError(err)
	}
	return a.writeAdminTeam(w, r, id, 0)
}

// logoVersion is a stored logo's content hash, which pages add to
// /media/teams/{slug} as ?v= so a new logo loads at once.
func logoVersion(rel string) string {
	name := path.Base(rel)
	return strings.TrimSuffix(name, path.Ext(name))
}

func teamLogoURL(slug string, logoPath *string) *string {
	if logoPath == nil {
		return nil
	}
	u := "/media/teams/" + url.PathEscape(slug) + "?v=" + url.QueryEscape(logoVersion(*logoPath))
	return &u
}

// teamLogo serves GET /media/teams/{slug}. The file name is a content hash,
// so it is the ETag; pages add it as ?v= to load a new logo at once.
func (a *API) teamLogo(w http.ResponseWriter, r *http.Request) error {
	rel, ok, err := a.store.TeamLogo(r.Context(), r.PathValue("slug"))
	if err != nil {
		return err
	}
	full := ""
	if ok {
		full = a.storedFile(logoDir, rel)
	}
	if full == "" {
		http.NotFound(w, r)
		return nil
	}
	return serveFile(w, r, full, rel, "public, max-age=300")
}

// teamLogos is GET /api/public/logos: each team with a logo, by slug, and the
// logo's version, which a page adds to /media/teams/{slug} as ?v=, and in
// scales the logo scale of those not at 1. Pages look a team's logo up here
// instead of every answer carrying it.
func (a *API) teamLogos(w http.ResponseWriter, r *http.Request) error {
	logos, err := a.store.TeamLogos(r.Context())
	if err != nil {
		return err
	}
	out, scales := make(map[string]string, len(logos)), map[string]float64{}
	for slug, l := range logos {
		out[slug] = logoVersion(l.Path)
		if l.Scale != 1 {
			scales[slug] = l.Scale
		}
	}
	writeJSON(w, map[string]any{"teams": out, "scales": scales})
	return nil
}
