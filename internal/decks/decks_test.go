package decks

import (
	"fmt"
	"testing"
)

func TestParse(t *testing.T) {
	l := Parse("Characters (8)\r\n4 Ariel - On Human Legs\n4x  Develop Your Brain\n\n# sideboard\n" +
		"2 x Ursula’s Plan\n1 ariel -   on human legs\n0 Nothing\n1000 Too Many\n4Ariel\n// note\n3 Xavier\n4\nGenie 3\n0170 1234567")
	got := fmt.Sprint(l.Lines)
	want := "[{5 Ariel - On Human Legs ariel - on human legs} {4 Develop Your Brain develop your brain} " +
		"{2 Ursula’s Plan ursula's plan} {3 Xavier xavier}]"
	if got != want {
		t.Errorf("lines\n got %s\nwant %s", got, want)
	}
	if fmt.Sprint(l.Skipped) != "[{1 Characters (8)} {8 0 Nothing} {9 1000 Too Many} {10 4Ariel} {13 4} {14 Genie 3} {15 0170 1234567}]" {
		t.Errorf("skipped %v", l.Skipped)
	}
	if l.Total() != 14 {
		t.Errorf("total %d", l.Total())
	}
}

func TestIgnoredLeavesOutSectionHeaders(t *testing.T) {
	headers := "Characters\nCharacters (20)\nCharacter: 8\nACTIONS:\nSongs (4):\nItems 3\nLocations ( 2 )\nCharaktere (20)\n" +
		"Aktionen\nLieder\nGegenstände (4)\nOrte\nDeck\nMain Deck\nTotal: 60\n"
	variants := "\ufeffActions & Songs (8)\nActions/Songs\nAction - Song (4)\nAktionen und Lieder\nCharacters - 20\nCharacters [20]\n" +
		"Characters (20 cards)\nTotal Cards: 60\nTotal: 60 cards\nGesamt: 60 Karten\nDecklist\nDeckliste\nMainboard\nSideboard"
	if got := Parse(headers).Ignored(); got == nil || len(got) != 0 {
		t.Errorf("headers %v", got)
	}
	if got := Parse(variants).Ignored(); len(got) != 0 {
		t.Errorf("header variants %v", got)
	}
	got := fmt.Sprint(Parse(headers + "Ariel - On Human Legs\n1000 Dalmatian Puppy - Tail Wagger\nItems of Power\n4 Genie - On the Job").Ignored())
	if want := "[{16 Ariel - On Human Legs} {17 1000 Dalmatian Puppy - Tail Wagger} {18 Items of Power}]"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestKey(t *testing.T) {
	for in, want := range map[string]string{
		"Félix Madrigal - Fun-Loving Family Man": "felix madrigal - fun-loving family man",
		"Li Shang - General’s Son":               "li shang - general's son",
		"Li Shang – General's  Son":              "li shang - general's son",
		"Straße":                                 "strasse",
	} {
		if got := Key(in); got != want {
			t.Errorf("Key(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuild(t *testing.T) {
	cards := map[string]Card{}
	for _, c := range []Card{
		{ID: "c1", Name: "Ariel", Version: "On Human Legs", Cost: 4, Ink: "amber", Inkable: true, Types: []string{"Character"}},
		{ID: "c2", Name: "Develop Your Brain", Cost: 1, Ink: "sapphire", Inkable: true, Types: []string{"Action"}},
		{ID: "c3", Name: "One Jump Ahead", Cost: 2, Ink: "sapphire", Types: []string{"Action", "Song"}},
		{ID: "c4", Name: "Dale", Version: "Excited Friend", Cost: 3, Ink: "amber", Inkable: true, Types: []string{"Character"}},
		{ID: "c5", Name: "Atlantica", Version: "Concert Hall", Cost: 1, Ink: "amber", Types: []string{"Location"}},
	} {
		cards[FullKey(c.Name, c.Version)] = c
	}
	d := Build(Parse("4 Ariel - On Human Legs\n2 Atlantica - Concert Hall\n4 Develop your brain\n3 Unknown Card\n"+
		"4 One Jump Ahead\n4 Dale - Excited Friend"), cards)
	var order []string
	for _, g := range d.Groups {
		var names []string
		for _, e := range g.Entries {
			names = append(names, e.Name)
		}
		order = append(order, fmt.Sprintf("%s(%d): %v", g.Type, g.Count, names))
	}
	want := "[Character(8): [Dale - Excited Friend Ariel - On Human Legs] Action(8): [Develop your brain One Jump Ahead] " +
		"Location(2): [Atlantica - Concert Hall] (3): [Unknown Card]]"
	if fmt.Sprint(order) != want {
		t.Errorf("groups\n got %v\nwant %s", order, want)
	}
	if d.Total != 21 || d.Distinct != 6 || d.Inkable != 12 || d.Uninkable != 6 || d.Unknown != 3 {
		t.Errorf("counts %+v", d)
	}
	if fmt.Sprint(d.ByType) != "map[Action:8 Character:8 Location:2]" {
		t.Errorf("by type %v", d.ByType)
	}
	if fmt.Sprint(d.Curve) != "[{1 6} {2 4} {3 4} {4 4}]" {
		t.Errorf("curve %v", d.Curve)
	}
	if !d.Groups[1].Entries[1].Card.IsSong() {
		t.Error("One Jump Ahead is a song")
	}
}
