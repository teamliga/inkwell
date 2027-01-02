package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var ErrNoChatMessage = errors.New("no such chat message in the match")

const (
	// ChatPage is how many messages a chat shows at most.
	ChatPage = 200
	// ChatRetentionDays is how long a match's chat is kept after the match.
	ChatRetentionDays = 180
)

type ChatMessage struct {
	ID        int64
	AccountID *int64
	// The author's name; nil if the account has none or is gone.
	Author *string
	// The side the author wrote for; nil for an admin.
	Team      *MatchTeam
	Body      string
	CreatedAt string
}

const chatQuery = `SELECT c.id, c.account_id, nullif(a.name, ''), t.id, t.slug, t.name, c.body, c.created_at
	FROM match_chat c LEFT JOIN accounts a ON a.id = c.account_id LEFT JOIN teams t ON t.id = c.team_id`

func scanChat(row interface{ Scan(...any) error }) (ChatMessage, error) {
	var m ChatMessage
	var teamID *int64
	var slug, name *string
	err := row.Scan(&m.ID, &m.AccountID, &m.Author, &teamID, &slug, &name, &m.Body, &m.CreatedAt)
	if teamID != nil {
		m.Team = &MatchTeam{*teamID, *slug, *name}
	}
	return m, err
}

// ChatMessages are a match's messages after the one with id after, oldest
// first; with after 0, the latest ChatPage.
func (s *Store) ChatMessages(ctx context.Context, matchID, after int64) ([]ChatMessage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT * FROM (`+chatQuery+`
		WHERE c.match_id = ?1 AND c.id > ?2 ORDER BY c.id DESC LIMIT ?3) ORDER BY 1`, matchID, after, ChatPage)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChatMessage{}
	for rows.Next() {
		m, err := scanChat(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// PostChat adds a message. Messages aren't audited: the chat is the record.
func (s *Store) PostChat(ctx context.Context, matchID, accountID int64, teamID *int64, body string, now time.Time) (ChatMessage, error) {
	var m ChatMessage
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		var id int64
		if err := tx.QueryRowContext(ctx, "INSERT INTO match_chat (match_id, account_id, team_id, body, created_at) VALUES (?, ?, ?, ?, ?) RETURNING id",
			matchID, accountID, teamID, body, stamp(now)).Scan(&id); err != nil {
			return err
		}
		var err error
		m, err = scanChat(tx.QueryRowContext(ctx, chatQuery+" WHERE c.id = ?", id))
		return err
	})
	return m, err
}

// DeleteChat removes a message for good; the audit entry names its author,
// not what it said.
func (s *Store) DeleteChat(ctx context.Context, matchID, id int64, by *int64) error {
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		var author *int64
		err := tx.QueryRowContext(ctx, "DELETE FROM match_chat WHERE id = ? AND match_id = ? RETURNING account_id", id, matchID).Scan(&author)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoChatMessage
		}
		if err != nil {
			return err
		}
		target, err := matchTarget(ctx, tx, matchID)
		if err != nil {
			return err
		}
		return audit(ctx, tx, by, "chat.delete", target, map[string]any{"account": author})
	})
}

// PruneMatchChat deletes the chat of matches more than ChatRetentionDays past:
// past their date, else the end of their matchday, else, once they have a
// result, the chat's last message. Without any of these the chat goes
// ChatUndatedMonths after its last message.
func (s *Store) PruneMatchChat(ctx context.Context, now time.Time) (int64, error) {
	var n int64
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM match_chat WHERE match_id IN (
			SELECT m.id FROM matches m LEFT JOIN matchdays md ON md.id = m.matchday_id
			WHERE m.id IN (SELECT match_id FROM match_chat)
			  AND (coalesce(m.scheduled_at, md.date_to || 'T23:59:59Z',
			               CASE WHEN m.has_result THEN (SELECT max(created_at) FROM match_chat c WHERE c.match_id = m.id) END) < ?1
			  OR m.scheduled_at IS NULL AND md.date_to IS NULL AND NOT m.has_result
			     AND (SELECT max(created_at) FROM match_chat c WHERE c.match_id = m.id) < ?2))`,
			stamp(now.AddDate(0, 0, -ChatRetentionDays)), stamp(now.AddDate(0, -ChatUndatedMonths, 0)))
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}
