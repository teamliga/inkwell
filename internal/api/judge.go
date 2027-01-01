package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"inkwell/internal/store"
)

// The judge dashboard (/judge, Phase 5): availability, claiming matches, the
// warnings a judge issued.

func (a *API) routeJudge() {
	judge := func(h handlerFunc) http.Handler { return a.authed("judge", h) }
	a.mux.Handle("GET /api/judge/matches", judge(a.judgeMatches))
	a.mux.Handle("POST /api/judge/matches/{id}/claim", judge(a.mutation(a.judgeClaim)))
	a.mux.Handle("POST /api/judge/matches/{id}/release", judge(a.mutation(a.judgeRelease)))
	a.mux.Handle("GET /api/judge/calls", judge(a.judgeCalls))
	a.mux.Handle("GET /api/judge/slots", judge(a.judgeSlots))
	a.mux.Handle("POST /api/judge/slots", judge(a.mutation(a.judgeCreateSlot)))
	a.mux.Handle("POST /api/judge/slots/{id}/delete", judge(a.mutation(a.judgeDeleteSlot)))
	a.mux.Handle("GET /api/judge/warnings", judge(a.judgeWarnings))
}

// stampOf is t as the database stores times, to compare with stored ones.
func stampOf(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }

func judgeError(err error) error {
	switch {
	case errors.Is(err, store.ErrNoMatch):
		return errMatchNotFound
	case errors.Is(err, store.ErrMatchTaken):
		return Conflict("Dieses Match hat schon einen Judge.")
	case errors.Is(err, store.ErrMatchClosed):
		return Conflict("Dieses Match ist schon vorbei oder gespielt.")
	case errors.Is(err, store.ErrOwnTeamsMatch):
		return Conflict("Du gehörst zu einem der beiden Teams. Das Match braucht einen neutralen Judge.")
	case errors.Is(err, store.ErrNotJudgeOf):
		return NotFound("Du bist nicht Judge dieses Matches.")
	case errors.Is(err, store.ErrReleaseTooLate):
		return Conflict("Eine Stunde vor Beginn startet der Deckcheck. Ab dann kann nur noch die Ligaleitung den Judge ändern.")
	case errors.Is(err, store.ErrNoSlot):
		return NotFound("Zeitfenster nicht gefunden.")
	case errors.Is(err, store.ErrSlotPast):
		return BadRequest("Das Zeitfenster muss in der Zukunft beginnen.").On("startsAt")
	case errors.Is(err, store.ErrSlotTooLong):
		return BadRequest("Ein Zeitfenster ist höchstens " + strconv.Itoa(int(store.MaxJudgeSlotLength.Hours())) + " Stunden lang.").On("endsAt")
	case errors.Is(err, store.ErrTooManySlots):
		return BadRequest("Du hast schon " + strconv.Itoa(store.MaxJudgeSlots) + " Zeitfenster. Lösch erst ein paar.").On("startsAt")
	}
	return err
}

type judgeMatchJSON struct {
	ID          int64       `json:"id"`
	Stage       string      `json:"stage"`
	Matchday    *string     `json:"matchday"`
	Division    *int        `json:"division"`
	ScheduledAt *string     `json:"scheduledAt"`
	TeamA       teamRefJSON `json:"teamA"`
	TeamB       teamRefJSON `json:"teamB"`
	HasResult   bool        `json:"hasResult"`
	Fits        bool        `json:"fits"`
	CanRelease  bool        `json:"canRelease"`
	Published   bool        `json:"published"`
	// Whether the asking judge could claim it now.
	Claimable bool `json:"claimable"`
	// The judge who claimed it (name nil for an account without one) and whether that is the caller.
	Judge     *judgeRefJSON `json:"judge"`
	Streamer  *string       `json:"streamer"`
	StreamURL *string       `json:"streamUrl"`
	VodURL    *string       `json:"vodUrl"`
	// Set for a dach2027 match only, whose division is Liga 1 or Liga 2.
	Format string `json:"format,omitempty"`
}

type judgeRefJSON struct {
	Name *string `json:"name"`
	Mine bool    `json:"mine"`
}

// judgeMatchesJSON: mine and open as the overview and the claim list use
// them; all is the current season's whole calendar, and judged how many of
// its matches the caller judged to the end (a booster each).
type judgeMatchesJSON struct {
	Mine   []judgeMatchJSON `json:"mine"`
	Open   []judgeMatchJSON `json:"open"`
	All    []judgeMatchJSON `json:"all"`
	Judged int              `json:"judged"`
}

func (a *API) toJudgeMatches(list []store.JudgeMatch, judgeID int64) []judgeMatchJSON {
	out := make([]judgeMatchJSON, len(list))
	now := stampOf(a.now())
	for i, m := range list {
		mine := m.JudgeID != nil && *m.JudgeID == judgeID
		out[i] = judgeMatchJSON{
			ID: m.ID, Format: streamFormat(m.DACH), Stage: m.Stage, Division: m.Division, ScheduledAt: m.ScheduledAt,
			TeamA: teamRefJSON{m.TeamA.Slug, m.TeamA.Name}, TeamB: teamRefJSON{m.TeamB.Slug, m.TeamB.Name},
			HasResult: m.HasResult, Fits: m.Fits, CanRelease: mine && m.CanRelease(a.now()), Published: m.Published,
			Claimable: m.JudgeID == nil && !m.HasResult && m.ScheduledAt != nil && *m.ScheduledAt > now && !m.OwnTeams,
			Streamer:  m.Streamer, StreamURL: m.StreamURL, VodURL: m.VodURL,
		}
		if m.JudgeID != nil {
			out[i].Judge = &judgeRefJSON{m.JudgeName, mine}
		}
		if m.MatchdayNo != nil {
			md := "Spieltag " + strconv.Itoa(*m.MatchdayNo)
			out[i].Matchday = &md
		}
	}
	return out
}

func (a *API) judgeMatches(w http.ResponseWriter, r *http.Request) error {
	id := accountFrom(r).ID
	mine, open, err := a.store.JudgeMatches(r.Context(), id, a.now())
	if err != nil {
		return err
	}
	all, judged, err := a.store.JudgeBoard(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, judgeMatchesJSON{a.toJudgeMatches(mine, id), a.toJudgeMatches(open, id), a.toJudgeMatches(all, id), judged})
	return nil
}

type judgeCallJSON struct {
	MatchID  int64       `json:"matchId"`
	Seq      int64       `json:"seq"`
	At       string      `json:"at"`
	Table    *int        `json:"table"`
	Team     *string     `json:"team"`
	TeamA    teamRefJSON `json:"teamA"`
	TeamB    teamRefJSON `json:"teamB"`
	Stage    string      `json:"stage"`
	Matchday *int        `json:"matchday"`
	// nil for a judge of one of the teams, who can't take the call either.
	Note     *string `json:"note"`
	Conflict bool    `json:"conflict"`
	// Who took it (name nil for an account without one), nil while nobody has.
	TakenBy *judgeRefJSON `json:"takenBy"`
}

// judgeCalls are the open calls for a judge from all Season 4 duels.
func (a *API) judgeCalls(w http.ResponseWriter, r *http.Request) error {
	acc := accountFrom(r)
	calls, err := a.store.JudgeCalls(r.Context(), acc.ID)
	if err != nil {
		return err
	}
	out := make([]judgeCallJSON, len(calls))
	for i, c := range calls {
		out[i] = judgeCallJSON{MatchID: c.MatchID, Seq: c.Seq, At: stampOf(c.At), Team: c.Team, Stage: c.Stage, Matchday: c.MatchdayNo,
			TeamA: teamRefJSON{c.TeamA.Slug, c.TeamA.Name}, TeamB: teamRefJSON{c.TeamB.Slug, c.TeamB.Name},
			Conflict: c.Conflict && !acc.HasRole("admin")}
		if c.Table != 0 {
			out[i].Table = &c.Table
		}
		if !out[i].Conflict {
			out[i].Note = &c.Note
		}
		if c.Taken {
			out[i].TakenBy = &judgeRefJSON{c.TakenByName, c.TakenBy != nil && *c.TakenBy == acc.ID}
		}
	}
	writeJSON(w, out)
	return nil
}

func (a *API) judgeClaim(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", errMatchNotFound.Message)
	if err != nil {
		return err
	}
	if err := a.store.ClaimMatch(r.Context(), accountFrom(r).ID, id, a.now()); err != nil {
		return judgeError(err)
	}
	a.hub.Notify(id)
	return a.judgeMatches(w, r)
}

func (a *API) judgeRelease(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", errMatchNotFound.Message)
	if err != nil {
		return err
	}
	if err := a.store.ReleaseMatch(r.Context(), accountFrom(r).ID, id, a.now()); err != nil {
		return judgeError(err)
	}
	a.hub.Notify(id)
	return a.judgeMatches(w, r)
}

func (a *API) judgeSlots(w http.ResponseWriter, r *http.Request) error {
	slots, err := a.store.JudgeSlots(r.Context(), accountFrom(r).ID, a.now())
	if err != nil {
		return err
	}
	writeJSON(w, toSlots(slots))
	return nil
}

// slotRequest reads a judge's or streamer's new availability window.
func slotRequest(r *http.Request) (start, end time.Time, note *string, err error) {
	var req struct {
		StartsAt *string `json:"startsAt"`
		EndsAt   *string `json:"endsAt"`
		Note     *string `json:"note"`
	}
	if err = decodeBody(r, &req); err != nil {
		return
	}
	if start, err = requestTime(req.StartsAt, "startsAt", "Bitte gib an, ab wann du kannst."); err != nil {
		return
	}
	if end, err = requestTime(req.EndsAt, "endsAt", "Bitte gib an, bis wann du kannst."); err != nil {
		return
	}
	if !end.After(start) {
		return start, end, nil, BadRequest("Das Ende muss nach dem Beginn liegen.").On("endsAt")
	}
	if note = optionalText(req.Note); tooLong(note, maxSlotNote) {
		return start, end, nil, BadRequest("Die Notiz ist zu lang (höchstens " + strconv.Itoa(maxSlotNote) + " Zeichen).").On("note")
	}
	return start, end, note, nil
}

func (a *API) judgeCreateSlot(w http.ResponseWriter, r *http.Request) error {
	start, end, note, err := slotRequest(r)
	if err != nil {
		return err
	}
	if err := a.store.CreateJudgeSlot(r.Context(), accountFrom(r).ID, start, end, note, a.now()); err != nil {
		return judgeError(err)
	}
	return a.judgeSlots(w, r)
}

func (a *API) judgeDeleteSlot(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id", "Zeitfenster nicht gefunden.")
	if err != nil {
		return err
	}
	if err := a.store.DeleteJudgeSlot(r.Context(), accountFrom(r).ID, id); err != nil {
		return judgeError(err)
	}
	return a.judgeSlots(w, r)
}

type judgeWarningCategoryJSON struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Level string `json:"level"`
}

type judgeWarningJSON struct {
	ID        int64                    `json:"id"`
	IssuedAt  string                   `json:"issuedAt"`
	MatchID   *int64                   `json:"matchId"`
	Team      teamRefJSON              `json:"team"`
	Player    *teamRefJSON             `json:"player"`
	Category  judgeWarningCategoryJSON `json:"category"`
	Note      string                   `json:"note"`
	RevokedAt *string                  `json:"revokedAt"`
	// Who issued it (nil: the account is gone or has no name) and whether the caller did.
	IssuedBy *string `json:"issuedBy"`
	Mine     bool    `json:"mine"`
}

func (a *API) judgeWarnings(w http.ResponseWriter, r *http.Request) error {
	list, err := a.store.JudgeWarnings(r.Context(), accountFrom(r).ID)
	if err != nil {
		return err
	}
	out := make([]judgeWarningJSON, len(list))
	for i, wa := range list {
		out[i] = judgeWarningJSON{
			ID: wa.ID, IssuedAt: wa.IssuedAt, MatchID: wa.MatchID, Team: teamRefJSON{wa.Team.Slug, wa.Team.Name},
			Category: judgeWarningCategoryJSON{strconv.FormatInt(wa.CategoryID, 10), wa.CategoryName, wa.Penalty},
			Note:     wa.Note, RevokedAt: wa.RevokedAt, IssuedBy: wa.IssuedBy, Mine: wa.Mine,
		}
		if wa.PlayerSlug != nil {
			out[i].Player = &teamRefJSON{*wa.PlayerSlug, deref(wa.PlayerName)}
		}
	}
	writeJSON(w, out)
	return nil
}
