package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// The background jobs' runs (job_runs) and the housekeeping they do in the
// database: backups and the cleanup of expired sessions and links. None of it
// is public data, so it is written with writeAuth.

const (
	// JobRunDays is how long a run is kept; JobRunsKept caps the runs kept per
	// job, so the frequent ones don't fill the table within those days.
	JobRunDays  = 90
	JobRunsKept = 500
	// An unsubmitted judge test link is deleted this long after it expired, a
	// submitted one this long after it was answered: admins look at the answers.
	JudgeTestExpiredDays = 30
	JudgeTestKeepDays    = 365
)

const (
	JobRunning = "running"
	JobOK      = "ok"
	JobError   = "error"
)

type JobRun struct {
	ID          int64
	Job         string
	StartedAt   string
	FinishedAt  *string
	Status      string
	Error       *string
	Detail      *string
	TriggeredBy *string
}

const jobRunColumns = `r.id, r.job, r.started_at, r.finished_at, r.status, r.error, r.detail,
	(SELECT coalesce(nullif(a.name, ''), a.email) FROM accounts a WHERE a.id = r.triggered_by)`

func scanJobRun(row interface{ Scan(...any) error }) (JobRun, error) {
	var r JobRun
	err := row.Scan(&r.ID, &r.Job, &r.StartedAt, &r.FinishedAt, &r.Status, &r.Error, &r.Detail, &r.TriggeredBy)
	return r, err
}

func (s *Store) StartJobRun(ctx context.Context, job string, by *int64, now time.Time) (int64, error) {
	var id int64
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, "INSERT INTO job_runs (job, started_at, status, triggered_by) VALUES (?, ?, ?, ?) RETURNING id",
			job, stamp(now), JobRunning, by).Scan(&id)
	})
	return id, err
}

func (s *Store) FinishJobRun(ctx context.Context, id int64, detail string, runErr error, now time.Time) error {
	status, msg := JobOK, (*string)(nil)
	if runErr != nil {
		status = JobError
		m := runErr.Error()
		if len(m) > 2000 {
			m = m[:2000]
		}
		msg = &m
	}
	var d *string
	if detail != "" {
		d = &detail
	}
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE job_runs SET finished_at = ?, status = ?, error = ?, detail = ? WHERE id = ?",
			stamp(now), status, msg, d, id)
		return err
	})
}

// InterruptJobRuns marks the runs a restart cut short as failed.
func (s *Store) InterruptJobRuns(ctx context.Context, now time.Time) (int64, error) {
	var n int64
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE job_runs SET status = ?, finished_at = ?, error = ? WHERE status = ?",
			JobError, stamp(now), "Durch einen Neustart abgebrochen.", JobRunning)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}

// LastJobRuns is each job's latest run.
func (s *Store) LastJobRuns(ctx context.Context) (map[string]JobRun, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+jobRunColumns+` FROM job_runs r
		WHERE r.id = (SELECT max(id) FROM job_runs WHERE job = r.job)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]JobRun{}
	for rows.Next() {
		r, err := scanJobRun(rows)
		if err != nil {
			return nil, err
		}
		out[r.Job] = r
	}
	return out, rows.Err()
}

// LastJobSuccess is when the job last started a run that succeeded, nil if
// none did (within the runs kept).
func (s *Store) LastJobSuccess(ctx context.Context, job string) (*string, error) {
	var at *string
	err := s.db.QueryRowContext(ctx, "SELECT max(started_at) FROM job_runs WHERE job = ? AND status = 'ok'", job).Scan(&at)
	return at, err
}

// JobRuns is the job's latest runs, newest first.
func (s *Store) JobRuns(ctx context.Context, job string, limit int) ([]JobRun, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+jobRunColumns+` FROM job_runs r WHERE r.job = ? ORDER BY r.id DESC LIMIT ?`, job, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []JobRun{}
	for rows.Next() {
		r, err := scanJobRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PruneJobRuns deletes finished runs older than JobRunDays and those beyond
// the newest JobRunsKept of each job.
func (s *Store) PruneJobRuns(ctx context.Context, now time.Time) (int64, error) {
	var n int64
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM job_runs WHERE status <> ?1 AND (started_at < ?2 OR id IN (
			SELECT id FROM (SELECT id, row_number() OVER (PARTITION BY job ORDER BY id DESC) AS n FROM job_runs) WHERE n > ?3))`,
			JobRunning, stamp(now.AddDate(0, 0, -JobRunDays)), JobRunsKept)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}

// Backup writes a consistent copy of the database to path, which must not exist.
func (s *Store) Backup(ctx context.Context, path string) error {
	if path == "" {
		return errors.New("backup: no path")
	}
	_, err := s.db.ExecContext(ctx, "VACUUM INTO ?", path)
	return err
}

// Cleaned counts what CleanupExpired deleted.
type Cleaned struct {
	Sessions, Tokens, CasterLinks, JudgeTests int64
}

func (c Cleaned) Total() int64 {
	return c.Sessions + c.Tokens + c.CasterLinks + c.JudgeTests
}

// CleanupExpired deletes what can't be used any more: expired sessions, used
// or expired invite and reset links, caster links past their end, and judge
// tests past their retention.
func (s *Store) CleanupExpired(ctx context.Context, now time.Time) (Cleaned, error) {
	var c Cleaned
	at := stamp(now)
	steps := []struct {
		n     *int64
		query string
		args  []any
	}{
		{&c.Sessions, "DELETE FROM sessions WHERE expires_at <= ?", []any{at}},
		{&c.Tokens, "DELETE FROM tokens WHERE used_at IS NOT NULL OR expires_at <= ?", []any{at}},
		{&c.CasterLinks, `DELETE FROM caster_links WHERE id IN (SELECT l.id FROM caster_links l JOIN matches m ON m.id = l.match_id
			WHERE ` + casterExpiry + ` <= ?)`, []any{at}},
		{&c.JudgeTests, "DELETE FROM judge_tests WHERE submitted_at IS NULL AND expires_at <= ? OR submitted_at <= ?",
			[]any{stamp(now.AddDate(0, 0, -JudgeTestExpiredDays)), stamp(now.AddDate(0, 0, -JudgeTestKeepDays))}},
	}
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		for _, st := range steps {
			res, err := tx.ExecContext(ctx, st.query, st.args...)
			if err != nil {
				return err
			}
			if *st.n, err = res.RowsAffected(); err != nil {
				return err
			}
		}
		return nil
	})
	return c, err
}
