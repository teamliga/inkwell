package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"inkwell/internal/cards"
	"inkwell/internal/decks"
	"inkwell/internal/store"
)

// legalDeck is 60 cards of testdata/lorcast, Amber and Steel, legal in core.
const legalDeck = `Characters
4 Higgins - Undercover Officer
4 Goofy - Ghost Hunter
4 Simba - King in the Making
4 Gosalyn Mallard - The Quiverwing Quack
4 Bullseye - Loyal Horse
4 Dale - Excited Friend
4 Dolores Madrigal - Hears Everything
4 Isabela Madrigal - Kind Cultivator
4 Inspector Tezuka - Resolute Officer
4 Hudson - Determined Reader
4 Zeus - Missing His Spark
Actions
4 Mother Will Protect You
4 Besties, Assemble!
Items
4 Powhatan's Staff
Locations
4 Atlantica - Concert Hall`

// matchStart is when match 13 of deckLeague starts.
var matchStart = time.Date(2026, 10, 1, 18, 0, 0, 0, time.UTC)

// deckLeague is managerLeague with the fixture cards, players for bears, and
// match 13 (crows v bears) at matchStart without a result.
func deckLeague(t *testing.T) (*API, *store.Store, []string) {
	t.Helper()
	a, s, c := managerLeague(t)
	if _, err := cards.Sync(context.Background(), s, cards.DirSource("../../testdata/lorcast")); err != nil {
		t.Fatal(err)
	}
	exec(t, s, `
		INSERT INTO players (id, slug, name) VALUES (3, 'cat', 'Cat'), (4, 'dan', 'Dan'), (5, 'eli', 'Eli');
		INSERT INTO rosters (season_id, player_id, team_id, role) VALUES (1, 3, 2, 'player'), (1, 4, 2, 'player'), (1, 5, 1, 'sub');
		INSERT INTO matches (id, season_id, stage, matchday_id, team_a, team_b, scheduled_at, published, has_result) VALUES
			(13, 1, 'regular', 1, 1, 2, '2026-10-01T18:00:00Z', 0, 0);`)
	return a, s, c
}

func deckBody(player int64, list string, extra ...string) string {
	b, _ := json.Marshal(map[string]any{"player": player, "list": list})
	s := string(b)
	for _, e := range extra {
		s = strings.TrimSuffix(s, "}") + "," + e + "}"
	}
	return s
}

func at(a *API, t time.Time) { a.now = func() time.Time { return t } }

const crowsDecks = "/api/manager/team/crows/matches/13/decks"

func TestManagerDeckTiming(t *testing.T) {
	a, _, c := deckLeague(t)

	at(a, matchStart.Add(-61*time.Minute))
	rec := post(t, a, crowsDecks+"/1", deckBody(1, legalDeck, `"name":"Bernstein-Stahl"`), c...)
	wantStatus(t, rec, http.StatusOK, "")
	got := decode[managerDecksJSON](t, rec.Body.Bytes())
	if got.Editable != "full" || deref(got.Deadline) != "2026-10-01T17:00:00Z" || deref(got.InkRevealAt) != "2026-10-01T17:30:00Z" ||
		got.Revealed || len(got.Own) != 1 || got.Own[0].Late || !got.Own[0].Valid || got.Own[0].Ink != "amber_steel" ||
		got.Own[0].CardCount != 60 || got.Own[0].PdfURL != crowsDecks+"/1/pdf" || *got.Own[0].Name != "Bernstein-Stahl" {
		t.Fatalf("at T-61: %+v", got)
	}

	at(a, matchStart.Add(-31*time.Minute))
	rec = post(t, a, crowsDecks+"/1", deckBody(1, legalDeck), c...)
	wantStatus(t, rec, http.StatusOK, "")
	if got := decode[managerDecksJSON](t, rec.Body.Bytes()); got.Editable != "full" || !got.Own[0].Late || got.Own[0].Name != nil {
		t.Fatalf("edit at T-31: %+v", got.Own)
	}

	at(a, matchStart.Add(-29*time.Minute))
	wantStatus(t, post(t, a, crowsDecks+"/1", deckBody(1, legalDeck), c...), http.StatusConflict, "conflict")
	wantStatus(t, post(t, a, crowsDecks+"/1/delete", `{}`, c...), http.StatusConflict, "conflict")
	rec = post(t, a, crowsDecks+"/2", deckBody(2, legalDeck), c...)
	wantStatus(t, rec, http.StatusOK, "")
	got = decode[managerDecksJSON](t, rec.Body.Bytes())
	if got.Editable != "empty_only" || !got.Revealed || len(got.Own) != 2 || !got.Own[1].Late {
		t.Fatalf("at T-29: %+v", got)
	}

	at(a, matchStart)
	wantStatus(t, post(t, a, crowsDecks+"/3", deckBody(5, legalDeck), c...), http.StatusConflict, "conflict")
	if got := decode[managerDecksJSON](t, get(t, a, crowsDecks, c...).Body.Bytes()); got.Editable != "none" {
		t.Errorf("at T: editable %q", got.Editable)
	}

	at(a, matchStart.Add(-2*time.Hour))
	exec(t, a.store, "UPDATE matches SET is_live = 1 WHERE id = 13")
	wantStatus(t, post(t, a, crowsDecks+"/3", deckBody(5, legalDeck), c...), http.StatusConflict, "conflict")
	exec(t, a.store, "UPDATE matches SET is_live = 0, has_result = 1 WHERE id = 13")
	wantStatus(t, post(t, a, crowsDecks+"/3", deckBody(5, legalDeck), c...), http.StatusConflict, "conflict")

	_, admin := loggedIn(t, a.store, "admin@example.org", "admin")
	ac := []string{"Cookie", cookie + "=" + admin}
	wantStatus(t, post(t, a, crowsDecks+"/3", deckBody(5, legalDeck), ac...), http.StatusOK, "")
}

func TestManagerDecksUndated(t *testing.T) {
	a, _, c := deckLeague(t)
	exec(t, a.store, "UPDATE matches SET scheduled_at = NULL WHERE id = 13")
	rec := post(t, a, crowsDecks+"/1", deckBody(1, legalDeck), c...)
	wantStatus(t, rec, http.StatusOK, "")
	got := decode[managerDecksJSON](t, rec.Body.Bytes())
	if got.Editable != "full" || got.Deadline != nil || got.InkRevealAt != nil || got.Revealed || got.Own[0].Late {
		t.Fatalf("undated: %+v", got)
	}
}

func TestManagerDeckReveal(t *testing.T) {
	a, s, c := deckLeague(t)
	exec(t, s, `
		INSERT INTO deck_submissions (id, match_id, team_id, slot, player_id, name, inks, list, submitted_at) VALUES
			(50, 13, 2, 1, 3, 'Geheim', 'amber_steel', '4 Goofy - Ghost Hunter', '2026-10-01T16:00:00Z'),
			(51, 13, 2, 2, 4, NULL, 'emerald_ruby', '4 Mad Hatter - Unruly Eccentric', '2026-10-01T16:00:00Z')`)
	view := func() (managerDecksJSON, string) {
		rec := get(t, a, crowsDecks, c...)
		wantStatus(t, rec, http.StatusOK, "")
		return decode[managerDecksJSON](t, rec.Body.Bytes()), rec.Body.String()
	}

	at(a, matchStart.Add(-31*time.Minute))
	got, body := view()
	if got.Revealed || got.Opponent.Submitted != 2 || got.Opponent.Decks != nil || got.Opponent.Lists != nil ||
		strings.Contains(body, "amber_steel") || strings.Contains(body, "Geheim") || strings.Contains(body, "Cat") {
		t.Fatalf("at T-31: %s", body)
	}

	at(a, matchStart.Add(-30*time.Minute))
	got, body = view()
	if !got.Revealed || len(got.Opponent.Decks) != 2 || got.Opponent.Decks[1].Ink != "emerald_ruby" ||
		got.Opponent.Decks[1].Inks[0] != "Emerald" || got.Opponent.Lists != nil ||
		strings.Contains(body, "Geheim") || strings.Contains(body, "Cat") || strings.Contains(body, "Goofy") {
		t.Fatalf("at T-30: %s", body)
	}

	at(a, matchStart.Add(2*time.Hour))
	exec(t, s, "UPDATE matches SET has_result = 1, score_a = 4, score_b = 2 WHERE id = 13")
	if got, _ := view(); got.Opponent.Lists != nil {
		t.Fatalf("unpublished: %+v", got.Opponent)
	}
	exec(t, s, "UPDATE matches SET published = 1 WHERE id = 13")
	got, _ = view()
	if len(got.Opponent.Lists) != 2 || got.Opponent.Lists[0].DeckID != 50 || got.Opponent.Lists[0].Player.Name != "Cat" ||
		got.Opponent.Lists[0].URL != "/deck/50" || got.Opponent.Lists[0].PdfURL != "/api/public/deck/50/pdf" {
		t.Fatalf("published: %+v", got.Opponent)
	}
}

func TestManagerDeckErrors(t *testing.T) {
	a, s, c := deckLeague(t)
	at(a, matchStart.Add(-2*time.Hour))

	for _, path := range []string{"/api/manager/team/bears/matches/13/decks", "/api/manager/team/crows/matches/99/decks"} {
		wantStatus(t, get(t, a, path, c...), http.StatusNotFound, "not_found")
	}
	wantStatus(t, post(t, a, "/api/manager/team/bears/matches/13/decks/1", deckBody(3, legalDeck), c...), http.StatusNotFound, "not_found")

	short := strings.Replace(legalDeck, "4 Atlantica", "3 Atlantica", 1)
	rec := post(t, a, crowsDecks+"/1", deckBody(1, short), c...)
	wantStatus(t, rec, http.StatusBadRequest, "invalid_deck")
	if !strings.Contains(rec.Body.String(), `"details":[{"code":"too_few","count":59}]`) || !strings.Contains(rec.Body.String(), `"field":"list"`) {
		t.Errorf("invalid deck: %s", rec.Body)
	}
	wantStatus(t, post(t, a, crowsDecks+"/1", deckBody(1, short, `"force":true`), c...), http.StatusBadRequest, "invalid_deck")

	for _, cs := range []struct{ path, body, field string }{
		{crowsDecks + "/4", deckBody(1, legalDeck), "slot"},
		{crowsDecks + "/0", deckBody(1, legalDeck), "slot"},
		{crowsDecks + "/1", deckBody(3, legalDeck), "player"},
		{crowsDecks + "/1", `{"list":"4 Goofy - Ghost Hunter"}`, "player"},
		{crowsDecks + "/1", deckBody(1, legalDeck, `"name":"`+strings.Repeat("x", 61)+`"`), "name"},
		{crowsDecks + "/1", deckBody(1, " \n"), "list"},
	} {
		rec := post(t, a, cs.path, cs.body, c...)
		wantStatus(t, rec, http.StatusBadRequest, "bad_request")
		if !strings.Contains(rec.Body.String(), `"field":"`+cs.field+`"`) {
			t.Errorf("%s %s: %s", cs.path, cs.body, rec.Body)
		}
	}
	wantStatus(t, post(t, a, crowsDecks+"/1", deckBody(1, legalDeck), c...), http.StatusOK, "")
	rec = post(t, a, crowsDecks+"/2", deckBody(1, legalDeck), c...)
	wantStatus(t, rec, http.StatusConflict, "conflict")
	wantStatus(t, post(t, a, crowsDecks+"/3/delete", `{}`, c...), http.StatusNotFound, "not_found")
	wantStatus(t, post(t, a, crowsDecks+"/1/delete", `{}`, c...), http.StatusOK, "")

	adminAcc, admin := loggedIn(t, s, "admin@example.org", "admin")
	ac := []string{"Cookie", cookie + "=" + admin}
	rec = post(t, a, "/api/manager/team/bears/matches/13/decks/1", deckBody(3, short, `"force":true`), ac...)
	wantStatus(t, rec, http.StatusOK, "")
	got := decode[managerDecksJSON](t, rec.Body.Bytes())
	if !got.CanForce || len(got.Own) != 1 || got.Own[0].Valid || got.Own[0].Problems[0].Code != "too_few" {
		t.Fatalf("forced: %+v", got)
	}
	log, err := s.AuditLog(context.Background(), 1, 0)
	if err != nil || len(log) != 1 {
		t.Fatal(log, err)
	}
	if e := log[0]; e.Action != "deck.submit" || *e.AccountID != adminAcc.ID || !strings.Contains(*e.Detail, `"forced":true`) ||
		!strings.Contains(*e.Detail, `"team":"Bramble Badgers"`) || strings.Contains(*e.Detail, "Goofy") {
		t.Errorf("audit %+v %s", e, *e.Detail)
	}
}

func TestManagerDeckCheck(t *testing.T) {
	a, _, c := deckLeague(t)
	rec := post(t, a, crowsDecks+"/check", `{"list":"4 Goofy - Ghost Hunter\n5 Nobody\n4 Mad Hatter - Unruly Eccentric"}`, c...)
	wantStatus(t, rec, http.StatusOK, "")
	got := decode[deckCheckJSON](t, rec.Body.Bytes())
	if got.Valid || got.Total != 13 || got.Ink != "amber_emerald_ruby" || len(got.Cards) != 3 || got.Cards[1].Known ||
		len(got.Problems) != 4 {
		t.Fatalf("check %+v", got)
	}
	rec = post(t, a, crowsDecks+"/check", `{"list":`+jsonString(legalDeck)+`}`, c...)
	if got := decode[deckCheckJSON](t, rec.Body.Bytes()); !got.Valid || got.Inks[0] != "Amber" || len(got.Problems) != 0 ||
		got.Ignored == nil || len(got.Ignored) != 0 {
		t.Fatalf("legal deck %+v", got)
	}
	rec = post(t, a, crowsDecks+"/check", `{"list":`+jsonString("Ariel - On Human Legs\n"+legalDeck)+`}`, c...)
	if got := decode[deckCheckJSON](t, rec.Body.Bytes()); !got.Valid || got.Total != 60 ||
		!slices.Equal(got.Ignored, []decks.Skipped{{LineNo: 1, Text: "Ariel - On Human Legs"}}) {
		t.Fatalf("a card without a count %+v", got)
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestManagerDeckMatches(t *testing.T) {
	a, _, c := deckLeague(t)
	at(a, matchStart.Add(-2*time.Hour))
	wantStatus(t, post(t, a, crowsDecks+"/1", deckBody(1, legalDeck), c...), http.StatusOK, "")
	rec := get(t, a, "/api/manager/team/crows/decks", c...)
	wantStatus(t, rec, http.StatusOK, "")
	got := decode[managerDeckMatchesJSON](t, rec.Body.Bytes())
	if got.Season == nil || got.Slots != 3 || len(got.Matches) != 4 {
		t.Fatalf("matches %+v", got)
	}
	var m13 *deckMatchStatusJSON
	for i, m := range got.Matches {
		if m.ID == 13 {
			m13 = &got.Matches[i]
		}
	}
	if m13 == nil || m13.Submitted != 1 || m13.Editable != "full" || deref(m13.Deadline) != "2026-10-01T17:00:00Z" ||
		m13.Opponent.Slug != "bears" || got.Matches[0].Editable != "none" {
		t.Fatalf("matches %+v", got.Matches)
	}
	wantStatus(t, get(t, a, "/api/manager/team/bears/decks", c...), http.StatusNotFound, "not_found")
}

func TestDeckPDFs(t *testing.T) {
	a, s, c := deckLeague(t)
	at(a, matchStart.Add(-2*time.Hour))
	wantStatus(t, post(t, a, crowsDecks+"/1", deckBody(1, legalDeck, `"name":"Ōkami ★"`), c...), http.StatusOK, "")

	rec := get(t, a, crowsDecks+"/1/pdf", c...)
	wantStatus(t, rec, http.StatusOK, "")
	if !bytes.HasPrefix(rec.Body.Bytes(), []byte("%PDF")) || rec.Header().Get("Content-Type") != "application/pdf" ||
		rec.Header().Get("Content-Disposition") != `inline; filename="deck-crows-1.pdf"` || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("pdf %v %q", rec.Header(), rec.Body.Bytes()[:min(rec.Body.Len(), 8)])
	}
	wantStatus(t, get(t, a, crowsDecks+"/2/pdf", c...), http.StatusNotFound, "not_found")
	wantStatus(t, get(t, a, "/api/manager/team/bears/matches/13/decks/1/pdf", c...), http.StatusNotFound, "not_found")

	id := decode[managerDecksJSON](t, get(t, a, crowsDecks, c...).Body.Bytes()).Own[0].ID
	public := publicDeckPDF(id)
	wantStatus(t, get(t, a, public), http.StatusNotFound, "not_found")
	exec(t, s, "UPDATE matches SET has_result = 1, score_a = 4, score_b = 2 WHERE id = 13")
	wantStatus(t, get(t, a, public), http.StatusNotFound, "not_found")
	exec(t, s, "UPDATE matches SET published = 1 WHERE id = 13")
	rec = get(t, a, public)
	wantStatus(t, rec, http.StatusOK, "")
	if !bytes.HasPrefix(rec.Body.Bytes(), []byte("%PDF")) || rec.Header().Get("ETag") == "" {
		t.Fatalf("public pdf %v", rec.Header())
	}
	if got := getJSON[deckDetailResponse](t, a, "/api/public/deck/"+strconv.FormatInt(id, 10)); got.PdfURL != public {
		t.Errorf("deck pdfUrl %q", got.PdfURL)
	}
	if got := getJSON[matchDetailResponse](t, a, "/api/public/match/13"); len(got.Decks["a"]) != 1 || got.Decks["a"][0].PdfURL != public {
		t.Errorf("match decks %+v", got.Decks)
	}
}
