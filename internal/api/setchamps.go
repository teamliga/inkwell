package api

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"inkwell/internal/store"
)

// Set Champs (/set-champs): the stores' Set Championships and their top 8,
// in the original's shapes, and a ranking with configurable points per place.
// Admins enter events one by one or paste many as CSV or JSON.

func (a *API) routeSetChamps() {
	a.mux.Handle("GET /api/set-champs/events", a.setChampsOnly(a.cached(handlerFunc(a.setChampsEvents))))
	a.mux.Handle("GET /api/set-champs/ranking", a.setChampsOnly(a.cached(handlerFunc(a.setChampsRanking))))
}

func (a *API) routeAdminSetChamps(admin func(handlerFunc) http.Handler) {
	a.mux.Handle("GET /api/admin/set-champs", a.setChampsOnly(admin(a.adminSetChamps)))
	a.mux.Handle("POST /api/admin/set-champs/events", a.setChampsOnly(admin(a.mutation(a.adminCreateSetChampsEvent))))
	a.mux.Handle("POST /api/admin/set-champs/events/{id}", a.setChampsOnly(admin(a.mutation(a.adminUpdateSetChampsEvent))))
	a.mux.Handle("POST /api/admin/set-champs/events/{id}/delete", a.setChampsOnly(admin(a.mutation(a.adminDeleteSetChampsEvent))))
	a.mux.Handle("POST /api/admin/set-champs/points", a.setChampsOnly(admin(a.mutation(a.adminSetChampsPoints))))
	a.mux.Handle("POST /api/admin/set-champs/import", a.setChampsOnly(admin(a.mutationUpTo(setChampsImportLimit, a.adminImportSetChamps))))
}

// The check runs per request, not at registration: New registers the routes
// before WithSetChamps can be called.
func (a *API) setChampsOnly(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.setChamps {
			handlerFunc(unknownPath).ServeHTTP(w, r)
			return
		}
		h.ServeHTTP(w, r)
	})
}

const (
	setChampsImportLimit  = 2 << 20
	maxSetChampsImport    = 1000
	maxSetChampsName      = 200
	maxSetChampsText      = 100
	maxSetChampsURL       = 300
	maxSetChampsPoints    = 1000
	maxSetChampsSetNumber = 999
)

type setChampsPlacementJSON struct {
	Place      int     `json:"place"`
	Gamertag   *string `json:"gamertag"`
	PlayerName string  `json:"playerName"`
	Wins       *int    `json:"wins"`
	Losses     *int    `json:"losses"`
	Draws      *int    `json:"draws"`
}

type setChampsEventJSON struct {
	ID             int64                    `json:"id"`
	SetNumber      int                      `json:"setNumber"`
	Name           string                   `json:"name"`
	StoreName      *string                  `json:"storeName"`
	City           *string                  `json:"city"`
	Country        string                   `json:"country"`
	Region         *string                  `json:"region"`
	EventDate      string                   `json:"eventDate"`
	PlayerCount    *int                     `json:"playerCount"`
	TopCutSize     *int                     `json:"topCutSize"`
	EventURL       *string                  `json:"eventUrl"`
	WinnerName     *string                  `json:"winnerName"`
	WinnerGamertag *string                  `json:"winnerGamertag"`
	Top8           []setChampsPlacementJSON `json:"top8"`
	SourceID       *string                  `json:"sourceId"`
}

func toSetChampsEvent(id int64, e store.SetChampsEventSettings) setChampsEventJSON {
	out := setChampsEventJSON{ID: id, SetNumber: e.SetNumber, Name: e.Name, StoreName: e.StoreName, City: e.City, Country: e.Country,
		Region: e.Region, EventDate: e.EventDate, PlayerCount: e.PlayerCount, TopCutSize: e.TopCutSize, EventURL: e.EventURL,
		SourceID: e.SourceID, Top8: make([]setChampsPlacementJSON, len(e.Top8))}
	for i, p := range e.Top8 {
		out.Top8[i] = setChampsPlacementJSON{p.Place, p.Gamertag, p.PlayerName, p.Wins, p.Losses, p.Draws}
		if p.Place == 1 {
			out.WinnerName, out.WinnerGamertag = &e.Top8[i].PlayerName, p.Gamertag
		}
	}
	return out
}

// setParam is ?set=: a set number, or 0 for none or "all".
func setParam(r *http.Request) (int, error) {
	v := r.URL.Query().Get("set")
	if v == "" || v == "all" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return 0, BadRequest("Unbekanntes Set.")
	}
	return n, nil
}

type setChampsEventsResponse struct {
	Events      []setChampsEventJSON `json:"events"`
	Sets        []int                `json:"sets"`
	GeneratedAt int64                `json:"generatedAt"`
}

func (a *API) setChampsEventList(r *http.Request, set int) (setChampsEventsResponse, error) {
	events, err := a.store.SetChampsEvents(r.Context(), set)
	if err != nil {
		return setChampsEventsResponse{}, err
	}
	sets, err := a.store.SetChampsSets(r.Context())
	if err != nil {
		return setChampsEventsResponse{}, err
	}
	out := setChampsEventsResponse{Events: make([]setChampsEventJSON, len(events)), Sets: sets, GeneratedAt: a.now().UnixMilli()}
	for i, e := range events {
		out.Events[i] = toSetChampsEvent(e.ID, e.SetChampsEventSettings)
	}
	return out, nil
}

func (a *API) setChampsEvents(w http.ResponseWriter, r *http.Request) error {
	set, err := setParam(r)
	if err != nil {
		return err
	}
	out, err := a.setChampsEventList(r, set)
	if err != nil {
		return err
	}
	writeJSON(w, out)
	return nil
}

// setChampsPlayerJSON keeps the original's fields; playerId and profilePic
// came from the play hub, which we don't take data from, so they stay null.
type setChampsPlayerJSON struct {
	PlayerID   *int64  `json:"playerId"`
	Key        string  `json:"key"`
	Name       string  `json:"name"`
	Gamertag   *string `json:"gamertag"`
	Events     int     `json:"events"`
	Top8       int     `json:"top8"`
	Wins       int     `json:"wins"`
	BestPlace  int     `json:"bestPlace"`
	ProfilePic *string `json:"profilePic"`
	Points     int     `json:"points"`
	Rank       int     `json:"rank"`
}

type setChampsRankingResponse struct {
	Players             []setChampsPlayerJSON `json:"players"`
	Sets                []int                 `json:"sets"`
	TotalEvents         int                   `json:"totalEvents"`
	UniquePlayers       int                   `json:"uniquePlayers"`
	TotalParticipations int                   `json:"totalParticipations"`
	EventsInFilter      int                   `json:"eventsInFilter"`
	GeneratedAt         int64                 `json:"generatedAt"`
	Set                 *int                  `json:"set"`
	Points              []int                 `json:"points"`
}

func (a *API) setChampsRanking(w http.ResponseWriter, r *http.Request) error {
	set, err := setParam(r)
	if err != nil {
		return err
	}
	all, err := a.store.SetChampsEvents(r.Context(), 0)
	if err != nil {
		return err
	}
	sets, err := a.store.SetChampsSets(r.Context())
	if err != nil {
		return err
	}
	points, err := a.store.SetChampsPoints(r.Context())
	if err != nil {
		return err
	}
	events := all
	if set != 0 {
		events = slices.DeleteFunc(slices.Clone(all), func(e store.SetChampsEvent) bool { return e.SetNumber != set })
	}
	rows := store.RankSetChamps(events, points)
	out := setChampsRankingResponse{Players: make([]setChampsPlayerJSON, len(rows)), Sets: sets, TotalEvents: len(all),
		UniquePlayers: len(rows), EventsInFilter: len(events), GeneratedAt: a.now().UnixMilli(), Points: points[:]}
	if set != 0 {
		out.Set = &set
	}
	for i, row := range rows {
		out.Players[i] = setChampsPlayerJSON{Key: row.Key, Name: row.Name, Gamertag: row.Gamertag, Events: row.Events, Top8: row.Top8,
			Wins: row.Wins, BestPlace: row.BestPlace, Points: row.Points, Rank: row.Rank}
		out.TotalParticipations += row.Events
	}
	writeJSON(w, out)
	return nil
}

type adminSetChampsResponse struct {
	setChampsEventsResponse
	Points []int `json:"points"`
}

func (a *API) adminSetChamps(w http.ResponseWriter, r *http.Request) error {
	list, err := a.setChampsEventList(r, 0)
	if err != nil {
		return err
	}
	points, err := a.store.SetChampsPoints(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, adminSetChampsResponse{list, points[:]})
	return nil
}

func trimmedText(p *string, field, label string, limit int) (*string, error) {
	v := optionalText(p)
	if v != nil {
		joined := oneLine(*v)
		v = &joined
	}
	if tooLong(v, limit) {
		return nil, BadRequest(fmt.Sprintf("%s hat höchstens %d Zeichen.", label, limit)).On(field)
	}
	return v, nil
}

func checkCount(p *int, field, label string) error {
	if p != nil && (*p < 0 || *p > 100000) {
		return BadRequest(label + " muss eine Zahl ab 0 sein.").On(field)
	}
	return nil
}

// settings checks an event as entered or pasted.
func (e setChampsEventJSON) settings() (store.SetChampsEventSettings, error) {
	out := store.SetChampsEventSettings{SetNumber: e.SetNumber, Name: oneLine(e.Name),
		Country: strings.ToUpper(strings.TrimSpace(e.Country)), EventDate: strings.TrimSpace(e.EventDate),
		PlayerCount: e.PlayerCount, TopCutSize: e.TopCutSize}
	if out.Country == "" {
		out.Country = "DE"
	}
	var err error
	switch {
	case e.SetNumber < 1 || e.SetNumber > maxSetChampsSetNumber:
		return out, BadRequest("Bitte gib die Nummer des Sets an (1 bis 999).").On("setNumber")
	case out.Name == "":
		return out, BadRequest("Bitte gib dem Event einen Namen.").On("name")
	case utf8.RuneCountInString(out.Name) > maxSetChampsName:
		return out, BadRequest(fmt.Sprintf("Der Name hat höchstens %d Zeichen.", maxSetChampsName)).On("name")
	case !validDay(out.EventDate):
		return out, BadRequest("Das Datum muss die Form JJJJ-MM-TT haben.").On("eventDate")
	case len(out.Country) != 2:
		return out, BadRequest("Das Land ist ein Kürzel aus zwei Buchstaben, etwa DE.").On("country")
	}
	if err = checkCount(e.PlayerCount, "playerCount", "Die Teilnehmerzahl"); err != nil {
		return out, err
	}
	if err = checkCount(e.TopCutSize, "topCutSize", "Der Top Cut"); err != nil {
		return out, err
	}
	if out.StoreName, err = trimmedText(e.StoreName, "storeName", "Der Store", maxSetChampsText); err != nil {
		return out, err
	}
	if out.City, err = trimmedText(e.City, "city", "Der Ort", maxSetChampsText); err != nil {
		return out, err
	}
	if out.Region, err = trimmedText(e.Region, "region", "Die Region", maxSetChampsText); err != nil {
		return out, err
	}
	if out.SourceID, err = trimmedText(e.SourceID, "sourceId", "Die Event-ID", maxSetChampsText); err != nil {
		return out, err
	}
	if out.EventURL = optionalText(e.EventURL); out.EventURL != nil && !isHTTPS(*out.EventURL, maxSetChampsURL) {
		return out, BadRequest("Der Link zum Event muss eine https-Adresse sein.").On("eventUrl")
	}
	places := map[int]bool{}
	for _, p := range e.Top8 {
		pl := store.SetChampsPlacement{Place: p.Place, PlayerName: oneLine(p.PlayerName), Wins: p.Wins, Losses: p.Losses, Draws: p.Draws}
		switch {
		case p.Place < 1 || p.Place > 8:
			return out, BadRequest("Ein Platz muss zwischen 1 und 8 liegen.").On("top8")
		case places[p.Place]:
			return out, BadRequest(fmt.Sprintf("Platz %d kommt doppelt vor.", p.Place)).On("top8")
		case pl.PlayerName == "":
			return out, BadRequest(fmt.Sprintf("Für Platz %d fehlt der Name.", p.Place)).On("top8")
		case utf8.RuneCountInString(pl.PlayerName) > maxSetChampsText:
			return out, BadRequest(fmt.Sprintf("Der Name auf Platz %d ist zu lang.", p.Place)).On("top8")
		}
		if pl.Gamertag, err = trimmedText(p.Gamertag, "top8", fmt.Sprintf("Der Gamertag auf Platz %d", p.Place), maxSetChampsText); err != nil {
			return out, err
		}
		for _, n := range []*int{p.Wins, p.Losses, p.Draws} {
			if err := checkCount(n, "top8", fmt.Sprintf("Die Bilanz auf Platz %d", p.Place)); err != nil {
				return out, err
			}
		}
		places[p.Place] = true
		out.Top8 = append(out.Top8, pl)
	}
	slices.SortFunc(out.Top8, func(a, b store.SetChampsPlacement) int { return a.Place - b.Place })
	return out, nil
}

func validDay(s string) bool {
	_, err := time.Parse(time.DateOnly, s)
	return err == nil
}

func setChampsError(err error) error {
	if errors.Is(err, store.ErrNoSetChampsEvent) {
		return NotFound("Dieses Event gibt es nicht.")
	}
	return err
}

func (a *API) adminCreateSetChampsEvent(w http.ResponseWriter, r *http.Request) error {
	var req setChampsEventJSON
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	e, err := req.settings()
	if err != nil {
		return err
	}
	if _, err := a.store.CreateSetChampsEvent(r.Context(), e, &accountFrom(r).ID, a.now()); err != nil {
		return err
	}
	return a.adminSetChamps(w, r)
}

func (a *API) adminUpdateSetChampsEvent(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", "Dieses Event gibt es nicht.")
	if err != nil {
		return err
	}
	var req setChampsEventJSON
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	e, err := req.settings()
	if err != nil {
		return err
	}
	if err := a.store.UpdateSetChampsEvent(r.Context(), id, e, &accountFrom(r).ID, a.now()); err != nil {
		return setChampsError(err)
	}
	return a.adminSetChamps(w, r)
}

func (a *API) adminDeleteSetChampsEvent(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", "Dieses Event gibt es nicht.")
	if err != nil {
		return err
	}
	if err := a.store.DeleteSetChampsEvent(r.Context(), id, &accountFrom(r).ID); err != nil {
		return setChampsError(err)
	}
	return a.adminSetChamps(w, r)
}

func (a *API) adminSetChampsPoints(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Points []int `json:"points"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	if len(req.Points) != 8 {
		return BadRequest("Es braucht Punkte für jeden der Plätze 1 bis 8.").On("points")
	}
	var points [8]int
	for i, p := range req.Points {
		if p < 0 || p > maxSetChampsPoints {
			return BadRequest(fmt.Sprintf("Punkte liegen zwischen 0 und %d.", maxSetChampsPoints)).On("points")
		}
		points[i] = p
	}
	if err := a.store.SaveSetChampsPoints(r.Context(), points, &accountFrom(r).ID); err != nil {
		return err
	}
	return a.adminSetChamps(w, r)
}

type setChampsImportErrorJSON struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
}

type setChampsImportItemJSON struct {
	Action string              `json:"action"`
	ID     *int64              `json:"id"`
	Event  setChampsEventJSON  `json:"event"`
	Before *setChampsEventJSON `json:"before"`
}

type setChampsImportResponse struct {
	Items  []setChampsImportItemJSON  `json:"items"`
	Errors []setChampsImportErrorJSON `json:"errors"`
	Saved  bool                       `json:"saved"`
}

// adminImportSetChamps checks pasted events and shows what saving would do;
// with save and no errors it saves them.
func (a *API) adminImportSetChamps(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Text string `json:"text"`
		Save bool   `json:"save"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	parsed, problems := parseSetChampsImport(req.Text)
	out := setChampsImportResponse{Items: []setChampsImportItemJSON{}, Errors: problems}
	var events []store.SetChampsEventSettings
	for _, p := range parsed {
		e, err := p.event.settings()
		if err != nil {
			var apiErr *Error
			if errors.As(err, &apiErr) {
				out.Errors = append(out.Errors, setChampsImportErrorJSON{p.line, apiErr.Message})
				continue
			}
			return err
		}
		events = append(events, e)
	}
	if len(out.Errors) == 0 && len(events) == 0 {
		out.Errors = append(out.Errors, setChampsImportErrorJSON{0, "Es ist kein Event zum Importieren dabei."})
	}
	if len(events) > maxSetChampsImport {
		out.Errors = append(out.Errors, setChampsImportErrorJSON{0, fmt.Sprintf("Höchstens %d Events auf einmal.", maxSetChampsImport)})
	}
	slices.SortFunc(out.Errors, func(a, b setChampsImportErrorJSON) int { return a.Line - b.Line })
	save := req.Save && len(out.Errors) == 0
	items, err := a.store.ImportSetChampsEvents(r.Context(), events, !save, &accountFrom(r).ID, a.now())
	if err != nil {
		return err
	}
	for _, it := range items {
		j := setChampsImportItemJSON{Action: it.Action, ID: it.ID, Event: toSetChampsEvent(0, it.Event)}
		if it.Before != nil {
			before := toSetChampsEvent(*it.ID, *it.Before)
			j.Before = &before
		}
		out.Items = append(out.Items, j)
	}
	out.Saved = save
	writeJSON(w, out)
	return nil
}

type parsedEvent struct {
	line  int
	event setChampsEventJSON
}

// parseSetChampsImport reads pasted JSON (the original's /api/set-champs/events,
// its events array, or one event) or CSV with a header row and one row per
// place. Errors name the CSV line or the event's position in the JSON.
func parseSetChampsImport(text string) ([]parsedEvent, []setChampsImportErrorJSON) {
	text = strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
	if text == "" {
		return nil, []setChampsImportErrorJSON{{0, "Füg zuerst CSV oder JSON ein."}}
	}
	if text[0] == '{' || text[0] == '[' {
		return parseSetChampsJSON(text)
	}
	return parseSetChampsCSV(text)
}

type importEventJSON struct {
	setChampsEventJSON
	OriginalID json.RawMessage `json:"id"`
}

func parseSetChampsJSON(text string) ([]parsedEvent, []setChampsImportErrorJSON) {
	var list []importEventJSON
	var wrapped struct {
		Events []importEventJSON `json:"events"`
	}
	raw := []byte(text)
	var err error
	switch {
	case text[0] == '[':
		err = json.Unmarshal(raw, &list)
	case bytes.Contains(raw, []byte(`"events"`)):
		err = json.Unmarshal(raw, &wrapped)
		list = wrapped.Events
	default:
		var one importEventJSON
		err = json.Unmarshal(raw, &one)
		list = []importEventJSON{one}
	}
	if err != nil {
		return nil, []setChampsImportErrorJSON{{0, "Das JSON lässt sich nicht lesen: " + jsonProblem(err)}}
	}
	out := make([]parsedEvent, len(list))
	for i, e := range list {
		ev := e.setChampsEventJSON
		if ev.SourceID == nil && len(e.OriginalID) > 0 && string(e.OriginalID) != "null" {
			id := strings.Trim(string(e.OriginalID), `"`)
			ev.SourceID = &id
		}
		out[i] = parsedEvent{i + 1, ev}
	}
	return out, nil
}

func jsonProblem(err error) string {
	var syntax *json.SyntaxError
	var typ *json.UnmarshalTypeError
	switch {
	case errors.As(err, &syntax):
		return fmt.Sprintf("Fehler bei Zeichen %d.", syntax.Offset)
	case errors.As(err, &typ):
		return fmt.Sprintf("Das Feld %q hat den falschen Typ.", typ.Field)
	}
	return "unbekanntes Format."
}

var csvColumns = map[string]string{
	"setnumber": "setNumber", "set": "setNumber",
	"eventname": "name", "name": "name", "event": "name",
	"eventdate": "eventDate", "date": "eventDate", "datum": "eventDate",
	"storename": "storeName", "store": "storeName",
	"city": "city", "ort": "city",
	"region":  "region",
	"country": "country", "land": "country",
	"playercount": "playerCount", "players": "playerCount",
	"topcutsize": "topCutSize",
	"eventurl":   "eventUrl", "url": "eventUrl",
	"sourceid": "sourceId", "eventid": "sourceId",
	"place": "place", "platz": "place",
	"playername": "playerName", "player": "playerName", "spieler": "playerName",
	"gamertag": "gamertag",
	"wins":     "wins", "losses": "losses", "draws": "draws",
}

var eventColumns = []string{"setNumber", "name", "eventDate", "storeName", "city", "region", "country", "playerCount", "topCutSize", "eventUrl", "sourceId"}

func parseSetChampsCSV(text string) ([]parsedEvent, []setChampsImportErrorJSON) {
	first, _, _ := strings.Cut(text, "\n")
	reader := csv.NewReader(strings.NewReader(text))
	if strings.Count(first, ";") > strings.Count(first, ",") {
		reader.Comma = ';'
	}
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	header, err := reader.Read()
	if err != nil {
		return nil, []setChampsImportErrorJSON{{1, "Die Kopfzeile lässt sich nicht lesen."}}
	}
	cols := map[string]int{}
	for i, h := range header {
		key := strings.ToLower(strings.NewReplacer(" ", "", "_", "", "-", "").Replace(strings.TrimSpace(h)))
		if name, ok := csvColumns[key]; ok {
			cols[name] = i
		}
	}
	var problems []setChampsImportErrorJSON
	for _, need := range []string{"setNumber", "name", "eventDate"} {
		if _, ok := cols[need]; !ok {
			problems = append(problems, setChampsImportErrorJSON{1, "In der Kopfzeile fehlt die Spalte " + need + "."})
		}
	}
	if problems != nil {
		return nil, problems
	}
	var out []parsedEvent
	byKey := map[string]int{}
	firstValues := map[string][]string{}
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		var parseErr *csv.ParseError
		if errors.As(err, &parseErr) {
			problems = append(problems, setChampsImportErrorJSON{parseErr.Line, "Die Zeile lässt sich nicht lesen."})
			continue
		}
		if err != nil {
			return out, append(problems, setChampsImportErrorJSON{0, "Der Text lässt sich nicht lesen."})
		}
		line, _ := reader.FieldPos(0)
		cell := func(name string) string {
			if i, ok := cols[name]; ok && i < len(row) {
				return strings.TrimSpace(row[i])
			}
			return ""
		}
		if strings.Join(row, "") == "" {
			continue
		}
		values := make([]string, len(eventColumns))
		for i, c := range eventColumns {
			values[i] = cell(c)
		}
		key := cell("sourceId")
		if key == "" {
			key = cell("eventUrl")
		}
		if key == "" {
			key = strings.ToLower(cell("name") + "\x00" + cell("eventDate") + "\x00" + cell("storeName"))
		}
		idx, seen := byKey[key]
		if !seen {
			ev, problem := csvEvent(cell)
			if problem != "" {
				problems = append(problems, setChampsImportErrorJSON{line, problem})
				continue
			}
			idx = len(out)
			byKey[key] = idx
			firstValues[key] = values
			out = append(out, parsedEvent{line, ev})
		} else if !slices.Equal(firstValues[key], values) {
			problems = append(problems, setChampsImportErrorJSON{line, fmt.Sprintf("Die Angaben zum Event weichen von Zeile %d ab.", out[idx].line)})
			continue
		}
		if cell("place") == "" {
			continue
		}
		p, problem := csvPlacement(cell)
		if problem != "" {
			problems = append(problems, setChampsImportErrorJSON{line, problem})
			continue
		}
		out[idx].event.Top8 = append(out[idx].event.Top8, p)
	}
	return out, problems
}

func csvNumber(v string) (*int, bool) {
	if v == "" {
		return nil, true
	}
	n, err := strconv.Atoi(v)
	return &n, err == nil
}

func csvText(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

func csvEvent(cell func(string) string) (setChampsEventJSON, string) {
	ev := setChampsEventJSON{Name: cell("name"), EventDate: cell("eventDate"), Country: cell("country"), StoreName: csvText(cell("storeName")),
		City: csvText(cell("city")), Region: csvText(cell("region")), EventURL: csvText(cell("eventUrl")), SourceID: csvText(cell("sourceId"))}
	set, ok := csvNumber(cell("setNumber"))
	if !ok || set == nil {
		return ev, "Die Set-Nummer ist keine Zahl."
	}
	ev.SetNumber = *set
	if ev.PlayerCount, ok = csvNumber(cell("playerCount")); !ok {
		return ev, "Die Teilnehmerzahl ist keine Zahl."
	}
	if ev.TopCutSize, ok = csvNumber(cell("topCutSize")); !ok {
		return ev, "Der Top Cut ist keine Zahl."
	}
	return ev, ""
}

func csvPlacement(cell func(string) string) (setChampsPlacementJSON, string) {
	p := setChampsPlacementJSON{PlayerName: cell("playerName"), Gamertag: csvText(cell("gamertag"))}
	place, ok := csvNumber(cell("place"))
	if !ok || *place < 1 || *place > 8 {
		return p, "Der Platz muss eine Zahl von 1 bis 8 sein."
	}
	p.Place = *place
	for _, f := range []struct {
		dst  **int
		name string
	}{{&p.Wins, "wins"}, {&p.Losses, "losses"}, {&p.Draws, "draws"}} {
		if *f.dst, ok = csvNumber(cell(f.name)); !ok {
			return p, "Siege, Niederlagen und Unentschieden sind Zahlen."
		}
	}
	return p, ""
}
