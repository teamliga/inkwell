package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func placement(place int, name, tag string) SetChampsPlacement {
	p := SetChampsPlacement{Place: place, PlayerName: name}
	if tag != "" {
		p.Gamertag = &tag
	}
	return p
}

func TestRankSetChamps(t *testing.T) {
	points := [8]int{10, 7, 5, 5, 3, 3, 3, 3}
	events := []SetChampsEvent{
		{ID: 2, SetChampsEventSettings: SetChampsEventSettings{Top8: []SetChampsPlacement{
			placement(1, "Mia K", "Sternchen"), placement(2, "Ole B", ""), placement(3, "Ida F", "Funke")}}},
		{ID: 1, SetChampsEventSettings: SetChampsEventSettings{Top8: []SetChampsPlacement{
			placement(1, "Ole B", ""), placement(2, "Mia Kr", "sternchen "), placement(5, "Ida F", "Funke"), placement(8, "Ben", "")}}},
	}
	got := RankSetChamps(events, points)
	var lines []string
	for _, r := range got {
		lines = append(lines, fmt.Sprintf("%d %s %d/%d/%d best %d: %d", r.Rank, r.Name, r.Events, r.Top8, r.Wins, r.BestPlace, r.Points))
	}
	want := []string{
		"1 Mia K 2/2/1 best 1: 17",
		"1 Ole B 2/2/1 best 1: 17",
		"3 Ida F 2/2/0 best 3: 8",
		"4 Ben 1/1/0 best 8: 3",
	}
	if !slices.Equal(lines, want) {
		t.Fatalf("ranking:\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	points[0] = 20
	if top := RankSetChamps(events, points)[0]; top.Points != 27 || top.Rank != 1 {
		t.Fatalf("with 20 for a win: %+v", top)
	}
}

func TestSetChampsImport(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	store, src := "Spielwiese", "4711"
	ev := SetChampsEventSettings{SetNumber: 9, Name: "Set Champs Köln", StoreName: &store, Country: "DE", EventDate: "2026-10-04",
		SourceID: &src, Top8: []SetChampsPlacement{placement(1, "Mia K", "Sternchen")}}
	before, _ := s.DataVersion(ctx)
	items, err := s.ImportSetChampsEvents(ctx, []SetChampsEventSettings{ev}, true, nil, t0)
	if err != nil || len(items) != 1 || items[0].Action != ImportCreate {
		t.Fatalf("dry run = %+v, %v", items, err)
	}
	if list, _ := s.SetChampsEvents(ctx, 0); len(list) != 0 {
		t.Fatalf("a dry run stored %+v", list)
	}
	if after, _ := s.DataVersion(ctx); after != before {
		t.Fatal("a dry run bumped data_version")
	}
	if items, err = s.ImportSetChampsEvents(ctx, []SetChampsEventSettings{ev}, false, nil, t0); err != nil || items[0].Action != ImportCreate {
		t.Fatalf("import = %+v, %v", items, err)
	}
	if items, _ = s.ImportSetChampsEvents(ctx, []SetChampsEventSettings{ev}, false, nil, t0); items[0].Action != ImportSame {
		t.Fatalf("same again = %+v", items)
	}
	ev.Top8 = append(ev.Top8, placement(2, "Ole B", ""))
	ev.Name = "Set Champs Köln (Nachtrag)"
	if items, _ = s.ImportSetChampsEvents(ctx, []SetChampsEventSettings{ev}, false, nil, t0); items[0].Action != ImportUpdate || items[0].Before == nil {
		t.Fatalf("changed = %+v", items)
	}
	list, _ := s.SetChampsEvents(ctx, 9)
	if len(list) != 1 || len(list[0].Top8) != 2 || list[0].Name != ev.Name {
		t.Fatalf("events = %+v", list)
	}
	if list, _ := s.SetChampsEvents(ctx, 8); len(list) != 0 {
		t.Fatalf("set 8 = %+v", list)
	}
	var audits int
	mustQuery(t, s, "SELECT count(*) FROM audit_log WHERE action = 'set_champs.import'", &audits)
	if audits != 2 {
		t.Fatalf("%d import audits, want 2 (unchanged imports aren't audited)", audits)
	}
}

func TestRecruitFlow(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	admin := mustInvite(t, s, "admin@example.org")
	mustExec(t, s, `INSERT INTO judge_questions (prompt, options, correct, points, active, created_at)
		VALUES ('Wer entscheidet?', '["Ich","Der Judge"]', '[1]', 2, 1, '2026-11-01T00:00:00Z')`)
	two := 2
	link, token, err := s.CreateRecruitLink(ctx, "judge", "Discord-Aufruf", &two, t0.AddDate(0, 0, 30), &admin, t0)
	if err != nil {
		t.Fatal(err)
	}
	var stored []byte
	if err := s.db.QueryRow("SELECT token_hash FROM recruit_links WHERE id = ?", link.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if len(stored) != 32 || strings.Contains(string(stored), token) {
		t.Fatalf("stored token = %x", stored)
	}
	app := RecruitApplicationSettings{Name: "Jo", Email: "Jo@Example.org", Discord: "jo.judge"}
	if _, err := s.Apply(ctx, token, "streamer", app, t0); !errors.Is(err, ErrNoRecruitLink) {
		t.Fatalf("applying as the wrong kind: %v", err)
	}
	testToken, err := s.Apply(ctx, token, "judge", app, t0)
	if err != nil || testToken == "" {
		t.Fatalf("apply = %q, %v", testToken, err)
	}
	if test, err := s.JudgeTestByToken(ctx, testToken, t0); err != nil || test.Name != "Jo" || *test.Email != "jo@example.org" {
		t.Fatalf("judge test = %+v, %v", test, err)
	}
	if _, err := s.Apply(ctx, token, "judge", RecruitApplicationSettings{Name: "Bo", Email: "bo@example.org", Discord: "bo"}, t0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(ctx, token, "judge", app, t0); !errors.Is(err, ErrNoRecruitLink) {
		t.Fatalf("a third use of a two-use link: %v", err)
	}
	apps, err := s.RecruitApplications(ctx)
	if err != nil || len(apps) != 2 || apps[0].Test == nil && apps[1].Test == nil {
		t.Fatalf("applications = %+v, %v", apps, err)
	}
	var jo RecruitApplication
	for _, a := range apps {
		if a.Name == "Jo" {
			jo = a
		}
	}
	_, invite, err := s.InviteApplicant(ctx, jo.ID, &admin, t0)
	if err != nil || invite == "" {
		t.Fatalf("invite = %q, %v", invite, err)
	}
	acc, err := s.AccountByEmail(ctx, "jo@example.org")
	if err != nil || !acc.HasRole("judge") {
		t.Fatalf("account = %+v, %v", acc, err)
	}
	if _, _, err := s.InviteApplicant(ctx, jo.ID, &admin, t0); !errors.Is(err, ErrApplicationHandled) {
		t.Fatalf("inviting twice: %v", err)
	}

	link2, token2, _ := s.CreateRecruitLink(ctx, "streamer", "Kurz", nil, t0.Add(time.Hour), &admin, t0)
	if _, err := s.Apply(ctx, token2, "streamer", app, t0.Add(2*time.Hour)); !errors.Is(err, ErrNoRecruitLink) {
		t.Fatalf("an expired link: %v", err)
	}
	if err := s.RevokeRecruitLink(ctx, link2.ID, &admin, t0); err != nil {
		t.Fatal(err)
	}

	if n, err := s.PruneRecruitApplications(ctx, t0.AddDate(0, 0, RecruitHandledDays+1)); err != nil || n != 1 {
		t.Fatalf("prune handled = %d, %v", n, err)
	}
	if n, err := s.PruneRecruitApplications(ctx, t0.AddDate(0, 0, RecruitOpenDays+1)); err != nil || n != 1 {
		t.Fatalf("prune open = %d, %v", n, err)
	}
}

func TestSponsors(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	a, err := s.CreateSponsor(ctx, SponsorSettings{Slug: "spielwiese", Name: "Spielwiese", Tier: "main", Active: true}, nil, t0)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := s.CreateSponsor(ctx, SponsorSettings{Slug: "kartenhaus", Name: "Kartenhaus", Tier: "partner"}, nil, t0)
	if _, err := s.CreateSponsor(ctx, SponsorSettings{Slug: "spielwiese", Name: "Doppelt", Tier: "partner"}, nil, t0); !errors.Is(err, ErrSponsorSlug) {
		t.Fatalf("duplicate slug: %v", err)
	}
	if err := s.OrderSponsors(ctx, []int64{b, a}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.OrderSponsors(ctx, []int64{b}, nil); !errors.Is(err, ErrNoSponsor) {
		t.Fatalf("partial order: %v", err)
	}
	list, _ := s.Sponsors(ctx)
	if len(list) != 2 || list[0].ID != b {
		t.Fatalf("sponsors = %+v", list)
	}
	if active, _ := s.ActiveSponsors(ctx); len(active) != 1 || active[0].ID != a {
		t.Fatalf("active = %+v", active)
	}
	rel := "uploads/sponsors/abc.png"
	if err := s.SetSponsorLogo(ctx, a, &rel, nil); err != nil {
		t.Fatal(err)
	}
	if files, _ := s.StoredFiles(ctx); !files[rel] {
		t.Fatalf("stored files = %v, want the sponsor logo kept by the sweep", files)
	}
}
