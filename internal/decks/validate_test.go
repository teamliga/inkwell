package decks

import (
	"fmt"
	"strings"
	"testing"
)

var fillerInks = []string{"amber", "sapphire", "ruby"}

func validationCards() (map[string]Card, map[string][]Printing) {
	cards := map[string]Card{}
	printings := map[string][]Printing{}
	add := func(name, version, ink string, p ...Printing) {
		card := Card{Name: name, Version: version, Ink: ink}
		key := Key(card.FullName())
		cards[key], printings[key] = card, p
	}
	for _, ink := range fillerInks {
		for i := 1; i <= 15; i++ {
			add(ink+" filler", fmt.Sprint(i), ink, Printing{"10", "legal"})
		}
	}
	add("Ariel", "On Human Legs", "amber", Printing{"9", "legal"})
	add("Simba", "King in the Making", "amber", Printing{"10", "legal"})
	add("Develop Your Brain", "", "sapphire", Printing{"1", "not_legal"}, Printing{"9", "legal"})
	add("Mad Hatter", "Unruly Eccentric", "emerald_ruby", Printing{"D23", "legal"})
	add("Brooklyn", "Second in Command", "ruby", Printing{"10", "legal"})
	add("Félix Madrigal", "Fun-Loving Family Man", "amber", Printing{"4", "not_legal"})
	add("Hiram Flaversham", "Toymaker", "amber", Printing{"1", "banned"}, Printing{"9", "legal"})
	add("Stitch", "Rock Star", "amber", Printing{"11", "legal"})
	add("Elsa", "Early Promo", "amber", Printing{"P1", "legal"}, Printing{"12", "legal"})
	add("Mulan", "Late Promo", "amber", Printing{"10", "legal"}, Printing{"P3", "legal"})
	add("Gaston", "Banned Promo", "amber", Printing{"9", "legal"}, Printing{"P2", "banned"})
	return cards, printings
}

// fill is copies cards of an ink, four of each filler card.
func fill(ink string, copies int) []string {
	var out []string
	for i := 1; copies > 0; i++ {
		n := min(copies, 4)
		out = append(out, fmt.Sprintf("%d %s filler - %d", n, ink, i))
		copies -= n
	}
	return out
}

func list(parts ...[]string) List {
	var lines []string
	for _, p := range parts {
		lines = append(lines, p...)
	}
	return Parse(strings.Join(lines, "\n"))
}

func line(s string) []string { return []string{s} }

func codes(c Check) string {
	var out []string
	for _, p := range c.Problems {
		s := p.Code
		if p.Card != "" {
			s += " " + p.Card
		}
		if p.Count != 0 {
			s += fmt.Sprintf(" %d", p.Count)
		}
		out = append(out, s)
	}
	return strings.Join(out, "; ")
}

func TestValidate(t *testing.T) {
	cards, printings := validationCards()
	base := func(extra string) List {
		return list(line("Characters"), fill("amber", 32), fill("sapphire", 24), line(extra))
	}
	core := Format{}
	for _, c := range []struct {
		name     string
		list     List
		format   Format
		problems string
		ink      string
	}{
		{"valid", base("4 sapphire filler - 7"), core, "", "amber_sapphire"},
		{"59 cards", base("3 sapphire filler - 7"), core, "too_few 59", "amber_sapphire"},
		{"five copies", list(fill("amber", 31), line("5 Simba - King in the Making"), fill("sapphire", 24)), core,
			"too_many_copies Simba - King in the Making 5", "amber_sapphire"},
		{"three inks", base("4 Brooklyn - Second in Command"), core, "inks 3", "amber_ruby_sapphire"},
		{"a dual-ink card counts both inks", list(line("4 Mad Hatter - Unruly Eccentric"), fill("ruby", 56)),
			core, "", "emerald_ruby"},
		{"a dual-ink card in a mono deck", list(line("4 Mad Hatter - Unruly Eccentric"), fill("amber", 56)),
			core, "inks 3", "amber_emerald_ruby"},
		{"unknown", base("4 Ariel - Spectacular Singer"), core, "unknown_card Ariel - Spectacular Singer", "amber_sapphire"},
		{"not legal in core", base("4 Felix Madrigal – Fun-Loving Family Man"), core,
			"not_legal Félix Madrigal - Fun-Loving Family Man", "amber_sapphire"},
		{"not legal in sets mode", base("4 Ariel - On Human Legs"), Format{LegalSets: []string{"10", "11"}},
			"not_legal Ariel - On Human Legs", "amber_sapphire"},
		{"a reprint is legal through the newer set", base("4 Develop Your Brain"),
			Format{LegalSets: []string{"9", "10"}}, "", "amber_sapphire"},
		{"a reprint is legal in core", base("4 Develop Your Brain"), core, "", "amber_sapphire"},
		{"banned by the season", base("4 Develop Your Brain"), Format{BannedCards: []string{"Develop your Brain"}},
			"banned Develop Your Brain", "amber_sapphire"},
		{"banned in core", base("4 Hiram Flaversham - Toymaker"), core, "banned Hiram Flaversham - Toymaker", "amber_sapphire"},
		{"a set format ignores core bans", base("4 Hiram Flaversham - Toymaker"), Format{LegalSets: []string{"9", "10"}},
			"", "amber_sapphire"},
		{"empty", list(), core, "too_few; inks", ""},
		{"a set released after the window opened", base("4 Stitch - Rock Star"), Format{ReleasedSets: []string{"9", "10"}},
			"not_released Stitch - Rock Star", "amber_sapphire"},
		{"a set released by the window opening", base("4 Stitch - Rock Star"), Format{ReleasedSets: []string{"10", "11"}},
			"", "amber_sapphire"},
		{"only a released printing makes a reprint legal", base("4 Develop Your Brain"), Format{ReleasedSets: []string{"1", "10"}},
			"not_released Develop Your Brain", "amber_sapphire"},
		{"a released set doesn't make a card core legal", base("4 Felix Madrigal - Fun-Loving Family Man"),
			Format{ReleasedSets: []string{"4", "10"}}, "not_legal Félix Madrigal - Fun-Loving Family Man", "amber_sapphire"},
		{"released sets narrow a set format", base("4 Stitch - Rock Star"),
			Format{LegalSets: []string{"10", "11"}, ReleasedSets: []string{"10"}}, "not_released Stitch - Rock Star", "amber_sapphire"},
		{"an early promo doesn't unlock a later main set's card", base("4 Elsa - Early Promo"),
			Format{ReleasedSets: []string{"10", "11"}}, "not_released Elsa - Early Promo", "amber_sapphire"},
		{"an early promo's card is legal once its main set is out", base("4 Elsa - Early Promo"),
			Format{ReleasedSets: []string{"10", "11", "12"}}, "", "amber_sapphire"},
		{"a late promo of a released card is legal", base("4 Mulan - Late Promo"),
			Format{ReleasedSets: []string{"9", "10"}}, "", "amber_sapphire"},
		{"a promo-only card has no main printing", list(line("4 Mad Hatter - Unruly Eccentric"), fill("ruby", 56)),
			Format{ReleasedSets: []string{"9", "10"}}, "not_legal Mad Hatter - Unruly Eccentric", "emerald_ruby"},
		{"a promo-only card in a set format", list(line("4 Mad Hatter - Unruly Eccentric"), fill("ruby", 56)),
			Format{LegalSets: []string{"D23", "10"}, ReleasedSets: []string{"10"}}, "not_legal Mad Hatter - Unruly Eccentric", "emerald_ruby"},
		{"a core ban on a promo printing bans the card", base("4 Gaston - Banned Promo"),
			Format{ReleasedSets: []string{"9", "10"}}, "banned Gaston - Banned Promo", "amber_sapphire"},
		{"a season ban holds with released sets", base("4 Mulan - Late Promo"),
			Format{BannedCards: []string{"Mulan - Late Promo"}, ReleasedSets: []string{"9", "10"}}, "banned Mulan - Late Promo", "amber_sapphire"},
		{"no known cutoff", base("4 sapphire filler - 7"), Format{NoCutoff: true}, "no_cutoff", "amber_sapphire"},
	} {
		got := Validate(c.list, cards, printings, c.format)
		if p := codes(got); p != c.problems || got.Ink != c.ink || got.Valid != (c.problems == "") {
			t.Errorf("%s: valid %v, ink %q, problems %q; want ink %q, problems %q", c.name, got.Valid, got.Ink, p, c.ink, c.problems)
		}
	}
}

func TestValidateCards(t *testing.T) {
	cards, printings := validationCards()
	got := Validate(list(line("4 ariel - on human legs"), line("2 Nobody"), line("3 Felix Madrigal - Fun-Loving Family Man")),
		cards, printings, Format{})
	want := "[{Ariel - On Human Legs 4 true true} {Nobody 2 false false} {Félix Madrigal - Fun-Loving Family Man 3 true false}]"
	if fmt.Sprint(got.Cards) != want || got.Total != 9 {
		t.Errorf("cards %v, total %d", got.Cards, got.Total)
	}
}

func TestValidateCardCopyLimits(t *testing.T) {
	two := 2
	ninetyNine := 99
	unlimited := 0
	cards := map[string]Card{
		Key("The Glass Slipper"):             {Name: "The Glass Slipper", Ink: "amber", MaxCopies: &two},
		Key("Dalmatian Puppy - Tail Wagger"): {Name: "Dalmatian Puppy", Version: "Tail Wagger", Ink: "amber", MaxCopies: &ninetyNine},
		Key("Microbots"):                     {Name: "Microbots", Ink: "amber", MaxCopies: &unlimited},
	}
	printings := map[string][]Printing{}
	for key := range cards {
		printings[key] = []Printing{{Set: "10", Core: "legal"}}
	}
	for text, want := range map[string]string{
		"2 The Glass Slipper\n99 Dalmatian Puppy - Tail Wagger\n100 Microbots": "201 []",
		"3 The Glass Slipper\n60 Microbots":                                    "63 [{too_many_copies The Glass Slipper 3 2}]",
		"100 Dalmatian Puppy - Tail Wagger":                                    "100 [{too_many_copies Dalmatian Puppy - Tail Wagger 100 99}]",
		"99 Dalmatian Puppy - Tail Wagger\n30 Dalmatian Puppy - Tail Wagger":   "129 [{too_many_copies Dalmatian Puppy - Tail Wagger 129 99}]",
	} {
		got := Validate(Parse(text), cards, printings, Format{})
		if s := fmt.Sprint(got.Total, got.Problems); s != want {
			t.Errorf("%q: %s, want %s", text, s, want)
		}
	}
}

func TestMainSet(t *testing.T) {
	for code, want := range map[string]bool{"1": true, "11": true, "0": false, "01": false, "P1": false, "D23": false, "": false, "-1": false} {
		if MainSet(code) != want {
			t.Errorf("MainSet(%q) = %v", code, !want)
		}
	}
}
