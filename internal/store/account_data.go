package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// What a person with an account can ask for: a copy of what is stored about
// them (DSGVO Art. 15) and its deletion (Art. 17).

var ErrLastAdmin = errors.New("the last active admin account can't be erased")

// ErasedAccountName is who the activity log names for an erased account.
const ErasedAccountName = "Gelöschtes Konto"

const (
	// AuditLoginDays is how long the log keeps logins and failed logins, the
	// only entries with an IP address.
	AuditLoginDays = 90
	// AuditKeepYears is how long it keeps everything else: the regular
	// limitation period (§ 195 BGB).
	AuditKeepYears = 3
)

// AuditJudgeTestDays is how long the log names judge candidates and their
// results: as long as the test itself is kept.
const AuditJudgeTestDays = JudgeTestKeepDays

// PruneAuditLog deletes log entries past their retention, except a
// qualifier's rating assignment, which TournamentRatingSeason reads from the log.
func (s *Store) PruneAuditLog(ctx context.Context, now time.Time) (int64, error) {
	var n int64
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM audit_log
			WHERE (action IN ('account.login', 'account.login_failed') AND at < ?)
			   OR (action IN ('judge_test.create', 'judge_test.submit', 'judge_test.delete') AND at < ?)
			   OR (action <> 'tournament.rating_season' AND at < ?)`,
			stamp(now.AddDate(0, 0, -AuditLoginDays)), stamp(now.AddDate(0, 0, -AuditJudgeTestDays)), stamp(now.AddDate(-AuditKeepYears, 0, 0)))
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}

// EraseAccount anonymises an account for good: its email, name, password,
// roles and everything only it owns go, also what was sent under its address
// (messages, applications, contest entries), and the activity log no longer
// names it. What it did for the league (results entered, decks approved, chat
// messages, streams) stays without a name; matches still to come lose their
// judge or streamer. A team's pending qualifier registration keeps its contact
// until it is decided or pruned: without one it can't be approved.
func (s *Store) EraseAccount(ctx context.Context, id int64, by *int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		a, err := scanAccount(ctx, tx, "id = ?", id)
		if err != nil {
			return err
		}
		if a.HasRole("admin") {
			var others bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM accounts a JOIN account_roles r ON r.account_id = a.id
				WHERE r.role = 'admin' AND a.id <> ? AND a.disabled_at IS NULL AND a.password_hash IS NOT NULL)`, id).Scan(&others); err != nil {
				return err
			}
			if !others {
				return ErrLastAdmin
			}
		}
		accountKeys, err := accountKeys(ctx, tx, a)
		if err != nil {
			return err
		}
		streamerKeys, err := eraseStreamer(ctx, tx, id, now)
		if err != nil {
			return err
		}
		at := stamp(now)
		steps := []struct {
			query string
			args  []any
		}{
			{"DELETE FROM sessions WHERE account_id = ?", []any{id}},
			{"DELETE FROM tokens WHERE account_id = ?", []any{id}},
			{"DELETE FROM account_roles WHERE account_id = ?", []any{id}},
			{"DELETE FROM team_managers WHERE account_id = ?", []any{id}},
			{"DELETE FROM judge_slots WHERE account_id = ?", []any{id}},
			{"DELETE FROM kit_addresses WHERE account_id = ?", []any{id}},
			{"DELETE FROM twitch_oauth_states WHERE account_id = ?", []any{id}},
			{"DELETE FROM recruit_applications WHERE lower(trim(email)) = ?", []any{a.Email}},
			{"DELETE FROM judge_tests WHERE lower(trim(email)) = ?", []any{a.Email}},
			{"DELETE FROM contact_messages WHERE email = ?", []any{a.Email}},
			{"DELETE FROM contest_entries WHERE lower(trim(email)) = ?", []any{a.Email}},
			{"UPDATE quali_registrations SET email = NULL, manager_name = NULL, discord = NULL WHERE lower(trim(email)) = ? AND status <> 'pending'", []any{a.Email}},
			{"UPDATE matches SET judge_id = NULL WHERE judge_id = ? AND NOT has_result", []any{id}},
			{`UPDATE player_accounts SET revoked_at = coalesce(revoked_at, max(?, verified_at)), account_id = NULL, reason = ?
				WHERE account_id = ?`, []any{at, ErasedAccountName, id}},
			{"UPDATE team_deputies SET revoked_at = coalesce(revoked_at, max(?, granted_at)), account_id = NULL WHERE account_id = ?", []any{at, id}},
			{`UPDATE audit_log SET detail = json_remove(detail, '$.account', '$.name', '$.reason')
				WHERE json_extract(detail, '$.account') = ?`, []any{id}},
			{"UPDATE audit_log SET detail = NULL WHERE action = 'account.login_failed' AND (account_id = ? OR target = ?)", []any{id, a.Email}},
			{`UPDATE accounts SET email = ?, name = '', password_hash = NULL, password_at = NULL,
				disabled_at = coalesce(disabled_at, ?), erased_at = ? WHERE id = ?`, []any{fmt.Sprintf("geloescht-%d", id), at, at, id}},
		}
		for _, st := range steps {
			if _, err := tx.ExecContext(ctx, st.query, st.args...); err != nil {
				return err
			}
		}
		if err := scrubAuditEmail(ctx, tx, a.Email); err != nil {
			return err
		}
		if err := scrubAuditNames(ctx, tx, accountKeys, streamerKeys); err != nil {
			return err
		}
		return audit(ctx, tx, by, "account.erase", ErasedAccountName, map[string]any{"account": id})
	})
}

// identityKey makes names and links comparable: a link's spelling varies
// between the profile, the matches, the log and the original site.
func identityKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if !strings.Contains(s, "/") {
		return s
	}
	s = strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "www."), "m.")
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimRight(s, "/")
}

type identityKeys map[string]bool

func (k identityKeys) add(values ...string) {
	for _, v := range values {
		if v = identityKey(v); v == "" || v == "–" {
			continue
		}
		k[v] = true
		if login, ok := strings.CutPrefix(v, "twitch.tv/"); ok && !strings.Contains(login, "/") {
			k[login] = true
		}
	}
}

func (k identityKeys) has(v *string) bool { return v != nil && k[identityKey(*v)] }

func (k identityKeys) addAll(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	values, err := textValues(ctx, tx, query, args...)
	k.add(values...)
	return err
}

func textValues(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v *string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		if v != nil {
			out = append(out, *v)
		}
	}
	return out, rows.Err()
}

func accountKeys(ctx context.Context, tx *sql.Tx, a *Account) (identityKeys, error) {
	k := identityKeys{}
	k.add(a.Name)
	return k, k.addAll(ctx, tx, "SELECT name FROM judge_tests WHERE lower(trim(email)) = ?", a.Email)
}

// streamerKeys are the names, links and Twitch logins the profile has or once
// had, as far as the log knows. The league's own channels aren't among them.
func streamerKeys(ctx context.Context, tx *sql.Tx, id int64) (identityKeys, error) {
	k := identityKeys{}
	const former = `WITH RECURSIVE former(name) AS (
			SELECT name FROM streamers WHERE id = ?1
			UNION SELECT json_extract(l.detail, '$.from.name') FROM audit_log l JOIN former f ON l.target = f.name
				WHERE l.action = 'streamer.update' AND json_extract(l.detail, '$.from.name') IS NOT NULL) `
	for _, query := range []string{
		former + "SELECT name FROM former",
		former + `SELECT j.atom FROM audit_log l JOIN former f ON l.target = f.name, json_tree(l.detail) j
			WHERE l.action = 'streamer.update' AND j.key IN ('twitch', 'youtube', 'instagram', 'twitterX', 'facebook', 'streamUrl')`,
		former + `SELECT 'twitch.tv/' || json_extract(l.detail, '$.login') FROM audit_log l JOIN former f ON l.target = f.name
			WHERE l.action IN ('twitch.connect', 'twitch.disconnect') AND json_extract(l.detail, '$.channel') = 'own'`,
		"SELECT 'twitch.tv/' || login FROM streamer_twitch WHERE streamer_id = ?1",
		"SELECT m.stream_url FROM streams x JOIN matches m ON m.id = x.match_id WHERE x.streamer_id = ?1 AND x.channel = 'own'",
		`SELECT v.value FROM streamers s, json_each(json_array(s.slug, s.source_id, s.twitch, s.youtube, s.instagram, s.twitter_x,
			s.facebook, s.stream_url)) v WHERE s.id = ?1`,
	} {
		if err := k.addAll(ctx, tx, query, id); err != nil {
			return nil, err
		}
	}
	league, err := textValues(ctx, tx, "SELECT login FROM twitch_channels")
	if err != nil {
		return nil, err
	}
	for _, login := range league {
		delete(k, identityKey(login))
		delete(k, "twitch.tv/"+identityKey(login))
	}
	return k, nil
}

// ErasedStreamers recognises erased streamers in data from outside, without
// keeping who they were: it holds only hashes of their names and links.
type ErasedStreamers map[string]bool

func (e ErasedStreamers) Has(v string) bool { return e[erasedHash(identityKey(v))] }

func erasedHash(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func (s *Store) ErasedStreamers(ctx context.Context) (ErasedStreamers, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT j.value FROM streamers st, json_each(st.erased_keys) j")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := ErasedStreamers{}
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return nil, err
		}
		out[h] = true
	}
	return out, rows.Err()
}

// eraseStreamer empties the account's streamer profile and returns the keys it
// was known by. The row stays: past streams need one.
func eraseStreamer(ctx context.Context, tx *sql.Tx, accountID int64, now time.Time) (identityKeys, error) {
	var id int64
	err := tx.QueryRowContext(ctx, "SELECT id FROM streamers WHERE account_id = ?", accountID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	keys, err := streamerKeys(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := clearStreamerOnMatches(ctx, tx, id, keys); err != nil {
		return nil, err
	}
	const upcoming = "SELECT x.match_id FROM streams x JOIN matches m ON m.id = x.match_id WHERE x.streamer_id = ?1 AND NOT m.has_result"
	for _, query := range []string{
		"DELETE FROM streamer_twitch WHERE streamer_id = ?1",
		"DELETE FROM streamer_slots WHERE streamer_id = ?1",
		"DELETE FROM streamer_onboarding WHERE streamer_id = ?1",
		"UPDATE streamer_payouts SET note = NULL WHERE streamer_id = ?1",
		"DELETE FROM caster_links WHERE match_id IN (" + upcoming + ")",
		"DELETE FROM streams WHERE match_id IN (" + upcoming + ")",
	} {
		if _, err := tx.ExecContext(ctx, query, id); err != nil {
			return nil, err
		}
	}
	hashes := make([]string, 0, len(keys))
	for k := range keys {
		hashes = append(hashes, erasedHash(k))
	}
	slices.Sort(hashes)
	erased, err := json.Marshal(hashes)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE streamers SET account_id = NULL, slug = ?, name = ?, bio = NULL, photo_path = NULL,
		twitch = NULL, youtube = NULL, instagram = NULL, twitter_x = NULL, facebook = NULL, stream_url = NULL, discord = NULL,
		public = 0, overlay_hash = NULL, active_match_id = NULL, publish_consent_at = NULL, publish_consent_by = NULL, edited_at = ?,
		erased_keys = ? WHERE id = ?`, fmt.Sprintf("geloescht-%d", id), ErasedAccountName, stamp(now), string(erased), id)
	return keys, err
}

// clearStreamerOnMatches takes the streamer's links off the matches, and their
// name off other people's streams.
func clearStreamerOnMatches(ctx context.Context, tx *sql.Tx, id int64, keys identityKeys) error {
	type match struct {
		id              int64
		own             bool
		stream, vod, co *string
	}
	rows, err := tx.QueryContext(ctx, `SELECT m.id, coalesce(x.streamer_id = ? AND x.channel = 'own', 0), m.stream_url, m.vod_url, x.co_streamer
		FROM matches m LEFT JOIN streams x ON x.match_id = m.id
		WHERE m.stream_url IS NOT NULL OR m.vod_url IS NOT NULL OR x.co_streamer IS NOT NULL`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	var links, co []int64
	for rows.Next() {
		var m match
		if err := rows.Scan(&m.id, &m.own, &m.stream, &m.vod, &m.co); err != nil {
			return err
		}
		if m.own || keys.has(m.stream) || keys.has(m.vod) {
			links = append(links, m.id)
		}
		if keys.has(m.co) {
			co = append(co, m.id)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for _, m := range links {
		if _, err := tx.ExecContext(ctx, "UPDATE matches SET stream_url = NULL, vod_url = NULL WHERE id = ?", m); err != nil {
			return err
		}
	}
	for _, m := range co {
		if _, err := tx.ExecContext(ctx, "UPDATE streams SET co_streamer = NULL WHERE match_id = ?", m); err != nil {
			return err
		}
	}
	return nil
}

// scrubAuditNames replaces the person's names and links in the entries about
// matches, streams and judge tests, where a target or value is one of them.
// Changes to their streamer profile lose the details altogether.
func scrubAuditNames(ctx context.Context, tx *sql.Tx, account, streamer identityKeys) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, action, target, detail FROM audit_log
		WHERE substr(action, 1, instr(action, '.')) IN ('match.', 'stream.', 'streamer.', 'twitch.', 'judge_test.', 'caster_link.')`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type entry struct {
		id             int64
		target, detail *string
	}
	var changed []entry
	for rows.Next() {
		var e entry
		var action string
		if err := rows.Scan(&e.id, &action, &e.target, &e.detail); err != nil {
			return err
		}
		keys := streamer
		if strings.HasPrefix(action, "judge_test.") {
			keys = account
		}
		var hit bool
		if keys.has(e.target) {
			anon := ErasedAccountName
			e.target, hit = &anon, true
			if action == "streamer.update" {
				e.detail = nil
			}
		}
		if e.detail != nil {
			dec := json.NewDecoder(strings.NewReader(*e.detail))
			dec.UseNumber()
			var v any
			if err := dec.Decode(&v); err != nil {
				return fmt.Errorf("audit_log %d: %w", e.id, err)
			}
			if v, replaced := anonymise(v, func(key, value string) bool {
				if key == "judge" {
					return account.has(&value)
				}
				return keys.has(&value)
			}); replaced {
				b, err := json.Marshal(v)
				if err != nil {
					return err
				}
				detail := string(b)
				e.detail, hit = &detail, true
			}
		}
		if hit {
			changed = append(changed, e)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for _, e := range changed {
		if _, err := tx.ExecContext(ctx, "UPDATE audit_log SET target = ?, detail = ? WHERE id = ?", e.target, e.detail, e.id); err != nil {
			return err
		}
	}
	return nil
}

// anonymise replaces the strings in a decoded JSON object that names picks.
func anonymise(v any, names func(key, value string) bool) (any, bool) {
	var hit bool
	switch v := v.(type) {
	case []any:
		for i, e := range v {
			if e, h := anonymise(e, names); h {
				v[i], hit = e, true
			}
		}
	case map[string]any:
		for k, e := range v {
			if text, ok := e.(string); ok {
				if names(k, text) {
					v[k], hit = ErasedAccountName, true
				}
			} else if e, h := anonymise(e, names); h {
				v[k], hit = e, true
			}
		}
	}
	return v, hit
}

// scrubAuditEmail replaces the address wherever the log names it, but not
// inside a longer address that contains it.
func scrubAuditEmail(ctx context.Context, tx *sql.Tx, email string) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, target, detail FROM audit_log
		WHERE instr(lower(target), ?1) > 0 OR instr(lower(detail), ?1) > 0`, email)
	if err != nil {
		return err
	}
	type entry struct {
		id             int64
		target, detail *string
	}
	var found []entry
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.id, &e.target, &e.detail); err != nil {
			rows.Close()
			return err
		}
		found = append(found, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	whole := regexp.MustCompile(`(?i)(^|[^a-z0-9._%+-])` + regexp.QuoteMeta(email) + `($|[^a-z0-9.-])`)
	scrub := func(s *string) *string {
		if s == nil {
			return nil
		}
		out := whole.ReplaceAllString(*s, "${1}"+ErasedAccountName+"${2}")
		return &out
	}
	for _, e := range found {
		if _, err := tx.ExecContext(ctx, "UPDATE audit_log SET target = ?, detail = ? WHERE id = ?", scrub(e.target), scrub(e.detail), e.id); err != nil {
			return err
		}
	}
	return nil
}

type exportSection struct {
	key, query string
	args       []any
}

func accountSections(id int64) []exportSection {
	return []exportSection{
		{"account", `SELECT a.email, a.name, a.created_at AS createdAt, a.password_at AS passwordSetAt, a.disabled_at AS disabledAt,
			(SELECT group_concat(role, ', ') FROM account_roles WHERE account_id = a.id) AS roles
			FROM accounts a WHERE a.id = ?`, []any{id}},
		{"sessions", `SELECT created_at AS createdAt, last_seen_at AS lastSeenAt, expires_at AS expiresAt
			FROM sessions WHERE account_id = ? ORDER BY created_at`, []any{id}},
		{"activity", `SELECT at, action, target, detail FROM audit_log WHERE account_id = ? ORDER BY id`, []any{id}},
	}
}

func collectSections(ctx context.Context, tx *sql.Tx, into map[string][]map[string]any, sections []exportSection) error {
	for _, sec := range sections {
		var err error
		if into[sec.key], err = records(ctx, tx, sec.query, sec.args...); err != nil {
			return err
		}
	}
	return nil
}

// AccountExport is everything personal stored about an account, section by
// section. The kit address comes sealed, for the caller to open.
type AccountExport struct {
	Sections   map[string][]map[string]any
	KitAddress []byte
}

// ExportAccountData collects the export for an account, whatever its roles,
// and records that it was made. A team's data is in ExportTeamData.
func (s *Store) ExportAccountData(ctx context.Context, id int64) (*AccountExport, error) {
	d := &AccountExport{Sections: map[string][]map[string]any{}}
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		a, err := scanAccount(ctx, tx, "id = ?", id)
		if err != nil {
			return err
		}
		sections := append(accountSections(id),
			exportSection{"managedTeams", `SELECT t.name AS team, tm.added_at AS addedAt FROM team_managers tm JOIN teams t ON t.id = tm.team_id
				WHERE tm.account_id = ? ORDER BY tm.added_at`, []any{id}},
			exportSection{"playerLinks", `SELECT p.name AS player, pa.reason, pa.verified_at AS verifiedAt, pa.revoked_at AS revokedAt
				FROM player_accounts pa JOIN players p ON p.id = pa.player_id WHERE pa.account_id = ? ORDER BY pa.id`, []any{id}},
			exportSection{"deputyGrants", `SELECT t.name AS team, se.name AS season, td.permissions, td.granted_at AS grantedAt, td.revoked_at AS revokedAt
				FROM team_deputies td JOIN teams t ON t.id = td.team_id JOIN seasons se ON se.id = td.season_id
				WHERE td.account_id = ? ORDER BY td.id`, []any{id}},
			exportSection{"chatMessages", `SELECT match_id AS matchId, created_at AS createdAt, body FROM match_chat WHERE account_id = ? ORDER BY id`, []any{id}},
			exportSection{"judgeAvailability", `SELECT starts_at AS startsAt, ends_at AS endsAt, note, created_at AS createdAt
				FROM judge_slots WHERE account_id = ? ORDER BY starts_at`, []any{id}},
			exportSection{"judgedMatches", "SELECT id AS matchId, scheduled_at AS scheduledAt FROM matches WHERE judge_id = ? ORDER BY id", []any{id}},
			// Without the solutions: the questions are used again.
			exportSection{"judgeTests", `SELECT name, email, CASE WHEN submitted_at IS NOT NULL THEN
				(SELECT json_group_array(json_object('prompt', q.value ->> 'prompt', 'options', json(q.value -> 'options'),
					'points', q.value ->> 'points')) FROM json_each(questions) q) END AS questions, answers, score, max_score AS maxScore, created_at AS createdAt, submitted_at AS submittedAt
				FROM judge_tests WHERE lower(trim(email)) = ? ORDER BY id`, []any{a.Email}},
			exportSection{"applications", `SELECT kind, name, email, discord, stream_url AS streamUrl, message, status, created_at AS createdAt
				FROM recruit_applications WHERE lower(trim(email)) = ? ORDER BY id`, []any{a.Email}},
			exportSection{"streamer", `SELECT s.slug, s.name, s.bio, s.twitch, s.youtube, s.instagram, s.twitter_x AS twitterX, s.facebook,
				s.stream_url AS streamUrl, s.discord, s.photo_path IS NOT NULL AS hasPhoto, s.created_at AS createdAt,
				s.publish_consent_at AS publishConsentAt, st.login AS twitchLogin, st.connected_at AS twitchConnectedAt
				FROM streamers s LEFT JOIN streamer_twitch st ON st.streamer_id = s.id WHERE s.account_id = ?`, []any{id}},
			exportSection{"streamerPayouts", `SELECT se.name AS season, p.paid_cents AS paidCents, p.paid_at AS paidAt, p.note
				FROM streamer_payouts p JOIN streamers s ON s.id = p.streamer_id JOIN seasons se ON se.id = p.season_id
				WHERE s.account_id = ? ORDER BY p.paid_at`, []any{id}},
			exportSection{"kit", "SELECT updated_at AS updatedAt, shipped_at AS shippedAt FROM kit_addresses WHERE account_id = ?", []any{id}},
		)
		if err := collectSections(ctx, tx, d.Sections, sections); err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, "SELECT address FROM kit_addresses WHERE account_id = ?", id).Scan(&d.KitAddress)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		return audit(ctx, tx, &id, "account.data_export", "", nil)
	})
	return d, err
}
