package store

import (
	"context"
	"database/sql"
)

// What a team's managers may ask for: the export of everything personal
// stored about the account and the team (DSGVO Art. 15).

// MatchCrew is who judges and streams a match, and where to watch it. A
// streamer without a public profile isn't named, as on the public pages.
type MatchCrew struct {
	Judge     *string
	Streamer  *string
	StreamURL *string
	VodURL    *string
}

// TeamMatchCrew is the crew of the team's matches in a season, by match id.
func (s *Store) TeamMatchCrew(ctx context.Context, teamID, seasonID int64) (map[int64]MatchCrew, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT m.id, nullif(ja.name, ''), CASE WHEN st.public THEN st.name END,
		coalesce(m.stream_url,
		         CASE WHEN x.channel IN ('ltd1', 'ltd2') THEN (SELECT 'https://www.twitch.tv/' || login FROM twitch_channels WHERE channel = x.channel)
		              WHEN x.channel = 'own' AND st.public THEN coalesce(st.stream_url, st.twitch) END),
		m.vod_url
		FROM matches m
		LEFT JOIN accounts ja ON ja.id = m.judge_id
		LEFT JOIN streams x ON x.match_id = m.id
		LEFT JOIN streamers st ON st.id = x.streamer_id
		WHERE m.season_id = ?1 AND ?2 IN (m.team_a, m.team_b)`, seasonID, teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]MatchCrew{}
	for rows.Next() {
		var id int64
		var c MatchCrew
		if err := rows.Scan(&id, &c.Judge, &c.Streamer, &c.StreamURL, &c.VodURL); err != nil {
			return nil, err
		}
		out[id] = c
	}
	return out, rows.Err()
}

// records runs a query and gives each row as a map by column name, for the
// export, whose shape is simply what is stored.
func records(ctx context.Context, q querier, query string, args ...any) ([]map[string]any, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		rec := make(map[string]any, len(cols))
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				vals[i] = string(b)
			}
			rec[c] = vals[i]
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// DataExport is everything personal stored about an account and a team it
// manages, section by section.
type DataExport struct {
	Sections map[string][]map[string]any
}

// ExportTeamData collects the export for the account and the team and
// records that it was made. Other people's accounts appear only by name,
// and nothing the team's managers can't see elsewhere is added.
func (s *Store) ExportTeamData(ctx context.Context, accountID, teamID int64) (*DataExport, error) {
	d := &DataExport{Sections: map[string][]map[string]any{}}
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		name, err := teamName(ctx, tx, teamID)
		if err != nil {
			return err
		}
		sections := append(accountSections(accountID), []exportSection{
			{"team", `SELECT t.slug, t.name, t.short, t.discord, t.founded, t.homepage, t.instagram, t.twitch, t.youtube, t.twitter_x AS twitterX,
				t.logo_path IS NOT NULL AS hasLogo, t.edited_at AS editedAt, t.publish_consent_at AS publishConsentAt,
				nullif(a.name, '') AS publishConsentBy
				FROM teams t LEFT JOIN accounts a ON a.id = t.publish_consent_by WHERE t.id = ?`, []any{teamID}},
			// The other managers by name only: their addresses are theirs.
			{"managers", `SELECT a.name, tm.added_at AS addedAt FROM team_managers tm JOIN accounts a ON a.id = tm.account_id
				WHERE tm.team_id = ? ORDER BY tm.added_at, a.id`, []any{teamID}},
			{"seasons", `SELECT se.name AS season, st.division FROM season_teams st JOIN seasons se ON se.id = st.season_id
				WHERE st.team_id = ? ORDER BY se.id`, []any{teamID}},
			{"roster", `SELECT se.name AS season, p.name, p.nickname, p.discord, r.role, p.image_path IS NOT NULL AS hasPhoto,
				p.edited_at AS editedAt
				FROM ` + seasonRosters + ` r JOIN players p ON p.id = r.player_id JOIN seasons se ON se.id = r.season_id
				WHERE r.team_id = ? AND p.erased_at IS NULL ORDER BY se.id, lower(p.name)`, []any{teamID}},
			{"costShares", `SELECT se.name AS season, c.status, se.cost_share_cents AS amountCents, c.paid_on AS paidOn, c.note, c.updated_at AS updatedAt
				FROM team_cost_shares c JOIN seasons se ON se.id = c.season_id WHERE c.team_id = ? ORDER BY se.id`, []any{teamID}},
			{"availability", `SELECT starts_at AS startsAt, ends_at AS endsAt, note, created_at AS createdAt
				FROM schedule_slots WHERE team_id = ? ORDER BY starts_at`, []any{teamID}},
			{"dateProposals", `SELECT p.match_id AS matchId, p.starts_at AS startsAt, p.status, p.by_default AS byDefault,
				p.created_at AS createdAt, nullif(a.name, '') AS createdBy, p.decided_at AS decidedAt
				FROM schedule_proposals p LEFT JOIN accounts a ON a.id = p.created_by WHERE p.team_id = ? ORDER BY p.id`, []any{teamID}},
			{"chatMessages", `SELECT c.match_id AS matchId, c.created_at AS createdAt, nullif(a.name, '') AS author, c.body
				FROM match_chat c LEFT JOIN accounts a ON a.id = c.account_id
				WHERE c.team_id = ?1 OR c.account_id = ?2 ORDER BY c.id`, []any{teamID, accountID}},
			{"surveyAnswers", `SELECT sv.title AS survey, r.answers, r.submitted_at AS submittedAt, nullif(a.name, '') AS submittedBy
				FROM survey_responses r JOIN surveys sv ON sv.id = r.survey_id LEFT JOIN accounts a ON a.id = r.submitted_by
				WHERE r.team_id = ? ORDER BY r.submitted_at`, []any{teamID}},
			// Without the judge's note, which the team sees nowhere else either.
			{"warnings", `SELECT w.issued_at AS issuedAt, p.name AS player, c.name AS category, c.penalty, w.revoked_at AS revokedAt
				FROM warnings w JOIN warning_categories c ON c.id = w.category_id LEFT JOIN players p ON p.id = w.player_id
				WHERE w.team_id = ? ORDER BY w.issued_at, w.id`, []any{teamID}},
		}...)
		if err := collectSections(ctx, tx, d.Sections, sections); err != nil {
			return err
		}
		return audit(ctx, tx, &accountID, "team.data_export", name, nil)
	})
	return d, err
}
