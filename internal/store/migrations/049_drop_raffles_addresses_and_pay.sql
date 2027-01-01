-- The league is a community that shares its running costs: it runs no raffles,
-- sends nothing by post and pays nobody. So the contests with their entries,
-- the kit addresses of judges and streamers, the teams' shipping and billing
-- addresses and the streamers' rate and payouts are gone. Dropping a table
-- drops its indexes too; children go first. Calendar entries lose their links
-- to the raffle pages.
DROP TABLE contest_entries;
DROP TABLE contests;
DROP TABLE kit_addresses;
DROP TABLE team_addresses;
DROP TABLE streamer_payouts;

ALTER TABLE seasons DROP COLUMN stream_rate_cents;

UPDATE calendar_events SET url = NULL
WHERE url = '/gewinnspiel' OR url LIKE '/gewinnspiel/%' OR url LIKE '/gewinnspiel?%' OR url LIKE '/gewinnspiel#%';
