// Package decks reads deck lists in the export format the deck builders share
// (Dreamborn, Inktable, Lorcanito): one "4 Name - Version" line per card.
package decks

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Line is one card of a list, with the copies of every line naming it added up.
type Line struct {
	Count int
	// The name as first written, e.g. "Develop Your Brain" or "Ariel - On Human Legs".
	Name string
	// Name folded by Key, what a card is matched by.
	Key string
}

// Skipped is a non-empty line that names no card, such as a section header.
type Skipped struct {
	LineNo int    `json:"line"`
	Text   string `json:"text"`
}

type List struct {
	Lines   []Line
	Skipped []Skipped
}

func (l List) Total() int {
	n := 0
	for _, line := range l.Lines {
		n += line.Count
	}
	return n
}

const cardType = `(characters?|actions?|songs?|items?|locations?|charaktere?|aktion(en)?|lied(er)?|gegenst[aä]nde?|orte?)`

var header = regexp.MustCompile(`(?i)^(` + cardType + `(\s*([&/+-]|and|und)\s*` + cardType + `)*` +
	`|(main ?|side ?)?(deck|board)|deck ?liste?|total( cards)?|gesamt|cards|karten)` +
	`\s*[:-]?\s*([(\[]?\s*\d+(\s*(cards?|karten))?\s*[)\]]?)?\s*:?$`)

// Ignored is the skipped lines that aren't section headers of the usual
// exports, such as "Characters (20)": what the player may have meant as a card.
func (l List) Ignored() []Skipped {
	out := []Skipped{}
	for _, s := range l.Skipped {
		if !header.MatchString(s.Text) {
			out = append(out, s)
		}
	}
	return out
}

const (
	// Longer numbers are years or phone prefixes ("0170 …"), not copies.
	maxCountDigits = 3
	// Sums stop here because the staging export writes them back as one line.
	maxCount = 999
)

// Parse reads a list line by line. A line is a count, optionally followed by "x",
// and the card's name: "4 Name", "4x Name" or "4 x Name". Lines without one are
// skipped and reported, except blank ones and comments ("#", "//").
func Parse(text string) List {
	var l List
	index := map[string]int{}
	for i, raw := range strings.Split(strings.TrimPrefix(text, "\ufeff"), "\n") {
		s := strings.TrimSpace(strings.ReplaceAll(raw, " ", " "))
		if s == "" || strings.HasPrefix(s, "#") || strings.HasPrefix(s, "//") {
			continue
		}
		count, name, ok := splitLine(s)
		if !ok {
			l.Skipped = append(l.Skipped, Skipped{LineNo: i + 1, Text: s})
			continue
		}
		key := Key(name)
		if j, seen := index[key]; seen {
			l.Lines[j].Count = min(l.Lines[j].Count+count, maxCount)
			continue
		}
		index[key] = len(l.Lines)
		l.Lines = append(l.Lines, Line{Count: count, Name: name, Key: key})
	}
	return l
}

func splitLine(s string) (count int, name string, ok bool) {
	digits := strings.IndexFunc(s, func(r rune) bool { return r < '0' || r > '9' })
	if digits <= 0 || digits > maxCountDigits {
		return 0, "", false
	}
	count, err := strconv.Atoi(s[:digits])
	if err != nil || count < 1 {
		return 0, "", false
	}
	// The count is followed by a space or an "x": "4 Name", "4x Name", "4 x Name".
	rest := s[digits:]
	if c := rest[0]; c != ' ' && c != '\t' && c != 'x' && c != 'X' {
		return 0, "", false
	}
	rest = strings.TrimLeft(rest, " \t")
	if len(rest) > 1 && (rest[0] == 'x' || rest[0] == 'X') && (rest[1] == ' ' || rest[1] == '\t') {
		rest = rest[2:]
	}
	name = collapseSpaces(rest)
	return count, name, name != ""
}

func collapseSpaces(s string) string { return strings.Join(strings.Fields(s), " ") }

// Key folds a card name for matching: case, accents, typographic quotes and
// dashes, and spacing don't matter, so "Ursula's Plan" finds "Ursula’s Plan" and
// "Felix Madrigal" finds "Félix Madrigal".
func Key(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch r {
		case '’', '‘', '`', '´', 'ʼ':
			b.WriteByte('\'')
		case '“', '”', '„':
			b.WriteByte('"')
		case '–', '—', '‐', '‑', '−':
			b.WriteByte('-')
		case 'ß':
			b.WriteString("ss")
		default:
			if f, ok := folds[r]; ok {
				b.WriteRune(f)
			} else if unicode.IsSpace(r) {
				b.WriteByte(' ')
			} else {
				b.WriteRune(r)
			}
		}
	}
	return collapseSpaces(b.String())
}

// folds maps the accented lowercase letters of Latin-1 and Latin Extended-A that
// card names use to their base letter.
var folds = func() map[rune]rune {
	m := map[rune]rune{}
	for base, accented := range map[rune]string{
		'a': "àáâãäåāăą", 'c': "çćĉċč", 'e': "èéêëēĕėęě", 'i': "ìíîïĩīĭįı", 'n': "ñńņňŉ",
		'o': "òóôõöøōŏő", 'u': "ùúûüũūŭůűų", 'y': "ýÿŷ", 'g': "ĝğġģ", 'l': "ĺļľŀł",
		's': "śŝşš", 'z': "źżž", 'r': "ŕŗř", 't': "ţťŧ", 'd': "ďđ",
	} {
		for _, r := range accented {
			m[r] = base
		}
	}
	return m
}()
