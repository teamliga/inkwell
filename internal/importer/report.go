package importer

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"

	"inkwell/internal/api"
	"inkwell/internal/store"
	"inkwell/internal/swiss"
)

// Report compares what our API serves after the import with what the original
// served. Expected differences are explained ones, all from Inkwell keeping one
// ELO per person where the original keeps one per team and season: merged
// player identities, subs for another team, and players without a roster spot;
// and what an admin changed, which the import kept. Any other difference is a
// failure.
type Report struct {
	Checks   int
	Failures []string
	Expected []string
	// Of Expected, the differences that come from admin edits the import kept.
	Kept int
	// Not checks: the reasons for what is missing are the diff's warnings. Nil
	// when the source has no such list.
	Streamers, Streams *Count
}

// Count is how many rows of an original's list are here.
type Count struct{ Imported, Original int }

func (r *Report) Failed() bool { return len(r.Failures) > 0 }

func (r *Report) String() string {
	var b strings.Builder
	kept := ""
	if r.Kept > 0 {
		kept = fmt.Sprintf(", %d of them from admin edits", r.Kept)
	}
	fmt.Fprintf(&b, "%-*s%d checks, %d failures, %d expected differences%s\n", diffColumn, "verify",
		r.Checks, len(r.Failures), len(r.Expected), kept)
	for _, f := range r.Failures {
		fmt.Fprintf(&b, "  FAIL %s\n", f)
	}
	for _, e := range r.Expected {
		fmt.Fprintf(&b, "  expected %s\n", e)
	}
	count := func(c *Count, what string) string {
		if c == nil {
			return "no " + what + " (not in the source)"
		}
		return fmt.Sprintf("%d of %d %s", c.Imported, c.Original, what)
	}
	streams := count(r.Streamers, "streamers") + " and " + count(r.Streams, "streams") + " imported"
	if r.Streamers == nil && r.Streams == nil {
		streams = "not in the source, skipped"
	}
	fmt.Fprintf(&b, "%-*s%s\n", diffColumn, "streams", streams)
	return b.String()
}

// countStreams counts the snapshot's streamers and streams that are here. The
// transaction only reads and is rolled back.
func (v *verifier) countStreams(st *store.Store) error {
	count := func(tx *sql.Tx, path, table, prefix string, ids []int) (*Count, error) {
		if slices.Contains(v.snap.NotFound, path) {
			return nil, nil
		}
		want := map[string]bool{}
		for _, id := range ids {
			want[fmt.Sprintf("%s:%d", prefix, id)] = true
		}
		c := &Count{Original: len(ids)}
		err := eachRow(v.ctx, tx, "SELECT source_id FROM "+table+" WHERE source_id IS NOT NULL", func(row []string) {
			if want[row[0]] {
				c.Imported++
			}
		})
		return c, err
	}
	err := st.Write(v.ctx, func(tx *sql.Tx) error {
		var streamers, streams []int
		for _, s := range v.snap.Streamers {
			streamers = append(streamers, s.ID)
		}
		for _, s := range v.snap.Streams {
			streams = append(streams, s.ID)
		}
		var err error
		if v.report.Streamers, err = count(tx, streamersPath, "streamers", "streamer", streamers); err != nil {
			return err
		}
		if v.report.Streams, err = count(tx, streamsPath, "streams", "stream", streams); err != nil {
			return err
		}
		return errNoChange
	})
	if errors.Is(err, errNoChange) {
		return nil
	}
	return err
}

type ourTable struct {
	Rows []struct {
		Slug       string `json:"slug"`
		Played     int    `json:"played"`
		Wins       int    `json:"wins"`
		Draws      int    `json:"draws"`
		Losses     int    `json:"losses"`
		GameWins   int    `json:"gameWins"`
		GameLosses int    `json:"gameLosses"`
		Points     int    `json:"points"`
		Rank       int    `json:"rank"`
	} `json:"rows"`
}

type ourEloPlayer struct {
	Slug     string `json:"slug"`
	TeamName string `json:"teamName"`
	Elo      int    `json:"elo"`
	Peak     int    `json:"peak"`
	Games    int    `json:"games"`
	Wins     int    `json:"wins"`
	Losses   int    `json:"losses"`
	Rank     int    `json:"rank"`
}

type ourElo struct {
	StartElo         int   `json:"startElo"`
	KFactor          int   `json:"kFactor"`
	Prizes           []int `json:"prizes"`
	IncludesPlayoffs bool  `json:"includesPlayoffs"`
	Divisions        []struct {
		DivisionNo int            `json:"divisionNo"`
		Players    []ourEloPlayer `json:"players"`
	} `json:"divisions"`
}

const (
	residualElo  = 3
	residualRank = 2
)

type verifier struct {
	ctx     context.Context
	handler http.Handler
	snap    *Snapshot
	plan    *Plan
	report  *Report

	// Teams and players an admin edited: the plan's slug or name → ours.
	teamSlugs, teamNames, playerSlugs map[string]string
	edits                             store.AdminEdits
	// A plan team's source_id → the one of the row the import wrote it to.
	written map[string]string
	// Failures become expected differences: in a whole season, in a division's
	// table (editedDivisions), or for a player on a roster or in a match an
	// admin changed (editedPlayers, by our slug).
	seasonWide, lenient bool
	editedDivisions     map[int]bool
	editedPlayers       map[string]bool
}

// Verify serves st through our API in-process and compares every season's
// tables and ELO lists, and the qualifier's standings, with the snapshot.
// Teams and players an admin edited are compared under the slug and name they
// have here. What an admin's edits explain is expected: a season's tables and
// ELO list after a team's entry changed, its ELO list after its settings
// changed, the players on a roster an admin changed, and after a match was
// changed, the tables of its teams' divisions and the ELO rows of the players
// its games reach (matchPlayers).
func Verify(ctx context.Context, st *store.Store, snap *Snapshot, plan *Plan) (*Report, error) {
	edits, err := st.AdminEdits(ctx)
	if err != nil {
		return nil, err
	}
	v := &verifier{ctx: ctx, handler: api.New(st, "https://inkwell.invalid"), snap: snap, plan: plan, report: &Report{},
		teamSlugs: map[string]string{}, teamNames: map[string]string{}, playerSlugs: map[string]string{}, edits: edits}
	v.written = map[string]string{}
	for _, t := range plan.Teams {
		src, ok, err := st.ImportedTeamSource(ctx, t.SourceID, t.Slug, t.Name)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		v.written[t.SourceID] = src
		if e, ok := editedTeam(src, edits.Teams); ok {
			v.teamSlugs[t.Slug], v.teamNames[t.Name] = e.Slug, e.Name
		}
	}
	for _, p := range plan.Players {
		if slug, ok := edits.Players[p.SourceID]; ok {
			v.playerSlugs[p.Slug] = slug
		}
	}
	for _, st := range plan.SeasonTeams {
		if slices.Contains(edits.Removed[st.SeasonID], v.written[st.TeamSourceID]) {
			edits.Entries[st.SeasonID] = true
		}
	}
	for _, season := range snap.Seasons {
		s := int64(season)
		v.seasonWide = edits.Entries[s]
		v.editedDivisions = v.matchDivisions(s)
		if err := v.tables(season); err != nil {
			return nil, err
		}
		v.seasonWide = edits.Entries[s] || edits.Settings[s]
		v.lenient = v.seasonWide
		v.editedPlayers = v.onEditedRosters(s)
		maps.Copy(v.editedPlayers, v.matchPlayers(s))
		if err := v.elo(season); err != nil {
			return nil, err
		}
	}
	if err := v.countStreams(st); err != nil {
		return nil, err
	}
	if err := v.tournaments(st); err != nil {
		return nil, err
	}
	return v.report, nil
}

func editedTeam(sourceID string, teams []store.EditedTeam) (store.EditedTeam, bool) {
	i := slices.IndexFunc(teams, func(e store.EditedTeam) bool { return e.SourceID != "" && e.SourceID == sourceID })
	if i < 0 {
		return store.EditedTeam{}, false
	}
	return teams[i], true
}

// onEditedRosters is our slugs of the players on the rosters an admin changed
// in season, as they are here and as the plan has them.
func (v *verifier) onEditedRosters(season int64) map[string]bool {
	out := maps.Clone(v.edits.RosterPlayers[season])
	if out == nil {
		out = map[string]bool{}
	}
	edited := map[string]bool{}
	for _, t := range v.plan.Teams {
		if _, ok := editedTeam(v.written[t.SourceID], v.edits.RosterTeams[season]); ok {
			edited[t.SourceID] = true
		}
	}
	for _, r := range v.plan.Rosters {
		if r.SeasonID == season && edited[r.TeamSourceID] {
			out[v.canonical(strings.TrimPrefix(r.PlayerSourceID, "player:"))] = true
		}
	}
	return out
}

func (v *verifier) editedMatches(season int64) []MatchRow {
	var out []MatchRow
	for _, m := range v.plan.Matches {
		if m.SeasonID == season && slices.Contains(v.edits.Matches[season], m.SourceID) {
			out = append(out, m)
		}
	}
	return out
}

// matchDivisions is the divisions of the teams in the matches an admin changed
// in season, as they are here and as the plan has them.
func (v *verifier) matchDivisions(season int64) map[int]bool {
	out := maps.Clone(v.edits.MatchDivisions[season])
	if out == nil {
		out = map[int]bool{}
	}
	division := map[string]int{}
	for _, st := range v.plan.SeasonTeams {
		if st.SeasonID == season {
			division[st.TeamSourceID] = st.Division
		}
	}
	for _, m := range v.editedMatches(season) {
		for _, team := range []string{m.TeamASourceID, m.TeamBSourceID} {
			if d, ok := division[team]; ok {
				out[d] = true
			}
		}
	}
	return out
}

// matchPlayers is our slugs of the players who played in a match an admin
// changed in season, here or in the plan, and since every game moves both
// players' ratings, of everyone linked to them through the season's games.
func (v *verifier) matchPlayers(season int64) map[string]bool {
	out := maps.Clone(v.edits.MatchPlayers[season])
	if out == nil {
		out = map[string]bool{}
	}
	slug := func(sourceID string) string { return v.canonical(strings.TrimPrefix(sourceID, "player:")) }
	for _, m := range v.editedMatches(season) {
		for _, t := range m.Tables {
			for _, p := range []*string{t.PlayerASourceID, t.PlayerBSourceID} {
				if p != nil {
					out[slug(*p)] = true
				}
			}
		}
	}
	if len(out) == 0 {
		return out
	}
	opponents := map[string][]string{}
	for _, m := range v.plan.Matches {
		if m.SeasonID != season || !m.Published || !m.HasResult || strings.HasSuffix(m.Stage, "relegation") {
			continue
		}
		for _, t := range m.Tables {
			if t.PlayerASourceID != nil && t.PlayerBSourceID != nil && len(t.Games) > 0 {
				a, b := slug(*t.PlayerASourceID), slug(*t.PlayerBSourceID)
				opponents[a], opponents[b] = append(opponents[a], b), append(opponents[b], a)
			}
		}
	}
	queue := slices.Collect(maps.Keys(out))
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for _, o := range opponents[p] {
			if !out[o] {
				out[o] = true
				queue = append(queue, o)
			}
		}
	}
	return out
}

func (v *verifier) fail(format string, args ...any) {
	if v.lenient {
		v.report.Kept++
		v.expect(format+" (kept: admin edit)", args...)
		return
	}
	v.report.Failures = append(v.report.Failures, fmt.Sprintf(format, args...))
}

func (v *verifier) expect(format string, args ...any) {
	v.report.Expected = append(v.report.Expected, fmt.Sprintf(format, args...))
}

func (v *verifier) get(path string, out any) (bool, error) {
	rec := httptest.NewRecorder()
	v.handler.ServeHTTP(rec, httptest.NewRequestWithContext(v.ctx, http.MethodGet, path, nil))
	switch rec.Code {
	case http.StatusOK:
		return true, json.Unmarshal(rec.Body.Bytes(), out)
	case http.StatusNotFound:
		return false, nil
	}
	return false, fmt.Errorf("GET %s: %d %s", path, rec.Code, rec.Body)
}

type field struct {
	name        string
	here, there any
}

func (v *verifier) tables(season int) error {
	divs := v.snap.Standings[season]
	for _, div := range slices.Sorted(maps.Keys(divs)) {
		orig := divs[div]
		if orig == nil || len(orig.Rows) == 0 {
			continue
		}
		v.lenient = v.seasonWide || v.editedDivisions[div]
		where := fmt.Sprintf("table S%d D%d", season, div)
		var ours ourTable
		found, err := v.get(fmt.Sprintf("/api/table/%d?season=%d", div, season), &ours)
		if err != nil {
			return err
		}
		if !found {
			v.fail("%s: missing here", where)
			continue
		}
		bySlug := map[string]int{}
		for i, r := range ours.Rows {
			bySlug[r.Slug] = i
		}
		matched := map[string]bool{}
		for _, row := range orig.Rows {
			slug := v.teamSlug(row.Team)
			i, ok := bySlug[slug]
			if !ok {
				v.fail("%s: %s (%s) missing here", where, row.Team, slug)
				continue
			}
			matched[slug] = true
			r := ours.Rows[i]
			v.report.Checks++
			for _, f := range []field{
				{"played", r.Played, row.Played}, {"wins", r.Wins, row.Wins}, {"draws", r.Draws, row.Draws},
				{"losses", r.Losses, row.Losses}, {"gameWins", r.GameWins, row.GameWins},
				{"gameLosses", r.GameLosses, row.GameLosses}, {"points", r.Points, row.Points}, {"rank", r.Rank, row.Rank},
			} {
				if f.here != f.there {
					v.fail("%s %s: %s %v here, %v on the original", where, slug, f.name, f.here, f.there)
				}
			}
		}
		for _, r := range ours.Rows {
			if !matched[r.Slug] {
				v.fail("%s: %s only here", where, r.Slug)
			}
		}
	}
	return nil
}

func (v *verifier) teamSlug(name string) string {
	slug, ok := v.plan.TeamSlugByName[name]
	if !ok {
		slug = TeamSlug(name)
	}
	if ours, ok := v.teamSlugs[slug]; ok {
		return ours
	}
	return slug
}

func (v *verifier) teamName(name string) string {
	if ours, ok := v.teamNames[name]; ok {
		return ours
	}
	return name
}

// canonical is the slug a player of the original has here.
func (v *verifier) canonical(slug string) string {
	if c, ok := v.plan.Aliases[slug]; ok {
		slug = c
	}
	return v.playerSlug(slug)
}

func (v *verifier) playerSlug(slug string) string {
	if ours, ok := v.playerSlugs[slug]; ok {
		return ours
	}
	return slug
}

func (v *verifier) elo(season int) error {
	orig := v.snap.Elo[season]
	if orig == nil {
		return nil
	}
	var ours ourElo
	found, err := v.get(fmt.Sprintf("/api/public/elo?season=%d", season), &ours)
	if err != nil {
		return err
	}
	where := fmt.Sprintf("elo S%d", season)
	if !found {
		v.fail("%s: missing here", where)
		return nil
	}
	prizes := make([]int, len(orig.Prizes))
	for i, p := range orig.Prizes {
		prizes[i] = int(math.Round(p))
	}
	v.report.Checks++
	for _, f := range []field{
		{"startElo", ours.StartElo, orig.StartElo}, {"kFactor", ours.KFactor, orig.KFactor},
		{"prizes", fmt.Sprint(ours.Prizes), fmt.Sprint(prizes)}, {"includesPlayoffs", ours.IncludesPlayoffs, orig.IncludesPlayoffs},
	} {
		if f.here != f.there {
			v.fail("%s: %s %v here, %v on the original", where, f.name, f.here, f.there)
		}
	}

	elsewhere := v.playedElsewhere(season, orig)
	rowsOf := map[string]int{}
	merged := false
	for _, d := range orig.Divisions {
		for _, p := range d.Players {
			c := v.canonical(p.Slug)
			rowsOf[c]++
			merged = merged || rowsOf[c] > 1
		}
	}
	hidden := false
	for _, e := range elsewhere {
		hidden = hidden || e.hiddenGames > 0 && e.rostered
	}
	loose := merged || hidden
	oursByDiv := map[int][]ourEloPlayer{}
	for _, d := range ours.Divisions {
		oursByDiv[d.DivisionNo] = d.Players
	}
	for _, d := range orig.Divisions {
		div, ok := d.Division.DivisionNo()
		if !ok {
			v.fail("%s: division %q", where, d.Division)
			continue
		}
		dwhere := fmt.Sprintf("%s D%d", where, div)
		bySlug := map[string][]EloPlayer{}
		for _, p := range d.Players {
			c := v.canonical(p.Slug)
			bySlug[c] = append(bySlug[c], p)
		}
		here := map[string]ourEloPlayer{}
		for _, p := range oursByDiv[div] {
			here[p.Slug] = p
		}
		// Players counted differently here (merged, with games on rows the original
		// doesn't list, listed only here, or on a roster an admin changed) move past
		// others; the others' ranks are compared among themselves.
		affected := func(slug string) bool {
			e, ok := elsewhere[slug]
			return len(bySlug[slug]) != 1 || ok && (e.hiddenGames > 0 || e.only) || v.editedPlayers[slug]
		}
		var affectedHere, affectedThere []int
		for _, p := range oursByDiv[div] {
			if affected(p.Slug) {
				affectedHere = append(affectedHere, p.Rank)
			}
		}
		for _, p := range d.Players {
			if affected(v.canonical(p.Slug)) {
				affectedThere = append(affectedThere, p.Rank)
			}
		}
		among := func(rank int, affectedRanks []int) int {
			n := rank
			for _, r := range affectedRanks {
				if r < rank {
					n--
				}
			}
			return n
		}
		var unaffectedThere []EloPlayer
		for _, p := range d.Players {
			if !affected(v.canonical(p.Slug)) {
				unaffectedThere = append(unaffectedThere, p)
			}
		}
		slices.SortFunc(unaffectedThere, func(a, b EloPlayer) int { return a.Rank - b.Rank })
		// passed is why a player moved past others on the original's list, if every
		// one of them ties with the player exactly (ties are ordered by name, which
		// a rename changes) or, in a season with drift, is within the drift of the
		// player's two ratings.
		passed := func(p ourEloPlayer, o EloPlayer) string {
			from, to := among(o.Rank, affectedThere), among(p.Rank, affectedHere)
			lo, hi := max(min(from, to), 1), min(max(from, to), len(unaffectedThere))
			there := int(math.Round(o.Elo))
			low, high := min(p.Elo, there)-residualElo, max(p.Elo, there)+residualElo
			ties, close := true, loose
			for _, q := range unaffectedThere[lo-1 : hi] {
				if q.Slug == o.Slug {
					continue
				}
				e := int(math.Round(q.Elo))
				ties = ties && e == there && q.Games == o.Games && p.Elo == there
				close = close && e >= low && e <= high
			}
			switch {
			case ties:
				return "it ties with the players in between, ordered by name"
			case close:
				return fmt.Sprintf("the players in between are within %d points", residualElo)
			}
			return ""
		}
		for _, slug := range slices.Sorted(maps.Keys(bySlug)) {
			v.lenient = v.seasonWide || v.editedPlayers[slug]
			rows := bySlug[slug]
			p, ok := here[slug]
			if !ok {
				v.fail("%s: %s missing here", dwhere, slug)
				continue
			}
			v.report.Checks++
			if len(rows) > 1 {
				v.compareMerged(dwhere, slug, p, rows)
				continue
			}
			v.comparePlayer(dwhere, slug, p, rows[0], loose, elsewhere[slug],
				among(p.Rank, affectedHere)-among(rows[0].Rank, affectedThere), passed(p, rows[0]))
		}
		for _, slug := range slices.Sorted(maps.Keys(here)) {
			v.lenient = v.seasonWide || v.editedPlayers[slug]
			switch e, ok := elsewhere[slug]; {
			case bySlug[slug] != nil:
			case ok && e.only:
				v.expect("%s: %s only here: plays only %s, which the original lists on no row", dwhere, slug, e.played)
			default:
				v.fail("%s: %s only here", dwhere, slug)
			}
		}
		v.lenient = v.seasonWide
	}
	return nil
}

// compareMerged checks a player the original lists as several rows: their
// games add up to ours, while rating and rank can't be compared.
func (v *verifier) compareMerged(where, slug string, p ourEloPlayer, rows []EloPlayer) {
	names := make([]string, len(rows))
	var games, wins, losses int
	for i, r := range rows {
		names[i] = r.Slug
		games, wins, losses = games+r.Games, wins+r.Wins, losses+r.Losses
	}
	who := strings.Join(names, " and ")
	v.expect("%s: %s are one player here (%s)", where, who, slug)
	for _, f := range []field{{"games", p.Games, games}, {"wins", p.Wins, wins}, {"losses", p.Losses, losses}} {
		if f.here != f.there {
			v.fail("%s %s (%s): %s %v here, %v on the original", where, slug, who, f.name, f.here, f.there)
		}
	}
}

// comparePlayer compares one player's ELO row. In a season where the original
// lists one player as several rows or counts some of a player's games on a row
// it doesn't list, every rating shifts a little, since an opponent's rating
// feeds into each game: up to residualElo points and residualRank places
// (rankShift, among the players counted alike) are expected there. A player with
// such hidden games may differ in elo, peak and rank; its games, wins and
// losses must differ by exactly those games.
func (v *verifier) comparePlayer(where, slug string, p ourEloPlayer, o EloPlayer, loose bool, e lineupRecord, rankShift int, passed string) {
	who := slug
	if o.Slug != slug {
		who += " (was " + o.Slug + ")"
	}
	hidden := e.hiddenGames > 0
	differs := func(name string, here, there any, residual float64) {
		h, t := toFloat(here), toFloat(there)
		switch {
		case here == there:
		case hidden && (name == "elo" || name == "peak" || name == "rank"):
			v.expect("%s %s: %s %v here, %v on the original (%d games %s count on another row there)",
				where, who, name, here, there, e.hiddenGames, e.counted)
		case name == "rank" && rankShift == 0:
			v.expect("%s %s: rank %v here, %v on the original (players counted differently in between)", where, who, here, there)
		case loose && residual > 0 && math.Abs(h-t) <= residual && (name != "rank" || abs(rankShift) <= residualRank):
			v.expect("%s %s: %s %v here, %v on the original", where, who, name, here, there)
		case name == "rank" && passed != "":
			v.expect("%s %s: rank %v here, %v on the original (%s)", where, who, here, there, passed)
		default:
			v.fail("%s %s: %s %v here, %v on the original", where, who, name, here, there)
		}
	}
	differs("elo", p.Elo, int(math.Round(o.Elo)), residualElo)
	differs("peak", p.Peak, int(math.Round(o.Peak)), residualElo)
	// Games include drawn ones on both sides: the original's Saison 3 counts
	// them the same way (its Saison 2 had no drawn games).
	for _, f := range []struct {
		name         string
		here, there  int
		hiddenAmount int
	}{{"games", p.Games, o.Games, e.hiddenGames}, {"wins", p.Wins, o.Wins, e.hiddenWins}, {"losses", p.Losses, o.Losses, e.hiddenLosses}} {
		switch {
		case !hidden:
			differs(f.name, f.here, f.there, 0)
		case f.here-f.there == f.hiddenAmount:
			if f.hiddenAmount != 0 {
				v.expect("%s %s: %s %d here, %d on the original (%d games %s count on another row there)",
					where, who, f.name, f.here, f.there, e.hiddenGames, e.counted)
			}
		default:
			v.fail("%s %s: %s %d here, %d on the original, though %d of them are on other rows there (%s)",
				where, who, f.name, f.here, f.there, f.hiddenAmount, e.counted)
		}
	}
	differs("teamName", p.TeamName, v.teamName(o.TeamName), 0)
	differs("rank", p.Rank, o.Rank, residualRank)
}

func abs(n int) int { return max(n, -n) }

// lineupRecord is how a player's games in a season are counted on the
// original's rows when they aren't all on the player's one listed row.
type lineupRecord struct {
	rostered bool
	// Games counted for ELO on a row the original doesn't list: played for a team
	// the player isn't rostered with, or under another slug of the player that
	// has no row; counted says where.
	hiddenGames, hiddenWins, hiddenLosses int
	counted                               string
	// All of the player's lineups in the season are for teams they aren't
	// rostered with (or qualifier teams); played says which of them list the
	// player here.
	only   bool
	played string
}

func (v *verifier) playedElsewhere(season int, orig *EloRanking) map[string]lineupRecord {
	rosterTeam := map[string]string{}
	for _, r := range v.plan.Rosters {
		if r.SeasonID == int64(season) {
			rosterTeam[strings.TrimPrefix(r.PlayerSourceID, "player:")] = r.TeamSourceID
		}
	}
	qualifier := map[string]bool{}
	for _, st := range v.plan.SeasonTeams {
		if st.SeasonID == int64(season) && st.IsQualifier {
			qualifier[st.TeamSourceID] = true
		}
	}
	teamName := map[string]string{}
	for _, t := range v.plan.Teams {
		teamName[t.SourceID] = t.Name
	}
	hasRow := map[string]bool{}
	for _, d := range orig.Divisions {
		for _, p := range d.Players {
			hasRow[p.Slug] = true
		}
	}
	foreign, counted := map[string][]string{}, map[string][]string{}
	hiddenGames, hiddenWins, hiddenLosses := map[string]int{}, map[string]int{}, map[string]int{}
	hide := func(slug string, side int, games []GameRow) {
		hiddenGames[slug] += len(games)
		for _, g := range games {
			switch {
			case g.Winner == "draw":
			case (g.Winner == "a") == (side == 0):
				hiddenWins[slug]++
			default:
				hiddenLosses[slug]++
			}
		}
	}
	home := map[string]bool{}
	note := func(list map[string][]string, slug, where string) {
		if !slices.Contains(list[slug], where) {
			list[slug] = append(list[slug], where)
		}
	}
	for _, m := range v.plan.Matches {
		if m.SeasonID != int64(season) {
			continue
		}
		countsForElo := m.Published && m.HasResult && !strings.HasSuffix(m.Stage, "relegation") &&
			(orig.IncludesPlayoffs || m.Stage == "regular")
		sourceSlugs := map[[2]int]string{}
		if d := v.snap.MatchDetails[int(m.ID)]; d != nil && m.ID != 0 {
			for _, t := range d.Tables {
				for i, side := range []TableSide{t.A, t.B} {
					if side.PlayerSlug != nil {
						sourceSlugs[[2]int{t.Tisch, i}] = *side.PlayerSlug
					}
				}
			}
		}
		for _, t := range m.Tables {
			rated := countsForElo && t.PlayerASourceID != nil && t.PlayerBSourceID != nil && len(t.Games) > 0
			for i, player := range []*string{t.PlayerASourceID, t.PlayerBSourceID} {
				if player == nil {
					continue
				}
				slug := strings.TrimPrefix(*player, "player:")
				team := m.TeamASourceID
				if i == 1 {
					team = m.TeamBSourceID
				}
				if rosterTeam[slug] == team && !qualifier[team] {
					home[slug] = true
					if src := sourceSlugs[[2]int{t.TableNo, i}]; rated && src != "" && src != slug && !hasRow[src] {
						hide(slug, i, t.Games)
						note(counted, slug, fmt.Sprintf("as %s in %s", src, m.SourceID))
					}
					continue
				}
				where := fmt.Sprintf("for %s in %s", teamName[team], m.SourceID)
				if countsForElo {
					note(foreign, slug, where)
				}
				if rated {
					hide(slug, i, t.Games)
					note(counted, slug, where)
				}
			}
		}
	}
	out := map[string]lineupRecord{}
	for _, slug := range slices.Concat(slices.Collect(maps.Keys(foreign)), slices.Collect(maps.Keys(hiddenGames))) {
		_, rostered := rosterTeam[slug]
		out[v.playerSlug(slug)] = lineupRecord{rostered: rostered, hiddenGames: hiddenGames[slug], hiddenWins: hiddenWins[slug],
			hiddenLosses: hiddenLosses[slug], counted: strings.Join(counted[slug], ", "),
			only: !home[slug], played: strings.Join(foreign[slug], ", ")}
	}
	return out
}

func toFloat(v any) float64 {
	if n, ok := v.(int); ok {
		return float64(n)
	}
	return 0
}

// tiebreakTolerance allows for the rounding of the original's percentages,
// which it defines as internal/swiss does (OMW%, GW% and OGW% with a 1/3
// floor, byes left out).
const tiebreakTolerance = 1e-6

// tournaments compares the standings Inkwell computes from each imported
// tournament's pairings with the original's standings.
func (v *verifier) tournaments(st *store.Store) error {
	q := v.snap.Tournament
	if q == nil || q.Tournament == nil {
		return nil
	}
	v.lenient = false
	slugOf := map[string]string{}
	for _, t := range v.plan.Teams {
		slugOf[t.SourceID] = t.Slug
		if ours, ok := v.teamSlugs[t.Slug]; ok {
			slugOf[t.SourceID] = ours
		}
	}
	for _, t := range v.plan.Tournaments {
		if t.SourceID != fmt.Sprintf("tournament:%d", q.Tournament.ID) {
			continue
		}
		id, found, err := v.tournamentID(st, t.SourceID)
		if err != nil {
			return err
		}
		if !found {
			v.fail("%s: missing here", t.SourceID)
			continue
		}
		state, err := st.TournamentState(v.ctx, id)
		if err != nil {
			return err
		}
		ours := map[string]swiss.Standing{}
		for _, s := range state.Standings {
			if p := state.Participant(s.ID); p != nil {
				ours[p.Team.Slug] = s
			}
		}
		teamOf := map[int]string{}
		for _, p := range t.Participants {
			teamOf[p.OriginalID] = slugOf[p.TeamSourceID]
		}
		matched := map[string]bool{}
		for _, o := range q.Standings {
			slug := teamOf[o.ID]
			s, ok := ours[slug]
			if !ok {
				v.fail("%s: %s (%s) missing here", t.SourceID, o.Name, slug)
				continue
			}
			matched[slug] = true
			v.report.Checks++
			for _, f := range []field{
				{"rank", s.Rank, o.Rank}, {"matchPoints", s.MatchPoints, o.MatchPoints}, {"wins", s.Wins, o.Wins},
				{"losses", s.Losses, o.Losses}, {"draws", s.Draws, o.Draws}, {"byes", s.Byes, o.Byes},
				{"played", s.Played, o.Played}, {"dropped", s.Dropped, bool(o.Dropped)},
			} {
				if f.here != f.there {
					v.fail("%s %s: %s %v here, %v on the original", t.SourceID, slug, f.name, f.here, f.there)
				}
			}
			for _, f := range []struct {
				name        string
				here, there float64
			}{{"omw", s.OMW, o.OMW}, {"gw", s.GW, o.GW}, {"ogw", s.OGW, o.OGW}} {
				if math.Abs(f.here-f.there) > tiebreakTolerance {
					v.fail("%s %s: %s %.4f here, %.4f on the original", t.SourceID, slug, f.name, f.here, f.there)
				}
			}
		}
		for _, slug := range slices.Sorted(maps.Keys(ours)) {
			if !matched[slug] {
				v.fail("%s: %s only here", t.SourceID, slug)
			}
		}
	}
	return nil
}

// tournamentID finds the tournament with sourceID. The transaction only reads
// and is rolled back.
func (v *verifier) tournamentID(st *store.Store, sourceID string) (id int64, found bool, err error) {
	err = st.Write(v.ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(v.ctx, "SELECT id FROM tournaments WHERE source_id = ?", sourceID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return errNoChange
		}
		if err != nil {
			return err
		}
		found = true
		return errNoChange
	})
	if errors.Is(err, errNoChange) {
		err = nil
	}
	return id, found, err
}
