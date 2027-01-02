export const adminIntegrations = {
  integrations: {
    intro:
      "Mailserver und Discord richtet ihr hier ein, ohne dass jemand an den Server muss. Was hier gespeichert ist, gilt vor den Werten aus der Server-Konfiguration. Passwörter und Webhooks zeigt die Seite nie wieder an, nur ob eins gespeichert ist.",
    noKey:
      "Der Server hat keinen INKWELL_SECRET_KEY. Ohne ihn lassen sich keine Passwörter oder Webhooks speichern. Den Schlüssel trägt, wer den Server betreibt, in die Server-Konfiguration ein.",
    source: {
      settings: "Hier eingerichtet",
      env: "Aus der Server-Konfiguration",
      log: "Nur ins Server-Log (Testbetrieb)",
      off: "Nicht eingerichtet",
    },
    updated: (when: string) => `Zuletzt geändert ${when}`,
    stored: "gespeichert",
    keepHint: "Leer lassen, um das gespeicherte zu behalten.",
    remove: "Entfernen",
    reset: "Auf Server-Konfiguration zurücksetzen",
    resetConfirm: (name: string) => `${name} zurücksetzen?`,
    resetHint: "Die hier gespeicherten Werte werden gelöscht. Danach gilt, was in der Server-Konfiguration steht, oder die Funktion ist aus.",
    resetDone: (name: string) => `${name} zurückgesetzt`,
    save: "Speichern",
    saved: "Gespeichert",
    mail: {
      title: "E-Mail",
      intro:
        "Über diesen Server gehen Einladungen, Passwort-Links und Benachrichtigungen an Teams raus. Port 587 nutzt STARTTLS, Port 465 TLS; unverschlüsselt sendet Inkwell nie.",
      host: "SMTP-Server",
      port: "Port",
      user: "Benutzername",
      password: "Passwort",
      from: "Absender",
      fromHint: "Name und Adresse, z. B. Teamliga <liga@example.org>. Die Domain braucht SPF und DKIM für diesen Server, sonst landen Mails im Spam.",
      test: "Testmail an mich",
      testSent: (to: string) => `Testmail an ${to} verschickt`,
    },
    discord: {
      title: "Discord",
      intro:
        "Ergebnisse, komplette Spieltage, News und die Streams des Tages postet Inkwell über Webhooks. Einen Webhook legt ihr in Discord unter Kanal bearbeiten → Integrationen an. Jeder Zweck kann einen eigenen Kanal bekommen; ohne eigenen gilt der Standard.",
      env: "Die Server-Konfiguration hat auch einen Webhook; er gilt, wo hier keiner eingetragen ist.",
      purposes: {
        default: "Standard",
        results: "Ergebnisse und Spieltage",
        news: "News",
        streams: "Streams des Tages",
        judges: "Judge-Rufe",
      },
      judgesHint: "Rufe nach einem Judge gehen nur an diesen Webhook, nie an den Standard. Ohne ihn stehen sie nur im Judge-Bereich und in der Verwaltung.",
      placeholder: "https://discord.com/api/webhooks/…",
      test: (purpose: string) => `Testnachricht: ${purpose}`,
      testShort: "Testnachricht",
      testSent: "Testnachricht gepostet",
    },
  },
};
