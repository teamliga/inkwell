-- The community area is gone: stores, their events and results, and the
-- community players with their rating. Dropping a table drops its indexes
-- too; children go first. The calendar entries of 017 (calendar_events) stay,
-- without their links into the area.
DROP TABLE community_results;
DROP TABLE community_events;
DROP TABLE community_players;
DROP TABLE stores;

UPDATE calendar_events SET url = NULL
WHERE url = '/community' OR url LIKE '/community/%' OR url LIKE '/community?%' OR url LIKE '/community#%';
