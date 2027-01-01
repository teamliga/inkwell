-- Phase 6 steps 3 and 5: Set Champs, sponsors and a recruit link.
-- Every store, player and sponsor here is made up.

INSERT INTO set_champs_events (id, set_number, name, store_name, city, country, region, event_date, player_count, event_url, source_id, created_at) VALUES
    (1, 9, 'Set-Meisterschaft Tintenhafen', 'Spielwiese Tintenhafen', 'Köln', 'DE', 'Nordrhein-Westfalen', '2026-07-12', 28, NULL, 'demo-901', '2026-07-13T10:00:00Z'),
    (2, 9, 'Set-Meisterschaft Mondsee', 'Kartenhaus am See', 'München', 'DE', 'Bayern', '2026-07-19', 19, NULL, 'demo-902', '2026-07-20T10:00:00Z'),
    (3, 10, 'Set-Meisterschaft Sternwarte', 'Drachenhort', 'Hamburg', 'DE', 'Hamburg', '2026-10-18', 32, NULL, 'demo-1001', '2026-10-19T10:00:00Z'),
    (4, 10, 'Set-Meisterschaft Lichtung', 'Spielwiese Tintenhafen', 'Köln', 'DE', 'Nordrhein-Westfalen', '2026-10-25', 24, NULL, 'demo-1002', '2026-10-26T10:00:00Z'),
    (5, 10, 'Set-Meisterschaft Nebelwald', 'Würfelturm', 'Leipzig', 'DE', 'Sachsen', '2026-12-06', NULL, NULL, 'demo-1003', '2026-11-08T10:00:00Z');

INSERT INTO set_champs_top8 (event_id, place, player_name, gamertag, wins, losses, draws) VALUES
    (1, 1, 'Mira K', 'Sternchen', 6, 1, 0), (1, 2, 'Ole B', NULL, 5, 2, 0), (1, 3, 'Ida F', 'Funkenflug', 5, 1, 1),
    (1, 4, 'Ben T', NULL, 4, 2, 1), (1, 5, 'Lea S', 'Lea', 4, 3, 0), (1, 6, 'Tom R', NULL, 4, 3, 0),
    (1, 7, 'Pia M', 'Pialotta', 3, 3, 1), (1, 8, 'Jan W', NULL, 3, 4, 0),
    (2, 1, 'Ole B', NULL, 5, 0, 1), (2, 2, 'Nora H', 'Nordlicht', 4, 2, 0), (2, 3, 'Mira K', 'sternchen', 4, 1, 1),
    (2, 4, 'Kai L', NULL, 3, 2, 1),
    (3, 1, 'Ida F', 'Funkenflug', 7, 0, 1), (3, 2, 'Mira K', 'Sternchen', 6, 2, 0), (3, 3, 'Finn O', NULL, 5, 2, 1),
    (3, 4, 'Nora H', 'Nordlicht', 5, 3, 0), (3, 5, 'Ole B', NULL, 4, 3, 1), (3, 6, 'Lio P', 'Lio', 4, 4, 0),
    (3, 7, 'Ava D', NULL, 4, 4, 0), (3, 8, 'Ben T', NULL, 3, 4, 1),
    (4, 1, 'Nora H', 'Nordlicht', 6, 1, 0), (4, 2, 'Ida F', 'Funkenflug', 5, 1, 1), (4, 3, 'Tom R', NULL, 5, 2, 0),
    (4, 4, 'Mira K', 'Sternchen', 4, 2, 1);

INSERT INTO sponsors (id, slug, name, tier, tagline, description, url, position, active, created_at) VALUES
    (1, 'spielwiese-tintenhafen', 'Spielwiese Tintenhafen', 'main', 'Der Laden, in dem die Liga entstand',
     'Die Spielwiese stellt die Preise für die Playoffs und lädt jeden Monat zum **Liga-Abend** ein.

- Spieltische für Liga-Matches
- Rabatt für Liga-Teams', 'https://spielwiese.example', 1, 1, '2026-11-01T00:00:00Z'),
    (2, 'kartenhaus-am-see', 'Kartenhaus am See', 'gold', 'Hüllen, Boxen und Matten',
     'Das Kartenhaus unterstützt die Liga mit Zubehör für die Gewinnspiele.', 'https://kartenhaus.example', 2, 1, '2026-11-01T00:00:00Z'),
    (3, 'wuerfelturm', 'Würfelturm', 'partner', NULL, 'Gastgeber der Set-Meisterschaften in Leipzig.', NULL, 3, 1, '2026-11-01T00:00:00Z');

UPDATE pages SET body = 'Ohne unsere Sponsoren gäbe es keine Preise und keine Liga-Abende. Danke an alle, die uns unterstützen!

Du möchtest die Liga auch fördern? Schreib uns über [Mitmachen](/mitmachen).',
    updated_at = '2026-11-01T00:00:00Z' WHERE slug = 'sponsoren';

-- /r#inkwell-demo-recruit (token_hash is its SHA-256): a judge recruit link,
-- with one application that came through it.
INSERT INTO recruit_links (id, token_hash, kind, label, max_uses, uses, created_at, created_by, expires_at) VALUES
    (1, X'2b5be4b5fe1ff8fcb7d30e132496aabb7e44f0e0dd5a2143c5325c145d79bb96', 'judge', 'Discord-Aufruf', 20, 1,
     '2026-11-01T00:00:00Z', (SELECT id FROM accounts WHERE email = 'admin@example.org'), '2027-12-31T23:00:00Z');

INSERT INTO recruit_applications (link_id, kind, name, email, discord, message, created_at) VALUES
    (1, 'judge', 'Demo Bewerberin', 'bewerberin@example.org', 'demo.bewerberin', 'Ich judge seit zwei Jahren im Store und hätte Lust auf die Liga.',
     '2026-11-05T20:00:00Z');
