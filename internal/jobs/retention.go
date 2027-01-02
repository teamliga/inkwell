package jobs

import (
	"context"
	"errors"
	"log"
	"time"

	"inkwell/internal/store"
)

// Prune deletes what is past its retention: each step's period is a constant
// in internal/store. It also deletes the records of notifications that can't
// become due again. A step that fails doesn't keep the others from running.
func Prune(ctx context.Context, st *store.Store, now time.Time) error {
	var errs []error
	for _, step := range []struct {
		run  func(context.Context, time.Time) (int64, error)
		what string
	}{
		{st.PrunePageViews, "rows of page views"},
		{st.PruneContactMessages, "contact messages"},
		{st.PruneMatchChat, "chat messages"},
		{st.PruneJobRuns, ""},
		{st.PruneRecruitApplications, "recruit applications"},
		{st.PruneRegistrations, "qualifier registrations' contact data"},
		{st.PruneSurveyAnswers, "survey answers"},
		{st.PruneWarnings, "warnings"},
		{st.PruneSlots, "availability windows"},
		{st.PruneDuelTexts, "free texts about duels"},
		{st.PruneOfficeNotes, "notes on cost shares and qualifier results"},
		{st.PruneAccounts, "accounts never activated or long disabled"},
		{st.PruneAuditLog, "activity log entries"},
		{st.PruneNotifications, "records of sent notifications"},
	} {
		n, err := step.run(ctx, now)
		errs = append(errs, err)
		if n > 0 && step.what != "" {
			log.Printf("jobs: past their retention, deleted: %d %s", n, step.what)
		}
	}
	return errors.Join(errs...)
}
