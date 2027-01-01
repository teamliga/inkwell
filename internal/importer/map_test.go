package importer

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var novaAlias = map[string]string{"nova": "owl-nova"}

func mapFixture(t *testing.T, aliases map[string]string) *Plan {
	t.Helper()
	snap, _ := fetchFixture(t)
	plan, err := Map(snap, aliases, MapOptions{OldRulesThrough: 1})
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func planMatch(t *testing.T, p *Plan, sourceID string) MatchRow {
	t.Helper()
	for _, m := range p.Matches {
		if m.SourceID == sourceID {
			return m
		}
	}
	t.Fatalf("%s not in the plan", sourceID)
	return MatchRow{}
}

func hasWarning(p *Plan, substr string) bool {
	return slices.ContainsFunc(p.Warnings, func(w string) bool { return strings.Contains(w, substr) })
}

func deref[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

func TestMapMergesAnAliasedPlayer(t *testing.T) {
	p := mapFixture(t, novaAlias)

	var slugs []string
	for _, pl := range p.Players {
		slugs = append(slugs, pl.Slug)
		if pl.Slug == "owl-nova" && (pl.Name != "Owl Nova" || deref(pl.Nickname) != "Novs" || pl.SourceID != "player:owl-nova") {
			t.Errorf("owl-nova = %+v", pl)
		}
	}
	if slices.Contains(slugs, "nova") || !slices.Contains(slugs, "owl-nova") {
		t.Errorf("players %v", slugs)
	}
	var s1 []RosterRow
	for _, r := range p.Rosters {
		if r.PlayerSourceID == "player:owl-nova" {
			s1 = append(s1, r)
		}
	}
	if len(s1) != 2 || s1[0] != (RosterRow{1, "player:owl-nova", "team:1", "player"}) ||
		s1[1] != (RosterRow{2, "player:owl-nova", "team:1", "captain"}) {
		t.Errorf("owl-nova's rosters = %+v", s1)
	}
	for _, id := range []string{"match:5", "match:15"} {
		if a := planMatch(t, p, id).Tables[0].PlayerASourceID; deref(a) != "player:owl-nova" {
			t.Errorf("%s table 1 player A = %v", id, deref(a))
		}
	}
	if !reflect.DeepEqual(p.Aliases, novaAlias) {
		t.Errorf("aliases = %v", p.Aliases)
	}
	if hasWarning(p, "owl-nova") {
		t.Errorf("warnings about owl-nova: %q", p.Warnings)
	}
}

func TestMapWithoutAliasesKeepsTwoPlayers(t *testing.T) {
	p := mapFixture(t, nil)

	var slugs []string
	for _, pl := range p.Players {
		slugs = append(slugs, pl.Slug)
	}
	if !slices.Contains(slugs, "nova") || !slices.Contains(slugs, "owl-nova") {
		t.Errorf("players %v", slugs)
	}
	if a := planMatch(t, p, "match:5").Tables[0].PlayerASourceID; deref(a) != "player:nova" {
		t.Errorf("match 5 table 1 player A = %v", deref(a))
	}
	if !hasWarning(p, "match:15 table 1: owl-nova is not on season 1's roster") {
		t.Errorf("warnings %q", p.Warnings)
	}
	if len(p.Aliases) != 0 {
		t.Errorf("aliases = %v", p.Aliases)
	}
}

func TestMapTakesTheSidesFromTheDetail(t *testing.T) {
	p := mapFixture(t, novaAlias)
	m := planMatch(t, p, "match:1")
	if m.TeamASourceID != "team:1" || m.TeamBSourceID != "team:2" {
		t.Errorf("match 1 teams %s – %s", m.TeamASourceID, m.TeamBSourceID)
	}
	if !hasWarning(p, "match:1 sides differ between list and detail") {
		t.Errorf("warnings %q", p.Warnings)
	}
}

func TestMapSortsInks(t *testing.T) {
	snap, _ := fetchFixture(t)
	p, err := Map(snap, novaAlias, MapOptions{OldRulesThrough: 1})
	if err != nil {
		t.Fatal(err)
	}
	rubyAmber := 0
	for _, d := range p.Decks {
		if slices.Equal(snap.DeckDetails[int(d.ID)].Inks, []string{"Ruby", "Amber"}) {
			rubyAmber++
			if d.Inks != "amber_ruby" {
				t.Errorf("deck %d inks %q", d.ID, d.Inks)
			}
		}
	}
	if rubyAmber == 0 {
		t.Error("no Ruby/Amber deck in the fixture")
	}
	sawUnsorted := false
	for _, m := range p.Matches {
		for i, tbl := range m.Tables {
			src := snap.MatchDetails[int(m.ID)].Tables[i]
			if *src.A.Ink != *tbl.InkA {
				sawUnsorted = true
			}
			for _, ink := range []*string{tbl.InkA, tbl.InkB} {
				if parts := strings.Split(*ink, "_"); !slices.IsSorted(parts) {
					t.Errorf("%s table %d ink %q", m.SourceID, tbl.TableNo, *ink)
				}
			}
		}
	}
	if !sawUnsorted {
		t.Error("no table ink was re-sorted")
	}
}

func TestMapDecksOfMatch17(t *testing.T) {
	p := mapFixture(t, novaAlias)
	m := planMatch(t, p, "match:17")
	decks := map[int64]DeckRow{}
	var teamA []DeckRow
	for _, d := range p.Decks {
		if d.MatchID == 17 {
			decks[d.ID] = d
			if d.TeamSourceID == "team:1" {
				teamA = append(teamA, d)
			}
		}
	}
	if len(decks) != 6 {
		t.Fatalf("match 17 has %d decks", len(decks))
	}
	slices.SortFunc(teamA, func(a, b DeckRow) int { return a.Slot - b.Slot })
	var slotPlayers []string
	for _, d := range teamA {
		slotPlayers = append(slotPlayers, d.PlayerSourceID)
	}
	if want := []string{"player:pip", "player:hoot", "player:owl-nova"}; !slices.Equal(slotPlayers, want) {
		t.Errorf("team A slots %v, want %v", slotPlayers, want)
	}
	for _, tbl := range m.Tables {
		da, db := decks[deref64(tbl.DeckA)], decks[deref64(tbl.DeckB)]
		if da.PlayerSourceID != *tbl.PlayerASourceID || da.TeamSourceID != m.TeamASourceID || da.Inks != *tbl.InkA {
			t.Errorf("table %d deck A %+v, pairing %+v", tbl.TableNo, da, tbl)
		}
		if db.PlayerSourceID != *tbl.PlayerBSourceID || db.TeamSourceID != m.TeamBSourceID || db.Inks != *tbl.InkB {
			t.Errorf("table %d deck B %+v, pairing %+v", tbl.TableNo, db, tbl)
		}
	}

	line := regexp.MustCompile(`^(\d+) \S.*$`)
	for _, d := range decks {
		total, versions := 0, 0
		for _, l := range strings.Split(d.List, "\n") {
			sm := line.FindStringSubmatch(l)
			if sm == nil {
				t.Fatalf("deck %d line %q", d.ID, l)
			}
			n, _ := strconv.Atoi(sm[1])
			total += n
			if strings.Contains(l, " - ") {
				versions++
			}
		}
		if total != 60 || versions == 0 {
			t.Errorf("deck %d: %d cards, %d with versions:\n%s", d.ID, total, versions, d.List)
		}
		if d.SourceID != "deck:"+strconv.FormatInt(d.ID, 10) {
			t.Errorf("deck %d source %s", d.ID, d.SourceID)
		}
	}
}

func deref64(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func TestMapRelegationWithoutADetailGetsAOneNilScore(t *testing.T) {
	p := mapFixture(t, novaAlias)
	m := planMatch(t, p, "relegation:1:1")
	if m.ID != 0 || m.SeasonID != 1 || m.Stage != "div1_relegation" || m.TeamASourceID != "team:6" || m.TeamBSourceID != "team:4" ||
		deref(m.ScheduledAt) != "2026-08-02T16:00:00Z" || deref(m.ScoreA) != 0 || deref(m.ScoreB) != 1 ||
		!m.HasResult || !m.Published || m.MatchdaySourceID != nil || len(m.Tables) != 0 || m.StreamURL != nil {
		t.Errorf("relegation:1:1 = %+v", m)
	}
	if !hasWarning(p, "relegation:1:1 has no match detail, imported with a 0:1 score") {
		t.Errorf("warnings %q", p.Warnings)
	}
}

func TestMapRelegationWithADetailIsAPlayedMatch(t *testing.T) {
	p := mapFixture(t, novaAlias)
	m := planMatch(t, p, "relegation:1:2")
	if m.ID != 29 || m.SeasonID != 1 || m.Stage != "qualifier_relegation" || m.TeamASourceID != "team:7" ||
		m.TeamBSourceID != "team:name:Quill Quokkas" || deref(m.ScheduledAt) != "2026-08-02T14:00:00Z" ||
		m.ScoreA != nil || m.ScoreB != nil || !m.HasResult || !m.Published || m.MatchdaySourceID != nil || m.StreamURL == nil {
		t.Errorf("relegation:1:2 = %+v", m)
	}
	if len(m.Tables) != 3 || len(m.Tables[0].Games) != 2 || deref(m.Tables[0].PlayerBSourceID) != "player:quill" {
		t.Errorf("relegation:1:2 tables %+v", m.Tables)
	}
	for _, tbl := range m.Tables {
		if tbl.DeckA == nil || tbl.DeckB == nil {
			t.Errorf("relegation:1:2 table %d without decks", tbl.TableNo)
		}
	}
	decks := 0
	for _, d := range p.Decks {
		if d.MatchID == 29 {
			decks++
		}
	}
	if decks != 6 {
		t.Errorf("%d decks on match 29", decks)
	}
	if !slices.Contains(p.SeasonTeams, SeasonTeamRow{1, "team:name:Quill Quokkas", 2, true}) {
		t.Errorf("season teams %+v", p.SeasonTeams)
	}
	if hasWarning(p, "relegation:1:2") || hasWarning(p, "match:29") || hasWarning(p, "quill") {
		t.Errorf("warnings %q", p.Warnings)
	}
}

func TestMapResolvesAStaleDeckTeamAndMissingSlots(t *testing.T) {
	p := mapFixture(t, novaAlias)
	var slots []int
	var players []string
	for _, d := range p.Decks {
		if d.MatchID == 17 && d.TeamSourceID == "team:2" {
			slots = append(slots, d.Slot)
			players = append(players, d.PlayerSourceID)
		}
	}
	if !slices.Equal(slots, []int{1, 2, 3}) {
		t.Errorf("Copper Foxes' slots on match 17: %v (%v)", slots, players)
	}
	if !hasWarning(p, "names team Copper-Fox, taken as Copper Foxes") || !hasWarning(p, "match:17 lists no slot for decks") {
		t.Errorf("warnings %q", p.Warnings)
	}
}

func TestMapImportsUnplayedMatchesWithoutADetail(t *testing.T) {
	p := mapFixture(t, novaAlias)
	for id, teams := range map[string][2]string{"match:27": {"team:5", "team:8"}, "match:28": {"team:6", "team:7"}} {
		m := planMatch(t, p, id)
		if m.TeamASourceID != teams[0] || m.TeamBSourceID != teams[1] || len(m.Tables) != 0 || m.HasResult || m.ScheduledAt == nil {
			t.Errorf("%s = %+v", id, m)
		}
	}
	n := 0
	for _, w := range p.Warnings {
		if strings.Contains(w, "match:27") || strings.Contains(w, "match:28") {
			n++
			if !strings.Contains(w, "2 unplayed matches have no detail") {
				t.Errorf("warning %q", w)
			}
		}
	}
	if n != 1 {
		t.Errorf("%d warnings about matches 27 and 28: %q", n, p.Warnings)
	}
}

func TestMapTeams(t *testing.T) {
	p := mapFixture(t, novaAlias)
	byID := map[string]TeamRow{}
	for _, tm := range p.Teams {
		byID[tm.SourceID] = tm
		if strings.HasPrefix(tm.Name, "Demo") {
			t.Errorf("demo team imported: %+v", tm)
		}
	}
	if len(p.Teams) != 11 {
		t.Errorf("%d teams", len(p.Teams))
	}
	if m := byID["team:name:Paper Moths"]; m.Slug != "paper-moths" || m.Active || m.Short != nil {
		t.Errorf("Paper Moths = %+v", m)
	}
	if e := byID["team:4"]; e.Slug != "embers-elks" || deref(e.Short) != "EE" || !e.Active || e.SortOrder != 3 {
		t.Errorf("Ember's Elks = %+v", e)
	}
	if f := byID["team:2"]; f.LogoScale != 1.2 {
		t.Errorf("Copper Foxes = %+v", f)
	}
	if !slices.Contains(p.SeasonTeams, SeasonTeamRow{1, "team:name:Paper Moths", 2, false}) ||
		!slices.Contains(p.SeasonTeams, SeasonTeamRow{2, "team:8", 2, false}) {
		t.Errorf("season teams %+v", p.SeasonTeams)
	}
	if p.TeamSlugByName["Ember's Elks"] != "embers-elks" || p.TeamSlugByName["Quill Quokkas"] != "quill-quokkas" {
		t.Errorf("slugs by name %v", p.TeamSlugByName)
	}
	if !slices.Contains(p.Files, FileRow{FileLogo, "team:1", "/team-logo/owls"}) ||
		!slices.Contains(p.Files, FileRow{FilePhoto, "player:hoot", "/player-image/7"}) ||
		!slices.Contains(p.Files, FileRow{FilePhoto, "player:owl-nova", "https://lh3.googleusercontent.com/d/fixture-owl-nova"}) {
		t.Errorf("files %+v", p.Files)
	}
	for _, f := range p.Files {
		if f.OwnerSourceID == "player:grey" || f.OwnerSourceID == "team:name:Paper Moths" {
			t.Errorf("file %+v", f)
		}
	}
}

func TestMapTeamLinks(t *testing.T) {
	p := mapFixture(t, novaAlias)
	byID := map[string]TeamRow{}
	for _, tm := range p.Teams {
		byID[tm.SourceID] = tm
	}
	links := func(tm TeamRow) []any {
		return []any{deref(tm.Homepage), deref(tm.Instagram), deref(tm.Twitch), deref(tm.YouTube), deref(tm.TwitterX)}
	}
	for id, want := range map[string][]any{
		"team:1": {"https://amber-owls.example", "https://www.instagram.com/amber_owls_fixture",
			"https://www.twitch.tv/amber_owls_fixture", nil, nil},
		"team:2": {nil, "https://www.instagram.com/copper_foxes_fixture", nil, "https://www.youtube.com/@copper_foxes_fixture",
			"https://x.com/copper_fixture"},
		"team:3": {nil, nil, nil, nil, nil},
		"team:6": {nil, "https://www.instagram.com/glimmer.geese_fixture", "https://twitch.tv/geese_fixture",
			"https://www.youtube.com/@GlimmerGeese", nil},
	} {
		if got := links(byID[id]); !reflect.DeepEqual(got, want) {
			t.Errorf("%s links %v, want %v", id, got, want)
		}
	}
	for id, want := range map[string]bool{"team:1": true, "team:3": true, "team:name:Paper Moths": false} {
		if byID[id].HasLinks != want {
			t.Errorf("%s has links %v", id, byID[id].HasLinks)
		}
	}
	for _, w := range []string{
		`team:6 homepage "glimmer-geese.example" not imported: not an https URL of at most 300 characters`,
		`team:6 twitter "Glimmer Geese" not imported: neither a handle nor an https URL of at most 300 characters`,
	} {
		if !hasWarning(p, w) {
			t.Errorf("warning %q missing: %q", w, p.Warnings)
		}
	}
	if hasWarning(p, "team:2 instagram") {
		t.Errorf("warnings %q", p.Warnings)
	}
}

func TestSocialLinkTakesHandles(t *testing.T) {
	for _, c := range []struct {
		platform, in string
		want         any
	}{
		{"instagram", "@ink.wells_1", "https://www.instagram.com/ink.wells_1"},
		{"instagram", " inkwells ", "https://www.instagram.com/inkwells"},
		{"instagram", "ink-wells", nil},
		{"instagram", strings.Repeat("a", 31), nil},
		{"twitch", "Ink_Wells", "https://www.twitch.tv/Ink_Wells"},
		{"twitch", "ink.wells", nil},
		{"youtube", "@InkWells", "https://www.youtube.com/@InkWells"},
		{"youtube", "ink-wells.tv", "https://www.youtube.com/@ink-wells.tv"},
		{"twitter", "@ink_wells", "https://x.com/ink_wells"},
		{"twitter", strings.Repeat("a", 16), nil},
		{"twitter", "ink wells", nil},
		{"instagram", "http://instagram.com/inkwells", "https://instagram.com/inkwells"},
		{"youtube", "http://www.youtube.com/@inkwells", "https://www.youtube.com/@inkwells"},
		{"twitter", "http://twitter.com/inkwells", "https://twitter.com/inkwells"},
		{"twitch", "http://example.org/inkwells", nil},
		{"twitch", "instagram.com/inkwells", nil},
		{"twitch", "https://www.twitch.tv/inkwells", "https://www.twitch.tv/inkwells"},
		{"instagram", "https://evil.example/login", nil},
		{"instagram", "https://instagram.com.evil.example/inkwells", nil},
		{"instagram", "http://instagram.com.evil.example/inkwells", nil},
		{"instagram", "https://user@instagram.com/inkwells", nil},
		{"instagram", "http://user@instagram.com/inkwells", nil},
		{"instagram", "https://WWW.Instagram.COM/inkwells", "https://WWW.Instagram.COM/inkwells"},
		{"twitter", "javascript:alert(1)", nil},
		{"instagram", "@tintenfäss", nil},
		{"twitch", "http://www.twitch.tv:8080/inkwells", "https://www.twitch.tv/inkwells"},
		{"instagram", ".", nil},
		{"instagram", "@..", nil},
		{"twitter", "__", nil},
		{"youtube", "-.-", nil},
		{"instagram", "", nil},
		{"homepage", "inkwells", nil},
		{"homepage", "http://inkwells.example", nil},
	} {
		got, ok := socialLink(c.platform, c.in)
		if deref(got) != c.want || ok != (c.want != nil || strings.TrimSpace(c.in) == "") {
			t.Errorf("socialLink(%s, %q) = %v, %v", c.platform, c.in, deref(got), ok)
		}
	}
}

func TestMapLeavesTheLinksOfATeamWhosePageIsMissing(t *testing.T) {
	snap, _ := fetchFixture(t)
	delete(snap.TeamPages, "amber-owls")
	p, err := Map(snap, novaAlias, MapOptions{OldRulesThrough: 1})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(p.Teams, func(tm TeamRow) bool { return tm.SourceID == "team:1" })
	if p.Teams[i].HasLinks || p.Teams[i].Homepage != nil {
		t.Errorf("team:1 = %+v", p.Teams[i])
	}
}

func TestTeamLinkAcceptsOnlyHTTPSURLs(t *testing.T) {
	long := "https://example.org/" + strings.Repeat("a", 280)
	for in, want := range map[string]any{
		" https://example.org/team ": "https://example.org/team",
		long:                         long,
		long + "a":                   nil,
		"http://example.org":         nil,
		"https://":                   nil,
		"https://user@example.org":   nil,
		"example.org/team":           nil,
		"javascript:alert(1)":        nil,
	} {
		got, ok := teamLink(in)
		if deref(got) != want || ok != (want != nil) {
			t.Errorf("teamLink(%q) = %v, %v", in, deref(got), ok)
		}
	}
	if got, ok := teamLink("  "); got != nil || !ok {
		t.Errorf("an empty link = %v, %v", deref(got), ok)
	}
}

func TestMapMatchdays(t *testing.T) {
	p := mapFixture(t, novaAlias)
	five, six, seven := 5, 6, 7
	s := func(v string) *string { return &v }
	want := []MatchdayRow{
		{"matchday:1:1", 1, 1, s("2026-06-03"), s("2026-06-08"), &five},
		{"matchday:1:2", 1, 2, s("2026-06-15"), s("2026-06-28"), &five},
		{"matchday:1:3", 1, 3, s("2026-06-29"), s("2026-07-12"), &six},
		{"matchday:2:1", 2, 1, s("2026-10-12"), s("2026-10-25"), &six},
		{"matchday:2:2", 2, 2, s("2026-10-26"), s("2026-11-08"), &seven},
		{"matchday:2:3", 2, 3, s("2026-11-09"), s("2026-11-22"), &seven},
	}
	if !reflect.DeepEqual(p.Matchdays, want) {
		for _, md := range p.Matchdays {
			t.Logf("%s %v %v %v", md.SourceID, deref(md.DateFrom), deref(md.DateTo), deref(md.SetNo))
		}
		t.Error("matchdays differ")
	}
	if !hasWarning(p, "matchday:1:1 is not in the calendar") || !hasWarning(p, "matchday:2:2 has 2 calendar entries") {
		t.Errorf("warnings %q", p.Warnings)
	}
	if deref(p.Seasons[0].StartsOn) != "2026-06-03" || deref(p.Seasons[1].StartsOn) != "2026-10-12" {
		t.Errorf("seasons %+v", p.Seasons)
	}
	if md := planMatch(t, p, "match:17").MatchdaySourceID; deref(md) != "matchday:2:1" {
		t.Errorf("match 17 matchday %v", deref(md))
	}
}

func TestMapSeasons(t *testing.T) {
	p := mapFixture(t, novaAlias)
	want := []SeasonRow{
		{1, "season:1", "Saison 1", p.Seasons[0].StartsOn, false, 1, 1, 1200, 32, true},
		{2, "season:2", "Saison 2", p.Seasons[1].StartsOn, true, 2, 2, 1200, 32, true},
	}
	if !reflect.DeepEqual(p.Seasons, want) {
		t.Errorf("seasons %+v", p.Seasons)
	}

	snap, _ := fetchFixture(t)
	p, err := Map(snap, novaAlias, MapOptions{OldRulesThrough: 2})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range p.Seasons {
		if s.PlayoffDivisions != 1 || s.DirectMoves != 1 {
			t.Errorf("season %d under the old rules: %+v", s.ID, s)
		}
	}
}

func TestMapMatches(t *testing.T) {
	p := mapFixture(t, novaAlias)

	if m := planMatch(t, p, "match:1"); deref(m.ScheduledAt) != "2026-06-03T18:00:00Z" || m.Stage != "regular" ||
		!m.Published || !m.HasResult || m.ScoreA != nil || deref(m.StreamURL) != "https://www.twitch.tv/inkwell_fixture2" {
		t.Errorf("match 1 = %+v", m)
	}
	if m := planMatch(t, p, "match:2"); m.StreamURL != nil {
		t.Errorf("match 2 stream %v", deref(m.StreamURL))
	}
	if m := planMatch(t, p, "match:25"); deref(m.ScheduledAt) != "2026-11-10T19:00:00Z" {
		t.Errorf("match 25 at %v", deref(m.ScheduledAt))
	}

	games := planMatch(t, p, "match:6").Tables[1].Games
	if !reflect.DeepEqual(games, []GameRow{{1, "b", false}, {2, "draw", true}}) {
		t.Errorf("match 6 table 2 games %+v", games)
	}
	if g := planMatch(t, p, "match:7").Tables[2].Games; len(g) != 1 || !hasWarning(p, "match:7 table 3 has 1 game") {
		t.Errorf("match 7 table 3 games %+v, warnings %q", g, p.Warnings)
	}

	for id, stage := range map[string]string{"match:13": "semi1", "match:14": "semi2", "match:15": "final", "match:16": "third"} {
		if m := planMatch(t, p, id); m.Stage != stage || m.MatchdaySourceID != nil {
			t.Errorf("%s = %+v", id, m)
		}
	}
	if tbls := planMatch(t, p, "match:13").Tables; len(tbls) != 4 || tbls[3].TableNo != 4 {
		t.Errorf("semi tables %+v", tbls)
	}
	if hasWarning(p, "match:13 table 4") {
		t.Errorf("warnings %q", p.Warnings)
	}
	if !planMatch(t, p, "match:15").Featured {
		t.Error("final not featured")
	}
	third := planMatch(t, p, "match:16")
	if len(third.Tables) != 1 || third.Tables[0].TableNo != 1 || !third.HasResult {
		t.Errorf("third place %+v", third)
	}
	if !hasWarning(p, "match:16 has 1 of 3 tables") {
		t.Errorf("warnings %q", p.Warnings)
	}

	for _, id := range []string{"match:22", "match:24", "match:25", "match:26", "match:27", "match:28"} {
		if m := planMatch(t, p, id); len(m.Tables) != 0 || m.HasResult {
			t.Errorf("%s = %+v", id, m)
		}
	}
	if m := planMatch(t, p, "match:26"); m.TeamASourceID != "team:2" || m.TeamBSourceID != "team:3" || m.ScheduledAt != nil {
		t.Errorf("match 26 = %+v", m)
	}
	if !hasWarning(p, "1 matches have no date: match:26") {
		t.Errorf("warnings %q", p.Warnings)
	}
	if m := planMatch(t, p, "match:22"); m.Published || !hasWarning(p, "match:22 is live") {
		t.Errorf("match 22 = %+v, warnings %q", m, p.Warnings)
	}
	if len(p.Matches) != 30 {
		t.Errorf("%d matches", len(p.Matches))
	}
}

func TestMapPlayers(t *testing.T) {
	p := mapFixture(t, novaAlias)
	byslug := map[string]PlayerRow{}
	for _, pl := range p.Players {
		byslug[pl.Slug] = pl
	}
	if d, ok := byslug["dusty"]; !ok || d.Nickname != nil || d.Name != "Dusty" {
		t.Errorf("dusty = %+v", d)
	}
	if !hasWarning(p, "player:dusty has no player page") {
		t.Errorf("warnings %q", p.Warnings)
	}
	if z := byslug["zoe"]; z.Name != "Zoë" {
		t.Errorf("zoe = %+v", z)
	}
	if len(p.Players) != 40 {
		t.Errorf("%d players", len(p.Players))
	}
	captains := 0
	for _, r := range p.Rosters {
		if r.Role == "captain" {
			captains++
			if r.SeasonID != 2 {
				t.Errorf("captain %+v", r)
			}
		}
	}
	if captains != 7 {
		t.Errorf("%d captains", captains)
	}
}

func TestMapIsDeterministic(t *testing.T) {
	a, b := mapFixture(t, novaAlias), mapFixture(t, novaAlias)
	if !reflect.DeepEqual(a, b) {
		t.Error("two maps of the fixture differ")
	}
	if !slices.IsSorted(a.Warnings) || len(a.Warnings) == 0 {
		t.Errorf("warnings %q", a.Warnings)
	}
	for _, w := range a.Warnings {
		t.Log(w)
	}
}

func TestMapRefusesAnUnknownGameWinner(t *testing.T) {
	snap, _ := fetchFixture(t)
	snap.MatchDetails[5].Tables[0].Games[0].Winner = "X"
	if _, err := Map(snap, nil, MapOptions{}); err == nil || !strings.Contains(err.Error(), "match:5") {
		t.Errorf("err = %v", err)
	}
}

func TestMapRefusesADeckOfATeamNotInTheMatch(t *testing.T) {
	snap, _ := fetchFixture(t)
	snap.Decks[0].Team = "Lantern Lynx"
	if _, err := Map(snap, nil, MapOptions{}); err == nil || !strings.Contains(err.Error(), "deck:") {
		t.Errorf("err = %v", err)
	}
}

func TestMapGivesADeckSubmittedByATeammateToTheSeatWithItsInks(t *testing.T) {
	p := mapFixture(t, novaAlias)
	m := planMatch(t, p, "match:21")
	var drift DeckRow
	for _, d := range p.Decks {
		if d.MatchID == 21 && d.TeamSourceID == "team:3" && d.Slot == 3 {
			drift = d
		}
	}
	if drift.PlayerSourceID != "player:drift" || deref64(m.Tables[2].DeckB) != drift.ID {
		t.Errorf("deck %+v, table 3 %+v", drift, m.Tables[2])
	}
	if !hasWarning(p, "was submitted by Coral, taken as played by drift") {
		t.Errorf("warnings %q", p.Warnings)
	}
}

func TestMapJoinsAnUndatedRelegationOnlyToItsUniqueDetail(t *testing.T) {
	snap, _ := fetchFixture(t)
	snap.Postseason[1].Relegation[1].ScheduledAt = nil
	p, err := Map(snap, novaAlias, MapOptions{OldRulesThrough: 1})
	if err != nil {
		t.Fatal(err)
	}
	if m := planMatch(t, p, "relegation:1:2"); m.ID != 29 || len(m.Tables) != 3 {
		t.Errorf("undated but unique: %+v", m)
	}

	snap, _ = fetchFixture(t)
	again := snap.Postseason[1].Relegation[1]
	again.ID = 7
	snap.Postseason[2].Relegation = append(snap.Postseason[2].Relegation, again)
	snap.Postseason[1].Relegation[1].ScheduledAt = nil
	p, err = Map(snap, novaAlias, MapOptions{OldRulesThrough: 1})
	if err != nil {
		t.Fatal(err)
	}
	if m := planMatch(t, p, "relegation:1:2"); m.ID != 0 || len(m.Tables) != 0 || deref(m.ScoreA) != 1 {
		t.Errorf("undated and ambiguous: %+v", m)
	}
	if !hasWarning(p, "relegation:1:2 has no date to tell match:29 from other matches of the two teams") {
		t.Errorf("warnings %q", p.Warnings)
	}
}

func TestMapLeavesTheFreeSeatAloneWhenItsInksDiffer(t *testing.T) {
	snap, _ := fetchFixture(t)
	id := 0
	for _, d := range snap.Decks {
		if d.MatchID == 21 && d.Player == "Coral" {
			id = d.ID
		}
	}
	snap.DeckDetails[id].Inks = []string{"Ruby", "Steel"}
	p, err := Map(snap, novaAlias, MapOptions{OldRulesThrough: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range p.Decks {
		if d.ID == int64(id) && d.PlayerSourceID != "player:coral" {
			t.Errorf("deck %+v", d)
		}
	}
	if tbl := planMatch(t, p, "match:21").Tables[2]; tbl.DeckB != nil {
		t.Errorf("table 3 got deck %d", *tbl.DeckB)
	}
	if !hasWarning(p, fmt.Sprintf("deck:%d: the only free seat, drift, played other inks", id)) {
		t.Errorf("warnings %q", p.Warnings)
	}
}

func TestMapScoresAResultTheTablesDontAccountFor(t *testing.T) {
	snap, _ := fetchFixture(t)
	var l MatchListing
	for _, m := range snap.Matches {
		if m.ID == 21 {
			l = m
		}
	}
	if !l.HasResult || l.WinsA == l.WinsB {
		t.Fatalf("match:21 = %+v", l)
	}
	for _, tc := range []struct {
		name           string
		edit           func(*Snapshot)
		scoreA, scoreB any
		warning        string
	}{
		{"recorded", func(*Snapshot) {}, nil, nil, ""},
		{"no detail", func(s *Snapshot) {
			delete(s.MatchDetails, 21)
			s.Decks = slices.DeleteFunc(s.Decks, func(d DeckListing) bool { return d.MatchID == 21 })
		}, l.WinsA, l.WinsB, "has a result but no detail"},
		{"a preview with the sides flipped", func(s *Snapshot) {
			s.MatchDetails[21] = &MatchDetail{Mode: "preview", ID: 21, TeamA: TeamRef{Name: l.TeamB}, TeamB: TeamRef{Name: l.TeamA}}
		}, l.WinsB, l.WinsA, "has 0 of 3 tables recorded"},
		{"a table missing", func(s *Snapshot) { s.MatchDetails[21].Tables = s.MatchDetails[21].Tables[1:] },
			l.WinsA, l.WinsB, "has 2 of 3 tables recorded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap, _ := fetchFixture(t)
			tc.edit(snap)
			p, err := Map(snap, novaAlias, MapOptions{OldRulesThrough: 1})
			if err != nil {
				t.Fatal(err)
			}
			m := planMatch(t, p, "match:21")
			if deref(m.ScoreA) != tc.scoreA || deref(m.ScoreB) != tc.scoreB {
				t.Errorf("score %v:%v, want %v:%v", deref(m.ScoreA), deref(m.ScoreB), tc.scoreA, tc.scoreB)
			}
			if tc.warning != "" && !hasWarning(p, "match:21 "+tc.warning) {
				t.Errorf("warnings %q", p.Warnings)
			}
		})
	}
}
