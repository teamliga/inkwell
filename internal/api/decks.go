package api

import (
	"net/http"
	"strconv"
	"time"

	"inkwell/internal/decks"
	"inkwell/internal/league"
	"inkwell/internal/store"
)

// The original's deck fields first, then ours. Its spieltag is the matchday
// number as a string, and null for knockout matches.
type deckListItem struct {
	ID          int64    `json:"id"`
	Player      string   `json:"player"`
	Team        string   `json:"team"`
	DeckName    *string  `json:"deckName"`
	Inks        []string `json:"inks"`
	CardCount   int      `json:"cardCount"`
	PlayerImage *string  `json:"playerImage"`
	MatchID     int64    `json:"matchId"`
	TeamA       string   `json:"teamA"`
	TeamB       string   `json:"teamB"`
	Spieltag    *string  `json:"spieltag"`
	Division    string   `json:"division"`

	PlayerSlug  string  `json:"playerSlug"`
	Nickname    *string `json:"nickname"`
	TeamSlug    string  `json:"teamSlug"`
	SlugA       string  `json:"slugA"`
	SlugB       string  `json:"slugB"`
	Ink         string  `json:"ink"`
	Season      int64   `json:"season"`
	DivisionNo  int     `json:"divisionNo"`
	Stage       string  `json:"stage"`
	StageLabel  *string `json:"stageLabel"`
	ScheduledAt *string `json:"scheduledAt"`
	Slot        int     `json:"slot"`
}

func matchdayString(m store.DeckMatch) *string {
	if m.Stage != "regular" || m.MatchdayNo == nil {
		return nil
	}
	s := strconv.Itoa(*m.MatchdayNo)
	return &s
}

func newDeckListItem(d store.Deck) deckListItem {
	m := d.Match
	return deckListItem{
		ID: d.ID, Player: d.Owner.Name, Team: d.Team.Name, DeckName: d.Name, Inks: league.Inks(d.Inks),
		CardCount: decks.Parse(d.List).Total(), MatchID: m.ID, TeamA: m.TeamA.Name, TeamB: m.TeamB.Name,
		Spieltag: matchdayString(m), Division: strconv.Itoa(m.Division),
		PlayerSlug: d.Owner.Slug, Nickname: d.Owner.Nickname, TeamSlug: d.Team.Slug, SlugA: m.TeamA.Slug,
		SlugB: m.TeamB.Slug, Ink: d.Inks, Season: m.SeasonID, DivisionNo: m.Division, Stage: m.Stage,
		StageLabel: stageLabel(m.Stage), ScheduledAt: m.ScheduledAt, Slot: d.Slot,
	}
}

type decksResponse struct {
	Decks []deckListItem `json:"decks"`

	Season        *int64         `json:"season"`
	CurrentSeason *int64         `json:"currentSeason"`
	SeasonOptions []store.Season `json:"seasonOptions"`
	GeneratedAt   int64          `json:"generatedAt"`
}

// decks lists a season's public decks (?season=, the current one by default),
// newest match first. Filtering is the client's: a season has a few hundred.
func (a *API) decks(w http.ResponseWriter, r *http.Request) error {
	sc, err := a.seasons(r)
	if err != nil {
		return err
	}
	resp := decksResponse{Decks: []deckListItem{}, Season: seasonID(sc.selected), CurrentSeason: seasonID(sc.current),
		SeasonOptions: sc.all, GeneratedAt: time.Now().UnixMilli()}
	if sc.selected != nil {
		list, err := a.store.PublicDecks(r.Context(), store.DeckFilter{Season: &sc.selected.ID})
		if err != nil {
			return err
		}
		for _, d := range list {
			resp.Decks = append(resp.Decks, newDeckListItem(d))
		}
	}
	writeJSON(w, resp)
	return nil
}

// decklistsStatus is the original's switch for showing decklists. Seasons get
// their own setting with the content tables; until then they are public.
func (a *API) decklistsStatus(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, struct {
		Enabled bool `json:"enabled"`
	}{true})
	return nil
}

type deckCard struct {
	Name     string  `json:"name"`
	Count    int     `json:"count"`
	Cost     *int    `json:"cost"`
	Ink      *string `json:"ink"`
	Inkable  *bool   `json:"inkable"`
	ImageURL *string `json:"imageUrl"`

	// Null for a line that names no known card.
	CardID *string  `json:"cardId"`
	Inks   []string `json:"inks"`
	Song   bool     `json:"song"`
	Set    *string  `json:"set"`
	Number *string  `json:"number"`
	Rarity *string  `json:"rarity"`
}

type deckGroup struct {
	Type  string     `json:"type"`
	Cards []deckCard `json:"cards"`

	Count int `json:"count"`
}

type deckCounts struct {
	Total     int            `json:"total"`
	Distinct  int            `json:"distinct"`
	Inkable   int            `json:"inkable"`
	Uninkable int            `json:"uninkable"`
	ByType    map[string]int `json:"byType"`

	Unknown int `json:"unknown"`
}

type deckMatch struct {
	ID       int64   `json:"id"`
	TeamA    string  `json:"teamA"`
	TeamB    string  `json:"teamB"`
	Spieltag *string `json:"spieltag"`
	Division string  `json:"division"`

	SlugA       string  `json:"slugA"`
	SlugB       string  `json:"slugB"`
	Season      int64   `json:"season"`
	SeasonName  string  `json:"seasonName"`
	DivisionNo  int     `json:"divisionNo"`
	Stage       string  `json:"stage"`
	StageLabel  *string `json:"stageLabel"`
	ScheduledAt *string `json:"scheduledAt"`
	Label       string  `json:"label"`
}

type deckDetailResponse struct {
	ID          int64             `json:"id"`
	Player      string            `json:"player"`
	Team        string            `json:"team"`
	DeckName    *string           `json:"deckName"`
	PlayerImage *string           `json:"playerImage"`
	Inks        []string          `json:"inks"`
	Match       deckMatch         `json:"match"`
	Counts      deckCounts        `json:"counts"`
	Curve       []decks.CostCount `json:"curve"`
	Groups      []deckGroup       `json:"groups"`
	PdfURL      string            `json:"pdfUrl"`

	PlayerSlug string  `json:"playerSlug"`
	Nickname   *string `json:"nickname"`
	TeamSlug   string  `json:"teamSlug"`
	Ink        string  `json:"ink"`
	Slot       int     `json:"slot"`
	// Lines of the submitted list that name no card, such as headers.
	Skipped     []string `json:"skipped"`
	GeneratedAt int64    `json:"generatedAt"`
}

// unknownType is the group of lines that name no known card.
const unknownType = "Unknown"

func newDeckCard(e decks.Entry) deckCard {
	dc := deckCard{Name: e.Name, Count: e.Count, Inks: []string{}}
	c := e.Card
	if c == nil {
		return dc
	}
	ink := league.InkLabel(c.Ink)
	dc.Name, dc.Cost, dc.Inkable, dc.CardID, dc.Inks, dc.Song = c.FullName(), &c.Cost, &c.Inkable, &c.ID, league.Inks(c.Ink), c.IsSong()
	dc.Set, dc.Number, dc.Rarity = &c.SetCode, &c.Number, &c.Rarity
	if ink != "" {
		dc.Ink = &ink
	}
	if c.HasImage {
		u := "/media/cards/" + c.ID
		dc.ImageURL = &u
	}
	return dc
}

func (a *API) deck(w http.ResponseWriter, r *http.Request) error {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return BadRequest("Die Deck-ID muss eine positive Zahl sein")
	}
	ctx := r.Context()
	d, err := a.store.PublicDeck(ctx, id)
	if err != nil {
		return err
	}
	if d == nil {
		return NotFound("Dieses Deck gibt es nicht oder es ist noch nicht öffentlich")
	}
	list := decks.Parse(d.List)
	keys := make([]string, len(list.Lines))
	for i, l := range list.Lines {
		keys[i] = l.Key
	}
	cards, err := a.store.CardsByKey(ctx, keys)
	if err != nil {
		return err
	}
	built := decks.Build(list, cards)

	m := d.Match
	resp := deckDetailResponse{
		ID: d.ID, Player: d.Owner.Name, Team: d.Team.Name, DeckName: d.Name, Inks: league.Inks(d.Inks),
		Match: deckMatch{ID: m.ID, TeamA: m.TeamA.Name, TeamB: m.TeamB.Name, Spieltag: matchdayString(m),
			Division: strconv.Itoa(m.Division), SlugA: m.TeamA.Slug, SlugB: m.TeamB.Slug, Season: m.SeasonID,
			SeasonName: m.SeasonName, DivisionNo: m.Division, Stage: m.Stage, StageLabel: stageLabel(m.Stage),
			ScheduledAt: m.ScheduledAt, Label: matchLabelOf(m.TeamA.Name, m.TeamB.Name, m.Stage, m.MatchdayNo)},
		Counts: deckCounts{Total: built.Total, Distinct: built.Distinct, Inkable: built.Inkable,
			Uninkable: built.Uninkable, ByType: built.ByType, Unknown: built.Unknown},
		Curve: built.Curve, Groups: []deckGroup{}, PdfURL: publicDeckPDF(d.ID), PlayerSlug: d.Owner.Slug, Nickname: d.Owner.Nickname,
		TeamSlug: d.Team.Slug, Ink: d.Inks, Slot: d.Slot, Skipped: []string{}, GeneratedAt: time.Now().UnixMilli(),
	}
	for _, g := range built.Groups {
		dg := deckGroup{Type: g.Type, Cards: []deckCard{}, Count: g.Count}
		if dg.Type == "" {
			dg.Type = unknownType
		}
		for _, e := range g.Entries {
			dg.Cards = append(dg.Cards, newDeckCard(e))
		}
		resp.Groups = append(resp.Groups, dg)
	}
	for _, s := range built.Skipped {
		resp.Skipped = append(resp.Skipped, s.Text)
	}
	writeJSON(w, resp)
	return nil
}

// DeckTitle is a deck page's title and description for the SPA's head, or ok
// false if there is no such public deck.
func (a *API) DeckTitle(r *http.Request, id int64) (title, description string, ok bool, err error) {
	d, err := a.store.PublicDeck(r.Context(), id)
	if err != nil || d == nil {
		return "", "", false, err
	}
	title = "Deck von " + d.Owner.Name
	if d.Name != nil {
		title = *d.Name + " von " + d.Owner.Name
	}
	m := d.Match
	description = league.InkLabel(d.Inks) + ", gespielt für " + d.Team.Name + " in " +
		matchLabelOf(m.TeamA.Name, m.TeamB.Name, m.Stage, m.MatchdayNo) + " (" + m.SeasonName + ")."
	return title, description, true, nil
}
