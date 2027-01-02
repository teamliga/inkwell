package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"inkwell/internal/roster"
)

// Ann plays for crows this season, Eve played for crows last season only,
// Bo moved from crows (last season) to bears (this season), Cy never played.
func consentLeague(t *testing.T) *Store {
	t.Helper()
	s := openTest(t)
	mustExec(t, s, `
		INSERT INTO seasons (id, name, starts_on, is_current) VALUES (1, 'Saison 1', '2025-09-01', 0), (2, 'Saison 2', '2026-09-01', 1);
		INSERT INTO teams (id, slug, name) VALUES (1, 'crows', 'Soot Crows'), (2, 'bears', 'Bramble Badgers');
		INSERT INTO season_teams (season_id, team_id, division) VALUES (1, 1, 1), (1, 2, 1), (2, 1, 1), (2, 2, 1);
		INSERT INTO players (id, slug, name, image_path) VALUES
			(1, 'ann', 'Ann', 'private/players/a.png'), (2, 'bo', 'Bo', 'private/players/b.png'),
			(3, 'cy', 'Cy', 'private/players/c.png'), (4, 'eve', 'Eve', 'private/players/e.png');
		INSERT INTO rosters (season_id, player_id, team_id, role) VALUES
			(2, 1, 1, 'captain'), (1, 4, 1, 'player'), (1, 2, 1, 'player'), (2, 2, 2, 'player');`)
	return s
}

func shown(t *testing.T, s *Store, slug string) bool {
	t.Helper()
	_, public, ok, err := s.PlayerPhotoFor(context.Background(), slug, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	return ok && public
}

func TestPlayerPhotoFollowsOwnConsent(t *testing.T) {
	s := consentLeague(t)
	ctx := context.Background()
	admin, _ := signUp(t, s, "admin@example.org", "admin")
	if err := s.SetTeamConsent(ctx, 1, true, &admin.ID, t0); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"ann", "bo", "cy", "eve"} {
		if shown(t, s, slug) {
			t.Fatalf("%s shown by the team's consent alone", slug)
		}
	}

	before, _ := s.DataVersion(ctx)
	if err := s.SetPlayerPhotoConsent(ctx, 1, true, &admin.ID, t0); err != nil {
		t.Fatal(err)
	}
	if after, _ := s.DataVersion(ctx); after <= before {
		t.Fatalf("data_version %d -> %d", before, after)
	}
	if err := s.SetPlayerPhotoConsent(ctx, 1, true, nil, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var at string
	var by sql.NullInt64
	if err := s.db.QueryRow("SELECT consented_at, recorded_by FROM player_photo_consents WHERE player_id = 1").Scan(&at, &by); err != nil ||
		at != stamp(t0) || by.Int64 != admin.ID {
		t.Fatalf("consent = %q %v %v", at, by, err)
	}
	want := map[string]bool{"ann": true, "eve": false, "bo": false, "cy": false}
	for slug, w := range want {
		if got := shown(t, s, slug); got != w {
			t.Fatalf("ann consented: %s shown = %v, want %v", slug, got, w)
		}
	}
	p, err := s.TeamProfile(ctx, "crows")
	if err != nil || p.Roster[0].Player.Photo == nil {
		t.Fatalf("team page photo = %+v %v", p, err)
	}

	if err := s.SetTeamConsent(ctx, 1, false, &admin.ID, t0); err != nil {
		t.Fatal(err)
	}
	if !shown(t, s, "ann") {
		t.Fatal("ann hidden by the team's withdrawal")
	}
	if err := s.SetPlayerPhotoConsent(ctx, 1, false, &admin.ID, t0); err != nil {
		t.Fatal(err)
	}
	if shown(t, s, "ann") {
		t.Fatal("ann shown after her withdrawal")
	}
	var actions string
	if err := s.db.QueryRow("SELECT group_concat(action, ' ') FROM (SELECT action FROM audit_log WHERE action LIKE 'player.photo.%' ORDER BY id)").Scan(&actions); err != nil ||
		actions != "player.photo.consent player.photo.consent_withdraw" {
		t.Fatalf("audit = %q %v", actions, err)
	}
}

// Managers record the consent only for players on their team in the current
// season, on the legacy roster or in a running dach2027 membership.
func TestTeamPlayerPhotoConsentNeedsCurrentTeam(t *testing.T) {
	s := consentLeague(t)
	ctx := context.Background()
	for _, c := range []struct {
		team, player int64
		ok           bool
	}{{1, 1, true}, {1, 2, false}, {2, 2, true}, {1, 4, false}, {1, 3, false}} {
		err := s.SetTeamPlayerPhotoConsent(ctx, c.team, c.player, true, nil, t0)
		if c.ok && err != nil || !c.ok && !errors.Is(err, ErrNoRoster) {
			t.Fatalf("team %d player %d: %v", c.team, c.player, err)
		}
	}
	mustExec(t, s, `INSERT INTO roster_memberships (season_id, team_id, player_id, kind, joined_at, effective_matchday)
		VALUES (2, 1, 3, 'initial', '2026-09-01T00:00:00Z', 0), (2, 1, 4, 'initial', '2026-09-01T00:00:00Z', 0);
		UPDATE roster_memberships SET left_at = '2026-10-01T00:00:00Z' WHERE player_id = 4`)
	if err := s.SetTeamPlayerPhotoConsent(ctx, 1, 3, true, nil, t0); !errors.Is(err, ErrNoRoster) {
		t.Fatalf("dach2027 membership by the legacy path: %v", err)
	}
	if err := s.SetDACHPlayerPhotoConsent(ctx, 2, 1, 1, true, nil, t0); !errors.Is(err, ErrNoRoster) {
		t.Fatalf("legacy roster by the dach2027 path: %v", err)
	}
	if err := s.SetDACHPlayerPhotoConsent(ctx, 2, 1, 3, true, nil, t0); err != nil {
		t.Fatalf("running membership: %v", err)
	}
	if err := s.SetDACHPlayerPhotoConsent(ctx, 2, 1, 4, true, nil, t0); !errors.Is(err, ErrNoRoster) {
		t.Fatalf("ended membership: %v", err)
	}
	outsider, _ := signUp(t, s, "fremd@example.org", "manager")
	if err := s.SetDACHPlayerPhotoConsent(ctx, 2, 1, 3, false, &outsider.ID, t0); !errors.Is(err, roster.ErrForbidden) {
		t.Fatalf("consent withdrawn without the roster right: %v", err)
	}
	if _, err := s.SetDACHPlayerPhoto(ctx, 2, 1, 3, nil, &outsider.ID, t0); !errors.Is(err, roster.ErrForbidden) {
		t.Fatalf("photo changed without the roster right: %v", err)
	}
	if !shown(t, s, "cy") || shown(t, s, "eve") {
		t.Fatal("cy hidden or eve shown")
	}
}

func TestErasingAPlayerDropsThePhotoConsent(t *testing.T) {
	s := consentLeague(t)
	ctx := context.Background()
	if err := s.SetPlayerPhotoConsent(ctx, 1, true, nil, t0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ErasePlayer(ctx, 1, nil); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM player_photo_consents").Scan(&n); err != nil || n != 0 {
		t.Fatalf("consents left = %d %v", n, err)
	}
	if err := s.SetPlayerPhotoConsent(ctx, 1, true, nil, t0); !errors.Is(err, ErrPlayerErased) {
		t.Fatalf("consent for an erased player: %v", err)
	}
}

func TestPlayerPhotoForManagersAndAdmins(t *testing.T) {
	s := consentLeague(t)
	ctx := context.Background()
	crows, _ := signUp(t, s, "crows@example.org", "manager")
	bears, _ := signUp(t, s, "bears@example.org", "manager")
	owls, _ := signUp(t, s, "owls@example.org", "manager")
	mustExec(t, s, "INSERT INTO team_managers (team_id, account_id, added_at) VALUES (1, ?, '2026-01-01T00:00:00Z'), (2, ?, '2026-01-01T00:00:00Z')", crows.ID, bears.ID)
	mustExec(t, s, `INSERT INTO teams (id, slug, name) VALUES (3, 'owls', 'Quali Owls');
		INSERT INTO tournaments (id, slug, name, rounds_total, created_at) VALUES (1, 'quali', 'Quali', 3, '2026-09-01T00:00:00Z');
		INSERT INTO participants (id, tournament_id, team_id, seed, created_at) VALUES (1, 1, 3, 1, '2026-09-01T00:00:00Z');
		INSERT INTO t_roster (participant_id, player_id, added_at) VALUES (1, 3, '2026-09-01T00:00:00Z');
		INSERT INTO team_managers (team_id, account_id, added_at) VALUES (3, ?, '2026-01-01T00:00:00Z')`, owls.ID)
	cases := []struct {
		slug    string
		account int64
		admin   bool
		ok      bool
	}{
		{"ann", crows.ID, false, true},
		{"ann", bears.ID, false, false},
		{"bo", bears.ID, false, true},
		{"bo", crows.ID, false, false},
		{"cy", crows.ID, false, false},
		{"cy", owls.ID, false, true},
		{"ann", owls.ID, false, false},
		{"cy", 0, true, true},
		{"nobody", 0, true, false},
	}
	for _, c := range cases {
		path, public, ok, err := s.PlayerPhotoFor(ctx, c.slug, c.account, c.admin)
		if err != nil || ok != c.ok || public || ok && path == "" {
			t.Fatalf("%+v: %q %v %v %v", c, path, public, ok, err)
		}
	}
}

func TestStreamerConsent(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	acc, _ := signUp(t, s, "st@example.org", "streamer")
	mustExec(t, s, `INSERT INTO streamers (id, account_id, slug, name, photo_path, public, created_at)
		VALUES (1, ?, 'sam', 'Sam', 'uploads/streamers/s.png', 1, '2026-01-01T00:00:00Z')`, acc.ID)
	if _, _, ok, err := s.StreamerPhotoFor(ctx, "sam", 0, false); err != nil || ok {
		t.Fatalf("photo before consent: %v %v", ok, err)
	}
	if _, public, ok, err := s.StreamerPhotoFor(ctx, "sam", acc.ID, false); err != nil || !ok || public {
		t.Fatalf("own photo before consent: %v %v", ok, err)
	}
	if err := s.SetStreamerConsent(ctx, 1, true, &acc.ID, t0); err != nil {
		t.Fatal(err)
	}
	st, err := s.StreamerByID(ctx, 1)
	if err != nil || st.ConsentAt == nil || *st.ConsentAt != stamp(t0) {
		t.Fatalf("streamer = %+v %v", st, err)
	}
	if _, public, ok, err := s.StreamerPhotoFor(ctx, "sam", 0, false); err != nil || !ok || !public {
		t.Fatalf("photo after consent: %v %v", ok, err)
	}
	if err := s.SetStreamerConsent(ctx, 1, false, &acc.ID, t0); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.StreamerByID(ctx, 1); st.ConsentAt != nil {
		t.Fatalf("withdrawn consent = %v", *st.ConsentAt)
	}
	var actions string
	if err := s.db.QueryRow("SELECT group_concat(action, ' ') FROM (SELECT action FROM audit_log WHERE action LIKE 'streamer.consent%' ORDER BY id)").Scan(&actions); err != nil ||
		actions != "streamer.consent streamer.consent_withdraw" {
		t.Fatalf("audit = %q %v", actions, err)
	}
}

// Cy plays only qualifiers: for bears in an older tournament, for owls in the
// latest. Ann has a league roster (crows), so her owls entry doesn't count.
// Both tournaments are over, so only the team that keeps the photo sees it.
func TestQualifierPhotoIsKeptByLatestTournamentTeam(t *testing.T) {
	s := consentLeague(t)
	ctx := context.Background()
	bears, _ := signUp(t, s, "bears@example.org", "manager")
	owls, _ := signUp(t, s, "owls@example.org", "manager")
	mustExec(t, s, `INSERT INTO teams (id, slug, name) VALUES (3, 'owls', 'Quali Owls');
		INSERT INTO tournaments (id, slug, name, starts_at, rounds_total, status, created_at) VALUES
			(1, 'quali-1', 'Quali 1', '2025-08-01T10:00:00Z', 3, 'complete', '2025-07-01T00:00:00Z'),
			(2, 'quali-2', 'Quali 2', '2026-08-01T10:00:00Z', 3, 'complete', '2026-07-01T00:00:00Z');
		INSERT INTO participants (id, tournament_id, team_id, seed, created_at) VALUES
			(1, 1, 2, 1, '2025-07-01T00:00:00Z'), (2, 2, 3, 1, '2026-07-01T00:00:00Z');
		INSERT INTO t_roster (participant_id, player_id, added_at) VALUES
			(1, 3, '2025-07-01T00:00:00Z'), (2, 3, '2026-07-01T00:00:00Z'), (2, 1, '2026-07-01T00:00:00Z')`)
	mustExec(t, s, "INSERT INTO team_managers (team_id, account_id, added_at) VALUES (2, ?, '2026-01-01T00:00:00Z'), (3, ?, '2026-01-01T00:00:00Z')", bears.ID, owls.ID)
	sees := func(slug string, account int64) bool {
		t.Helper()
		_, _, ok, err := s.PlayerPhotoFor(ctx, slug, account, false)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if sees("cy", bears.ID) {
		t.Fatal("cy's photo open to the older tournament's team")
	}
	if !sees("cy", owls.ID) {
		t.Fatal("cy's photo closed to the latest tournament's team")
	}
	if sees("ann", owls.ID) {
		t.Fatal("ann's photo open to her qualifier team, though she plays for crows")
	}
}

func TestFinishedQualifierGivesManagersNoLookAtHiddenPhotos(t *testing.T) {
	s := consentLeague(t)
	ctx := context.Background()
	owls, _ := signUp(t, s, "owls@example.org", "manager")
	mustExec(t, s, `INSERT INTO teams (id, slug, name) VALUES (3, 'owls', 'Quali Owls');
		INSERT INTO tournaments (id, slug, name, rounds_total, status, created_at) VALUES (1, 'quali', 'Quali', 3, 'running', '2026-07-01T00:00:00Z');
		INSERT INTO participants (id, tournament_id, team_id, seed, created_at) VALUES (1, 1, 3, 1, '2026-07-01T00:00:00Z');
		INSERT INTO t_roster (participant_id, player_id, added_at) VALUES (1, 1, '2026-07-01T00:00:00Z');
		INSERT INTO team_managers (team_id, account_id, added_at) VALUES (3, ?, '2026-01-01T00:00:00Z')`, owls.ID)
	if _, _, ok, err := s.PlayerPhotoFor(ctx, "ann", owls.ID, false); err != nil || !ok {
		t.Fatalf("running qualifier: %v %v", ok, err)
	}
	mustExec(t, s, "UPDATE tournaments SET status = 'complete' WHERE id = 1")
	if _, _, ok, err := s.PlayerPhotoFor(ctx, "ann", owls.ID, false); err != nil || ok {
		t.Fatalf("finished qualifier: %v %v", ok, err)
	}
}

// Without start times the tournaments order by creation, not by id.
func TestQualifierPhotoOrdersUndatedTournamentsByCreation(t *testing.T) {
	s := consentLeague(t)
	ctx := context.Background()
	bears, _ := signUp(t, s, "bears@example.org", "manager")
	owls, _ := signUp(t, s, "owls@example.org", "manager")
	mustExec(t, s, `INSERT INTO teams (id, slug, name) VALUES (3, 'owls', 'Quali Owls');
		INSERT INTO tournaments (id, slug, name, rounds_total, status, created_at) VALUES
			(1, 'quali-new', 'Neu', 3, 'complete', '2026-07-01T00:00:00Z'), (2, 'quali-old', 'Alt', 3, 'complete', '2025-07-01T00:00:00Z');
		INSERT INTO participants (id, tournament_id, team_id, seed, created_at) VALUES
			(1, 1, 3, 1, '2026-07-01T00:00:00Z'), (2, 2, 2, 1, '2025-07-01T00:00:00Z');
		INSERT INTO t_roster (participant_id, player_id, added_at) VALUES (1, 3, '2026-07-01T00:00:00Z'), (2, 3, '2025-07-01T00:00:00Z')`)
	mustExec(t, s, "INSERT INTO team_managers (team_id, account_id, added_at) VALUES (2, ?, '2026-01-01T00:00:00Z'), (3, ?, '2026-01-01T00:00:00Z')", bears.ID, owls.ID)
	if _, _, ok, err := s.PlayerPhotoFor(ctx, "cy", bears.ID, false); err != nil || ok {
		t.Fatalf("cy follows the older tournament's team: %v %v", ok, err)
	}
	if _, _, ok, err := s.PlayerPhotoFor(ctx, "cy", owls.ID, false); err != nil || !ok {
		t.Fatalf("cy doesn't follow the newer tournament's team: %v %v", ok, err)
	}
}

func TestErasePlayerClearsTheirDecksNames(t *testing.T) {
	s, _ := roomLeague(t, "regular")
	mustExec(t, s, `
		UPDATE players SET source_id = 'player:p1' WHERE id = 1;
		INSERT INTO tournaments (id, slug, name, rounds_total, created_at) VALUES (1, 'quali', 'Quali', 3, '2026-09-01T00:00:00Z');
		INSERT INTO participants (id, tournament_id, team_id, seed, created_at) VALUES (1, 1, 1, 1, '2026-09-01T00:00:00Z');
		INSERT INTO t_decks (participant_id, slot, player_id, name, inks, list, submitted_at) VALUES
			(1, 1, 1, 'P1s Deck', 'amber_steel', '', '2026-09-01T00:00:00Z'), (1, 2, 2, 'P2s Deck', 'amber_steel', '', '2026-09-01T00:00:00Z');
		UPDATE deck_submissions SET name = 'Deck von ' || player_id`)
	if _, err := s.ErasePlayer(context.Background(), 1, nil); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"t_decks", "deck_submissions"} {
		if got := rows(t, s, "SELECT count(*) > 0, count(name) FROM "+table+" WHERE player_id = 1"); got != "1 0" {
			t.Errorf("%s of the erased player: %s", table, got)
		}
		if got := rows(t, s, "SELECT count(*) > 0, count(*) = count(name) FROM "+table+" WHERE player_id = 2"); got != "1 1" {
			t.Errorf("%s of a teammate: %s", table, got)
		}
	}
	if got := rows(t, s, "SELECT source_id = '"+ErasedSourceID("player:p1")+"' FROM players WHERE id = 1"); got != "1" {
		t.Errorf("source id after erasing: %s", rows(t, s, "SELECT source_id FROM players WHERE id = 1"))
	}
}
