-- Raffles and everything the league sent by post are gone: the contests with
-- their entries, the kit addresses of judges and streamers, and the teams'
-- shipping and billing addresses. Dropping a table drops its indexes too;
-- children go first. Calendar entries lose their links to the raffle pages.
DROP TABLE contest_entries;
DROP TABLE contests;
DROP TABLE kit_addresses;
DROP TABLE team_addresses;

UPDATE calendar_events SET url = NULL
WHERE url = '/gewinnspiel' OR url LIKE '/gewinnspiel/%' OR url LIKE '/gewinnspiel?%' OR url LIKE '/gewinnspiel#%';
