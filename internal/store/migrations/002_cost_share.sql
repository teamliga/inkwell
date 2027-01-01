-- The league charges no fee and gives no prizes: its teams share the running
-- costs. A season has one share per team; nothing is invoiced or due.

ALTER TABLE seasons DROP COLUMN elo_prizes;

-- What each team is asked to contribute in this season, NULL until it is set.
ALTER TABLE seasons ADD COLUMN cost_share_cents INTEGER
    CHECK (cost_share_cents IS NULL OR cost_share_cents BETWEEN 0 AND 1000000);

-- Whether a team has contributed its share, set by admins; nothing is paid
-- through Inkwell. No row: 'open'. note is shown to the team's managers.
CREATE TABLE team_cost_shares (
    season_id  INTEGER NOT NULL,
    team_id    INTEGER NOT NULL,
    status     TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'paid', 'waived')),
    paid_on    TEXT,
    note       TEXT CHECK (note IS NULL OR length(note) <= 500),
    updated_at TEXT NOT NULL,
    updated_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    PRIMARY KEY (season_id, team_id),
    FOREIGN KEY (season_id, team_id) REFERENCES season_teams(season_id, team_id) ON DELETE CASCADE,
    CHECK (paid_on IS NULL OR status = 'paid')
) WITHOUT ROWID;

INSERT INTO team_cost_shares (season_id, team_id, status, paid_on, note, updated_at, updated_by)
SELECT season_id, team_id, CASE status WHEN 'invoiced' THEN 'open' ELSE status END,
       CASE WHEN status = 'paid' THEN paid_on END, note, updated_at, updated_by
FROM team_billing;

DROP TABLE team_billing;

DELETE FROM notifications_sent WHERE key LIKE 'fee.%';

-- The activity log keeps nothing of the fee and the prizes either.
DELETE FROM audit_log WHERE action = 'billing.update';

UPDATE audit_log SET detail = json_remove(detail, '$.eloPrizes', '$.from.eloPrizes', '$.to.eloPrizes')
WHERE action IN ('season.create', 'season.update') AND json_valid(detail);
