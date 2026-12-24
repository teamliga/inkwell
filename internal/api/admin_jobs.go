package api

import (
	"errors"
	"net/http"
	"slices"

	"inkwell/internal/jobs"
)

// The background jobs (/admin/jobs): each job's latest runs, and running one
// by hand.

func (a *API) routeAdminJobs(admin func(handlerFunc) http.Handler) {
	a.mux.Handle("GET /api/admin/jobs", admin(a.adminJobs))
	a.mux.Handle("POST /api/admin/jobs/{name}/run", admin(a.mutation(a.adminRunJob)))
}

// NotifyJob is the job that sends notifications; the API kicks it after the
// writes that cause some, so they go out soon after the commit.
const NotifyJob = "notify"

// WithJobs shows the scheduler's jobs to admins and lets the API kick them.
func (a *API) WithJobs(s *jobs.Scheduler) *API {
	a.jobs = s
	return a
}

// offsiteOn reports whether the nightly copy off the host is set up.
func (a *API) offsiteOn() bool {
	return a.jobs != nil && slices.ContainsFunc(a.jobs.Jobs(), func(j jobs.Job) bool { return j.Name == jobs.OffsiteJobName })
}

func (a *API) kickNotify() { a.jobs.Kick(NotifyJob) }

// ScheduleBound follows up on matches whose date became binding by default:
// their open draft rooms get it, and the teams are told.
func (a *API) ScheduleBound(matchIDs []int64) {
	for _, id := range matchIDs {
		a.hub.Notify(id)
	}
	if len(matchIDs) > 0 {
		a.kickNotify()
	}
}

const jobRunsShown = 10

type jobRunJSON struct {
	StartedAt   string  `json:"startedAt"`
	FinishedAt  *string `json:"finishedAt"`
	Status      string  `json:"status"`
	Error       *string `json:"error"`
	Detail      *string `json:"detail"`
	TriggeredBy *string `json:"triggeredBy"`
}

type jobJSON struct {
	Name string `json:"name"`
	// Seconds between runs; null for a nightly job.
	Every   *int64       `json:"every"`
	Nightly bool         `json:"nightly"`
	Running bool         `json:"running"`
	Runs    []jobRunJSON `json:"runs"`
}

func (a *API) adminJobs(w http.ResponseWriter, r *http.Request) error {
	out := struct {
		Jobs []jobJSON `json:"jobs"`
	}{[]jobJSON{}}
	if a.jobs != nil {
		for _, j := range a.jobs.Jobs() {
			runs, err := a.store.JobRuns(r.Context(), j.Name, jobRunsShown)
			if err != nil {
				return err
			}
			jj := jobJSON{Name: j.Name, Nightly: j.Nightly, Running: a.jobs.Running(j.Name), Runs: make([]jobRunJSON, len(runs))}
			if !j.Nightly {
				every := int64(j.Every.Seconds())
				jj.Every = &every
			}
			for i, run := range runs {
				jj.Runs[i] = jobRunJSON{run.StartedAt, run.FinishedAt, run.Status, run.Error, run.Detail, run.TriggeredBy}
			}
			out.Jobs = append(out.Jobs, jj)
		}
	}
	writeJSON(w, out)
	return nil
}

func (a *API) adminRunJob(w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	if a.jobs == nil {
		return NotFound("Diesen Job gibt es nicht.")
	}
	by := accountFrom(r).ID
	switch err := a.jobs.RunNow(name, by); {
	case errors.Is(err, jobs.ErrUnknownJob):
		return NotFound("Diesen Job gibt es nicht.")
	case errors.Is(err, jobs.ErrJobRunning):
		return Conflict("Der Job läuft gerade schon.")
	case err != nil:
		return err
	}
	if err := a.store.Audit(r.Context(), &by, "job.run", name, nil); err != nil {
		return err
	}
	return a.adminJobs(w, r)
}
