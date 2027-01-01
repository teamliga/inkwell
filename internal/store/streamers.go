package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"inkwell/internal/auth"
)

// Streamers (/streamer, /streamer-team, Phase 5): their public profiles, the
// account behind one, onboarding, availability, compensation and the secret
// of their OBS overlays. The streams themselves are in streams.go.

var (
	ErrNoStreamer         = errors.New("no such streamer")
	ErrStreamerHasStreams = errors.New("streamer has streams")
	ErrAccountHasStreamer = errors.New("account already has a streamer profile")
	ErrNoPayout           = errors.New("no payout recorded")
	ErrNoCurrentSeason    = errors.New("no current season")
)

// StreamerSteps in the order a streamer sees them; the manual ones are ticked
// by hand ("call" only by an admin), the others follow from the profile.
var (
	StreamerSteps       = []string{"profile", "photo", "twitch", "discord", "obs", "rules", "call"}
	StreamerManualSteps = []string{"obs", "rules", "call"}
)

type StreamerProfile struct {
	Name                                                           string
	Bio, Twitch, YouTube, Instagram, TwitterX, Facebook, StreamURL *string
	Discord                                                        *string
	Public                                                         bool
}

type Streamer struct {
	ID        int64
	AccountID *int64
	Slug      string
	StreamerProfile
	PhotoPath     *string
	HasOverlay    bool
	ActiveMatchID *int64
	// When the streamer agreed to show their photo, bio and links; nil until then.
	ConsentAt *string
}

const streamerColumns = `id, account_id, slug, name, bio, twitch, youtube, instagram, twitter_x, facebook, stream_url, discord,
	public, photo_path, overlay_hash IS NOT NULL, active_match_id, publish_consent_at`

func scanStreamer(row interface{ Scan(...any) error }) (Streamer, error) {
	var st Streamer
	err := row.Scan(&st.ID, &st.AccountID, &st.Slug, &st.Name, &st.Bio, &st.Twitch, &st.YouTube, &st.Instagram, &st.TwitterX,
		&st.Facebook, &st.StreamURL, &st.Discord, &st.Public, &st.PhotoPath, &st.HasOverlay, &st.ActiveMatchID, &st.ConsentAt)
	if errors.Is(err, sql.ErrNoRows) {
		return st, ErrNoStreamer
	}
	return st, err
}

func streamerWhere(ctx context.Context, q querier, where string, args ...any) (Streamer, error) {
	return scanStreamer(q.QueryRowContext(ctx, "SELECT "+streamerColumns+" FROM streamers WHERE "+where, args...))
}

func (s *Store) StreamerByID(ctx context.Context, id int64) (Streamer, error) {
	return streamerWhere(ctx, s.db, "id = ?", id)
}

func (s *Store) StreamerBySlug(ctx context.Context, slug string) (Streamer, error) {
	return streamerWhere(ctx, s.db, "slug = ?", slug)
}

func (s *Store) StreamerByAccount(ctx context.Context, accountID int64) (Streamer, error) {
	return streamerWhere(ctx, s.db, "account_id = ?", accountID)
}

func (s *Store) StreamerByOverlay(ctx context.Context, secret string) (Streamer, error) {
	return streamerWhere(ctx, s.db, "overlay_hash = ?", auth.HashToken(secret))
}

func freeStreamerSlug(ctx context.Context, tx *sql.Tx, name string) (string, error) {
	base := slugFold(name)
	if len(base) > 56 {
		base = strings.TrimRight(base[:56], "-")
	}
	if base == "" {
		base = "streamer"
	}
	slug := base
	for n := 2; ; n++ {
		var taken bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM streamers WHERE slug = ?)", slug).Scan(&taken); err != nil || !taken {
			return slug, err
		}
		slug = base + "-" + strconv.Itoa(n)
	}
}

func insertStreamer(ctx context.Context, tx *sql.Tx, name string, accountID *int64, public bool, by *int64, now time.Time) (int64, error) {
	slug, err := freeStreamerSlug(ctx, tx, name)
	if err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, "INSERT INTO streamers (account_id, slug, name, public, created_at) VALUES (?, ?, ?, ?, ?)",
		accountID, slug, name, public, stamp(now))
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	return id, audit(ctx, tx, by, "streamer.create", name, map[string]any{"slug": slug})
}

// EnsureStreamer is the account's profile, made on its first visit with the
// account's name, or its email's local part.
func (s *Store) EnsureStreamer(ctx context.Context, acc *Account, now time.Time) (Streamer, error) {
	st, err := s.StreamerByAccount(ctx, acc.ID)
	if !errors.Is(err, ErrNoStreamer) {
		return st, err
	}
	name := strings.TrimSpace(acc.Name)
	if name == "" {
		name, _, _ = strings.Cut(acc.Email, "@")
	}
	if r := []rune(name); len(r) > 100 {
		name = string(r[:100])
	}
	err = s.Write(ctx, func(tx *sql.Tx) error {
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM streamers WHERE account_id = ?)", acc.ID).Scan(&exists); err != nil || exists {
			return err
		}
		// Hidden until the streamer has filled in their profile and shows it.
		_, err := insertStreamer(ctx, tx, name, &acc.ID, false, &acc.ID, now)
		return err
	})
	if err != nil {
		return Streamer{}, err
	}
	return s.StreamerByAccount(ctx, acc.ID)
}

func textLen(p *string) any {
	if p == nil {
		return 0
	}
	return len([]rune(*p))
}

// auditStreamer leaves out Discord, which is never logged; the bio counts by
// its length, like page bodies.
func auditStreamer(p StreamerProfile) map[string]any {
	return map[string]any{
		"name": p.Name, "bio": textLen(p.Bio), "twitch": orDash(p.Twitch), "youtube": orDash(p.YouTube),
		"instagram": orDash(p.Instagram), "twitterX": orDash(p.TwitterX), "facebook": orDash(p.Facebook),
		"streamUrl": orDash(p.StreamURL), "public": p.Public,
	}
}

func (s *Store) UpdateStreamer(ctx context.Context, id int64, p StreamerProfile, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		old, err := streamerWhere(ctx, tx, "id = ?", id)
		if err != nil {
			return err
		}
		diff := changed(auditStreamer(old.StreamerProfile), auditStreamer(p))
		if len(diff["to"].(map[string]any)) == 0 && sameText(old.Discord, p.Discord) {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE streamers SET name = ?, bio = ?, twitch = ?, youtube = ?, instagram = ?, twitter_x = ?,
			facebook = ?, stream_url = ?, discord = ?, public = ?, edited_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now') WHERE id = ?`,
			p.Name, p.Bio, p.Twitch, p.YouTube, p.Instagram, p.TwitterX, p.Facebook, p.StreamURL, p.Discord, p.Public, id); err != nil {
			return err
		}
		if !sameText(old.Discord, p.Discord) {
			diff["to"].(map[string]any)["discord"] = "geändert"
		}
		return audit(ctx, tx, by, "streamer.update", p.Name, diff)
	})
}

func sameText(a, b *string) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

func (s *Store) SetStreamerPhoto(ctx context.Context, id int64, path *string, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		st, err := streamerWhere(ctx, tx, "id = ?", id)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE streamers SET photo_path = ?, edited_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now') WHERE id = ?", path, id); err != nil {
			return err
		}
		return audit(ctx, tx, by, "streamer.photo", st.Name, map[string]any{"removed": path == nil})
	})
}

func (s *Store) StreamerOnboarding(ctx context.Context, id int64) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT step, done_at FROM streamer_onboarding WHERE streamer_id = ?", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var step, at string
		if err := rows.Scan(&step, &at); err != nil {
			return nil, err
		}
		out[step] = at
	}
	return out, rows.Err()
}

func StreamerStepDone(st Streamer, step string) bool {
	switch step {
	case "profile":
		return filled(st.Bio)
	case "photo":
		return st.PhotoPath != nil
	case "twitch":
		return filled(st.Twitch)
	case "discord":
		return filled(st.Discord)
	}
	return false
}

func (s *Store) SetStreamerStep(ctx context.Context, id int64, step string, done bool, by *int64, now time.Time) error {
	if !slices.Contains(StreamerManualSteps, step) {
		return ErrNotManualStep
	}
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		st, err := streamerWhere(ctx, tx, "id = ?", id)
		if err != nil {
			return err
		}
		var res sql.Result
		if done {
			res, err = tx.ExecContext(ctx, `INSERT INTO streamer_onboarding (streamer_id, step, done_at, done_by) VALUES (?, ?, ?, ?)
				ON CONFLICT DO NOTHING`, id, step, stamp(now), by)
		} else {
			res, err = tx.ExecContext(ctx, "DELETE FROM streamer_onboarding WHERE streamer_id = ? AND step = ?", id, step)
		}
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err
		}
		return audit(ctx, tx, by, "streamer.onboarding", st.Name, map[string]any{"step": step, "done": done})
	})
}

func (s *Store) RotateOverlaySecret(ctx context.Context, id int64) (string, error) {
	token, hash := auth.NewToken()
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE streamers SET overlay_hash = ? WHERE id = ?", hash, id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			if err == nil {
				err = ErrNoStreamer
			}
			return err
		}
		return nil
	})
	return token, err
}

func (s *Store) StreamerSlots(ctx context.Context, id int64, now time.Time) ([]ScheduleSlot, error) {
	return s.availability(ctx, streamerSlots, id, now)
}

func (s *Store) CreateStreamerSlot(ctx context.Context, id int64, start, end time.Time, note *string, now time.Time) error {
	return s.createAvailability(ctx, streamerSlots, id, start, end, note, now)
}

func (s *Store) DeleteStreamerSlot(ctx context.Context, id, slotID int64) error {
	return s.deleteAvailability(ctx, streamerSlots, id, slotID)
}

type Compensation struct {
	SeasonID   int64
	SeasonName string
	RateCents  int
	// Streams on ltd1/ltd2 with stats reported, which the rate pays for.
	Streams   int
	PaidCents int
	PaidAt    *string
	Note      *string
}

func (c Compensation) DueCents() int { return c.RateCents * c.Streams }

// paidStreams counts a streamer's streams in a season that the rate pays
// for; streamer and season are SQL expressions.
func paidStreams(streamer, season string) string {
	return `(SELECT count(*) FROM streams x JOIN matches xm ON xm.id = x.match_id
		WHERE x.streamer_id = ` + streamer + ` AND xm.season_id = ` + season + ` AND x.channel IN ('ltd1', 'ltd2') AND x.stats_at IS NOT NULL)`
}

// ErrStreamsUnpaid: the current season is a dach2027 one, whose streams earn
// nothing, and nothing was earned before it either.
var ErrStreamsUnpaid = errors.New("the season's streams aren't paid")

// paySeason is the season whose streams are paid: the current one or, during
// a dach2027 season, the last one before it that paid, so it can be settled.
const paySeason = `(SELECT ps.id FROM seasons ps, seasons cur
	WHERE cur.is_current AND ps.competition_format <> 'dach2027'
	  AND (ps.id = cur.id OR cur.competition_format = 'dach2027' AND (coalesce(ps.starts_on, ''), ps.id) < (coalesce(cur.starts_on, '9999'), cur.id))
	ORDER BY coalesce(ps.starts_on, '') DESC, ps.id DESC LIMIT 1)`

type PaySeason struct {
	ID        int64
	Name      string
	RateCents int
}

func paidSeason(ctx context.Context, q querier) (PaySeason, error) {
	var p PaySeason
	err := q.QueryRowContext(ctx, "SELECT id, name, stream_rate_cents FROM seasons WHERE id = "+paySeason).Scan(&p.ID, &p.Name, &p.RateCents)
	if !errors.Is(err, sql.ErrNoRows) {
		return p, err
	}
	if _, _, err := currentSeasonID(ctx, q); err != nil {
		return p, err
	}
	return p, ErrStreamsUnpaid
}

// StreamPaySeason is the season to show pay for. During a dach2027 season
// that is an earlier one only if someone earned or got something in it.
func (s *Store) StreamPaySeason(ctx context.Context) (PaySeason, error) {
	p, err := paidSeason(ctx, s.db)
	if err != nil {
		return p, err
	}
	var shown bool
	err = s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM seasons WHERE id = ?1 AND is_current)
		OR EXISTS (SELECT 1 FROM streamer_payouts WHERE season_id = ?1)
		OR EXISTS (SELECT 1 FROM streamers st WHERE `+paidStreams("st.id", "?1")+` > 0)`, p.ID).Scan(&shown)
	if err == nil && !shown {
		err = ErrStreamsUnpaid
	}
	return p, err
}

// StreamerCompensation is the streamer's pay for the season that pays, or
// ErrStreamsUnpaid if it's over and they have none in it.
func (s *Store) StreamerCompensation(ctx context.Context, id int64) (Compensation, error) {
	var c Compensation
	var current bool
	p, err := paidSeason(ctx, s.db)
	if err != nil {
		return c, err
	}
	err = s.db.QueryRowContext(ctx, `SELECT se.is_current, se.id, se.name, se.stream_rate_cents, `+paidStreams("?1", "se.id")+`,
		coalesce(p.paid_cents, 0), p.paid_at, p.note
		FROM seasons se LEFT JOIN streamer_payouts p ON p.season_id = se.id AND p.streamer_id = ?1
		WHERE se.id = ?2`, id, p.ID).Scan(&current, &c.SeasonID, &c.SeasonName, &c.RateCents, &c.Streams, &c.PaidCents, &c.PaidAt, &c.Note)
	if err == nil && !current && c.Streams == 0 && c.PaidAt == nil {
		err = ErrStreamsUnpaid
	}
	return c, err
}

func currentSeasonID(ctx context.Context, q querier) (int64, string, error) {
	var id int64
	var name string
	err := q.QueryRowContext(ctx, "SELECT id, name FROM seasons WHERE is_current").Scan(&id, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", ErrNoCurrentSeason
	}
	return id, name, err
}

func (s *Store) SetStreamerPayout(ctx context.Context, id int64, cents int, note *string, by *int64, now time.Time) error {
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		st, err := streamerWhere(ctx, tx, "id = ?", id)
		if err != nil {
			return err
		}
		season, err := paidSeason(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO streamer_payouts (streamer_id, season_id, paid_cents, paid_at, note) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (streamer_id, season_id) DO UPDATE SET paid_cents = excluded.paid_cents, paid_at = excluded.paid_at, note = excluded.note`,
			id, season.ID, cents, stamp(now), note); err != nil {
			return err
		}
		return audit(ctx, tx, by, "streamer.payout", st.Name, map[string]any{"season": season.Name, "paidCents": cents})
	})
}

func (s *Store) DeleteStreamerPayout(ctx context.Context, id int64, by *int64) error {
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		st, err := streamerWhere(ctx, tx, "id = ?", id)
		if err != nil {
			return err
		}
		season, err := paidSeason(ctx, tx)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM streamer_payouts WHERE streamer_id = ? AND season_id = ?", id, season.ID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			if err == nil {
				err = ErrNoPayout
			}
			return err
		}
		return audit(ctx, tx, by, "streamer.payout", st.Name, map[string]any{"season": season.Name, "paidCents": nil})
	})
}

func (s *Store) SetStreamRate(ctx context.Context, cents int, by *int64) error {
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		p, err := paidSeason(ctx, tx)
		if err != nil || p.RateCents == cents {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE seasons SET stream_rate_cents = ? WHERE id = ?", cents, p.ID); err != nil {
			return err
		}
		return audit(ctx, tx, by, "season.stream_rate", p.Name, map[string]any{"from": p.RateCents, "to": cents})
	})
}

// linkStreamer gives the profile the account with email, inviting it if it
// has no password yet; it returns the invite's token ("" for none).
func linkStreamer(ctx context.Context, tx *sql.Tx, st Streamer, email string, by *int64, now time.Time) (string, error) {
	email = NormalizeEmail(email)
	if !strings.Contains(email, "@") {
		return "", ErrBadEmail
	}
	a, err := scanAccount(ctx, tx, "email = ?", email)
	switch {
	case errors.Is(err, ErrNoAccount):
		a = nil
	case err != nil:
		return "", err
	case a.Disabled:
		return "", ErrAccountDisabled
	default:
		var other bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM streamers WHERE account_id = ? AND id <> ?)", a.ID, st.ID).Scan(&other); err != nil {
			return "", err
		}
		if other {
			return "", ErrAccountHasStreamer
		}
	}
	if st.AccountID != nil {
		if err := unlinkStreamer(ctx, tx, st, by); err != nil {
			return "", err
		}
	}
	id, token, err := grantRole(ctx, tx, a, email, "streamer", by, now)
	if err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE streamers SET account_id = ? WHERE id = ?", id, st.ID); err != nil {
		return "", err
	}
	return token, audit(ctx, tx, by, "streamer.link", st.Name, map[string]any{"account": id})
}

func unlinkStreamer(ctx context.Context, tx *sql.Tx, st Streamer, by *int64) error {
	if _, err := tx.ExecContext(ctx, "UPDATE streamers SET account_id = NULL WHERE id = ?", st.ID); err != nil {
		return err
	}
	if err := audit(ctx, tx, by, "streamer.link", st.Name, map[string]any{"account": nil}); err != nil {
		return err
	}
	return dropUnusedRole(ctx, tx, *st.AccountID, "streamer", false, by)
}

// CreateStreamer adds a profile, linked to the account with email unless
// that is empty; it returns the profile and the invite's token, if one was needed.
func (s *Store) CreateStreamer(ctx context.Context, name, email string, by *int64, now time.Time) (int64, string, error) {
	var id int64
	var token string
	err := s.Write(ctx, func(tx *sql.Tx) error {
		var err error
		if id, err = insertStreamer(ctx, tx, name, nil, true, by, now); err != nil || email == "" {
			return err
		}
		st, err := streamerWhere(ctx, tx, "id = ?", id)
		if err != nil {
			return err
		}
		token, err = linkStreamer(ctx, tx, st, email, by, now)
		return err
	})
	return id, token, err
}

func (s *Store) LinkStreamer(ctx context.Context, id int64, email string, by *int64, now time.Time) (string, error) {
	var token string
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		st, err := streamerWhere(ctx, tx, "id = ?", id)
		if err != nil {
			return err
		}
		token, err = linkStreamer(ctx, tx, st, email, by, now)
		return err
	})
	return token, err
}

func (s *Store) UnlinkStreamer(ctx context.Context, id int64, by *int64) error {
	return s.writeAuth(ctx, func(tx *sql.Tx) error {
		st, err := streamerWhere(ctx, tx, "id = ?", id)
		if err != nil || st.AccountID == nil {
			return err
		}
		return unlinkStreamer(ctx, tx, st, by)
	})
}

// DeleteStreamer removes a profile that never had a stream.
func (s *Store) DeleteStreamer(ctx context.Context, id int64, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		st, err := streamerWhere(ctx, tx, "id = ?", id)
		if err != nil {
			return err
		}
		var streams bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM streams WHERE streamer_id = ?)", id).Scan(&streams); err != nil {
			return err
		}
		if streams {
			return ErrStreamerHasStreams
		}
		if st.AccountID != nil {
			if err := unlinkStreamer(ctx, tx, st, by); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM streamers WHERE id = ?", id); err != nil {
			return err
		}
		return audit(ctx, tx, by, "streamer.delete", st.Name, nil)
	})
}

type StreamerAccount struct {
	ID    int64
	Email string
	// active, pending (invite not used yet) or disabled.
	Status string
}

type StreamerSummary struct {
	Streamer
	Account  *StreamerAccount
	Upcoming int
	Streams  int
	// In the season that pays; once that's over, only of streams it pays for.
	StatsMissing int
	Compensation
	ManualDone     map[string]bool
	OnboardingDone int
}

// StreamerSummaries is every profile with its numbers for the current season
// and its pay for the season that pays, by name.
func (s *Store) StreamerSummaries(ctx context.Context, now time.Time) ([]StreamerSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+prefixed("st.", streamerColumns)+`, a.id, a.email,
		       CASE WHEN a.disabled_at IS NOT NULL THEN 'disabled' WHEN a.password_hash IS NULL THEN 'pending' ELSE 'active' END,
		       (SELECT count(*) FROM streams x JOIN matches m ON m.id = x.match_id
		        WHERE x.streamer_id = st.id AND m.scheduled_at > ?1 AND NOT m.has_result),
		       (SELECT count(*) FROM streams x JOIN matches m ON m.id = x.match_id WHERE x.streamer_id = st.id AND m.season_id = se.id),
		       (SELECT count(*) FROM streams x JOIN matches m ON m.id = x.match_id
		        WHERE x.streamer_id = st.id AND m.season_id = pay.id AND m.scheduled_at <= ?1 AND x.stats_at IS NULL
		          AND (pay.id = se.id OR x.channel IN ('ltd1', 'ltd2'))),
		       coalesce(pay.stream_rate_cents, 0), `+paidStreams("st.id", "pay.id")+`,
		       coalesce(p.paid_cents, 0), p.paid_at,
		       (SELECT group_concat(step) FROM streamer_onboarding o WHERE o.streamer_id = st.id)
		FROM streamers st
		LEFT JOIN accounts a ON a.id = st.account_id
		LEFT JOIN seasons se ON se.is_current
		LEFT JOIN seasons pay ON pay.id = `+paySeason+`
		LEFT JOIN streamer_payouts p ON p.streamer_id = st.id AND p.season_id = pay.id
		ORDER BY st.name COLLATE NOCASE, st.id`, stamp(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StreamerSummary{}
	for rows.Next() {
		var x StreamerSummary
		var accID *int64
		var email, status, steps *string
		if err := rows.Scan(&x.ID, &x.AccountID, &x.Slug, &x.Name, &x.Bio, &x.Twitch, &x.YouTube, &x.Instagram, &x.TwitterX,
			&x.Facebook, &x.StreamURL, &x.Discord, &x.Public, &x.PhotoPath, &x.HasOverlay, &x.ActiveMatchID, &x.ConsentAt,
			&accID, &email, &status, &x.Upcoming, &x.Streams, &x.StatsMissing, &x.RateCents, &x.Compensation.Streams,
			&x.PaidCents, &x.PaidAt, &steps); err != nil {
			return nil, err
		}
		if accID != nil {
			x.Account = &StreamerAccount{*accID, *email, *status}
		}
		x.ManualDone = map[string]bool{}
		if steps != nil {
			for _, step := range strings.Split(*steps, ",") {
				x.ManualDone[step] = true
			}
		}
		for _, step := range StreamerSteps {
			if x.ManualDone[step] || StreamerStepDone(x.Streamer, step) {
				x.OnboardingDone++
			}
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func prefixed(prefix, columns string) string {
	parts := strings.Split(columns, ",")
	for i, p := range parts {
		parts[i] = prefix + strings.TrimSpace(p)
	}
	return strings.Join(parts, ", ")
}
