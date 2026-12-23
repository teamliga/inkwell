-- Only a card sync fills cards.max_copies (044), so the next job run must not
-- wait for the last sync to be a day old.
UPDATE meta SET value = 0 WHERE key = 'cards_synced_at';
