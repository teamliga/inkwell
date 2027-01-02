package jobs

import (
	"context"
	"fmt"
	"log"
	"time"

	"inkwell/internal/store"
)

const scheduleEvery = 5 * time.Minute

// SweepJob removes unreferenced upload files every night (SweepFiles).
func SweepJob(st *store.Store, dataDir string) Job {
	return Job{Name: "sweep", Nightly: true, Run: func(ctx context.Context, now time.Time) (string, error) {
		removed, err := SweepFiles(ctx, st, dataDir, FileGrace, now)
		for _, rel := range removed {
			log.Printf("jobs: removed %s, which nothing uses", rel)
		}
		return fmt.Sprintf("Dateien entfernt: %d", len(removed)), err
	}}
}

// PruneJob deletes what is past its retention every night (Prune).
func PruneJob(st *store.Store) Job {
	return Job{Name: "prune", Nightly: true, Run: func(ctx context.Context, now time.Time) (string, error) {
		return "", Prune(ctx, st, now)
	}}
}

// BackupJob copies the database into dir every night, keeping BackupsKept.
func BackupJob(st *store.Store, dir string) Job {
	return Job{Name: "backup", Nightly: true, Run: func(ctx context.Context, now time.Time) (string, error) {
		name, removed, err := Backup(ctx, st, dir, now, BackupsKept)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s geschrieben, alte entfernt: %d", name, removed), nil
	}}
}

// CleanupJob deletes expired sessions and links every night (store.CleanupExpired).
func CleanupJob(st *store.Store) Job {
	return Job{Name: "cleanup", Nightly: true, Run: func(ctx context.Context, now time.Time) (string, error) {
		c, err := st.CleanupExpired(ctx, now)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Gelöscht: %d Sitzungen, %d Links, %d Caster-Links, %d Judge-Tests",
			c.Sessions, c.Tokens, c.CasterLinks, c.JudgeTests), nil
	}}
}

// ScheduleJob makes unanswered date proposals binding at their deadline
// (store.BindDueProposals) every five minutes; bound gets the matches that
// got their date, so their draft rooms and notifications follow. Proposals of
// dach2027 matches lapse instead.
func ScheduleJob(st *store.Store, bound func(matchIDs []int64)) Job {
	return Job{Name: "schedule", Every: scheduleEvery, Run: func(ctx context.Context, now time.Time) (string, error) {
		ids, err := st.BindDueProposalMatches(ctx, now)
		if len(ids) > 0 {
			log.Printf("jobs: %d unanswered date proposals became binding", len(ids))
			if bound != nil {
				bound(ids)
			}
		}
		return fmt.Sprintf("Termine verbindlich geworden: %d", len(ids)), err
	}}
}
