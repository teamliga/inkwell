package sanitize

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"path/filepath"
	"strings"
	"testing"

	"inkwell/internal/decks"
)

// Not parallel: it replaces the standard logger's output, which parallel
// tests only touch once the sequential ones are done.
func TestSourceAPILogsAreWithheld(t *testing.T) {
	source := sourceDB(t)
	db := rawDB(t, source)
	// A logo scale that isn't a number fails the team pages of both APIs, and
	// the scan error quotes the value next to the request path.
	const slug, value = "canary-team-slug", "canary-scale-value"
	if _, err := db.Exec("UPDATE teams SET slug = ?, logo_scale = ? WHERE id = (SELECT MIN(id) FROM teams)", slug, value); err != nil {
		t.Fatal(err)
	}
	db.Close()

	var logged bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logged)
	defer log.SetOutput(prev)
	r, err := Export(context.Background(), Options{Source: source, Out: filepath.Join(t.TempDir(), "export"),
		WorkDir: t.TempDir(), Log: log.Printf})
	log.SetOutput(prev)

	out := logged.String()
	if err != nil {
		out += err.Error()
	} else {
		out += r.String()
	}
	for _, canary := range []string{slug, value} {
		if strings.Contains(out, canary) {
			t.Errorf("%q reached the output:\n%s", canary, out)
		}
	}
	if err != nil {
		t.Fatalf("the export stopped before the API check: %v", err)
	}
	if !r.Failed() {
		t.Fatalf("a failing API passed:\n%s", r)
	}
	if !strings.Contains(r.String(), "withheld") {
		t.Errorf("the report doesn't say that API log lines were withheld:\n%s", r)
	}
}

func TestDecklistKeepsOnlyCardLines(t *testing.T) {
	t.Parallel()
	in := "Gebaut von Erika Musterfrau\n# Telefon 1 01701234567\n// mit Max besprochen\nCharacters:\n" +
		"4x Stitch - Rock Star\n2  Be Prepared\n\nNotiz: nicht ändern\n1 Stitch - Rock Star\n600 Microbots\n600 Microbots"
	got, err := canonicalDecklist(in)
	if err != nil {
		t.Fatal(err)
	}
	if want := "5 Stitch - Rock Star\n2 Be Prepared\n999 Microbots"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	before, after := decks.Parse(in), decks.Parse(got.(string))
	if before.Total() != after.Total() || len(after.Skipped) != 0 {
		t.Errorf("card count %d → %d, %d skipped", before.Total(), after.Total(), len(after.Skipped))
	}
	if v, err := canonicalDecklist(nil); v != nil || err != nil {
		t.Errorf("nil list: %v, %v", v, err)
	}
	if _, err := canonicalDecklist(int64(4)); err == nil {
		t.Error("a list that isn't text was copied")
	}
}

func TestNotesInDecklistsDontReachTheExport(t *testing.T) {
	t.Parallel()
	source := sourceDB(t)
	db := rawDB(t, source)
	var name string
	if err := db.QueryRow("SELECT name FROM players WHERE name LIKE '% %' ORDER BY id LIMIT 1").Scan(&name); err != nil {
		t.Fatal(err)
	}
	for _, table := range decklistTables {
		if _, err := db.Exec("UPDATE "+table+" SET list = '# von ' || ? || char(10) || 'Notiz: canary deck note' || char(10) || list",
			name); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	out, _ := export(t, source, 1)
	dst := rawDB(t, filepath.Join(out, "inkwell.db"))
	defer dst.Close()
	for _, table := range decklistTables {
		for _, list := range column(t, dst, "SELECT list FROM "+table+" WHERE list IS NOT NULL") {
			if strings.Contains(list, "canary") || strings.Contains(list, "#") {
				t.Fatalf("%s keeps a note: %q", table, list)
			}
		}
	}
}

func TestFullNameAsADecklistLineFailsTheExport(t *testing.T) {
	t.Parallel()
	source := sourceDB(t)
	db := rawDB(t, source)
	var name string
	if err := db.QueryRow("SELECT name FROM players WHERE name LIKE '% %' ORDER BY id DESC LIMIT 1").Scan(&name); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE t_decks SET list = list || char(10) || '1x ' || ? || ' - Deckbauer' WHERE id = (SELECT MIN(id) FROM t_decks)",
		name); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow("SELECT changes()").Scan(&n); err != nil || n == 0 {
		t.Skip("the demo league has no qualifier decks")
	}
	db.Close()
	r, err := Export(context.Background(), Options{Source: source, Out: filepath.Join(t.TempDir(), "export"), WorkDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(r.Leaks, "\n"), "players.name in db t_decks.list") {
		t.Fatalf("leaks = %v", r.Leaks)
	}
	if strings.Contains(strings.ToLower(r.String()), strings.ToLower(name)) {
		t.Error("the report shows the leaked value")
	}
}

func decklistCheck(t *testing.T, source string) (*Report, *Check) {
	t.Helper()
	r, err := Export(context.Background(), Options{Source: source, Out: filepath.Join(t.TempDir(), "export"), WorkDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	for i := range r.Checks {
		if r.Checks[i].Name == "decklists card-only" {
			return r, &r.Checks[i]
		}
	}
	t.Fatalf("no decklist check:\n%s", r)
	return nil, nil
}

func TestDecklistCardsAreCheckedAgainstCardData(t *testing.T) {
	t.Parallel()
	source := sourceDB(t)
	db := rawDB(t, source)
	const unknown = "mysterious card - not printed yet"
	res, err := db.Exec("DELETE FROM cards WHERE match_key = ?", unknown)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Fatal("the demo league lost its unknown card")
	}
	db.Close()
	r, check := decklistCheck(t, source)
	if check.OK || len(check.Problems) != 1 || !strings.Contains(check.Problems[0], "names no known card") {
		t.Fatalf("the unknown card line passed:\n%s", r)
	}
	if strings.Contains(strings.ToLower(r.String()), "mysterious") {
		t.Error("the report shows the line")
	}
}

func TestDecklistsWithoutCardDataFailTheExport(t *testing.T) {
	t.Parallel()
	source := sourceDB(t)
	db := rawDB(t, source)
	const secret = "1 Erika Musterfrau - Geheimnotiz"
	if _, err := db.Exec("UPDATE t_decks SET list = list || char(10) || ? WHERE id = (SELECT MIN(id) FROM t_decks)", secret); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM cards"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	r, check := decklistCheck(t, source)
	if check.OK || !r.Failed() || len(check.Problems) != 1 || !strings.Contains(check.Problems[0], "no card data") {
		t.Fatalf("unverified decklists passed:\n%s", r)
	}
	out := r.String()
	if strings.Contains(out, "PASSED") {
		t.Errorf("the report passes unverified decklists:\n%s", out)
	}
	for _, word := range []string{"erika", "musterfrau", "geheimnotiz"} {
		if strings.Contains(strings.ToLower(out), word) {
			t.Errorf("the report shows %q", word)
		}
	}
}

func TestEmptyDecklistsNeedNoCardData(t *testing.T) {
	t.Parallel()
	source := sourceDB(t)
	db := rawDB(t, source)
	for _, q := range []string{
		"UPDATE deck_submissions SET list = ''",
		"UPDATE t_decks SET list = '# nur eine Notiz'",
		"DELETE FROM cards",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	db.Close()
	r, check := decklistCheck(t, source)
	if !check.OK {
		t.Fatalf("lists without card lines failed:\n%s", r)
	}
	if strings.Contains(strings.ToLower(r.String()), "notiz") {
		t.Error("the report shows the note")
	}
}

func TestTournamentReportDropsWhoSentIt(t *testing.T) {
	t.Parallel()
	got, err := sanitizeReport(`{"gamesA":2,"gamesB":1,"intentionalDraw":false,"by":17,"at":"2026-03-01T18:00:00Z","name":"Erika Musterfrau"}`)
	if err != nil {
		t.Fatal(err)
	}
	var r map[string]any
	if err := json.Unmarshal([]byte(got.(string)), &r); err != nil {
		t.Fatal(err)
	}
	if r["by"] != nil || r["name"] != nil {
		t.Errorf("report keeps who sent it: %s", got)
	}
	if r["gamesA"] != 2.0 || r["gamesB"] != 1.0 || r["at"] != "2026-03-01T18:00:00Z" {
		t.Errorf("report lost its result: %s", got)
	}
}

func TestTournamentReportsInTheExportHaveNoSender(t *testing.T) {
	t.Parallel()
	source := sourceDB(t)
	db := rawDB(t, source)
	_, err := db.Exec(`INSERT INTO rounds (tournament_id, no, started_at)
		SELECT tournament_id, 1, '2026-03-01T18:00:00Z' FROM participants GROUP BY tournament_id HAVING COUNT(*) >= 2 LIMIT 1
		ON CONFLICT DO NOTHING`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO t_pairings (tournament_id, round_no, table_no, a_participant, b_participant, games_a, games_b,
			status, report_a, report_b)
		SELECT r.tournament_id, 1, 99, (SELECT MIN(id) FROM participants p WHERE p.tournament_id = r.tournament_id),
			(SELECT MAX(id) FROM participants p WHERE p.tournament_id = r.tournament_id), 2, 0, 'confirmed',
			'{"gamesA":2,"gamesB":0,"intentionalDraw":false,"by":1,"at":"2026-03-01T19:00:00Z"}',
			'{"gamesA":2,"gamesB":0,"intentionalDraw":false,"by":2,"at":"2026-03-01T19:01:00Z"}'
		FROM rounds r WHERE r.no = 1 LIMIT 1`)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	out, _ := export(t, source, 1)
	dst := rawDB(t, filepath.Join(out, "inkwell.db"))
	defer dst.Close()
	reports := column(t, dst, "SELECT report_a FROM t_pairings WHERE report_a IS NOT NULL UNION ALL SELECT report_b FROM t_pairings WHERE report_b IS NOT NULL")
	if len(reports) == 0 {
		t.Fatal("no qualifier report reached the export")
	}
	for _, s := range reports {
		var r struct{ By *int64 }
		if err := json.Unmarshal([]byte(s), &r); err != nil {
			t.Fatal(err)
		}
		if r.By != nil {
			t.Fatalf("report keeps its sender: %s", s)
		}
	}
}

func TestCustomSeasonAndWarningNamesAreReplaced(t *testing.T) {
	t.Parallel()
	m := &mapping{defaultCategories: map[string]bool{"Verspätung": true}}
	for _, c := range []struct {
		r    rule
		in   any
		want string
	}{
		{seasonName, "Saison 2", "Saison 2"},
		{seasonName, "Season 4 2027/28", "Season 4 2027/28"},
		{seasonName, "Saison 3 – in Gedenken an Erika Musterfrau", "Saison 7"},
		{seasonName, "Musterfrau Cup", "Saison 7"},
		{seasonName, nil, "Saison 7"},
		{categoryName, "Verspätung", "Verspätung"},
		{categoryName, "Ärger mit Max Mustermann", "Kategorie 7"},
	} {
		got, err := m.applyPrivacy(c.r, 7, c.in)
		if err != nil || got != c.want {
			t.Errorf("%v: got %v, %v, want %q", c.in, got, err, c.want)
		}
	}

	source := sourceDB(t)
	db := rawDB(t, source)
	if _, err := db.Exec("UPDATE seasons SET name = 'Saison 2 präsentiert von Canary GmbH' WHERE id = 2"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO warning_categories (name, description, penalty, points, sort_order)
		VALUES ('Canary Sonderregel', 'canary', 'warning', NULL, 99)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	out, _ := export(t, source, 1)
	dst := rawDB(t, filepath.Join(out, "inkwell.db"))
	defer dst.Close()
	for _, q := range []string{"SELECT name FROM seasons", "SELECT name FROM warning_categories"} {
		for _, n := range column(t, dst, q) {
			if strings.Contains(n, "Canary") {
				t.Errorf("%s: %q", q, n)
			}
		}
	}
	if got := column(t, dst, "SELECT name FROM seasons ORDER BY id"); strings.Join(got, ",") != "Saison 1,Saison 2" {
		t.Errorf("seasons = %v", got)
	}
}

// Exercise the final check directly, including text that cleanup normally removes.
func TestDecklistVerificationRejectsPrivateText(t *testing.T) {
	db := rawDB(t, sourceDB(t))
	defer db.Close()
	for _, tc := range []struct{ list, problem, secret string }{
		{"1 01701234567", "names no known card", "1234567"},
		{"0170 1234567", "lines aren't card lines", "1234567"},
		{"PrivateNotiz", "lines aren't card lines", "PrivateNotiz"},
	} {
		if _, err := db.Exec("UPDATE deck_submissions SET list=? WHERE id=(SELECT MIN(id) FROM deck_submissions)", tc.list); err != nil {
			t.Fatal(err)
		}
		var r Report
		if err := checkDecklists(context.Background(), verifyInput{dst: db}, &r); err != nil {
			t.Fatal(err)
		}
		c := r.Checks[0]
		if c.OK || !strings.Contains(strings.Join(c.Problems, " "), tc.problem) || strings.Contains(r.String(), tc.secret) {
			t.Errorf("expected a redacted failure for %s", tc.problem)
		}
	}
}
