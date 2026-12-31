package store

import (
	"context"
	"errors"
	"testing"

	"inkwell/internal/league"
	"inkwell/internal/roster"
)

func TestErasePlayerSeversAccountLinksAndGrants(t *testing.T) {
	s := dachAuthorityLeague(t)
	ctx := context.Background()
	admin, manager := ptr[int64](1), ptr[int64](2)
	mustExec(t, s, `INSERT INTO player_accounts (player_id, account_id, reason, verified_at, revoked_at)
		VALUES (2, 5, 'his old phone number 0170', '2027-01-01T00:00:00Z', '2027-01-02T00:00:00Z')`)
	if _, err := s.GrantDeputy(ctx, 4, 1, 4, 2, []roster.Permission{roster.PermResult}, manager, preseason); err != nil {
		t.Fatal(err)
	}
	mustExec(t, s, `INSERT INTO team_deputies (season_id, team_id, account_id, player_id, permissions, granted_at, revoked_at)
		VALUES (4, 1, 5, 2, '["result"]', '2027-01-01T00:00:00Z', '2027-01-02T00:00:00Z')`)

	if _, err := s.ErasePlayer(ctx, 2, admin); err != nil {
		t.Fatal(err)
	}
	if l, err := s.PlayerAccountOf(ctx, 2); err != nil || l != nil {
		t.Fatalf("link after erasure: %+v %v", l, err)
	}
	if got := rows(t, s, `SELECT count(*), count(account_id), count(revoked_at), count(CASE WHEN reason = 'Gelöschte Person' THEN 1 END)
		FROM player_accounts WHERE player_id = 2`); got != "2 0 2 2" {
		t.Errorf("links (rows, accounts, revoked, scrubbed) = %s", got)
	}
	if got := rows(t, s, `SELECT count(*), count(revoked_by) FROM player_accounts WHERE player_id = 2 AND revoked_at > '2027-01-02T00:00:00Z'`); got != "1 1" {
		t.Errorf("link revoked by the erasing admin (rows, by) = %s", got)
	}
	if got := rows(t, s, `SELECT count(*), count(account_id), count(revoked_at) FROM team_deputies WHERE player_id = 2`); got != "2 0 2" {
		t.Errorf("grants (rows, accounts, revoked) = %s", got)
	}
	if got := rows(t, s, `SELECT count(*) FROM audit_log WHERE detail LIKE '%Discord%' OR detail LIKE '%0170%'`); got != "0" {
		t.Errorf("%s log entries keep a reason", got)
	}
	if got := rows(t, s, `SELECT detail ->> 'account_links_revoked', detail ->> 'deputy_grants_revoked' FROM audit_log WHERE action = 'player.erase'`); got != "1 1" {
		t.Errorf("erase audit = %s", got)
	}
	if err := s.AuthorizeDACH(ctx, 4, 4, 1, roster.PermResult, inMD1); !errors.Is(err, roster.ErrForbidden) {
		t.Fatalf("deputy of an erased player: %v", err)
	}
	if _, err := s.VerifyPlayerAccount(ctx, 4, 2, "asked again", admin, inMD1); !errors.Is(err, ErrPlayerErased) {
		t.Fatalf("relinking an erased player: %v", err)
	}
	if _, err := s.VerifyPlayerAccount(ctx, 4, 3, "the account's real owner", admin, inMD1); err != nil {
		t.Fatalf("the freed account for another player: %v", err)
	}
}

func TestErasePlayerWithoutLinksLeavesNoAuthorityDetail(t *testing.T) {
	s := dachAuthorityLeague(t)
	if _, err := s.ErasePlayer(context.Background(), 3, ptr[int64](1)); err != nil {
		t.Fatal(err)
	}
	if got := rows(t, s, `SELECT detail IS NULL FROM audit_log WHERE action = 'player.erase'`); got != "1" {
		t.Errorf("erase audit detail null = %s", got)
	}
}

func TestVerifyPlayerAccountAfterAccountDeletion(t *testing.T) {
	s := dachAuthorityLeague(t)
	ctx := context.Background()
	mustExec(t, s, "DELETE FROM accounts WHERE id = 4")
	if got := rows(t, s, "SELECT count(*) FROM player_accounts WHERE player_id = 2 AND account_id IS NULL AND revoked_at IS NULL"); got != "1" {
		t.Fatalf("stale links = %s", got)
	}
	if l, err := s.PlayerAccountOf(ctx, 2); err != nil || l != nil {
		t.Fatalf("link of a deleted account: %+v %v", l, err)
	}
	id, err := s.VerifyPlayerAccount(ctx, 5, 2, "new account after deleting the old", ptr[int64](1), preseason)
	if err != nil {
		t.Fatalf("verifying a new account: %v", err)
	}
	if l, err := s.PlayerAccountOf(ctx, 2); err != nil || l == nil || l.ID != id || l.AccountID != 5 {
		t.Fatalf("new link: %+v %v", l, err)
	}
}

func TestTeamEntryRefusesManagerOfAnotherTeam(t *testing.T) {
	s := dachAuthorityLeague(t)
	ctx := context.Background()
	admin := ptr[int64](1)
	mustExec(t, s, "INSERT INTO teams (id, slug, name) VALUES (6, 'moles', 'Moles'), (7, 'voles', 'Voles')")
	mustExec(t, s, "INSERT INTO team_managers (team_id, account_id, added_at) VALUES (6, 3, '2027-01-01T00:00:00Z')")
	entry := TeamEntry{Division: 2}

	if err := s.SetTeamEntry(ctx, 6, 4, entry, admin); !errors.Is(err, ErrEntryManagerConflict) || !errors.Is(err, ErrStakeholderConflict) {
		t.Fatalf("team of another team's manager entered: %v", err)
	}
	if got := rows(t, s, "SELECT count(*) FROM season_teams WHERE team_id = 6"); got != "0" {
		t.Fatalf("refused entry left %s rows", got)
	}
	if got := rows(t, s, "SELECT count(*) FROM audit_log WHERE action = 'team.entry.create'"); got != "0" {
		t.Fatalf("refused entry audited: %s", got)
	}
	if err := s.SetTeamEntry(ctx, 6, 3, entry, admin); err != nil {
		t.Fatalf("legacy seasons share managers: %v", err)
	}
}

func TestTransitionPublishRefusesSharedManager(t *testing.T) {
	s := transitionFixture(t)
	ctx := context.Background()
	id := readyTransition(t, s)
	win := league.TieScore{TablesUpper: 4, TablesLower: 0, GamesUpper: 8, GamesLower: 0}
	for _, tie := range []string{league.TieDivision1Division2, league.TieDivision2Qualifier} {
		if err := s.RecordTransitionTie(ctx, id, tie, win, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(t, s, "INSERT INTO accounts (id, email, name, password_hash) VALUES (9, 'm@example.org', 'M', 'x')")
	mustExec(t, s, "INSERT INTO account_roles (account_id, role) VALUES (9, 'manager')")
	mustExec(t, s, "INSERT INTO team_managers (team_id, account_id, added_at) VALUES (?, 9, '2026-01-01T00:00:00Z'), (?, 9, '2026-01-01T00:00:00Z')",
		teamID(t, s, "a1"), teamID(t, s, "b2"))

	var conflict EntryManagerConflict
	if _, err := s.PublishTransition(ctx, id, nil); !errors.As(err, &conflict) || conflict.Team != "Team b2" {
		t.Fatalf("publish with a shared manager: %v", err)
	}
	if got := rows(t, s, "SELECT count(*) FROM season_teams WHERE season_id = 4"); got != "0" {
		t.Errorf("a refused publication entered %s teams", got)
	}
	if tr, _ := s.Transition(ctx, id); tr.Published != nil {
		t.Error("a refused publication was published")
	}
	mustExec(t, s, "DELETE FROM team_managers WHERE account_id = 9 AND team_id = ?", teamID(t, s, "b2"))
	if pub, err := s.PublishTransition(ctx, id, nil); err != nil || pub.Entered != 24 {
		t.Fatalf("publish once the manager is unshared: %+v %v", pub, err)
	}
}

func TestApplyOutcomeRefusesSharedManagerInDACHSeason(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	mustExec(t, s, "INSERT INTO seasons (id, name, starts_on, competition_format) VALUES (3, 'Saison 3', '2027-09-06', 'dach2027')")
	o, err := s.SeasonOutcome(ctx, season(t, s, 1))
	if err != nil || len(o.Div1) < 1 || len(o.Div2) < 1 {
		t.Fatalf("outcome %+v %v", o, err)
	}
	mustExec(t, s, "INSERT INTO accounts (id, email, name, password_hash) VALUES (99, 'shared@example.org', 'S', 'x')")
	mustExec(t, s, "INSERT INTO account_roles (account_id, role) VALUES (99, 'manager')")
	mustExec(t, s, "INSERT INTO team_managers (team_id, account_id, added_at) VALUES (?, 99, '2026-01-01T00:00:00Z'), (?, 99, '2026-01-01T00:00:00Z')",
		o.Div1[0].ID, o.Div2[0].ID)

	if _, err := s.ApplyOutcome(ctx, season(t, s, 1), 3, nil); !errors.Is(err, ErrEntryManagerConflict) {
		t.Fatalf("outcome with a shared manager: %v", err)
	}
	if got := rows(t, s, "SELECT count(*) FROM season_teams WHERE season_id = 3"); got != "0" {
		t.Errorf("a refused outcome entered %s teams", got)
	}
	if _, err := s.ApplyOutcome(ctx, season(t, s, 1), 2, nil); err != nil {
		t.Errorf("legacy Saison 2 keeps its shared managers: %v", err)
	}
}

func TestEnterQualifierWinnerRefusesSharedManagerInDACHSeason(t *testing.T) {
	s := seeded(t)
	ctx := context.Background()
	mustExec(t, s, "UPDATE tournaments SET status = 'complete', finished_at = '2026-11-08T20:00:00Z'")
	mustExec(t, s, "UPDATE seasons SET competition_format = 'dach2027' WHERE id = 2")
	se := season(t, s, 2)
	w, err := s.QualifierWinner(ctx, se.ID)
	if err != nil || w == nil {
		t.Fatalf("winner %+v, %v", w, err)
	}
	var other int64
	if err := s.db.QueryRow("SELECT team_id FROM season_teams WHERE season_id = 2 LIMIT 1").Scan(&other); err != nil {
		t.Fatal(err)
	}
	mustExec(t, s, "INSERT INTO accounts (id, email, name, password_hash) VALUES (99, 'shared@example.org', 'S', 'x')")
	mustExec(t, s, "INSERT INTO account_roles (account_id, role) VALUES (99, 'manager')")
	mustExec(t, s, "INSERT INTO team_managers (team_id, account_id, added_at) VALUES (?, 99, '2026-01-01T00:00:00Z'), (?, 99, '2026-01-01T00:00:00Z')",
		w.TeamID, other)

	if err := s.EnterQualifierWinner(ctx, se, nil); !errors.Is(err, ErrEntryManagerConflict) {
		t.Fatalf("qualifier winner with a shared manager: %v", err)
	}
	var left int
	if err := s.db.QueryRow("SELECT count(*) FROM season_teams WHERE season_id = 2 AND team_id = ?", w.TeamID).Scan(&left); err != nil || left != 0 {
		t.Errorf("refused entry left %d rows (%v)", left, err)
	}
}
