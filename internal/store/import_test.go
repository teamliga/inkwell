package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

func TestGamesAllowUnknownOnPlay(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "test.db"))
	defer s.Close()
	ctx := context.Background()
	err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(constraintsLeague + `
			INSERT INTO games (match_id, table_no, game_no, a_on_play, winner, overtime, recorded_at) VALUES (10, 1, 2, 0, 'draw', 1, '2026-09-01T20:00:00Z');
			UPDATE matches SET published = 1 WHERE id = 10;
			INSERT INTO pairings (match_id, table_no) VALUES (10, 2);
			INSERT INTO games (match_id, table_no, game_no, winner) VALUES (10, 2, 1, 'b')`)
		return err
	})
	if err != nil {
		t.Fatalf("a game without a_on_play: %v", err)
	}
	m, err := s.Match(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	var onPlay []string
	for _, tb := range m.Tables {
		for _, g := range tb.Games {
			if g.AOnPlay == nil {
				onPlay = append(onPlay, "nil")
			} else {
				onPlay = append(onPlay, fmt.Sprint(*g.AOnPlay))
			}
		}
	}
	if fmt.Sprint(onPlay) != "[true false nil]" {
		t.Fatalf("a_on_play read back as %v, want [true false nil]", onPlay)
	}
}

func TestAliases(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "test.db"))
	defer s.Close()
	ctx := context.Background()
	if err := s.AddAlias(ctx, "nova", "owl-nova", "renamed in Saison 3"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddAlias(ctx, "nova-alt", "owl-nova", ""); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, alias, slug string }{
		{"an alias of itself", "anna", "anna"},
		{"an alias pointing at an alias", "old-nova", "nova"},
		{"an alias of a canonical slug", "owl-nova", "someone"},
	} {
		if err := s.AddAlias(ctx, c.alias, c.slug, ""); !errors.Is(err, ErrAliasChain) {
			t.Errorf("%s: err = %v, want ErrAliasChain", c.name, err)
		}
	}
	if err := s.AddAlias(ctx, "nova", "owl-nova", "same player"); err != nil {
		t.Fatalf("re-adding an alias: %v", err)
	}

	got, err := s.Aliases(ctx)
	if err != nil || fmt.Sprint(got) != "map[nova:owl-nova nova-alt:owl-nova]" {
		t.Fatalf("Aliases = %v (%v)", got, err)
	}
	list, err := s.AliasList(ctx)
	if err != nil || len(list) != 2 || list[0].Alias != "nova" || list[0].Slug != "owl-nova" ||
		list[0].Note == nil || *list[0].Note != "same player" || list[1].Note != nil {
		t.Fatalf("AliasList = %+v (%v)", list, err)
	}

	before, _ := s.DataVersion(ctx)
	if err := s.RemoveAlias(ctx, "nova"); err != nil {
		t.Fatal(err)
	}
	if after, _ := s.DataVersion(ctx); after != before+1 {
		t.Errorf("data_version %d after removing an alias, want %d", after, before+1)
	}
	if err := s.RemoveAlias(ctx, "nova"); !errors.Is(err, ErrNoAlias) {
		t.Errorf("removing a missing alias: err = %v, want ErrNoAlias", err)
	}
	if got, _ := s.Aliases(ctx); fmt.Sprint(got) != "map[nova-alt:owl-nova]" {
		t.Errorf("Aliases after removal = %v", got)
	}
}

func TestPlayerProfileFollowsAliases(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	if err := s.AddAlias(ctx, "anton-w", "anton-wolf", ""); err != nil {
		t.Fatal(err)
	}
	p, err := s.PlayerProfile(ctx, "anton-w")
	if err != nil || p == nil || p.Slug != "anton-wolf" {
		t.Fatalf("PlayerProfile(alias) = %+v (%v), want anton-wolf", p, err)
	}
	if err := s.AddAlias(ctx, "smilla-werner", "anton-wolf", ""); err != nil {
		t.Fatal(err)
	}
	if p, err := s.PlayerProfile(ctx, "smilla-werner"); err != nil || p == nil || p.Slug != "smilla-werner" {
		t.Fatalf("PlayerProfile of an alias that is still a player = %+v (%v), want that player", p, err)
	}
	if err := s.AddAlias(ctx, "gone", "not-imported-yet", ""); err != nil {
		t.Fatal(err)
	}
	if p, err := s.PlayerProfile(ctx, "gone"); err != nil || p != nil {
		t.Fatalf("PlayerProfile of an alias without its player = %+v (%v), want nil", p, err)
	}
}
