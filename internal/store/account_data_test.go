package store

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func demoStore(t *testing.T) *Store {
	t.Helper()
	s := openTest(t)
	if _, err := s.SeedDemo(context.Background(), os.DirFS("../../testdata/demo")); err != nil {
		t.Fatal(err)
	}
	return s
}

// Every account of the demo league can be erased, whatever it did there, and
// nothing holds its address afterwards.
func TestEraseEveryDemoAccount(t *testing.T) {
	s, ctx, now := demoStore(t), context.Background(), time.Now()
	list, err := s.Accounts(ctx)
	if err != nil || len(list) < 5 {
		t.Fatalf("%d accounts, %v", len(list), err)
	}
	var admin Account
	for _, a := range list {
		if a.Email == "admin@example.org" {
			admin = a
		}
	}
	for _, a := range list {
		if a.ID == admin.ID {
			continue
		}
		if err := s.Audit(ctx, &a.ID, "account.login_failed", a.Email, map[string]any{"ip": "192.0.2.7"}); err != nil {
			t.Fatal(err)
		}
		if err := s.EraseAccount(ctx, a.ID, &admin.ID, now); err != nil {
			t.Fatalf("%s: %v", a.Email, err)
		}
		if _, err := s.AccountByID(ctx, a.ID); !errors.Is(err, ErrNoAccount) {
			t.Errorf("%s still exists: %v", a.Email, err)
		}
		if err := s.EraseAccount(ctx, a.ID, &admin.ID, now); !errors.Is(err, ErrNoAccount) {
			t.Errorf("erasing %s twice: %v", a.Email, err)
		}
		var left int
		if err := s.db.QueryRow(`SELECT (SELECT count(*) FROM audit_log WHERE instr(target, ?1) OR instr(detail, ?1) OR detail LIKE '%192.0.2.7%')
			+ (SELECT count(*) FROM accounts WHERE email = ?1) + (SELECT count(*) FROM judge_tests WHERE email = ?1)
			+ (SELECT count(*) FROM recruit_applications WHERE email = ?1)
			+ (SELECT count(*) FROM streamers WHERE account_id = ?2) + (SELECT count(*) FROM account_roles WHERE account_id = ?2)
			+ (SELECT count(*) FROM player_accounts WHERE account_id = ?2)`,
			a.Email, a.ID).Scan(&left); err != nil || left != 0 {
			t.Errorf("%s: %d traces left, %v", a.Email, left, err)
		}
	}
	if err := s.EraseAccount(ctx, admin.ID, nil, now); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("erasing the last admin: %v", err)
	}
	if v := names(t, s.db, "SELECT \"table\" FROM pragma_foreign_key_check"); len(v) != 0 {
		t.Errorf("foreign key violations in %v", v)
	}
	if list, err = s.Accounts(ctx); err != nil || len(list) != 1 {
		t.Errorf("accounts left: %v, %v", list, err)
	}
	if _, err := s.Invite(ctx, "manager@example.org", nil, nil, now); err != nil {
		t.Errorf("the address can't be invited again: %v", err)
	}
}

func TestEraseStreamer(t *testing.T) {
	s, ctx, now := demoStore(t), context.Background(), time.Now()
	a, err := s.AccountByEmail(ctx, "streamer@example.org")
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, s, `
		UPDATE streamers SET discord = 'demo#1', stream_url = 'https://demo.example/live', photo_path = 'uploads/streamers/x.png', source_id = 'streamer:1' WHERE id = 1;
		INSERT INTO streamer_twitch (streamer_id, broadcaster_id, login, tokens, expires_at, connected_at) VALUES (1, '9', 'demologin', x'01', '2027-01-01T00:00:00Z', '2026-12-01T00:00:00Z');
		UPDATE streams SET channel = 'own', co_streamer = 'demo-streamer' WHERE match_id = 122;
		UPDATE matches SET vod_url = 'https://www.twitch.tv/videos/1' WHERE id = 122;
		INSERT INTO twitch_channels (channel, broadcaster_id, login, tokens, expires_at, connected_at) VALUES ('ltd2', '8', 'ligakanal', x'01', '2027-01-01T00:00:00Z', '2026-12-01T00:00:00Z');
		UPDATE matches SET stream_url = 'https://twitch.tv/Frueher/' WHERE id = 121;
		UPDATE matches SET stream_url = 'https://www.twitch.tv/ligakanal' WHERE id = 120;
		INSERT INTO streamers (id, slug, name, created_at) VALUES (99, 'andere', 'Andere', '2026-11-08T14:00:00Z');
		INSERT INTO streams (match_id, streamer_id, co_streamer, claimed_at) VALUES (121, 99, 'altname', '2026-11-08T14:00:00Z'), (120, 99, 'Echo', '2026-11-08T14:00:00Z')
			ON CONFLICT (match_id) DO UPDATE SET streamer_id = 99, co_streamer = excluded.co_streamer;
		INSERT INTO contact_messages (created_at, topic, name, email, message) VALUES ('2026-12-01T00:00:00Z', 'other', 'Demo', 'streamer@example.org', 'Eine Nachricht an euch');
		DELETE FROM audit_log;
		INSERT INTO audit_log (action, target, detail) VALUES
			('streamer.update', 'Mittelname', '{"from":{"name":"Altname","twitch":"https://www.twitch.tv/alt"},"to":{"name":"Mittelname"}}'),
			('streamer.update', 'Demo-Streamer', '{"from":{"name":"Mittelname"},"to":{"name":"Demo-Streamer"}}'),
			('streamer.create', 'Altname', '{"slug":"demo-streamer"}'),
			('twitch.connect', 'Demo-Streamer', '{"channel":"own","login":"demologin"}'),
			('twitch.disconnect', 'Mittelname', '{"channel":"own","login":"frueher"}'),
			('match.update', 'E – F', '{"from":{"streamUrl":"https://www.twitch.tv/frueher","vodUrl":"https://www.twitch.tv/ligakanal"},"to":{"streamUrl":"–"}}'),
			('match.update', 'A – B', '{"from":{"streamer":"–"},"to":{"no":12345678901234567,"streamer":"Demo-Streamer"}}'),
			('match.update', 'C – D', '{"from":{"streamer":"–"},"to":{"streamer":"Demo-Streamer 2"}}'),
			('player.account_verify', 'Lina', '{"account":`+"'||?1||'"+`,"reason":"per Discord geprüft"}')`, a.ID)
	if err := s.EraseAccount(ctx, a.ID, nil, now); err != nil {
		t.Fatal(err)
	}
	const anon = `"Gelöschtes Konto"`
	want := []string{
		"Gelöschtes Konto", "Gelöschtes Konto", `Gelöschtes Konto {"slug":` + anon + `}`, `Gelöschtes Konto {"channel":"own","login":` + anon + `}`,
		`Gelöschtes Konto {"channel":"own","login":` + anon + `}`,
		`E – F {"from":{"streamUrl":` + anon + `,"vodUrl":"https://www.twitch.tv/ligakanal"},"to":{"streamUrl":"–"}}`,
		`A – B {"from":{"streamer":"–"},"to":{"no":12345678901234567,"streamer":` + anon + `}}`,
		`C – D {"from":{"streamer":"–"},"to":{"streamer":"Demo-Streamer 2"}}`, "Lina {}",
	}
	got := names(t, s.db, "SELECT target || coalesce(' ' || detail, '') FROM audit_log WHERE action <> 'account.erase' ORDER BY id")
	if !slices.Equal(got, want) {
		t.Errorf("log:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for query, want := range map[string]int{
		"SELECT count(*) FROM streamers WHERE id = 1 AND name = 'Gelöschtes Konto' AND slug = 'geloescht-1' AND NOT public AND edited_at IS NOT NULL": 1,
		`SELECT count(*) FROM streamers WHERE id = 1 AND coalesce(bio, photo_path, twitch, youtube, instagram, twitter_x, facebook, stream_url, discord,
			overlay_hash, active_match_id, account_id, publish_consent_at) IS NOT NULL`: 0,
		"SELECT count(*) FROM matches WHERE id = 121 AND stream_url IS NOT NULL":                                        0,
		"SELECT count(*) FROM matches WHERE id = 120 AND stream_url IS NOT NULL":                                        1,
		"SELECT count(*) FROM streams WHERE match_id = 121 AND co_streamer IS NULL":                                     1,
		"SELECT count(*) FROM streams WHERE match_id = 120 AND co_streamer = 'Echo'":                                    1,
		"SELECT count(*) FROM streamers WHERE id = 1 AND (erased_keys LIKE '%demo%' OR erased_keys LIKE '%name%')":      0,
		"SELECT count(*) FROM streamer_twitch":                                                                          0,
		"SELECT count(*) FROM streamer_slots WHERE streamer_id = 1":                                                     0,
		"SELECT count(*) FROM streams WHERE streamer_id = 1 AND match_id = 122 AND co_streamer IS NULL":                 1,
		"SELECT count(*) FROM streams x JOIN matches m ON m.id = x.match_id WHERE x.streamer_id = 1 AND NOT has_result": 0,
		"SELECT count(*) FROM matches WHERE id = 122 AND vod_url IS NOT NULL":                                           0,
		"SELECT count(*) FROM contact_messages WHERE email = 'streamer@example.org'":                                    0,
	} {
		if n := count(t, s, query); n != want {
			t.Errorf("%d rows, want %d: %s", n, want, query)
		}
	}
}

// A streamer called like an erased judge keeps their entries, and a pending
// registration its contact.
func TestEraseKeepsOthersEntries(t *testing.T) {
	s, ctx := demoStore(t), context.Background()
	a, err := s.AccountByEmail(ctx, "judge@example.org")
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, s, `UPDATE accounts SET name = 'Kim' WHERE id = ?1;
		UPDATE quali_registrations SET email = 'judge@example.org' WHERE status = 'pending';
		DELETE FROM audit_log;
		INSERT INTO audit_log (action, target, detail) VALUES
			('match.update', 'A – B', '{"to":{"judge":"Kim","streamer":"Kim"}}'),
			('judge_test.submit', 'Kim', '{"score":3}'),
			('streamer.create', 'Kim', '{"slug":"kim"}')`, a.ID)
	pending := count(t, s, "SELECT count(*) FROM quali_registrations WHERE email = 'judge@example.org'")
	if err := s.EraseAccount(ctx, a.ID, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	want := []string{`A – B {"to":{"judge":"Gelöschtes Konto","streamer":"Kim"}}`, `Gelöschtes Konto {"score":3}`, `Kim {"slug":"kim"}`}
	if got := names(t, s.db, "SELECT target || ' ' || detail FROM audit_log WHERE action <> 'account.erase' ORDER BY id"); !slices.Equal(got, want) {
		t.Errorf("log = %q, want %q", got, want)
	}
	if n := count(t, s, "SELECT count(*) FROM quali_registrations WHERE email = 'judge@example.org'"); pending == 0 || n != pending {
		t.Errorf("%d of %d pending registrations keep their contact", n, pending)
	}
}

func TestEraseFreesUpcomingMatches(t *testing.T) {
	s, ctx := demoStore(t), context.Background()
	a, err := s.AccountByEmail(ctx, "judge@example.org")
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, s, `UPDATE matches SET judge_id = ?1 WHERE id IN (SELECT min(id) FROM matches GROUP BY has_result)`, a.ID)
	judged := count(t, s, "SELECT count(*) FROM matches WHERE has_result AND judge_id = ?", a.ID)
	if err := s.EraseAccount(ctx, a.ID, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, "SELECT count(*) FROM matches WHERE NOT has_result AND judge_id = ?", a.ID); n != 0 {
		t.Errorf("still the judge of %d upcoming matches", n)
	}
	if n := count(t, s, "SELECT count(*) FROM matches WHERE judge_id = ?", a.ID); judged == 0 || n != judged {
		t.Errorf("%d of %d judged matches kept", n, judged)
	}
}

func TestExportHidesTestSolutions(t *testing.T) {
	s, ctx := openTest(t), context.Background()
	if _, err := s.Invite(ctx, "kim@example.org", nil, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	a, err := s.AccountByEmail(ctx, "kim@example.org")
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, s, `INSERT INTO judge_tests (token_hash, name, email, questions, max_score, pass_percent, created_at, expires_at, submitted_at, answers, score) VALUES
		(x'01', 'Kim', 'kim@example.org', '[{"prompt":"Offen?","options":["a","b"],"correct":[1],"points":2}]', 2, 80, '2026-12-01T10:00:00Z', '2027-01-01T10:00:00Z', NULL, NULL, NULL),
		(x'02', 'Kim', 'kim@example.org', '[{"prompt":"Fertig?","options":["a","b"],"correct":[1],"points":2}]', 2, 80, '2026-12-01T10:00:00Z', '2027-01-01T10:00:00Z', '2026-12-02T10:00:00Z', '[[1]]', 2)`)
	d, err := s.ExportAccountData(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	tests := d.Sections["judgeTests"]
	if len(tests) != 2 || tests[0]["questions"] != nil || tests[1]["questions"] != `[{"prompt":"Fertig?","options":["a","b"],"points":2}]` {
		t.Errorf("judge tests = %v", tests)
	}
}

func TestEraseLeavesOtherAddressesAlone(t *testing.T) {
	s, ctx, now := openTest(t), context.Background(), time.Now()
	for _, email := range []string{"kim@example.org", "joakim@example.org"} {
		if _, err := s.Invite(ctx, email, nil, nil, now); err != nil {
			t.Fatal(err)
		}
	}
	a, err := s.AccountByEmail(ctx, "kim@example.org")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.EraseAccount(ctx, a.ID, nil, now); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(names(t, s.db, "SELECT target FROM audit_log ORDER BY id"), "|")
	if want := ErasedAccountName + "|joakim@example.org|" + ErasedAccountName; got != want {
		t.Errorf("log targets = %q, want %q", got, want)
	}
}

func TestPruneAuditLog(t *testing.T) {
	s, ctx := openTest(t), context.Background()
	now := time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC)
	for _, e := range []struct {
		action string
		age    time.Time
	}{
		{"account.login", now.AddDate(0, 0, -AuditLoginDays-1)},
		{"account.login_failed", now.AddDate(0, 0, -AuditLoginDays-1)},
		{"account.login_failed", now.AddDate(0, 0, -AuditLoginDays+1)},
		{"team.update", now.AddDate(0, 0, -AuditLoginDays-1)},
		{"judge_test.submit", now.AddDate(0, 0, -AuditJudgeTestDays-1)},
		{"judge_test.submit", now.AddDate(0, 0, -AuditJudgeTestDays+1)},
		{"warning.create", now.AddDate(-WarningKeepYears, 0, -1)},
		{"room.warning", now.AddDate(-WarningKeepYears, 0, -1)},
		{"deduction.create", now.AddDate(-WarningKeepYears, 0, 1)},
		{"team.create", now.AddDate(-AuditKeepYears, 0, -1)},
		{"tournament.rating_season", now.AddDate(-AuditKeepYears, 0, -1)},
	} {
		if _, err := s.db.Exec("INSERT INTO audit_log (at, action) VALUES (?, ?)", stamp(e.age), e.action); err != nil {
			t.Fatal(err)
		}
	}
	n, err := s.PruneAuditLog(ctx, now)
	if err != nil || n != 6 {
		t.Fatalf("pruned %d, %v", n, err)
	}
	if got := strings.Join(names(t, s.db, "SELECT action FROM audit_log ORDER BY id"), " "); got != "account.login_failed team.update judge_test.submit deduction.create tournament.rating_season" {
		t.Errorf("kept %s", got)
	}
}
