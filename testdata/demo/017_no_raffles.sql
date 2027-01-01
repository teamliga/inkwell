-- The league runs no raffles, so a sponsor doesn't equip them.
UPDATE sponsors SET description = 'Das Kartenhaus unterstützt die Liga mit Zubehör für die Spieltage.'
WHERE slug = 'kartenhaus-am-see';
