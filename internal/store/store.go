package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

type Store struct {
	db               *sql.DB
	path             string
	migrationBackups string
}

type Option func(*Store)

// BackupBeforeMigrating makes Open copy a database with migrations pending
// into dir first. Updates arrive unattended, migrations only go forward, and
// the nightly backup may be a day old.
func BackupBeforeMigrating(dir string) Option {
	return func(s *Store) { s.migrationBackups = dir }
}

func dsn(path string) string {
	return "file:" + filepath.ToSlash(path) +
		"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_txlock=immediate"
}

func Open(path string, opts ...Option) (*Store, error) {
	return openFrom(path, migrations, opts...)
}

// openFrom takes the migration files as an argument so that tests can add
// their own after the schema.
func openFrom(path string, files fs.FS, opts ...Option) (*Store, error) {
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, path: path}
	for _, opt := range opts {
		opt(s)
	}
	if err := s.migrate(files); err != nil {
		db.Close()
		return nil, err
	}
	// Not in the DSN: the mode is stored in the file, and a database that is
	// refused must stay as it was.
	if _, err := db.Exec("PRAGMA journal_mode = WAL"); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Healthy reads the database file through a connection of its own: pooled ones
// keep working on a file that was deleted under the server, while every new one
// gets an empty database. mode=rw, so that the check never creates the file.
func (s *Store) Healthy(ctx context.Context) error {
	db, err := sql.Open("sqlite", dsn(s.path)+"&mode=rw")
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = (&Store{db: db}).DataVersion(ctx)
	return err
}

// Write runs fn in a transaction and bumps meta.data_version with it, so every
// committed change invalidates the ETags of public responses. Transactions start
// IMMEDIATE (see the DSN): a deferred one that reads before writing fails with
// SQLITE_BUSY instead of waiting when another writer commits in between.
func (s *Store) Write(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "UPDATE meta SET value = value + 1 WHERE key = 'data_version'")
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return fmt.Errorf("bump data_version: %d rows, %v", n, err)
	}
	return tx.Commit()
}

var ErrNotEmpty = errors.New("database already has league data that the demo seed didn't load")

// demoMarker is the meta key holding the number of the last demo file loaded.
// Only SeedDemo writes it, and only into a database it filled from empty, so a
// database with real data (production, or a copy of it on staging) never has it.
const demoMarker = "demo_seed"

// SeedDemo loads the numbered demo files (NNN_*.sql) from dir, like migrations
// for fixture data:
//   - into a database without seasons, teams or accounts, all of them, and it marks the
//     database as a demo database;
//   - into a demo database, the files after the last one it loaded, so data
//     added in later files reaches a demo database that is already in use;
//   - into any other database, nothing: ErrNotEmpty.
//
// Nothing is ever deleted or reloaded, so a loaded file must not be edited
// afterwards; changes go in a new file. Everything runs in one transaction.
// It returns the files it loaded.
func (s *Store) SeedDemo(ctx context.Context, dir fs.FS) ([]string, error) {
	names, err := fs.Glob(dir, "[0-9][0-9][0-9]_*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	if len(names) == 0 {
		return nil, fmt.Errorf("no demo files (NNN_*.sql)")
	}
	numbers := make([]int, len(names))
	for i, name := range names {
		if numbers[i], err = strconv.Atoi(name[:3]); err != nil {
			return nil, err
		}
		if i > 0 && numbers[i] == numbers[i-1] {
			return nil, fmt.Errorf("demo files %s and %s share a number", names[i-1], name)
		}
	}

	var todo []string
	err = s.Write(ctx, func(tx *sql.Tx) error {
		// ReplaceDemo's league is complete; the next reset picks up new files.
		var built bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM meta WHERE key = ?)", demoScenario).Scan(&built); err != nil {
			return err
		} else if built {
			return errNothingToSeed
		}
		loaded := -1
		err := tx.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = ?", demoMarker).Scan(&loaded)
		if err == sql.ErrNoRows {
			var hasData bool
			err = tx.QueryRowContext(ctx,
				"SELECT EXISTS (SELECT 1 FROM seasons) OR EXISTS (SELECT 1 FROM teams) OR EXISTS (SELECT 1 FROM accounts)").Scan(&hasData)
			if err == nil && hasData {
				return ErrNotEmpty
			}
		}
		if err != nil {
			return err
		}
		for i, name := range names {
			if numbers[i] > loaded {
				todo = append(todo, name)
			}
		}
		if len(todo) == 0 {
			return errNothingToSeed // rolls back, so data_version stays
		}
		for _, name := range todo {
			body, err := fs.ReadFile(dir, name)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, string(body)); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO meta (key, value) VALUES (?, ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`, demoMarker, numbers[len(numbers)-1])
		return err
	})
	if errors.Is(err, errNothingToSeed) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return todo, nil
}

var errNothingToSeed = errors.New("no new demo files")

func (s *Store) DataVersion(ctx context.Context) (int64, error) {
	var v int64
	err := s.db.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = 'data_version'").Scan(&v)
	return v, err
}

// migrate applies migrations/NNN_*.sql in order; PRAGMA user_version records how many ran.
// Foreign keys are off while a migration runs, so table rebuilds (DROP + RENAME) don't
// cascade-delete rows; foreign_key_check then verifies the result before commit.
func (s *Store) migrate(files fs.FS) error {
	names, err := fs.Glob(files, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)

	ctx := context.Background()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	var applied int
	if err := conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&applied); err != nil {
		return err
	}
	if applied > 0 {
		if err := checkBaseline(ctx, conn); err != nil {
			return err
		}
	} else if applied == 0 {
		var objects int
		if err := conn.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master").Scan(&objects); err != nil {
			return err
		}
		if objects > 0 {
			return ErrNotInkwell
		}
	}
	if applied < 0 || applied > len(names) {
		return fmt.Errorf("database has %d migrations applied, this build only knows %d", applied, len(names))
	}
	if applied == len(names) {
		return nil
	}
	if applied > 0 && s.migrationBackups != "" {
		if err := backupBeforeMigration(ctx, conn, s.migrationBackups, applied); err != nil {
			return fmt.Errorf("backup before migrating: %w", err)
		}
	}

	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return err
	}
	defer conn.ExecContext(ctx, "PRAGMA foreign_keys = ON")
	for i := applied; i < len(names); i++ {
		if err := applyMigration(ctx, conn, files, names[i], i+1); err != nil {
			return fmt.Errorf("%s: %w", names[i], err)
		}
	}
	return nil
}

// The half-written copy of a server killed in the middle counts too: it holds
// the same data.
var migrationBackupName = regexp.MustCompile(`^(\.partial-)?before-migration-\d{3}\.db$`)

// backupBeforeMigration names the copy after the first migration the database
// is about to get. A copy of that name is replaced: after a rollback it holds a
// state older than the one to keep.
func backupBeforeMigration(ctx context.Context, conn *sql.Conn, dir string, applied int) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	name := fmt.Sprintf("before-migration-%03d.db", applied+1)
	tmp := filepath.Join(dir, ".partial-"+name)
	os.Remove(tmp)
	if _, err := conn.ExecContext(ctx, "VACUUM INTO ?", tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// RemoveMigrationBackups touches nothing but the copies BackupBeforeMigrating
// wrote. Erased data is in them, so they must not outlive the nightly backups.
func RemoveMigrationBackups(dir string, before time.Time) (int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, e := range entries {
		if !e.Type().IsRegular() || !migrationBackupName.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return removed, err
		}
		if !info.ModTime().Before(before) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}

// schemaBaseline is what 001_schema.sql writes to meta.schema_baseline. It
// goes up with every squash: 1 on 2026-11-05, 2 on 2027-01-01.
const schemaBaseline = 2

// ErrPreSquash is a database migrated by the files before the last squash:
// its migration count means something else now, so its schema can't be trusted.
var ErrPreSquash = errors.New("database was created before the migrations were squashed on 2027-01-01 (meta.schema_baseline); " +
	"it held no real data then, so delete it (inkwell.db, -wal, -shm) and start again")

// ErrNotInkwell is a file with tables in it that no migration made: the
// schema would be written beside them, and a demo reset would replace the lot.
var ErrNotInkwell = errors.New("database has content but no migrations applied: it is not an Inkwell database, so nothing is written to it")

// checkBaseline makes sure a migrated database started from 001_schema.sql.
func checkBaseline(ctx context.Context, conn *sql.Conn) error {
	var baseline int
	err := conn.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = 'schema_baseline'").Scan(&baseline)
	if err == nil {
		if baseline > schemaBaseline {
			return fmt.Errorf("database has schema baseline %d, this build only knows %d", baseline, schemaBaseline)
		}
		if baseline < schemaBaseline {
			return ErrPreSquash
		}
		return nil
	}
	var meta bool
	if err2 := conn.QueryRowContext(ctx,
		"SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'meta')").Scan(&meta); err2 != nil {
		return err2
	}
	if err == sql.ErrNoRows || !meta {
		return ErrPreSquash
	}
	return err
}

func applyMigration(ctx context.Context, conn *sql.Conn, files fs.FS, name string, version int) error {
	body, err := fs.ReadFile(files, name)
	if err != nil {
		return err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, string(body)); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	violation := rows.Next()
	rows.Close()
	if violation {
		return fmt.Errorf("leaves foreign key violations")
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", version)); err != nil {
		return err
	}
	return tx.Commit()
}
