package api

import "net/http"

// /api/public/site tells the shell which optional areas to link (ours): a
// league starts without sponsors, raffles or a rulebook, and each appears in
// the menus, the footer and the sitemap once it has content. The pages stay
// reachable by their URL either way.

type siteResponse struct {
	Pages []string        `json:"pages"`
	Areas map[string]bool `json:"areas"`
	// Areas the server has switched on, with or without content: the admin
	// pages of an area exist before its first entry.
	Features   map[string]bool `json:"features"`
	DemoLogins []demoLoginJSON `json:"demoLogins,omitempty"`
}

type demoLoginJSON struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Group    string `json:"group,omitempty"`
	Team     string `json:"team,omitempty"`
}

// WithDemoLogins makes the site offer the demo seed's logins, as long as the
// database is a demo database too: a backup of one restored elsewhere is not enough.
func (a *API) WithDemoLogins() *API {
	a.demoLogins = true
	return a
}

// Not ETag-cached: a contest appears when it starts, without a write.
func (a *API) site(w http.ResponseWriter, r *http.Request) error {
	c, err := a.store.SiteContent(r.Context(), a.now())
	if err != nil {
		return err
	}
	var demo []demoLoginJSON
	if a.demoLogins {
		logins, err := a.store.DemoLogins(r.Context())
		if err != nil {
			return err
		}
		for _, l := range logins {
			demo = append(demo, demoLoginJSON(l))
		}
	}
	w.Header().Set("Cache-Control", "no-cache")
	areas := map[string]bool{
		"sponsors":     c.Sponsors,
		"contests":     c.Contests,
		"setChamps":    c.SetChamps && a.setChamps,
		"streamerTeam": c.StreamerTeam,
		"qualifier":    c.Qualifier,
	}
	if a.demo != nil && demo != nil {
		areas["demo"] = true
	}
	writeJSON(w, siteResponse{Pages: c.Pages, DemoLogins: demo, Areas: areas, Features: map[string]bool{"setChamps": a.setChamps}})
	return nil
}
