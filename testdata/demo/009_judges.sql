-- Phase 5 step 1: judges. The demo judge (008_draft.sql) can judge on three
-- evenings; the first covers Kartenkobolde v Die wandelnden Laternen (match
-- 127), which is open to claim.
INSERT INTO judge_slots (account_id, starts_at, ends_at, note, created_at)
SELECT id, s.starts_at, s.ends_at, s.note, '2026-11-08T14:00:00Z'
FROM accounts, (SELECT '2026-11-17T17:00:00Z' AS starts_at, '2026-11-17T22:00:00Z' AS ends_at, NULL AS note
                UNION ALL SELECT '2026-11-30T17:00:00Z', '2026-11-30T21:00:00Z', 'Erst ab 18 Uhr im Discord'
                UNION ALL SELECT '2026-12-15T17:00:00Z', '2026-12-15T22:00:00Z', NULL) AS s
WHERE email = 'judge@example.org';

INSERT INTO judge_questions (id, prompt, options, correct, points, active, created_at) VALUES
    (1, 'Du merkst mitten im Zug, dass du eine Karte zu viel gezogen hast. Was tust du zuerst?',
     '["Weiterspielen und hoffen, dass es keiner merkt","Den Judge rufen und den Fehler offen sagen","Eine beliebige Karte zurück aufs Deck legen","Das Spiel sofort aufgeben"]',
     '[1]', 2, 1, '2026-11-08T14:00:00Z'),
    (2, 'Was gehört auf eine vollständige Deckliste?',
     '["Jede Karte mit ihrer Anzahl","Die Farben des Decks","Die Farbe der Kartenhüllen","Die Startreihenfolge der Spiele"]',
     '[0,1]', 3, 1, '2026-11-08T14:00:00Z'),
    (3, 'Zwei Spieler sind sich nicht einig, wie eine Karte wirkt. Wer entscheidet?',
     '["Wer gerade am Zug ist","Der Judge des Matches","Die Zuschauer im Stream","Ein Münzwurf"]',
     '[1]', 1, 1, '2026-11-08T14:00:00Z'),
    (4, 'Wozu dient eine Verwarnung durch den Judge vor allem?',
     '["Einen Fehler festzuhalten, damit er sich nicht wiederholt","Das Team in der Tabelle zu bestrafen","Dem Gegner einen Extrazug zu geben"]',
     '[0]', 2, 1, '2026-11-08T14:00:00Z');

-- Open for anyone: /judge-test#inkwell-demo-judge-test (token_hash is its
-- SHA-256). The second link is taken: the multiple-answer question half
-- right, so 5 of 8 points, below the 80 % to pass.
INSERT INTO judge_tests (token_hash, name, email, questions, max_score, pass_percent, created_at, created_by, expires_at,
                         submitted_at, answers, score)
SELECT t.token_hash, t.name, t.email, json_group_array(json_object('prompt', q.prompt, 'options', json(q.options),
           'correct', json(q.correct), 'points', q.points) ORDER BY q.id),
       sum(q.points), 80, t.created_at, (SELECT id FROM accounts WHERE email = 'admin@example.org'), t.expires_at,
       t.submitted_at, t.answers, t.score
FROM (SELECT X'f9671fedcb5104eec96b1dc77a34d243f19a9196dc35d59cf538582882197f6c' AS token_hash, 'Demo Kandidat' AS name,
             'kandidat@example.org' AS email, '2026-11-08T14:00:00Z' AS created_at, '2027-12-31T23:00:00Z' AS expires_at,
             NULL AS submitted_at, NULL AS answers, NULL AS score
      UNION ALL
      SELECT randomblob(32), 'Demo Prüfling', NULL, '2026-11-01T10:00:00Z', '2026-11-15T10:00:00Z',
             '2026-11-02T19:12:00Z', '[[1],[0],[1],[0]]', 5) AS t,
     judge_questions AS q
GROUP BY t.token_hash
ORDER BY t.created_at;
