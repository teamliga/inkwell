-- Demo content. The pages exist from the schema; this fills two of them with
-- demo text so the Markdown rendering can be seen. Posts: one pinned, one
-- per season, one scheduled for far ahead (never shown), one draft.
UPDATE pages SET body = '## Demo-Inhalt

Dieser Text ist **Beispielinhalt** der Testdaten. Die echte Seite schreibt die Liga-Orga.

- Teams mit fünf bis acht Spielerinnen und Spielern
- Zwei Divisionen, Spieltage alle zwei Wochen
- Ergebnisse, Decklisten und Statistiken auf [der Tabelle](/tabelle) und im [Kalender](/kalender)

> Fragen? Schreib uns über den Discord der Liga.', updated_at = '2026-09-01T10:00:00Z'
WHERE slug = 'ueber-uns';
UPDATE pages SET body = '## So kommt ihr in die Liga

1. Team mit mindestens fünf Personen zusammenstellen
2. Beim Qualifikationsturnier anmelden
3. Kader bestätigen

*Demo-Inhalt der Testdaten.*', updated_at = '2026-09-01T10:00:00Z'
WHERE slug = 'mitmachen';

INSERT INTO news (id, slug, title, body, season_id, published_at, pinned) VALUES
    (1, 'saison-2-startet', 'Saison 2 startet', 'Am **7. September** geht es los: zwanzig Teams in zwei Divisionen.

Alle Termine stehen im [Kalender](/kalender).', 2, '2026-09-01T08:00:00Z', 0),
    (2, 'willkommen', 'Willkommen bei Inkwell', 'Hier stehen Tabelle, Spieltage, Decklisten und Statistiken der Liga. *Demo-Beitrag der Testdaten.*', NULL, '2025-08-20T08:00:00Z', 1),
    (3, 'saison-1-finale', 'Finaltag von Saison 1', 'Die Playoffs von Saison 1 sind gespielt. Den ganzen Rückblick gibt es unter [Rückblick](/rueckblick?saison=1).', 1, '2026-02-20T18:00:00Z', 0),
    (4, 'zukunft', 'Geplanter Beitrag', 'Erscheint erst 2099.', NULL, '2099-01-01T00:00:00Z', 0),
    (5, 'entwurf', 'Entwurf', 'Noch nicht veröffentlicht.', NULL, NULL, 0);
