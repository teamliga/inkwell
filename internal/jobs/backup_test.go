package jobs

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"inkwell/internal/store"
)

func TestBackupKeepsTheNewest(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO teams (id, slug, name) VALUES (1, 'crows', 'Soot Crows')")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "backups")
	others := []string{"notes.txt", "inkwell-manual.db", "inkwell-20200101T000000Z.db.gz"}
	if err := os.MkdirAll(filepath.Join(dir, "inkwell-20200101T000000Z.db"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range others {
		put(t, dir, name, time.Now())
	}
	start := time.Date(2026, 11, 1, 3, 0, 0, 0, time.UTC)
	put(t, dir, "before-migration-047.db", start.AddDate(0, 0, -1))
	put(t, dir, "before-migration-048.db", start.AddDate(0, 0, 1))
	others = append(others, "before-migration-048.db")
	var names []string
	for i := range 4 {
		name, _, err := Backup(ctx, st, dir, start.AddDate(0, 0, i), 3)
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	if names[0] != "inkwell-20261101T030000Z.db" {
		t.Fatalf("named %s", names[0])
	}
	if _, _, err := Backup(ctx, st, dir, start.AddDate(0, 0, 3), 3); err == nil {
		t.Fatal("overwrote a backup of the same second")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, e := range entries {
		left = append(left, e.Name())
	}
	want := append([]string{"inkwell-20200101T000000Z.db"}, others...)
	want = append(want, names[1:]...)
	slices.Sort(want)
	if !slices.Equal(left, want) {
		t.Fatalf("left %v, want %v", left, want)
	}

	backup, err := store.Open(filepath.Join(dir, names[3]))
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	if name, err := backup.TeamName(ctx, "crows"); err != nil || name != "Soot Crows" {
		t.Fatalf("the backup lacks the team: %v", err)
	}
}
