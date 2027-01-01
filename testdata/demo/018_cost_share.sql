-- Saison 2's teams share the running costs: 10 € each. The second statement
-- is for a database that loaded file 007 while it still spoke of an invoice.
UPDATE seasons SET cost_share_cents = 1000 WHERE id = 2;
UPDATE team_cost_shares SET note = 'Überweisung angekündigt.' WHERE note = 'Rechnung per Mail verschickt.';

-- No prizes either, so a sponsor doesn't provide them.
UPDATE sponsors SET description = replace(description, 'stellt die Preise für die Playoffs und lädt', 'lädt')
WHERE slug = 'spielwiese-tintenhafen';
UPDATE pages SET body = replace(body, 'gäbe es keine Preise und keine Liga-Abende', 'gäbe es keine Liga-Abende')
WHERE slug = 'sponsoren';
