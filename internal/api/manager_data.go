package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"inkwell/internal/store"
)

// The export of what is stored about the account and the team (DSGVO Art. 15).

func (a *API) routeManagerData(manager func(handlerFunc) http.Handler) {
	a.mux.Handle("GET /api/manager/team/{slug}/export", manager(a.managerExport))
}

type exportJSON struct {
	ExportedAt string `json:"exportedAt"`
	Note       string `json:"note"`
	// Sections by name, each the stored rows.
	Data map[string][]map[string]any `json:"data"`
}

const exportNote = "Auskunft nach Art. 15 DSGVO: alles, was Inkwell zu deinem Konto und zu diesem Team an personenbezogenen Daten speichert. " +
	"Passwörter und Sitzungsschlüssel sind nur als Hash gespeichert und nicht enthalten. Fotos und das Logo sind auf den öffentlichen Seiten abrufbar."

// inlineJSON turns the columns stored as JSON text into JSON for the file.
func inlineJSON(sections map[string][]map[string]any) {
	for _, key := range [][2]string{{"surveyAnswers", "answers"}, {"activity", "detail"}, {"deputyGrants", "permissions"},
		{"judgeTests", "questions"}, {"judgeTests", "answers"}} {
		for _, rec := range sections[key[0]] {
			if s, ok := rec[key[1]].(string); ok && json.Valid([]byte(s)) {
				rec[key[1]] = json.RawMessage(s)
			}
		}
	}
}

// managerExport is the data export as a JSON file to download.
func (a *API) managerExport(w http.ResponseWriter, r *http.Request) error {
	id, err := a.managedTeam(r)
	if err != nil {
		return err
	}
	d, err := a.store.ExportTeamData(r.Context(), accountFrom(r).ID, id)
	if errors.Is(err, store.ErrNoTeam) {
		return errTeamNotFound
	}
	if err != nil {
		return err
	}
	inlineJSON(d.Sections)
	now := a.now()
	w.Header().Set("Content-Disposition", `attachment; filename="inkwell-datenauskunft-`+r.PathValue("slug")+"-"+now.UTC().Format(time.DateOnly)+`.json"`)
	writeJSON(w, exportJSON{ExportedAt: utc(now), Note: exportNote, Data: d.Sections})
	return nil
}

type accountExportJSON struct {
	ExportedAt string                      `json:"exportedAt"`
	Note       string                      `json:"note"`
	Data       map[string][]map[string]any `json:"data"`
}

const accountExportNote = "Auskunft nach Art. 15 DSGVO: was Inkwell zu deinem Konto speichert. " +
	"Passwörter, Sitzungsschlüssel und Zugangsschlüssel sind nicht enthalten. " +
	"Die Daten eines Teams, das du betreust, lädst du im Teambereich unter „Daten“ herunter. " +
	"Für Nachrichten über das Kontaktformular und Spielerdaten wende dich an die Ligaleitung."

// accountExport is the data export of the logged-in account, whatever its roles.
func (a *API) accountExport(w http.ResponseWriter, r *http.Request) error {
	id := accountFrom(r).ID
	d, err := a.store.ExportAccountData(r.Context(), id)
	if err != nil {
		return err
	}
	inlineJSON(d.Sections)
	now := a.now()
	w.Header().Set("Content-Disposition", `attachment; filename="inkwell-datenauskunft-`+now.UTC().Format(time.DateOnly)+`.json"`)
	writeJSON(w, accountExportJSON{ExportedAt: utc(now), Note: accountExportNote, Data: d.Sections})
	return nil
}
