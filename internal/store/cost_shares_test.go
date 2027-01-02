package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestCostShares(t *testing.T) {
	s := surveyLeague(t)
	ctx := context.Background()
	now := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)

	if cents, err := s.CostShareAmount(ctx, 2); err != nil || cents != nil {
		t.Fatalf("amount of a new season = %v %v", cents, err)
	}
	rows, err := s.SeasonCostShares(ctx, 2)
	if err != nil || len(rows) != 2 || rows[0].Team.Slug != "crows" || rows[0].Status != "open" || rows[1].Team.Slug != "bears" {
		t.Fatalf("shares = %+v %v", rows, err)
	}

	if err := s.SetCostShareAmount(ctx, 2, ptr(1000), nil); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCostShareAmount(ctx, 2, ptr(1000), nil); err != nil {
		t.Fatal(err)
	}
	if cents, _ := s.CostShareAmount(ctx, 2); cents == nil || *cents != 1000 {
		t.Fatalf("amount = %v", cents)
	}
	if err := s.SetCostShareAmount(ctx, 2, nil, nil); err != nil {
		t.Fatal(err)
	}
	if cents, _ := s.CostShareAmount(ctx, 2); cents != nil {
		t.Fatalf("amount after clearing = %v", *cents)
	}
	if err := s.SetCostShareAmount(ctx, 9, ptr(1000), nil); !errors.Is(err, ErrNoSeason) {
		t.Fatalf("unknown season: %v", err)
	}
	if _, err := s.CostShareAmount(ctx, 9); !errors.Is(err, ErrNoSeason) {
		t.Fatalf("unknown season: %v", err)
	}

	paid, note := "2027-01-09", "bar beim Ligatreffen"
	c, err := s.SetCostShare(ctx, 2, 1, CostShareSettings{Status: "paid", PaidOn: &paid, Note: &note}, nil, now)
	if err != nil || c.Status != "paid" || *c.PaidOn != paid || *c.Note != note || c.UpdatedAt == nil {
		t.Fatalf("paid = %+v %v", c, err)
	}
	if c, err = s.SetCostShare(ctx, 2, 1, CostShareSettings{Status: "paid", PaidOn: &paid, Note: &note}, nil, now); err != nil {
		t.Fatalf("the same again = %+v %v", c, err)
	}
	if c, err = s.SetCostShare(ctx, 2, 1, CostShareSettings{Status: "waived", PaidOn: &paid}, nil, now); err != nil || c.PaidOn != nil || c.Note != nil {
		t.Fatalf("waived keeps no day = %+v %v", c, err)
	}
	if mine, err := s.TeamCostShareFor(ctx, 2, 1); err != nil || mine.Status != "waived" {
		t.Fatalf("the team's own = %+v %v", mine, err)
	}

	for action, want := range map[string]int{"cost_share_amount.update": 2, "cost_share.update": 2} {
		var n int
		mustQuery(t, s, "SELECT count(*) FROM audit_log WHERE action = '"+action+"'", &n)
		if n != want {
			t.Errorf("%d audit entries for %s, want %d", n, action, want)
		}
	}
	if _, err := s.SetCostShare(ctx, 2, 3, CostShareSettings{Status: "paid"}, nil, now); !errors.Is(err, ErrNoEntry) {
		t.Fatalf("qualifier entry: %v", err)
	}
	if _, err := s.SetCostShare(ctx, 2, 4, CostShareSettings{Status: "paid"}, nil, now); !errors.Is(err, ErrNoEntry) {
		t.Fatalf("team not entered: %v", err)
	}
	if _, err := s.TeamCostShareFor(ctx, 2, 4); !errors.Is(err, ErrNoEntry) {
		t.Fatal(err)
	}
}
