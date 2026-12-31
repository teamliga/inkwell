package api

import (
	"cmp"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"inkwell/internal/store"
)

// The admin's page views (/admin/analyse) and inbox of contact messages
// (/admin/postfach).

func (a *API) routeAdminAnalytics(admin func(handlerFunc) http.Handler) {
	a.mux.Handle("GET /api/admin/analytics", admin(a.adminAnalytics))
	a.mux.Handle("GET /api/admin/inbox", admin(a.adminInbox))
	a.mux.Handle("POST /api/admin/inbox/{id}/handled", admin(a.mutation(a.adminInboxHandled)))
	a.mux.Handle("POST /api/admin/inbox/{id}/delete", admin(a.mutation(a.adminInboxDelete)))
}

var analyticsRanges = []int{7, 30, 90, 365}

const topPaths = 20

type dayViewsJSON struct {
	Day   string `json:"day"`
	Count int    `json:"count"`
}

type pathViewsJSON struct {
	Path  string  `json:"path"`
	Count int     `json:"count"`
	Share float64 `json:"share"`
}

// areaViewsJSON sums up the pages of one area of the site (viewAreas).
type areaViewsJSON struct {
	Area  string  `json:"area"`
	Pages int     `json:"pages"`
	Count int     `json:"count"`
	Share float64 `json:"share"`
}

type analyticsResponse struct {
	Days  int    `json:"days"`
	From  string `json:"from"`
	To    string `json:"to"`
	Total int    `json:"total"`
	// Every day of the range, oldest first, with 0 for a day without views.
	PerDay []dayViewsJSON  `json:"perDay"`
	Top    []pathViewsJSON `json:"top"`
	// Most viewed first; together they are Total.
	Areas []areaViewsJSON `json:"areas"`
}

// viewAreas is the area of the site a page belongs to, by its first segment.
var viewAreas = map[string]string{
	"": "home", "home": "home", "demo": "home",
	"tabelle":  "table",
	"kalender": "matches", "match": "matches",
	"teamuebersicht": "teams", "team": "teams",
	"players": "players", "player": "players",
	"decklisten": "decks", "deck": "decks",
	"statistik": "stats", "ranking": "stats",
	"news": "news", "rueckblick": "news",
	"qualifikation": "quali", "quali-turnier": "quali",
	"streamer-team": "streams",
	"set-champs":    "setChamps",
	"gewinnspiel":   "contests",
	"sponsoren":     "partners", "partner": "partners", "mediakit": "partners",
	"regelwerk": "info", "mitmachen": "info", "ueber-uns": "info", "impressum": "info", "datenschutz": "info",
}

// ViewArea is the area a counted path is summed up under: "other" for a page
// without one, "capped" for the views beyond a day's maximum of paths, whose
// pages aren't known.
func ViewArea(path string) string {
	if path == store.OtherPaths {
		return "capped"
	}
	first, _, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	if area, ok := viewAreas[first]; ok {
		return area
	}
	return "other"
}

func areaViews(paths []store.PathViews, total int) []areaViewsJSON {
	byArea := map[string]*areaViewsJSON{}
	out := []areaViewsJSON{}
	for _, p := range paths {
		name := ViewArea(p.Path)
		if byArea[name] == nil {
			byArea[name] = &areaViewsJSON{Area: name}
		}
		byArea[name].Pages++
		byArea[name].Count += p.Count
	}
	for _, a := range byArea {
		a.Share = float64(a.Count) / float64(max(total, 1))
		out = append(out, *a)
	}
	slices.SortFunc(out, func(a, b areaViewsJSON) int { return cmp.Or(b.Count-a.Count, cmp.Compare(a.Area, b.Area)) })
	return out
}

func (a *API) adminAnalytics(w http.ResponseWriter, r *http.Request) error {
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || !slices.Contains(analyticsRanges, n) {
			return BadRequest("Diesen Zeitraum gibt es nicht.")
		}
		days = n
	}
	ctx := r.Context()
	if err := a.views.Flush(ctx); err != nil {
		return err
	}
	now := a.now()
	first := now.AddDate(0, 0, 1-days)
	from, to := first.Format(time.DateOnly), now.Format(time.DateOnly)
	byDay, err := a.store.PageViewsByDay(ctx, from, to)
	if err != nil {
		return err
	}
	paths, err := a.store.PathViews(ctx, from, to)
	if err != nil {
		return err
	}
	resp := analyticsResponse{Days: days, From: from, To: to, PerDay: make([]dayViewsJSON, 0, days), Top: make([]pathViewsJSON, 0, topPaths)}
	counts := map[string]int{}
	for _, d := range byDay {
		counts[d.Day] = d.Count
		resp.Total += d.Count
	}
	for i := range days {
		day := first.AddDate(0, 0, i).Format(time.DateOnly)
		resp.PerDay = append(resp.PerDay, dayViewsJSON{day, counts[day]})
	}
	resp.Areas = areaViews(paths, resp.Total)
	for _, p := range paths[:min(len(paths), topPaths)] {
		resp.Top = append(resp.Top, pathViewsJSON{p.Path, p.Count, float64(p.Count) / float64(max(resp.Total, 1))})
	}
	writeJSON(w, resp)
	return nil
}

var inboxStatus = map[string]string{"offen": store.InboxOpen, "erledigt": store.InboxHandled, "alle": store.InboxAll}

type contactMessageJSON struct {
	ID        int64   `json:"id"`
	CreatedAt string  `json:"createdAt"`
	Topic     string  `json:"topic"`
	Name      string  `json:"name"`
	Email     string  `json:"email"`
	Team      *string `json:"team"`
	Message   string  `json:"message"`
	HandledAt *string `json:"handledAt"`
	HandledBy *string `json:"handledBy"`
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

type inboxResponse struct {
	Messages []contactMessageJSON `json:"messages"`
	// Messages nobody has handled yet, whatever the status shown.
	Unread int `json:"unread"`
}

func (a *API) adminInbox(w http.ResponseWriter, r *http.Request) error {
	status := store.InboxOpen
	if v := r.URL.Query().Get("status"); v != "" {
		s, ok := inboxStatus[v]
		if !ok {
			return BadRequest("Unbekannter Status.")
		}
		status = s
	}
	list, err := a.store.ContactMessages(r.Context(), status)
	if err != nil {
		return err
	}
	unread, err := a.store.OpenContactMessages(r.Context())
	if err != nil {
		return err
	}
	resp := inboxResponse{Messages: make([]contactMessageJSON, len(list)), Unread: unread}
	for i, m := range list {
		resp.Messages[i] = contactMessageJSON{m.ID, m.CreatedAt, m.Topic, m.Name, m.Email, nonEmpty(m.Team), m.Message, m.HandledAt, nil}
		if m.HandledAt != nil {
			resp.Messages[i].HandledBy = nonEmpty(m.HandledBy)
		}
	}
	writeJSON(w, resp)
	return nil
}

func pathMessage(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, errNoMessage
	}
	return id, nil
}

var errNoMessage = NotFound("Keine solche Nachricht.")

func inboxError(err error) error {
	if errors.Is(err, store.ErrNoMessage) {
		return errNoMessage
	}
	return err
}

func (a *API) adminInboxHandled(w http.ResponseWriter, r *http.Request) error {
	id, err := pathMessage(r)
	if err != nil {
		return err
	}
	var req struct {
		Handled bool `json:"handled"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	if err := a.store.SetContactHandled(r.Context(), id, req.Handled, &accountFrom(r).ID, a.now()); err != nil {
		return inboxError(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *API) adminInboxDelete(w http.ResponseWriter, r *http.Request) error {
	id, err := pathMessage(r)
	if err != nil {
		return err
	}
	if err := a.store.DeleteContactMessage(r.Context(), id, &accountFrom(r).ID); err != nil {
		return inboxError(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
