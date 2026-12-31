package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"inkwell/internal/swiss"
)

var tq = time.Date(2026, 11, 20, 18, 0, 0, 0, time.UTC)

func demoTournament(t *testing.T, s *Store) *TournamentState {
	t.Helper()
	cur, err := s.CurrentTournament(context.Background())
	if err != nil || cur == nil {
		t.Fatalf("CurrentTournament = %v, %v", cur, err)
	}
	st, err := s.TournamentState(context.Background(), cur.ID)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func pendingDemoRegistration(t *testing.T, s *Store, tid int64) QualiRegistration {
	t.Helper()
	regs, err := s.Registrations(context.Background(), tid)
	if err != nil || len(regs) != 1 || regs[0].Status != "pending" {
		t.Fatalf("registrations = %+v, %v", regs, err)
	}
	return regs[0]
}

func TestSeededTournament(t *testing.T) {
	s := seeded(t)
	st := demoTournament(t, s)
	if st.Status != "setup" || st.CurrentRound != 0 || len(st.Participants) != 2 || st.Pending != 1 || !st.RegistrationOpenAt(tq) {
		t.Fatalf("tournament = %+v", st.Tournament)
	}
	if st.RegistrationOpenAt(time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)) {
		t.Error("registration is still open after its deadline")
	}
	for _, p := range st.Participants {
		if p.CheckedInAt == nil || p.Players != 5 || p.Decks != 3 {
			t.Errorf("participant = %+v, want checked in with 5 players and 3 decks", p)
		}
	}
}

func TestRegistrationApproveDecline(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	admin, _ := signUp(t, s, "chef@example.org", "admin")
	st := demoTournament(t, s)
	reg := pendingDemoRegistration(t, s, st.ID)

	if _, err := s.AddRegistration(ctx, st.ID, QualiRegistration{TeamName: "funkelfeder fulda"}, tq); !errors.Is(err, ErrTeamRegistered) {
		t.Errorf("same name again: %v, want ErrTeamRegistered", err)
	}
	if _, err := s.AddRegistration(ctx, st.ID, QualiRegistration{TeamName: "Federkiel Freiburg"}, tq); !errors.Is(err, ErrTeamRegistered) {
		t.Errorf("a participant's name: %v, want ErrTeamRegistered", err)
	}
	if _, err := s.AddRegistration(ctx, st.ID, QualiRegistration{TeamName: "Zu spät"}, tq.AddDate(0, 1, 0)); !errors.Is(err, ErrRegistrationClosed) {
		t.Errorf("after the deadline: %v, want ErrRegistrationClosed", err)
	}
	email := "kontakt@example.org"
	late, err := s.AddRegistration(ctx, st.ID, QualiRegistration{TeamName: "Glimmer Gang", Email: &email,
		Players: []RegistrationPlayer{{Name: "Neu Eins"}}}, tq)
	if err != nil {
		t.Fatal(err)
	}

	ap, err := s.ApproveRegistration(ctx, reg.ID, nil, nil, &admin.ID, tq)
	if err != nil {
		t.Fatal(err)
	}
	if !ap.CreatedTeam || ap.Team.Slug != "funkelfeder-fulda" || ap.Token == "" || ap.Manager.Email != "funkelfeder@example.org" {
		t.Fatalf("approval = %+v", ap)
	}
	if ok, err := s.ManagesTeam(ctx, ap.Manager.AccountID, ap.Team.ID); err != nil || !ok {
		t.Errorf("contact manages the team: %v, %v", ok, err)
	}
	// A qualifier team isn't a league team: league-wide surveys leave it out,
	// but admins still find it in /manager while it plays.
	var active bool
	if err := s.db.QueryRowContext(ctx, "SELECT active FROM teams WHERE id = ?", ap.Team.ID).Scan(&active); err != nil || active {
		t.Errorf("created team active = %v, %v, want inactive", active, err)
	}
	manageable, err := s.ManageableTeams(ctx)
	if err != nil || !slices.ContainsFunc(manageable, func(m ManagedTeam) bool { return m.ID == ap.Team.ID }) {
		t.Errorf("ManageableTeams = %+v, %v, want the qualifier team in it", manageable, err)
	}
	roster, err := s.TournamentRoster(ctx, ap.ParticipantID)
	if err != nil || len(roster) != 5 || roster[1].Name != "Jakob Feder" || *roster[1].Nickname != "Jojo" {
		t.Fatalf("roster = %+v, %v", roster, err)
	}
	if _, err := s.ApproveRegistration(ctx, reg.ID, nil, nil, &admin.ID, tq); !errors.Is(err, ErrRegistrationDecided) {
		t.Errorf("approving twice: %v", err)
	}

	// A league team's name never hands that team to the registrant; only an
	// admin's explicit choice enters it.
	if _, err := s.ApproveRegistration(ctx, late, nil, nil, &admin.ID, tq); !errors.Is(err, ErrTeamNameTaken) {
		t.Fatalf("approving under a league team's name: %v, want ErrTeamNameTaken", err)
	}
	var glimmer int64
	if err := s.db.QueryRowContext(ctx, "SELECT id FROM teams WHERE slug = 'glimmer-gang'").Scan(&glimmer); err != nil {
		t.Fatal(err)
	}
	ap2, err := s.ApproveRegistration(ctx, late, &glimmer, nil, &admin.ID, tq)
	if err != nil || ap2.CreatedTeam || ap2.Team.Slug != "glimmer-gang" {
		t.Fatalf("approval = %+v, %v", ap2, err)
	}
	if st := demoTournament(t, s); len(st.Participants) != 4 || st.Participants[2].Seed != 3 || st.Participants[3].Seed != 4 {
		t.Fatalf("participants = %+v", st.Participants)
	}

	third, err := s.AddRegistration(ctx, st.ID, QualiRegistration{TeamName: "Absage", Email: &email,
		Players: []RegistrationPlayer{{Name: "X"}}}, tq)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeclineRegistration(ctx, third, &admin.ID, tq); err != nil {
		t.Fatal(err)
	}
	r, err := s.Registration(ctx, third)
	if err != nil || r.Status != "declined" || r.Email != nil || len(r.Players) != 0 {
		t.Fatalf("declined = %+v, %v, want its personal data gone", r, err)
	}
	if _, err := s.AddRegistration(ctx, st.ID, QualiRegistration{TeamName: "Absage"}, tq); err != nil {
		t.Errorf("a declined name registers again: %v", err)
	}
}

func report(gamesA, gamesB int) TReport {
	return TReport{GamesA: gamesA, GamesB: gamesB, IntentionalDraw: gamesA == 0 && gamesB == 0}
}

func TestTournamentRounds(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	admin, _ := signUp(t, s, "chef@example.org", "admin")
	st := demoTournament(t, s)
	reg := pendingDemoRegistration(t, s, st.ID)
	ap, err := s.ApproveRegistration(ctx, reg.ID, nil, nil, &admin.ID, tq)
	if err != nil {
		t.Fatal(err)
	}
	wolken, feder := st.Participants[0].ID, st.Participants[1].ID

	if _, err := s.ReportResult(ctx, 1, true, report(4, 2), &admin.ID, tq); !errors.Is(err, ErrNoPairing) {
		t.Errorf("report before any round: %v", err)
	}
	if err := s.SetCheckedIn(ctx, ap.ParticipantID, true, &admin.ID, tq); err != nil {
		t.Fatal(err)
	}
	if err := s.StartRound(ctx, st.ID, &admin.ID, tq); err != nil {
		t.Fatal(err)
	}
	st = demoTournament(t, s)
	if st.Status != "running" || st.CurrentRound != 1 {
		t.Fatalf("tournament = %+v", st.Tournament)
	}
	round := st.Rounds[0]
	if len(round.Pairings) != 2 || round.Pairings[0].A != wolken || *round.Pairings[0].B != feder ||
		!round.Pairings[1].Bye() || round.Pairings[1].A != ap.ParticipantID || round.Pairings[1].Status != "confirmed" {
		t.Fatalf("round 1 = %+v", round.Pairings)
	}
	if err := s.SetCheckedIn(ctx, wolken, false, &admin.ID, tq); !errors.Is(err, ErrTournamentStarted) {
		t.Errorf("check-out after the start: %v", err)
	}
	match := round.Pairings[0].ID
	if _, err := s.ReportResult(ctx, match, true, TReport{GamesA: 4, GamesB: 3}, &admin.ID, tq); !errors.Is(err, ErrBadResult) {
		t.Errorf("7 games: %v", err)
	}
	if _, err := s.ReportResult(ctx, match, true, TReport{}, &admin.ID, tq); !errors.Is(err, ErrBadResult) {
		t.Errorf("0:0 that isn't an intentional draw: %v", err)
	}
	if err := s.StartRound(ctx, st.ID, &admin.ID, tq); !errors.Is(err, ErrRoundOpen) {
		t.Errorf("next round while one is open: %v", err)
	}

	if status, err := s.ReportResult(ctx, match, true, report(4, 2), &admin.ID, tq); err != nil || status != "reported" {
		t.Fatalf("A reports: %q, %v", status, err)
	}
	if status, err := s.ReportResult(ctx, match, false, report(2, 4), &admin.ID, tq); err != nil || status != "conflict" {
		t.Fatalf("B reports otherwise: %q, %v", status, err)
	}
	if status, err := s.ReportResult(ctx, match, false, report(4, 2), &admin.ID, tq); err != nil || status != "confirmed" {
		t.Fatalf("B corrects its report: %q, %v", status, err)
	}
	if _, err := s.ReportResult(ctx, match, true, report(3, 3), &admin.ID, tq); !errors.Is(err, ErrPairingConfirmed) {
		t.Errorf("report after confirming: %v", err)
	}
	st = demoTournament(t, s)
	if top := st.Standings[0]; top.ID != wolken || top.MatchPoints != 3 || top.GamesWon != 4 {
		t.Errorf("standings = %+v", st.Standings)
	}

	if err := s.StartRound(ctx, st.ID, &admin.ID, tq); err != nil {
		t.Fatal(err)
	}
	st = demoTournament(t, s)
	r2 := st.Rounds[1]
	// The bye team (3 points) meets the winner; the loser gets the bye.
	if len(r2.Pairings) != 2 || r2.Pairings[0].A != wolken || *r2.Pairings[0].B != ap.ParticipantID || r2.Pairings[1].A != feder {
		t.Fatalf("round 2 = %+v", r2.Pairings)
	}
	if err := s.ReplacePairings(ctx, st.ID, []swiss.Pairing{{A: wolken, B: feder}}, &admin.ID, tq); !errors.Is(err, ErrBadPairings) {
		t.Errorf("pairings without one team: %v", err)
	}
	if err := s.ReplacePairings(ctx, st.ID, []swiss.Pairing{{A: wolken}, {A: feder, B: ap.ParticipantID}}, &admin.ID, tq); err != nil {
		t.Fatal(err)
	}
	st = demoTournament(t, s)
	r2 = st.Rounds[1]
	if !r2.Pairings[1].Bye() || r2.Pairings[1].A != wolken || *r2.Pairings[0].Table != 1 || r2.Pairings[0].A != feder {
		t.Fatalf("replaced round 2 = %+v", r2.Pairings)
	}
	m2 := r2.Pairings[0].ID
	if status, err := s.ReportResult(ctx, m2, true, report(0, 0), &admin.ID, tq); err != nil || status != "reported" {
		t.Fatalf("intentional draw: %q, %v", status, err)
	}
	if _, err := s.ReportResult(ctx, m2, false, report(3, 3), &admin.ID, tq); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishTournament(ctx, st.ID, &admin.ID, tq); !errors.Is(err, ErrRoundOpen) {
		t.Errorf("finish during a conflict: %v", err)
	}
	if err := s.SetResult(ctx, m2, &TReport{IntentionalDraw: true}, &admin.ID, tq); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDropped(ctx, feder, true, &admin.ID, tq); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishTournament(ctx, st.ID, &admin.ID, tq); err != nil {
		t.Fatal(err)
	}
	st = demoTournament(t, s)
	if st.Status != "complete" || st.FinishedAt == nil {
		t.Fatalf("finished = %+v", st.Tournament)
	}
	for _, sd := range st.Standings {
		if sd.ID == feder && (!sd.Dropped || sd.Draws != 1 || sd.Played != 2) {
			t.Errorf("dropped team = %+v", sd)
		}
	}
	r, err := s.Registration(ctx, reg.ID)
	if err != nil || r.Status != "approved" || r.Email != nil || r.Discord != nil || len(r.Players) != 0 {
		t.Errorf("registration after the finish = %+v, %v, want its personal data gone", r, err)
	}
	if err := s.SaveTournamentDeck(ctx, TDeckWrite{ParticipantID: wolken, Slot: 4}, true, &admin.ID, tq); !errors.Is(err, ErrTournamentNotRunning) {
		t.Errorf("deck after the finish: %v", err)
	}
}

func TestRoundOneDropsTeamsNotCheckedIn(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	admin, _ := signUp(t, s, "chef@example.org", "admin")
	st := demoTournament(t, s)
	reg := pendingDemoRegistration(t, s, st.ID)
	ap, err := s.ApproveRegistration(ctx, reg.ID, nil, nil, &admin.ID, tq)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.StartRound(ctx, st.ID, &admin.ID, tq); err != nil {
		t.Fatal(err)
	}
	st = demoTournament(t, s)
	if p := st.Participant(ap.ParticipantID); p.DroppedAt == nil || *p.DroppedAfter != 0 {
		t.Errorf("absent team = %+v, want dropped before round 1", p)
	}
	if len(st.Rounds[0].Pairings) != 1 {
		t.Errorf("round 1 = %+v, want one match and no bye", st.Rounds[0].Pairings)
	}
}

func TestTournamentDecksAndRoster(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	admin, _ := signUp(t, s, "chef@example.org", "admin")
	st := demoTournament(t, s)
	wolken := st.Participants[0].ID
	roster, err := s.TournamentRoster(ctx, wolken)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveTournamentDeck(ctx, TDeckWrite{ParticipantID: wolken, Slot: 4, PlayerID: roster[0].ID, Inks: "amber_steel", List: "4 X"}, false, &admin.ID, tq); !errors.Is(err, ErrDeckPlayerUsed) {
		t.Errorf("a second deck for one player: %v", err)
	}
	other := st.Participants[1].ID
	foreign, _ := s.TournamentRoster(ctx, other)
	if err := s.SaveTournamentDeck(ctx, TDeckWrite{ParticipantID: wolken, Slot: 4, PlayerID: foreign[0].ID, Inks: "amber_steel", List: "4 X"}, false, &admin.ID, tq); !errors.Is(err, ErrNotInTRoster) {
		t.Errorf("another team's player: %v", err)
	}
	if err := s.RemoveTournamentPlayer(ctx, wolken, roster[0].ID, &admin.ID); !errors.Is(err, ErrPlayerHasDeck) {
		t.Errorf("removing a player with a deck: %v", err)
	}
	if _, err := s.AddTournamentPlayer(ctx, wolken, RegistrationPlayer{Name: "Neu Sechs"}, &admin.ID, tq); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := s.AddTournamentPlayer(ctx, wolken, RegistrationPlayer{Name: "Mehr"}, &admin.ID, tq); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.AddTournamentPlayer(ctx, wolken, RegistrationPlayer{Name: "Zu viel"}, &admin.ID, tq); !errors.Is(err, ErrTRosterFull) {
		t.Errorf("ninth player: %v", err)
	}
	if err := s.UpdateTournamentPlayer(ctx, wolken, roster[1].ID, RegistrationPlayer{Name: "Umbenannt"}, &admin.ID); err != nil {
		t.Errorf("renaming before the start: %v", err)
	}
	if err := s.StartRound(ctx, st.ID, &admin.ID, tq); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateTournamentPlayer(ctx, wolken, roster[1].ID, RegistrationPlayer{Name: "Zu spät"}, &admin.ID); !errors.Is(err, ErrTournamentStarted) {
		t.Errorf("renaming after the start: %v, want ErrTournamentStarted", err)
	}
	if err := s.DeleteTournamentDeck(ctx, wolken, 1, false, &admin.ID); !errors.Is(err, ErrDecksClosed) {
		t.Errorf("manager deletes a deck after the start: %v", err)
	}
	if err := s.DeleteTournamentDeck(ctx, wolken, 1, true, &admin.ID); err != nil {
		t.Errorf("admin deletes a deck after the start: %v", err)
	}
	decks, err := s.TournamentDecks(ctx, st.ID)
	if err != nil || len(decks) != 5 {
		t.Fatalf("decks = %d, %v", len(decks), err)
	}
}

func TestApproveMatchesKnownPlayers(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	admin, _ := signUp(t, s, "chef@example.org", "admin")
	st := demoTournament(t, s)
	reg := pendingDemoRegistration(t, s, st.ID)
	playing, err := s.TournamentRoster(ctx, st.Participants[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	player := func(slug string) *int64 {
		id, err := s.CreatePlayer(ctx, PlayerSettings{Slug: slug, Name: "Bekannt " + slug}, &admin.ID)
		if err != nil {
			t.Fatal(err)
		}
		return &id
	}
	known, unused := player("bekannt"), player("unbenutzt")
	count := func() (n int) {
		if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM players").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := count()

	for name, c := range map[string]struct {
		known []*int64
		want  error
	}{
		"too few":                     {[]*int64{known}, ErrRegistrationPlayers},
		"the same player twice":       {[]*int64{known, known, nil, nil, nil}, ErrPlayerInTournament},
		"a player of another entrant": {[]*int64{&playing[0].ID, nil, nil, nil, nil}, ErrPlayerInTournament},
		"a player who isn't there":    {[]*int64{ptr(int64(999999)), nil, nil, nil, nil}, ErrNoPlayer},
	} {
		if _, err := s.ApproveRegistration(ctx, reg.ID, nil, c.known, &admin.ID, tq); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if n := count(); n != before {
		t.Fatalf("refused approvals left %d players, want %d", n, before)
	}

	ap, err := s.ApproveRegistration(ctx, reg.ID, nil, []*int64{known, nil, unused, nil, nil}, &admin.ID, tq)
	if err != nil {
		t.Fatal(err)
	}
	roster, err := s.TournamentRoster(ctx, ap.ParticipantID)
	if err != nil || len(roster) != 5 || count() != before+3 {
		t.Fatalf("roster = %+v, %v; %d players, want %d", roster, err, count(), before+3)
	}
	if !slices.ContainsFunc(roster, func(p TPlayer) bool { return p.ID == *known && p.Name == "Bekannt bekannt" }) {
		t.Errorf("the known player isn't on the roster under their own name: %+v", roster)
	}

	rename := func(id int64) error {
		return s.UpdateTournamentPlayer(ctx, ap.ParticipantID, id, RegistrationPlayer{Name: "Umbenannt"}, &admin.ID)
	}
	if err := rename(*unused); err != nil {
		t.Errorf("renaming a known player of no other team: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO rosters (season_id, team_id, player_id, role)
		SELECT season_id, team_id, ?, 'player' FROM rosters LIMIT 1`, *known); err != nil {
		t.Fatal(err)
	}
	if err := rename(*known); !errors.Is(err, ErrPlayerKeptElsewhere) {
		t.Errorf("renaming another team's player: %v", err)
	}
	if _, err := s.SetTournamentPlayerPhoto(ctx, ap.ParticipantID, *known, ptr("private/players/x.webp"), &admin.ID); !errors.Is(err, ErrPlayerKeptElsewhere) {
		t.Errorf("a photo for another team's player: %v", err)
	}
	if err := s.SetTournamentPlayerPhotoConsent(ctx, ap.ParticipantID, *known, true, &admin.ID, tq); !errors.Is(err, ErrPlayerKeptElsewhere) {
		t.Errorf("consent for another team's player: %v", err)
	}
	if roster, err = s.TournamentRoster(ctx, ap.ParticipantID); err != nil {
		t.Fatal(err)
	}
	for _, p := range roster {
		if p.Kept != (p.ID != *known) {
			t.Errorf("player %d kept = %v", p.ID, p.Kept)
		}
	}

	exists := func(id int64) (ok bool) {
		if err := s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM players WHERE id = ?)", id).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	var created []int64
	for _, p := range roster {
		if p.ID != *known && p.ID != *unused {
			created = append(created, p.ID)
		}
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO rosters (season_id, team_id, player_id, role)
		SELECT season_id, team_id, ?, 'player' FROM rosters LIMIT 1`, created[1]); err != nil {
		t.Fatal(err)
	}
	for id, stays := range map[int64]bool{created[0]: false, created[1]: true, *unused: true} {
		if err := s.RemoveTournamentPlayer(ctx, ap.ParticipantID, id, &admin.ID); err != nil {
			t.Fatal(err)
		}
		if exists(id) != stays {
			t.Errorf("player %d taken off the roster exists: %v, want %v", id, !stays, stays)
		}
	}

	if err := s.DeleteTournament(ctx, st.ID, &admin.ID); err != nil {
		t.Fatal(err)
	}
	if exists(created[2]) || !exists(*known) || !exists(playing[0].ID) {
		t.Errorf("after deleting the tournament: new %v, known %v, seeded %v", exists(created[2]), exists(*known), exists(playing[0].ID))
	}
}

func TestKnownPlayerBackOnTheTournamentRoster(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	admin, _ := signUp(t, s, "chef@example.org", "admin")
	st := demoTournament(t, s)
	reg := pendingDemoRegistration(t, s, st.ID)
	known, err := s.CreatePlayer(ctx, PlayerSettings{Slug: "zora-zufall", Name: "Zora Zufall"}, &admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	ap, err := s.ApproveRegistration(ctx, reg.ID, nil, []*int64{&known, nil, nil, nil, nil}, &admin.ID, tq)
	if err != nil {
		t.Fatal(err)
	}
	add := func(id int64) error { return s.AddKnownTournamentPlayer(ctx, ap.ParticipantID, id, &admin.ID, tq) }
	found := func() []RosterCandidate {
		t.Helper()
		list, err := s.TournamentCandidates(ctx, st.ID, "zora")
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	if list := found(); len(list) != 0 {
		t.Errorf("a player on a roster is offered: %+v", list)
	}
	if err := add(known); !errors.Is(err, ErrPlayerInTournament) {
		t.Errorf("adding a player twice: %v", err)
	}
	if err := s.RemoveTournamentPlayer(ctx, ap.ParticipantID, known, &admin.ID); err != nil {
		t.Fatal(err)
	}
	if list := found(); len(list) != 1 || list[0].ID != known || list[0].LastTeam != nil {
		t.Errorf("candidates = %+v, want the removed player", list)
	}
	if err := add(known); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveTournamentPlayer(ctx, ap.ParticipantID, known, &admin.ID); err != nil {
		t.Fatal(err)
	}
	if list := found(); len(list) != 1 {
		t.Errorf("a known player is gone after leaving the roster: %+v", list)
	}
	if err := add(999999); !errors.Is(err, ErrNoPlayer) {
		t.Errorf("adding nobody: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO rosters (season_id, team_id, player_id, role)
		SELECT season_id, team_id, ?, 'player' FROM rosters LIMIT 1`, known); err != nil {
		t.Fatal(err)
	}
	if list := found(); len(list) != 1 || list[0].LastTeam == nil {
		t.Errorf("candidates = %+v, want the player with their league team", list)
	}
	if err := s.StartRound(ctx, st.ID, &admin.ID, tq); err != nil {
		t.Fatal(err)
	}
	if err := add(known); !errors.Is(err, ErrTournamentStarted) {
		t.Errorf("adding after the start: %v", err)
	}
}

func TestActiveParticipationPrefersTheRunningTournament(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	admin, _ := signUp(t, s, "chef@example.org", "admin")
	st := demoTournament(t, s)
	if err := s.StartRound(ctx, st.ID, &admin.ID, tq); err != nil {
		t.Fatal(err)
	}
	next, err := s.CreateTournament(ctx, TournamentSettings{Name: "Nächste Quali", RoundsTotal: 3, RoundMinutes: 60}, &admin.ID, tq)
	if err != nil {
		t.Fatal(err)
	}
	team := st.Participants[0].Team.ID
	if _, err := s.db.ExecContext(ctx, "INSERT INTO participants (tournament_id, team_id, seed, created_at) VALUES (?, ?, 1, ?)",
		next, team, stamp(tq)); err != nil {
		t.Fatal(err)
	}
	got, p, err := s.ActiveParticipation(ctx, team)
	if err != nil || got == nil || got.ID != st.ID || p == nil || p.ID != st.Participants[0].ID {
		t.Fatalf("ActiveParticipation = %+v, %+v, %v, want the running tournament %d", got, p, err, st.ID)
	}
}

func TestPruneRegistrationsOfUnfinishedTournament(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	contacts := func() (n int) {
		if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM quali_registrations WHERE email IS NOT NULL").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := contacts()
	if before == 0 {
		t.Fatal("the demo has no registration contact")
	}
	if n, err := s.PruneRegistrations(ctx, time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)); err != nil || n != 0 || contacts() != before {
		t.Fatalf("within 90 days of the start: %d, %v, %d left", n, err, contacts())
	}
	if n, err := s.PruneRegistrations(ctx, time.Date(2027, 3, 13, 0, 0, 0, 0, time.UTC)); err != nil || n != int64(before) || contacts() != 0 {
		t.Fatalf("90 days after the start: %d, %v, %d left", n, err, contacts())
	}
}
