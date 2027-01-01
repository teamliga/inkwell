package store

import (
	"context"
	"database/sql"
	"errors"
)

// DachTableDetail is one table of a published duel result as it was played:
// the players and lists the result names, whatever rosters say later.
type DachTableDetail struct {
	No int
	// "table" for 1–4, "captain_decider" for the captains' Bo1.
	Kind             string
	PlayerA, PlayerB *Player
	InkA, InkB       *string
	Games            []DachGame
	// "a", "b" or "draw" (a Bo3 level when its time ran out).
	Outcome string
	// The side that conceded or forfeited, "" if played out.
	Forfeit string
}

type DachResultDetail struct {
	DachOutcome
	Tables []DachTableDetail
}

// currentDachResult is nil while the match has no current result: never
// published, or reopened.
func currentDachResult(ctx context.Context, q querier, matchID int64) (*DachResultDetail, error) {
	var id int64
	err := q.QueryRowContext(ctx, "SELECT id FROM dach_results WHERE match_id = ? AND superseded_at IS NULL", matchID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	o, err := dachOutcomeOf(ctx, q, matchID, id)
	if err != nil {
		return nil, err
	}
	d := &DachResultDetail{DachOutcome: o, Tables: []DachTableDetail{}}
	rows, err := q.QueryContext(ctx, `
		SELECT t.table_no, t.kind, pa.slug, pa.name, pa.nickname, pb.slug, pb.name, pb.nickname,
		       da.inks, db.inks, t.outcome, coalesce(t.forfeit, '')
		FROM dach_result_tables t
		LEFT JOIN players pa ON pa.id = t.player_a
		LEFT JOIN players pb ON pb.id = t.player_b
		LEFT JOIN deck_submissions da ON da.id = t.deck_a
		LEFT JOIN deck_submissions db ON db.id = t.deck_b
		WHERE t.result_id = ?
		ORDER BY t.table_no`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byNo := map[int]int{}
	for rows.Next() {
		var t DachTableDetail
		var slugA, nameA, slugB, nameB sql.NullString
		var nickA, nickB *string
		err := rows.Scan(&t.No, &t.Kind, &slugA, &nameA, &nickA, &slugB, &nameB, &nickB, &t.InkA, &t.InkB, &t.Outcome, &t.Forfeit)
		if err != nil {
			return nil, err
		}
		if slugA.Valid {
			t.PlayerA = &Player{Slug: slugA.String, Name: nameA.String, Nickname: nickA}
		}
		if slugB.Valid {
			t.PlayerB = &Player{Slug: slugB.String, Name: nameB.String, Nickname: nickB}
		}
		t.Games = []DachGame{}
		byNo[t.No] = len(d.Tables)
		d.Tables = append(d.Tables, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	games, err := q.QueryContext(ctx, `SELECT table_no, game_no, winner, coalesce(on_play, '') FROM dach_result_games
		WHERE result_id = ? ORDER BY table_no, game_no`, id)
	if err != nil {
		return nil, err
	}
	defer games.Close()
	for games.Next() {
		var no int
		var g DachGame
		if err := games.Scan(&no, &g.No, &g.Winner, &g.OnPlay); err != nil {
			return nil, err
		}
		if i, ok := byNo[no]; ok {
			d.Tables[i].Games = append(d.Tables[i].Games, g)
		}
	}
	return d, games.Err()
}
