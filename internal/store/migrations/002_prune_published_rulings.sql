-- A published transition stays as it is, except that the nightly prune takes
-- the text of a relegation ruling out of it (store.PrunedText).
DROP TRIGGER transition_ties_published_update;

CREATE TRIGGER transition_ties_published_update BEFORE UPDATE ON transition_ties
WHEN ((SELECT published_at FROM league_transitions WHERE id = OLD.transition_id) IS NOT NULL
      OR (SELECT published_at FROM league_transitions WHERE id = NEW.transition_id) IS NOT NULL)
  AND NOT (OLD.ruling IS NOT NULL AND NEW.ruling IS '(nach Fristablauf gelöscht)'
      AND (NEW.transition_id, NEW.tie, NEW.tables_upper, NEW.tables_lower, NEW.games_upper, NEW.games_lower, NEW.winner_team_id, NEW.recorded_at)
        = (OLD.transition_id, OLD.tie, OLD.tables_upper, OLD.tables_lower, OLD.games_upper, OLD.games_lower, OLD.winner_team_id, OLD.recorded_at)
      AND NEW.no_show_team_id IS OLD.no_show_team_id AND NEW.recorded_by IS OLD.recorded_by)
BEGIN
    SELECT RAISE(ABORT, 'league transition already published');
END;
