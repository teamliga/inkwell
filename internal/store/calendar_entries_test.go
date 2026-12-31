package store

import (
	"context"
	"errors"
	"testing"
)

func TestCalendarEntries(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	by := ptr(int64(1))
	list, err := s.CalendarEntries(ctx)
	if err != nil || len(list) != 3 || list[0].Title != "Winterpause" || *list[0].EndsOn != "2027-01-04" {
		t.Fatalf("entries = %+v, %v", list, err)
	}
	id, err := s.CreateCalendarEntry(ctx, CalendarSettings{Title: "Playoffs", StartsOn: "2026-12-12", Kind: "league"}, by)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateCalendarEntry(ctx, id, CalendarSettings{Title: "Playoffs", StartsOn: "2026-12-13", Kind: "league"}, by); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.CalendarEntries(ctx); list[0].ID != id || list[0].StartsOn != "2026-12-13" {
		t.Fatalf("entries = %+v", list)
	}
	if err := s.DeleteCalendarEntry(ctx, id, by); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCalendarEntry(ctx, id, by); !errors.Is(err, ErrNoCalendarEntry) {
		t.Fatalf("delete twice = %v", err)
	}
}
