-- The league runs no raffles (migration 049), so a sponsor doesn't equip them.
UPDATE sponsors SET description = 'Das Kartenhaus unterstützt die Liga mit Zubehör für die Spieltage.'
WHERE slug = 'kartenhaus-am-see';
