package store

import (
	"context"
	"time"
)

// SiteContent says which optional parts of the site have something to show.
// The site links only those, so a league can start without sponsors, raffles
// or a rulebook and add them later: an area appears once it has content.
type SiteContent struct {
	// The content pages with a text (slugs); an empty page isn't linked.
	Pages []string
	// Active sponsors.
	Sponsors bool
	// Published contests that have started.
	Contests bool
	// Set Champs events.
	SetChamps bool
	// Public streamer profiles.
	StreamerTeam bool
	// A public qualifier tournament.
	Qualifier bool
}

func (s *Store) SiteContent(ctx context.Context, now time.Time) (SiteContent, error) {
	var c SiteContent
	err := s.db.QueryRowContext(ctx, `SELECT
		EXISTS (SELECT 1 FROM sponsors WHERE active),
		EXISTS (SELECT 1 FROM contests WHERE published AND starts_at <= ?),
		EXISTS (SELECT 1 FROM set_champs_events),
		EXISTS (SELECT 1 FROM streamers WHERE public),
		EXISTS (SELECT 1 FROM tournaments WHERE public)`, stamp(now)).
		Scan(&c.Sponsors, &c.Contests, &c.SetChamps, &c.StreamerTeam, &c.Qualifier)
	if err != nil {
		return c, err
	}
	c.Pages, err = column[string](ctx, s.db, "SELECT slug FROM pages WHERE trim(body) <> '' ORDER BY slug")
	if c.Pages == nil {
		c.Pages = []string{}
	}
	return c, err
}
