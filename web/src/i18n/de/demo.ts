export const demo = {
  title: "Testplan",
  bar: "Testseite mit erfundenen Daten",
  account: {
    signedIn: "Angemeldet als",
    loggedOut: "Nicht angemeldet",
    pick: "Demo-Konto wählen",
    change: "Demo-Konto wechseln, angemeldet als",
    switchTo: "Wechseln zu",
    loginAs: "Anmelden als",
    otherGroups: "Andere Testgruppe",
  },
  intro:
    "Hier liegt für jeden Schritt der Saison 4 ein vorbereitetes Duell. Nehmt euch zu zweit oder allein eine Testgruppe: Jede hat eigene Teams, Judges und Streamer, sodass ihr euch nicht in die Quere kommt. Ein Klick auf ein Konto meldet dich an und öffnet den Schritt.",
  shared: "Tabellen, Liga-Orga und das Zurücksetzen teilen sich alle Gruppen.",
  state: (scenario: string, builtAt: string) => `${scenario}, aufgebaut am ${builtAt}`,
  groups: "Testgruppen",
  openAs: (name: string) => `Als ${name} öffnen`,
  open: (name: string) => `Öffnen (${name})`,
  openStep: (step: string, action: string) => `${step}: ${action}`,
  reset: {
    title: "Demo zurücksetzen",
    hint: "Jede Nacht beginnt die Demo von vorn, mit dem zuletzt gewählten Ausgangspunkt. Alle Termine liegen dann wieder rund um den aktuellen Tag.",
    scenario: "Ausgangspunkt",
    action: "Zurücksetzen",
    asAdmin: "Als Demo-Admin anmelden",
    adminOnly: "Zurücksetzen kann nur der Demo-Admin.",
    confirmTitle: "Demo für alle zurücksetzen?",
    confirm: (scenario: string) =>
      `Alles, was in allen Testgruppen eingetragen wurde, geht verloren. Danach steht die Liga bei „${scenario}“. Das dauert bis zu einer Minute.`,
    running: "Die Demo wird gerade neu aufgebaut. Das dauert bis zu einer Minute, danach lädt die Seite neu.",
    failed: "Das Zurücksetzen hat nicht geklappt, die alte Demo ist noch da. Details stehen unter Hintergrundjobs.",
  },
};
