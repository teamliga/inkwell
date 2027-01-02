package main

import (
	"context"
	"fmt"
	"time"

	"inkwell/internal/api"
	"inkwell/internal/cards"
	"inkwell/internal/jobs"
	"inkwell/internal/notify"
	"inkwell/internal/store"
)

const notifyEvery = 2 * time.Minute

// backgroundJobs is the scheduler with the jobs that need no API; routes adds
// the ones that do (see apiJobs).
func backgroundJobs(st *store.Store, cfg config, images *cards.Images) *jobs.Scheduler {
	notifier := &notify.Notifier{Store: st, Mail: cfg.mail, Discord: cfg.discord, PublicURL: cfg.publicURL}
	if cfg.settings != nil {
		notifier.Discord = cfg.settings
	}
	s := jobs.NewScheduler(st,
		jobs.SweepJob(st, cfg.dataDir),
		jobs.PruneJob(st),
		jobs.BackupJob(st, cfg.backupDir),
		jobs.CleanupJob(st),
		jobs.Job{Name: api.NotifyJob, Every: notifyEvery, Run: notifier.Run},
	)
	if cfg.now != nil {
		s.Now = cfg.now
	}
	if cfg.offsite {
		s.Add(jobs.OffsiteJob(st, cfg.dataDir))
	}
	if cfg.cardSync {
		src := cards.NewSource(cfg.lorcast, cfg.userAgent())
		s.Add(jobs.Job{Name: "cards", Every: time.Hour, Run: func(ctx context.Context, _ time.Time) (string, error) {
			res, synced, err := cards.SyncIfStale(ctx, st, src, images)
			if err != nil {
				return "", err
			}
			if !synced {
				return "Karten sind aktuell", nil
			}
			return fmt.Sprintf("%d Karten in %d Sets", res.Cards, res.Sets), nil
		}})
	}
	return s
}

func apiJobs(s *jobs.Scheduler, st *store.Store, a *api.API) {
	a.WithJobs(s)
	s.Add(jobs.ScheduleJob(st, a.ScheduleBound))
	s.Add(a.LimitsJob())
	if j := a.TwitchTitleJob(); j != nil {
		s.Add(*j)
	}
}
