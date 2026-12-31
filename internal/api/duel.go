package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"inkwell/internal/draft"
	"inkwell/internal/store"
)

// The 2027 duel room (/api/duel/{id}) of a match pinned to dach2027. Like the
// legacy room every answer is the caller's draft.DuelView (draft.ProjectDuel),
// so nothing hidden from them is sent: opposing lineups before the reveal,
// lists before publication. Decks of a duel are read nowhere else until its
// result is published (store.PublicDecks).

var (
	errNotDuelRoom = &Error{Status: http.StatusConflict, Code: "legacy_room",
		Message: "Dieses Spiel wird nach dem alten Regelwerk gespielt und hat den alten Raum."}
	errDuelUnavailable = &Error{Status: http.StatusServiceUnavailable, Code: "duel_unavailable",
		Message: "Die Kader für das Format 2027 sind noch nicht eingerichtet. Der Raum öffnet, sobald sie es sind."}
)

func (a *API) routeDuel() {
	a.mux.Handle("GET /api/duel/{id}", handlerFunc(a.duelGet))
	a.mux.Handle("POST /api/duel/{id}", a.mutation(a.duelPost))
	a.mux.Handle("GET /api/duel/{id}/events", handlerFunc(a.duelEvents))
	a.mux.Handle("GET /api/duel/{id}/options", handlerFunc(a.duelOptions))
}

func pathMatchID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, errRoomNotFound
	}
	return id, nil
}

func (a *API) duelWho(r *http.Request) (*store.Account, store.DuelWho, error) {
	acc, err := a.account(r)
	if err != nil || acc == nil {
		return nil, store.DuelWho{}, err
	}
	return acc, store.DuelWho{Account: &acc.ID, Admin: acc.HasRole("admin"), Judge: acc.HasRole("judge")}, nil
}

// pathDuel loads the duel and who the caller is in it.
func (a *API) pathDuel(r *http.Request) (draft.DuelRoom, draft.DuelActor, error) {
	id, err := pathMatchID(r)
	if err != nil {
		return draft.DuelRoom{}, draft.DuelActor{}, err
	}
	ctx := r.Context()
	dr, err := a.store.DuelRoom(ctx, id, a.now())
	if err != nil {
		return dr, draft.DuelActor{}, duelError(err)
	}
	_, who, err := a.duelWho(r)
	if err != nil {
		return dr, draft.DuelActor{}, err
	}
	actor, err := a.store.DuelActor(ctx, dr, who, a.now())
	return dr, actor, err
}

func (a *API) projectDuel(dr draft.DuelRoom, actor draft.DuelActor) (draft.DuelView, error) {
	now := a.now()
	st, err := draft.ReplayDuel(dr, now)
	if err != nil {
		return draft.DuelView{}, err
	}
	return draft.ProjectDuel(dr, st, actor, now), nil
}

func (a *API) writeDuel(w http.ResponseWriter, dr draft.DuelRoom, actor draft.DuelActor) error {
	view, err := a.projectDuel(dr, actor)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, view)
	return nil
}

func (a *API) duelGet(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	dr, actor, err := a.pathDuel(r)
	if err != nil {
		return err
	}
	return a.writeDuel(w, dr, actor)
}

// duelCommandJSON is draft.DuelCommand as the client sends it.
type duelCommandJSON struct {
	Type       string              `json:"type"`
	Team       string              `json:"team"`
	Lineup     []draft.LineupEntry `json:"lineup"`
	Player     int64               `json:"player"`
	Table      int                 `json:"table"`
	Game       int                 `json:"game"`
	Winner     string              `json:"winner"`
	OnPlay     string              `json:"onPlay"`
	Value      int                 `json:"value"`
	Revision   int64               `json:"revision"`
	Note       string              `json:"note"`
	Escalation int64               `json:"escalation"`
}

// An admin's reason for confirming for a team may be longer (store.ErrConfirmReason);
// either fits the 16 KiB a mutation's body may have, even all escaped.
const (
	maxDuelNote    = 500
	maxDuelConfirm = 1000
)

func (a *API) duelPost(w http.ResponseWriter, r *http.Request) error {
	id, err := pathMatchID(r)
	if err != nil {
		return err
	}
	acc, who, err := a.duelWho(r)
	if err != nil {
		return err
	}
	if acc == nil {
		return Unauthorized("Bitte melde dich an.")
	}
	var req duelCommandJSON
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return BadRequest("Die Anfrage ist zu groß.")
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return BadRequest("Die Anfrage ist kein gültiges JSON.")
	}
	if strings.TrimSpace(req.Type) == "" {
		return BadRequest("Unbekannte Aktion.").On("type")
	}
	maxNote := maxDuelNote
	if req.Type == draft.ActConfirm {
		maxNote = maxDuelConfirm
	}
	if utf8.RuneCountInString(req.Note) > maxNote {
		return BadRequest("Die Notiz ist zu lang (höchstens " + strconv.Itoa(maxNote) + " Zeichen).").On("note")
	}
	cmd := draft.DuelCommand{Type: req.Type, Team: req.Team, Lineup: req.Lineup, Player: req.Player, Table: req.Table,
		Game: req.Game, Winner: req.Winner, OnPlay: req.OnPlay, Value: req.Value, Revision: req.Revision, Note: req.Note,
		Escalation: req.Escalation}
	ctx := r.Context()
	done, err := a.store.DuelCommand(ctx, id, cmd, who, a.now())
	if err != nil {
		return duelError(err)
	}
	a.hub.Notify(id)
	if cmd.Type == draft.ActEscalate || done.Published != nil && done.Published.Changed {
		a.kickNotify()
	}
	actor, err := a.store.DuelActor(ctx, done.Room, who, a.now())
	if err != nil {
		return err
	}
	return a.writeDuel(w, done.Room, actor)
}

type duelOptionDeckJSON struct {
	ID    int64  `json:"id"`
	Inks  string `json:"inks"`
	Legal bool   `json:"legal"`
}

type duelOptionJSON struct {
	ID       int64                `json:"id"`
	Slug     string               `json:"slug"`
	Name     string               `json:"name"`
	Eligible bool                 `json:"eligible"`
	Decks    []duelOptionDeckJSON `json:"decks"`
}

var duelOptionActs = []string{draft.ActLineup, draft.ActSeat, draft.ActCaptain}

// duelOptions are the players and decks behind the ids lineup, seat and
// captain take: for a team member their own side only (the other
// side is []), for an admin both. Ineligible players and illegal decks are
// listed, marked, so the form can say why.
func (a *API) duelOptions(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	dr, actor, err := a.pathDuel(r)
	if err != nil {
		return err
	}
	now := a.now()
	st, err := draft.ReplayDuel(dr, now)
	if err != nil {
		return err
	}
	can := st.Can(actor, now)
	if actor.Role != draft.RoleAdmin && actor.Role != draft.RoleTeam || !hasAny(can, duelOptionActs) {
		return Forbidden("Aufstellungen und Sitzplätze wählen die Teams.")
	}
	sides := []string{draft.SideA, draft.SideB}
	if actor.Role == draft.RoleTeam {
		sides = []string{actor.Side}
	}
	all, err := a.store.DuelSidesOptions(r.Context(), dr.Match.ID, sides, now)
	if err != nil {
		return duelError(err)
	}
	out := map[string][]duelOptionJSON{draft.SideA: {}, draft.SideB: {}}
	for _, side := range sides {
		for _, o := range all[side] {
			oj := duelOptionJSON{ID: o.ID, Slug: o.Slug, Name: o.Name, Eligible: o.Eligible, Decks: []duelOptionDeckJSON{}}
			for _, d := range o.Decks {
				oj.Decks = append(oj.Decks, duelOptionDeckJSON{d.ID, d.Inks, d.Legal})
			}
			out[side] = append(out[side], oj)
		}
	}
	writeJSON(w, out)
	return nil
}

func hasAny(have, want []string) bool {
	for _, w := range want {
		for _, h := range have {
			if h == w {
				return true
			}
		}
	}
	return false
}

// duelEvents streams the caller's DuelView on every change (event "state",
// id = the room's last seq). Every stream starts with the state of the room
// it loaded itself, and reloads the room and who the caller is now and then:
// a deputy whose grant lapses stops seeing their side's lineup, and a roster
// change that wrote no event still reaches the streams. The first call for a
// judge and a reset change who a judge is at once.
func (a *API) duelEvents(w http.ResponseWriter, r *http.Request) error {
	dr, actor, err := a.pathDuel(r)
	if err != nil {
		return err
	}
	st, err := draft.ReplayDuel(dr, a.now())
	if err != nil {
		return err
	}
	id := dr.Match.ID
	sub, err := a.hub.subscribe(id, clientIP(r))
	if err != nil {
		return &Error{Status: http.StatusServiceUnavailable, Code: "busy", Message: "Gerade schauen zu viele zu. Bitte versuch es gleich noch einmal."}
	}
	defer a.hub.unsubscribe(id, sub)

	rc := http.NewResponseController(w)
	deadline := func() { _ = rc.SetWriteDeadline(time.Now().Add(sseWriteTimeout)) }
	deadline()
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	sentGen, sentSeq := int64(-1), int64(-1)
	called := dr.JudgeCalled()
	send := func(snap *roomSnap, gen int64) error {
		// The hub may still hold an older room than the one this stream loaded.
		if snap.seq < sentSeq {
			return nil
		}
		sentGen, sentSeq = gen, snap.seq
		// The actor was worked out for a room with or without a call.
		if calls := len(snap.duel.state.Escalations) > 0; calls != called && actor.Account != 0 {
			_, who, err := a.duelWho(r)
			if err != nil {
				return err
			}
			if actor, err = a.store.DuelActor(r.Context(), snap.duel.room, who, a.now()); err != nil {
				return err
			}
			called = calls
		}
		deadline()
		view := draft.ProjectDuel(snap.duel.room, snap.duel.state, actor, a.now())
		if err := writeSSE(w, "state", strconv.FormatInt(snap.seq, 10), view); err != nil {
			return err
		}
		return rc.Flush()
	}
	sendFresh := func(dr draft.DuelRoom, st draft.DuelState) error {
		snap, gen := a.hub.offer(id, &roomSnap{duel: &duelSnap{dr, st}, seq: st.Seq})
		sentSeq = -1
		return send(snap, gen)
	}
	sendState := func() error {
		snap := a.hub.snapshot(id)
		if snap == nil || snap.duel == nil || snap.gen == sentGen {
			return nil
		}
		return send(snap, snap.gen)
	}
	if err := sendFresh(dr, st); err != nil {
		return nil
	}
	ping := time.NewTicker(ssePing)
	defer ping.Stop()
	recheck := time.NewTicker(sseViewerCheck)
	defer recheck.Stop()
	for {
		var err error
		select {
		case <-r.Context().Done():
			return nil
		case <-a.hub.done:
			return nil
		case <-sub.gone:
			return nil
		case <-sub.wake:
			err = sendState()
		case <-sub.chat:
		case <-ping.C:
			deadline()
			if _, err = io.WriteString(w, ": ping\n\n"); err == nil {
				err = rc.Flush()
			}
		case <-recheck.C:
			if dr, actor, err = a.pathDuel(r); err != nil {
				return nil
			}
			called = dr.JudgeCalled()
			if st, err = draft.ReplayDuel(dr, a.now()); err != nil {
				return nil
			}
			err = sendFresh(dr, st)
		}
		if err != nil {
			return nil
		}
	}
}

func duelError(err error) error {
	var refusal *store.DuelRefusal
	switch {
	case errors.Is(err, store.ErrNoRoom):
		return errRoomNotFound
	case errors.Is(err, store.ErrNotDuel):
		return errNotDuelRoom
	case errors.Is(err, store.ErrDuelRosterUnavailable):
		return errDuelUnavailable
	case errors.Is(err, store.ErrDuelPublished):
		return Conflict("Das Ergebnis ist veröffentlicht. Öffne es erst wieder, dann kann der Raum zurückgesetzt werden.")
	case errors.Is(err, store.ErrDachCorrected):
		return Conflict("Die Ligaleitung hat das Ergebnis korrigiert. Erst wenn sie es wieder öffnet, kann der Raum ein neues veröffentlichen.")
	case errors.Is(err, store.ErrDachStaleRevision), errors.Is(err, store.ErrDachRevisionClash):
		return Conflict("Dieser Ergebnisstand ist schon veröffentlicht oder überholt. Lade den Raum neu.")
	case errors.Is(err, store.ErrInvalidDachResult), errors.Is(err, store.ErrDachUnconfirmed), errors.Is(err, store.ErrDachDeciderStage):
		return &Error{Status: http.StatusConflict, Code: "invalid_result",
			Message: "Das Ergebnis lässt sich so nicht veröffentlichen. Die Ligaleitung prüft es.", Details: err.Error()}
	case errors.As(err, &refusal):
		return duelRefusal(refusal.Err)
	}
	return err
}

func duelRefusal(err error) error {
	switch {
	case errors.Is(err, draft.ErrForbidden):
		return Forbidden("Das darfst du in diesem Raum nicht.")
	case errors.Is(err, draft.ErrCorrected):
		return Conflict("Die Ligaleitung hat das Ergebnis korrigiert. Der Raum ist gesperrt, bis sie es wieder öffnet.")
	case errors.Is(err, draft.ErrPhase):
		return Conflict("Das geht in dieser Phase des Raums nicht.")
	case errors.Is(err, draft.ErrCommand), errors.Is(err, draft.ErrPayload):
		return BadRequest("Unbekannte Aktion.").On("type")
	case errors.Is(err, draft.ErrTeam):
		return BadRequest("Wähle das Team, für das du handelst.").On("team")
	case errors.Is(err, draft.ErrOpened):
		return Conflict("Der Raum ist schon offen.")
	case errors.Is(err, draft.ErrUnchanged):
		return Conflict("Das ist schon so eingetragen.")
	case errors.Is(err, draft.ErrSameConfirmer):
		return Conflict("Du hast bereits für das andere Team bestätigt. Eine andere Person muss dieses Ergebnis bestätigen.")
	case errors.Is(err, store.ErrConfirmReason):
		return BadRequest("Begründe die Bestätigung für das Team mit höchstens 1000 Zeichen.").On("note")
	case errors.Is(err, draft.ErrReason):
		return BadRequest("Gib eine Notiz an (höchstens 500 Zeichen).").On("note")
	case errors.Is(err, draft.ErrLineup):
		return BadRequest("Eine Aufstellung sind vier verschiedene spielberechtigte Spieler, jeder mit seinem eigenen vollständigen, legalen Deck.").On("lineup")
	case errors.Is(err, draft.ErrLocked):
		return Conflict("Die Aufstellungen sind gesperrt (ab 60 Minuten vor Beginn).")
	case errors.Is(err, draft.ErrBlocked):
		return Conflict("Beide Teams brauchen erst eine Aufstellung und den Check-in.")
	case errors.Is(err, draft.ErrRolled):
		return Conflict("Dein Team hat in dieser Runde schon gewürfelt.")
	case errors.Is(err, draft.ErrSeatTurn):
		return Conflict("Gerade setzt das andere Team.")
	case errors.Is(err, draft.ErrPlayer):
		return BadRequest("Dieser Spieler kann diesen Platz nicht einnehmen.").On("player")
	case errors.Is(err, draft.ErrTable):
		return BadRequest("Diesen Tisch gibt es nicht.").On("table")
	case errors.Is(err, draft.ErrStarted):
		return Conflict("Der Tisch hat schon begonnen.")
	case errors.Is(err, draft.ErrNotReady):
		return Conflict("Der Tisch kann noch nicht beginnen.")
	case errors.Is(err, draft.ErrGame):
		return BadRequest("Dieses Spiel kann jetzt nicht eingetragen werden.").On("game")
	case errors.Is(err, draft.ErrWinner):
		return BadRequest("Wähle a oder b.").On("winner")
	case errors.Is(err, draft.ErrChoice):
		return Conflict("Erst wählt der Verlierer des letzten Spiels, wer beginnt.")
	case errors.Is(err, draft.ErrTooEarly):
		return Conflict("Die Zusatzzüge beginnen erst nach den 60 Minuten des Tisches.")
	case errors.Is(err, draft.ErrExtraTurns):
		return Conflict("Unentschieden ist ein Tisch erst nach allen fünf Zusatzzügen.")
	case errors.Is(err, draft.ErrRevision):
		return Conflict("Dieser Ergebnisstand ist nicht mehr aktuell. Lade den Raum neu.").On("revision")
	case errors.Is(err, draft.ErrDisputed):
		return Conflict("Das Ergebnis ist angefochten. Die Ligaleitung klärt es.")
	case errors.Is(err, draft.ErrTaken):
		return Conflict("Um diese Meldung kümmert sich schon jemand.").On("escalation")
	case errors.Is(err, draft.ErrEscalation):
		return Conflict("Diese Meldung gibt es nicht oder sie ist schon geschlossen.").On("escalation")
	case errors.Is(err, draft.ErrPolicy):
		return Conflict("Diesen Fall hat die Liga nicht geregelt. Die Ligaleitung entscheidet.")
	case errors.Is(err, draft.ErrNoShowLater):
		return Conflict("Ein Nichtantreten wird nur eingetragen, bevor ein Tisch beginnt.")
	case errors.Is(err, draft.ErrNoShow):
		return Conflict("Es ist kein Nichtantreten eingetragen.")
	case errors.Is(err, draft.ErrConcession):
		return Conflict("Aufgeben kann nur ein Spieler, der an den Tischen 1–4 sitzt und dessen Bo3 noch läuft.").On("table")
	case errors.Is(err, draft.ErrConceded):
		return Conflict("Dieser Tisch ist aufgegeben. Nimm die Aufgabe erst zurück.").On("table")
	case errors.Is(err, draft.ErrNotConceded):
		return Conflict("An diesem Tisch hat niemand aufgegeben.").On("table")
	case errors.Is(err, draft.ErrDeciderOpen):
		return Conflict("Die Kapitäne sind benannt. Die Tische 1–4 ändert jetzt nur die Ligaleitung.")
	}
	return Conflict("Das geht in diesem Raum gerade nicht.")
}
