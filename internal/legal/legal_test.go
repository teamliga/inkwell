package legal

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"inkwell/internal/store"
)

func TestDraft(t *testing.T) {
	all := Site{SessionCookie: "__Host-inkwell_session", Mail: true, Discord: true, Twitch: true}
	for _, slug := range []string{"impressum", "datenschutz"} {
		body, ok, err := Draft(slug, all)
		if err != nil || !ok || len(Placeholders(body)) == 0 {
			t.Fatalf("%s: ok %v, err %v, placeholders %v", slug, ok, err, Placeholders(body))
		}
		if strings.Contains(body, "{{") || strings.Contains(body, "<no value>") || strings.Contains(body, " 0 ") {
			t.Errorf("%s has an unfilled value:\n%s", slug, body)
		}
	}
	if _, ok, _ := Draft("regelwerk", all); ok || HasDraft("regelwerk") {
		t.Error("the rulebook has a draft")
	}
}

func TestDraftNamesOnlyWhatIsOn(t *testing.T) {
	on, _, _ := Draft("datenschutz", Site{SessionCookie: "x", Mail: true, Discord: true, Twitch: true, Offsite: true, SetChamps: true})
	off, _, _ := Draft("datenschutz", Site{SessionCookie: "x"})
	for _, s := range []string{"**Discord:**", "**Twitch:**", "Mailanbieter", "verschlüsselte Kopie der Datenbank", "Set Champs"} {
		if !strings.Contains(on, s) {
			t.Errorf("%s is missing though it is on", s)
		}
		if strings.Contains(off, s) {
			t.Errorf("%s is named though it is off", s)
		}
	}
}

// The forms tell people how long their data is kept, next to a link to the
// privacy policy, so both have to name the periods the code applies.
func TestFormsNameTheSamePeriods(t *testing.T) {
	words := map[int]string{2: "zwei", 3: "drei", 4: "vier", 6: "sechs"}
	for _, form := range []struct {
		file, text string
		times      int
	}{
		{"contact.ts", fmt.Sprintf("löschen sie %d Tage nach der Bearbeitung, spätestens nach %d Jahren.", store.ContactHandledDays, store.ContactKeepYears), 1},
		{"extras.ts", fmt.Sprintf("löschen deine Angaben %d Tage nach der Entscheidung über deine Bewerbung, spätestens nach %d Tagen.",
			store.RecruitHandledDays, store.RecruitOpenDays), 2},
		{"extras.ts", fmt.Sprintf("Judge-Test mit Name, E-Mail-Adresse und Ergebnis löschen wir nach %d Tagen.", store.JudgeTestKeepDays), 1},
		{"admin.ts", fmt.Sprintf("Entsperren geht %s Monate lang", words[store.UnusedAccountMonths]), 1},
		{"admin.ts", fmt.Sprintf("wird das Konto nach %s Monaten gelöscht", words[store.UnusedAccountMonths]), 1},
		{"adminSurveys.ts", fmt.Sprintf("Die Antworten bleiben %s Jahre gespeichert", words[store.SurveyAnswerYears]), 1},
	} {
		b, err := os.ReadFile("../../web/src/i18n/de/" + form.file)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(b), form.text); n != form.times {
			t.Errorf("%s says %q %d times, want %d", form.file, form.text, n, form.times)
		}
	}
}
