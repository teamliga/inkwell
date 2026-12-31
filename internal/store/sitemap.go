package store

import (
	"context"
)

// What /sitemap.xml lists: the public pages of teams, players, matches with a
// published result, public streamer profiles and the static pages.

func column[T any](ctx context.Context, q querier, query string) ([]T, error) {
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		var v T
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) SitemapTeams(ctx context.Context) ([]string, error) {
	return column[string](ctx, s.db, "SELECT slug FROM teams ORDER BY slug")
}

// SitemapPlayers leaves out erased players.
func (s *Store) SitemapPlayers(ctx context.Context) ([]string, error) {
	return column[string](ctx, s.db, "SELECT slug FROM players WHERE erased_at IS NULL ORDER BY slug")
}

func (s *Store) SitemapMatches(ctx context.Context) ([]int64, error) {
	return column[int64](ctx, s.db, "SELECT id FROM matches WHERE has_result AND published ORDER BY id")
}

func (s *Store) SitemapStreamers(ctx context.Context) ([]string, error) {
	return column[string](ctx, s.db, "SELECT slug FROM streamers WHERE public ORDER BY slug")
}

type SitemapPage struct {
	Slug      string
	HasBody   bool
	UpdatedAt *string
}

func (s *Store) SitemapPages(ctx context.Context) ([]SitemapPage, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT slug, body <> '', updated_at FROM pages ORDER BY slug")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SitemapPage
	for rows.Next() {
		var p SitemapPage
		if err := rows.Scan(&p.Slug, &p.HasBody, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) SitemapSponsors(ctx context.Context) ([]string, error) {
	return column[string](ctx, s.db, "SELECT slug FROM sponsors WHERE active ORDER BY slug")
}

func (s *Store) SitemapContests(ctx context.Context) ([]string, error) {
	return column[string](ctx, s.db, "SELECT slug FROM contests WHERE published ORDER BY slug")
}
