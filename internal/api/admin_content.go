package api

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"inkwell/internal/legal"
	"inkwell/internal/settings"
	"inkwell/internal/store"
)

const (
	maxPageTitle = 80
	maxNewsTitle = 120
	maxNewsSlug  = 80
	maxBody      = 100_000
	// A body of maxBody characters, each up to four bytes or escaped, with room for the rest.
	maxContentRequest = 1 << 20
)

var newsSlugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func (a *API) routeAdminContent(admin func(handlerFunc) http.Handler) {
	a.mux.Handle("GET /api/admin/pages", admin(a.adminPages))
	a.mux.Handle("GET /api/admin/pages/{slug}", admin(a.adminPage))
	a.mux.Handle("GET /api/admin/pages/{slug}/draft", admin(a.adminPageDraft))
	a.mux.Handle("POST /api/admin/pages/{slug}", admin(a.mutationUpTo(maxContentRequest, a.adminUpdatePage)))
	a.mux.Handle("GET /api/admin/news", admin(a.adminNews))
	a.mux.Handle("POST /api/admin/news", admin(a.mutationUpTo(maxContentRequest, a.adminCreateNews)))
	a.mux.Handle("POST /api/admin/news/{id}", admin(a.mutationUpTo(maxContentRequest, a.adminUpdateNews)))
	a.mux.Handle("POST /api/admin/news/{id}/delete", admin(a.mutation(a.adminDeleteNews)))
}

type adminPageJSON struct {
	Slug       string  `json:"slug"`
	Title      string  `json:"title"`
	BodyLength int     `json:"bodyLength"`
	UpdatedAt  *string `json:"updatedAt"`
	UpdatedBy  *string `json:"updatedBy"`
}

type adminPageDetailJSON struct {
	adminPageJSON
	Body string `json:"body"`
	// Whether there is a draft to start from (adminPageDraft).
	HasDraft bool `json:"hasDraft"`
}

func toAdminPage(p store.PageAdmin) adminPageJSON {
	return adminPageJSON{p.Slug, p.Title, p.BodyLen, p.UpdatedAt, p.UpdatedBy}
}

func (a *API) adminPages(w http.ResponseWriter, r *http.Request) error {
	list, err := a.store.PagesAdmin(r.Context())
	if err != nil {
		return err
	}
	pages := make([]adminPageJSON, len(list))
	for i, p := range list {
		pages[i] = toAdminPage(p)
	}
	writeJSON(w, map[string]any{"pages": pages})
	return nil
}

func pageError(err error) error {
	if errors.Is(err, store.ErrNoPage) {
		return NotFound("Unbekannte Seite")
	}
	return err
}

func (a *API) writeAdminPage(w http.ResponseWriter, r *http.Request, slug string) error {
	p, err := a.store.PageAdmin(r.Context(), slug)
	if err != nil {
		return pageError(err)
	}
	writeJSON(w, adminPageDetailJSON{toAdminPage(p), p.Body, legal.HasDraft(p.Slug)})
	return nil
}

func (a *API) adminPage(w http.ResponseWriter, r *http.Request) error {
	return a.writeAdminPage(w, r, r.PathValue("slug"))
}

// adminPageDraft is a draft of the imprint or the privacy policy for the
// integrations that are set up now; nothing is saved.
func (a *API) adminPageDraft(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	site := legal.Site{SessionCookie: a.cookieName(), Mail: a.mailOn(ctx), Twitch: a.twitchEnabled(ctx), Offsite: a.offsiteOn(), SetChamps: a.setChamps}
	if a.settings != nil {
		for _, purpose := range settings.DiscordPurposes {
			site.Discord = site.Discord || a.settings.Webhook(ctx, purpose) != nil
		}
	}
	body, ok, err := legal.Draft(r.PathValue("slug"), site)
	if err != nil {
		return err
	}
	if !ok {
		return NotFound("Für diese Seite gibt es keine Vorlage.")
	}
	writeJSON(w, map[string]string{"body": body})
	return nil
}

type pageRequest struct {
	Title *string `json:"title"`
	Body  *string `json:"body"`
}

func (a *API) adminUpdatePage(w http.ResponseWriter, r *http.Request) error {
	slug := r.PathValue("slug")
	var req pageRequest
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	if req.Title == nil || req.Body == nil {
		return BadRequest("Es fehlen Titel oder Text der Seite.")
	}
	title := strings.TrimSpace(*req.Title)
	if n := utf8.RuneCountInString(title); n < 1 || n > maxPageTitle {
		return BadRequest("Der Titel muss 1 bis " + strconv.Itoa(maxPageTitle) + " Zeichen lang sein.").On("title")
	}
	if utf8.RuneCountInString(*req.Body) > maxBody {
		return BadRequest("Der Text darf höchstens " + strconv.Itoa(maxBody) + " Zeichen lang sein.").On("body")
	}
	if legal.HasDraft(slug) {
		if open := legal.Placeholders(*req.Body); len(open) > 0 {
			return BadRequest(fmt.Sprintf("Es sind noch %d Platzhalter offen, der erste: %s", len(open), open[0])).On("body")
		}
	}
	if err := a.store.UpdatePage(r.Context(), slug, title, *req.Body, &accountFrom(r).ID); err != nil {
		return pageError(err)
	}
	return a.writeAdminPage(w, r, slug)
}

type adminNewsJSON struct {
	ID          int64   `json:"id"`
	Slug        string  `json:"slug"`
	Title       string  `json:"title"`
	Body        string  `json:"body"`
	Season      *int64  `json:"season"`
	PublishedAt *string `json:"publishedAt"`
	State       string  `json:"state"`
	Pinned      bool    `json:"pinned"`
	CreatedAt   string  `json:"createdAt"`
	UpdatedAt   *string `json:"updatedAt"`
	Imported    bool    `json:"imported"`
}

// newsState is draft, scheduled or published; a time that doesn't parse is
// never public (as in store.NewsPosts), so it counts as a draft.
func newsState(publishedAt *string, now time.Time) string {
	if publishedAt == nil {
		return "draft"
	}
	t, err := time.Parse(time.RFC3339, *publishedAt)
	switch {
	case err != nil:
		return "draft"
	case t.After(now):
		return "scheduled"
	}
	return "published"
}

func toAdminNews(n store.NewsAdmin, now time.Time) adminNewsJSON {
	return adminNewsJSON{n.ID, n.Slug, n.Title, n.Body, n.SeasonID, n.PublishedAt, newsState(n.PublishedAt, now),
		n.Pinned, n.CreatedAt, n.UpdatedAt, n.Imported}
}

func (a *API) adminNews(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	list, err := a.store.NewsAdmin(ctx)
	if err != nil {
		return err
	}
	seasons, err := a.store.Seasons(ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	posts := make([]adminNewsJSON, len(list))
	for i, n := range list {
		posts[i] = toAdminNews(n, now)
	}
	writeJSON(w, map[string]any{"posts": posts, "seasons": seasons})
	return nil
}

type newsRequest struct {
	Title       *string `json:"title"`
	Slug        *string `json:"slug"`
	Body        *string `json:"body"`
	Season      *int64  `json:"season"`
	PublishedAt *string `json:"publishedAt"`
	Pinned      bool    `json:"pinned"`
}

// parsePublishedAt takes RFC 3339 or a local German time as a datetime-local
// field writes it ("2026-11-10T18:00"), and returns it in UTC.
func parsePublishedAt(s string) (string, bool) {
	s = strings.TrimSpace(s)
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t, err = time.ParseInLocation("2006-01-02T15:04", s, berlin)
	}
	if err != nil {
		return "", false
	}
	return t.UTC().Format(time.RFC3339), true
}

func (req newsRequest) settings() (store.NewsSettings, error) {
	if req.Title == nil || req.Slug == nil || req.Body == nil {
		return store.NewsSettings{}, BadRequest("Es fehlen Angaben zum Beitrag.")
	}
	n := store.NewsSettings{Title: strings.TrimSpace(*req.Title), Slug: strings.TrimSpace(*req.Slug), Body: *req.Body,
		SeasonID: req.Season, Pinned: req.Pinned}
	if c := utf8.RuneCountInString(n.Title); c < 1 || c > maxNewsTitle {
		return n, BadRequest("Der Titel muss 1 bis " + strconv.Itoa(maxNewsTitle) + " Zeichen lang sein.").On("title")
	}
	if len(n.Slug) > maxNewsSlug || !newsSlugPattern.MatchString(n.Slug) {
		return n, BadRequest("Die Adresse darf nur aus Kleinbuchstaben, Ziffern und Bindestrichen bestehen (höchstens " + strconv.Itoa(maxNewsSlug) + " Zeichen).").On("slug")
	}
	if utf8.RuneCountInString(n.Body) > maxBody {
		return n, BadRequest("Der Text darf höchstens " + strconv.Itoa(maxBody) + " Zeichen lang sein.").On("body")
	}
	if req.PublishedAt != nil {
		at, ok := parsePublishedAt(*req.PublishedAt)
		if !ok {
			return n, BadRequest("Bitte gib Datum und Uhrzeit der Veröffentlichung an.").On("publishedAt")
		}
		n.PublishedAt = &at
	}
	return n, nil
}

func newsError(err error) error {
	switch {
	case errors.Is(err, store.ErrNoNews):
		return NotFound("Kein solcher Beitrag.")
	case errors.Is(err, store.ErrNewsSlugTaken):
		return Conflict("Ein anderer Beitrag hat schon diese Adresse.").On("slug")
	}
	return seasonError(err)
}

func (a *API) writeAdminNews(w http.ResponseWriter, r *http.Request, id int64) error {
	n, err := a.store.NewsPostAdmin(r.Context(), id)
	if err != nil {
		return newsError(err)
	}
	writeJSON(w, toAdminNews(n, time.Now()))
	return nil
}

func (a *API) adminCreateNews(w http.ResponseWriter, r *http.Request) error {
	var req newsRequest
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	n, err := req.settings()
	if err != nil {
		return err
	}
	id, err := a.store.CreateNews(r.Context(), n, &accountFrom(r).ID)
	if err != nil {
		return newsError(err)
	}
	a.kickNotify()
	return a.writeAdminNews(w, r, id)
}

func pathNews(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, NotFound("Kein solcher Beitrag.")
	}
	return id, nil
}

func (a *API) adminUpdateNews(w http.ResponseWriter, r *http.Request) error {
	id, err := pathNews(r)
	if err != nil {
		return err
	}
	var req newsRequest
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	n, err := req.settings()
	if err != nil {
		return err
	}
	if err := a.store.UpdateNews(r.Context(), id, n, &accountFrom(r).ID); err != nil {
		return newsError(err)
	}
	a.kickNotify()
	return a.writeAdminNews(w, r, id)
}

func (a *API) adminDeleteNews(w http.ResponseWriter, r *http.Request) error {
	id, err := pathNews(r)
	if err != nil {
		return err
	}
	if err := a.store.DeleteNews(r.Context(), id, &accountFrom(r).ID); err != nil {
		return newsError(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
