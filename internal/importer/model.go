// Package importer reads the original league site's public JSON and imports it.
package importer

import (
	"bytes"
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Text is a value the original sends as a string or a number depending on the
// endpoint: a division is "1" or "Division 1", a spieltag "3" or "Finale".
type Text string

func (t *Text) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	switch {
	case bytes.Equal(b, []byte("null")):
		*t = ""
		return nil
	case len(b) > 0 && b[0] == '"':
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*t = Text(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*t = Text(n.String())
	return nil
}

// Int is the value as a number, if it is one ("3", not "Finale").
func (t Text) Int() (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(string(t)))
	return n, err == nil
}

// DivisionNo reads "2" as well as "Division 2".
func (t Text) DivisionNo() (int, bool) {
	return Text(strings.TrimPrefix(strings.TrimSpace(string(t)), "Division ")).Int()
}

// Flag is a boolean the original sends as true/false or 1/0.
type Flag bool

func (f *Flag) UnmarshalJSON(b []byte) error {
	switch s := string(bytes.TrimSpace(b)); s {
	case "true":
		*f = true
	case "false", "null":
		*f = false
	default:
		n, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return err
		}
		*f = n != 0
	}
	return nil
}

var (
	combiningMarks = regexp.MustCompile(`\p{Mn}+`)
	apostrophes    = regexp.MustCompile("['’‚`´]")
	nonSlug        = regexp.MustCompile(`[^a-z0-9]+`)
	foldedLetters  = strings.NewReplacer(
		"à", "a", "á", "a", "â", "a", "ã", "a", "ä", "a", "å", "a",
		"ç", "c", "è", "e", "é", "e", "ê", "e", "ë", "e",
		"ì", "i", "í", "i", "î", "i", "ï", "i", "ñ", "n",
		"ò", "o", "ó", "o", "ô", "o", "õ", "o", "ö", "o",
		"ù", "u", "ú", "u", "û", "u", "ü", "u", "ý", "y", "ÿ", "y",
	)
)

// TeamSlug derives a team's slug from its name as the original's frontend does
// (lowercase, accents dropped, apostrophes removed, other runs of non-alphanumerics
// to "-"). Without Unicode normalisation only the common precomposed Latin
// letters lose their accents.
func TeamSlug(name string) string {
	s := foldedLetters.Replace(strings.ToLower(name))
	s = combiningMarks.ReplaceAllString(s, "")
	s = apostrophes.ReplaceAllString(s, "")
	s = nonSlug.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// Standings is /api/table/:division?season=. Seasons and CurrentSeason are the
// same in every response.
type Standings struct {
	Division      Text           `json:"division"`
	Rows          []StandingsRow `json:"rows"`
	Season        int            `json:"season"`
	CurrentSeason int            `json:"currentSeason"`
	Seasons       []int          `json:"seasons"`
}

type StandingsRow struct {
	Team       string  `json:"team"`
	Played     int     `json:"played"`
	Wins       int     `json:"wins"`
	Draws      int     `json:"draws"`
	Losses     int     `json:"losses"`
	GameWins   int     `json:"gameWins"`
	GameLosses int     `json:"gameLosses"`
	Points     int     `json:"points"`
	Rank       int     `json:"rank"`
	LogoSlug   *string `json:"logoSlug"`
}

// Team is an entry of /api/teams, which lists today's teams only.
type Team struct {
	ID        int     `json:"id"`
	Name      string  `json:"name"`
	Short     *string `json:"short"`
	Division  Text    `json:"division"`
	LogoSlug  *string `json:"logoSlug"`
	LogoScale float64 `json:"logoScale"`
	Active    Flag    `json:"active"`
	SortOrder int     `json:"sortOrder"`
}

type MatchList struct {
	Matches []MatchListing `json:"matches"`
}

// MatchListing is an entry of /api/public/matches. Its sides may be the other
// way round than in the match's detail.
type MatchListing struct {
	ID         int     `json:"id"`
	Season     int     `json:"season"`
	TeamA      string  `json:"teamA"`
	TeamB      string  `json:"teamB"`
	LogoA      *string `json:"logoA"`
	LogoB      *string `json:"logoB"`
	Division   Text    `json:"division"`
	MatchDate  *string `json:"matchDate"`
	Published  bool    `json:"published"`
	Spieltag   Text    `json:"spieltag"`
	IsPlayoff  bool    `json:"isPlayoff"`
	StageLabel *string `json:"stageLabel"`
	StreamURL  *string `json:"streamUrl"`
	IsLive     bool    `json:"isLive"`
	Featured   bool    `json:"featured"`
	WinsA      int     `json:"winsA"`
	WinsB      int     `json:"winsB"`
	HasResult  bool    `json:"hasResult"`
}

// MatchDetail is /api/public/match/:id. Mode "recap" has the tables and decks;
// mode "preview" (a match not yet played) has the team names only, plus LogoA/B.
type MatchDetail struct {
	Mode          string       `json:"mode"`
	ID            int          `json:"id"`
	TeamA         TeamRef      `json:"teamA"`
	TeamB         TeamRef      `json:"teamB"`
	LogoA         *string      `json:"logoA"`
	LogoB         *string      `json:"logoB"`
	Division      Text         `json:"division"`
	DivisionLabel *string      `json:"divisionLabel"`
	Spieltag      Text         `json:"spieltag"`
	MatchDate     *string      `json:"matchDate"`
	IsPlayoff     bool         `json:"isPlayoff"`
	ScoreA        int          `json:"scoreA"`
	ScoreB        int          `json:"scoreB"`
	Tables        []MatchTable `json:"tables"`
	StreamURL     *string      `json:"streamUrl"`
	IsLive        bool         `json:"isLive"`
	Decks         MatchDecks   `json:"decks"`
}

// TeamRef is an object in a recap and only the team's name in a preview.
type TeamRef struct {
	Name     string  `json:"name"`
	Slug     string  `json:"slug"`
	LogoSlug *string `json:"logoSlug"`
}

func (r *TeamRef) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '"' {
		*r = TeamRef{}
		return json.Unmarshal(b, &r.Name)
	}
	type plain TeamRef
	return json.Unmarshal(b, (*plain)(r))
}

// MatchTable is one table; Tisch counts from 1. A table nobody played has empty
// sides and no games.
type MatchTable struct {
	Tisch     int         `json:"tisch"`
	IsDecider bool        `json:"isDecider"`
	A         TableSide   `json:"a"`
	B         TableSide   `json:"b"`
	Games     []MatchGame `json:"games"`
	HasResult bool        `json:"hasResult"`
}

type TableSide struct {
	Player     string  `json:"player"`
	PlayerSlug *string `json:"playerSlug"`
	ImageURL   *string `json:"imageUrl"`
	// A combo id in the original's ink order, e.g. "ruby_amethyst".
	Ink      *string `json:"ink"`
	InkLabel *string `json:"inkLabel"`
	Wins     int     `json:"wins"`
}

type MatchGame struct {
	GameNumber int `json:"gameNumber"`
	// "A", "B" or "D" (a drawn overtime game).
	Winner   string `json:"winner"`
	Overtime bool   `json:"overtime"`
}

type MatchDecks struct {
	A []MatchDeck `json:"a"`
	B []MatchDeck `json:"b"`
}

type MatchDeck struct {
	SlotIndex  int      `json:"slotIndex"`
	PlayerName string   `json:"playerName"`
	DeckName   *string  `json:"deckName"`
	Inks       []string `json:"inks"`
	CardCount  int      `json:"cardCount"`
	ImageURL   string   `json:"imageUrl"`
	PdfURL     string   `json:"pdfUrl"`
}

// DeckID is the deck's id, which a match detail only carries in ImageURL
// ("/api/deck-image/<id>").
func (d MatchDeck) DeckID() (int, bool) {
	u, err := url.Parse(d.ImageURL)
	if err != nil {
		return 0, false
	}
	rest, ok := strings.CutPrefix(u.Path, "/api/deck-image/")
	if !ok {
		return 0, false
	}
	return Text(rest).Int()
}

// EloRanking is /api/public/elo?season=: every rostered player of the season,
// including those without games.
type EloRanking struct {
	Season           int           `json:"season"`
	CurrentSeason    int           `json:"currentSeason"`
	IsCurrent        bool          `json:"isCurrent"`
	StartElo         int           `json:"startElo"`
	KFactor          int           `json:"kFactor"`
	IncludesPlayoffs bool          `json:"includesPlayoffs"`
	Divisions        []EloDivision `json:"divisions"`
}

type EloDivision struct {
	Division Text        `json:"division"`
	Players  []EloPlayer `json:"players"`
}

type EloPlayer struct {
	// One per team and season in the original, so not a person's id.
	PlayerID int     `json:"playerId"`
	Slug     string  `json:"slug"`
	Name     string  `json:"name"`
	TeamName string  `json:"teamName"`
	Division Text    `json:"division"`
	ImageURL *string `json:"imageUrl"`
	Elo      float64 `json:"elo"`
	Peak     float64 `json:"peak"`
	Games    int     `json:"games"`
	Wins     int     `json:"wins"`
	Losses   int     `json:"losses"`
	Rank     int     `json:"rank"`
	LogoSlug *string `json:"logoSlug"`
}

// Postseason is /api/public/postseason?season=.
type Postseason struct {
	Season     int                  `json:"season"`
	Divisions  []PostseasonDivision `json:"divisions"`
	Relegation []Relegation         `json:"relegation"`
}

type PostseasonDivision struct {
	Division    Text      `json:"division"`
	Semi1       *Knockout `json:"semi1"`
	Semi2       *Knockout `json:"semi2"`
	Final       *Knockout `json:"final"`
	Third       *Knockout `json:"third"`
	HasPlayoffs bool      `json:"hasPlayoffs"`
}

type Knockout struct {
	TeamA     string  `json:"teamA"`
	TeamB     string  `json:"teamB"`
	Winner    *string `json:"winner"`
	Published bool    `json:"published"`
	MatchDate *string `json:"matchDate"`
	StreamURL *string `json:"streamUrl"`
	IsLive    bool    `json:"isLive"`
}

// Relegation is a relegation match. Its ids are its own, not match ids, and
// there are no games: only the winning side.
type Relegation struct {
	ID         int     `json:"id"`
	Type       string  `json:"type"`
	TeamA      string  `json:"teamA"`
	TeamB      string  `json:"teamB"`
	LogoA      *string `json:"logoA"`
	LogoB      *string `json:"logoB"`
	Winner     *string `json:"winner"`
	WinnerTeam *string `json:"winnerTeam"`
	// Unix milliseconds.
	ScheduledAt *int64  `json:"scheduledAt"`
	ResolvedAt  *int64  `json:"resolvedAt"`
	Notes       *string `json:"notes"`
}

// Stats is the part of /api/public/stats?season= the import uses.
type Stats struct {
	Season        int            `json:"season"`
	AvailableSets []SetSpieltage `json:"availableSets"`
}

type SetSpieltage struct {
	SetNumber int    `json:"setNumber"`
	Label     string `json:"label"`
	Spieltage []int  `json:"spieltage"`
}

type Calendar struct {
	Events []CalendarEvent `json:"events"`
}

// CalendarEvent is an entry of /api/public/calendar-events. A matchday may be
// split over several entries, or missing.
type CalendarEvent struct {
	Date     string  `json:"date"`
	EndDate  *string `json:"endDate"`
	Type     string  `json:"type"`
	Season   *int    `json:"season"`
	Spieltag Text    `json:"spieltag"`
	Title    string  `json:"title"`
}

type DeckList struct {
	Decks []DeckListing `json:"decks"`
}

type DeckListing struct {
	ID          int      `json:"id"`
	Player      string   `json:"player"`
	Team        string   `json:"team"`
	DeckName    *string  `json:"deckName"`
	Inks        []string `json:"inks"`
	CardCount   int      `json:"cardCount"`
	PlayerImage *string  `json:"playerImage"`
	MatchID     int      `json:"matchId"`
	TeamA       string   `json:"teamA"`
	TeamB       string   `json:"teamB"`
	Spieltag    Text     `json:"spieltag"`
	Division    Text     `json:"division"`
}

// Deck is /api/public/deck/:id.
type Deck struct {
	ID          int         `json:"id"`
	Player      string      `json:"player"`
	Team        string      `json:"team"`
	DeckName    *string     `json:"deckName"`
	PlayerImage *string     `json:"playerImage"`
	Inks        []string    `json:"inks"`
	Match       DeckMatch   `json:"match"`
	Groups      []DeckGroup `json:"groups"`
}

type DeckMatch struct {
	ID       int    `json:"id"`
	TeamA    string `json:"teamA"`
	TeamB    string `json:"teamB"`
	Spieltag Text   `json:"spieltag"`
	Division Text   `json:"division"`
}

type DeckGroup struct {
	Type  string     `json:"type"`
	Cards []DeckCard `json:"cards"`
}

type DeckCard struct {
	Name    string  `json:"name"`
	Count   int     `json:"count"`
	Cost    int     `json:"cost"`
	Ink     *string `json:"ink"`
	Inkable bool    `json:"inkable"`
}

// PlayerIndex is /api/players/index: the current season's players.
type PlayerIndex struct {
	Season  int             `json:"season"`
	Players []PlayerSummary `json:"players"`
}

type PlayerSummary struct {
	Slug     string     `json:"slug"`
	Name     string     `json:"name"`
	Role     *string    `json:"role"`
	ImageURL *string    `json:"imageUrl"`
	Team     *TeamBrief `json:"team"`
}

type TeamBrief struct {
	Name     string  `json:"name"`
	Short    *string `json:"short"`
	LogoSlug *string `json:"logoSlug"`
	Division Text    `json:"division"`
}

// PlayerPage is /api/player/:slug, which answers 404 for some slugs that
// appear elsewhere.
type PlayerPage struct {
	Slug        string             `json:"slug"`
	Player      PlayerInfo         `json:"player"`
	CurrentTeam *TeamBrief         `json:"currentTeam"`
	TeamHistory []TeamHistoryEntry `json:"teamHistory"`
}

type PlayerInfo struct {
	Name     string  `json:"name"`
	Nickname *string `json:"nickname"`
	Discord  *string `json:"discord"`
	ImageURL *string `json:"imageUrl"`
	Role     *string `json:"role"`
}

type TeamHistoryEntry struct {
	Season    int       `json:"season"`
	Team      TeamBrief `json:"team"`
	Role      *string   `json:"role"`
	IsCurrent bool      `json:"isCurrent"`
}

// TeamPage is /api/public/team/:slug, for the current season only.
type TeamPage struct {
	Team    TeamPageTeam    `json:"team"`
	Season  int             `json:"season"`
	Captain *Person         `json:"captain"`
	Players []PlayerSummary `json:"players"`
	Socials *TeamSocials    `json:"socials"`
}

// TeamSocials is what the team entered, not necessarily a URL.
type TeamSocials struct {
	Homepage  *string `json:"homepage"`
	Instagram *string `json:"instagram"`
	Twitch    *string `json:"twitch"`
	YouTube   *string `json:"youtube"`
	Twitter   *string `json:"twitter"`
}

type TeamPageTeam struct {
	Name     string  `json:"name"`
	Slug     string  `json:"slug"`
	Short    *string `json:"short"`
	Division Text    `json:"division"`
	LogoSlug *string `json:"logoSlug"`
}

type Person struct {
	Name     string  `json:"name"`
	ImageURL *string `json:"imageUrl"`
}

type StreamerList struct {
	Streamers []Streamer `json:"streamers"`
}

// Streamer is an entry of /api/public/streamers.
type Streamer struct {
	ID        int     `json:"id"`
	Name      string  `json:"name"`
	Slug      string  `json:"slug"`
	PhotoURL  *string `json:"photoUrl"`
	Bio       *string `json:"bio"`
	Twitch    *string `json:"twitch"`
	YouTube   *string `json:"youtube"`
	Instagram *string `json:"instagram"`
	TwitterX  *string `json:"twitterX"`
	Facebook  *string `json:"facebook"`
	StreamURL *string `json:"streamUrl"`
}

type StreamList struct {
	Streams []Stream `json:"streams"`
}

// Stream is an entry of /api/public/streams, of every season. It names its
// match only by date and teams (a show match has none) and its streamer only
// by name.
type Stream struct {
	ID           int     `json:"id"`
	StreamDate   string  `json:"streamDate"`
	Division     Text    `json:"division"`
	Spieltag     Text    `json:"spieltag"`
	TeamAName    string  `json:"teamAName"`
	TeamBName    string  `json:"teamBName"`
	MainStreamer string  `json:"mainStreamer"`
	CoStreamer   *string `json:"coStreamer"`
	// "ltd1", "ltd2", "own" or null.
	ChannelType *string `json:"channelType"`
	StreamURL   *string `json:"streamUrl"`
	VodURL      *string `json:"vodUrl"`
}

// TournamentCurrent is /api/public/tournament-current: the original's
// qualifier with its standings and rounds.
type TournamentCurrent struct {
	Tournament *TournamentInfo      `json:"tournament"`
	Standings  []TournamentStanding `json:"standings"`
	Rounds     []TournamentRound    `json:"rounds"`
}

type TournamentInfo struct {
	ID            int    `json:"id"`
	Name          string `json:"name"`
	Slug          string `json:"slug"`
	Status        string `json:"status"`
	CurrentRound  int    `json:"currentRound"`
	RoundsTotal   int    `json:"roundsTotal"`
	GamesPerMatch int    `json:"gamesPerMatch"`
	PublicVisible Flag   `json:"publicVisible"`
	// Unix milliseconds; the last round's timer once the tournament is over.
	TimerEndsAt    *int64 `json:"timerEndsAt"`
	DecksPublished Flag   `json:"decksPublished"`
}

// TournamentStanding's ID is the participant's. Wins and Played include byes.
type TournamentStanding struct {
	ID          int     `json:"id"`
	Name        string  `json:"name"`
	Seed        int     `json:"seed"`
	Rank        int     `json:"rank"`
	Wins        int     `json:"wins"`
	Losses      int     `json:"losses"`
	Draws       int     `json:"draws"`
	Byes        int     `json:"byes"`
	MatchPoints int     `json:"matchPoints"`
	OMW         float64 `json:"omw"`
	GW          float64 `json:"gw"`
	OGW         float64 `json:"ogw"`
	Played      int     `json:"played"`
	Dropped     Flag    `json:"dropped"`
}

type TournamentRound struct {
	Round    int                 `json:"round"`
	Status   string              `json:"status"`
	Pairings []TournamentPairing `json:"pairings"`
}

// TournamentPairing is a bye when BParticipantID is nil.
type TournamentPairing struct {
	ID              int     `json:"id"`
	Table           *int    `json:"table"`
	TeamA           string  `json:"teamA"`
	AParticipantID  int     `json:"aParticipantId"`
	BParticipantID  *int    `json:"bParticipantId"`
	TeamB           *string `json:"teamB"`
	AGameWins       int     `json:"aGameWins"`
	BGameWins       int     `json:"bGameWins"`
	IntentionalDraw Flag    `json:"intentionalDraw"`
	// "confirmed" once the result counts.
	ResultStatus string `json:"resultStatus"`
	Outcome      string `json:"outcome"`
}
