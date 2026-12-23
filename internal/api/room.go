package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"inkwell/internal/decks"
	"inkwell/internal/draft"
	"inkwell/internal/league"
	"inkwell/internal/store"
)

// The live draft room (/api/room/{id}/*, Phase 4): anyone may watch, the
// two teams' managers, the match's judge and admins act. Every answer is
// the View for the caller (draft.Project), so nothing hidden from them is
// ever sent.

const (
	ssePing         = 25 * time.Second
	sseWriteTimeout = 10 * time.Second
)

var sseViewerCheck = 5 * time.Minute

func (a *API) routeRoom() {
	room := "/api/room/{id}"
	a.mux.Handle("GET "+room, handlerFunc(a.roomGet))
	a.mux.Handle("GET "+room+"/events", handlerFunc(a.roomEvents))
	a.mux.Handle("POST "+room+"/open", a.roomMutation(func(r *http.Request, _ draft.Room) (draft.Command, error) {
		return draft.Command{Type: draft.ActOpen}, nil
	}))
	a.mux.Handle("POST "+room+"/decks/{deck}/approve", a.roomMutation(func(r *http.Request, _ draft.Room) (draft.Command, error) {
		deck, err := pathDeck(r)
		return draft.Command{Type: draft.ActApprove, Deck: deck}, err
	}))
	a.mux.Handle("POST "+room+"/decks/{deck}/reject", a.roomMutation(func(r *http.Request, _ draft.Room) (draft.Command, error) {
		var req struct {
			Reason string `json:"reason"`
		}
		deck, err := pathDeck(r)
		if err == nil {
			err = decodeOptional(r, &req)
		}
		return draft.Command{Type: draft.ActReject, Deck: deck, Reason: req.Reason}, err
	}))
	a.mux.Handle("GET "+room+"/decks/{deck}", handlerFunc(a.roomDeck))
	a.mux.Handle("POST "+room+"/decks/{deck}/correct", a.mutationUpTo(64<<10, a.roomCorrectDeck))
	a.mux.Handle("GET "+room+"/decks/{deck}/pdf", handlerFunc(a.roomDeckPDF))
	a.mux.Handle("POST "+room+"/override", a.roomMutation(func(r *http.Request, _ draft.Room) (draft.Command, error) {
		var req struct {
			Note string `json:"note"`
		}
		err := decodeOptional(r, &req)
		return draft.Command{Type: draft.ActOverride, Note: req.Note}, err
	}))
	a.mux.Handle("POST "+room+"/roll", a.roomMutation(func(r *http.Request, _ draft.Room) (draft.Command, error) {
		var req struct {
			Team string `json:"team"`
		}
		err := decodeOptional(r, &req)
		return draft.Command{Type: draft.ActRoll, Team: req.Team}, err
	}))
	a.mux.Handle("POST "+room+"/pick", a.roomMutation(func(r *http.Request, _ draft.Room) (draft.Command, error) {
		var req struct {
			Round string `json:"round"`
			Deck  int64  `json:"deck"`
			Table int    `json:"table"`
			Team  string `json:"team"`
		}
		err := decodeOptional(r, &req)
		return draft.Command{Type: draft.ActPick, Round: req.Round, Deck: req.Deck, Table: req.Table, Team: req.Team}, err
	}))
	a.mux.Handle("POST "+room+"/games", a.roomMutation(func(r *http.Request, _ draft.Room) (draft.Command, error) {
		var req struct {
			Table    int    `json:"table"`
			Game     int    `json:"game"`
			Winner   string `json:"winner"`
			Overtime bool   `json:"overtime"`
		}
		err := decodeOptional(r, &req)
		return draft.Command{Type: draft.ActGame, Table: req.Table, Game: req.Game, Winner: req.Winner, Overtime: req.Overtime}, err
	}))
	a.mux.Handle("POST "+room+"/games/void", a.roomMutation(func(r *http.Request, _ draft.Room) (draft.Command, error) {
		var req struct {
			Table int `json:"table"`
			Game  int `json:"game"`
		}
		err := decodeOptional(r, &req)
		return draft.Command{Type: draft.ActVoid, Table: req.Table, Game: req.Game}, err
	}))
	a.mux.Handle("POST "+room+"/tables/{no}/end", a.roomMutation(func(r *http.Request, _ draft.Room) (draft.Command, error) {
		no, err := strconv.Atoi(r.PathValue("no"))
		if err != nil {
			return draft.Command{}, BadRequest("Diesen Tisch gibt es nicht.").On("table")
		}
		return draft.Command{Type: draft.ActTableEnd, Table: no}, nil
	}))
	a.mux.Handle("POST "+room+"/finish", a.roomMutation(func(r *http.Request, _ draft.Room) (draft.Command, error) {
		var req struct {
			Award string `json:"award"`
		}
		if err := decodeOptional(r, &req); err != nil {
			return draft.Command{}, err
		}
		if req.Award != "" {
			return draft.Command{Type: draft.ActAward, Team: req.Award}, nil
		}
		return draft.Command{Type: draft.ActFinish}, nil
	}))
	a.mux.Handle("POST "+room+"/reset", a.mutation(a.roomReset))
	a.mux.Handle("GET "+room+"/chat", handlerFunc(a.roomChat))
	a.mux.Handle("POST "+room+"/chat", a.mutation(a.roomPostChat))
	a.mux.Handle("POST "+room+"/chat/{message}/delete", a.mutation(a.roomDeleteChat))
	a.mux.Handle("GET "+room+"/warnings", handlerFunc(a.roomWarningForm))
	a.mux.Handle("POST "+room+"/warnings", a.roomMutation(func(r *http.Request, _ draft.Room) (draft.Command, error) {
		var req struct {
			Team     string `json:"team"`
			Player   *int64 `json:"player"`
			Category int64  `json:"category"`
			Note     string `json:"note"`
		}
		if err := decodeOptional(r, &req); err != nil {
			return draft.Command{}, err
		}
		if utf8.RuneCountInString(req.Note) > maxWarningNote {
			return draft.Command{}, BadRequest("Die Notiz ist zu lang (höchstens " + strconv.Itoa(maxWarningNote) + " Zeichen).").On("note")
		}
		return draft.Command{Type: draft.ActWarn, Team: req.Team, Player: req.Player, Category: req.Category, Note: req.Note}, nil
	}))
}

var (
	errRoomNotFound = NotFound("Kein solches Spiel.")
	errRoomDeck     = NotFound("Kein solches Deck.")
	// A dach2027 match has its duel room at /api/duel/{id}, never this one.
	errNotLegacyRoom = &Error{Status: http.StatusConflict, Code: "duel_room",
		Message: "Dieses Spiel wird im Format 2027 gespielt und hat einen eigenen Raum."}
)

// decodeOptional is decodeBody that also takes an empty body.
func decodeOptional(r *http.Request, v any) error {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return BadRequest("Die Anfrage ist zu groß.")
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return nil
	}
	if err := json.Unmarshal(body, v); err != nil {
		return BadRequest("Die Anfrage ist kein gültiges JSON.")
	}
	return nil
}

func pathDeck(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("deck"), 10, 64)
	if err != nil {
		return 0, errRoomDeck
	}
	return id, nil
}

func (a *API) pathRoom(r *http.Request) (draft.Room, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return draft.Room{}, errRoomNotFound
	}
	rm, err := a.store.Room(r.Context(), id)
	if errors.Is(err, store.ErrNoRoom) {
		return rm, errRoomNotFound
	}
	return rm, err
}

// roomActor is who acc is in the room: an admin, the match's judge, a
// manager of one of its teams, or a spectator (also when logged out).
func (a *API) roomActor(ctx context.Context, acc *store.Account, rm draft.Room) (draft.Actor, error) {
	if acc == nil {
		return draft.Actor{Viewer: draft.Viewer{Role: draft.RoleSpectator}}, nil
	}
	actor := draft.Actor{Account: acc.ID, Viewer: draft.Viewer{Role: draft.RoleSpectator}}
	switch {
	case acc.HasRole("admin"):
		actor.Role = draft.RoleAdmin
		return actor, nil
	case acc.HasRole("judge") && rm.Match.JudgeID != nil && *rm.Match.JudgeID == acc.ID:
		actor.Role = draft.RoleJudge
		return actor, nil
	}
	for _, side := range []struct {
		team int64
		name string
	}{{rm.Match.TeamA, draft.SideA}, {rm.Match.TeamB, draft.SideB}} {
		ok, err := a.store.ManagesTeam(ctx, acc.ID, side.team)
		if err != nil {
			return actor, err
		}
		if ok {
			actor.Role, actor.Side = draft.RoleTeam, side.name
			return actor, nil
		}
	}
	return actor, nil
}

func (a *API) requestActor(r *http.Request, rm draft.Room) (*store.Account, draft.Actor, error) {
	acc, err := a.account(r)
	if err != nil {
		return nil, draft.Actor{}, err
	}
	actor, err := a.roomActor(r.Context(), acc, rm)
	return acc, actor, err
}

func (a *API) projectRoom(rm draft.Room, v draft.Viewer) (draft.View, error) {
	now := a.now()
	st, err := draft.Replay(rm, now)
	if err != nil {
		return draft.View{}, roomError(err)
	}
	return draft.Project(rm, st, v, now), nil
}

func (a *API) writeRoom(w http.ResponseWriter, rm draft.Room, v draft.Viewer) error {
	view, err := a.projectRoom(rm, v)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, view)
	return nil
}

func (a *API) roomGet(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	rm, err := a.pathRoom(r)
	if err != nil {
		return err
	}
	_, actor, err := a.requestActor(r, rm)
	if err != nil {
		return err
	}
	return a.writeRoom(w, rm, actor.Viewer)
}

func roomError(err error) error {
	var re *store.ResultError
	switch {
	case errors.Is(err, draft.ErrFormat):
		return errNotLegacyRoom
	case errors.Is(err, draft.ErrForbidden):
		return Forbidden("Das darfst du in diesem Raum nicht.")
	case errors.Is(err, draft.ErrPhase):
		return Conflict("Das geht in dieser Phase des Raums nicht.")
	case errors.Is(err, draft.ErrCommand), errors.Is(err, draft.ErrPayload):
		return BadRequest("Unbekannte Aktion.")
	case errors.Is(err, draft.ErrTeam):
		return BadRequest("Wähle das Team, für das du handelst.").On("team")
	case errors.Is(err, draft.ErrOpened):
		return Conflict("Der Raum ist schon offen.")
	case errors.Is(err, draft.ErrDeck):
		return BadRequest("Dieses Deck gehört nicht zu diesem Team oder ist nicht freigegeben.").On("deck")
	case errors.Is(err, draft.ErrUnchanged):
		return Conflict("Das ist schon so eingetragen.")
	case errors.Is(err, draft.ErrReason):
		return BadRequest("Gib einen Grund an (höchstens 500 Zeichen).").On("reason")
	case errors.Is(err, draft.ErrOverride):
		return Conflict("Für die Freigabe braucht jedes Team drei Decks. Ein fehlendes Deck wird über die Ergebnisse gewertet.")
	case errors.Is(err, draft.ErrOverridden):
		return Conflict("Die Auslosung ist schon freigegeben.")
	case errors.Is(err, draft.ErrRolled):
		return Conflict("Dein Team hat in dieser Runde schon gewürfelt.")
	case errors.Is(err, draft.ErrRound):
		return Conflict("Gerade wird ein anderes Deck gewählt.").On("round")
	case errors.Is(err, draft.ErrSameDeck):
		return BadRequest("Dieses Deck spielt schon als Startdeck.").On("deck")
	case errors.Is(err, draft.ErrTable):
		return BadRequest("Diesen Tisch gibt es nicht.").On("table")
	case errors.Is(err, draft.ErrGame):
		return BadRequest("Dieses Spiel kann jetzt nicht eingetragen werden.").On("game")
	case errors.Is(err, draft.ErrReported):
		return Conflict("Dieses Spiel ist schon eingetragen. Korrigieren kann der Judge.")
	case errors.Is(err, draft.ErrWinner):
		return BadRequest("Sieger ist a, b oder draw, ein Unentschieden nur nach der Overtime.").On("winner")
	case errors.Is(err, draft.ErrTableEnd):
		return Conflict("Ein Tisch endet nach einem Spiel nur, wenn es in die Overtime ging.")
	case errors.Is(err, draft.ErrStopped):
		return Conflict("Die Ligaleitung hat das Live-Spiel angehalten. Eingetragen werden kann erst wieder, wenn es live ist.")
	case errors.Is(err, draft.ErrAward):
		return Conflict("Gewertet wird nur ein K.-o.-Spiel, das nach dem letzten Entscheidungstisch noch unentschieden steht; sonst einfach abschließen.").On("award")
	case errors.Is(err, store.ErrPublishedIncomplete):
		return Conflict("Das Ergebnis ist veröffentlicht und muss vollständig bleiben. Ändere es in den Ergebnissen.")
	case errors.Is(err, draft.ErrDeciderOpen):
		return Conflict("Ein späterer Entscheidungstisch läuft schon. Das ändert nur ein Zurücksetzen.")
	case errors.Is(err, store.ErrNoWarningCategory):
		return BadRequest("Unbekannte Kategorie.").On("category")
	case errors.Is(err, store.ErrCategoryInactive):
		return BadRequest("Diese Kategorie ist nicht mehr aktiv.").On("category")
	case errors.Is(err, store.ErrNotOnTeam):
		return BadRequest("Diese Person steht nicht im Kader des Teams.").On("player")
	case errors.Is(err, store.ErrNoRoom):
		return errRoomNotFound
	case errors.As(err, &re):
		return &Error{Status: http.StatusConflict, Code: "invalid_result", Field: re.Field,
			Message: "Das Ergebnis passt nicht zu den Regeln (" + re.Rule + ").", Details: re.Rule}
	}
	return err
}

// roomMutation runs the command build makes from the request and answers
// with the caller's View.
func (a *API) roomMutation(build func(r *http.Request, rm draft.Room) (draft.Command, error)) http.Handler {
	return a.mutation(func(w http.ResponseWriter, r *http.Request) error {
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
		cmd, err := build(r, rm)
		if err != nil {
			return err
		}
		rm, err = a.store.RoomCommand(r.Context(), rm.Match.ID, cmd, actor, a.now())
		if err != nil {
			return roomError(err)
		}
		a.hub.Notify(rm.Match.ID)
		if rm.Match.HasResult {
			a.kickNotify()
			if err := a.store.StopTimer(r.Context(), rm.Match.ID, &acc.ID, a.now()); err != nil {
				return err
			}
		}
		return a.writeRoom(w, rm, actor.Viewer)
	})
}

func (a *API) roomReset(w http.ResponseWriter, r *http.Request) error {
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
	if actor.Role != draft.RoleAdmin {
		return roomError(draft.ErrForbidden)
	}
	if rm.Match.Format != "" {
		return errNotLegacyRoom
	}
	if err := a.store.ResetResult(r.Context(), rm.Match.ID, &acc.ID); err != nil {
		return resultError(err)
	}
	if err := a.store.ClearTimer(r.Context(), rm.Match.ID); err != nil {
		return err
	}
	a.hub.Notify(rm.Match.ID)
	if rm, err = a.store.Room(r.Context(), rm.Match.ID); err != nil {
		return err
	}
	return a.writeRoom(w, rm, actor.Viewer)
}

type roomDeckJSON struct {
	ID     int64          `json:"id"`
	Slot   int            `json:"slot"`
	Team   string         `json:"team"`
	Player deckPlayerJSON `json:"player"`
	Ink    string         `json:"ink"`
	Inks   []string       `json:"inks"`
	Status string         `json:"status"`
	Reason *string        `json:"reason"`
	Late   bool           `json:"late"`
	List   string         `json:"list"`
	PdfURL string         `json:"pdfUrl"`
}

// readableDeck is a deck whose full list the caller may read: their own
// team's, or any for the judge from the lists' deadline and for admins.
func (a *API) readableDeck(r *http.Request) (draft.Room, draft.State, draft.Deck, error) {
	rm, err := a.pathRoom(r)
	if err != nil {
		return rm, draft.State{}, draft.Deck{}, err
	}
	id, err := pathDeck(r)
	if err != nil {
		return rm, draft.State{}, draft.Deck{}, err
	}
	_, actor, err := a.requestActor(r, rm)
	if err != nil {
		return rm, draft.State{}, draft.Deck{}, err
	}
	now := a.now()
	st, err := draft.Replay(rm, now)
	if err != nil {
		return rm, st, draft.Deck{}, roomError(err)
	}
	for _, d := range rm.Decks {
		if d.ID != id {
			continue
		}
		side := st.DeckSide(d.ID)
		listsDue := st.Opened || (rm.Match.ScheduledAt != nil && !now.Before(rm.Match.ScheduledAt.Add(-draft.ListsBefore)))
		switch {
		case actor.Role == draft.RoleAdmin,
			actor.Role == draft.RoleJudge && listsDue,
			actor.Role == draft.RoleTeam && actor.Side == side:
			return rm, st, d, nil
		}
	}
	return rm, st, draft.Deck{}, errRoomDeck
}

func roomDeckPDFPath(match, deck int64) string {
	return fmt.Sprintf("/api/room/%d/decks/%d/pdf", match, deck)
}

func (a *API) roomDeck(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	rm, st, d, err := a.readableDeck(r)
	if err != nil {
		return err
	}
	rev := st.Review(d.ID)
	writeJSON(w, roomDeckJSON{ID: d.ID, Slot: d.Slot, Team: st.DeckSide(d.ID), Player: deckPlayerJSON{d.PlayerID, d.PlayerSlug, d.Player},
		Ink: d.Inks, Inks: league.Inks(d.Inks), Status: rev.Status, Reason: rev.Reason, Late: st.Late(d), List: d.List,
		PdfURL: roomDeckPDFPath(rm.Match.ID, d.ID)})
	return nil
}

// problemText is a deck problem as the judge reads it in an error message.
func problemText(p decks.Problem) string {
	switch p.Code {
	case "unknown_card":
		return "unbekannte Karte: " + p.Card
	case "too_few":
		return "nur " + strconv.Itoa(p.Count) + " Karten"
	case "too_many_copies":
		text := strconv.Itoa(p.Count) + "× " + p.Card
		if p.Limit > 0 {
			text += " (höchstens " + strconv.Itoa(p.Limit) + " erlaubt)"
		}
		return text
	case "inks":
		return strconv.Itoa(p.Count) + " Tintenfarben"
	case "not_legal":
		return "nicht im Format: " + p.Card
	case "not_released":
		return "erst ab einem späteren Set legal: " + p.Card
	case "banned":
		return "gebannt: " + p.Card
	case "no_cutoff":
		return "für dieses Spiel steht nicht fest, welches Set gilt"
	}
	return p.Code
}

// roomCorrectDeck lets the match's judge (from the lists' deadline) or an
// admin correct a deck's list during the deck check. The deck goes back to
// "pending", for the judge to approve what it now is.
func (a *API) roomCorrectDeck(w http.ResponseWriter, r *http.Request) error {
	rm, _, d, err := a.readableDeck(r)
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
		return Forbidden("Decklisten korrigiert der Judge des Matches. Als Team reicht ihr das Deck auf der Deckseite neu ein.")
	}
	var req struct {
		List  string `json:"list"`
		Force bool   `json:"force"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	list := strings.TrimSpace(req.List)
	if list == "" {
		return BadRequest("Füge die Deckliste ein.").On("list")
	}
	md, err := a.store.MatchDecks(r.Context(), rm.Match.ID)
	if err != nil {
		return err
	}
	_, _, checks, err := a.checkLists(r.Context(), md.Format, list)
	if err != nil {
		return err
	}
	check := checks[0]
	// Like everywhere else, only an admin may save a deck that breaks the rules.
	forced := actor.Role == draft.RoleAdmin && req.Force && !check.Valid
	if !check.Valid && !forced {
		problems := make([]string, len(check.Problems))
		for i, p := range check.Problems {
			problems[i] = problemText(p)
		}
		return &Error{Status: http.StatusBadRequest, Code: "invalid_deck", Field: "list",
			Message: "Die Liste erfüllt die Regeln nicht: " + strings.Join(problems, "; ") + ".", Details: check.Problems}
	}
	if err := a.store.CorrectDeck(r.Context(), rm.Match.ID, d.ID, check.Ink, list, forced, &acc.ID, a.now()); err != nil {
		return deckError(err)
	}
	a.hub.Notify(rm.Match.ID)
	if rm, err = a.store.Room(r.Context(), rm.Match.ID); err != nil {
		return err
	}
	return a.writeRoom(w, rm, actor.Viewer)
}

func (a *API) roomDeckPDF(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	rm, st, d, err := a.readableDeck(r)
	if err != nil {
		return err
	}
	team := rm.TeamA
	if st.DeckSide(d.ID) == draft.SideB {
		team = rm.TeamB
	}
	pdf, err := a.deckPDFBytes(r.Context(), d.List, deckPDFDoc{player: d.Player, team: team.Name, inks: d.Inks,
		match: matchLabelOf(rm.TeamA.Name, rm.TeamB.Name, rm.Match.Stage, rm.Match.MatchdayNo)})
	if err != nil {
		return err
	}
	writePDF(w, "deck-"+team.Slug+"-"+strconv.Itoa(d.Slot)+".pdf", pdf)
	return nil
}

// chatActor is a room participant, who may read and write its chat.
func (a *API) chatActor(r *http.Request) (draft.Room, *store.Account, draft.Actor, error) {
	rm, err := a.pathRoom(r)
	if err != nil {
		return rm, nil, draft.Actor{}, err
	}
	acc, actor, err := a.requestActor(r, rm)
	if err != nil {
		return rm, nil, actor, err
	}
	if acc == nil || actor.Role == draft.RoleSpectator {
		return rm, nil, actor, Forbidden("Den Chat lesen nur die Teams, der Judge und die Ligaleitung.")
	}
	return rm, acc, actor, nil
}

func (a *API) roomChat(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	rm, acc, _, err := a.chatActor(r)
	if err != nil {
		return err
	}
	var after int64
	if v := r.URL.Query().Get("after"); v != "" {
		if after, err = strconv.ParseInt(v, 10, 64); err != nil || after < 0 {
			return BadRequest("after muss eine Nachrichtennummer sein.").On("after")
		}
	}
	list, err := a.store.ChatMessages(r.Context(), rm.Match.ID, after)
	if err != nil {
		return err
	}
	out := chatJSON{CanWrite: !rm.Match.HasResult, Messages: make([]chatMessageJSON, len(list))}
	for i, m := range list {
		out.Messages[i] = toChatMessage(m, acc.ID)
	}
	writeJSON(w, out)
	return nil
}

func (a *API) roomPostChat(w http.ResponseWriter, r *http.Request) error {
	rm, acc, actor, err := a.chatActor(r)
	if err != nil {
		return err
	}
	var req struct {
		Body string `json:"body"`
	}
	if err := decodeBody(r, &req); err != nil {
		return err
	}
	body := strings.TrimSpace(req.Body)
	switch n := utf8.RuneCountInString(body); {
	case n == 0:
		return BadRequest("Bitte schreib eine Nachricht.").On("body")
	case n > maxChatBody:
		return BadRequest("Die Nachricht ist zu lang (höchstens " + strconv.Itoa(maxChatBody) + " Zeichen).").On("body")
	}
	if rm.Match.HasResult {
		return Conflict("Das Spiel hat ein Ergebnis, der Chat ist geschlossen.")
	}
	var side *int64
	switch actor.Side {
	case draft.SideA:
		side = &rm.Match.TeamA
	case draft.SideB:
		side = &rm.Match.TeamB
	}
	msg, err := a.store.PostChat(r.Context(), rm.Match.ID, acc.ID, side, body, a.now())
	if err != nil {
		return err
	}
	a.hub.chat(rm.Match.ID, roomChat{msg: &msg})
	writeJSON(w, toChatMessage(msg, acc.ID))
	return nil
}

func (a *API) roomDeleteChat(w http.ResponseWriter, r *http.Request) error {
	rm, acc, actor, err := a.chatActor(r)
	if err != nil {
		return err
	}
	if actor.Role != draft.RoleAdmin {
		return Forbidden("Nachrichten löscht nur die Ligaleitung.")
	}
	errNoMessage := NotFound("Nachricht nicht gefunden.")
	id, err := strconv.ParseInt(r.PathValue("message"), 10, 64)
	if err != nil {
		return errNoMessage
	}
	if err := a.store.DeleteChat(r.Context(), rm.Match.ID, id, &acc.ID); errors.Is(err, store.ErrNoChatMessage) {
		return errNoMessage
	} else if err != nil {
		return err
	}
	a.hub.chat(rm.Match.ID, roomChat{deleted: id})
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type roomCategoryJSON struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Penalty string `json:"penalty"`
}

type roomRosterPlayerJSON struct {
	ID   int64  `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type roomWarningFormJSON struct {
	Categories []roomCategoryJSON `json:"categories"`
	Rosters    struct {
		A []roomRosterPlayerJSON `json:"a"`
		B []roomRosterPlayerJSON `json:"b"`
	} `json:"rosters"`
}

func (a *API) roomWarningForm(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	rm, err := a.pathRoom(r)
	if err != nil {
		return err
	}
	_, actor, err := a.requestActor(r, rm)
	if err != nil {
		return err
	}
	if actor.Role != draft.RoleJudge && actor.Role != draft.RoleAdmin {
		return Forbidden("Verwarnungen spricht der Judge aus.")
	}
	ctx := r.Context()
	cats, err := a.store.WarningCategories(ctx)
	if err != nil {
		return err
	}
	out := roomWarningFormJSON{Categories: []roomCategoryJSON{}}
	for _, c := range cats {
		if c.Active {
			out.Categories = append(out.Categories, roomCategoryJSON{c.ID, c.Name, c.Penalty})
		}
	}
	for _, side := range []struct {
		team int64
		dst  *[]roomRosterPlayerJSON
	}{{rm.Match.TeamA, &out.Rosters.A}, {rm.Match.TeamB, &out.Rosters.B}} {
		players, err := a.store.DeckPlayers(ctx, rm.Match.SeasonID, side.team)
		if err != nil {
			return err
		}
		*side.dst = []roomRosterPlayerJSON{}
		for _, p := range players {
			*side.dst = append(*side.dst, roomRosterPlayerJSON{p.ID, p.Slug, p.Name})
		}
	}
	writeJSON(w, out)
	return nil
}

func writeSSE(w io.Writer, event, id string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if id != "" {
		_, err = fmt.Fprintf(w, "event: %s\nid: %s\ndata: %s\n\n", event, id, b)
	} else {
		_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
	}
	return err
}

// roomEvents streams the caller's View on every change (event "state", id
// = the room's last event seq) and, for participants, chat messages
// (event "chat"). Every stream starts with the current state: a gate may
// have passed since Last-Event-ID without a new seq.
func (a *API) roomEvents(w http.ResponseWriter, r *http.Request) error {
	rm, err := a.pathRoom(r)
	if err != nil {
		return err
	}
	if rm.Match.Format != "" {
		return errNotLegacyRoom
	}
	acc, actor, err := a.requestActor(r, rm)
	if err != nil {
		return err
	}
	id := rm.Match.ID
	sub, err := a.hub.subscribe(id, clientIP(r))
	if err != nil {
		return &Error{Status: http.StatusServiceUnavailable, Code: "busy", Message: "Gerade schauen zu viele zu. Bitte versuch es gleich noch einmal."}
	}
	defer a.hub.unsubscribe(id, sub)

	rc := http.NewResponseController(w)
	// A client that stops reading must not hold the stream forever.
	deadline := func() { _ = rc.SetWriteDeadline(time.Now().Add(sseWriteTimeout)) }
	deadline()
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	sentGen := int64(-1)
	sendState := func() error {
		snap := a.hub.snapshot(id)
		if snap == nil || snap.gen == sentGen || snap.duel != nil {
			return nil
		}
		sentGen = snap.gen
		seq := strconv.FormatInt(snap.state.Seq, 10)
		deadline()
		if err := writeSSE(w, "state", seq, draft.Project(snap.room, snap.state, actor.Viewer, a.now())); err != nil {
			return err
		}
		return rc.Flush()
	}
	if err := sendState(); err != nil {
		return nil
	}
	if err := rc.Flush(); err != nil {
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
		case c := <-sub.chat:
			if actor.Role == draft.RoleSpectator || acc == nil {
				continue
			}
			deadline()
			if c.msg != nil {
				err = writeSSE(w, "chat", "", toChatMessage(*c.msg, acc.ID))
			} else {
				err = writeSSE(w, "chat", "", map[string]any{"id": c.deleted, "deleted": true})
			}
			if err == nil {
				err = rc.Flush()
			}
		case <-ping.C:
			deadline()
			if _, err = io.WriteString(w, ": ping\n\n"); err == nil {
				err = rc.Flush()
			}
		case <-recheck.C:
			if rm, err = a.store.Room(r.Context(), id); err != nil {
				return nil
			}
			if acc, actor, err = a.requestActor(r, rm); err != nil {
				return nil
			}
			sentGen = -1
			err = sendState()
		}
		if err != nil {
			return nil
		}
	}
}
