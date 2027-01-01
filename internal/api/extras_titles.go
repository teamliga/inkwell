package api

import (
	"errors"
	"net/http"

	"inkwell/internal/store"
)

// SponsorTitle is the head of /sponsoren/{slug}, for an active sponsor.

func (a *API) SponsorTitle(r *http.Request, slug string) (title, description string, ok bool, err error) {
	sp, err := a.store.ActiveSponsor(r.Context(), slug)
	if errors.Is(err, store.ErrNoSponsor) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	description = sp.Name + " unterstützt die Lorcana-Teamliga."
	if sp.Tagline != nil && *sp.Tagline != "" {
		description = sp.Name + ": " + *sp.Tagline
	}
	return sp.Name, description, true, nil
}
