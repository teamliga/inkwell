package importer

// Plan is what an import writes: every row derived from a Snapshot, before any
// database id exists. Rows reference each other by source_id (TeamSourceID,
// PlayerSourceID, …), and every reference names a row of the same plan. Season,
// match and deck ids are the original's and fixed; other ids are the database's.
// Pointers are nullable columns. Players are by canonical slug: aliases are
// already applied everywhere.
type Plan struct {
	Seasons     []SeasonRow
	Teams       []TeamRow
	SeasonTeams []SeasonTeamRow
	Players     []PlayerRow
	// Fully derived, so an imported season's rosters are replaced as a whole.
	Rosters   []RosterRow
	Matchdays []MatchdayRow
	Matches   []MatchRow
	Decks     []DeckRow
	Streamers []StreamerRow
	Streams   []StreamRow
	// The original's qualifier, if it is complete.
	Tournaments []TournamentRow
	Files       []FileRow
	// The aliases that changed a slug of the source: alias → canonical slug.
	Aliases map[string]string
	// Every team name seen in the source → its slug.
	TeamSlugByName map[string]string
	Warnings       []string
}

type SeasonRow struct {
	ID                  int64
	SourceID            string
	Name                string
	StartsOn            *string
	IsCurrent           bool
	PlayoffDivisions    int
	DirectMoves         int
	StartElo            int
	KFactor             int
	EloIncludesPlayoffs bool
}

// TeamRow's SourceID is "team:<id>", or "team:name:<name>" for a team the
// source only names. logo_path comes from the FileRow of kind logo. The links
// are https URLs; the publish consent is never imported.
type TeamRow struct {
	SourceID  string
	Slug      string
	Name      string
	Short     *string
	LogoScale float64
	Active    bool
	SortOrder int
	// Whether the links are known: only a fetched team page has them.
	HasLinks  bool
	Homepage  *string
	Instagram *string
	Twitch    *string
	YouTube   *string
	TwitterX  *string
}

type SeasonTeamRow struct {
	SeasonID     int64
	TeamSourceID string
	Division     int
	IsQualifier  bool
}

// PlayerRow's SourceID is "player:<canonical slug>". image_path comes from the
// FileRow of kind photo; discord and role aren't imported.
type PlayerRow struct {
	SourceID string
	Slug     string
	Name     string
	Nickname *string
}

type RosterRow struct {
	SeasonID       int64
	PlayerSourceID string
	TeamSourceID   string
	// "captain" or "player".
	Role string
}

type MatchdayRow struct {
	SourceID string
	SeasonID int64
	No       int
	DateFrom *string
	DateTo   *string
	SetNo    *int
}

// MatchRow's SourceID is "match:<id>", or "relegation:<season>:<id>" for a
// relegation match, numbered by the original's postseason. A relegation match
// with a match detail has that match's id as ID, like any match; one without
// has ID 0 (the database assigns it on the first import and SourceID finds it
// again). MatchdaySourceID is nil for knockout and relegation matches.
// is_live isn't imported (always 0); vod_url comes only from a StreamRow.
type MatchRow struct {
	ID               int64
	SourceID         string
	SeasonID         int64
	MatchdaySourceID *string
	// regular, semi1, semi2, final, third, div1_relegation or qualifier_relegation.
	Stage         string
	TeamASourceID string
	TeamBSourceID string
	// RFC 3339 in UTC.
	ScheduledAt *string
	Published   bool
	HasResult   bool
	// Set only when the games don't add up to the original's score: a relegation
	// match without a detail, or a match whose tables are missing.
	ScoreA    *int
	ScoreB    *int
	StreamURL *string
	Featured  bool
	// The match's pairings and games, which replace whatever the match had.
	Tables []PairingRow
}

// A PairingRow side without a player is nil.
type PairingRow struct {
	TableNo         int
	PlayerASourceID *string
	PlayerBSourceID *string
	DeckA           *int64
	DeckB           *int64
	// Sorted combo ids (league.Combo).
	InkA  *string
	InkB  *string
	Games []GameRow
}

// The original records neither awarded nor who was on the play, so they are
// always 0 and NULL.
type GameRow struct {
	GameNo int
	// "a", "b" or "draw"; a draw has Overtime set.
	Winner   string
	Overtime bool
}

// DeckRow's ID is the original's deck id. The team plays in the match.
type DeckRow struct {
	ID             int64
	SourceID       string
	MatchID        int64
	TeamSourceID   string
	Slot           int
	PlayerSourceID string
	Name           *string
	// A sorted combo id.
	Inks string
	// One "<count> <card name>" line per card, in the original's group order.
	List string
}

// StreamerRow's SourceID is "streamer:<id>". photo_path comes from the FileRow
// of kind streamer_photo. An imported streamer is public and has no account.
type StreamerRow struct {
	SourceID  string
	Slug      string
	Name      string
	Bio       *string
	Twitch    *string
	YouTube   *string
	Instagram *string
	TwitterX  *string
	Facebook  *string
	StreamURL *string
}

// StreamRow's SourceID is "stream:<id>". StreamURL and VodURL go to the match
// where it has none.
type StreamRow struct {
	SourceID         string
	MatchSourceID    string
	StreamerSourceID string
	CoStreamer       *string
	// ltd1, ltd2, own or nil.
	Channel   *string
	StreamURL *string
	VodURL    *string
}

// TournamentRow's SourceID is "tournament:<id>". Its participants, rounds and
// pairings replace the tournament's as a whole; it is always complete. The
// settings an admin can change here are written only when it is created.
type TournamentRow struct {
	SourceID    string
	Slug        string
	Name        string
	SeasonID    *int64
	Public      bool
	RoundsTotal int
	// RFC 3339 in UTC. StartsAt is also created_at, every round's started_at
	// and every result's confirmed_at.
	StartsAt     string
	FinishedAt   string
	Rounds       int
	Participants []ParticipantRow
	Pairings     []TPairingRow
}

type ParticipantRow struct {
	// The original's participant id, by which its standings name the team.
	OriginalID   int
	TeamSourceID string
	Seed         int
	// The last round the team played before it dropped; nil while it hasn't.
	DroppedAfter *int
}

// TPairingRow is a confirmed result. A bye has no table and no team B and is 6:0.
type TPairingRow struct {
	Round           int
	TableNo         *int
	TeamASourceID   string
	TeamBSourceID   *string
	GamesA, GamesB  int
	IntentionalDraw bool
}

const (
	FileLogo          = "logo"
	FilePhoto         = "photo"
	FileStreamerPhoto = "streamer_photo"
)

// FileRow is a file to download for a row: a team's logo (FileLogo, owner a
// team's source_id), a player's photo (FilePhoto, owner a player's) or a
// streamer's (FileStreamerPhoto). URL is as the source gives it, absolute or
// relative to the site.
type FileRow struct {
	Kind          string
	OwnerSourceID string
	URL           string
}
