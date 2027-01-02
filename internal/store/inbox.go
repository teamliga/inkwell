package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ContactTopics are what a contact message can be about.
var ContactTopics = []string{"team", "question", "press", "other"}

// Which messages ContactMessages lists.
const (
	InboxOpen    = "open"
	InboxHandled = "handled"
	InboxAll     = "all"
)

// A handled message is kept this long after handling, any message at most
// ContactKeepYears after it came in.
const (
	ContactHandledDays = 180
	ContactKeepYears   = 2
)

var ErrNoMessage = errors.New("no such contact message")

type ContactMessage struct {
	ID        int64
	CreatedAt string
	Topic     string
	Name      string
	Email     string
	Team      string
	Message   string
	HandledAt *string
	// The name of the account that marked it handled, "" if none or deleted.
	HandledBy string
}

// AddContactMessage stores a message from the contact form; the caller has
// checked it.
func (s *Store) AddContactMessage(ctx context.Context, m ContactMessage, now time.Time) (int64, error) {
	var team any
	if m.Team != "" {
		team = m.Team
	}
	var id int64
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO contact_messages (created_at, topic, name, email, team, message)
			VALUES (?, ?, ?, ?, ?, ?)`, stamp(now), m.Topic, m.Name, NormalizeEmail(m.Email), team, m.Message)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// ContactMessages lists the messages of status (InboxOpen, InboxHandled or
// InboxAll), newest first.
func (s *Store) ContactMessages(ctx context.Context, status string) ([]ContactMessage, error) {
	where := ""
	switch status {
	case InboxOpen:
		where = "WHERE m.handled_at IS NULL"
	case InboxHandled:
		where = "WHERE m.handled_at IS NOT NULL"
	case InboxAll:
	default:
		return nil, fmt.Errorf("unknown inbox status %q", status)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT m.id, m.created_at, m.topic, m.name, m.email, coalesce(m.team, ''), m.message,
			m.handled_at, coalesce(a.name, '')
		FROM contact_messages m LEFT JOIN accounts a ON a.id = m.handled_by `+where+`
		ORDER BY m.created_at DESC, m.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ContactMessage{}
	for rows.Next() {
		var m ContactMessage
		if err := rows.Scan(&m.ID, &m.CreatedAt, &m.Topic, &m.Name, &m.Email, &m.Team, &m.Message, &m.HandledAt, &m.HandledBy); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) OpenContactMessages(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM contact_messages WHERE handled_at IS NULL").Scan(&n)
	return n, err
}

// SetContactHandled marks a message handled by by, or open again. The audit
// entry names the message and its topic, never its text.
func (s *Store) SetContactHandled(ctx context.Context, id int64, handled bool, by *int64, now time.Time) error {
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		topic, err := contactTopic(ctx, tx, id)
		if err != nil {
			return err
		}
		action := "inbox.reopened"
		var at any
		var who *int64
		if handled {
			action, at, who = "inbox.handled", stamp(now), by
		}
		if _, err := tx.ExecContext(ctx, "UPDATE contact_messages SET handled_at = ?, handled_by = ? WHERE id = ?", at, who, id); err != nil {
			return err
		}
		return audit(ctx, tx, by, action, contactTarget(id), map[string]any{"topic": topic})
	})
}

func (s *Store) DeleteContactMessage(ctx context.Context, id int64, by *int64) error {
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		topic, err := contactTopic(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM contact_messages WHERE id = ?", id); err != nil {
			return err
		}
		return audit(ctx, tx, by, "inbox.delete", contactTarget(id), map[string]any{"topic": topic})
	})
}

func contactTopic(ctx context.Context, tx *sql.Tx, id int64) (string, error) {
	var topic string
	err := tx.QueryRowContext(ctx, "SELECT topic FROM contact_messages WHERE id = ?", id).Scan(&topic)
	if err == sql.ErrNoRows {
		return "", ErrNoMessage
	}
	return topic, err
}

func contactTarget(id int64) string { return fmt.Sprintf("Nachricht %d", id) }

// PruneContactMessages deletes the messages handled more than
// ContactHandledDays ago and those older than ContactKeepYears.
func (s *Store) PruneContactMessages(ctx context.Context, now time.Time) (int64, error) {
	var n int64
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM contact_messages WHERE handled_at < ? OR created_at < ?",
			stamp(now.AddDate(0, 0, -ContactHandledDays)), stamp(now.AddDate(-ContactKeepYears, 0, 0)))
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}
