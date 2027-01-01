package api

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"inkwell/internal/store"
)

// The admin's cost-share page (/admin/kostenbeteiligung): what each team is
// asked to contribute to the league's running costs in a season, and who has.
// Inkwell only keeps the status.

func (a *API) routeAdminCostShares(admin func(handlerFunc) http.Handler) {
	a.mux.Handle("GET /api/admin/cost-shares", admin(a.adminCostShares))
	a.mux.Handle("POST /api/admin/cost-shares/{season}", admin(a.mutation(a.adminSetCostShareAmount)))
	a.mux.Handle("POST /api/admin/cost-shares/{season}/{team}", admin(a.mutation(a.adminSetCostShare)))
}

const (
	maxCostShareCents = 1_000_000
	maxCostShareNote  = 500
)

type adminCostShareJSON struct {
	Team      managerTeamRefJSON `json:"team"`
	Division  int                `json:"division"`
	Status    string             `json:"status"`
	PaidOn    *string            `json:"paidOn"`
	Note      *string            `json:"note"`
	UpdatedAt *string            `json:"updatedAt"`
}

type managerTeamRefJSON struct {
	ID   int64  `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

func toAdminCostShare(c store.TeamCostShare) adminCostShareJSON {
	return adminCostShareJSON{managerTeamRefJSON{c.Team.ID, c.Team.Slug, c.Team.Name}, c.Division, c.Status, c.PaidOn, c.Note, c.UpdatedAt}
}

func (a *API) adminCostShares(w http.ResponseWriter, r *http.Request) error {
	seasons, err := a.store.Seasons(r.Context())
	if err != nil {
		return err
	}
	season, err := adminSeason(r, seasons)
	if err != nil {
		return err
	}
	out := struct {
		Season      *store.Season        `json:"season"`
		Seasons     []store.Season       `json:"seasons"`
		AmountCents *int                 `json:"amountCents"`
		Teams       []adminCostShareJSON `json:"teams"`
	}{season, seasons, nil, []adminCostShareJSON{}}
	if season != nil {
		if out.AmountCents, err = a.store.CostShareAmount(r.Context(), season.ID); err != nil {
			return err
		}
		rows, err := a.store.SeasonCostShares(r.Context(), season.ID)
		if err != nil {
			return err
		}
		for _, c := range rows {
			out.Teams = append(out.Teams, toAdminCostShare(c))
		}
	}
	writeJSON(w, out)
	return nil
}

func (a *API) adminSetCostShareAmount(w http.ResponseWriter, r *http.Request) error {
	season, err := pathID(r, "season", "Keine solche Saison.")
	if err != nil {
		return err
	}
	var req struct {
		AmountCents *int `json:"amountCents"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	if req.AmountCents != nil && (*req.AmountCents < 0 || *req.AmountCents > maxCostShareCents) {
		return BadRequest("Der Anteil muss zwischen 0 und 10.000 € liegen.").On("amountCents")
	}
	err = a.store.SetCostShareAmount(r.Context(), season, req.AmountCents, &accountFrom(r).ID)
	if errors.Is(err, store.ErrNoSeason) {
		return NotFound("Keine solche Saison.")
	}
	if err != nil {
		return err
	}
	writeJSON(w, struct {
		AmountCents *int `json:"amountCents"`
	}{req.AmountCents})
	return nil
}

func (a *API) adminSetCostShare(w http.ResponseWriter, r *http.Request) error {
	season, err := pathID(r, "season", "Keine solche Saison.")
	if err != nil {
		return err
	}
	team, err := pathID(r, "team", "Kein solches Team.")
	if err != nil {
		return err
	}
	var req struct {
		Status string  `json:"status"`
		PaidOn *string `json:"paidOn"`
		Note   *string `json:"note"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	c := store.CostShareSettings{Status: req.Status, PaidOn: blankToNil(req.PaidOn), Note: blankToNil(req.Note)}
	if c.Note != nil {
		note := strings.TrimSpace(*c.Note)
		c.Note = blankToNil(&note)
	}
	switch {
	case !slices.Contains(store.CostShareStatuses, c.Status):
		return BadRequest("Bitte wähl einen Status.").On("status")
	case c.Note != nil && utf8.RuneCountInString(*c.Note) > maxCostShareNote:
		return BadRequest("Die Notiz darf höchstens 500 Zeichen lang sein.").On("note")
	}
	if c.PaidOn != nil {
		if _, err := time.Parse("2006-01-02", *c.PaidOn); err != nil {
			return BadRequest("Bitte gib das Datum als JJJJ-MM-TT an.").On("paidOn")
		}
	}
	row, err := a.store.SetCostShare(r.Context(), season, team, c, &accountFrom(r).ID, a.now())
	if errors.Is(err, store.ErrNoEntry) {
		return NotFound("Das Team spielt in dieser Saison nicht mit.")
	}
	if err != nil {
		return err
	}
	writeJSON(w, toAdminCostShare(row))
	return nil
}
