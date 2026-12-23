-- Teams of the original site that an admin took out of a season. Without this
-- row the next import would enter them again, because their markers (migration
-- 006) went with the entry. By source_id, so it outlasts a deleted team.
CREATE TABLE removed_season_teams (
    season_id        INTEGER NOT NULL REFERENCES seasons(id) ON DELETE CASCADE,
    team_source_id   TEXT NOT NULL,
    removed_at       TEXT NOT NULL,
    roster_edited_at TEXT,
    PRIMARY KEY (season_id, team_source_id)
) WITHOUT ROWID;

-- Several places enter teams, so a team that is back gets its marker here.
CREATE TRIGGER season_teams_return AFTER INSERT ON season_teams
WHEN EXISTS (SELECT 1 FROM removed_season_teams r JOIN teams t ON t.source_id = r.team_source_id
    WHERE r.season_id = NEW.season_id AND t.id = NEW.team_id)
BEGIN
    UPDATE season_teams SET roster_edited_at = (SELECT r.roster_edited_at FROM removed_season_teams r
        JOIN teams t ON t.source_id = r.team_source_id WHERE r.season_id = NEW.season_id AND t.id = NEW.team_id)
    WHERE season_id = NEW.season_id AND team_id = NEW.team_id;
    DELETE FROM removed_season_teams WHERE season_id = NEW.season_id
        AND team_source_id = (SELECT source_id FROM teams WHERE id = NEW.team_id);
END;
