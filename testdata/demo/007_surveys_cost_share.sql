-- Phase 3 step 4: one open survey for Saison 2, which no team has answered
-- yet, and the cost share: 10 € per team, two teams with an entry (the others
-- stay "open").
INSERT INTO surveys (season_id, title, intro, questions, opens_at, created_at, created_by)
SELECT 2, 'Streaming und Termine in Saison 2',
       'Kurze Umfrage an alle Teams der Saison: Wir planen die Streams und Spieltage und brauchen eure Einschätzung.',
       json_array(
           json_object('id', 'q1', 'kind', 'choice', 'label', 'An welchen Wochentagen spielt ihr am liebsten?',
                       'options', json_array('Unter der Woche', 'Am Wochenende', 'Egal'), 'required', json('true')),
           json_object('id', 'q2', 'kind', 'multi', 'label', 'Welche Plattformen nutzt ihr für Streams?',
                       'options', json_array('Twitch', 'YouTube', 'Discord'), 'required', json('false')),
           json_object('id', 'q3', 'kind', 'yesno', 'label', 'Könnt ihr eure Spiele selbst streamen?', 'options', json_array(), 'required', json('true')),
           json_object('id', 'q4', 'kind', 'text', 'label', 'Was sollen wir an der Liga verbessern?', 'options', json_array(), 'required', json('false'))),
       '2026-11-02T10:00:00Z', '2026-11-02T10:00:00Z', (SELECT id FROM accounts WHERE email = 'admin@example.org');

UPDATE seasons SET cost_share_cents = 1000 WHERE id = 2;

INSERT INTO team_cost_shares (season_id, team_id, status, paid_on, note, updated_at, updated_by) VALUES
    (2, 6, 'paid', '2026-09-01', NULL, '2026-09-02T09:00:00Z', (SELECT id FROM accounts WHERE email = 'admin@example.org')),
    (2, 1, 'open', NULL, 'Überweisung angekündigt.', '2026-09-02T09:05:00Z', (SELECT id FROM accounts WHERE email = 'admin@example.org'));
