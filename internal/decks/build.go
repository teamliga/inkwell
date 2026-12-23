package decks

import (
	"cmp"
	"slices"
	"strings"
)

// Card is the part of a printing a deck view needs.
type Card struct {
	ID      string
	Name    string
	Version string
	Cost    int
	// A combo id: "amber", or "emerald_ruby" for a dual-ink card; "" for none.
	Ink     string
	Inkable bool
	// Lorcast's types, e.g. ["Action", "Song"]; the first is the card's group.
	Types    []string
	Rarity   string
	SetCode  string
	Number   string
	HasImage bool
	// A card-specific copy limit. nil means the normal limit of four; zero means unlimited.
	MaxCopies *int
}

// FullName is how deck lists write the card: "Name - Version", or the name alone.
func (c Card) FullName() string {
	if c.Version == "" {
		return c.Name
	}
	return c.Name + " - " + c.Version
}

func (c Card) Type() string {
	if len(c.Types) == 0 {
		return ""
	}
	return c.Types[0]
}

func (c Card) IsSong() bool { return slices.Contains(c.Types, "Song") }

// FullKey is the Key a deck line naming this card has.
func FullKey(name, version string) string {
	return Key(Card{Name: name, Version: version}.FullName())
}

// Entry is a deck line and the card it names; Card is nil if no card has that name.
type Entry struct {
	Line
	Card *Card
}

func (e Entry) cost() int {
	if e.Card == nil {
		return 1 << 30
	}
	return e.Card.Cost
}

// Group is a type's entries by cost, then name. Type is "" for unknown cards.
type Group struct {
	Type    string
	Entries []Entry
	Count   int
}

type CostCount struct {
	Cost  int `json:"cost"`
	Count int `json:"count"`
}

type Deck struct {
	Groups []Group
	// Copies per cost, for the costs that occur, cheapest first; unknown cards are left out.
	Curve     []CostCount
	Total     int
	Distinct  int
	Inkable   int
	Uninkable int
	// Copies per type; unknown cards are counted in Unknown instead.
	ByType  map[string]int
	Unknown int
	Skipped []Skipped
}

// Types in the order a deck shows them; others follow by name, unknown cards last.
var typeOrder = []string{"Character", "Action", "Item", "Location"}

func typeRank(t string) int {
	if i := slices.Index(typeOrder, t); i >= 0 {
		return i
	}
	if t == "" {
		return len(typeOrder) + 1
	}
	return len(typeOrder)
}

// Build resolves a parsed list against cards, keyed by Key of their FullName.
func Build(l List, cards map[string]Card) Deck {
	d := Deck{ByType: map[string]int{}, Skipped: l.Skipped, Curve: []CostCount{}, Groups: []Group{}}
	groups := map[string]*Group{}
	curve := map[int]int{}
	for _, line := range l.Lines {
		e := Entry{Line: line}
		if c, ok := cards[line.Key]; ok {
			e.Card = &c
		}
		d.Total += line.Count
		d.Distinct++
		typ := ""
		if e.Card == nil {
			d.Unknown += line.Count
		} else {
			typ = e.Card.Type()
			d.ByType[typ] += line.Count
			curve[e.Card.Cost] += line.Count
			if e.Card.Inkable {
				d.Inkable += line.Count
			} else {
				d.Uninkable += line.Count
			}
		}
		g := groups[typ]
		if g == nil {
			g = &Group{Type: typ}
			groups[typ] = g
		}
		g.Entries = append(g.Entries, e)
		g.Count += line.Count
	}
	for _, g := range groups {
		slices.SortStableFunc(g.Entries, func(a, b Entry) int {
			return cmp.Or(cmp.Compare(a.cost(), b.cost()), strings.Compare(a.Key, b.Key))
		})
		d.Groups = append(d.Groups, *g)
	}
	slices.SortFunc(d.Groups, func(a, b Group) int {
		return cmp.Or(cmp.Compare(typeRank(a.Type), typeRank(b.Type)), strings.Compare(a.Type, b.Type))
	})
	for cost, n := range curve {
		d.Curve = append(d.Curve, CostCount{cost, n})
	}
	slices.SortFunc(d.Curve, func(a, b CostCount) int { return cmp.Compare(a.Cost, b.Cost) })
	return d
}
