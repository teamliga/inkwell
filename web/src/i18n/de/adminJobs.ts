export const adminJobs = {
  jobs: {
    intro:
      "Was der Server im Hintergrund erledigt, wann es zuletzt lief und wie es ausging. Ein Job lässt sich hier auch sofort starten, etwa für eine Sicherung vor einem größeren Umbau.",
    empty: "Auf diesem Server laufen keine Hintergrundjobs.",
    names: {
      backup: "Datensicherung",
      offsite: "Externe Sicherung",
      sweep: "Ungenutzte Dateien",
      prune: "Aufbewahrungsfristen",
      cleanup: "Sitzungen und Links",
      limits: "Zähler gegen Missbrauch",
      schedule: "Verbindliche Termine",
      notify: "Benachrichtigungen",
      cards: "Kartendaten",
      "twitch-titles": "Twitch-Titel",
      "demo-reset": "Demo zurücksetzen",
    } as Record<string, string>,
    descriptions: {
      backup: "Kopiert die Datenbank in den Sicherungsordner und behält die letzten 14 Kopien.",
      offsite: "Kopiert Datenbank, Logos und Fotos verschlüsselt auf einen anderen Speicher und behält dort 14 Tage.",
      sweep: "Löscht hochgeladene Bilder, die nichts mehr verwendet.",
      prune: "Löscht nach Ablauf der Frist, was nicht dauerhaft bleibt: etwa Nachrichten, Match-Chats, Bewerbungen, Umfrageantworten, Verwarnungen, Texte zu Duellen, ungenutzte und gesperrte Konten und alte Protokolleinträge.",
      cleanup: "Löscht abgelaufene Anmeldungen, benutzte oder abgelaufene Links und Judge-Tests: nie beantwortete 30 Tage nach Ablauf, beantwortete nach 365 Tagen.",
      limits: "Entfernt abgelaufene Zähler für Anmeldeversuche und Formulare aus dem Arbeitsspeicher, samt IP- und E-Mail-Adressen.",
      schedule: "Macht Terminvorschläge verbindlich, die bis zur Frist niemand beantwortet hat.",
      notify: "Schickt Mails an Teammanager und Beiträge in den Discord der Liga, jede Meldung nur einmal.",
      cards: "Holt die Karten von Lorcast, sobald der letzte Abgleich einen Tag alt ist.",
      "twitch-titles": "Setzt 15 Minuten vor einem Stream auf einem Ligakanal den Titel, falls ihn niemand von Hand gesetzt hat.",
      "demo-reset": "Baut die Demo-Liga dieser Testseite neu auf, mit Terminen rund um heute. Den Ausgangspunkt wählst du im Testplan.",
    } as Record<string, string>,
    nightly: "Jede Nacht um 3 Uhr",
    every: (seconds: number) =>
      seconds % 3600 === 0
        ? seconds === 3600
          ? "Stündlich"
          : `Alle ${seconds / 3600} Stunden`
        : `Alle ${Math.round(seconds / 60)} Minuten`,
    status: { running: "Läuft", ok: "Erfolgreich", error: "Fehlgeschlagen" } as Record<string, string>,
    neverRan: "Noch nicht gelaufen",
    byHand: (who: string | null) => (who ? `von Hand gestartet von ${who}` : "von Hand gestartet"),
    runNow: "Jetzt ausführen",
    runNowFor: (name: string) => `${name} jetzt ausführen`,
    started: (name: string) => `${name} läuft`,
    history: "Letzte Läufe",
  },
};
