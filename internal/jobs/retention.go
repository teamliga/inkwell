package jobs

import (
	"context"
	"errors"
	"log"
	"time"

	"inkwell/internal/store"
)

// Prune deletes page view counts, contact messages, match chats, job runs,
// recruit applications and activity log entries past their retention
// (store.PageViewDays, store.ContactHandledDays, store.ContactKeepYears,
// store.ChatRetentionDays, store.JobRunDays, store.RecruitHandledDays,
// store.RecruitOpenDays, store.RegistrationKeepDays, store.AuditLoginDays,
// store.AuditKeepYears), and the records of notifications that can't become
// due again.
func Prune(ctx context.Context, st *store.Store, now time.Time) error {
	views, errViews := st.PrunePageViews(ctx, now)
	messages, errMessages := st.PruneContactMessages(ctx, now)
	if views > 0 || messages > 0 {
		log.Printf("jobs: deleted %d rows of page views and %d contact messages past their retention", views, messages)
	}
	chat, errChat := st.PruneMatchChat(ctx, now)
	if chat > 0 {
		log.Printf("jobs: deleted %d chat messages of matches past their retention", chat)
	}
	_, errRuns := st.PruneJobRuns(ctx, now)
	applications, errApplications := st.PruneRecruitApplications(ctx, now)
	if applications > 0 {
		log.Printf("jobs: deleted %d recruit applications past their retention", applications)
	}
	registrations, errRegistrations := st.PruneRegistrations(ctx, now)
	if registrations > 0 {
		log.Printf("jobs: cleared the contact data of %d qualifier registrations past their retention", registrations)
	}
	entriesLogged, errAudit := st.PruneAuditLog(ctx, now)
	if entriesLogged > 0 {
		log.Printf("jobs: deleted %d activity log entries past their retention", entriesLogged)
	}
	notifications, errNotifications := st.PruneNotifications(ctx, now)
	if notifications > 0 {
		log.Printf("jobs: deleted %d records of sent notifications", notifications)
	}
	return errors.Join(errViews, errMessages, errChat, errRuns, errApplications, errRegistrations, errAudit, errNotifications)
}
