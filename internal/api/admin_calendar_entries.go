package api

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"inkwell/internal/store"
)

const (
	maxCalendarTitle    = 120
	maxCalendarLocation = 120
	maxCalendarURL      = 300
)

func (a *API) routeAdminCalendarEntries(admin func(handlerFunc) http.Handler) {
	a.mux.Handle("GET /api/admin/calendar-events", admin(a.adminCalendarEntries))
	a.mux.Handle("POST /api/admin/calendar-events", admin(a.mutation(a.adminCreateCalendarEntry)))
	a.mux.Handle("POST /api/admin/calendar-events/{id}", admin(a.mutation(a.adminUpdateCalendarEntry)))
	a.mux.Handle("POST /api/admin/calendar-events/{id}/delete", admin(a.mutation(a.adminDeleteCalendarEntry)))
}

func textField(p *string, field, what string, max int, required bool) (*string, error) {
	v := optionalText(p)
	switch {
	case v == nil && required:
		return nil, BadRequest("Bitte gib " + what + " an.").On(field)
	case tooLong(v, max):
		return nil, BadRequest(strings.ToUpper(what[:1]) + what[1:] + " ist zu lang (höchstens " + strconv.Itoa(max) + " Zeichen).").On(field)
	}
	return v, nil
}

var calendarKinds = []string{"league", "external", "community"}

type adminCalendarEntryJSON struct {
	ID       int64   `json:"id"`
	Title    string  `json:"title"`
	StartsOn string  `json:"startsOn"`
	EndsOn   *string `json:"endsOn"`
	Kind     string  `json:"kind"`
	Location *string `json:"location"`
	URL      *string `json:"url"`
}

func (a *API) writeAdminCalendar(w http.ResponseWriter, r *http.Request) error {
	list, err := a.store.CalendarEntries(r.Context())
	if err != nil {
		return err
	}
	out := make([]adminCalendarEntryJSON, len(list))
	for i, e := range list {
		out[i] = adminCalendarEntryJSON{e.ID, e.Title, e.StartsOn, e.EndsOn, e.Kind, e.Location, e.URL}
	}
	writeJSON(w, map[string]any{"entries": out})
	return nil
}

func (a *API) adminCalendarEntries(w http.ResponseWriter, r *http.Request) error {
	return a.writeAdminCalendar(w, r)
}

// calendarLink is an https address or a path on this site.
func calendarLink(s string) bool {
	if strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//") {
		return len(s) <= maxCalendarURL && !strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r == 0x7f || r == '\\' })
	}
	return isHTTPS(s, maxCalendarURL)
}

func calendarSettings(r *http.Request) (store.CalendarSettings, error) {
	var req struct {
		Title    *string `json:"title"`
		StartsOn *string `json:"startsOn"`
		EndsOn   *string `json:"endsOn"`
		Kind     *string `json:"kind"`
		Location *string `json:"location"`
		URL      *string `json:"url"`
	}
	var c store.CalendarSettings
	if err := decodeBody(r, &req); err != nil {
		return c, err
	}
	title, err := textField(req.Title, "title", "einen Titel", maxCalendarTitle, true)
	if err != nil {
		return c, err
	}
	c.Title = *title
	if req.StartsOn == nil || !isDay(*req.StartsOn) {
		return c, BadRequest("Bitte gib den ersten Tag an (JJJJ-MM-TT).").On("startsOn")
	}
	c.StartsOn = *req.StartsOn
	if c.EndsOn = optionalText(req.EndsOn); c.EndsOn != nil && (!isDay(*c.EndsOn) || *c.EndsOn < c.StartsOn) {
		return c, BadRequest("Der letzte Tag liegt am oder nach dem ersten (JJJJ-MM-TT).").On("endsOn")
	}
	if c.EndsOn != nil && *c.EndsOn == c.StartsOn {
		c.EndsOn = nil
	}
	if req.Kind == nil || !slices.Contains(calendarKinds, *req.Kind) {
		return c, BadRequest("Bitte wähl eine Art.").On("kind")
	}
	c.Kind = *req.Kind
	if c.Location, err = textField(req.Location, "location", "den Ort", maxCalendarLocation, false); err != nil {
		return c, err
	}
	if c.URL = optionalText(req.URL); c.URL != nil && !calendarLink(*c.URL) {
		return c, BadRequest("Der Link ist eine https-Adresse oder ein Pfad dieser Seite wie /tabelle.").On("url")
	}
	return c, nil
}

const msgNoCalendarEntry = "Diesen Termin gibt es nicht."

func calendarEntryError(err error) error {
	if errors.Is(err, store.ErrNoCalendarEntry) {
		return NotFound(msgNoCalendarEntry)
	}
	return err
}

func (a *API) adminCreateCalendarEntry(w http.ResponseWriter, r *http.Request) error {
	c, err := calendarSettings(r)
	if err != nil {
		return err
	}
	if _, err := a.store.CreateCalendarEntry(r.Context(), c, &accountFrom(r).ID); err != nil {
		return err
	}
	return a.writeAdminCalendar(w, r)
}

func (a *API) adminUpdateCalendarEntry(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", msgNoCalendarEntry)
	if err != nil {
		return err
	}
	c, err := calendarSettings(r)
	if err != nil {
		return err
	}
	if err := a.store.UpdateCalendarEntry(r.Context(), id, c, &accountFrom(r).ID); err != nil {
		return calendarEntryError(err)
	}
	return a.writeAdminCalendar(w, r)
}

func (a *API) adminDeleteCalendarEntry(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", msgNoCalendarEntry)
	if err != nil {
		return err
	}
	if err := a.store.DeleteCalendarEntry(r.Context(), id, &accountFrom(r).ID); err != nil {
		return calendarEntryError(err)
	}
	return a.writeAdminCalendar(w, r)
}
