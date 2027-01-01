package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"inkwell/internal/jobs"
	"inkwell/internal/store"
)

// The admin overview (/admin): what needs doing, each entry linking to the
// section where it gets done.

type namedJSON struct {
	ID   int64  `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type shortRosterJSON struct {
	namedJSON
	Players int `json:"players"`
}

type adminOverviewResponse struct {
	// The season the season lists are for: the current one, else the newest.
	// Null while there is no season; the season lists are empty then.
	Season           *store.Season `json:"season"`
	TeamsWithoutLogo []namedJSON   `json:"teamsWithoutLogo"`
	// Teams with fewer than minRoster on the season's roster.
	ShortRosters          []shortRosterJSON    `json:"shortRosters"`
	MinRoster             int                  `json:"minRoster"`
	DACH                  bool                 `json:"dach2027"`
	MatchdaysWithoutDates []int                `json:"matchdaysWithoutDates"`
	ResultsMissing        []openMatchJSON      `json:"resultsMissing"`
	Unpublished           []openMatchJSON      `json:"unpublished"`
	DisputedResults       []disputedResultJSON `json:"disputedResults"`
	OpenMessages          []openMessageJSON    `json:"openMessages"`
	// Teams whose fee for the season is open or invoiced, and when it is due
	// (the first matchday; null without dated matchdays).
	UnpaidFees []unpaidFeeJSON `json:"unpaidFees"`
	FeeDueOn   *string         `json:"feeDueOn"`
	// Qualifier registrations waiting for a decision.
	PendingRegistrations []pendingRegistrationJSON `json:"pendingRegistrations"`
	// What the site needs to run and go public (systemIssues).
	System []systemIssueJSON `json:"system"`
}

type disputedResultJSON struct {
	openMatchJSON
	Team string `json:"team"`
}

type pendingRegistrationJSON struct {
	ID         int64  `json:"id"`
	TeamName   string `json:"teamName"`
	Tournament string `json:"tournament"`
}

// A system issue: kind is imprint or privacy (the page has no text), mail
// (no mail server), backup or offsite (none succeeded in backupMaxAge; at is
// the last one, if any) or job (its latest run failed; job names it).
type systemIssueJSON struct {
	Kind string  `json:"kind"`
	Job  string  `json:"job,omitempty"`
	At   *string `json:"at,omitempty"`
}

// A nightly backup older than this means the last night's one failed or
// didn't run.
const backupMaxAge = 26 * time.Hour

func (a *API) systemIssues(ctx context.Context) ([]systemIssueJSON, error) {
	out := []systemIssueJSON{}
	site, err := a.store.SiteContent(ctx, a.now())
	if err != nil {
		return nil, err
	}
	for kind, slug := range map[string]string{"imprint": "impressum", "privacy": "datenschutz"} {
		if !slices.Contains(site.Pages, slug) {
			out = append(out, systemIssueJSON{Kind: kind})
		}
	}
	slices.SortFunc(out, func(x, y systemIssueJSON) int { return strings.Compare(x.Kind, y.Kind) })
	if !a.mailOn(ctx) {
		out = append(out, systemIssueJSON{Kind: "mail"})
	}
	if a.jobs == nil {
		return out, nil
	}
	stale := map[string]bool{}
	for _, name := range []string{"backup", jobs.OffsiteJobName} {
		if name == jobs.OffsiteJobName && !a.offsiteOn() {
			continue
		}
		last, err := a.store.LastJobSuccess(ctx, name)
		if err != nil {
			return nil, err
		}
		if last != nil {
			if at, err := time.Parse(time.RFC3339, *last); err == nil && a.now().Sub(at) <= backupMaxAge {
				continue
			}
		}
		stale[name] = true
		out = append(out, systemIssueJSON{Kind: name, At: last})
	}
	runs, err := a.store.LastJobRuns(ctx)
	if err != nil {
		return nil, err
	}
	for _, j := range a.jobs.Jobs() {
		if stale[j.Name] {
			continue
		}
		if r, ok := runs[j.Name]; ok && r.Status == "error" {
			out = append(out, systemIssueJSON{Kind: "job", Job: j.Name, At: &r.StartedAt})
		}
	}
	return out, nil
}

type unpaidFeeJSON struct {
	namedJSON
	Status  string `json:"status"`
	Overdue bool   `json:"overdue"`
}

type openMessageJSON struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Topic string `json:"topic"`
}

type openMatchJSON struct {
	ID       int64  `json:"id"`
	TeamA    string `json:"teamA"`
	TeamB    string `json:"teamB"`
	Matchday int    `json:"matchday"`
	Stage    string `json:"stage"`
}

func toOpenMatches(list []store.OpenMatch) []openMatchJSON {
	out := make([]openMatchJSON, len(list))
	for i, m := range list {
		out[i] = openMatchJSON{m.ID, m.TeamA, m.TeamB, m.Matchday, m.Stage}
	}
	return out
}

func toNamed(list []store.Named) []namedJSON {
	out := make([]namedJSON, len(list))
	for i, n := range list {
		out[i] = namedJSON{n.ID, n.Slug, n.Name}
	}
	return out
}

func (a *API) adminOverview(w http.ResponseWriter, r *http.Request) error {
	seasons, err := a.store.Seasons(r.Context())
	if err != nil {
		return err
	}
	season, err := adminSeason(r, seasons)
	if err != nil {
		return err
	}
	var seasonID int64
	if season != nil {
		seasonID = season.ID
	}
	o, err := a.store.Overview(r.Context(), seasonID, a.now())
	if err != nil {
		return err
	}
	resp := adminOverviewResponse{
		Season:                season,
		TeamsWithoutLogo:      toNamed(o.TeamsWithoutLogo),
		ShortRosters:          make([]shortRosterJSON, len(o.ShortRosters)),
		MinRoster:             o.MinRoster,
		DACH:                  o.DACH,
		MatchdaysWithoutDates: o.MatchdaysWithoutDates,
		ResultsMissing:        toOpenMatches(o.ResultsMissing),
		Unpublished:           toOpenMatches(o.Unpublished),
		DisputedResults:       make([]disputedResultJSON, len(o.DisputedResults)),
		OpenMessages:          make([]openMessageJSON, len(o.OpenMessages)),
		UnpaidFees:            []unpaidFeeJSON{},
		PendingRegistrations:  make([]pendingRegistrationJSON, len(o.PendingRegistrations)),
	}
	for i, d := range o.DisputedResults {
		resp.DisputedResults[i] = disputedResultJSON{openMatchJSON{d.ID, d.TeamA, d.TeamB, d.Matchday, d.Stage}, d.Team}
	}
	for i, p := range o.PendingRegistrations {
		resp.PendingRegistrations[i] = pendingRegistrationJSON{p.ID, p.TeamName, p.Tournament}
	}
	if resp.System, err = a.systemIssues(r.Context()); err != nil {
		return err
	}
	if season != nil {
		due, billing, err := a.store.SeasonBilling(r.Context(), season.ID, a.now())
		if err != nil {
			return err
		}
		resp.FeeDueOn = due
		for _, b := range billing {
			if b.Status == "open" || b.Status == "invoiced" {
				resp.UnpaidFees = append(resp.UnpaidFees, unpaidFeeJSON{namedJSON{b.Team.ID, b.Team.Slug, b.Team.Name}, b.Status, b.Overdue})
			}
		}
	}
	for i, m := range o.OpenMessages {
		resp.OpenMessages[i] = openMessageJSON{m.ID, m.Name, m.Topic}
	}
	for i, t := range o.ShortRosters {
		resp.ShortRosters[i] = shortRosterJSON{namedJSON{t.ID, t.Slug, t.Name}, t.Players}
	}
	writeJSON(w, resp)
	return nil
}
