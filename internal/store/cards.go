package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"inkwell/internal/decks"
)

type Set struct {
	Code       string
	LorcastID  string
	Name       string
	ReleasedAt *string
}

type Card struct {
	ID              string
	SetCode         string
	CollectorNumber string
	Name            string
	Version         *string
	Cost            int
	Ink             *string
	Inkable         bool
	Types           []string
	Rarity          string
	CoreLegality    *string
	ImageURL        *string
	ReleasedAt      *string
	MaxCopies       *int
}

// SaveCards upserts a card sync's sets and cards in one transaction and records
// the sync's time. Cards missing from a sync are kept, since decks may name them.
// It returns the ids of cards whose image URL changed, so their cached image can
// be dropped.
func (s *Store) SaveCards(ctx context.Context, sets []Set, cards []Card, at time.Time) (changedImages []string, err error) {
	err = s.Write(ctx, func(tx *sql.Tx) error {
		changedImages = nil
		for _, st := range sets {
			_, err := tx.ExecContext(ctx, `
				INSERT INTO sets (code, lorcast_id, name, released_at) VALUES (?, ?, ?, ?)
				ON CONFLICT (code) DO UPDATE SET lorcast_id = excluded.lorcast_id, name = excluded.name,
					released_at = excluded.released_at`,
				st.Code, st.LorcastID, st.Name, st.ReleasedAt)
			if err != nil {
				return err
			}
		}
		old := map[string]string{}
		rows, err := tx.QueryContext(ctx, "SELECT id, image_url FROM cards WHERE image_url IS NOT NULL")
		if err != nil {
			return err
		}
		for rows.Next() {
			var id, url string
			if err := rows.Scan(&id, &url); err != nil {
				rows.Close()
				return err
			}
			old[id] = url
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		upsert, err := tx.PrepareContext(ctx, `
			INSERT INTO cards (id, set_code, collector_number, name, version, match_key, cost, ink, inkable,
			                   types, rarity, core_legality, image_url, released_at, max_copies)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET set_code = excluded.set_code, collector_number = excluded.collector_number,
				name = excluded.name, version = excluded.version, match_key = excluded.match_key, cost = excluded.cost,
				ink = excluded.ink, inkable = excluded.inkable, types = excluded.types, rarity = excluded.rarity,
				core_legality = excluded.core_legality, image_url = excluded.image_url, released_at = excluded.released_at,
				max_copies = excluded.max_copies`)
		if err != nil {
			return err
		}
		defer upsert.Close()
		for _, c := range cards {
			version := ""
			if c.Version != nil {
				version = *c.Version
			}
			_, err := upsert.ExecContext(ctx, c.ID, c.SetCode, c.CollectorNumber, c.Name, c.Version,
				decks.FullKey(c.Name, version), c.Cost, c.Ink, c.Inkable, strings.Join(c.Types, ","), c.Rarity,
				c.CoreLegality, c.ImageURL, c.ReleasedAt, c.MaxCopies)
			if err != nil {
				return err
			}
			if prev, ok := old[c.ID]; ok && (c.ImageURL == nil || *c.ImageURL != prev) {
				changedImages = append(changedImages, c.ID)
			}
		}
		_, err = tx.ExecContext(ctx, "UPDATE meta SET value = ? WHERE key = 'cards_synced_at'", at.Unix())
		return err
	})
	return changedImages, err
}

// CardsSyncedAt is the time of the last card sync, or the zero time if there was none.
func (s *Store) CardsSyncedAt(ctx context.Context) (time.Time, error) {
	var unix int64
	err := s.db.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = 'cards_synced_at'").Scan(&unix)
	if err != nil || unix == 0 {
		return time.Time{}, err
	}
	return time.Unix(unix, 0), nil
}

// CardImageURL is the upstream image of a card, or "" if it has none or doesn't exist.
func (s *Store) CardImageURL(ctx context.Context, id string) (string, error) {
	var url sql.NullString
	err := s.db.QueryRowContext(ctx, "SELECT image_url FROM cards WHERE id = ?", id).Scan(&url)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return url.String, err
}

// A name has a printing per set it appears in. A deck shows the latest regular
// printing: from a main set (numbered) rather than a promo set, not an alternate
// art rarity, and the newest of those, since reprints carry the current text.
const printingOrder = `
	rarity IN ('Enchanted', 'Iconic', 'Epic', 'Promo'),
	set_code NOT GLOB '[0-9]*',
	released_at IS NULL, released_at DESC, id`

// CardsByKey looks up the cards named by deck lines, keyed by decks.Key.
func (s *Store) CardsByKey(ctx context.Context, keys []string) (map[string]decks.Card, error) {
	out := map[string]decks.Card{}
	if len(keys) == 0 {
		return out, nil
	}
	args := make([]any, len(keys))
	for i, k := range keys {
		args[i] = k
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT match_key, id, name, version, cost, ink, inkable, types, rarity, set_code, collector_number,
		       image_url IS NOT NULL, max_copies
		FROM cards WHERE match_key IN (`+strings.Repeat("?,", len(keys)-1)+`?)
		ORDER BY match_key, `+printingOrder, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, types string
		var version, ink sql.NullString
		var maxCopies sql.NullInt64
		var c decks.Card
		err := rows.Scan(&key, &c.ID, &c.Name, &version, &c.Cost, &ink, &c.Inkable, &types, &c.Rarity,
			&c.SetCode, &c.Number, &c.HasImage, &maxCopies)
		if err != nil {
			return nil, err
		}
		if _, seen := out[key]; seen {
			continue
		}
		c.Version, c.Ink, c.Types = version.String, ink.String, strings.Split(types, ",")
		if maxCopies.Valid {
			n := int(maxCopies.Int64)
			c.MaxCopies = &n
		}
		out[key] = c
	}
	return out, rows.Err()
}
