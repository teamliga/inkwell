package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"inkwell/internal/roster"
)

// dachAuthorityLeague adds to dachLeague accounts 6 and 7 for players 3 and
// 4, rosters 1–6 on team 1 and 11–16 on team 2, and verifies account 4 as
// player 2's.
func dachAuthorityLeague(t *testing.T) *Store {
	t.Helper()
	s := dachLeague(t)
	mustExec(t, s, `INSERT INTO accounts (id, email, name, password_hash) VALUES
		(6, 'p3@example.org', 'P3', 'x'), (7, 'p4@example.org', 'P4', 'x')`)
	mustJoin(t, s, 1, preseason, span(1, 6)...)
	mustJoin(t, s, 2, preseason, span(11, 16)...)
	if _, err := s.VerifyPlayerAccount(context.Background(), 4, 2, "confirmed on Discord", ptr[int64](1), preseason); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPlayerAccountVerification(t *testing.T) {
	s := dachAuthorityLeague(t)
	ctx := context.Background()
	admin, manager := ptr[int64](1), ptr[int64](2)

	if _, err := s.VerifyPlayerAccount(ctx, 6, 3, "manager says so", manager, preseason); !errors.Is(err, roster.ErrForbidden) {
		t.Fatalf("manager verifies: %v", err)
	}
	if _, err := s.VerifyPlayerAccount(ctx, 6, 3, "  ", admin, preseason); !errors.Is(err, ErrVerificationReason) {
		t.Fatalf("no reason: %v", err)
	}
	if _, err := s.VerifyPlayerAccount(ctx, 5, 2, "second account", admin, preseason); !errors.Is(err, ErrPlayerAccountTaken) {
		t.Fatalf("second account for a player: %v", err)
	}
	if _, err := s.VerifyPlayerAccount(ctx, 4, 3, "second player", admin, preseason); !errors.Is(err, ErrPlayerAccountTaken) {
		t.Fatalf("second player for an account: %v", err)
	}
	first, _ := s.PlayerAccountOf(ctx, 2)
	again, err := s.VerifyPlayerAccount(ctx, 4, 2, "again", admin, preseason)
	if err != nil || first == nil || again != first.ID {
		t.Fatalf("verifying again: %d %v (first %+v)", again, err, first)
	}

	if _, err := s.GrantDeputy(ctx, 4, 1, 6, 3, []roster.Permission{roster.PermResult}, manager, preseason); !errors.Is(err, ErrPlayerAccountUnverified) {
		t.Fatalf("grant without a verified link: %v", err)
	}
	if _, err := s.GrantDeputy(ctx, 4, 1, 4, 3, []roster.Permission{roster.PermResult}, manager, preseason); !errors.Is(err, ErrPlayerAccountUnverified) {
		t.Fatalf("grant for another player than the account's: %v", err)
	}
	if _, err := s.GrantDeputy(ctx, 4, 1, 4, 2, []roster.Permission{roster.PermResult}, manager, preseason); err != nil {
		t.Fatal(err)
	}
	if err := s.AuthorizeDACH(ctx, 4, 4, 1, roster.PermResult, inMD1); err != nil {
		t.Fatalf("verified deputy: %v", err)
	}

	if err := s.RevokePlayerAccount(ctx, 4, 2, "account sold", manager, inMD1); !errors.Is(err, roster.ErrForbidden) {
		t.Fatalf("manager revokes the link: %v", err)
	}
	if err := s.RevokePlayerAccount(ctx, 4, 2, "account sold", admin, inMD1); err != nil {
		t.Fatal(err)
	}
	if err := s.AuthorizeDACH(ctx, 4, 4, 1, roster.PermResult, inMD1.Add(time.Hour)); !errors.Is(err, roster.ErrForbidden) {
		t.Fatalf("deputy after the link was revoked: %v", err)
	}
	if deps, _ := s.TeamDeputies(ctx, 4, 1); len(deps) != 0 {
		t.Fatalf("grant outlived the link: %+v", deps)
	}
	var audited int
	if err := s.db.QueryRow(`SELECT count(*) FROM audit_log WHERE action IN ('player.account_verify', 'player.account_revoke')`).Scan(&audited); err != nil || audited != 2 {
		t.Fatalf("audit entries: %d %v", audited, err)
	}
}

func TestDACHAuthorityStaysWithOneTeam(t *testing.T) {
	s := dachAuthorityLeague(t)
	ctx := context.Background()
	admin, manager1 := ptr[int64](1), ptr[int64](2)

	if _, err := s.VerifyPlayerAccount(ctx, 3, 3, "the rival manager plays for us", admin, preseason); !errors.Is(err, ErrStakeholderConflict) {
		t.Fatalf("other team's manager verified as our player: %v", err)
	}
	if _, err := s.VerifyPlayerAccount(ctx, 3, 7, "the rival manager's own player", admin, preseason); err != nil {
		t.Fatal(err)
	}
	if _, err := join(t, s, 1, 7, nil, manager1, preseason); !errors.Is(err, ErrStakeholderConflict) {
		t.Fatalf("other team's manager's player taken on: %v", err)
	}
	if err := s.AuthorizeDACH(ctx, 3, 4, 2, roster.PermRoster, preseason); err != nil {
		t.Fatalf("refused join stripped the rival manager: %v", err)
	}

	if _, _, err := s.AddManager(ctx, 2, "p2@example.org", admin, preseason); !errors.Is(err, ErrStakeholderConflict) {
		t.Fatalf("verified player made the other team's manager: %v", err)
	}
	if _, err := s.GrantDeputy(ctx, 4, 1, 4, 2, []roster.Permission{roster.PermResult}, manager1, preseason); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AddManager(ctx, 2, "p2@example.org", admin, preseason); !errors.Is(err, ErrStakeholderConflict) {
		t.Fatalf("deputy made the other team's manager: %v", err)
	}

	// A manager link from before these checks, which no write path makes now.
	mustExec(t, s, "INSERT INTO team_managers (team_id, account_id, added_at) VALUES (2, 4, '2027-01-01T00:00:00Z')")
	mustExec(t, s, "INSERT INTO account_roles (account_id, role) VALUES (4, 'manager')")
	if _, err := s.GrantDeputy(ctx, 4, 1, 4, 2, []roster.Permission{roster.PermLineup}, manager1, inMD1); !errors.Is(err, ErrStakeholderConflict) {
		t.Fatalf("the other team's manager granted as deputy: %v", err)
	}
	for _, team := range []int64{1, 2} {
		if err := s.AuthorizeDACH(ctx, 4, 4, team, roster.PermResult, inMD1); !errors.Is(err, roster.ErrForbidden) {
			t.Fatalf("account serving both teams acts for team %d: %v", team, err)
		}
	}
	if err := s.AuthorizeDACH(ctx, 2, 4, 1, roster.PermResult, inMD1); err != nil {
		t.Fatalf("the other accounts keep their rights: %v", err)
	}
	if err := s.AuthorizeDACH(ctx, 1, 4, 2, roster.PermResult, inMD1); err != nil {
		t.Fatalf("admin: %v", err)
	}
}

func TestDACHTransferOfVerifiedDeputy(t *testing.T) {
	s := dachAuthorityLeague(t)
	ctx := context.Background()
	admin, manager := ptr[int64](1), ptr[int64](2)
	mustJoin(t, s, 3, preseason, span(21, 26)...)
	if _, err := s.GrantDeputy(ctx, 4, 1, 4, 2, []roster.Permission{roster.PermResult}, manager, preseason); err != nil {
		t.Fatal(err)
	}
	if _, err := join(t, s, 3, 2, nil, admin, inMD1); err != nil {
		t.Fatalf("admin moves a verified deputy across divisions: %v", err)
	}
	if err := s.AuthorizeDACH(ctx, 4, 4, 1, roster.PermResult, inMD1.Add(time.Hour)); !errors.Is(err, roster.ErrForbidden) {
		t.Fatalf("grant on the old team after the transfer: %v", err)
	}
}

func TestDACHOneAccountPerPlayerDeputy(t *testing.T) {
	s := dachAuthorityLeague(t)
	ctx := context.Background()
	manager := ptr[int64](2)

	// A grant from before verification existed, for another account of player 2.
	mustExec(t, s, `INSERT INTO team_deputies (season_id, team_id, account_id, player_id, permissions, granted_at)
		VALUES (4, 1, 5, 2, '["result"]', '2027-02-01T00:00:00Z')`)
	if err := s.AuthorizeDACH(ctx, 5, 4, 1, roster.PermResult, inMD1); !errors.Is(err, roster.ErrForbidden) {
		t.Fatalf("unverified legacy grant counts: %v", err)
	}
	if _, err := s.GrantDeputy(ctx, 4, 1, 4, 2, []roster.Permission{roster.PermResult}, manager, preseason); !errors.Is(err, ErrDeputyTaken) {
		t.Fatalf("second account deputizing for one player: %v", err)
	}
	if err := s.RevokeDeputy(ctx, 4, 1, 5, manager, preseason); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GrantDeputy(ctx, 4, 1, 4, 2, []roster.Permission{roster.PermResult}, manager, preseason); err != nil {
		t.Fatalf("grant once the old one is gone: %v", err)
	}
}

func TestDACHDeputyCannotRemoveAnotherDeputy(t *testing.T) {
	s := dachAuthorityLeague(t)
	ctx := context.Background()
	admin, manager, deputy := ptr[int64](1), ptr[int64](2), ptr[int64](4)
	if _, err := s.VerifyPlayerAccount(ctx, 6, 3, "confirmed on Discord", admin, preseason); err != nil {
		t.Fatal(err)
	}
	for _, g := range []struct{ account, player int64 }{{4, 2}, {6, 3}} {
		if _, err := s.GrantDeputy(ctx, 4, 1, g.account, g.player, []roster.Permission{roster.PermRoster}, manager, preseason); err != nil {
			t.Fatal(err)
		}
	}

	if err := s.LeaveDACHRoster(ctx, 4, 1, 3, deputy, preseason); !errors.Is(err, ErrDeputyRemoval) || !errors.Is(err, roster.ErrForbidden) {
		t.Fatalf("deputy removes another deputy: %v", err)
	}
	if _, err := join(t, s, 1, 7, ptr[int64](3), deputy, preseason); !errors.Is(err, ErrDeputyRemoval) {
		t.Fatalf("deputy swaps out another deputy: %v", err)
	}
	if deps, _ := s.TeamDeputies(ctx, 4, 1); len(deps) != 2 {
		t.Fatalf("a refused removal touched the grants: %+v", deps)
	}
	if err := s.LeaveDACHRoster(ctx, 4, 1, 5, deputy, preseason); err != nil {
		t.Fatalf("deputy removes a plain player: %v", err)
	}
	if err := s.LeaveDACHRoster(ctx, 4, 1, 3, manager, preseason); err != nil {
		t.Fatalf("manager removes a deputy: %v", err)
	}
	if err := s.LeaveDACHRoster(ctx, 4, 1, 2, deputy, preseason); err != nil {
		t.Fatalf("deputy leaves themselves: %v", err)
	}
}
