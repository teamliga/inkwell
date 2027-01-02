package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Settings are the integrations an admin sets up in /admin/integrationen
// (internal/settings reads them). Secrets arrive sealed; nothing here sees
// them in plaintext.

var SettingKeys = []string{"mail", "discord"}

type Setting struct {
	Value     json.RawMessage
	Secret    []byte
	UpdatedAt string
	UpdatedBy *int64
}

// Setting is nil when the key was never saved (or was reset).
func (s *Store) Setting(ctx context.Context, key string) (*Setting, error) {
	var st Setting
	var value string
	err := s.db.QueryRowContext(ctx, "SELECT value, secret, updated_at, updated_by FROM settings WHERE key = ?", key).
		Scan(&value, &st.Secret, &st.UpdatedAt, &st.UpdatedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	st.Value = json.RawMessage(value)
	return &st, err
}

// SaveSetting stores a key's value and sealed secret, audited as
// settings.save with the value (never the secrets) and which secrets
// changed. Settings aren't public data, so data_version stays.
func (s *Store) SaveSetting(ctx context.Context, key string, value any, secret []byte, changedSecrets []string, by *int64, now time.Time) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value, secret, updated_at, updated_by) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value, secret = excluded.secret,
				updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
			key, string(raw), secret, stamp(now), by)
		if err != nil {
			return err
		}
		detail := map[string]any{"value": json.RawMessage(raw)}
		if len(changedSecrets) > 0 {
			detail["secrets"] = changedSecrets
		}
		return audit(ctx, tx, by, "settings.save", key, detail)
	})
}

// ResetSetting drops a key, so the env file's values apply again.
func (s *Store) ResetSetting(ctx context.Context, key string, by *int64) error {
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", key)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		return audit(ctx, tx, by, "settings.reset", key, nil)
	})
}
