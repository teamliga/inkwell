package api

import (
	"cmp"
	"context"
	"errors"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"inkwell/internal/elo"
	"inkwell/internal/league"
	"inkwell/internal/store"
)

type eloPlayer struct {
	PlayerID int64   `json:"playerId"`
	Name     string  `json:"name"`
	TeamName string  `json:"teamName"`
	Slug     string  `json:"slug"`
	Division string  `json:"division"`
	ImageURL *string `json:"imageUrl"`
	Elo      int     `json:"elo"`
	Games    int     `json:"games"`
	Wins     int     `json:"wins"`
	Losses   int     `json:"losses"`
	Peak     int     `json:"peak"`
	LogoSlug *string `json:"logoSlug"`
	Rank     int     `json:"rank"`

	Draws      int    `json:"draws"`
	TeamSlug   string `json:"teamSlug"`
	DivisionNo int    `json:"divisionNo"`
}

type eloDivision struct {
	Division string      `json:"division"`
	Players  []eloPlayer `json:"players"`

	DivisionNo int `json:"divisionNo"`
}

type eloResponse struct {
	Season           *int64        `json:"season"`
	CurrentSeason    *int64        `json:"currentSeason"`
	IsCurrent        bool          `json:"isCurrent"`
	AvailableSeasons []int64       `json:"availableSeasons"`
	StartElo         int           `json:"startElo"`
	KFactor          int           `json:"kFactor"`
	IncludesPlayoffs bool          `json:"includesPlayoffs"`
	Divisions        []eloDivision `json:"divisions"`
	GeneratedAt      int64         `json:"generatedAt"`

	SeasonOptions []store.Season `json:"seasonOptions"`
	// Set for a dach2027 season only, so legacy responses keep their shape:
	// "bo3", each individual Bo3 rated once, a timed draw half.
	Format       string `json:"format,omitempty"`
	RatingMethod string `json:"ratingMethod,omitempty"`
	// Set for a dach2027 season only.
	Qualifier *eloQualifier `json:"qualifier,omitempty"`
}

// Status values of eloQualifier.
const (
	// No dach2027 qualifier is rated for the season.
	eloQualifierNone = "none"
	// Every confirmed pairing's individual Bo3s are entered and rated.
	eloQualifierRated = "rated"
	// Some confirmed pairing has no entered Bo3s: the qualifier is left out,
	// so the ratings are incomplete.
	eloQualifierMissing = "missing"
	// Entered Bo3s fail their checks: the qualifier is left out.
	eloQualifierInvalid = "invalid"
)

// eloQualifier says whether a dach2027 season's qualifier Bo3s are in its
// ratings. Provisional: season-4.md counts them pending the council.
type eloQualifier struct {
	Status      string `json:"status"`
	Provisional bool   `json:"provisional"`
	Tournaments int    `json:"tournaments"`
	// Confirmed pairings without entered Bo3s, when known.
	MissingPairings []int64 `json:"missingPairings"`
}

// The division of players whose team played only a rated qualifier.
const eloQualifierDivision = 0

var eloScore = map[string]float64{"a": 1, "b": 0, "draw": 0.5}

// eloRanking is /api/public/elo?season=: every player of the season by rating,
// per division, the original's shape (see eloDivisions).
func (a *API) eloRanking(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	sc, err := a.seasons(r)
	if err != nil {
		return err
	}
	resp := eloResponse{Season: seasonID(sc.selected), CurrentSeason: seasonID(sc.current), AvailableSeasons: sc.ids(),
		Divisions: []eloDivision{}, SeasonOptions: sc.all, GeneratedAt: time.Now().UnixMilli()}
	if sc.selected == nil {
		writeJSON(w, resp)
		return nil
	}
	resp.IsCurrent = sc.selected.Current
	e, err := a.eloSeason(ctx, sc.selected.ID)
	if err != nil {
		return err
	}
	cfg := e.cfg
	resp.StartElo, resp.KFactor, resp.IncludesPlayoffs = cfg.Start, cfg.K, cfg.IncludesPlayoffs
	resp.Divisions = e.divisions
	if e.format == league.FormatDACH2027 {
		resp.Format, resp.RatingMethod, resp.Qualifier = string(e.format), "bo3", e.qualifier
	}
	writeJSON(w, resp)
	return nil
}

func (a *API) eloDivisions(ctx context.Context, seasonID int64) (store.EloSettings, []eloDivision, error) {
	e, err := a.eloSeason(ctx, seasonID)
	return e.cfg, e.divisions, err
}

type eloSeasonRating struct {
	cfg       store.EloSettings
	format    league.CompetitionFormat
	divisions []eloDivision
	qualifier *eloQualifier
}

// eloSeason replays a season's results and ranks its players per division:
// single games in a legacy season, individual Bo3s in a dach2027 one.
// Ratings are replayed on every request (a season is a few hundred games), so
// result corrections apply at once. A rostered player without games has the
// start rating; one only on a qualifier team is left out until they play.
func (a *API) eloSeason(ctx context.Context, seasonID int64) (eloSeasonRating, error) {
	out := eloSeasonRating{}
	var err error
	if out.cfg, err = a.store.EloSettings(ctx, seasonID); err != nil {
		return out, err
	}
	if out.format, err = a.store.SeasonCompetitionFormat(ctx, seasonID); err != nil {
		return out, err
	}
	cfg := out.cfg
	rating := elo.Config{Start: float64(cfg.Start), K: float64(cfg.K)}
	var ratings map[int64]*elo.Rating
	var players []store.SeasonPlayer
	if out.format == league.FormatDACH2027 {
		if ratings, players, err = a.dachEloRatings(ctx, seasonID, rating, &out); err != nil {
			return out, err
		}
		cfg = out.cfg
	} else {
		games, err := a.store.EloGames(ctx, seasonID, cfg.IncludesPlayoffs)
		if err != nil {
			return out, err
		}
		replay := make([]elo.Game, len(games))
		for i, g := range games {
			replay[i] = elo.Game{A: g.PlayerA, B: g.PlayerB, Score: eloScore[g.Winner]}
		}
		ratings = elo.Replay(rating, replay)
		if players, err = a.store.SeasonPlayers(ctx, seasonID, cfg.IncludesPlayoffs); err != nil {
			return out, err
		}
	}
	type rated struct {
		store.SeasonPlayer
		elo.Rating
	}
	byDivision := map[int][]rated{}
	for _, p := range players {
		rt := ratings[p.ID]
		if rt == nil {
			if p.Qualifier {
				continue
			}
			rt = &elo.Rating{Rating: float64(cfg.Start), Peak: float64(cfg.Start)}
		}
		byDivision[p.Division] = append(byDivision[p.Division], rated{p, *rt})
	}
	divs := make([]int, 0, len(byDivision))
	for d := range byDivision {
		divs = append(divs, d)
	}
	slices.SortFunc(divs, func(x, y int) int {
		return cmp.Or(cmp.Compare(boolInt(x == eloQualifierDivision), boolInt(y == eloQualifierDivision)), cmp.Compare(x, y))
	})
	out.divisions = []eloDivision{}
	for _, d := range divs {
		list := byDivision[d]
		// The original's order: displayed (rounded) rating, then games played, then name.
		slices.SortStableFunc(list, func(x, y rated) int {
			return cmp.Or(cmp.Compare(math.Round(y.Rating.Rating), math.Round(x.Rating.Rating)), y.Games-x.Games,
				strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), cmp.Compare(x.Slug, y.Slug))
		})
		label := league.DivisionName(d, out.format == league.FormatDACH2027)
		if d == eloQualifierDivision {
			label = "Qualifikation"
		}
		div := eloDivision{Division: label, DivisionNo: d, Players: make([]eloPlayer, 0, len(list))}
		for i, p := range list {
			div.Players = append(div.Players, eloPlayer{
				PlayerID: p.ID, Name: p.Name, TeamName: p.Team.Name, Slug: p.Slug, Division: div.Division, ImageURL: photoURL(p.Player),
				Elo: int(math.Round(p.Rating.Rating)), Games: p.Games, Wins: p.Wins, Losses: p.Losses,
				Peak: int(math.Round(p.Peak)), LogoSlug: logoSlug(p.Team), Rank: i + 1,
				Draws: p.Draws, TeamSlug: p.Team.Slug, DivisionNo: d,
			})
		}
		out.divisions = append(out.divisions, div)
	}
	return out, nil
}

// dachEloRatings rates a dach2027 season's league duels in every rated stage
// and the individual Bo3s of its rated qualifiers. A qualifier whose Bo3s are
// missing or fail their checks is left out and flagged in out.qualifier,
// rather than the page failing or showing ratings as if they were complete.
func (a *API) dachEloRatings(ctx context.Context, seasonID int64, rating elo.Config, out *eloSeasonRating) (map[int64]*elo.Rating, []store.SeasonPlayer, error) {
	stages := store.DachSeason4EloStages
	out.cfg.IncludesPlayoffs = stages("semi1") || stages("final")
	leagueRows, err := a.store.DachEloTables(ctx, seasonID, stages)
	if err != nil {
		return nil, nil, err
	}
	tournaments, err := a.store.DachQualifierTournaments(ctx, seasonID)
	if err != nil {
		return nil, nil, err
	}
	q := &eloQualifier{Status: eloQualifierNone, Provisional: len(tournaments) > 0, Tournaments: len(tournaments),
		MissingPairings: []int64{}}
	out.qualifier = q
	qualifierRows, err := a.store.DachQualifierEloTables(ctx, seasonID, a.store)
	var missing *store.QualifierBo3sMissingError
	switch {
	case errors.As(err, &missing):
		q.Status, q.MissingPairings = eloQualifierMissing, missing.Pairings
	case errors.Is(err, store.ErrQualifierBo3sUnavailable):
		q.Status = eloQualifierMissing
	case errors.Is(err, store.ErrInvalidQualifierBo3):
		q.Status = eloQualifierInvalid
	case err != nil:
		return nil, nil, err
	case len(tournaments) > 0:
		q.Status = eloQualifierRated
	}
	if q.Status != eloQualifierRated {
		qualifierRows = nil
	}
	rows, err := store.CombineDachEloTables(leagueRows, qualifierRows)
	if err != nil {
		return nil, nil, err
	}
	ratings, err := elo.ReplayBo3(rating, rows)
	if err != nil {
		return nil, nil, err
	}
	players, err := a.store.DachSeasonPlayers(ctx, seasonID, stages)
	if err != nil {
		return nil, nil, err
	}
	if q.Status == eloQualifierRated {
		listed := map[int64]bool{}
		for _, p := range players {
			listed[p.ID] = true
		}
		extra, err := a.store.DachQualifierPlayers(ctx, seasonID)
		if err != nil {
			return nil, nil, err
		}
		for _, p := range extra {
			if !listed[p.ID] && ratings[p.ID] != nil {
				players = append(players, p)
			}
		}
	}
	return ratings, players, nil
}
