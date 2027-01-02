package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"modernc.org/sqlite"
)

// ErrNotDemo refuses to replace a database that holds anything but demo data.
var ErrNotDemo = errors.New("the database isn't a demo database")

// demoScenario is the meta key of the scenario ReplaceDemo built, and
// demoGuide that of its description for the testers (JSON).
const (
	demoScenario = "demo_scenario"
	demoGuide    = "demo_guide"
)

// DemoScenario is what ReplaceDemo built last: "" in a database it never
// touched, the plain demo seed's included.
func (s *Store) DemoScenario(ctx context.Context) (name string, guide string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT coalesce((SELECT value FROM meta WHERE key = ?), ''),
		coalesce((SELECT value FROM meta WHERE key = ?), '')`, demoScenario, demoGuide).Scan(&name, &guide)
	return name, guide, err
}

func (s *Store) SetDemoScenario(ctx context.Context, name, guide string) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		for k, v := range map[string]string{demoScenario: name, demoGuide: guide} {
			if _, err := tx.ExecContext(ctx, "INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", k, v); err != nil {
				return err
			}
		}
		return nil
	})
}

const holdsData = "EXISTS (SELECT 1 FROM seasons) OR EXISTS (SELECT 1 FROM teams) OR EXISTS (SELECT 1 FROM accounts)"

// DemoReplaceable is whether ReplaceDemo would take the database: one the demo
// seed filled, or one with nothing in it.
func (s *Store) DemoReplaceable(ctx context.Context) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM meta WHERE key = ?) OR NOT ("+holdsData+")", demoMarker).Scan(&ok)
	return ok, err
}

// claimDemo marks an empty database as a demo before the build, in the
// transaction that finds it empty: from then on nothing real gets in (the
// import refuses the marker), so the swap can't meet data it must keep.
func (s *Store) claimDemo(ctx context.Context) error {
	demo, err := s.HasDemoSeed(ctx)
	if err != nil || demo {
		return err
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		var data bool
		if err := tx.QueryRowContext(ctx, "SELECT "+holdsData).Scan(&data); err != nil {
			return err
		}
		if data {
			return ErrNotDemo
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO meta (key, value) VALUES (?, 0)", demoMarker)
		return err
	})
}

// ReplaceDemo replaces the whole demo database with a new one: build fills an
// empty database beside this one, which then takes this one's place in a
// single transaction, so readers see either the old league or the new one.
// The card catalogue, the integrations, the job history and the sessions of
// accounts that exist in both are carried over; everything else is gone.
// Any database but a demo or an empty one is ErrNotDemo.
func (s *Store) ReplaceDemo(ctx context.Context, build func(context.Context, *Store) error) error {
	if err := s.claimDemo(ctx); err != nil {
		return err
	}
	var live string
	if err := s.db.QueryRowContext(ctx, "SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&live); err != nil {
		return err
	}
	const building = "demo-build-"
	// What a build cut short by a restart left behind.
	if left, err := filepath.Glob(filepath.Join(filepath.Dir(live), building+"*")); err == nil {
		for _, d := range left {
			os.RemoveAll(d)
		}
	}
	dir, err := os.MkdirTemp(filepath.Dir(live), building)
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "demo.db")
	next, err := Open(path)
	if err != nil {
		return err
	}
	defer next.Close()
	// One connection keeps the ATTACH below and the pragma.
	conn, err := next.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	attach := func(stmts ...string) error {
		if _, err := conn.ExecContext(ctx, "ATTACH ? AS live", live); err != nil {
			return err
		}
		defer conn.ExecContext(context.WithoutCancel(ctx), "DETACH live")
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		for _, q := range stmts {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return fmt.Errorf("%.40s…: %w", q, err)
			}
		}
		return tx.Commit()
	}
	if err := attach(
		"INSERT INTO sets SELECT * FROM live.sets",
		"INSERT INTO cards SELECT * FROM live.cards",
		"INSERT OR REPLACE INTO meta SELECT * FROM live.meta WHERE key = 'cards_synced_at'",
	); err != nil {
		return err
	}
	if err := build(ctx, next); err != nil {
		return err
	}
	if demo, err := next.HasDemoSeed(ctx); err != nil {
		return err
	} else if !demo {
		return fmt.Errorf("%w: the replacement lacks the demo marker", ErrNotDemo)
	}
	const account = "(SELECT n.id FROM accounts n JOIN live.accounts o ON o.email = n.email WHERE o.id = l.%s)"
	if err := attach(
		"INSERT INTO settings SELECT key, value, secret, updated_at, NULL FROM live.settings",
		"DELETE FROM job_runs",
		"INSERT INTO job_runs SELECT id, job, started_at, finished_at, status, error, detail, "+fmt.Sprintf(account, "triggered_by")+" FROM live.job_runs l",
		`INSERT INTO sessions SELECT l.token_hash, n.id, l.created_at, l.last_seen_at, l.expires_at
			FROM live.sessions l JOIN live.accounts o ON o.id = l.account_id JOIN accounts n ON n.email = o.email`,
		// Far enough ahead for the writes until the swap: a version stands for one state.
		"UPDATE meta SET value = max(value, (SELECT value FROM live.meta WHERE key = 'data_version')) + 1000 WHERE key = 'data_version'",
	); err != nil {
		return err
	}
	conn.Close()
	if err := next.Close(); err != nil {
		return err
	}
	return s.restore(ctx, path)
}

// restore overwrites the database with the one at path.
func (s *Store) restore(ctx context.Context, path string) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if demo, err := DemoSeeded(ctx, conn); err != nil {
		return err
	} else if !demo {
		return ErrNotDemo
	}
	return conn.Raw(func(c any) error {
		r, ok := c.(interface {
			NewRestore(string) (*sqlite.Backup, error)
		})
		if !ok {
			return fmt.Errorf("restore: %w", driver.ErrSkip)
		}
		b, err := r.NewRestore(dsn(path))
		if err != nil {
			return err
		}
		// Another writer makes a step fail without copying anything.
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			_, err = b.Step(-1)
			var e *sqlite.Error
			if !errors.As(err, &e) || e.Code()&0xff != 5 && e.Code()&0xff != 6 || time.Now().After(deadline) {
				break
			}
		}
		return errors.Join(err, b.Finish())
	})
}
