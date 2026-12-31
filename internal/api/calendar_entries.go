package api

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
)

type calendarEventJSON struct {
	Date     string  `json:"date"`
	EndDate  *string `json:"endDate"`
	Type     string  `json:"type"`
	Season   *int64  `json:"season"`
	Spieltag *int    `json:"spieltag"`
	Title    string  `json:"title"`
	ID       *int64  `json:"id"`
	Location *string `json:"location"`
	URL      *string `json:"url"`
}

// calendarEvents is /api/public/calendar-events: every dated matchday and the
// calendar entries, by day.
func (a *API) calendarEvents(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	seasons, err := a.store.Seasons(ctx)
	if err != nil {
		return err
	}
	names := map[int64]string{}
	for _, se := range seasons {
		names[se.ID] = se.Name
	}
	matchdays, err := a.store.Matchdays(ctx, nil)
	if err != nil {
		return err
	}
	entries, err := a.store.CalendarEntries(ctx)
	if err != nil {
		return err
	}
	events := []calendarEventJSON{}
	for _, md := range matchdays {
		if md.DateFrom == nil {
			continue
		}
		season, no := md.SeasonID, md.No
		events = append(events, calendarEventJSON{Date: *md.DateFrom, EndDate: md.DateTo, Type: "matchday", Season: &season, Spieltag: &no,
			Title: names[md.SeasonID] + " · Spieltag " + strconv.Itoa(md.No)})
	}
	for _, e := range entries {
		id := e.ID
		events = append(events, calendarEventJSON{Date: e.StartsOn, EndDate: e.EndsOn, Type: e.Kind, Title: e.Title, ID: &id,
			Location: e.Location, URL: e.URL})
	}
	slices.SortStableFunc(events, func(a, b calendarEventJSON) int { return strings.Compare(a.Date, b.Date) })
	writeJSON(w, struct {
		Events      []calendarEventJSON `json:"events"`
		GeneratedAt int64               `json:"generatedAt"`
	}{events, a.now().UnixMilli()})
	return nil
}
