package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"inkwell/internal/store"
)

const OffsiteJobName = "offsite"

// Every snapshot carries this host: the container's own name changes with each
// deploy, and restic would then neither find the previous one nor expire it.
const offsiteHost = "inkwell"

// restic's exit statuses for a snapshot that lacks files it couldn't read, and
// for a repository that doesn't exist yet.
const (
	resticIncomplete   = 3
	resticNoRepository = 10
)

// OffsiteJob copies the database and the uploads into an encrypted restic
// repository every night, keeping BackupsKept days. restic takes the
// repository, its password and the storage's keys from the environment.
func OffsiteJob(st *store.Store, dataDir string) Job {
	return Job{Name: OffsiteJobName, Nightly: true, Run: func(ctx context.Context, _ time.Time) (string, error) {
		if repo := os.Getenv("RESTIC_REPOSITORY"); strings.HasPrefix(repo, "rest:") && strings.Contains(repo, "@") {
			return "", errors.New("RESTIC_REPOSITORY darf keine Zugangsdaten enthalten, sie stünden sonst in Fehlermeldungen: RESTIC_REST_USERNAME und RESTIC_REST_PASSWORD verwenden")
		}
		return Offsite(ctx, st, "restic", dataDir, BackupsKept)
	}}
}

// Offsite runs one such copy with the given restic binary and returns what it
// stored, in German. A snapshot holds offsite/inkwell.db and the media folders.
func Offsite(ctx context.Context, st *store.Store, restic, dataDir string, keep int) (string, error) {
	const dbFile = "offsite/inkwell.db"
	tmp := filepath.Join(dataDir, "offsite")
	if err := os.RemoveAll(tmp); err != nil {
		return "", err
	}
	if err := os.MkdirAll(tmp, 0o750); err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)

	run := func(args ...string) ([]byte, error) { return runRestic(ctx, restic, dataDir, args...) }

	_, err := run("cat", "config", "--no-lock")
	if exitedWith(err, resticNoRepository) {
		_, err = run("init")
	}
	if err != nil {
		return "", err
	}
	// A run cut short by a deploy leaves its lock behind; this removes it once
	// it is 30 minutes old.
	if _, err := run("unlock"); err != nil {
		return "", err
	}

	// The database goes first: files are written before the row that names them,
	// so every file this copy refers to is there when the folders are read.
	if err := st.Backup(ctx, filepath.Join(dataDir, filepath.FromSlash(dbFile))); err != nil {
		return "", err
	}
	args := []string{"backup", "--json", "--quiet", "--host", offsiteHost, "--group-by", "host", dbFile}
	for _, dir := range mediaDirs {
		if _, err := os.Stat(filepath.Join(dataDir, dir)); err == nil {
			args = append(args, dir)
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	// An incomplete snapshot is an error too, but old ones still have to expire.
	out, backupErr := run(args...)
	if backupErr != nil && !exitedWith(backupErr, resticIncomplete) {
		return "", backupErr
	}
	detail := offsiteSummary(out)

	// restic would leave up to 5 % of deleted data in place, but what was erased
	// here has to be gone from the copies too once they expire.
	if _, err := run("forget", "--quiet", "--host", offsiteHost, "--group-by", "host",
		"--keep-daily", strconv.Itoa(keep), "--prune", "--max-unused", "0"); err != nil {
		return detail, errors.Join(backupErr, err)
	}
	return detail, backupErr
}

func exitedWith(err error, status int) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == status
}

func runRestic(ctx context.Context, restic, dir string, args ...string) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, restic, args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return stdout.Bytes(), fmt.Errorf("restic %s: %w: %s", args[0], err, resticMessage(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// resticMessage is the end of restic's error output, taken out of the JSON
// that --json wraps it in.
func resticMessage(stderr string) string {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	for i, line := range lines {
		var msg struct {
			Message string
			Error   struct{ Message string }
		}
		if json.Unmarshal([]byte(line), &msg) == nil && msg.Message+msg.Error.Message != "" {
			lines[i] = msg.Error.Message + msg.Message
		}
	}
	const most = 500
	text := strings.Join(lines, "; ")
	if len(text) > most {
		text = "…" + strings.ToValidUTF8(text[len(text)-most:], "")
	}
	return text
}

func offsiteSummary(out []byte) string {
	for line := range bytes.Lines(out) {
		var s struct {
			Type  string `json:"message_type"`
			ID    string `json:"snapshot_id"`
			Files int    `json:"total_files_processed"`
			Bytes int64  `json:"total_bytes_processed"`
		}
		if json.Unmarshal(line, &s) == nil && s.Type == "summary" {
			return fmt.Sprintf("Kopie %.8s, Dateien: %d, %.1f MB", s.ID, s.Files, float64(s.Bytes)/1e6)
		}
	}
	return "Kopie abgelegt"
}
