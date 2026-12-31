package store

import (
	"context"
	"database/sql"
)

// CopyTo writes a consistent copy of the database to path, which must not exist.
func (s *Store) CopyTo(ctx context.Context, path string) error {
	_, err := s.db.ExecContext(ctx, "VACUUM INTO ?", path)
	return err
}

// HasDemoSeed is whether the demo seed filled the database (see SeedDemo).
func (s *Store) HasDemoSeed(ctx context.Context) (bool, error) { return DemoSeeded(ctx, s.db) }

type DemoLogin struct {
	Name, Email, Password string
	// The test group it belongs to; "" outside of one.
	Group string
	// The teams it manages or deputises for, by name; "" without one.
	Team string
}

// DemoLogins are the demo seed's accounts that can still log in; none in a
// database the seed didn't fill.
func (s *Store) DemoLogins(ctx context.Context) ([]DemoLogin, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT a.name, a.email, j.value ->> 'password', coalesce(j.value ->> 'group', ''),
			coalesce((SELECT group_concat(t.name, ', ' ORDER BY t.name) FROM teams t WHERE t.id IN (
				SELECT tm.team_id FROM team_managers tm JOIN account_roles r ON r.account_id = tm.account_id AND r.role = 'manager' WHERE tm.account_id = a.id
				UNION SELECT team_id FROM team_deputies WHERE account_id = a.id AND revoked_at IS NULL)), '')
		FROM meta m, json_each(m.value) j JOIN accounts a ON a.email = j.value ->> 'email'
		WHERE m.key = 'demo_logins' AND a.disabled_at IS NULL AND EXISTS (SELECT 1 FROM meta WHERE key = ?)
		ORDER BY j.key`, demoMarker)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DemoLogin
	for rows.Next() {
		var l DemoLogin
		if err := rows.Scan(&l.Name, &l.Email, &l.Password, &l.Group, &l.Team); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

type Querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// DemoSeeded is HasDemoSeed inside a transaction (a *sql.Tx is a Querier).
func DemoSeeded(ctx context.Context, q Querier) (bool, error) {
	var demo bool
	err := q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM meta WHERE key = ?)", demoMarker).Scan(&demo)
	return demo, err
}
