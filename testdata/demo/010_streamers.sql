-- Phase 5 step 3: streamers. The demo streamer can log in:
--
--   streamer@example.org  inkwell-demo-streamer
--
-- Public like the other demo passwords (003_admin.sql). Their profile
-- "Demo-Streamer" streamed Tintenfische Köln v Glimmer Gang (match 122) on
-- ltd1 and reported its stats, and has claimed Kartenkobolde v Die Wandelnden
-- Laternen (match 127, 17.11.2026) on ltd1. Their OBS overlays answer to the
-- secret inkwell-demo-overlay (overlay_hash is its SHA-256), e.g.
-- /overlay/scoreboard#inkwell-demo-overlay. "Funkenfee" is an imported
-- profile without an account; she streams the live match 123 on ltd2.
INSERT INTO accounts (email, name, password_hash, created_at, password_at)
VALUES ('streamer@example.org', 'Demo-Streamer',
        '$argon2id$v=19$m=19456,t=2,p=1$87XcAm7uFb4iHwjz9kblyQ$QgzahJ7tpBPRRRGpwubAVkAki2I90vF0Dt/ODQEPg5I',
        '2026-11-08T14:00:00Z', '2026-11-08T14:00:00Z')
ON CONFLICT (email) DO NOTHING;

INSERT OR IGNORE INTO account_roles (account_id, role)
SELECT id, 'streamer' FROM accounts WHERE email = 'streamer@example.org';

INSERT INTO streamers (id, account_id, source_id, slug, name, bio, twitch, youtube, public, overlay_hash, created_at)
VALUES (1, (SELECT id FROM accounts WHERE email = 'streamer@example.org'), NULL, 'demo-streamer', 'Demo-Streamer',
        'Streamt die Teamliga seit der ersten Saison, am liebsten die knappen Entscheidungsspiele.',
        'https://www.twitch.tv/demo-streamer', NULL, 1,
        X'8ec095da85abb26a83b5cdf73c8a24b98d7d363b320f67ef5bc7324f31b0c6f2', '2026-11-08T14:00:00Z'),
       (2, NULL, 'demo-streamer-funkenfee', 'funkenfee', 'Funkenfee',
        'Kommentiert mit viel Tinte und noch mehr Begeisterung.',
        'https://www.twitch.tv/funkenfee', 'https://www.youtube.com/@funkenfee', 1, NULL, '2026-11-08T14:00:00Z');

INSERT INTO streams (match_id, streamer_id, co_streamer, channel, claimed_at, stats_at, started_at, ended_at,
                     peak_viewers, unique_viewers, unique_chatters, live_views, followers, subs)
VALUES (122, 1, NULL, 'ltd1', '2026-10-28T10:00:00Z', '2026-11-03T21:50:00Z', '2026-11-03T18:15:00Z',
        '2026-11-03T21:40:00Z', 87, 412, 63, 655, 14, 3),
       (127, 1, 'Demo-Co', 'ltd1', '2026-11-08T14:00:00Z', NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL),
       (123, 2, NULL, 'ltd2', '2026-11-01T10:00:00Z', NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL);

UPDATE matches SET vod_url = 'https://vod.example/inkwell/s2-spieltag5-tintenfische-glimmer' WHERE id = 122;

INSERT INTO streamer_slots (streamer_id, starts_at, ends_at, note, created_at) VALUES
    (1, '2026-11-17T17:00:00Z', '2026-11-17T22:00:00Z', NULL, '2026-11-08T14:00:00Z'),
    (1, '2026-12-02T17:00:00Z', '2026-12-02T22:00:00Z', 'Nur mit Co-Streamer', '2026-11-08T14:00:00Z');

INSERT INTO streamer_onboarding (streamer_id, step, done_at, done_by)
SELECT 1, 'rules', '2026-11-08T14:00:00Z', account_id FROM streamers WHERE id = 1;
