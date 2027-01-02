package store

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"time"
)

// Page is a static page: its title and Markdown body.
type Page struct {
	Slug      string
	Title     string
	Body      string
	UpdatedAt *string
}

// Page is nil if there is no page with that slug.
func (s *Store) Page(ctx context.Context, slug string) (*Page, error) {
	p := &Page{}
	err := s.db.QueryRowContext(ctx, "SELECT slug, title, body, updated_at FROM pages WHERE slug = ?", slug).
		Scan(&p.Slug, &p.Title, &p.Body, &p.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return p, err
}

// NewsPost is a post written by hand.
type NewsPost struct {
	ID          int64
	Slug        string
	Title       string
	Body        string
	SeasonID    *int64
	PublishedAt time.Time
	Pinned      bool
}

// NewsPosts lists the posts published by now: pinned ones first, then the newest. A post whose
// published_at doesn't parse as RFC 3339 is left out rather than shown at a
// made-up time.
func (s *Store) NewsPosts(ctx context.Context, now time.Time) ([]NewsPost, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, slug, title, body, season_id, published_at, pinned FROM news
		WHERE published_at IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NewsPost{}
	for rows.Next() {
		var p NewsPost
		var at string
		if err := rows.Scan(&p.ID, &p.Slug, &p.Title, &p.Body, &p.SeasonID, &at, &p.Pinned); err != nil {
			return nil, err
		}
		t, err := time.Parse(time.RFC3339, at)
		if err != nil || t.After(now) {
			continue
		}
		p.PublishedAt = t
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b NewsPost) int {
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		return cmp.Or(b.PublishedAt.Compare(a.PublishedAt), cmp.Compare(b.ID, a.ID))
	})
	return out, nil
}

// NewsPostBySlug is nil if there is no post with that slug that is published by now.
func (s *Store) NewsPostBySlug(ctx context.Context, slug string, now time.Time) (*NewsPost, error) {
	var p NewsPost
	var at *string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, slug, title, body, season_id, published_at, pinned FROM news WHERE slug = ?`, slug).
		Scan(&p.ID, &p.Slug, &p.Title, &p.Body, &p.SeasonID, &at, &p.Pinned)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if at == nil {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, *at)
	if err != nil || t.After(now) {
		return nil, nil
	}
	p.PublishedAt = t
	return &p, nil
}
