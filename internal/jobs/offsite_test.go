package jobs

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeRestic logs its arguments and runs body, a shell script.
func fakeRestic(t *testing.T, body string) (bin string, calls func() []string) {
	t.Helper()
	dir := t.TempDir()
	bin, log := filepath.Join(dir, "restic"), filepath.Join(dir, "log")
	script := "#!/bin/sh\necho \"$*\" >> '" + log + "'\n" + body + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, func() []string {
		b, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
}

const (
	backupCall = "backup --json --quiet --host inkwell --group-by host offsite/inkwell.db"
	forgetCall = "forget --quiet --host inkwell --group-by host --keep-daily 14 --prune --max-unused 0"
)

func TestOffsiteCopiesDatabaseAndUploads(t *testing.T) {
	st, data := newStore(t), t.TempDir()
	put(t, data, "uploads/teams/crows.png", time.Now())
	put(t, data, "cache/cards/abc.avif", time.Now())
	put(t, data, "offsite/inkwell.db", time.Now())
	bin, calls := fakeRestic(t, `case "$1" in
backup) head -c 15 offsite/inkwell.db | grep -q "SQLite format 3" || exit 1
	echo '{"message_type":"summary","total_files_processed":2,"total_bytes_processed":1540000,"snapshot_id":"1a2b3c4d5e6f"}';;
esac`)
	detail, err := Offsite(context.Background(), st, bin, data, BackupsKept)
	if err != nil {
		t.Fatal(err)
	}
	if detail != "Kopie 1a2b3c4d, Dateien: 2, 1.5 MB" {
		t.Errorf("detail %q", detail)
	}
	want := []string{"cat config --no-lock", "unlock", backupCall + " uploads", forgetCall}
	if got := calls(); !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(data, "offsite")); !os.IsNotExist(err) {
		t.Errorf("the temporary copy is still there: %v", err)
	}
}

func TestOffsiteCreatesAMissingRepository(t *testing.T) {
	bin, calls := fakeRestic(t, `[ "$1" != cat ] || exit 10`)
	if _, err := Offsite(context.Background(), newStore(t), bin, t.TempDir(), BackupsKept); err != nil {
		t.Fatal(err)
	}
	if got := calls(); len(got) != 5 || got[1] != "init" {
		t.Errorf("ran %q", got)
	}
}

func TestOffsiteReportsErrors(t *testing.T) {
	for _, c := range []struct {
		name, script, want string
		calls              int
	}{
		{"wrong password", `echo "Fatal: wrong password or no key found" >&2; exit 12`, "wrong password", 1},
		{"no space", `[ "$1" != backup ] || { echo "Fatal: no space" >&2; exit 1; }`, "restic backup: exit status 1: Fatal: no space", 3},
		// The snapshot exists, so the old ones expire all the same.
		{"unreadable file", `[ "$1" != backup ] || { cat >&2 <<'END'
{"message_type":"error","error":{"message":"private/a.jpg: permission denied"},"during":"archival","item":"private/a.jpg"}
{"message_type":"exit_error","code":3,"message":"Warning: at least one source file could not be read"}
END
exit 3; }`, "exit status 3: private/a.jpg: permission denied; Warning: at least one source file", 4},
		{"failed expiry", `[ "$1" != forget ] || { echo "Fatal: locked" >&2; exit 11; }`, "restic forget: exit status 11: Fatal: locked", 4},
	} {
		t.Run(c.name, func(t *testing.T) {
			data := t.TempDir()
			bin, calls := fakeRestic(t, c.script)
			_, err := Offsite(context.Background(), newStore(t), bin, data, BackupsKept)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err %v, want %q", err, c.want)
			}
			if got := calls(); len(got) != c.calls {
				t.Errorf("ran %q", got)
			}
			if _, err := os.Stat(filepath.Join(data, "offsite")); !os.IsNotExist(err) {
				t.Errorf("the temporary copy is still there: %v", err)
			}
		})
	}
}

func TestOffsiteRefusesALoginInTheAddress(t *testing.T) {
	t.Setenv("RESTIC_REPOSITORY", "rest:https://liga:geheim@backup.example.org/")
	_, err := OffsiteJob(newStore(t), t.TempDir()).Run(context.Background(), time.Now())
	if err == nil || !strings.Contains(err.Error(), "RESTIC_REST_PASSWORD") || strings.Contains(err.Error(), "geheim") {
		t.Errorf("err %v", err)
	}
}
