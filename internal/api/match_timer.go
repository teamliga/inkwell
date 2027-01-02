package api

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"inkwell/internal/draft"
	"inkwell/internal/league"
	"inkwell/internal/store"
)

// The match timer: the judge (or an admin) runs it from the draft room;
// everyone may read it, and the OBS browser source /overlay/timer polls it.
// It stops when the match is finished and goes back to zero with a room reset.
// A dach2027 duel has no judge's timer: each table's 60 minutes start with the
// table, and Tables lists the ones being played.

type timerJSON struct {
	MatchID    int64 `json:"matchId"`
	Table      *int  `json:"table"`
	DurationMs int64 `json:"durationMs"`
	// How long it has run at serverNow; past durationMs it is overtime.
	ElapsedMs int64  `json:"elapsedMs"`
	Running   bool   `json:"running"`
	Overtime  bool   `json:"overtime"`
	ServerNow string `json:"serverNow"`
	// Only for a dach2027 duel, in place of the timer above: the open tables of
	// the round being played, none while spectators may not see them.
	Tables *[]tableTimerJSON `json:"tables,omitempty"`
}

type tableTimerJSON struct {
	Table      int   `json:"table"`
	DurationMs int64 `json:"durationMs"`
	ElapsedMs  int64 `json:"elapsedMs"`
	Running    bool  `json:"running"`
}

const timerStamp = "2006-01-02T15:04:05.000Z"

func (a *API) routeMatchTimer() {
	a.mux.Handle("GET /api/public/match/{id}/timer", handlerFunc(a.matchTimer))
	a.mux.Handle("POST /api/room/{id}/timer", a.mutation(a.roomTimer))
}

func (a *API) writeTimer(w http.ResponseWriter, id int64, t store.MatchTimer) {
	now := a.now()
	elapsed := t.ElapsedAt(now)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, timerJSON{
		MatchID: id, Table: t.Table, DurationMs: t.Duration.Milliseconds(), ElapsedMs: elapsed.Milliseconds(),
		Running: t.StartedAt != nil, Overtime: elapsed >= t.Duration, ServerNow: now.UTC().Format(timerStamp),
	})
}

func (a *API) writeDuelTimers(w http.ResponseWriter, r *http.Request, id int64) error {
	now := a.now()
	view, err := a.spectatorDuel(r.Context(), id)
	if err != nil {
		return err
	}
	tables := []tableTimerJSON{}
	if view != nil && (view.Phase == draft.DuelPhasePlaying || view.Phase == draft.DuelPhaseDecider) {
		round := duelRound(view.Tables)
		for _, t := range view.Tables {
			if t.Done || t.Round != round {
				continue
			}
			tj := tableTimerJSON{Table: t.No, DurationMs: draft.DuelTableTime.Milliseconds()}
			if t.Start != nil {
				started, err := time.Parse(time.RFC3339, *t.Start)
				if err != nil {
					return err
				}
				tj.Running, tj.ElapsedMs = true, max(0, now.Sub(started).Milliseconds())
			}
			tables = append(tables, tj)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, timerJSON{MatchID: id, DurationMs: draft.DuelTableTime.Milliseconds(), ServerNow: now.UTC().Format(timerStamp), Tables: &tables})
	return nil
}

// duelRound is the round being played: the latest with a running table, so
// that a corrected earlier game doesn't bring its round back, or else the
// first with an open one.
func duelRound(tables []draft.DuelTableJSON) int {
	round := 0
	for _, t := range tables {
		if !t.Done && (t.Start != nil || round == 0) {
			round = t.Round
		}
	}
	return round
}

func (a *API) matchTimer(w http.ResponseWriter, r *http.Request) error {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return errRoomNotFound
	}
	format, err := a.store.MatchCompetitionFormat(r.Context(), id)
	if errors.Is(err, store.ErrUnknownMatch) {
		return errRoomNotFound
	}
	if err != nil {
		return err
	}
	if format == league.FormatDACH2027 {
		return a.writeDuelTimers(w, r, id)
	}
	t, err := a.store.MatchTimer(r.Context(), id)
	if errors.Is(err, store.ErrNoMatch) {
		return errRoomNotFound
	}
	if err != nil {
		return err
	}
	a.writeTimer(w, id, t)
	return nil
}

func (a *API) roomTimer(w http.ResponseWriter, r *http.Request) error {
	rm, err := a.pathRoom(r)
	if err != nil {
		return err
	}
	acc, actor, err := a.requestActor(r, rm)
	if err != nil {
		return err
	}
	if acc == nil {
		return Unauthorized("Bitte melde dich an.")
	}
	if actor.Role != draft.RoleJudge && actor.Role != draft.RoleAdmin {
		return Forbidden("Den Timer bedient der Judge des Matches.")
	}
	var req struct {
		Action string `json:"action"`
		Table  *int   `json:"table"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	switch req.Action {
	case "start", "pause", "resume", "reset":
	default:
		return BadRequest("Der Timer kennt nur Starten, Anhalten, Fortsetzen und Zurücksetzen.").On("action")
	}
	if req.Table != nil {
		view, err := a.projectRoom(rm, actor.Viewer)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(view.Tables, func(t draft.TableJSON) bool { return t.No == *req.Table }) {
			return BadRequest("Diesen Tisch gibt es in dem Match (noch) nicht.").On("table")
		}
	}
	if rm.Match.HasResult && (req.Action == "start" || req.Action == "resume") {
		return Conflict("Das Match ist beendet; der Timer läuft nicht mehr.")
	}
	t, err := a.store.TimerCommand(r.Context(), rm.Match.ID, req.Action, req.Table, &acc.ID, a.now())
	if errors.Is(err, store.ErrTimerState) {
		return Conflict("Das geht gerade nicht: Der Timer läuft schon oder wurde noch nicht gestartet.")
	}
	if err != nil {
		return err
	}
	a.writeTimer(w, rm.Match.ID, t)
	return nil
}
