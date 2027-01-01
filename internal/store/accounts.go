package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"inkwell/internal/auth"
)

// Roles an account can have.
var Roles = []string{"admin", "manager", "judge", "streamer"}

const (
	// A session ends after SessionIdle without use, and SessionMax after login at the latest.
	SessionIdle = 14 * 24 * time.Hour
	SessionMax  = 90 * 24 * time.Hour
	// A session's expiry is moved forward at most this often, so browsing doesn't write on every request.
	sessionTouch = 10 * time.Minute

	InviteTTL = 7 * 24 * time.Hour
	ResetTTL  = time.Hour
)

const TokenInvite, TokenReset = "invite", "reset"

var (
	ErrNoAccount      = errors.New("no such account")
	ErrAccountActive  = errors.New("account already has a password; it needs a reset link, not an invite")
	ErrAccountPending = errors.New("account has no password yet; it needs an invite, not a reset link")
	ErrBadToken       = errors.New("link is unknown, used or expired")
	ErrUnknownRole    = errors.New("unknown role")
	ErrBadEmail       = errors.New("not an email address")
)

type Account struct {
	ID           int64
	Email        string
	Name         string
	Roles        []string
	PasswordHash string // empty until the invite is used
	CreatedAt    string
	Disabled     bool
}

func (a *Account) HasRole(role string) bool { return slices.Contains(a.Roles, role) }

// NormalizeEmail is how emails are stored and looked up.
func NormalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

// oneLine trims s and collapses its runs of whitespace, line breaks too, to single spaces.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }

// writeAuth is Write without the data_version bump: accounts, sessions and
// tokens are never part of a public response, so changing them must not
// invalidate public ETags (a login would otherwise do so on every request).
func (s *Store) writeAuth(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

const accountColumns = "id, email, name, coalesce(password_hash, ''), created_at, disabled_at IS NOT NULL"

func scanAccount(ctx context.Context, q querier, where string, args ...any) (*Account, error) {
	a := &Account{}
	err := q.QueryRowContext(ctx, "SELECT "+accountColumns+" FROM accounts WHERE erased_at IS NULL AND "+where, args...).
		Scan(&a.ID, &a.Email, &a.Name, &a.PasswordHash, &a.CreatedAt, &a.Disabled)
	if err == sql.ErrNoRows {
		return nil, ErrNoAccount
	}
	if err != nil {
		return nil, err
	}
	if a.Roles, err = accountRoles(ctx, q, a.ID); err != nil {
		return nil, err
	}
	return a, nil
}

func accountRoles(ctx context.Context, q querier, id int64) ([]string, error) {
	rows, err := q.QueryContext(ctx, "SELECT role FROM account_roles WHERE account_id = ? ORDER BY role", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	roles := []string{}
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			return nil, err
		}
		roles = append(roles, r)
	}
	return roles, rows.Err()
}

// AccountByEmail returns ErrNoAccount if there is none.
func (s *Store) AccountByEmail(ctx context.Context, email string) (*Account, error) {
	return scanAccount(ctx, s.db, "email = ?", NormalizeEmail(email))
}

func (s *Store) AccountByID(ctx context.Context, id int64) (*Account, error) {
	return scanAccount(ctx, s.db, "id = ?", id)
}

func (s *Store) Accounts(ctx context.Context) ([]Account, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id FROM accounts WHERE erased_at IS NULL ORDER BY email")
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []Account{}
	for _, id := range ids {
		a, err := s.AccountByID(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, nil
}

func (s *Store) HasAccounts(ctx context.Context) (bool, error) {
	var has bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM accounts WHERE erased_at IS NULL)").Scan(&has)
	return has, err
}

func checkRoles(roles []string) error {
	for _, r := range roles {
		if !slices.Contains(Roles, r) {
			return fmt.Errorf("%w %q (known: %s)", ErrUnknownRole, r, strings.Join(Roles, ", "))
		}
	}
	return nil
}

// Invite creates the account for email if it doesn't exist, adds roles to it
// and returns a new invite link token, which replaces any earlier invite. An
// account that already has a password gets ErrAccountActive: it needs a reset
// link instead. by is the inviting account, nil for the command line.
func (s *Store) Invite(ctx context.Context, email string, roles []string, by *int64, now time.Time) (string, error) {
	email = NormalizeEmail(email)
	if !strings.Contains(email, "@") {
		return "", fmt.Errorf("%w: %q", ErrBadEmail, email)
	}
	if err := checkRoles(roles); err != nil {
		return "", err
	}
	var token string
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		var err error
		_, token, err = invite(ctx, tx, email, roles, by, now)
		return err
	})
	return token, err
}

// invite is Invite inside tx, for an email already normalized and roles already checked.
func invite(ctx context.Context, tx *sql.Tx, email string, roles []string, by *int64, now time.Time) (int64, string, error) {
	a, err := scanAccount(ctx, tx, "email = ?", email)
	if errors.Is(err, ErrNoAccount) {
		res, err := tx.ExecContext(ctx, "INSERT INTO accounts (email, created_at) VALUES (?, ?)", email, stamp(now))
		if err != nil {
			return 0, "", err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return 0, "", err
		}
		a = &Account{ID: id, Email: email}
	} else if err != nil {
		return 0, "", err
	} else if a.PasswordHash != "" {
		return 0, "", ErrAccountActive
	}
	for _, r := range roles {
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO account_roles (account_id, role) VALUES (?, ?)", a.ID, r); err != nil {
			return 0, "", err
		}
	}
	token, err := issueToken(ctx, tx, TokenInvite, a.ID, by, now, InviteTTL)
	if err != nil {
		return 0, "", err
	}
	return a.ID, token, audit(ctx, tx, by, "account.invite", email, map[string]any{"roles": roles})
}

// ResetLink returns a new password reset token for an active account, replacing
// earlier ones. by is the account that asked for it: nil for the command line,
// the account itself for the "forgot password" form.
func (s *Store) ResetLink(ctx context.Context, accountID int64, by *int64, now time.Time) (string, error) {
	var token string
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		a, err := scanAccount(ctx, tx, "id = ?", accountID)
		if err != nil {
			return err
		}
		if a.PasswordHash == "" {
			return ErrAccountPending
		}
		if token, err = issueToken(ctx, tx, TokenReset, a.ID, by, now, ResetTTL); err != nil {
			return err
		}
		return audit(ctx, tx, by, "account.reset_link", a.Email, nil)
	})
	return token, err
}

func issueToken(ctx context.Context, tx *sql.Tx, kind string, accountID int64, by *int64, now time.Time, ttl time.Duration) (string, error) {
	if _, err := tx.ExecContext(ctx, "DELETE FROM tokens WHERE account_id = ? AND kind = ?", accountID, kind); err != nil {
		return "", err
	}
	token, hash := auth.NewToken()
	_, err := tx.ExecContext(ctx, `INSERT INTO tokens (token_hash, kind, account_id, created_at, expires_at, created_by)
		VALUES (?, ?, ?, ?, ?, ?)`, hash, kind, accountID, stamp(now), stamp(now.Add(ttl)), by)
	return token, err
}

// tokenAccount is the account a valid (known, unused, unexpired) token of kind
// belongs to; anything else is ErrBadToken. A disabled account's links are bad too.
func tokenAccount(ctx context.Context, q querier, kind, token string, now time.Time) (*Account, error) {
	var id int64
	err := q.QueryRowContext(ctx, `SELECT account_id FROM tokens
		WHERE token_hash = ? AND kind = ? AND used_at IS NULL AND expires_at > ?`,
		auth.HashToken(token), kind, stamp(now)).Scan(&id)
	if err == sql.ErrNoRows {
		return nil, ErrBadToken
	}
	if err != nil {
		return nil, err
	}
	a, err := scanAccount(ctx, q, "id = ?", id)
	if err != nil {
		return nil, err
	}
	if a.Disabled {
		return nil, ErrBadToken
	}
	return a, nil
}

// TokenAccount is the account a valid link belongs to, for the page that uses it.
func (s *Store) TokenAccount(ctx context.Context, kind, token string, now time.Time) (*Account, error) {
	return tokenAccount(ctx, s.db, kind, token, now)
}

// UseToken redeems a link: it sets the password (and, if name isn't empty, the
// name), marks the link used, ends every session of the account and starts a
// new one, all in one transaction. A reset link needs an account with a
// password, an invite one without (an invite can't overwrite a password).
// It returns the account and the new session's token.
func (s *Store) UseToken(ctx context.Context, kind, token, name, passwordHash string, now time.Time) (*Account, string, error) {
	var a *Account
	var session string
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		var err error
		if a, err = tokenAccount(ctx, tx, kind, token, now); err != nil {
			return err
		}
		if (kind == TokenInvite) != (a.PasswordHash == "") {
			return ErrBadToken
		}
		if _, err := tx.ExecContext(ctx, "UPDATE tokens SET used_at = ? WHERE token_hash = ?", stamp(now), auth.HashToken(token)); err != nil {
			return err
		}
		if name != "" {
			if _, err := tx.ExecContext(ctx, "UPDATE accounts SET name = ? WHERE id = ?", name, a.ID); err != nil {
				return err
			}
			a.Name = name
		}
		if err := setPassword(ctx, tx, a.ID, passwordHash, now); err != nil {
			return err
		}
		a.PasswordHash = passwordHash
		if session, err = createSession(ctx, tx, a.ID, now); err != nil {
			return err
		}
		action := "account.signup"
		if kind == TokenReset {
			action = "account.password_reset"
		}
		return audit(ctx, tx, &a.ID, action, a.Email, nil)
	})
	if err != nil {
		return nil, "", err
	}
	return a, session, nil
}

// setPassword ends every session of the account; the caller starts a new one if needed.
func setPassword(ctx context.Context, tx *sql.Tx, id int64, hash string, now time.Time) error {
	if _, err := tx.ExecContext(ctx, "UPDATE accounts SET password_hash = ?, password_at = ? WHERE id = ?", hash, stamp(now), id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM tokens WHERE account_id = ? AND kind = ? AND used_at IS NULL", id, TokenReset); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE account_id = ?", id)
	return err
}

// ChangePassword sets a new password, ends every session of the account and
// returns a new session for the one that changed it.
func (s *Store) ChangePassword(ctx context.Context, id int64, hash string, now time.Time) (string, error) {
	var session string
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		if err := setPassword(ctx, tx, id, hash, now); err != nil {
			return err
		}
		var err error
		if session, err = createSession(ctx, tx, id, now); err != nil {
			return err
		}
		return audit(ctx, tx, &id, "account.password_change", "", nil)
	})
	return session, err
}

// Login starts a session for an account whose password was checked.
func (s *Store) Login(ctx context.Context, id int64, now time.Time) (string, error) {
	var session string
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		var err error
		if session, err = createSession(ctx, tx, id, now); err != nil {
			return err
		}
		return audit(ctx, tx, &id, "account.login", "", nil)
	})
	return session, err
}

func createSession(ctx context.Context, tx *sql.Tx, id int64, now time.Time) (string, error) {
	// Expired sessions are dropped here rather than by a background job.
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at <= ?", stamp(now)); err != nil {
		return "", err
	}
	token, hash := auth.NewToken()
	_, err := tx.ExecContext(ctx, `INSERT INTO sessions (token_hash, account_id, created_at, last_seen_at, expires_at)
		VALUES (?, ?, ?, ?, ?)`, hash, id, stamp(now), stamp(now), stamp(now.Add(SessionIdle)))
	return token, err
}

// Session is the account a session token belongs to, or ErrNoAccount if the
// session is unknown, expired, or its account disabled. Using a session moves
// its expiry forward.
func (s *Store) Session(ctx context.Context, token string, now time.Time) (*Account, error) {
	hash := auth.HashToken(token)
	var id int64
	var created, lastSeen string
	err := s.db.QueryRowContext(ctx, `SELECT account_id, created_at, last_seen_at FROM sessions
		WHERE token_hash = ? AND expires_at > ?`, hash, stamp(now)).Scan(&id, &created, &lastSeen)
	if err == sql.ErrNoRows {
		return nil, ErrNoAccount
	}
	if err != nil {
		return nil, err
	}
	a, err := s.AccountByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if a.Disabled {
		return nil, ErrNoAccount
	}
	if seen, err := time.Parse(time.RFC3339, lastSeen); err == nil && now.Sub(seen) >= sessionTouch {
		start, err := time.Parse(time.RFC3339, created)
		if err != nil {
			return nil, err
		}
		expires := min(now.Add(SessionIdle).Unix(), start.Add(SessionMax).Unix())
		err = s.writeAuth(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, "UPDATE sessions SET last_seen_at = ?, expires_at = ? WHERE token_hash = ?",
				stamp(now), stamp(time.Unix(expires, 0)), hash)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return a, nil
}

func (s *Store) Logout(ctx context.Context, token string) error {
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = ?", auth.HashToken(token))
		return err
	})
}

// SetRoles replaces the account's roles.
func (s *Store) SetRoles(ctx context.Context, id int64, roles []string, by *int64) error {
	if err := checkRoles(roles); err != nil {
		return err
	}
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		a, err := scanAccount(ctx, tx, "id = ?", id)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM account_roles WHERE account_id = ?", id); err != nil {
			return err
		}
		for _, r := range roles {
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO account_roles (account_id, role) VALUES (?, ?)", id, r); err != nil {
				return err
			}
		}
		return audit(ctx, tx, by, "account.roles", a.Email, map[string]any{"from": a.Roles, "to": roles})
	})
}

// SetDisabled disables an account (ending its sessions and links) or enables it again.
func (s *Store) SetDisabled(ctx context.Context, id int64, disabled bool, by *int64, now time.Time) error {
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		a, err := scanAccount(ctx, tx, "id = ?", id)
		if err != nil {
			return err
		}
		if !disabled {
			if _, err := tx.ExecContext(ctx, "UPDATE accounts SET disabled_at = NULL WHERE id = ?", id); err != nil {
				return err
			}
			return audit(ctx, tx, by, "account.enable", a.Email, nil)
		}
		if _, err := tx.ExecContext(ctx, "UPDATE accounts SET disabled_at = coalesce(disabled_at, ?) WHERE id = ?", stamp(now), id); err != nil {
			return err
		}
		for _, q := range []string{"DELETE FROM sessions WHERE account_id = ?", "DELETE FROM tokens WHERE account_id = ?"} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return err
			}
		}
		return audit(ctx, tx, by, "account.disable", a.Email, nil)
	})
}

// Audit records an event outside the account changes above, which record their own.
func (s *Store) Audit(ctx context.Context, by *int64, action, target string, detail map[string]any) error {
	return s.writeAuth(ctx, func(tx *sql.Tx) error { return audit(ctx, tx, by, action, target, detail) })
}

func audit(ctx context.Context, tx *sql.Tx, by *int64, action, target string, detail map[string]any) error {
	return auditPlayerEntry(ctx, tx, by, nil, action, target, detail)
}

// auditPlayerEntry is audit for an entry about a player.
func auditPlayerEntry(ctx context.Context, tx *sql.Tx, by, player *int64, action, target string, detail map[string]any) error {
	var d, t any
	if detail != nil {
		b, err := json.Marshal(detail)
		if err != nil {
			return err
		}
		d = string(b)
	}
	if target != "" {
		t = target
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO audit_log (account_id, player_id, action, target, detail) VALUES (?, ?, ?, ?, ?)", by, player, action, t, d)
	return err
}

type AuditEntry struct {
	ID        int64
	At        string
	AccountID *int64
	Action    string
	Target    *string
	Detail    *string
}

// AuditLog is the newest entries first, at most limit of them; before > 0
// starts below that entry's id, for paging. Entries with an action in skip
// are left out.
func (s *Store) AuditLog(ctx context.Context, limit int, before int64, skip ...string) ([]AuditEntry, error) {
	if before <= 0 {
		before = math.MaxInt64
	}
	skipJSON, err := json.Marshal(append([]string{}, skip...))
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, at, account_id, action, target, detail FROM audit_log
		WHERE id < ? AND action NOT IN (SELECT value FROM json_each(?))
		ORDER BY id DESC LIMIT ?`, before, string(skipJSON), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.ID, &e.At, &e.AccountID, &e.Action, &e.Target, &e.Detail); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
