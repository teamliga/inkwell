package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"inkwell/internal/decks"
	"inkwell/internal/league"
	"inkwell/internal/store"
)

// The admin's seasons page (/admin/saisons): every season with its rules and
// ELO settings, new seasons, which one is current, and deleting a season that
// nothing belongs to yet.

func (a *API) routeAdminSeasons(admin func(handlerFunc) http.Handler) {
	a.mux.Handle("GET /api/admin/seasons", admin(a.adminSeasons))
	a.mux.Handle("POST /api/admin/seasons", admin(a.mutation(a.adminCreateSeason)))
	a.mux.Handle("POST /api/admin/seasons/{id}", admin(a.mutation(a.adminUpdateSeason)))
	a.mux.Handle("POST /api/admin/seasons/{id}/current", admin(a.mutation(a.adminCurrentSeason)))
	a.mux.Handle("POST /api/admin/seasons/{id}/format", admin(a.mutation(a.adminSeasonFormat)))
	a.mux.Handle("POST /api/admin/seasons/{id}/competition", admin(a.mutation(a.adminSeasonCompetition)))
	a.mux.Handle("GET /api/admin/seasons/{id}/calendar", admin(a.adminSeasonCalendar))
	a.mux.Handle("POST /api/admin/seasons/{id}/calendar", admin(a.mutation(a.adminLayOutCalendar)))
	a.mux.Handle("POST /api/admin/seasons/{id}/delete", admin(a.mutation(a.adminDeleteSeason)))
}

// Bounds of the settings. The schema checks less (start and K above 0, one or
// two direct moves); these keep a typo from turning the table upside down.
const (
	maxSeasonName       = 60
	maxPlayoffDivisions = 10
	maxStartElo         = 5000
	maxKFactor          = 200
)

type adminSeasonJSON struct {
	ID                  int64  `json:"id"`
	Name                string `json:"name"`
	StartsOn            string `json:"startsOn"`
	Current             bool   `json:"current"`
	PlayoffDivisions    int    `json:"playoffDivisions"`
	DirectMoves         int    `json:"directMoves"`
	StartElo            int    `json:"startElo"`
	KFactor             int    `json:"kFactor"`
	EloIncludesPlayoffs bool   `json:"eloIncludesPlayoffs"`
	// How many matches managers may put on one day; 0 is no limit.
	MatchesPerDay int `json:"matchesPerDay"`
	// Imported from the original site; a later import run updates its settings
	// until an admin changes them.
	Imported bool           `json:"imported"`
	Format   deckFormatJSON `json:"format"`
	// The competition format new matches and tournaments are played under:
	// "legacy" (Regelwerk S2/S3) or "dach2027" (Ligakonzept 2027).
	CompetitionFormat string `json:"competitionFormat"`
	Counts            struct {
		Teams     int `json:"teams"`
		Matchdays int `json:"matchdays"`
		Matches   int `json:"matches"`
		News      int `json:"news"`
	} `json:"counts"`
}

func toAdminSeason(se store.SeasonAdmin) adminSeasonJSON {
	out := adminSeasonJSON{
		ID: se.ID, Name: se.Name, StartsOn: se.StartsOn, Current: se.Current,
		PlayoffDivisions: se.PlayoffDivisions, DirectMoves: se.DirectMoves,
		StartElo: se.StartElo, KFactor: se.KFactor, EloIncludesPlayoffs: se.EloIncludesPlayoffs,
		MatchesPerDay: se.MatchesPerDay, Imported: se.Imported, Format: toDeckFormat(se.Format),
		CompetitionFormat: competitionName(se.CompetitionFormat),
	}
	out.Counts.Teams, out.Counts.Matchdays, out.Counts.Matches, out.Counts.News = se.Teams, se.Matchdays, se.Matches, se.News
	return out
}

type cardSetJSON struct {
	Code       string  `json:"code"`
	Name       string  `json:"name"`
	ReleasedAt *string `json:"releasedAt"`
}

type adminSeasonsResponse struct {
	Seasons []adminSeasonJSON `json:"seasons"`
	// The synced card sets, newest first, for the format.
	Sets []cardSetJSON `json:"sets"`
}

func (a *API) adminSeasons(w http.ResponseWriter, r *http.Request) error {
	list, err := a.store.SeasonsAdmin(r.Context())
	if err != nil {
		return err
	}
	sets, err := a.store.Sets(r.Context())
	if err != nil {
		return err
	}
	out := adminSeasonsResponse{make([]adminSeasonJSON, len(list)), make([]cardSetJSON, len(sets))}
	for i, se := range list {
		out.Seasons[i] = toAdminSeason(se)
	}
	for i, st := range sets {
		out.Sets[i] = cardSetJSON{st.Code, st.Name, st.ReleasedAt}
	}
	writeJSON(w, out)
	return nil
}

// seasonRequest is the body of a create or update. Every setting is required,
// so an update can't reset one by leaving it out.
type seasonRequest struct {
	Name                *string `json:"name"`
	StartsOn            *string `json:"startsOn"`
	PlayoffDivisions    *int    `json:"playoffDivisions"`
	DirectMoves         *int    `json:"directMoves"`
	StartElo            *int    `json:"startElo"`
	KFactor             *int    `json:"kFactor"`
	EloIncludesPlayoffs *bool   `json:"eloIncludesPlayoffs"`
	// Optional, for older clients: left out, an update keeps it and a new season has no limit.
	MatchesPerDay *int `json:"matchesPerDay"`
	// Create only: make the new season the current one.
	Current bool `json:"current"`
	// Create only, optional ("legacy" if left out); later through /competition.
	CompetitionFormat *string `json:"competitionFormat"`
}

const maxMatchesPerDay = 20

func (req seasonRequest) settings() (store.SeasonSettings, error) {
	if req.Name == nil || req.StartsOn == nil || req.PlayoffDivisions == nil || req.DirectMoves == nil ||
		req.StartElo == nil || req.KFactor == nil || req.EloIncludesPlayoffs == nil {
		return store.SeasonSettings{}, BadRequest("Es fehlen Angaben zur Saison.")
	}
	se := store.SeasonSettings{
		Name: strings.TrimSpace(*req.Name), StartsOn: strings.TrimSpace(*req.StartsOn),
		PlayoffDivisions: *req.PlayoffDivisions, DirectMoves: *req.DirectMoves,
		StartElo: *req.StartElo, KFactor: *req.KFactor, EloIncludesPlayoffs: *req.EloIncludesPlayoffs,
		MatchesPerDay: store.KeepMatchesPerDay,
	}
	if req.MatchesPerDay != nil {
		se.MatchesPerDay = *req.MatchesPerDay
	}
	if req.CompetitionFormat != nil {
		f, err := league.ParseCompetitionFormat(*req.CompetitionFormat)
		if err != nil {
			return se, BadRequest("Dieses Saisonformat gibt es nicht.").On("competitionFormat")
		}
		se.CompetitionFormat = f
	}
	switch {
	case req.MatchesPerDay != nil && (se.MatchesPerDay < 0 || se.MatchesPerDay > maxMatchesPerDay):
		return se, BadRequest("Spiele pro Tag: 0 (keine Grenze) bis " + strconv.Itoa(maxMatchesPerDay) + ".").On("matchesPerDay")
	case se.Name == "":
		return se, BadRequest("Bitte gib der Saison einen Namen.").On("name")
	case utf8.RuneCountInString(se.Name) > maxSeasonName:
		return se, BadRequest("Der Name ist zu lang (höchstens " + strconv.Itoa(maxSeasonName) + " Zeichen).").On("name")
	case !isDay(se.StartsOn):
		return se, BadRequest("Bitte gib den Saisonstart als Datum an.").On("startsOn")
	case se.PlayoffDivisions < 0 || se.PlayoffDivisions > maxPlayoffDivisions:
		return se, BadRequest("Die Zahl der Divisionen mit Playoffs muss zwischen 0 und " + strconv.Itoa(maxPlayoffDivisions) + " liegen.").On("playoffDivisions")
	case se.DirectMoves != 1 && se.DirectMoves != 2:
		return se, BadRequest("Direkt auf- und absteigen können ein oder zwei Teams.").On("directMoves")
	case se.StartElo < 1 || se.StartElo > maxStartElo:
		return se, BadRequest("Der ELO-Startwert muss zwischen 1 und " + strconv.Itoa(maxStartElo) + " liegen.").On("startElo")
	case se.KFactor < 1 || se.KFactor > maxKFactor:
		return se, BadRequest("Der K-Faktor muss zwischen 1 und " + strconv.Itoa(maxKFactor) + " liegen.").On("kFactor")
	}
	return se, nil
}

func isDay(s string) bool {
	_, err := time.Parse(time.DateOnly, s)
	return err == nil
}

func seasonError(err error) error {
	switch {
	case errors.Is(err, store.ErrNoSeason):
		return NotFound("Keine solche Saison.")
	case errors.Is(err, store.ErrSeasonNameTaken):
		return Conflict("Eine andere Saison heißt schon so.").On("name")
	case errors.Is(err, store.ErrSeasonInUse):
		return Conflict("Zu dieser Saison gibt es schon Teams, Spieltage, Spiele oder News. Sie bleibt.")
	case errors.Is(err, store.ErrFormatPinned):
		return Conflict("In dieser Saison wurde schon gespielt. Ihr Format bleibt.").On("competitionFormat")
	}
	return err
}

func (a *API) writeAdminSeason(w http.ResponseWriter, r *http.Request, id int64) error {
	se, err := a.store.SeasonAdmin(r.Context(), id)
	if err != nil {
		return seasonError(err)
	}
	writeJSON(w, toAdminSeason(se))
	return nil
}

func pathSeason(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, NotFound("Keine solche Saison.")
	}
	return id, nil
}

func (a *API) adminCreateSeason(w http.ResponseWriter, r *http.Request) error {
	var req seasonRequest
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	se, err := req.settings()
	if err != nil {
		return err
	}
	id, err := a.store.CreateSeason(r.Context(), se, req.Current, &accountFrom(r).ID)
	if err != nil {
		return seasonError(err)
	}
	return a.writeAdminSeason(w, r, id)
}

func (a *API) adminUpdateSeason(w http.ResponseWriter, r *http.Request) error {
	id, err := pathSeason(r)
	if err != nil {
		return err
	}
	var req seasonRequest
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	se, err := req.settings()
	if err != nil {
		return err
	}
	if err := a.store.UpdateSeason(r.Context(), id, se, &accountFrom(r).ID); err != nil {
		return seasonError(err)
	}
	return a.writeAdminSeason(w, r, id)
}

func (a *API) adminCurrentSeason(w http.ResponseWriter, r *http.Request) error {
	id, err := pathSeason(r)
	if err != nil {
		return err
	}
	if err := a.store.SetCurrentSeason(r.Context(), id, &accountFrom(r).ID); err != nil {
		return seasonError(err)
	}
	return a.writeAdminSeason(w, r, id)
}

func (a *API) adminDeleteSeason(w http.ResponseWriter, r *http.Request) error {
	id, err := pathSeason(r)
	if err != nil {
		return err
	}
	if err := a.store.DeleteSeason(r.Context(), id, &accountFrom(r).ID); err != nil {
		return seasonError(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

const maxBannedCards = 100

// adminSeasonFormat sets the season's deck format: legalSets null for
// Lorcast's core format, else the legal set codes; bannedCards on top.
func (a *API) adminSeasonFormat(w http.ResponseWriter, r *http.Request) error {
	id, err := pathSeason(r)
	if err != nil {
		return err
	}
	var req struct {
		LegalSets   []string `json:"legalSets"`
		BannedCards []string `json:"bannedCards"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	if len(req.BannedCards) > maxBannedCards {
		return BadRequest("Höchstens " + strconv.Itoa(maxBannedCards) + " gebannte Karten.").On("bannedCards")
	}
	f := decks.Format{LegalSets: req.LegalSets}
	for _, name := range req.BannedCards {
		name = strings.TrimSpace(name)
		if name == "" {
			return BadRequest("Eine gebannte Karte hat keinen Namen.").On("bannedCards")
		}
		f.BannedCards = append(f.BannedCards, name)
	}
	if f.LegalSets != nil && len(f.LegalSets) == 0 {
		return BadRequest("Wähle mindestens ein Set oder das Kernformat.").On("legalSets")
	}
	var setErr *store.UnknownSetError
	var cardErr *store.UnknownCardError
	err = a.store.SetSeasonFormat(r.Context(), id, f, &accountFrom(r).ID)
	switch {
	case errors.As(err, &setErr):
		return BadRequest("Das Set „" + setErr.Code + "“ gibt es nicht.").On("legalSets")
	case errors.As(err, &cardErr):
		return BadRequest("Die Karte „" + cardErr.Name + "“ gibt es nicht. Schreib sie wie in Decklisten: „Name - Version“.").On("bannedCards")
	case err != nil:
		return seasonError(err)
	}
	return a.writeAdminSeason(w, r, id)
}

func competitionName(f league.CompetitionFormat) string {
	if f == league.FormatLegacy {
		return "legacy"
	}
	return string(f)
}

// adminSeasonCompetition switches a season's competition format while
// nothing of it was played yet; its matches and tournaments follow.
func (a *API) adminSeasonCompetition(w http.ResponseWriter, r *http.Request) error {
	id, err := pathSeason(r)
	if err != nil {
		return err
	}
	var req struct {
		Format string `json:"competitionFormat"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	f, err := league.ParseCompetitionFormat(req.Format)
	if err != nil || req.Format == "" {
		return BadRequest("Dieses Saisonformat gibt es nicht.").On("competitionFormat")
	}
	if err := a.store.SetCompetitionFormat(r.Context(), id, f, &accountFrom(r).ID); err != nil {
		return seasonError(err)
	}
	return a.writeAdminSeason(w, r, id)
}
