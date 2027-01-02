package store

import (
	"context"
	"database/sql"

	"inkwell/internal/league"
)

type Matchday struct {
	ID       int64   `json:"id"`
	SeasonID int64   `json:"season"`
	No       int     `json:"no"`
	DateFrom *string `json:"dateFrom"`
	DateTo   *string `json:"dateTo"`
	SetNo    *int    `json:"setNo"`
}

// Matchdays lists a season's matchdays in order, or every season's if seasonID is nil.
func (s *Store) Matchdays(ctx context.Context, seasonID *int64) ([]Matchday, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, season_id, no, date_from, date_to, set_no FROM matchdays
		WHERE ?1 IS NULL OR season_id = ?1
		ORDER BY season_id, no`, seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Matchday{}
	for rows.Next() {
		var md Matchday
		if err := rows.Scan(&md.ID, &md.SeasonID, &md.No, &md.DateFrom, &md.DateTo, &md.SetNo); err != nil {
			return nil, err
		}
		out = append(out, md)
	}
	return out, rows.Err()
}

// MatchSummary is a match as the calendar lists it. Games, scores and the result
// count only once the match is published, so an entered but unpublished result
// stays hidden.
type MatchSummary struct {
	ID          int64
	SeasonID    int64
	Stage       string
	MatchdayID  *int64
	MatchdayNo  *int
	Division    int
	TeamA       league.Team
	TeamB       league.Team
	ScheduledAt *string
	StreamURL   *string
	VodURL      *string
	Published   bool
	HasResult   bool
	// Being played; not while only the teams' confirmation is missing (InReview).
	IsLive   bool
	InReview bool
	Featured bool
	// The official score overrides the games, e.g. after a forfeit.
	Awarded  bool
	GamesA   int
	GamesB   int
	Deciders int
	// Games that went to overtime, drawn ones included.
	Overtime int
	// For a duel, GamesA and GamesB are its tables won.
	DuelResult
}

func (m MatchSummary) Final() bool { return m.HasResult && m.Published }

func (m MatchSummary) DivisionName() string { return league.DivisionName(m.Division, m.IsDuel) }

const matchSummaryQuery = `
	SELECT m.id, m.season_id, m.stage, m.matchday_id, md.no, sa.division,
	       ta.slug, ta.name, ta.logo_path IS NOT NULL, tb.slug, tb.name, tb.logo_path IS NOT NULL,
	       m.scheduled_at, ` + matchStreamLink + `, m.vod_url, m.published, m.has_result, m.is_live AND NOT m.in_review, m.is_live AND m.in_review, m.featured,
	       m.score_a IS NOT NULL,
	       COALESCE(m.score_a, COUNT(CASE WHEN g.winner = 'a' THEN 1 END)),
	       COALESCE(m.score_b, COUNT(CASE WHEN g.winner = 'b' THEN 1 END)),
	       COUNT(DISTINCT CASE WHEN g.table_no > 3 THEN g.table_no END),
	       COUNT(CASE WHEN g.overtime THEN 1 END), ` + duelColumns + `
	FROM matches m
	LEFT JOIN matchdays md ON md.id = m.matchday_id
	JOIN season_teams sa ON sa.season_id = m.season_id AND sa.team_id = m.team_a
	JOIN teams ta ON ta.id = m.team_a
	JOIN teams tb ON tb.id = m.team_b
	LEFT JOIN games g ON g.match_id = m.id AND m.published` + duelJoin

func scanMatchSummary(row interface{ Scan(...any) error }) (MatchSummary, error) {
	var m MatchSummary
	err := row.Scan(append([]any{&m.ID, &m.SeasonID, &m.Stage, &m.MatchdayID, &m.MatchdayNo, &m.Division,
		&m.TeamA.Slug, &m.TeamA.Name, &m.TeamA.HasLogo, &m.TeamB.Slug, &m.TeamB.Name, &m.TeamB.HasLogo,
		&m.ScheduledAt, &m.StreamURL, &m.VodURL, &m.Published, &m.HasResult, &m.IsLive, &m.InReview, &m.Featured,
		&m.Awarded, &m.GamesA, &m.GamesB, &m.Deciders, &m.Overtime}, m.scanInto()...)...)
	m.HasResult, m.GamesA, m.GamesB = m.score(m.HasResult, m.GamesA, m.GamesB)
	if m.IsDuel {
		m.Awarded = m.NoShow != ""
		m.Deciders = m.captainDeciders()
	}
	if !m.Published {
		// score_a/score_b aren't public before the result is either.
		m.Awarded, m.GamesA, m.GamesB, m.Deciders = false, 0, 0, 0
		m.DuelResult = DuelResult{IsDuel: m.IsDuel}
	}
	return m, err
}

// Matches lists a season's matches, or every season's if seasonID is nil, by date;
// undated ones come last.
func (s *Store) Matches(ctx context.Context, seasonID *int64) ([]MatchSummary, error) {
	rows, err := s.db.QueryContext(ctx, matchSummaryQuery+`
		WHERE ?1 IS NULL OR m.season_id = ?1
		GROUP BY m.id
		ORDER BY m.season_id, m.scheduled_at IS NULL, m.scheduled_at, m.id`, seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MatchSummary{}
	for rows.Next() {
		m, err := scanMatchSummary(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

type Player struct {
	Slug     string
	Name     string
	Nickname *string
	// Set only where a page shows the player's photo: relative to the data
	// directory.
	Photo *string
}

type Game struct {
	No       int
	AOnPlay  *bool
	Winner   string // "a", "b" or "draw"
	Awarded  bool
	Overtime bool
}

// Table is one pairing of a match: tables 1-3, then deciders.
type Table struct {
	No      int
	PlayerA *Player
	PlayerB *Player
	InkA    *string
	InkB    *string
	DeckA   *int64
	DeckB   *int64
	Games   []Game
}

func (t Table) IsDecider() bool { return t.No > 3 }

type MatchDetail struct {
	MatchSummary
	SeasonName string
	Matchday   *Matchday
	// The pinned competition format: "" for legacy, "dach2027" for a duel.
	Format string
	// Empty until the match is published: the lineup and inks are revealed with it.
	Tables []Table
	// A dach2027 match's current published result; nil before publication and
	// while reopened. Tables stays empty for a duel.
	Dach *DachResultDetail
}

// Match is nil if there is no match with that id.
func (s *Store) Match(ctx context.Context, id int64) (*MatchDetail, error) {
	m, err := scanMatchSummary(s.db.QueryRowContext(ctx, matchSummaryQuery+" WHERE m.id = ? GROUP BY m.id", id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d := &MatchDetail{MatchSummary: m, Tables: []Table{}}
	err = s.db.QueryRowContext(ctx, "SELECT name FROM seasons WHERE id = ?", m.SeasonID).Scan(&d.SeasonName)
	if err != nil {
		return nil, err
	}
	var format sql.NullString
	if err := s.db.QueryRowContext(ctx, "SELECT competition_format FROM matches WHERE id = ?", id).Scan(&format); err != nil {
		return nil, err
	}
	if format.Valid && format.String != "legacy" {
		d.Format = format.String
	}
	if m.MatchdayID != nil {
		md := &Matchday{}
		err := s.db.QueryRowContext(ctx, "SELECT id, season_id, no, date_from, date_to, set_no FROM matchdays WHERE id = ?",
			*m.MatchdayID).Scan(&md.ID, &md.SeasonID, &md.No, &md.DateFrom, &md.DateTo, &md.SetNo)
		if err != nil {
			return nil, err
		}
		d.Matchday = md
	}
	if d.Format == "dach2027" {
		if m.Published {
			d.Dach, err = currentDachResult(ctx, s.db, id)
		}
		return d, err
	}
	if !m.Published {
		return d, nil
	}
	if d.Tables, err = s.tables(ctx, id); err != nil {
		return nil, err
	}
	return d, nil
}

func (s *Store) tables(ctx context.Context, matchID int64) ([]Table, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.table_no, pa.slug, pa.name, pa.nickname, pb.slug, pb.name, pb.nickname,
		       p.ink_a, p.ink_b, p.deck_a, p.deck_b
		FROM pairings p
		LEFT JOIN players pa ON pa.id = p.player_a
		LEFT JOIN players pb ON pb.id = p.player_b
		WHERE p.match_id = ?
		ORDER BY p.table_no`, matchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tables := []Table{}
	for rows.Next() {
		var t Table
		var slugA, nameA, slugB, nameB sql.NullString
		var nickA, nickB *string
		err := rows.Scan(&t.No, &slugA, &nameA, &nickA, &slugB, &nameB, &nickB, &t.InkA, &t.InkB, &t.DeckA, &t.DeckB)
		if err != nil {
			return nil, err
		}
		if slugA.Valid {
			t.PlayerA = &Player{Slug: slugA.String, Name: nameA.String, Nickname: nickA}
		}
		if slugB.Valid {
			t.PlayerB = &Player{Slug: slugB.String, Name: nameB.String, Nickname: nickB}
		}
		t.Games = []Game{}
		tables = append(tables, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	games, err := s.db.QueryContext(ctx, `
		SELECT table_no, game_no, a_on_play, winner, awarded, overtime FROM games
		WHERE match_id = ? ORDER BY table_no, game_no`, matchID)
	if err != nil {
		return nil, err
	}
	defer games.Close()
	byNo := make(map[int]*Table, len(tables))
	for i := range tables {
		byNo[tables[i].No] = &tables[i]
	}
	for games.Next() {
		var tableNo int
		var g Game
		if err := games.Scan(&tableNo, &g.No, &g.AOnPlay, &g.Winner, &g.Awarded, &g.Overtime); err != nil {
			return nil, err
		}
		if t := byNo[tableNo]; t != nil {
			t.Games = append(t.Games, g)
		}
	}
	return tables, games.Err()
}

// TeamName is "" if no team has this slug.
func (s *Store) TeamName(ctx context.Context, slug string) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx, "SELECT name FROM teams WHERE slug = ?", slug).Scan(&name)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return name, err
}
