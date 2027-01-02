package api

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"inkwell/internal/store"
)

// Match dates for managers (/manager/termine, Regelwerk §2.1, §2.5): proposals
// the other team accepts or declines, slots when a team can play, and the chat
// of a match (manager_chat.go). dach2027 matches follow store.AgreementOnly.

func (a *API) routeManagerSchedule(manager func(handlerFunc) http.Handler) {
	a.mux.Handle("GET /api/manager/team/{slug}/schedule", manager(a.managerSchedule))
	a.mux.Handle("POST /api/manager/team/{slug}/schedule/slots", manager(a.mutation(a.managerCreateSlot)))
	a.mux.Handle("POST /api/manager/team/{slug}/schedule/slots/{slot}/delete", manager(a.mutation(a.managerDeleteSlot)))
	match := "/api/manager/team/{slug}/matches/{id}/schedule"
	a.mux.Handle("GET "+match, manager(a.managerMatchSchedule))
	a.mux.Handle("POST "+match+"/propose", manager(a.mutation(a.managerPropose)))
	a.mux.Handle("POST "+match+"/{proposal}/accept", manager(a.mutation(a.managerAnswer(true))))
	a.mux.Handle("POST "+match+"/{proposal}/decline", manager(a.mutation(a.managerAnswer(false))))
	a.mux.Handle("POST "+match+"/{proposal}/withdraw", manager(a.mutation(a.managerWithdraw)))
	a.routeManagerChat(manager)
}

func datesError(err error) error {
	switch {
	case errors.Is(err, store.ErrNoMatch):
		return errMatchNotFound
	case errors.Is(err, store.ErrMatchPlayed):
		return Conflict("Das Spiel ist schon gespielt oder läuft gerade.")
	case errors.Is(err, store.ErrMatchFixed):
		return Conflict("Der Termin steht in weniger als 5 Tagen an. Ändern kann ihn jetzt nur noch die Ligaleitung.")
	case errors.Is(err, store.ErrOutsideWindow):
		return Conflict("Der Termin muss im Zeitraum des Spieltags liegen (Regelwerk §2.1).").On("startsAt")
	case errors.Is(err, store.ErrTooSoon):
		return Conflict("Ein Termin steht spätestens 5 Tage vorher fest (Regelwerk §2.5). Wähl einen späteren.").On("startsAt")
	case errors.Is(err, store.ErrReportDeadline):
		return Conflict("Die Meldefrist ist vorbei: Termine werden bis Tag 7 des Spieltagsfensters vereinbart. " +
			"Ohne Einigung legt die Ligaleitung den Termin fest (Ligakonzept §3.1).")
	case errors.Is(err, store.ErrMakeupNotAllowed):
		return Conflict("In der Nachholwoche werden nur verschobene Duelle gespielt, deren Spieltagsfenster keinen Termin mehr zulässt (Ligakonzept §6).").On("startsAt")
	case errors.Is(err, store.ErrDeadlinePassed):
		return Conflict("Die Frist für diesen Termin ist vorbei: Das andere Team braucht mindestens einen Tag zum Antworten, und Termine stehen 5 Tage vor dem Spieltag fest (Regelwerk §2.1).")
	case errors.Is(err, store.ErrTooManyProposals):
		return Conflict("Ihr habt schon " + strconv.Itoa(store.MaxPendingProposals) + " offene Vorschläge. Zieht einen zurück oder wartet auf die Antwort.")
	case errors.Is(err, store.ErrEveningFull):
		return Conflict("An dem Tag sind in der Liga schon so viele Spiele terminiert, wie auf einen Tag passen. " +
			"Wählt einen anderen Tag; Ausnahmen trägt die Ligaleitung ein.").On("startsAt")
	case errors.Is(err, store.ErrOwnProposal):
		return Conflict("Euren eigenen Vorschlag nimmt das andere Team an oder lehnt ihn ab.")
	case errors.Is(err, store.ErrNotProposer):
		return Conflict("Nur das Team, das den Termin vorgeschlagen hat, kann ihn zurückziehen.")
	case errors.Is(err, store.ErrNotPending):
		return Conflict("Über diesen Vorschlag ist schon entschieden.")
	case errors.Is(err, store.ErrNoProposal):
		return NotFound("Vorschlag nicht gefunden.")
	case errors.Is(err, store.ErrNoSlot):
		return NotFound("Zeitfenster nicht gefunden.")
	case errors.Is(err, store.ErrSlotPast):
		return BadRequest("Das Zeitfenster muss in der Zukunft beginnen.").On("startsAt")
	case errors.Is(err, store.ErrSlotTooLong):
		return BadRequest("Ein Zeitfenster ist höchstens " + strconv.Itoa(int(store.MaxSlotLength.Hours())) + " Stunden lang.").On("endsAt")
	case errors.Is(err, store.ErrTooManySlots):
		return Conflict("Ihr habt schon " + strconv.Itoa(store.MaxSlots) + " Zeitfenster. Löscht erst ein paar.")
	}
	return err
}

type windowJSON struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type slotJSON struct {
	ID       int64   `json:"id"`
	StartsAt string  `json:"startsAt"`
	EndsAt   string  `json:"endsAt"`
	Note     *string `json:"note"`
}

type datesMatchJSON struct {
	ID          int64       `json:"id"`
	Label       string      `json:"label"`
	Stage       string      `json:"stage"`
	MatchdayNo  *int        `json:"matchdayNo"`
	Opponent    teamRefJSON `json:"opponent"`
	IsA         bool        `json:"isA"`
	HasResult   bool        `json:"hasResult"`
	ScheduledAt *string     `json:"scheduledAt"`
	Window      *windowJSON `json:"window"`
	RespondBy   *string     `json:"respondBy"`
	// dach2027: no proposal binds by default; a date needs both teams or the
	// league. Provisional while the league council hasn't decided.
	AgreementOnly bool `json:"agreementOnly"`
	Provisional   bool `json:"provisional"`
}

type datesListMatchJSON struct {
	datesMatchJSON
	// open, proposed (ours pending), awaiting_us (theirs pending), fixed or
	// played; in dach2027 also ruling (the league sets the date) and postponed
	// (left the makeup week).
	Status string `json:"status"`
	// dach2027: the week left for a postponed match that needs a date.
	Makeup *windowJSON `json:"makeup"`
}

type datesListJSON struct {
	Season      *managerSeasonJSON   `json:"season"`
	CalendarURL string               `json:"calendarUrl"`
	Slots       []slotJSON           `json:"slots"`
	Matches     []datesListMatchJSON `json:"matches"`
	// As on the matches; here too, since a season starts without any.
	AgreementOnly bool `json:"agreementOnly"`
	Provisional   bool `json:"provisional"`
}

type proposalJSON struct {
	ID        int64   `json:"id"`
	StartsAt  string  `json:"startsAt"`
	Status    string  `json:"status"`
	Mine      bool    `json:"mine"`
	ByDefault bool    `json:"byDefault"`
	RespondBy string  `json:"respondBy"`
	CreatedAt string  `json:"createdAt"`
	CreatedBy *string `json:"createdBy"`
	DecidedAt *string `json:"decidedAt"`
}

type busyMatchJSON struct {
	MatchID     int64  `json:"matchId"`
	Label       string `json:"label"`
	ScheduledAt string `json:"scheduledAt"`
}

type datesDetailJSON struct {
	Match         datesMatchJSON  `json:"match"`
	Window        *windowJSON     `json:"window"`
	RespondBy     *string         `json:"respondBy"`
	ScheduledAt   *string         `json:"scheduledAt"`
	CanPropose    bool            `json:"canPropose"`
	Proposals     []proposalJSON  `json:"proposals"`
	OwnSlots      []slotJSON      `json:"ownSlots"`
	OpponentSlots []slotJSON      `json:"opponentSlots"`
	Busy          []busyMatchJSON `json:"busy"`
	League        leagueSlotsJSON `json:"league"`
	// dach2027: the match can no longer be dated in its window, makeup is the
	// week left to it; awaitingRuling: its reporting deadline passed undated.
	Postponed      bool        `json:"postponed"`
	Makeup         *windowJSON `json:"makeup"`
	AwaitingRuling bool        `json:"awaitingRuling"`
}

type leagueProposalJSON struct {
	MatchID  int64  `json:"matchId"`
	Label    string `json:"label"`
	StartsAt string `json:"startsAt"`
}

type streamerSlotJSON struct {
	// Null for a streamer without a public profile.
	Streamer *string `json:"streamer"`
	StartsAt string  `json:"startsAt"`
	EndsAt   string  `json:"endsAt"`
}

// leagueSlotsJSON is the league's calendar around a match: every other dated
// match of the season, the dates other matches are still discussing, and
// when streamers can. A day with perDay matches takes no more (0: no limit).
type leagueSlotsJSON struct {
	PerDay    int                  `json:"perDay"`
	Matches   []busyMatchJSON      `json:"matches"`
	Proposals []leagueProposalJSON `json:"proposals"`
	Streamers []streamerSlotJSON   `json:"streamers"`
}

func utc(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func toWindow(w *store.TimeWindow) *windowJSON {
	if w == nil {
		return nil
	}
	return &windowJSON{utc(w.From), utc(w.To)}
}

func toDatesMatch(m store.MatchRef, now time.Time) datesMatchJSON {
	opp := m.TeamB
	if !m.IsA {
		opp = m.TeamA
	}
	out := datesMatchJSON{
		ID: m.ID, Label: matchLabelOf(m.TeamA.Name, m.TeamB.Name, m.Stage, m.MatchdayNo), Stage: m.Stage, MatchdayNo: m.MatchdayNo,
		Opponent: teamRefJSON{opp.Slug, opp.Name}, IsA: m.IsA, HasResult: m.HasResult, ScheduledAt: m.ScheduledAt,
		Window: toWindow(store.ScheduleWindow(m)), AgreementOnly: store.AgreementOnly(m),
		Provisional: store.AgreementOnly(m) && store.DACHSchedulingProvisional,
	}
	if w := store.ScheduleWindow(m); w != nil && !store.Postponed(m, now) {
		by := utc(store.RespondBy(m, w.From))
		out.RespondBy = &by
	}
	return out
}

func toSlots(list []store.ScheduleSlot) []slotJSON {
	out := make([]slotJSON, len(list))
	for i, s := range list {
		out[i] = slotJSON{s.ID, s.StartsAt, s.EndsAt, s.Note}
	}
	return out
}

func needsDate(m store.MatchRef, now time.Time) bool {
	return m.ScheduledAt == nil || *m.ScheduledAt <= utc(now)
}

func datesStatus(m store.TeamScheduleMatch, now time.Time) string {
	switch {
	case m.HasResult:
		return "played"
	case m.PendingOpponent > 0:
		return "awaiting_us"
	case m.PendingOwn > 0:
		return "proposed"
	case store.Postponed(m.MatchRef, now) && needsDate(m.MatchRef, now):
		return "postponed"
	case m.ScheduledAt != nil:
		return "fixed"
	case store.AwaitingRuling(m.MatchRef, now):
		return "ruling"
	}
	return "open"
}

func (a *API) managerSchedule(w http.ResponseWriter, r *http.Request) error {
	teamID, err := a.managedTeam(r)
	if err != nil {
		return err
	}
	return a.writeSchedule(w, r, teamID)
}

func (a *API) writeSchedule(w http.ResponseWriter, r *http.Request, teamID int64) error {
	ctx, now := r.Context(), a.now()
	ids, err := a.store.BindDueProposalMatches(ctx, now)
	if err != nil {
		return err
	}
	a.ScheduleBound(ids)
	out := datesListJSON{
		CalendarURL: strings.TrimSuffix(a.publicURL, "/") + "/calendar.ics?team=" + url.QueryEscape(r.PathValue("slug")),
		Matches:     []datesListMatchJSON{},
	}
	slots, err := a.store.TeamSlots(ctx, teamID, now)
	if err != nil {
		return err
	}
	out.Slots = toSlots(slots)
	season, ok, err := a.store.CurrentSeason(ctx)
	if err != nil {
		return err
	}
	if ok {
		out.Season = &managerSeasonJSON{season.ID, season.Name}
		format, err := a.store.SeasonCompetitionFormat(ctx, season.ID)
		if err != nil {
			return err
		}
		out.AgreementOnly = store.AgreementOnly(store.MatchRef{Format: format})
		out.Provisional = out.AgreementOnly && store.DACHSchedulingProvisional
		list, err := a.store.TeamSchedule(ctx, teamID, season.ID)
		if err != nil {
			return err
		}
		for _, m := range list {
			var makeup *store.TimeWindow
			if needsDate(m.MatchRef, now) {
				if makeup, err = a.store.MakeupWeek(ctx, m.MatchRef, now); err != nil {
					return err
				}
			}
			out.Matches = append(out.Matches, datesListMatchJSON{toDatesMatch(m.MatchRef, now), datesStatus(m, now), toWindow(makeup)})
		}
	}
	writeJSON(w, out)
	return nil
}

func (a *API) managerMatchSchedule(w http.ResponseWriter, r *http.Request) error {
	teamID, m, err := a.managedMatch(r)
	if err != nil {
		return err
	}
	return a.writeMatchSchedule(w, r, teamID, m)
}

func (a *API) writeMatchSchedule(w http.ResponseWriter, r *http.Request, teamID int64, m store.MatchRef) error {
	ctx, now := r.Context(), a.now()
	if n, err := a.store.BindDueProposalsFor(ctx, m.ID, now); err != nil {
		return err
	} else if n > 0 {
		a.ScheduleBound([]int64{m.ID})
		if m, err = a.store.ManagerMatch(ctx, teamID, m.ID); err != nil {
			return datesError(err)
		}
	}
	d, err := a.store.MatchSchedule(ctx, teamID, m, now)
	if err != nil {
		return err
	}
	match := toDatesMatch(m, now)
	out := datesDetailJSON{
		Match: match, Window: match.Window, RespondBy: match.RespondBy, ScheduledAt: m.ScheduledAt, CanPropose: d.CanPropose,
		Postponed: d.Postponed, Makeup: toWindow(d.Makeup), AwaitingRuling: d.AwaitingRuling,
		Proposals: make([]proposalJSON, len(d.Proposals)), OwnSlots: toSlots(d.OwnSlots), OpponentSlots: toSlots(d.OpponentSlots),
		Busy: make([]busyMatchJSON, len(d.Busy)),
	}
	for i, p := range d.Proposals {
		out.Proposals[i] = proposalJSON{p.ID, p.StartsAt, p.Status, p.TeamID == teamID, p.ByDefault, p.RespondBy, p.CreatedAt, p.CreatedBy, p.DecidedAt}
	}
	for i, b := range d.Busy {
		out.Busy[i] = busyMatchJSON{b.ID, matchLabelOf(b.TeamA, b.TeamB, b.Stage, b.MatchdayNo), b.ScheduledAt}
	}
	out.League = leagueSlotsJSON{
		PerDay: d.League.PerDay, Matches: make([]busyMatchJSON, len(d.League.Matches)),
		Proposals: make([]leagueProposalJSON, len(d.League.Proposals)), Streamers: make([]streamerSlotJSON, len(d.League.Streamers)),
	}
	for i, b := range d.League.Matches {
		out.League.Matches[i] = busyMatchJSON{b.ID, matchLabelOf(b.TeamA, b.TeamB, b.Stage, b.MatchdayNo), b.ScheduledAt}
	}
	for i, p := range d.League.Proposals {
		out.League.Proposals[i] = leagueProposalJSON{p.MatchID, matchLabelOf(p.TeamA, p.TeamB, p.Stage, p.MatchdayNo), p.StartsAt}
	}
	for i, sl := range d.League.Streamers {
		out.League.Streamers[i] = streamerSlotJSON{sl.Streamer, sl.StartsAt, sl.EndsAt}
	}
	writeJSON(w, out)
	return nil
}

// requestTime is a required time field: German local time or RFC 3339.
func requestTime(v *string, field, missing string) (time.Time, error) {
	if v == nil || strings.TrimSpace(*v) == "" {
		return time.Time{}, BadRequest(missing).On(field)
	}
	at, ok := parseScheduledAt(strings.TrimSpace(*v))
	if !ok {
		return time.Time{}, BadRequest("Bitte gib Datum und Uhrzeit an.").On(field)
	}
	t, err := time.Parse(time.RFC3339, at)
	return t, err
}

func (a *API) managerPropose(w http.ResponseWriter, r *http.Request) error {
	teamID, m, err := a.managedMatch(r)
	if err != nil {
		return err
	}
	var req struct {
		StartsAt *string `json:"startsAt"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	start, err := requestTime(req.StartsAt, "startsAt", "Bitte gib einen Termin an.")
	if err != nil {
		return err
	}
	if _, err := a.store.ProposeDate(r.Context(), teamID, m, start, &accountFrom(r).ID, a.now()); err != nil {
		return datesError(err)
	}
	a.kickNotify()
	return a.writeMatchSchedule(w, r, teamID, m)
}

func proposalID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("proposal"), 10, 64)
	if err != nil {
		return 0, NotFound("Vorschlag nicht gefunden.")
	}
	return id, nil
}

func (a *API) managerAnswer(accept bool) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		teamID, m, err := a.managedMatch(r)
		if err != nil {
			return err
		}
		id, err := proposalID(r)
		if err != nil {
			return err
		}
		if err := a.store.AnswerProposal(r.Context(), teamID, m, id, accept, &accountFrom(r).ID, a.now()); err != nil {
			return datesError(err)
		}
		a.hub.Notify(m.ID)
		a.kickNotify()
		if m, err = a.store.ManagerMatch(r.Context(), teamID, m.ID); err != nil {
			return datesError(err)
		}
		return a.writeMatchSchedule(w, r, teamID, m)
	}
}

func (a *API) managerWithdraw(w http.ResponseWriter, r *http.Request) error {
	teamID, m, err := a.managedMatch(r)
	if err != nil {
		return err
	}
	id, err := proposalID(r)
	if err != nil {
		return err
	}
	if err := a.store.WithdrawProposal(r.Context(), teamID, m, id, &accountFrom(r).ID, a.now()); err != nil {
		return datesError(err)
	}
	return a.writeMatchSchedule(w, r, teamID, m)
}

const maxSlotNote = 200

func (a *API) managerCreateSlot(w http.ResponseWriter, r *http.Request) error {
	teamID, err := a.managedTeam(r)
	if err != nil {
		return err
	}
	var req struct {
		StartsAt *string `json:"startsAt"`
		EndsAt   *string `json:"endsAt"`
		Note     *string `json:"note"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	start, err := requestTime(req.StartsAt, "startsAt", "Bitte gib an, ab wann ihr könnt.")
	if err != nil {
		return err
	}
	end, err := requestTime(req.EndsAt, "endsAt", "Bitte gib an, bis wann ihr könnt.")
	if err != nil {
		return err
	}
	if !end.After(start) {
		return BadRequest("Das Ende muss nach dem Beginn liegen.").On("endsAt")
	}
	note := optionalText(req.Note)
	if note != nil && utf8.RuneCountInString(*note) > maxSlotNote {
		return BadRequest("Die Notiz ist zu lang (höchstens " + strconv.Itoa(maxSlotNote) + " Zeichen).").On("note")
	}
	if _, err := a.store.CreateSlot(r.Context(), teamID, start, end, note, &accountFrom(r).ID, a.now()); err != nil {
		return datesError(err)
	}
	return a.writeSchedule(w, r, teamID)
}

func (a *API) managerDeleteSlot(w http.ResponseWriter, r *http.Request) error {
	teamID, err := a.managedTeam(r)
	if err != nil {
		return err
	}
	id, err := strconv.ParseInt(r.PathValue("slot"), 10, 64)
	if err != nil {
		return datesError(store.ErrNoSlot)
	}
	if err := a.store.DeleteSlot(r.Context(), teamID, id, &accountFrom(r).ID); err != nil {
		return datesError(err)
	}
	return a.writeSchedule(w, r, teamID)
}
