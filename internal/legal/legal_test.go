package legal

import (
	"strings"
	"testing"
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
