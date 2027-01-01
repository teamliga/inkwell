package jobs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"inkwell/internal/store"
)

const BackupsKept = 14

const backupLayout = "20060102T150405Z"

// backupName matches only the files Backup writes, so pruneBackups deletes
// nothing else in the folder.
var backupName = regexp.MustCompile(`^inkwell-\d{8}T\d{6}Z\.db$`)

// Backup writes a copy of the database to dir as inkwell-<UTC time>.db
// (VACUUM INTO, through a temporary name, so a half-written copy never looks
// like a backup) and deletes all but the newest keep backups. The copies from
// before a migration (store.BackupBeforeMigrating) go once they are keep days
// old: with one backup a night, nothing then holds erased data for longer. It
// returns the new file's name and how many old files it deleted.
func Backup(ctx context.Context, st *store.Store, dir string, now time.Time, keep int) (string, int, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", 0, err
	}
	name := "inkwell-" + now.UTC().Format(backupLayout) + ".db"
	final := filepath.Join(dir, name)
	if _, err := os.Stat(final); err == nil {
		return "", 0, fmt.Errorf("backup %s exists already", name)
	}
	tmp := filepath.Join(dir, ".partial-"+name)
	os.Remove(tmp)
	if err := st.Backup(ctx, tmp); err != nil {
		os.Remove(tmp)
		return "", 0, err
	}
	if err := os.Rename(tmp, final); err != nil {
		os.Remove(tmp)
		return "", 0, err
	}
	removed, err := pruneBackups(dir, keep)
	if err != nil {
		return name, removed, err
	}
	copies, err := store.RemoveMigrationBackups(dir, now.AddDate(0, 0, -keep))
	return name, removed + copies, err
}

func pruneBackups(dir string, keep int) (int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	var backups []string
	for _, e := range entries {
		if e.Type().IsRegular() && backupName.MatchString(e.Name()) {
			backups = append(backups, e.Name())
		}
	}
	// The UTC timestamp sorts by name.
	slices.Sort(backups)
	removed := 0
	for len(backups) > keep {
		if err := os.Remove(filepath.Join(dir, backups[0])); err != nil {
			return removed, err
		}
		backups = backups[1:]
		removed++
	}
	return removed, nil
}
