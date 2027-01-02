-- Inkwell no longer connects to Twitch. Played matches keep the link the
-- league channels' logins gave them; a coming one can still change channel.
UPDATE matches SET stream_url = (
    SELECT 'https://www.twitch.tv/' || c.login
    FROM streams x JOIN twitch_channels c ON c.channel = x.channel
    WHERE x.match_id = matches.id)
WHERE stream_url IS NULL AND has_result
  AND id IN (SELECT x.match_id FROM streams x JOIN twitch_channels c ON c.channel = x.channel);

DROP TABLE twitch_oauth_states;
DROP TABLE twitch_channels;
DROP TABLE streamer_twitch;

DELETE FROM settings WHERE key = 'twitch';
DELETE FROM notifications_sent WHERE channel = 'twitch';
DELETE FROM job_runs WHERE job = 'twitch-titles';
