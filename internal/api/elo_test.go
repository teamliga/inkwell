package api

import (
	"fmt"
	"math"
	"net/http"
	"testing"
)

// A small season: two teams in division 1, one team in division 2, a qualifier
// team, and games that must or mustn't count.
const eloFixture = `
	INSERT INTO seasons (id, name, is_current, start_elo, k_factor, elo_includes_playoffs) VALUES
		(1, 'Saison 1', 0, 1000, 20, 0), (2, 'Saison 2', 1, 1200, 32, 1);
	INSERT INTO teams (id, slug, name) VALUES (1, 'crows', 'Soot Crows'), (2, 'bears', 'Bramble Badgers'),
		(3, 'ducks', 'Puddle Ducks'), (4, 'quali', 'Quali Team');
	INSERT INTO season_teams (season_id, team_id, division, is_qualifier) VALUES
		(2, 1, 1, 0), (2, 2, 1, 0), (2, 3, 2, 0), (2, 4, 1, 1), (1, 1, 1, 0), (1, 2, 1, 0);
	INSERT INTO players (id, slug, name) VALUES (1, 'ann', 'Ann'), (2, 'ben', 'Ben'), (3, 'cem', 'Cem'),
		(4, 'dana', 'dana'), (5, 'eve', 'Eve'), (6, 'finn', 'Finn'), (7, 'gus', 'Gus'),
		(8, 'hal', 'Hal'), (9, 'ida', 'Ida');
	-- Finn is on the qualifier team and never plays; Gus plays without a roster spot.
	-- Hal and Ida play without one only in matches that don't count.
	INSERT INTO rosters (season_id, player_id, team_id) VALUES
		(2, 1, 1), (2, 2, 2), (2, 3, 2), (2, 4, 1), (2, 5, 3), (2, 6, 4), (1, 1, 1), (1, 2, 2);
	INSERT INTO matchdays (id, season_id, no) VALUES (1, 2, 1), (2, 2, 2), (3, 1, 1);
	INSERT INTO matches (id, season_id, matchday_id, stage, team_a, team_b, scheduled_at, published, has_result) VALUES
		(1, 2, 1, 'regular', 1, 2, '2026-09-08T18:00:00Z', 1, 1),
		(2, 2, 2, 'regular', 2, 1, '2026-09-15T18:00:00Z', 1, 1),
		(3, 2, NULL, 'semi1', 1, 2, '2026-12-01T18:00:00Z', 1, 1),
		(4, 2, 2, 'regular', 1, 2, '2026-09-16T18:00:00Z', 0, 1),
		(5, 1, 3, 'regular', 1, 2, '2025-09-08T18:00:00Z', 1, 1),
		(6, 1, NULL, 'final', 1, 2, '2025-12-08T18:00:00Z', 1, 1),
		(7, 2, NULL, 'div1_relegation', 1, 2, '2026-12-08T18:00:00Z', 1, 1);
	INSERT INTO pairings (match_id, table_no, player_a, player_b) VALUES
		(1, 1, 1, 2), (1, 2, 4, 3), (2, 1, 2, 1), (2, 2, 7, 4), (3, 1, 1, 3), (4, 1, 1, 2), (5, 1, 1, 2), (6, 1, 2, 1), (7, 1, 1, 2),
		(7, 2, 8, 3), (6, 2, 9, 2);
	INSERT INTO games (match_id, table_no, game_no, a_on_play, winner, overtime, awarded) VALUES
		(1, 1, 1, 1, 'a', 0, 0),     -- Ann beats Ben
		(1, 1, 2, 0, 'a', 0, 1),     -- awarded: doesn't count
		(1, 2, 1, 1, 'draw', 1, 0),  -- Dana and Cem draw in overtime
		(2, 1, 1, 1, 'a', 0, 0),     -- Ben beats Ann
		(2, 2, 1, 1, 'a', 0, 0),     -- Gus beats Dana
		(3, 1, 1, 1, 'a', 0, 0),     -- playoff: Ann beats Cem, counts in Saison 2
		(4, 1, 1, 1, 'b', 0, 0),     -- not published
		(5, 1, 1, 1, 'a', 0, 0),     -- Saison 1: Ann beats Ben
		(6, 1, 1, 1, 'a', 0, 0),     -- Saison 1 final: doesn't count there
		(7, 1, 1, 1, 'a', 0, 0);     -- relegation: never counts, as on the original
`

func expected(a, b float64) float64 { return 1 / (1 + math.Pow(10, (b-a)/400)) }

func TestEloRanking(t *testing.T) {
	a, s := newTestAPI(t)
	exec(t, s, eloFixture)
	resp := getJSON[eloResponse](t, a, "/api/public/elo")

	// By hand, in playing order.
	ann, ben, cem, dana, gus := 1200.0, 1200.0, 1200.0, 1200.0, 1200.0
	ann, ben = ann+16, ben-16
	d := 32 * (0.5 - expected(dana, cem))
	dana, cem = dana+d, cem-d
	d = 32 * (1 - expected(ben, ann))
	ben, ann = ben+d, ann-d
	d = 32 * (1 - expected(gus, dana))
	gus, dana = gus+d, dana-d
	d = 32 * (1 - expected(ann, cem))
	ann, cem = ann+d, cem-d
	r := math.Round
	// Ann peaked after her first win. Dana and Cem round alike with as many games,
	// so the name decides, though Dana is a hair ahead: the original's order.

	if resp.Season == nil || *resp.Season != 2 || !resp.IsCurrent || resp.StartElo != 1200 || resp.KFactor != 32 ||
		!resp.IncludesPlayoffs || fmt.Sprint(resp.AvailableSeasons) != "[2 1]" {
		t.Fatalf("header = %+v", resp)
	}
	if len(resp.Divisions) != 2 || resp.Divisions[0].Division != "Division 1" || resp.Divisions[1].DivisionNo != 2 {
		t.Fatalf("divisions = %+v", resp.Divisions)
	}
	got := ""
	for _, p := range resp.Divisions[0].Players {
		got += fmt.Sprintf("%d %s %s %d %d/%d/%d/%d peak %d\n", p.Rank, p.Slug, p.TeamSlug, p.Elo,
			p.Games, p.Wins, p.Losses, p.Draws, p.Peak)
	}
	want := fmt.Sprintf("1 gus bears %d 1/1/0/0 peak %d\n", int(r(gus)), int(r(gus))) +
		fmt.Sprintf("2 ann crows %d 3/2/1/0 peak 1216\n", int(r(ann))) +
		fmt.Sprintf("3 ben bears %d 2/1/1/0 peak %d\n", int(r(ben)), int(r(ben))) +
		fmt.Sprintf("4 cem bears %d 2/0/1/1 peak 1200\n", int(r(cem))) +
		fmt.Sprintf("5 dana crows %d 2/0/1/1 peak 1200\n", int(r(dana)))
	if got != want {
		t.Errorf("division 1:\n%s\nwant\n%s", got, want)
	}
	// Eve has no games but a roster spot; Finn is on the qualifier team and left out.
	if p := resp.Divisions[1].Players; len(p) != 1 || p[0].Slug != "eve" || p[0].Elo != 1200 || p[0].Games != 0 {
		t.Errorf("division 2 = %+v", p)
	}
}

func TestEloRankingSeasonSettings(t *testing.T) {
	a, s := newTestAPI(t)
	exec(t, s, eloFixture)
	resp := getJSON[eloResponse](t, a, "/api/public/elo?season=1")
	// Saison 1: start 1000, K 20, the final left out.
	if resp.IsCurrent || resp.IncludesPlayoffs || resp.StartElo != 1000 || len(resp.Divisions) != 1 {
		t.Fatalf("header = %+v", resp)
	}
	p := resp.Divisions[0].Players
	if len(p) != 2 || p[0].Slug != "ann" || p[0].Elo != 1010 || p[0].Games != 1 || p[1].Elo != 990 {
		t.Errorf("players = %+v", p)
	}
	if rec := get(t, a, "/api/public/elo?season=9"); rec.Code != http.StatusNotFound {
		t.Errorf("unknown season = %d", rec.Code)
	}
}

func TestEloRankingEmpty(t *testing.T) {
	a, _ := newTestAPI(t)
	resp := getJSON[eloResponse](t, a, "/api/public/elo")
	if resp.Season != nil || resp.Divisions == nil || len(resp.Divisions) != 0 || resp.AvailableSeasons == nil {
		t.Fatalf("empty = %+v", resp)
	}
}

// On the seed, ratings are zero-sum per season and every player's games match
// their appearances.
func TestEloRankingSeed(t *testing.T) {
	a := seededAPI(t)
	for _, season := range []string{"1", "2"} {
		resp := getJSON[eloResponse](t, a, "/api/public/elo?season="+season)
		total, players := 0, 0
		for _, d := range resp.Divisions {
			for i, p := range d.Players {
				total += p.Elo
				players++
				if p.Rank != i+1 || p.Peak < p.Elo || p.Wins+p.Losses+p.Draws != p.Games {
					t.Errorf("season %s: %+v", season, p)
				}
			}
		}
		if diff := total - players*resp.StartElo; diff < -players || diff > players {
			t.Errorf("season %s: ratings sum to %d for %d players (rounding allows ±%d)", season, total, players, players)
		}
	}
}
