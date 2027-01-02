-- Date finding for /manager/termine (Saison 2, Spieltag 7, 30.11.–13.12.2026):
-- Mondlicht Mainz v Tintenfische Köln (match 132) has no date yet, and Mondlicht
-- proposes Thursday 3.12., 19:30, for the demo manager to answer by 25.11.
-- (5 days before the matchday, Regelwerk §2.1 (4)). The admin has written in
-- the match's chat, and both teams list when they can play.
INSERT INTO schedule_proposals (match_id, team_id, starts_at, respond_by, created_at)
VALUES (132, 9, '2026-12-03T18:30:00Z', '2026-11-24T23:00:00Z', '2026-11-08T13:00:00Z');

INSERT INTO match_chat (match_id, account_id, team_id, body, created_at)
SELECT 132, id, NULL, 'Hallo zusammen! Bitte einigt euch hier bis zum 24.11. auf einen Termin.', '2026-11-08T13:05:00Z'
FROM accounts WHERE email = 'admin@example.org';

INSERT INTO schedule_slots (team_id, starts_at, ends_at, note, created_at) VALUES
    (1, '2026-12-02T17:00:00Z', '2026-12-02T21:00:00Z', 'Mittwochabend, ab 18 Uhr', '2026-11-08T12:40:00Z'),
    (1, '2026-12-05T13:00:00Z', '2026-12-05T19:00:00Z', NULL, '2026-11-08T12:41:00Z'),
    (9, '2026-12-03T17:00:00Z', '2026-12-03T22:00:00Z', 'Donnerstag passt uns am besten', '2026-11-08T12:55:00Z');
