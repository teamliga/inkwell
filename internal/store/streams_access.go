package store

import (
	"context"
	"database/sql"
	"errors"
)

var ErrNoStream = errors.New("match has no stream")

// StreamAccess is who streams a match: the streams row and its streamer.
type StreamAccess struct {
	StreamerID   int64
	StreamerName string
	// The streamer's account; nil for an imported profile without one.
	AccountID  *int64
	CoStreamer *string
}

func (s *Store) StreamAccess(ctx context.Context, matchID int64) (StreamAccess, error) {
	var a StreamAccess
	err := s.db.QueryRowContext(ctx, `SELECT st.id, st.name, st.account_id, x.co_streamer
		FROM streams x JOIN streamers st ON st.id = x.streamer_id WHERE x.match_id = ?`, matchID).
		Scan(&a.StreamerID, &a.StreamerName, &a.AccountID, &a.CoStreamer)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNoStream
	}
	return a, err
}

func (a StreamAccess) StreamedBy(accountID int64) bool {
	return a.AccountID != nil && *a.AccountID == accountID
}
