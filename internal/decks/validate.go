package decks

import (
	"slices"
	"strconv"
	"strings"
)

const (
	MinCards  = 60
	MaxCopies = 4
	MaxInks   = 2
)

// Printing is one set a card was printed in, with Lorcast's core legality of
// that printing ('legal', 'not_legal' or 'banned').
type Printing struct {
	Set  string
	Core string
}

// Format is a season's deck format. LegalSets nil: Lorcast's core legality
// decides; else a card is legal if a printing of it is in one of the sets.
// BannedCards are names, matched by Key. ReleasedSets, when not nil, are the
// main sets out at a dach2027 match's cutoff (Ligakonzept §4.1), and only a
// printing in one of them makes a card legal. A promo is a variant of its
// card (season-4.md, provisional): its own printing neither unlocks a card
// with no released main printing nor holds back one that has one.
// NoCutoff marks a dach2027 match whose cutoff isn't known: no deck is valid
// for it until it is.
type Format struct {
	LegalSets    []string
	BannedCards  []string
	ReleasedSets []string
	NoCutoff     bool
}

// MainSet says whether a set code is a numbered main set rather than a promo.
func MainSet(code string) bool {
	n, err := strconv.Atoi(code)
	return err == nil && n > 0 && strconv.Itoa(n) == code
}

type Problem struct {
	Code  string `json:"code"`
	Card  string `json:"card,omitempty"`
	Count int    `json:"count,omitempty"`
	Limit int    `json:"limit,omitempty"`
}

type CardCheck struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
	Known bool   `json:"known"`
	Legal bool   `json:"legal"`
}

type Check struct {
	Valid bool
	Total int
	// The sorted combo id of every ink the known cards have.
	Ink      string
	Problems []Problem
	Cards    []CardCheck
}

// Validate checks a list against the league's deck rules (Regelwerk §1.10 (2):
// at least 60 cards, at most 4 of a card except card-specific exceptions,
// at most 2 inks) and the season's
// format. printings are by Key, as cards are.
func Validate(l List, cards map[string]Card, printings map[string][]Printing, f Format) Check {
	c := Check{Total: l.Total(), Problems: []Problem{}, Cards: []CardCheck{}}
	banned := map[string]bool{}
	for _, name := range f.BannedCards {
		banned[Key(name)] = true
	}
	var inks []string
	var copies, legality []Problem
	for _, line := range l.Lines {
		card, known := cards[line.Key]
		name := line.Name
		if known {
			name = card.FullName()
			for ink := range strings.SplitSeq(card.Ink, "_") {
				if ink != "" && !slices.Contains(inks, ink) {
					inks = append(inks, ink)
				}
			}
		} else {
			c.Problems = append(c.Problems, Problem{Code: "unknown_card", Card: name})
		}
		maxCopies := MaxCopies
		if known && card.MaxCopies != nil {
			if *card.MaxCopies == 0 {
				maxCopies = 1 << 30
			} else {
				maxCopies = *card.MaxCopies
			}
		}
		if line.Count > maxCopies {
			copies = append(copies, Problem{Code: "too_many_copies", Card: name, Count: line.Count, Limit: maxCopies})
		}
		legal := known
		if known {
			if code := illegal(line.Key, printings[line.Key], f, banned); code != "" {
				legal = false
				legality = append(legality, Problem{Code: code, Card: name})
			}
		}
		c.Cards = append(c.Cards, CardCheck{Name: name, Count: line.Count, Known: known, Legal: legal})
	}
	if c.Total < MinCards {
		c.Problems = append(c.Problems, Problem{Code: "too_few", Count: c.Total})
	}
	c.Problems = append(c.Problems, copies...)
	if len(inks) < 1 || len(inks) > MaxInks {
		c.Problems = append(c.Problems, Problem{Code: "inks", Count: len(inks)})
	}
	c.Problems = append(c.Problems, legality...)
	if f.NoCutoff {
		c.Problems = append(c.Problems, Problem{Code: "no_cutoff"})
	}
	slices.Sort(inks)
	c.Ink = strings.Join(inks, "_")
	c.Valid = len(c.Problems) == 0
	return c
}

// illegal is the problem code of a card the format doesn't allow, or "".
func illegal(key string, printings []Printing, f Format, banned map[string]bool) string {
	if banned[key] {
		return "banned"
	}
	legal, later := false, false
	for _, p := range printings {
		if f.LegalSets == nil && p.Core == "banned" {
			return "banned"
		}
		if f.ReleasedSets != nil && !MainSet(p.Set) {
			continue
		}
		ok := false
		if f.LegalSets == nil {
			ok = p.Core == "legal"
		} else {
			ok = slices.Contains(f.LegalSets, p.Set)
		}
		if ok && f.ReleasedSets != nil && !slices.Contains(f.ReleasedSets, p.Set) {
			ok, later = false, true
		}
		legal = legal || ok
	}
	switch {
	case legal:
		return ""
	case later:
		return "not_released"
	}
	return "not_legal"
}
