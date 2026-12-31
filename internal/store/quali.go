package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Registrations for the qualifier, and what a participant brings: its
// players and their decks.

var (
	ErrRegistrationClosed  = errors.New("registration is closed")
	ErrTeamRegistered      = errors.New("a team with this name is registered already")
	ErrNoRegistration      = errors.New("no such registration")
	ErrRegistrationDecided = errors.New("registration is decided already")
	ErrAlreadyParticipant  = errors.New("team takes part already")
	ErrTRosterFull         = errors.New("roster is full")
	ErrNotInTRoster        = errors.New("player isn't on the participant's roster")
	ErrPlayerHasDeck       = errors.New("player has a deck")
	ErrDecksClosed         = errors.New("decks can't change once the tournament runs")
	ErrDeckPlayerUsed      = errors.New("player has another deck")
	ErrRegistrationPlayers = errors.New("the chosen players don't fit the registration's names")
	ErrPlayerInTournament  = errors.New("player is on a roster of this tournament already")
	ErrPlayerKeptElsewhere = errors.New("another team keeps this player")
)

const MaxTRoster = 8

type RegistrationPlayer struct {
	Name     string  `json:"name"`
	Nickname *string `json:"nickname"`
}

type QualiRegistration struct {
	ID           int64
	TournamentID int64
	TeamName     string
	Email        *string
	ManagerName  *string
	Discord      *string
	Players      []RegistrationPlayer
	Status       string
	CreatedAt    string
	DecidedAt    *string
	Team         *MatchTeam
}

func teamNameTaken(ctx context.Context, q querier, tournamentID int64, name string, except int64) (bool, error) {
	var taken bool
	err := q.QueryRowContext(ctx, `SELECT
		EXISTS (SELECT 1 FROM quali_registrations WHERE tournament_id = ?1 AND status <> 'declined' AND id <> ?3
		        AND lower(trim(team_name)) = lower(trim(?2)))
		OR EXISTS (SELECT 1 FROM participants p JOIN teams t ON t.id = p.team_id
		           WHERE p.tournament_id = ?1 AND lower(trim(t.name)) = lower(trim(?2)))`,
		tournamentID, name, except).Scan(&taken)
	return taken, err
}

// AddRegistration records a team's registration while the tournament takes
// them. It isn't league data until an admin approves it.
func (s *Store) AddRegistration(ctx context.Context, tournamentID int64, r QualiRegistration, now time.Time) (int64, error) {
	if r.Players == nil {
		r.Players = []RegistrationPlayer{}
	}
	players, err := json.Marshal(r.Players)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.writeAuth(ctx, func(tx *sql.Tx) error {
		t, err := tournament(ctx, tx, tournamentID)
		if err != nil {
			return err
		}
		if !t.Public || !t.RegistrationOpenAt(now) {
			return ErrRegistrationClosed
		}
		if taken, err := teamNameTaken(ctx, tx, tournamentID, r.TeamName, 0); err != nil {
			return err
		} else if taken {
			return ErrTeamRegistered
		}
		return tx.QueryRowContext(ctx, `INSERT INTO quali_registrations (tournament_id, team_name, email, manager_name,
			discord, players, created_at) VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			tournamentID, r.TeamName, r.Email, r.ManagerName, r.Discord, string(players), stamp(now)).Scan(&id)
	})
	return id, err
}

const registrationQuery = `
	SELECT r.id, r.tournament_id, r.team_name, r.email, r.manager_name, r.discord, r.players, r.status, r.created_at,
	       r.decided_at, t.id, t.slug, t.name
	FROM quali_registrations r LEFT JOIN teams t ON t.id = r.team_id`

func scanRegistration(row interface{ Scan(...any) error }) (QualiRegistration, error) {
	var r QualiRegistration
	var players sql.NullString
	var teamID sql.NullInt64
	var slug, name sql.NullString
	err := row.Scan(&r.ID, &r.TournamentID, &r.TeamName, &r.Email, &r.ManagerName, &r.Discord, &players, &r.Status,
		&r.CreatedAt, &r.DecidedAt, &teamID, &slug, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNoRegistration
	}
	if err != nil {
		return r, err
	}
	r.Players = []RegistrationPlayer{}
	if players.Valid {
		if err := json.Unmarshal([]byte(players.String), &r.Players); err != nil {
			return r, err
		}
	}
	if teamID.Valid {
		r.Team = &MatchTeam{teamID.Int64, slug.String, name.String}
	}
	return r, nil
}

func (s *Store) Registrations(ctx context.Context, tournamentID int64) ([]QualiRegistration, error) {
	rows, err := s.db.QueryContext(ctx, registrationQuery+`
		WHERE r.tournament_id = ? ORDER BY r.status <> 'pending', r.created_at, r.id`, tournamentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []QualiRegistration{}
	for rows.Next() {
		r, err := scanRegistration(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) Registration(ctx context.Context, id int64) (QualiRegistration, error) {
	return scanRegistration(s.db.QueryRowContext(ctx, registrationQuery+" WHERE r.id = ?", id))
}

func purgeRegistrations(ctx context.Context, tx *sql.Tx, where string, args ...any) error {
	_, err := tx.ExecContext(ctx, `UPDATE quali_registrations SET email = NULL, manager_name = NULL, discord = NULL,
		players = NULL WHERE `+where, args...)
	return err
}

// RegistrationKeepDays is how long registration contact data outlives the
// start of a tournament that is never finished (finishing purges it at once).
const RegistrationKeepDays = 90

func (s *Store) PruneRegistrations(ctx context.Context, now time.Time) (int64, error) {
	var n int64
	err := s.writeAuth(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE quali_registrations SET email = NULL, manager_name = NULL, discord = NULL, players = NULL
			WHERE (email IS NOT NULL OR manager_name IS NOT NULL OR discord IS NOT NULL OR players IS NOT NULL)
			  AND tournament_id IN (SELECT id FROM tournaments WHERE coalesce(starts_at, created_at) < ?)`,
			stamp(now.AddDate(0, 0, -RegistrationKeepDays)))
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}

type Approval struct {
	ParticipantID int64
	Team          MatchTeam
	CreatedTeam   bool
	Manager       Manager
	// The manager's invite, if the contact has no active account yet.
	Token string
}

func pendingRegistration(ctx context.Context, tx *sql.Tx, id int64) (QualiRegistration, Tournament, error) {
	r, err := scanRegistration(tx.QueryRowContext(ctx, registrationQuery+" WHERE r.id = ?", id))
	if err != nil {
		return r, Tournament{}, err
	}
	if r.Status != "pending" {
		return r, Tournament{}, ErrRegistrationDecided
	}
	t, err := tournament(ctx, tx, r.TournamentID)
	return r, t, err
}

// ApproveRegistration enters the registered team in the tournament: teamID
// names the league team it is; nil creates a new, inactive team with the
// registered name, which fails if a team has that name already. Its players
// become the participant's roster, and the contact becomes the team's
// manager, with an invite if needed. known names, for each registered player
// in order, the existing player they are; nil, or a nil entry, creates one.
func (s *Store) ApproveRegistration(ctx context.Context, id int64, teamID *int64, known []*int64, by *int64, now time.Time) (Approval, error) {
	var out Approval
	err := s.Write(ctx, func(tx *sql.Tx) error {
		r, t, err := pendingRegistration(ctx, tx, id)
		if err != nil {
			return err
		}
		if t.CurrentRound > 0 || t.Status != "setup" {
			return ErrTournamentStarted
		}
		if r.Email == nil {
			return ErrBadEmail
		}
		if known != nil && len(known) != len(r.Players) {
			return ErrRegistrationPlayers
		}
		if teamID == nil {
			created, err := createQualiTeam(ctx, tx, r.TeamName, by)
			if err != nil {
				return err
			}
			teamID, out.CreatedTeam = &created, true
		}
		team, err := teamAdmin(ctx, tx, *teamID, 0)
		if err != nil {
			return err
		}
		out.Team = MatchTeam{team.ID, team.Slug, team.Name}
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM participants WHERE tournament_id = ? AND team_id = ?)",
			t.ID, team.ID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return ErrAlreadyParticipant
		}
		if err := tx.QueryRowContext(ctx, `INSERT INTO participants (tournament_id, team_id, seed, created_at)
			VALUES (?, ?, (SELECT coalesce(max(seed), 0) + 1 FROM participants WHERE tournament_id = ?), ?) RETURNING id`,
			t.ID, team.ID, t.ID, stamp(now)).Scan(&out.ParticipantID); err != nil {
			return err
		}
		matched := 0
		for i, p := range r.Players {
			if known != nil && known[i] != nil {
				matched++
				err = addKnownTPlayer(ctx, tx, t.ID, out.ParticipantID, *known[i], now)
			} else {
				_, err = addTPlayer(ctx, tx, out.ParticipantID, p, by, now)
			}
			if err != nil {
				return err
			}
		}
		out.Manager, out.Token, err = addManager(ctx, tx, team.ID, *r.Email, by, now)
		if errors.Is(err, ErrAlreadyManager) {
			err = nil
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE quali_registrations SET status = 'approved', decided_at = ?, decided_by = ?,
			team_id = ? WHERE id = ?`, stamp(now), by, team.ID, id); err != nil {
			return err
		}
		return audit(ctx, tx, by, "quali.approve", t.Name, map[string]any{"team": team.Name, "created": out.CreatedTeam,
			"players": len(r.Players), "knownPlayers": matched})
	})
	return out, err
}

func createQualiTeam(ctx context.Context, tx *sql.Tx, name string, by *int64) (int64, error) {
	base := slugFold(name)
	if len(base) > 56 {
		base = strings.TrimRight(base[:56], "-")
	}
	if base == "" {
		base = "team"
	}
	slug := base
	for n := 2; ; n++ {
		err := teamTaken(ctx, tx, TeamSettings{Slug: slug, Name: name}, 0)
		if errors.Is(err, ErrTeamSlugTaken) {
			slug = base + "-" + strconv.Itoa(n)
			continue
		}
		if err != nil {
			return 0, err
		}
		break
	}
	// Not active: the team plays the qualifier, not the league, so league-wide
	// surveys and the admins' team list leave it out until it joins a season.
	t := TeamSettings{Slug: slug, Name: name, LogoScale: 1}
	var id int64
	if err := tx.QueryRowContext(ctx, "INSERT INTO teams (slug, name, logo_scale, active) VALUES (?, ?, 1, 0) RETURNING id",
		slug, name).Scan(&id); err != nil {
		return 0, err
	}
	return id, audit(ctx, tx, by, "team.create", name, auditTeam(t))
}

// DeclineRegistration turns a registration down and deletes its personal data.
func (s *Store) DeclineRegistration(ctx context.Context, id int64, by *int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		r, t, err := pendingRegistration(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE quali_registrations SET status = 'declined', decided_at = ?, decided_by = ? WHERE id = ?",
			stamp(now), by, id); err != nil {
			return err
		}
		if err := purgeRegistrations(ctx, tx, "id = ?", id); err != nil {
			return err
		}
		return audit(ctx, tx, by, "quali.decline", t.Name, map[string]any{"team": r.TeamName})
	})
}

type TPlayer struct {
	ID        int64
	Slug      string
	Name      string
	Nickname  *string
	ImagePath *string
	// ImagePath once public (see shownPhoto).
	ShownPath *string
	HasDeck   bool
	// Whether the team may change their name and photo (see keptBy).
	Kept         bool
	PhotoConsent bool
}

func (s *Store) TournamentRoster(ctx context.Context, participantID int64) ([]TPlayer, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT pl.id, pl.slug, pl.name, pl.nickname, pl.image_path, `+shownPhoto+`,
		       EXISTS (SELECT 1 FROM t_decks d WHERE d.participant_id = r.participant_id AND d.player_id = pl.id),
		       `+keptBy("own.team_id")+`, EXISTS (SELECT 1 FROM player_photo_consents pc WHERE pc.player_id = pl.id)
		FROM t_roster r JOIN players pl ON pl.id = r.player_id JOIN participants own ON own.id = r.participant_id
		WHERE r.participant_id = ? AND pl.erased_at IS NULL
		ORDER BY r.added_at, pl.id`, participantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TPlayer{}
	for rows.Next() {
		var p TPlayer
		if err := rows.Scan(&p.ID, &p.Slug, &p.Name, &p.Nickname, &p.ImagePath, &p.ShownPath, &p.HasDeck, &p.Kept, &p.PhotoConsent); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func tRosterSpace(ctx context.Context, tx *sql.Tx, participantID int64) error {
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM t_roster WHERE participant_id = ?", participantID).Scan(&n); err != nil {
		return err
	}
	if n >= MaxTRoster {
		return ErrTRosterFull
	}
	return nil
}

func addKnownTPlayer(ctx context.Context, tx *sql.Tx, tournamentID, participantID, playerID int64, now time.Time) error {
	if err := tRosterSpace(ctx, tx, participantID); err != nil {
		return err
	}
	p, err := playerAdmin(ctx, tx, playerID, 0)
	if err != nil {
		return err
	}
	if p.Erased {
		return ErrPlayerErased
	}
	var playing bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM t_roster r JOIN participants p ON p.id = r.participant_id
		WHERE p.tournament_id = ? AND r.player_id = ?)`, tournamentID, playerID).Scan(&playing); err != nil {
		return err
	}
	if playing {
		return ErrPlayerInTournament
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO t_roster (participant_id, player_id, added_at) VALUES (?, ?, ?)", participantID, playerID, stamp(now))
	return err
}

func addTPlayer(ctx context.Context, tx *sql.Tx, participantID int64, p RegistrationPlayer, by *int64, now time.Time) (int64, error) {
	if err := tRosterSpace(ctx, tx, participantID); err != nil {
		return 0, err
	}
	slug, err := freePlayerSlug(ctx, tx, playerSlug(p.Name))
	if err != nil {
		return 0, err
	}
	id, err := createPlayer(ctx, tx, PlayerSettings{Slug: slug, Name: p.Name, Nickname: p.Nickname}, by)
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO t_roster (participant_id, player_id, added_at, new_player) VALUES (?, ?, ?, 1)", participantID, id, stamp(now))
	return id, err
}

func tournamentNewPlayers(ctx context.Context, tx *sql.Tx, tournamentID int64) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.player_id FROM t_roster r JOIN participants p ON p.id = r.participant_id
		WHERE p.tournament_id = ? AND r.new_player ORDER BY r.player_id`, tournamentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// deleteUnusedPlayer removes a player created for a tournament roster they
// are no longer on, unless something else names them by now.
func deleteUnusedPlayer(ctx context.Context, tx *sql.Tx, id int64, by *int64) error {
	var named bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM t_roster WHERE player_id = ?1)
		OR EXISTS (SELECT 1 FROM t_decks WHERE player_id = ?1)
		OR EXISTS (SELECT 1 FROM players WHERE id = ?1 AND erased_at IS NOT NULL)`, id).Scan(&named); err != nil || named {
		return err
	}
	err := deletePlayer(ctx, tx, id, by)
	if errors.Is(err, ErrPlayerInUse) {
		return nil
	}
	return err
}

func writableParticipant(ctx context.Context, tx *sql.Tx, participantID int64) (*TournamentState, *TParticipant, error) {
	st, p, err := participantState(ctx, tx, participantID)
	if err != nil {
		return nil, nil, err
	}
	if st.Status == "complete" {
		return nil, nil, ErrTournamentNotRunning
	}
	return st, p, nil
}

func inTRoster(ctx context.Context, tx *sql.Tx, participantID, playerID int64) error {
	var ok bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM t_roster r JOIN players p ON p.id = r.player_id
		WHERE r.participant_id = ? AND r.player_id = ? AND p.erased_at IS NULL)`, participantID, playerID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrNotInTRoster
	}
	return nil
}

// inTRosterKept is inTRoster for a change to the player themselves.
func inTRosterKept(ctx context.Context, tx *sql.Tx, part *TParticipant, playerID int64) error {
	if err := inTRoster(ctx, tx, part.ID, playerID); err != nil {
		return err
	}
	var kept bool
	if err := tx.QueryRowContext(ctx, "SELECT "+keptBy("?1")+" FROM players pl WHERE pl.id = ?2", part.Team.ID, playerID).Scan(&kept); err != nil {
		return err
	}
	if !kept {
		return ErrPlayerKeptElsewhere
	}
	return nil
}

// AddTournamentPlayer adds a new player to the participant's roster, until
// the tournament starts.
func (s *Store) AddTournamentPlayer(ctx context.Context, participantID int64, p RegistrationPlayer, by *int64, now time.Time) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		st, part, err := writableParticipant(ctx, tx, participantID)
		if err != nil {
			return err
		}
		if st.CurrentRound > 0 {
			return ErrTournamentStarted
		}
		if id, err = addTPlayer(ctx, tx, participantID, p, by, now); err != nil {
			return err
		}
		return audit(ctx, tx, by, "tournament.roster_add", st.Name, map[string]any{"team": part.Team.Name, "player": id})
	})
	return id, err
}

// TournamentCandidates are known players a manager may add to a roster of the
// tournament: not erased, and on none of its rosters.
func (s *Store) TournamentCandidates(ctx context.Context, tournamentID int64, q string) ([]RosterCandidate, error) {
	return s.playerCandidates(ctx, q, "coalesce("+dachTeams+", "+photoTeam+")",
		`EXISTS (SELECT 1 FROM t_roster tr JOIN participants pa ON pa.id = tr.participant_id
		  WHERE pa.tournament_id = ? AND tr.player_id = pl.id)`, tournamentID)
}

// AddKnownTournamentPlayer is AddTournamentPlayer for a player the site knows.
func (s *Store) AddKnownTournamentPlayer(ctx context.Context, participantID, playerID int64, by *int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		st, part, err := writableParticipant(ctx, tx, participantID)
		if err != nil {
			return err
		}
		if st.CurrentRound > 0 {
			return ErrTournamentStarted
		}
		if err := addKnownTPlayer(ctx, tx, st.ID, participantID, playerID, now); err != nil {
			return err
		}
		return audit(ctx, tx, by, "tournament.roster_add", st.Name, map[string]any{"team": part.Team.Name, "player": playerID})
	})
}

func (s *Store) UpdateTournamentPlayer(ctx context.Context, participantID, playerID int64, p RegistrationPlayer, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		st, part, err := writableParticipant(ctx, tx, participantID)
		if err != nil {
			return err
		}
		if st.CurrentRound > 0 {
			return ErrTournamentStarted
		}
		if err := inTRosterKept(ctx, tx, part, playerID); err != nil {
			return err
		}
		old, err := playerAdmin(ctx, tx, playerID, 0)
		if err != nil {
			return err
		}
		return updatePlayer(ctx, tx, playerID, PlayerSettings{old.Slug, p.Name, p.Nickname, old.Discord}, by)
	})
}

// RemoveTournamentPlayer takes a player without a deck off the roster, until
// the tournament starts. One created for it goes too, if nothing else names them.
func (s *Store) RemoveTournamentPlayer(ctx context.Context, participantID, playerID int64, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		st, part, err := writableParticipant(ctx, tx, participantID)
		if err != nil {
			return err
		}
		if st.CurrentRound > 0 {
			return ErrTournamentStarted
		}
		if err := inTRoster(ctx, tx, participantID, playerID); err != nil {
			return err
		}
		var deck bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM t_decks WHERE participant_id = ? AND player_id = ?)",
			participantID, playerID).Scan(&deck); err != nil {
			return err
		}
		if deck {
			return ErrPlayerHasDeck
		}
		var created bool
		if err := tx.QueryRowContext(ctx, "DELETE FROM t_roster WHERE participant_id = ? AND player_id = ? RETURNING new_player",
			participantID, playerID).Scan(&created); err != nil {
			return err
		}
		if err := audit(ctx, tx, by, "tournament.roster_remove", st.Name, map[string]any{"team": part.Team.Name, "player": playerID}); err != nil {
			return err
		}
		if !created {
			return nil
		}
		return deleteUnusedPlayer(ctx, tx, playerID, by)
	})
}

func (s *Store) SetTournamentPlayerPhoto(ctx context.Context, participantID, playerID int64, path *string, by *int64) (old *string, err error) {
	err = s.Write(ctx, func(tx *sql.Tx) error {
		_, part, err := writableParticipant(ctx, tx, participantID)
		if err != nil {
			return err
		}
		if err := inTRosterKept(ctx, tx, part, playerID); err != nil {
			return err
		}
		old, err = setPlayerPhoto(ctx, tx, playerID, path, by)
		return err
	})
	return old, err
}

type TDeck struct {
	ID          int64
	Participant int64
	Team        MatchTeam
	Slot        int
	Player      DeckPlayer
	Name        *string
	Inks        string
	List        string
	SubmittedAt string
}

const tDeckQuery = `
	SELECT d.id, d.participant_id, t.id, t.slug, t.name, d.slot, p.id, p.slug, p.name, d.name, d.inks, d.list, d.submitted_at
	FROM t_decks d JOIN players p ON p.id = d.player_id
	JOIN participants pa ON pa.id = d.participant_id JOIN teams t ON t.id = pa.team_id`

func (s *Store) queryTDecks(ctx context.Context, where string, args ...any) ([]TDeck, error) {
	rows, err := s.db.QueryContext(ctx, tDeckQuery+" WHERE "+where+" ORDER BY lower(t.name), t.id, d.slot", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TDeck{}
	for rows.Next() {
		var d TDeck
		if err := rows.Scan(&d.ID, &d.Participant, &d.Team.ID, &d.Team.Slug, &d.Team.Name, &d.Slot, &d.Player.ID,
			&d.Player.Slug, &d.Player.Name, &d.Name, &d.Inks, &d.List, &d.SubmittedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) ParticipantDecks(ctx context.Context, participantID int64) ([]TDeck, error) {
	return s.queryTDecks(ctx, "d.participant_id = ?", participantID)
}

func (s *Store) TournamentDecks(ctx context.Context, tournamentID int64) ([]TDeck, error) {
	return s.queryTDecks(ctx, "pa.tournament_id = ?", tournamentID)
}

type TDeckWrite struct {
	ParticipantID int64
	Slot          int
	PlayerID      int64
	Name          *string
	Inks          string
	List          string
}

// SaveTournamentDeck puts a deck on a slot. Managers change decks only before
// the tournament starts; admins any time.
func (s *Store) SaveTournamentDeck(ctx context.Context, d TDeckWrite, admin bool, by *int64, now time.Time) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		st, part, err := writableParticipant(ctx, tx, d.ParticipantID)
		if err != nil {
			return err
		}
		if st.CurrentRound > 0 && !admin {
			return ErrDecksClosed
		}
		if err := inTRoster(ctx, tx, d.ParticipantID, d.PlayerID); err != nil {
			return err
		}
		var used bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM t_decks WHERE participant_id = ? AND player_id = ? AND slot <> ?)",
			d.ParticipantID, d.PlayerID, d.Slot).Scan(&used); err != nil {
			return err
		}
		if used {
			return ErrDeckPlayerUsed
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO t_decks (participant_id, slot, player_id, name, inks, list, submitted_at, submitted_by)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (participant_id, slot) DO UPDATE SET player_id = excluded.player_id, name = excluded.name,
				inks = excluded.inks, list = excluded.list, submitted_at = excluded.submitted_at, submitted_by = excluded.submitted_by`,
			d.ParticipantID, d.Slot, d.PlayerID, d.Name, d.Inks, d.List, stamp(now), by); err != nil {
			return err
		}
		return audit(ctx, tx, by, "tournament.deck", st.Name, map[string]any{"team": part.Team.Name, "slot": d.Slot, "inks": d.Inks})
	})
}

func (s *Store) DeleteTournamentDeck(ctx context.Context, participantID int64, slot int, admin bool, by *int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		st, part, err := writableParticipant(ctx, tx, participantID)
		if err != nil {
			return err
		}
		if st.CurrentRound > 0 && !admin {
			return ErrDecksClosed
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM t_decks WHERE participant_id = ? AND slot = ?", participantID, slot)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrNoDeck
		}
		return audit(ctx, tx, by, "tournament.deck_delete", st.Name, map[string]any{"team": part.Team.Name, "slot": slot})
	})
}
