## Das Wichtigste zuerst

- Diese Seite setzt für Besucher **keine Cookies** und bindet **kein Tracking und keine Werbung** ein.
- Beim Aufruf einer Seite spricht dein Browser nur mit unserem eigenen Server. Schriften und Kartenbilder liefern wir selbst aus.
- Namen, Ergebnisse und Decklisten der Liga sind öffentlich. Fotos und Profile zeigen wir nur mit Einwilligung.
- Für Auskunft, Korrektur oder Löschung genügt eine Nachricht an [[E-Mail-Adresse für Datenschutz]].

## Verantwortlich

[[Vor- und Nachname oder Name des Vereins]]  
[[Straße und Hausnummer]]  
[[PLZ und Ort]]  
E-Mail: [[E-Mail-Adresse für Datenschutz]]

## Aufruf der Seite

Bei jedem Aufruf übermittelt dein Browser technisch bedingt deine IP-Adresse, die Zeit, die aufgerufene Adresse und Angaben zu Browser und Betriebssystem. Ohne diese Daten kann der Server die Seite nicht ausliefern. Die Anwendung selbst schreibt keine Zugriffsprotokolle. Um Missbrauch zu bremsen, zählt sie Anmeldeversuche, abgeschickte Formulare, gemeldete Seitenaufrufe und offene Live-Verbindungen je IP-Adresse, Anmeldeversuche auch je E-Mail-Adresse. Diese Zähler liegen nur im Arbeitsspeicher und nicht in der Datenbank, abgelaufene entfernen wir jede Nacht.

Der Server steht bei [[Hoster mit Anschrift und Land]]. [[Mit dem Hoster besteht ein Vertrag zur Auftragsverarbeitung (Art. 28 DSGVO). – Prüfen und anpassen.]] Der vorgeschaltete Proxy [[protokolliert Zugriffe mit IP-Adresse für … Tage / protokolliert keine Zugriffe]].

Rechtsgrundlage ist Art. 6 Abs. 1 lit. f DSGVO. Unser berechtigtes Interesse ist der sichere und zuverlässige Betrieb der Seite.

## Cookies und Speicher im Browser

Wir verwenden nur, was für eine von dir gewünschte Funktion nötig ist. Dafür ist nach § 25 Abs. 2 Nr. 2 TDDDG keine Einwilligung erforderlich, deshalb gibt es kein Cookie-Banner.

- **{{.SessionCookie}}** (Cookie): hält dich nach der Anmeldung mit einem Konto angemeldet. Es entsteht erst, wenn du dich anmeldest oder ein Konto einrichtest, und endet mit der Abmeldung, nach {{.SessionIdleDays}} Tagen ohne Nutzung und spätestens nach {{.SessionMaxDays}} Tagen.
- **inkwell.theme** (lokaler Speicher): merkt sich das Farbschema, wenn du eines auswählst. Bleibt, bis du die Browserdaten löschst.
- **inkwell.myTeam** (lokaler Speicher): merkt sich dein Team, wenn du eines markierst. Bleibt, bis du die Markierung entfernst oder die Browserdaten löschst.

Die beiden Einträge im lokalen Speicher bleiben in deinem Browser und werden nicht an uns übertragen.

## Zählung der Seitenaufrufe

Wir zählen, wie oft eine Seite an einem Tag aufgerufen wurde. Gespeichert werden nur Tag, Seite und Anzahl, ohne Cookie, IP-Adresse, Kennung oder Browserangaben. Die Zahlen lassen sich keiner Person zuordnen und werden nach {{.PageViewDays}} Tagen gelöscht.

## Ligabetrieb: Namen, Ergebnisse, Decklisten

Von Spielerinnen und Spielern verarbeiten wir Name und Spitzname, Teams und Rolle im Kader, Aufstellungen, Ergebnisse, gespielte Decks und die daraus berechneten Tabellen, Statistiken und die ELO-Wertung. Diese Angaben sind öffentlich und können auch über Suchmaschinen gefunden werden.

Nicht öffentlich sind Discord-Namen von Spielern, Verwarnungen und die Bestätigung des Mindestalters. Discord-Namen sehen das eigene Teammanagement und die Ligaleitung, Verwarnungen die Ligaleitung, die Judges und das Management der beteiligten Teams. Ein Punktabzug steht als Zahl in der Tabelle, ohne Begründung.

Mitspielen dürfen Personen ab 13 Jahren. Wer eine Person für den Kader meldet, bestätigt uns das Mindestalter und bei unter 16-Jährigen, dass die Eltern der Teilnahme zugestimmt haben. Ein Geburtsdatum speichern wir nicht.

Die Daten kommen vom Teammanagement, von der Ligaleitung und aus dem Spielbetrieb. Von der bisherigen, öffentlich zugänglichen Seite der Liga (luminariteamliga.de) haben wir die Daten früherer Saisons übernommen: Namen und Spitznamen, Teams und Kader, Ergebnisse, Decklisten, Fotos, die Links der Teams sowie Profile und Streams der Streamer. Übernommene Fotos, Profiltexte und Links zeigen wir erst mit Einwilligung.
{{- if .SetChamps}}

Für die Set Champs führen wir die Platzierungen bei Turnieren anderer Veranstalter, unter den Namen, unter denen die Veranstaltung sie veröffentlicht hat. Die Angaben stammen aus den veröffentlichten Ergebnissen (Art. 6 Abs. 1 lit. f DSGVO).
{{- end}}

Rechtsgrundlage ist Art. 6 Abs. 1 lit. b DSGVO, soweit die Teilnahme an der Liga betroffen ist, sonst Art. 6 Abs. 1 lit. f DSGVO. Unser berechtigtes Interesse ist ein nachvollziehbarer Wettbewerb. Kader, Ergebnisse und Decklisten bleiben als Teil der Ligageschichte dauerhaft gespeichert und öffentlich. Auf Wunsch entfernen wir deinen Namen: Spitzname, Discord-Name, Foto und die Namen deiner Decks löschen wir, die Ergebnisse stehen dann unter „{{.ErasedPlayer}}“.

Verwarnungen löschen wir nach {{.WarningKeepYears}} Jahren. So lange behalten wir sie, weil wiederholte Verstöße schwerer wiegen, nach dem Entfernen des Namens ohne Vermerk. Ein Punktabzug bleibt danach ohne Begründung in der Tabelle. Was Teams, Judges und Ligaleitung zu einem Duell schreiben, etwa Rufe nach einem Judge, Einsprüche und Begründungen von Entscheidungen, löschen wir nach {{months .DuelTextMonths}}, gerechnet ab dem Spieltag oder, wenn der Text später entstand, ab dann. Die Entscheidung selbst bleibt. Begründungen zu eingetragenen oder korrigierten Ergebnissen der Qualifikation löschen wir nach {{.OfficeNoteYears}} Jahren.

## Fotos, Profile und Links

- **Spielerfotos** zeigen wir nur, wenn die abgebildete Person mindestens 16 Jahre alt ist und zugestimmt hat. Die Zustimmung trägt das Teammanagement oder die Ligaleitung ein.
- **Links eines Teams** (Homepage, soziale Medien, Discord) zeigen wir, wenn das Teammanagement zugestimmt hat.
- **Streamerprofile** (Foto, Text, Links) zeigen wir, wenn die streamende Person selbst zugestimmt hat. Ist das Profil öffentlich geschaltet, steht die Person auch ohne diese Zustimmung mit Namen und ihren Streams im Streamer-Team. Zu einem übertragenen Match nennen wir sie dann (Art. 6 Abs. 1 lit. b DSGVO) und den eingetragenen Co-Streamer (Art. 6 Abs. 1 lit. f DSGVO), und Streams auf dem eigenen Kanal verlinken dorthin. Ist das Profil nicht öffentlich, nennen wir beide nicht öffentlich: Die Namen sehen dann nur die Ligaleitung, die Judges und wer den Link zur Vorbereitung des Kommentars bekommen hat. Einen am Match eingetragenen Link zum Stream zeigen wir in jedem Fall (Art. 6 Abs. 1 lit. b DSGVO).

Rechtsgrundlage ist im Übrigen deine Einwilligung (Art. 6 Abs. 1 lit. a DSGVO). Du kannst sie jederzeit für die Zukunft widerrufen, dein Teammanagement oder wir setzen das um. Spielst du gerade in keinem Team, schreib uns an [[E-Mail-Adresse für Datenschutz]] oder über das [Kontaktformular](/mitmachen), dann nehmen wir dein Foto von der Seite. Inhalte ohne Zustimmung sind gespeichert, aber nur für dich selbst, das Management deiner Teams und die Ligaleitung sichtbar. Ein Foto löschen wir, wenn das Teammanagement es entfernt oder du es verlangst.

## Konten

Konten gibt es nur auf Einladung: für Teammanagement, Judges, Streamer und Ligaleitung sowie für Spielerinnen und Spieler, die ihr Team als Stellvertretung mitverwalten. Wir speichern E-Mail-Adresse, Name, Rollen und einen Hash des Passworts. Dazu kommen je nach Rolle Termine und Verfügbarkeiten, Nachrichten im Match-Chat, Antworten in Umfragen, der Stand der Kostenbeteiligung des Teams, ausgesprochene Verwarnungen, die Verknüpfung mit dem eigenen Spielerprofil und bei Streamern der Discord-Name und gemeldete Zuschauerzahlen. Rechtsgrundlage ist Art. 6 Abs. 1 lit. b DSGVO.

Deine E-Mail-Adresse sieht nur die Ligaleitung. Deinen Namen sehen andere angemeldete Personen dort, wo ihr zusammenarbeitet, etwa im Match-Chat, im eigenen Team oder als Judge eines Matches.

- Anmeldungen und fehlgeschlagene Anmeldungen protokollieren wir, letztere mit der verwendeten E-Mail-Adresse und der IP-Adresse. Diese Einträge löschen wir nach {{.AuditLoginDays}} Tagen (Art. 6 Abs. 1 lit. f DSGVO, Schutz der Konten).
- Änderungen im Ligabetrieb und an Konten protokollieren wir mit dem handelnden Konto, um Entscheidungen nachvollziehen zu können (Art. 6 Abs. 1 lit. f DSGVO). Diese Einträge löschen wir nach {{.AuditKeepYears}} Jahren, solche zu Verwarnungen und Punktabzügen schon nach {{.WarningKeepYears}} Jahren. Texte zu Duellen entfernen wir daraus nach {{months .DuelTextMonths}}, Notizen zur Kostenbeteiligung und Begründungen zur Qualifikation nach {{.OfficeNoteYears}} Jahren. Nur die Zuordnung eines Qualifikationsturniers zu einer Wertungssaison bleibt länger.
- Den Match-Chat löschen wir {{.ChatDays}} Tage nach dem Termin des Matches, ohne Termin nach dem Ende des Spieltags. Fehlt auch das, löschen wir ihn {{.ChatDays}} Tage nach der letzten Nachricht, wenn das Match ein Ergebnis hat, sonst schon nach {{months .ChatUndatedMonths}}.
- Antworten in Umfragen löschen wir nach {{.SurveyAnswerYears}} Jahren, eingetragene Verfügbarkeiten von Judges und Streamern nach {{months .SlotKeepMonths}}.
- Konten, deren Einladung niemand annimmt, und gesperrte Konten löschen wir nach {{months .UnusedAccountMonths}}. Ein Streamerprofil bleibt dabei bestehen, bis du uns um die Löschung bittest. Was du uns geschrieben hast, hat eigene Fristen (siehe unten).
- Der Stand der Kostenbeteiligung bleibt bei der Saison gespeichert. Eine Notiz dazu löschen wir {{.OfficeNoteYears}} Jahre nach der letzten Änderung. Alles Übrige speichern wir, solange das Konto besteht.
- Unter „Mein Konto“ kannst du jederzeit eine Kopie der wichtigsten Daten zu deinem Konto herunterladen, eine vollständige Auskunft bekommst du auf Anfrage. Auf Wunsch löschen wir dein Konto. Was du für die Liga getan hast, etwa eingetragene Ergebnisse, bleibt dann ohne deinen Namen stehen.

## Kontaktformular, Anmeldungen und Bewerbungen

- **Nachrichten** (Name, E-Mail-Adresse, Text, auf Wunsch Team) nutzen wir nur für die Antwort. Wir löschen sie {{.ContactHandledDays}} Tage nach der Bearbeitung, spätestens nach {{.ContactKeepYears}} Jahren.
- **Anmeldungen zur Qualifikation:** Kontaktdaten (E-Mail-Adresse, Name, auf Wunsch Discord-Name) löschen wir bei einer Absage sofort, sonst mit dem Abschluss des Turniers, spätestens {{.RegistrationDays}} Tage nach dessen Beginn. Wird das Team zugelassen, entsteht aus der E-Mail-Adresse ein Konto für das Teammanagement. Die gemeldeten Namen und Spitznamen erscheinen auf den Turnierseiten, die Kader der teilnehmenden Teams gehören danach zum Ligabetrieb.
- **Bewerbungen** als Judge oder Streamer (Name, E-Mail-Adresse, Discord-Name, auf Wunsch Kanal und Text) löschen wir {{.RecruitHandledDays}} Tage nach der Entscheidung, spätestens nach {{.RecruitOpenDays}} Tagen.
- **Judge-Tests**, auch die zu einer Bewerbung: Beantwortete Tests (Name, E-Mail-Adresse, Antworten, Ergebnis) und ihr Eintrag im Protokoll löschen wir nach {{.JudgeTestDays}} Tagen, unbeantwortete {{.JudgeTestExpiredDays}} Tage nach Ablauf des Links.

Rechtsgrundlage ist Art. 6 Abs. 1 lit. b DSGVO, bei allgemeinen Anfragen lit. f.

## Wer Daten erhält

Wir verkaufen keine Daten und geben sie nur weiter, soweit es hier steht.

- **Kartendaten:** Kartentexte und Bilder ruft unser Server bei Lorcast ab. Dabei werden keine Daten von dir übertragen.
{{- if .Mail}}
- **E-Mails** (Einladungen, Links zum Zurücksetzen, Benachrichtigungen) verschicken wir über [[Mailanbieter mit Anschrift und Land]].
{{- end}}
{{- if .Discord}}
- **Discord:** Ergebnisse, News und Streamtermine veröffentlichen wir auch auf dem Discord-Server der Liga, Rufe nach einem Judge in einem Kanal für die Judges (Discord Netherlands B.V., Niederlande; Verarbeitung auch in den USA, [[Grundlage der Übermittlung in die USA nach der Datenschutzerklärung von Discord nennen, etwa den Angemessenheitsbeschluss zum EU-US Data Privacy Framework]]). Genannt werden Teams und bei Streams die streamende Person, soweit sie öffentlich ist.
{{- end}}
{{- if .Twitch}}
- **Twitch:** Streamer können ihren Kanal verbinden. Dann speichern wir Kanalkennung, Kanalnamen und verschlüsselte Zugangsschlüssel und setzen über Twitch (Twitch Interactive, Inc., USA; [[Grundlage der Übermittlung in die USA nach der Datenschutzerklärung von Twitch nennen]]) Titel, Werbung und Raids. Trennen geht jederzeit im Streamerprofil, wir löschen dann die Zugangsschlüssel. Die Freigabe selbst entfernst du in den Einstellungen deines Twitch-Kontos. Zuschauer sind davon nicht betroffen: Streams binden wir nicht ein, sondern verlinken sie.
{{- end}}

Links zu anderen Seiten übertragen Daten erst, wenn du sie anklickst. Es gilt dann die Datenschutzerklärung der jeweiligen Seite.

## Datensicherungen

Wir sichern die Datenbank jede Nacht und bewahren die letzten {{.Backups}} Sicherungen auf. Gelöschte Daten verschwinden deshalb erst danach auch aus den Sicherungen. {{if .Offsite}}Zusätzlich legen wir jede Nacht eine verschlüsselte Kopie der Datenbank und der hochgeladenen Bilder bei [[Anbieter und Ort des Speichers für die externe Sicherung]] ab. Dort behalten wir die Kopien der letzten {{.Backups}} Nächte.{{else}}[[Falls Sicherungen zusätzlich an einem anderen Ort liegen: Ort und Aufbewahrungsdauer nennen. Sonst diesen Satz löschen.]]{{end}}

## Deine Rechte

Du hast das Recht auf Auskunft (Art. 15 DSGVO), Berichtigung (Art. 16), Löschung (Art. 17), Einschränkung der Verarbeitung (Art. 18) und Datenübertragbarkeit (Art. 20). Eine Einwilligung kannst du jederzeit für die Zukunft widerrufen. Schreib uns dafür an [[E-Mail-Adresse für Datenschutz]].

### Widerspruchsrecht (Art. 21 DSGVO)

**Soweit wir Daten auf Grundlage eines berechtigten Interesses verarbeiten (Art. 6 Abs. 1 lit. f DSGVO), kannst du dem jederzeit aus Gründen widersprechen, die sich aus deiner besonderen Situation ergeben. Das gilt auch für die Veröffentlichung deines Namens in Ergebnissen und Ranglisten.**

### Beschwerde

Du kannst dich bei einer Datenschutz-Aufsichtsbehörde beschweren, etwa an deinem Wohnort. Für uns zuständig ist [[Aufsichtsbehörde des Bundeslandes mit Link]].

Eine automatisierte Entscheidungsfindung nach Art. 22 DSGVO findet nicht statt. Du musst uns keine Daten geben. Ohne die Pflichtangaben können wir ein Formular, ein Konto oder eine Teilnahme an der Liga aber nicht bearbeiten.

Stand: [[Monat und Jahr]]
