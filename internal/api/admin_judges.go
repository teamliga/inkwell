package api

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"inkwell/internal/store"
)

// The admin's judge pages: the judges (/admin/judges) and the judge test's
// questions and links.

func (a *API) routeAdminJudges(admin func(handlerFunc) http.Handler) {
	a.mux.Handle("GET /api/admin/judges", admin(a.adminJudges))
	a.mux.Handle("GET /api/admin/judge-test", admin(a.adminJudgeTest))
	a.mux.Handle("POST /api/admin/judge-test/questions", admin(a.mutation(a.adminCreateQuestion)))
	a.mux.Handle("POST /api/admin/judge-test/questions/{id}", admin(a.mutation(a.adminUpdateQuestion)))
	a.mux.Handle("POST /api/admin/judge-test/questions/{id}/delete", admin(a.mutation(a.adminDeleteQuestion)))
	a.mux.Handle("POST /api/admin/judge-test/links", admin(a.mutation(a.adminCreateTestLink)))
	a.mux.Handle("GET /api/admin/judge-test/links/{id}", admin(a.adminTestLink))
	a.mux.Handle("POST /api/admin/judge-test/links/{id}/delete", admin(a.mutation(a.adminDeleteTestLink)))
}

type adminJudgeJSON struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Email       string  `json:"email"`
	Status      string  `json:"status"`
	Upcoming    int     `json:"upcoming"`
	LastMatchAt *string `json:"lastMatchAt"`
	// Matches of the current season judged to the end, for the compensation.
	Judged int `json:"judged"`
	Slots  int `json:"slots"`
}

type adminJudgesJSON struct {
	Judges []adminJudgeJSON `json:"judges"`
}

func (a *API) adminJudges(w http.ResponseWriter, r *http.Request) error {
	list, err := a.store.Judges(r.Context(), a.now())
	if err != nil {
		return err
	}
	out := adminJudgesJSON{Judges: make([]adminJudgeJSON, len(list))}
	for i, j := range list {
		out.Judges[i] = adminJudgeJSON{j.ID, j.Name, j.Email, j.Status, j.Upcoming, j.LastMatchAt, j.Judged, j.Slots}
	}
	writeJSON(w, out)
	return nil
}

type questionJSON struct {
	ID      int64    `json:"id"`
	Prompt  string   `json:"prompt"`
	Options []string `json:"options"`
	Correct []int    `json:"correct"`
	Points  int      `json:"points"`
	Active  bool     `json:"active"`
}

type testLinkJSON struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Email       *string `json:"email"`
	CreatedAt   string  `json:"createdAt"`
	ExpiresAt   string  `json:"expiresAt"`
	SubmittedAt *string `json:"submittedAt"`
	Score       *int    `json:"score"`
	MaxScore    int     `json:"maxScore"`
	PassPercent int     `json:"passPercent"`
	Passed      *bool   `json:"passed"`
	Expired     bool    `json:"expired"`
}

type adminJudgeTestJSON struct {
	Questions []questionJSON `json:"questions"`
	Links     []testLinkJSON `json:"links"`
}

func (a *API) toTestLink(t store.JudgeTest) testLinkJSON {
	out := testLinkJSON{t.ID, t.Name, t.Email, t.CreatedAt, t.ExpiresAt, t.SubmittedAt, t.Score, t.MaxScore, t.PassPercent, nil, t.Expired(a.now())}
	if t.Score != nil {
		passed := store.Passed(*t.Score, t.MaxScore, t.PassPercent)
		out.Passed = &passed
	}
	return out
}

func (a *API) adminJudgeTest(w http.ResponseWriter, r *http.Request) error {
	questions, err := a.store.JudgeQuestions(r.Context())
	if err != nil {
		return err
	}
	links, err := a.store.JudgeTests(r.Context())
	if err != nil {
		return err
	}
	out := adminJudgeTestJSON{Questions: make([]questionJSON, len(questions)), Links: make([]testLinkJSON, len(links))}
	for i, q := range questions {
		out.Questions[i] = questionJSON{q.ID, q.Prompt, q.Options, q.Correct, q.Points, q.Active}
	}
	for i, t := range links {
		out.Links[i] = a.toTestLink(t)
	}
	writeJSON(w, out)
	return nil
}

const (
	maxTestPrompt   = 1000
	maxTestOption   = 300
	minTestOptions  = 2
	maxTestOptions  = 8
	maxTestPoints   = 100
	maxTestName     = 100
	maxTestEmail    = 254
	maxTestDays     = 90
	defaultTestPass = 80
	defaultTestDays = 14
)

func questionRequest(r *http.Request) (store.JudgeQuestionSettings, bool, error) {
	var req struct {
		Prompt  string   `json:"prompt"`
		Options []string `json:"options"`
		Correct []int    `json:"correct"`
		Points  *int     `json:"points"`
		Active  *bool    `json:"active"`
	}
	if err := decodeBody(r, &req); err != nil {
		return store.JudgeQuestionSettings{}, false, err
	}
	q := store.JudgeQuestionSettings{Prompt: strings.TrimSpace(req.Prompt), Options: make([]string, len(req.Options))}
	switch n := utf8.RuneCountInString(q.Prompt); {
	case n == 0:
		return q, false, BadRequest("Bitte gib die Frage ein.").On("prompt")
	case n > maxTestPrompt:
		return q, false, BadRequest("Die Frage ist zu lang (höchstens " + strconv.Itoa(maxTestPrompt) + " Zeichen).").On("prompt")
	}
	if len(req.Options) < minTestOptions || len(req.Options) > maxTestOptions {
		return q, false, BadRequest("Eine Frage hat " + strconv.Itoa(minTestOptions) + " bis " + strconv.Itoa(maxTestOptions) + " Antworten.").On("options")
	}
	for i, o := range req.Options {
		q.Options[i] = strings.TrimSpace(o)
		if n := utf8.RuneCountInString(q.Options[i]); n == 0 || n > maxTestOption {
			return q, false, BadRequest("Jede Antwort braucht einen Text mit höchstens " + strconv.Itoa(maxTestOption) + " Zeichen.").On("options")
		}
	}
	q.Correct = slices.Compact(slices.Sorted(slices.Values(req.Correct)))
	if len(q.Correct) == 0 {
		return q, false, BadRequest("Markier mindestens eine richtige Antwort.").On("correct")
	}
	if q.Correct[0] < 0 || q.Correct[len(q.Correct)-1] >= len(q.Options) {
		return q, false, BadRequest("Eine richtige Antwort gibt es nicht.").On("correct")
	}
	if req.Points == nil || *req.Points < 1 || *req.Points > maxTestPoints {
		return q, false, BadRequest("Eine Frage zählt 1 bis " + strconv.Itoa(maxTestPoints) + " Punkte.").On("points")
	}
	q.Points = *req.Points
	return q, req.Active == nil || *req.Active, nil
}

func (a *API) adminCreateQuestion(w http.ResponseWriter, r *http.Request) error {
	q, active, err := questionRequest(r)
	if err != nil {
		return err
	}
	if err := a.store.CreateJudgeQuestion(r.Context(), q, active, &accountFrom(r).ID, a.now()); err != nil {
		return err
	}
	return a.adminJudgeTest(w, r)
}

func (a *API) adminUpdateQuestion(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", "Frage nicht gefunden.")
	if err != nil {
		return err
	}
	q, active, err := questionRequest(r)
	if err != nil {
		return err
	}
	if err := a.store.UpdateJudgeQuestion(r.Context(), id, q, active, &accountFrom(r).ID); err != nil {
		return judgeTestError(err)
	}
	return a.adminJudgeTest(w, r)
}

func (a *API) adminDeleteQuestion(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", "Frage nicht gefunden.")
	if err != nil {
		return err
	}
	if err := a.store.DeleteJudgeQuestion(r.Context(), id, &accountFrom(r).ID); err != nil {
		return judgeTestError(err)
	}
	return a.adminJudgeTest(w, r)
}

func (a *API) adminCreateTestLink(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Name        string  `json:"name"`
		Email       *string `json:"email"`
		PassPercent *int    `json:"passPercent"`
		Days        *int    `json:"days"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	name, email := strings.TrimSpace(req.Name), optionalText(req.Email)
	switch n := utf8.RuneCountInString(name); {
	case n == 0:
		return BadRequest("Bitte gib den Namen an.").On("name")
	case n > maxTestName:
		return BadRequest("Der Name ist zu lang (höchstens " + strconv.Itoa(maxTestName) + " Zeichen).").On("name")
	}
	if email != nil && (tooLong(email, maxTestEmail) || !strings.Contains(*email, "@")) {
		return BadRequest("Das ist keine gültige E-Mail-Adresse.").On("email")
	}
	pass, days := defaultTestPass, defaultTestDays
	if req.PassPercent != nil {
		if pass = *req.PassPercent; pass < 1 || pass > 100 {
			return BadRequest("Die Bestehensgrenze liegt zwischen 1 und 100 %.").On("passPercent")
		}
	}
	if req.Days != nil {
		if days = *req.Days; days < 1 || days > maxTestDays {
			return BadRequest("Ein Link gilt 1 bis " + strconv.Itoa(maxTestDays) + " Tage.").On("days")
		}
	}
	now := a.now()
	t, token, err := a.store.CreateJudgeTest(r.Context(), name, email, pass, now.Add(time.Duration(days)*24*time.Hour), &accountFrom(r).ID, now)
	if err != nil {
		return judgeTestError(err)
	}
	writeJSON(w, struct {
		Link testLinkJSON `json:"link"`
		URL  string       `json:"url"`
	}{a.toTestLink(t), strings.TrimSuffix(a.publicURL, "/") + "/judge-test#" + token})
	return nil
}

type testAnswerJSON struct {
	Prompt  string   `json:"prompt"`
	Options []string `json:"options"`
	Correct []int    `json:"correct"`
	Chosen  []int    `json:"chosen"`
	Points  int      `json:"points"`
	Earned  int      `json:"earned"`
}

func (a *API) adminTestLink(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", errNoJudgeTest.Message)
	if err != nil {
		return err
	}
	t, err := a.store.JudgeTest(r.Context(), id)
	if err != nil {
		return judgeTestError(err)
	}
	answers := make([]testAnswerJSON, len(t.Questions))
	for i, q := range t.Questions {
		answers[i] = testAnswerJSON{Prompt: q.Prompt, Options: q.Options, Correct: q.Correct, Points: q.Points}
		if i < len(t.Answers) {
			answers[i].Chosen = t.Answers[i]
			answers[i].Earned = store.Earned(q, t.Answers[i])
		}
	}
	writeJSON(w, struct {
		Link    testLinkJSON     `json:"link"`
		Answers []testAnswerJSON `json:"answers"`
	}{a.toTestLink(t), answers})
	return nil
}

func (a *API) adminDeleteTestLink(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", errNoJudgeTest.Message)
	if err != nil {
		return err
	}
	if err := a.store.DeleteJudgeTest(r.Context(), id, &accountFrom(r).ID); err != nil {
		return judgeTestError(err)
	}
	return a.adminJudgeTest(w, r)
}
