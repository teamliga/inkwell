-- Phase 6 step 4: three calendar entries beside the matchdays. The file is
-- named after the community area it also seeded until migration 048 dropped
-- that area's tables.
INSERT INTO calendar_events (id, title, starts_on, ends_on, kind, location, url, created_at) VALUES
    (1, 'Winterpause', '2026-12-21', '2027-01-04', 'league', NULL, NULL, '2026-11-01T10:00:00Z'),
    (2, 'Neues Set erscheint', '2027-02-20', NULL, 'external', NULL, NULL, '2026-11-01T10:00:00Z'),
    (3, 'Frühjahrs-Challenge', '2027-03-06', '2027-03-07', 'community', 'Drachenhort, Leipzig', '/news', '2026-11-01T10:00:00Z');
