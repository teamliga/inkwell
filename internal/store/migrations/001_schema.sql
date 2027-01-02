-- Inkwell's schema, squashed on 2027-01-01 from 49 migrations (and once before,
-- on 2026-11-05), before any database held real data. Changes from here on are
-- new migrations (002_…); this file must not change once deployed.
--
-- Conventions: imported rows keep the original site's id in source_id (unique) for
-- idempotent re-import. Times are RFC 3339 text, calendar days 'YYYY-MM-DD'.

-- Server state: data_version (bumped by every Store.Write, so public ETags change),
-- cards_synced_at (Unix time of the last Lorcast sync), notify_baseline (Unix time
-- of the first notification run), schema_baseline (below) and, in a demo database
-- only, demo_seed, demo_logins, demo_scenario and demo_guide (store.SeedDemo,
-- store.ReplaceDemo; the last three hold text).
CREATE TABLE meta (
    key   TEXT PRIMARY KEY,
    value INTEGER NOT NULL
) WITHOUT ROWID;

-- schema_baseline marks a database created from this squashed schema. One
-- migrated by the files before a squash has another value or none, and
-- store.Open refuses it instead of treating its old schema as this one.
INSERT INTO meta (key, value) VALUES ('data_version', 1), ('cards_synced_at', 0), ('schema_baseline', 2);

CREATE TABLE seasons (
    id                    INTEGER PRIMARY KEY,
    name                  TEXT NOT NULL,
    starts_on             TEXT,
    is_current            INTEGER NOT NULL DEFAULT 0,
    -- The top N divisions play playoffs (Regelwerk §2.2); today both do.
    playoff_divisions     INTEGER NOT NULL DEFAULT 2 CHECK (playoff_divisions >= 0),
    -- Teams per division boundary that move directly; the next one plays relegation
    -- (§2.4): 1 through the original's Saison 2, 2 from the end of Saison 3.
    direct_moves          INTEGER NOT NULL DEFAULT 2 CHECK (direct_moves IN (1, 2)),
    -- ELO (/ranking): everyone starts at start_elo, and a rated result moves both
    -- ratings by k_factor * (score - expected). The legacy format rates each game,
    -- a drawn overtime game scoring half; dach2027 rates each individual Bo3.
    start_elo             INTEGER NOT NULL DEFAULT 1200 CHECK (start_elo > 0),
    k_factor              INTEGER NOT NULL DEFAULT 32 CHECK (k_factor > 0),
    -- Legacy format: playoff games count too; relegation games never do.
    -- dach2027 doesn't read it (its rated stages are fixed in the code).
    elo_includes_playoffs INTEGER NOT NULL DEFAULT 1,
    -- What each team is asked to contribute to the league's running costs in
    -- this season, NULL until it is set. The league charges no fee.
    cost_share_cents      INTEGER CHECK (cost_share_cents IS NULL OR cost_share_cents BETWEEN 0 AND 1000000),
    source_id             TEXT UNIQUE,
    -- Admin edits the importer keeps. Set when an admin changes
    -- a row: from then on an import run leaves the row as the admin left it, like
    -- players.image_set_at does for photos, so admin work before the final import
    -- isn't lost. season_teams.roster_edited_at covers the team's roster in that
    -- season, which the importer otherwise replaces as a whole.
    edited_at             TEXT,
    -- The season's deck format. legal_sets NULL: a card is legal if Lorcast marks
    -- a printing of it 'legal' in core and none 'banned'; else a JSON array of set
    -- codes ('9', '10', 'P1', …), a card being legal if a printing is in one.
    -- banned_cards: card names (decks.Key) banned on top of the format.
    legal_sets            TEXT CHECK (legal_sets IS NULL OR json_type(legal_sets) = 'array'),
    banned_cards          TEXT CHECK (banned_cards IS NULL OR json_type(banned_cards) = 'array'),
    -- How many matches of the season managers may put on one day (German time),
    -- over all divisions: what the league can stream and judge in an evening.
    -- 0 is no limit. Admins set dates beyond it in the Spielplan.
    max_matches_per_day   INTEGER NOT NULL DEFAULT 0 CHECK (max_matches_per_day BETWEEN 0 AND 20),
    -- The versioned competition format (season-4.md §2): 'legacy' is the Regelwerk
    -- of Saison 2 and 3, 'dach2027' the Ligakonzept 2027, opt-in per season. Matches
    -- (and so their live rooms) and tournaments pin the format their season had
    -- when they were created, so changing a season later can't rewrite a played
    -- match or replay. Rows inserted without a format take their season's.
    competition_format    TEXT NOT NULL DEFAULT 'legacy'
        CHECK (competition_format IN ('legacy', 'dach2027'))
);

CREATE UNIQUE INDEX one_current_season ON seasons (is_current) WHERE is_current;

CREATE TABLE teams (
    id                 INTEGER PRIMARY KEY,
    slug               TEXT NOT NULL UNIQUE,
    name               TEXT NOT NULL,
    short              TEXT,
    logo_path          TEXT,
    logo_scale         REAL NOT NULL DEFAULT 1 CHECK (logo_scale > 0),
    active             INTEGER NOT NULL DEFAULT 1,
    sort_order         INTEGER NOT NULL DEFAULT 0,
    discord            TEXT,
    founded            TEXT,
    source_id          TEXT UNIQUE,
    edited_at          TEXT,
    -- Teams' own links, as on the original's team pages, kept by the team's
    -- managers and admins. Shown only once the team has agreed (below).
    homepage           TEXT,
    instagram          TEXT,
    twitch             TEXT,
    youtube            TEXT,
    twitter_x          TEXT,
    -- Consent to publish personal data on Inkwell (Sebastian, 2026-12-18). Until a
    -- team's manager agrees, the team's links and Discord are stored but not
    -- shown; until a streamer agrees, their photo, bio and links aren't.
    -- Results, names and decklists are always public. Withdrawing clears both
    -- columns. Imported rows arrive without consent.
    publish_consent_at TEXT,
    publish_consent_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    -- §2: DACH teams; all three countries count the same. NULL for teams that
    -- haven't said, which keeps them from being ready for a dach2027 season.
    country            TEXT CHECK (country IS NULL OR country IN ('DE', 'AT', 'CH'))
);

CREATE TABLE players (
    id           INTEGER PRIMARY KEY,
    slug         TEXT NOT NULL UNIQUE,
    name         TEXT NOT NULL,
    nickname     TEXT,
    discord      TEXT,
    -- Stored, but shown only with the player's consent (player_photo_consents).
    image_path   TEXT,
    role         TEXT,
    source_id    TEXT UNIQUE,
    -- Set when an admin uploads or removes a player's photo: from then on the
    -- importer leaves image_path alone, so a photo removed at a player's request
    -- doesn't come back with the next import run.
    image_set_at TEXT,
    -- Erasing a player on request (DSGVO). Their results stay
    -- under a placeholder name; the importer leaves an erased player alone, so the
    -- next import run doesn't bring the name back.
    erased_at    TEXT,
    edited_at    TEXT
);

CREATE TABLE season_teams (
    season_id          INTEGER NOT NULL REFERENCES seasons(id),
    team_id            INTEGER NOT NULL REFERENCES teams(id),
    division           INTEGER NOT NULL,
    -- Entered only for a relegation duel, not part of the division's table.
    is_qualifier       INTEGER NOT NULL DEFAULT 0,
    edited_at          TEXT,
    roster_edited_at   TEXT,
    -- Regelwerk §1.2 (5): once the season runs, a team may change its captain
    -- once; set when it does.
    captain_changed_at TEXT,
    -- The country a team plays a season for (§2) belongs to that season's entry,
    -- so a later change leaves finished seasons alone. teams.country is what the
    -- next entry starts with.
    country            TEXT CHECK (country IS NULL OR country IN ('DE', 'AT', 'CH')),
    PRIMARY KEY (season_id, team_id)
);

CREATE TRIGGER season_teams_country AFTER INSERT ON season_teams WHEN NEW.country IS NULL
BEGIN
    UPDATE season_teams SET country = (SELECT country FROM teams WHERE id = NEW.team_id)
    WHERE season_id = NEW.season_id AND team_id = NEW.team_id;
END;

-- Several places enter teams, so a team that is back gets its
-- roster_edited_at back from removed_season_teams here.
CREATE TRIGGER season_teams_return AFTER INSERT ON season_teams
WHEN EXISTS (SELECT 1 FROM removed_season_teams r JOIN teams t ON t.source_id = r.team_source_id
    WHERE r.season_id = NEW.season_id AND t.id = NEW.team_id)
BEGIN
    UPDATE season_teams SET roster_edited_at = (SELECT r.roster_edited_at FROM removed_season_teams r
        JOIN teams t ON t.source_id = r.team_source_id WHERE r.season_id = NEW.season_id AND t.id = NEW.team_id)
    WHERE season_id = NEW.season_id AND team_id = NEW.team_id;
    DELETE FROM removed_season_teams WHERE season_id = NEW.season_id
        AND team_source_id = (SELECT source_id FROM teams WHERE id = NEW.team_id);
END;

-- Saison 1–3: one team per player and season. dach2027 seasons keep their
-- rosters in roster_memberships instead.
CREATE TABLE rosters (
    season_id INTEGER NOT NULL REFERENCES seasons(id),
    player_id INTEGER NOT NULL REFERENCES players(id),
    team_id   INTEGER NOT NULL REFERENCES teams(id),
    role      TEXT NOT NULL DEFAULT 'player' CHECK (role IN ('captain', 'player', 'sub')),
    PRIMARY KEY (season_id, player_id),
    FOREIGN KEY (season_id, team_id) REFERENCES season_teams(season_id, team_id)
);

CREATE INDEX rosters_by_player ON rosters(player_id);

CREATE TABLE matchdays (
    id          INTEGER PRIMARY KEY,
    season_id   INTEGER NOT NULL REFERENCES seasons(id),
    no          INTEGER NOT NULL CHECK (no > 0),
    date_from   TEXT,
    date_to     TEXT CHECK (date_to >= date_from),
    -- The Lorcana set played (the stats filter by it).
    set_no      INTEGER,
    source_id   TEXT UNIQUE,
    edited_at   TEXT,
    -- A matchday window's reporting deadline (Ligakonzept §3.1: the Sunday of its
    -- first week) and the event weeks it was extended by, as a JSON array of
    -- {"name", "from", "to"} (§3.2). NULL for seasons laid out by hand.
    report_by   TEXT,
    extended_by TEXT
        CHECK (extended_by IS NULL OR json_type(extended_by) = 'array'),
    UNIQUE (season_id, no),
    -- Target of matches' composite key, so a match can't sit on another season's matchday.
    UNIQUE (season_id, id)
);

CREATE TABLE matches (
    id                 INTEGER PRIMARY KEY,
    season_id          INTEGER NOT NULL,
    matchday_id        INTEGER,
    stage              TEXT NOT NULL DEFAULT 'regular' CHECK (stage IN (
        'regular', 'semi1', 'semi2', 'final', 'third', 'div1_relegation', 'qualifier_relegation')),
    team_a             INTEGER NOT NULL,
    team_b             INTEGER NOT NULL CHECK (team_b <> team_a),
    scheduled_at       TEXT,
    published          INTEGER NOT NULL DEFAULT 0,
    -- Set by whoever enters the result, because overtime and forfeits leave fewer than six games.
    has_result         INTEGER NOT NULL DEFAULT 0,
    -- Official score when it isn't the games played, e.g. a match awarded after a forfeit.
    score_a            INTEGER,
    score_b            INTEGER,
    stream_url         TEXT,
    vod_url            TEXT,
    is_live            INTEGER NOT NULL DEFAULT 0,
    featured           INTEGER NOT NULL DEFAULT 0,
    blind_mode         INTEGER NOT NULL DEFAULT 0,
    judge_id           INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    source_id          TEXT UNIQUE,
    -- Set when an admin changes a match (schedule, result, publishing), like
    -- seasons.edited_at: an import run then keeps the match with its tables, games and
    -- decks as the admin left them.
    edited_at          TEXT,
    competition_format TEXT
        CHECK (competition_format IN ('legacy', 'dach2027')),
    -- A dach2027 duel whose games are all played, waiting for both teams to
    -- confirm the result. Such a match keeps is_live, which also locks its decks
    -- and date; only what is shown as live leaves it out.
    in_review          INTEGER NOT NULL DEFAULT 0,
    CHECK ((score_a IS NULL) = (score_b IS NULL)),
    CHECK (stage <> 'regular' OR matchday_id IS NOT NULL),
    CHECK (NOT (is_live AND has_result)),
    FOREIGN KEY (season_id, matchday_id) REFERENCES matchdays(season_id, id),
    FOREIGN KEY (season_id, team_a) REFERENCES season_teams(season_id, team_id),
    FOREIGN KEY (season_id, team_b) REFERENCES season_teams(season_id, team_id)
);

CREATE INDEX matches_by_season ON matches (season_id, stage);

CREATE INDEX matches_by_matchday ON matches (matchday_id);

-- One of each championship stage per dach2027 season, however it was created.
-- The format is pinned after the insert (matches_pin_format), which the index
-- checks too.
CREATE UNIQUE INDEX matches_dach_championship_stage ON matches(season_id, stage)
WHERE competition_format = 'dach2027' AND stage IN ('semi1', 'semi2', 'final');

CREATE TRIGGER matches_pin_format AFTER INSERT ON matches WHEN NEW.competition_format IS NULL
BEGIN
    UPDATE matches SET competition_format =
        coalesce((SELECT competition_format FROM seasons WHERE id = NEW.season_id), 'legacy')
    WHERE id = NEW.id;
END;

-- §6 has no third place match.
CREATE TRIGGER matches_dach_no_third_insert AFTER INSERT ON matches
WHEN NEW.stage = 'third'
 AND coalesce(NEW.competition_format, (SELECT competition_format FROM seasons WHERE id = NEW.season_id)) = 'dach2027'
BEGIN
    SELECT RAISE(ABORT, 'a dach2027 season has no third place match');
END;

CREATE TRIGGER matches_dach_no_third_update AFTER UPDATE OF stage, competition_format ON matches
WHEN NEW.stage = 'third' AND NEW.competition_format = 'dach2027'
BEGIN
    SELECT RAISE(ABORT, 'a dach2027 season has no third place match');
END;

CREATE TRIGGER matches_transition_fixture_update BEFORE UPDATE OF season_id, stage, competition_format ON matches
WHEN EXISTS (SELECT 1 FROM transition_fixtures f WHERE f.match_id = OLD.id)
  AND (NEW.season_id IS NOT OLD.season_id OR NEW.stage IS NOT OLD.stage OR NEW.competition_format IS NOT OLD.competition_format)
BEGIN
    SELECT RAISE(ABORT, 'a transition fixture keeps its season, stage and format');
END;

-- A match's format is pinned once its room has events: changing it would
-- replay them under the other rules.
CREATE TRIGGER matches_format_pinned_by_room BEFORE UPDATE OF competition_format ON matches
WHEN NEW.competition_format IS NOT OLD.competition_format
    AND EXISTS (SELECT 1 FROM room_events WHERE match_id = OLD.id)
BEGIN
    SELECT RAISE(ABORT, 'matches.competition_format is pinned by its room events');
END;

-- A team's decks for one match, in the order submitted (slot, the original's
-- slotIndex), each played by its player. pairings.deck_a/deck_b say which deck sat
-- at which table. The list text is what was submitted and stays the source of
-- truth; it is parsed when read, so a deck entered before its cards were synced
-- resolves once they are.
CREATE TABLE deck_submissions (
    id              INTEGER PRIMARY KEY,
    match_id        INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
    team_id         INTEGER NOT NULL REFERENCES teams(id),
    slot            INTEGER NOT NULL CHECK (slot >= 1),
    player_id       INTEGER NOT NULL REFERENCES players(id),
    name            TEXT,
    -- The sorted combo id, like pairings.ink_a.
    inks            TEXT NOT NULL,
    list            TEXT NOT NULL,
    submitted_at    TEXT,
    source_id       TEXT UNIQUE,
    -- Who submitted a deck in the manager area; NULL for imported decks.
    submitted_by    INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    -- The judge's check (§3.2 (1)): at most one of approved and rejected is set;
    -- replacing the deck clears both.
    approved_by     INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    approved_at     TEXT,
    rejected_by     INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    rejected_at     TEXT,
    rejected_reason TEXT CHECK (rejected_reason IS NULL OR length(rejected_reason) BETWEEN 1 AND 500),
    UNIQUE (match_id, team_id, slot)
);

CREATE INDEX deck_submissions_by_player ON deck_submissions (player_id);

-- A submission's team plays in its match. A foreign key can't say "team A or B".
CREATE TRIGGER deck_submissions_team_insert BEFORE INSERT ON deck_submissions
WHEN NOT EXISTS (SELECT 1 FROM matches m WHERE m.id = NEW.match_id AND NEW.team_id IN (m.team_a, m.team_b))
BEGIN
    SELECT RAISE(ABORT, 'deck_submissions.team_id does not play in match_id');
END;

CREATE TRIGGER deck_submissions_team_update BEFORE UPDATE OF match_id, team_id ON deck_submissions
WHEN NOT EXISTS (SELECT 1 FROM matches m WHERE m.id = NEW.match_id AND NEW.team_id IN (m.team_a, m.team_b))
BEGIN
    SELECT RAISE(ABORT, 'deck_submissions.team_id does not play in match_id');
END;

-- One deck per team side, by table; tables after the third are deciders (Regelwerk §3.2 (12)).
CREATE TABLE pairings (
    match_id   INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
    table_no   INTEGER NOT NULL CHECK (table_no >= 1),
    player_a   INTEGER REFERENCES players(id),
    player_b   INTEGER REFERENCES players(id),
    deck_a     INTEGER REFERENCES deck_submissions(id),
    deck_b     INTEGER REFERENCES deck_submissions(id),
    is_decider INTEGER GENERATED ALWAYS AS (table_no > 3) VIRTUAL,
    -- The sorted combo id of the player's deck, e.g. 'amber_steel', or one ink for mono decks.
    ink_a      TEXT,
    ink_b      TEXT,
    PRIMARY KEY (match_id, table_no)
);

CREATE TABLE games (
    match_id    INTEGER NOT NULL,
    table_no    INTEGER NOT NULL,
    game_no     INTEGER NOT NULL CHECK (game_no IN (1, 2)),
    a_on_play   INTEGER, -- NULL = not recorded: the original site never recorded who was on the play
    -- 'draw': still unfinished after the five overtime turns, so nobody wins it (§3.2 (9)).
    winner      TEXT NOT NULL CHECK (winner IN ('a', 'b', 'draw')),
    -- Counts for the result but wasn't played, so play/draw statistics leave it out.
    awarded     INTEGER NOT NULL DEFAULT 0,
    overtime    INTEGER NOT NULL DEFAULT 0,
    recorded_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    recorded_at TEXT,
    PRIMARY KEY (match_id, table_no, game_no),
    CHECK (winner <> 'draw' OR overtime),
    FOREIGN KEY (match_id, table_no) REFERENCES pairings(match_id, table_no) ON DELETE CASCADE
);

-- Cards, synced from Lorcast by internal/cards. One row per printing: a card
-- reprinted in a later set has a row for each set.
CREATE TABLE sets (
    code        TEXT PRIMARY KEY, -- Lorcast's set code: '1'…'14', 'P1', 'D23', …
    lorcast_id  TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL,
    released_at TEXT
) WITHOUT ROWID;

CREATE TABLE cards (
    id               TEXT PRIMARY KEY, -- Lorcast's card id, 'crd_…'
    set_code         TEXT NOT NULL REFERENCES sets(code),
    collector_number TEXT NOT NULL,
    name             TEXT NOT NULL,
    version          TEXT,
    -- "name - version" folded by decks.Key; a deck line matches a card by it.
    match_key        TEXT NOT NULL,
    cost             INTEGER NOT NULL,
    -- A combo id like pairings.ink_a: 'amber', or 'emerald_ruby' for a dual-ink card.
    ink              TEXT,
    inkable          INTEGER NOT NULL,
    -- Lorcast's types joined by commas: 'Character', or 'Action,Song'.
    types            TEXT NOT NULL,
    rarity           TEXT NOT NULL,
    -- Lorcast's legality in the core format: 'legal', 'not_legal' or 'banned'.
    core_legality    TEXT,
    -- Only ever fetched by /media/cards/{id}, which caches it.
    image_url        TEXT,
    released_at      TEXT,
    -- Lorcast may set a card-specific deck copy limit. NULL means the normal limit
    -- of four, while zero means that the card may be included any number of times.
    max_copies       INTEGER CHECK (max_copies IS NULL OR max_copies >= 0)
) WITHOUT ROWID;

CREATE INDEX cards_by_key ON cards (match_key);

-- One row per static page; the routes are fixed in the frontend, so the rows are
-- created here and only their text changes. An empty body shows as "follows soon".
CREATE TABLE pages (
    slug       TEXT PRIMARY KEY CHECK (slug GLOB '[a-z]*' AND slug NOT GLOB '*[^a-z0-9-]*'),
    title      TEXT NOT NULL CHECK (title <> ''),
    body       TEXT NOT NULL DEFAULT '', -- Markdown
    updated_at TEXT,
    updated_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL
);

INSERT INTO pages (slug, title) VALUES
    ('regelwerk', 'Regelwerk'),
    ('mitmachen', 'Mitmachen'),
    ('ueber-uns', 'Über uns'),
    ('partner', 'Partner'),
    ('mediakit', 'Mediakit'),
    ('impressum', 'Impressum'),
    ('datenschutz', 'Datenschutz');

-- The intro above the sponsor list, kept in /admin/seiten.
INSERT INTO pages (slug, title) VALUES ('sponsoren', 'Sponsoren');

-- News posts written by hand. A post is public once published_at is set and reached.
CREATE TABLE news (
    id           INTEGER PRIMARY KEY,
    slug         TEXT NOT NULL UNIQUE CHECK (slug GLOB '[a-z0-9]*' AND slug NOT GLOB '*[^a-z0-9-]*'),
    title        TEXT NOT NULL CHECK (title <> ''),
    body         TEXT NOT NULL DEFAULT '', -- Markdown
    season_id    INTEGER REFERENCES seasons(id),
    published_at TEXT, -- RFC 3339; NULL for a draft
    pinned       INTEGER NOT NULL DEFAULT 0,
    created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    updated_at   TEXT,
    source_id    TEXT UNIQUE
);

CREATE INDEX news_published ON news (published_at);

-- A player's old slug and the canonical (latest) one, so a player who changed slug
-- on the original site is one player here and old links still work. slug is text,
-- not a foreign key: the canonical player may not exist before the first import.
-- The store refuses chains (an alias of an alias).
CREATE TABLE player_aliases (
    alias TEXT PRIMARY KEY,
    slug  TEXT NOT NULL,
    note  TEXT,
    CHECK (alias <> slug)
) WITHOUT ROWID;

-- Accounts, sessions, page views, contact messages and team managers are not
-- public data, so writes to them don't bump meta.data_version (Store.writeAuth).

-- An account is created by an invite and has no password until the invite is
-- used (/account-signup#<token>). A disabled account can't log in and its
-- sessions are deleted.
CREATE TABLE accounts (
    id            INTEGER PRIMARY KEY,
    -- Stored lowercased and trimmed (store.NormalizeEmail), so UNIQUE is case-insensitive.
    email         TEXT NOT NULL UNIQUE CHECK (email <> '' AND email = lower(trim(email))),
    name          TEXT NOT NULL DEFAULT '',
    password_hash TEXT, -- argon2id in PHC format; NULL until the invite is used
    created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    password_at   TEXT,
    disabled_at   TEXT,
    -- An account erased at its owner's request (Store.EraseAccount) stays as an
    -- empty row: a deleted row's id could be given to a later account, which would
    -- inherit the activity log and the room events of the erased one.
    erased_at     TEXT
);

-- Roles grant areas: admin (/admin), manager (/manager, for the teams in
-- team_managers), judge (/judge), streamer (/streamer).
CREATE TABLE account_roles (
    account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    role       TEXT NOT NULL CHECK (role IN ('admin', 'manager', 'judge', 'streamer')),
    PRIMARY KEY (account_id, role)
) WITHOUT ROWID;

-- The cookie holds a random token; only its SHA-256 is stored, so a copy of the
-- database can't be used to log in. A session ends at expires_at, which each
-- use moves forward (idle timeout) up to a fixed maximum after created_at.
CREATE TABLE sessions (
    token_hash   BLOB PRIMARY KEY,
    account_id   INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    created_at   TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    expires_at   TEXT NOT NULL
) WITHOUT ROWID;

CREATE INDEX sessions_by_account ON sessions (account_id);

-- One-time links: an invite (/account-signup#<token>) or a password reset
-- (/passwort-reset#<token>). Stored as SHA-256 like sessions. Using a token sets
-- used_at; a newer token of the same kind for the account replaces older ones.
CREATE TABLE tokens (
    token_hash BLOB PRIMARY KEY,
    kind       TEXT NOT NULL CHECK (kind IN ('invite', 'reset')),
    account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    used_at    TEXT,
    created_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL
) WITHOUT ROWID;

CREATE INDEX tokens_by_account ON tokens (account_id, kind);

-- Who did what, for the admin activity log. account_id is the
-- actor (NULL: the system or the command line); target says what was acted on.
-- Rows outlive the account, so there is no foreign key.
CREATE TABLE audit_log (
    id         INTEGER PRIMARY KEY,
    at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    account_id INTEGER,
    action     TEXT NOT NULL CHECK (action <> ''),
    target     TEXT,
    detail     TEXT, -- JSON
    -- The player an entry of the activity log is about, so erasing them scrubs
    -- their entries and not those of someone with the same name. No foreign key,
    -- like the rest of the log.
    player_id  INTEGER
);

CREATE INDEX audit_log_by_at ON audit_log (at);

CREATE INDEX audit_log_by_player ON audit_log (player_id) WHERE player_id IS NOT NULL;

-- Warnings and point deductions (/admin/verwarnungen). A category says what a
-- warning is for and what usually follows; admins edit the list. Only a
-- point deduction changes the table: its points come off the team's match
-- points for the season.
CREATE TABLE warning_categories (
    id          INTEGER PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE CHECK (name <> ''),
    description TEXT NOT NULL DEFAULT '',
    penalty     TEXT NOT NULL DEFAULT 'warning' CHECK (penalty IN (
        'warning', 'game_loss', 'match_loss', 'point_deduction', 'disqualification', 'team_ban')),
    -- What a deduction in this category suggests; only point_deduction has one.
    points      INTEGER CHECK (points > 0),
    sort_order  INTEGER NOT NULL DEFAULT 0,
    -- An inactive category keeps its warnings but can't be picked for new ones.
    active      INTEGER NOT NULL DEFAULT 1,
    CHECK ((penalty = 'point_deduction') = (points IS NOT NULL))
);

-- A starting list in our own words; the league's rulebook decides the details.
INSERT INTO warning_categories (name, description, penalty, points, sort_order) VALUES
    ('Kamera und Technik', 'Kamera, Mikrofon, Sleeves oder Aufbau nicht wie vorgeschrieben; schwerer bei Ausfällen ohne Aufzeichnung.', 'warning', NULL, 10),
    ('Deckliste', 'Liste zu spät abgegeben oder vom Deck abweichend, ohne Einfluss aufs Spiel.', 'warning', NULL, 20),
    ('Illegales Deck', 'Falsch gelistete Karten mit Einfluss aufs Spiel, unzulässige Karten oder Kartenzahl.', 'game_loss', NULL, 30),
    ('Verspätung', 'Wenige Minuten nach Rundenbeginn noch nicht spielbereit im Kanal.', 'warning', NULL, 40),
    ('Nicht angetreten', 'Eine Person erscheint nicht zu ihrem Einzelspiel.', 'match_loss', NULL, 50),
    ('Hilfe von außen', 'Absprachen im Team nach Matchbeginn oder Coaching während des Spiels.', 'game_loss', NULL, 60),
    ('Slow Play', 'Verzögertes Spiel; absichtliches Zeitschinden wiegt schwerer.', 'warning', NULL, 70),
    ('Spielfehler', 'Unbeabsichtigter Regelverstoß im Spiel, etwa zu viele Karten gezogen.', 'warning', NULL, 80),
    ('Unsportliches Verhalten', 'Beleidigungen, aggressives Auftreten oder Ablenken des Gegners.', 'warning', NULL, 90),
    ('Betrug', 'Absichtliches Täuschen oder Manipulieren von Deck, Hand oder Würfen.', 'match_loss', NULL, 100),
    ('Punktabzug', 'Wiederholte oder gehäufte Verstöße; mit den Headjudges bzw. dem Ligarat entschieden.', 'point_deduction', 1, 110),
    ('Ausschluss', 'Ausschluss einer Person vom laufenden Spieltag, etwa nach diskriminierendem Verhalten.', 'disqualification', NULL, 120),
    ('Team-Ausschluss', 'Ein Team steigt vorzeitig aus oder wird für die Saison gesperrt.', 'team_ban', NULL, 130);

-- player_id is NULL for a warning to the whole team. A revoked warning stays
-- for the record but no longer counts.
CREATE TABLE warnings (
    id          INTEGER PRIMARY KEY,
    season_id   INTEGER NOT NULL,
    team_id     INTEGER NOT NULL,
    player_id   INTEGER REFERENCES players(id),
    match_id    INTEGER REFERENCES matches(id) ON DELETE SET NULL,
    category_id INTEGER NOT NULL REFERENCES warning_categories(id),
    note        TEXT NOT NULL DEFAULT '',
    issued_by   INTEGER REFERENCES accounts(id),
    issued_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    revoked_at  TEXT,
    FOREIGN KEY (season_id, team_id) REFERENCES season_teams(season_id, team_id)
);

CREATE INDEX warnings_by_season ON warnings (season_id, team_id);

CREATE INDEX warnings_by_player ON warnings (player_id) WHERE player_id IS NOT NULL;

CREATE INDEX warnings_by_match ON warnings (match_id) WHERE match_id IS NOT NULL;

-- warning_id is the warning a deduction was issued with, if any; deleting
-- the warning can leave the deduction standing.
CREATE TABLE point_deductions (
    id         INTEGER PRIMARY KEY,
    season_id  INTEGER NOT NULL,
    team_id    INTEGER NOT NULL,
    points     INTEGER NOT NULL CHECK (points > 0),
    reason     TEXT NOT NULL DEFAULT '',
    warning_id INTEGER UNIQUE REFERENCES warnings(id) ON DELETE SET NULL,
    created_by INTEGER REFERENCES accounts(id),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    FOREIGN KEY (season_id, team_id) REFERENCES season_teams(season_id, team_id)
);

CREATE INDEX point_deductions_by_season ON point_deductions (season_id, team_id);

-- Views per day (server time, YYYY-MM-DD) and normalised path, counted on the
-- server: no cookies, IDs, addresses or user agents. A day holds a bounded
-- number of paths; the rest are counted under '(andere)'. Rows older than 400
-- days are deleted nightly.
CREATE TABLE page_views (
    day   TEXT NOT NULL,
    path  TEXT NOT NULL,
    count INTEGER NOT NULL CHECK (count > 0),
    PRIMARY KEY (day, path)
) WITHOUT ROWID;

-- Messages from the contact form (/mitmachen), read in /admin/postfach. A
-- handled message is deleted 180 days after handling, any message after two
-- years.
CREATE TABLE contact_messages (
    id         INTEGER PRIMARY KEY,
    created_at TEXT NOT NULL,
    topic      TEXT NOT NULL CHECK (topic IN ('team', 'question', 'press', 'other')),
    name       TEXT NOT NULL CHECK (name <> '' AND length(name) <= 80),
    email      TEXT NOT NULL CHECK (email <> '' AND email = lower(trim(email))),
    team       TEXT CHECK (team <> '' AND length(team) <= 80),
    message    TEXT NOT NULL CHECK (length(message) BETWEEN 10 AND 5000),
    handled_at TEXT,
    handled_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL
);

CREATE INDEX contact_messages_by_created ON contact_messages (created_at);

CREATE INDEX contact_messages_by_handled ON contact_messages (handled_at);

CREATE TABLE team_managers (
    team_id    INTEGER NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
    account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    added_at   TEXT NOT NULL,
    added_by   INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    PRIMARY KEY (team_id, account_id)
) WITHOUT ROWID;

CREATE INDEX team_managers_by_account ON team_managers (account_id);

-- Only the steps a manager ticks; the others (profile, logo, roster) are
-- worked out from the team's data.
CREATE TABLE onboarding_steps (
    team_id INTEGER NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
    step    TEXT NOT NULL,
    done_at TEXT NOT NULL,
    done_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    PRIMARY KEY (team_id, step)
) WITHOUT ROWID;

-- When a team can play, shown to its opponents while they look for a date.
CREATE TABLE schedule_slots (
    id         INTEGER PRIMARY KEY,
    team_id    INTEGER NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
    starts_at  TEXT NOT NULL,
    ends_at    TEXT NOT NULL CHECK (ends_at > starts_at),
    note       TEXT CHECK (note IS NULL OR length(note) <= 200),
    created_at TEXT NOT NULL,
    created_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL
);

CREATE INDEX schedule_slots_by_team ON schedule_slots (team_id, starts_at);

-- A date one team proposes for a match. The other team accepts or declines;
-- the proposer may withdraw it while pending. One left unanswered at
-- respond_by becomes binding (§2.5 (1)): status 'accepted', by_default set.
-- Accepting one supersedes the match's other pending ones.
CREATE TABLE schedule_proposals (
    id         INTEGER PRIMARY KEY,
    match_id   INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
    team_id    INTEGER NOT NULL REFERENCES teams(id),
    starts_at  TEXT NOT NULL,
    respond_by TEXT NOT NULL,
    status     TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'accepted', 'declined', 'withdrawn', 'superseded')),
    by_default INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    created_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    decided_at TEXT,
    decided_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    CHECK ((status = 'pending') = (decided_at IS NULL)),
    CHECK (NOT by_default OR status = 'accepted')
);

CREATE INDEX schedule_proposals_by_match ON schedule_proposals (match_id, status);

CREATE INDEX schedule_proposals_due ON schedule_proposals (respond_by) WHERE status = 'pending';

CREATE TRIGGER schedule_proposals_team_insert BEFORE INSERT ON schedule_proposals
WHEN NOT EXISTS (SELECT 1 FROM matches m WHERE m.id = NEW.match_id AND NEW.team_id IN (m.team_a, m.team_b))
BEGIN
    SELECT RAISE(ABORT, 'schedule_proposals.team_id does not play in match_id');
END;

-- The chat of a match: its two teams' managers, its judge and the admins
-- write in it. team_id is the side the author wrote for, NULL for a judge or
-- an admin.
-- Deleted with the match, by an admin, or by the retention job.
CREATE TABLE match_chat (
    id         INTEGER PRIMARY KEY,
    match_id   INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
    account_id INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    team_id    INTEGER REFERENCES teams(id) ON DELETE SET NULL,
    body       TEXT NOT NULL CHECK (length(body) BETWEEN 1 AND 2000),
    created_at TEXT NOT NULL
);

CREATE INDEX match_chat_by_match ON match_chat (match_id, id);

-- Admin-defined, answered once per team by its managers. season_id NULL: every
-- active team; else the teams entered in that season (not qualifier entries).
-- questions: JSON array of {id, kind ('text'|'choice'|'multi'|'yesno'),
-- label, options, required}. opens_at NULL: a draft.
CREATE TABLE surveys (
    id         INTEGER PRIMARY KEY,
    season_id  INTEGER REFERENCES seasons(id) ON DELETE CASCADE,
    title      TEXT NOT NULL CHECK (title <> ''),
    intro      TEXT NOT NULL DEFAULT '',
    questions  TEXT NOT NULL DEFAULT '[]' CHECK (json_type(questions) = 'array'),
    opens_at   TEXT,
    closes_at  TEXT CHECK (closes_at IS NULL OR opens_at IS NOT NULL),
    created_at TEXT NOT NULL,
    created_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    updated_at TEXT
);

-- answers: JSON object of question id → string, array of strings or boolean.
CREATE TABLE survey_responses (
    survey_id    INTEGER NOT NULL REFERENCES surveys(id) ON DELETE CASCADE,
    team_id      INTEGER NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
    answers      TEXT NOT NULL CHECK (json_type(answers) = 'object'),
    submitted_at TEXT NOT NULL,
    submitted_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    PRIMARY KEY (survey_id, team_id)
) WITHOUT ROWID;

-- Whether a team has contributed its share of the season's running costs
-- (seasons.cost_share_cents), set by admins; nothing is invoiced or due, and
-- nothing is paid through Inkwell. No row: 'open'. note is shown to the
-- team's managers.
CREATE TABLE team_cost_shares (
    season_id  INTEGER NOT NULL,
    team_id    INTEGER NOT NULL,
    status     TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'paid', 'waived')),
    paid_on    TEXT,
    note       TEXT CHECK (note IS NULL OR length(note) <= 500),
    updated_at TEXT NOT NULL,
    updated_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    PRIMARY KEY (season_id, team_id),
    FOREIGN KEY (season_id, team_id) REFERENCES season_teams(season_id, team_id) ON DELETE CASCADE,
    CHECK (paid_on IS NULL OR status = 'paid')
) WITHOUT ROWID;

-- The live rooms: the legacy draft room and the 2027 duel room
-- (internal/draft/dach2027.go), each with its own event types. internal/draft
-- replays a match's room_events (after its last 'reset'); the rows a legacy
-- room writes elsewhere (deck approval, pairings and games,
-- matches.is_live/published) follow from them, so /api/admin/reconstruct-drafts
-- can write them again. It leaves duel rooms out.
CREATE TABLE room_events (
    match_id   INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
    seq        INTEGER NOT NULL CHECK (seq >= 1),
    type       TEXT NOT NULL CHECK (type IN ('open', 'deck_approve', 'deck_reject', 'deck_resubmit', 'deck_override',
        'roll', 'roll_result', 'pick', 'reveal', 'seated', 'game', 'game_void', 'table_end', 'decider_open',
        'decider_seated', 'warning', 'finish', 'reset',
        'lineup', 'check_in', 'seat', 'table_start', 'play_choice', 'time', 'escalate',
        'escalation_taken', 'escalation_closed', 'captain', 'confirm', 'dispute', 'dispute_closed', 'no_show', 'no_show_void',
        'publish', 'reopen', 'concede', 'concede_void')),
    team_id    INTEGER REFERENCES teams(id),
    -- NULL for the server's own events (roll_result, reveal, seated, …).
    account_id INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    payload    TEXT NOT NULL DEFAULT '{}' CHECK (json_type(payload) = 'object'),
    created_at TEXT NOT NULL,
    PRIMARY KEY (match_id, seq)
) WITHOUT ROWID;

CREATE INDEX room_events_calls ON room_events (match_id, seq) WHERE type = 'escalate';

-- The triggers keep each match's events to the types of its pinned format, so
-- a legacy replay never meets a duel event and the other way round.
CREATE TRIGGER room_events_duel_types BEFORE INSERT ON room_events
WHEN (SELECT competition_format FROM matches WHERE id = NEW.match_id) = 'dach2027'
    AND NEW.type NOT IN ('open', 'lineup', 'check_in', 'roll', 'roll_result', 'seat', 'table_start',
        'play_choice', 'game', 'game_void', 'time', 'escalate', 'escalation_taken', 'escalation_closed', 'captain',
        'confirm', 'dispute', 'dispute_closed', 'no_show', 'no_show_void', 'publish', 'reopen', 'reset', 'concede', 'concede_void')
BEGIN
    SELECT RAISE(ABORT, 'room_events.type is not a dach2027 duel event');
END;

CREATE TRIGGER room_events_legacy_types BEFORE INSERT ON room_events
WHEN coalesce((SELECT competition_format FROM matches WHERE id = NEW.match_id), 'legacy') = 'legacy'
    AND NEW.type NOT IN ('open', 'deck_approve', 'deck_reject', 'deck_resubmit', 'deck_override', 'roll', 'roll_result',
        'pick', 'reveal', 'seated', 'game', 'game_void', 'table_end', 'decider_open', 'decider_seated', 'warning',
        'finish', 'reset')
BEGIN
    SELECT RAISE(ABORT, 'room_events.type is not a legacy room event');
END;

CREATE TABLE judge_slots (
    id         INTEGER PRIMARY KEY,
    account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    starts_at  TEXT NOT NULL,
    ends_at    TEXT NOT NULL CHECK (ends_at > starts_at),
    note       TEXT CHECK (note IS NULL OR length(note) <= 200),
    created_at TEXT NOT NULL
);

CREATE INDEX judge_slots_by_account ON judge_slots (account_id, starts_at);

-- options and correct are JSON arrays: the option texts and the indices of
-- the correct ones.
CREATE TABLE judge_questions (
    id         INTEGER PRIMARY KEY,
    prompt     TEXT NOT NULL CHECK (length(prompt) BETWEEN 1 AND 1000),
    options    TEXT NOT NULL CHECK (json_type(options) = 'array'),
    correct    TEXT NOT NULL CHECK (json_type(correct) = 'array' AND json_array_length(correct) >= 1),
    points     INTEGER NOT NULL CHECK (points BETWEEN 1 AND 100),
    active     INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL
);

-- One test link for a candidate. questions is the snapshot of the active
-- questions when it was made ([{prompt, options, correct, points}]), so later
-- edits don't change a test that went out; answers holds the chosen indices
-- per question (null: unanswered). Only the token's SHA-256 is kept.
CREATE TABLE judge_tests (
    id           INTEGER PRIMARY KEY,
    token_hash   BLOB NOT NULL UNIQUE,
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    email        TEXT,
    questions    TEXT NOT NULL CHECK (json_type(questions) = 'array'),
    max_score    INTEGER NOT NULL CHECK (max_score > 0),
    pass_percent INTEGER NOT NULL CHECK (pass_percent BETWEEN 1 AND 100),
    created_at   TEXT NOT NULL,
    created_by   INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    expires_at   TEXT NOT NULL,
    submitted_at TEXT,
    answers      TEXT CHECK (answers IS NULL OR json_type(answers) = 'array'),
    score        INTEGER,
    CHECK ((submitted_at IS NULL) = (score IS NULL) AND (submitted_at IS NULL) = (answers IS NULL))
);

CREATE TABLE streamers (
    id                 INTEGER PRIMARY KEY,
    account_id         INTEGER UNIQUE REFERENCES accounts(id) ON DELETE SET NULL,
    source_id          TEXT UNIQUE,
    slug               TEXT NOT NULL UNIQUE,
    name               TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    bio                TEXT CHECK (bio IS NULL OR length(bio) <= 1000),
    photo_path         TEXT,
    twitch             TEXT,
    youtube            TEXT,
    instagram          TEXT,
    twitter_x          TEXT,
    facebook           TEXT,
    stream_url         TEXT,
    -- Never public.
    discord            TEXT,
    public             INTEGER NOT NULL DEFAULT 1,
    -- SHA-256 of the secret in the streamer's OBS overlay URLs.
    overlay_hash       BLOB UNIQUE,
    -- The match the overlays show; NULL: the streamer's next or running match.
    active_match_id    INTEGER REFERENCES matches(id) ON DELETE SET NULL,
    created_at         TEXT NOT NULL,
    edited_at          TEXT,
    publish_consent_at TEXT,
    publish_consent_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    -- SHA-256 hashes (JSON array) of the names and links an erased streamer had,
    -- so that an import from the original site doesn't bring them back.
    erased_keys        TEXT
);

CREATE TABLE streamer_slots (
    id          INTEGER PRIMARY KEY,
    streamer_id INTEGER NOT NULL REFERENCES streamers(id) ON DELETE CASCADE,
    starts_at   TEXT NOT NULL,
    ends_at     TEXT NOT NULL CHECK (ends_at > starts_at),
    note        TEXT CHECK (note IS NULL OR length(note) <= 200),
    created_at  TEXT NOT NULL
);

CREATE INDEX streamer_slots_by_streamer ON streamer_slots (streamer_id, starts_at);

-- Only the steps ticked by hand (by the streamer, or by an admin for the
-- call with the league); the others follow from the profile.
CREATE TABLE streamer_onboarding (
    streamer_id INTEGER NOT NULL REFERENCES streamers(id) ON DELETE CASCADE,
    step        TEXT NOT NULL,
    done_at     TEXT NOT NULL,
    done_by     INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    PRIMARY KEY (streamer_id, step)
) WITHOUT ROWID;

-- channel: the league's channels ltd1/ltd2, or the streamer's own. The stats
-- are what the streamer reports after the stream (all NULL until then).
CREATE TABLE streams (
    match_id        INTEGER PRIMARY KEY REFERENCES matches(id) ON DELETE CASCADE,
    streamer_id     INTEGER NOT NULL REFERENCES streamers(id),
    co_streamer     TEXT CHECK (co_streamer IS NULL OR length(co_streamer) <= 100),
    channel         TEXT CHECK (channel IN ('ltd1', 'ltd2', 'own')),
    source_id       TEXT UNIQUE,
    claimed_at      TEXT NOT NULL,
    stats_at        TEXT,
    started_at      TEXT,
    ended_at        TEXT,
    peak_viewers    INTEGER CHECK (peak_viewers >= 0),
    unique_viewers  INTEGER CHECK (unique_viewers >= 0),
    unique_chatters INTEGER CHECK (unique_chatters >= 0),
    live_views      INTEGER CHECK (live_views >= 0),
    followers       INTEGER CHECK (followers >= 0),
    subs            INTEGER CHECK (subs >= 0),
    CHECK (ended_at IS NULL OR started_at IS NULL OR ended_at > started_at)
);

CREATE INDEX streams_by_streamer ON streams (streamer_id);

-- The live lore counters the overlay shows (two players, 0-20), per stream.
CREATE TABLE stream_lore (
    match_id   INTEGER NOT NULL REFERENCES streams(match_id) ON DELETE CASCADE,
    table_no   INTEGER NOT NULL CHECK (table_no >= 1),
    lore_a     INTEGER NOT NULL DEFAULT 0 CHECK (lore_a BETWEEN 0 AND 20),
    lore_b     INTEGER NOT NULL DEFAULT 0 CHECK (lore_b BETWEEN 0 AND 20),
    updated_at TEXT NOT NULL,
    PRIMARY KEY (match_id, table_no)
) WITHOUT ROWID;

-- A read-only briefing link for one match (/caster#<token>), made by the
-- match's streamer or an admin. Only the token's SHA-256 is kept.
CREATE TABLE caster_links (
    id         INTEGER PRIMARY KEY,
    match_id   INTEGER NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
    token_hash BLOB NOT NULL UNIQUE,
    label      TEXT CHECK (label IS NULL OR length(label) <= 100),
    created_at TEXT NOT NULL,
    created_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    expires_at TEXT NOT NULL
);

CREATE INDEX caster_links_by_match ON caster_links (match_id);

-- An admin connects ltd1/ltd2 through Twitch OAuth. The tokens are sealed with
-- AES-256-GCM under INKWELL_SECRET_KEY (additional data: the channel).
CREATE TABLE twitch_channels (
    channel        TEXT PRIMARY KEY CHECK (channel IN ('ltd1', 'ltd2')),
    broadcaster_id TEXT NOT NULL,
    login          TEXT NOT NULL,
    tokens         BLOB NOT NULL,
    expires_at     TEXT NOT NULL,
    connected_at   TEXT NOT NULL,
    connected_by   INTEGER REFERENCES accounts(id) ON DELETE SET NULL
) WITHOUT ROWID;

-- The OAuth state between the redirect to Twitch and the callback (10 minutes).
CREATE TABLE twitch_oauth_states (
    state_hash  BLOB PRIMARY KEY,
    channel     TEXT NOT NULL CHECK (channel IN ('ltd1', 'ltd2', 'own')),
    streamer_id INTEGER REFERENCES streamers(id) ON DELETE CASCADE,
    account_id  INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    expires_at  TEXT NOT NULL,
    CHECK ((channel = 'own') = (streamer_id IS NOT NULL))
) WITHOUT ROWID;

-- The qualifier tournament. Teams register on /qualifikation/anmelden; an
-- admin approves a registration, which enters the team as a participant and
-- invites its contact as the team's manager. The tournament is Swiss, team
-- against team; in the legacy format each match is three tables best of two
-- like a league match, so 6 games at most.
--
-- season_id: the season whose qualifier relegation match the tournament decides.
CREATE TABLE tournaments (
    id                 INTEGER PRIMARY KEY,
    season_id          INTEGER REFERENCES seasons(id) ON DELETE SET NULL,
    slug               TEXT NOT NULL UNIQUE,
    name               TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    starts_at          TEXT,
    registration_until TEXT,
    registration_open  INTEGER NOT NULL DEFAULT 0,
    public             INTEGER NOT NULL DEFAULT 1,
    rounds_total       INTEGER NOT NULL CHECK (rounds_total BETWEEN 1 AND 15),
    round_minutes      INTEGER NOT NULL DEFAULT 90 CHECK (round_minutes BETWEEN 10 AND 600),
    status             TEXT NOT NULL DEFAULT 'setup' CHECK (status IN ('setup', 'running', 'complete')),
    info               TEXT CHECK (info IS NULL OR length(info) <= 5000),
    created_at         TEXT NOT NULL,
    finished_at        TEXT,
    -- A tournament taken over from the original (the season-3 qualifier). Its
    -- participants and pairings are replaced as a whole on every import, so they
    -- need no source ids of their own.
    source_id          TEXT,
    competition_format TEXT
        CHECK (competition_format IN ('legacy', 'dach2027')),
    -- The season whose ELO a dach2027 qualifier's individual Bo3s count toward,
    -- kept apart from tournaments.season_id, which stays "the season whose
    -- qualifier relegation the tournament decides". The February 2027
    -- qualifier decides Season 3's relegation and, under the provisional policy
    -- in season-4.md, counts toward Season 4's ELO: season_id = 3,
    -- rating_season_id = 4. NULL means the tournament is rated for no season;
    -- legacy tournaments never are.
    --
    -- No ON DELETE action: a season can't be deleted while a qualifier is rated
    -- toward it.
    rating_season_id   INTEGER REFERENCES seasons(id)
);

CREATE UNIQUE INDEX tournaments_source_id ON tournaments(source_id) WHERE source_id IS NOT NULL;

CREATE INDEX tournaments_by_rating_season ON tournaments(rating_season_id) WHERE rating_season_id IS NOT NULL;

CREATE TRIGGER tournaments_pin_format AFTER INSERT ON tournaments WHEN NEW.competition_format IS NULL
BEGIN
    UPDATE tournaments SET competition_format =
        coalesce((SELECT competition_format FROM seasons WHERE id = NEW.season_id), 'legacy')
    WHERE id = NEW.id;
END;

-- A tournament created in a dach2027 season, in its format, is rated for that
-- season unless it names another. Anything else needs an admin's assignment
-- (Store.SetTournamentRatingSeason).
CREATE TRIGGER tournaments_default_rating_season AFTER INSERT ON tournaments
WHEN NEW.rating_season_id IS NULL AND NEW.season_id IS NOT NULL
 AND (SELECT competition_format FROM seasons WHERE id = NEW.season_id) = 'dach2027'
 AND coalesce(NEW.competition_format, 'dach2027') = 'dach2027'
BEGIN
    UPDATE tournaments SET rating_season_id = NEW.season_id WHERE id = NEW.id;
END;

CREATE TRIGGER tournaments_rating_season_dach_insert BEFORE INSERT ON tournaments
WHEN NEW.rating_season_id IS NOT NULL AND (
    (SELECT competition_format FROM seasons WHERE id = NEW.rating_season_id) IS NOT 'dach2027'
    OR coalesce(NEW.competition_format, (SELECT competition_format FROM seasons WHERE id = NEW.season_id), 'legacy')
       IS NOT 'dach2027')
BEGIN
    SELECT RAISE(ABORT, 'a rated qualifier needs a dach2027 rating season and format');
END;

CREATE TRIGGER tournaments_rating_season_dach_update BEFORE UPDATE OF rating_season_id, competition_format ON tournaments
WHEN NEW.rating_season_id IS NOT NULL AND (
    (SELECT competition_format FROM seasons WHERE id = NEW.rating_season_id) IS NOT 'dach2027'
    OR coalesce(NEW.competition_format, (SELECT competition_format FROM seasons WHERE id = NEW.season_id), 'legacy')
       IS NOT 'dach2027')
BEGIN
    SELECT RAISE(ABORT, 'a rated qualifier needs a dach2027 rating season and format');
END;

-- Once a round was started, which season the Bo3s count toward and the format
-- they were captured under are fixed. The format's first pin (from NULL, by
-- tournaments_pin_format) is not a change.
CREATE TRIGGER tournaments_rating_season_locked BEFORE UPDATE OF rating_season_id, competition_format ON tournaments
WHEN (NEW.rating_season_id IS NOT OLD.rating_season_id
      OR (OLD.competition_format IS NOT NULL AND NEW.competition_format IS NOT OLD.competition_format))
 AND EXISTS (SELECT 1 FROM rounds WHERE tournament_id = OLD.id)
BEGIN
    SELECT RAISE(ABORT, 'the qualifier''s rating season is locked once play started');
END;

-- dropped_after: the last round the team played before it dropped (0: none).
CREATE TABLE participants (
    id            INTEGER PRIMARY KEY,
    tournament_id INTEGER NOT NULL REFERENCES tournaments(id) ON DELETE CASCADE,
    team_id       INTEGER NOT NULL REFERENCES teams(id),
    seed          INTEGER NOT NULL CHECK (seed >= 1),
    checked_in_at TEXT,
    dropped_at    TEXT,
    dropped_after INTEGER,
    created_at    TEXT NOT NULL,
    UNIQUE (tournament_id, team_id),
    CHECK ((dropped_at IS NULL) = (dropped_after IS NULL))
);

-- The players a participant brings; they are players like the league's, so
-- their photos live where the league's do.
CREATE TABLE t_roster (
    participant_id INTEGER NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
    player_id      INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
    added_at       TEXT NOT NULL,
    -- Whether the player was created for this roster entry, so that they can go
    -- with it if nothing else names them.
    new_player     INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (participant_id, player_id)
) WITHOUT ROWID;

CREATE INDEX t_roster_by_player ON t_roster (player_id);

CREATE TABLE rounds (
    tournament_id INTEGER NOT NULL REFERENCES tournaments(id) ON DELETE CASCADE,
    no            INTEGER NOT NULL CHECK (no >= 1),
    started_at    TEXT NOT NULL,
    timer_ends_at TEXT,
    PRIMARY KEY (tournament_id, no)
) WITHOUT ROWID;

-- A bye has no table and no team B and is confirmed as a 6:0 win when it is
-- paired. report_a and report_b are what each side reported:
-- {"gamesA", "gamesB", "intentionalDraw", "by", "at"}; two equal reports
-- confirm the result, two different ones are a conflict for an admin.
CREATE TABLE t_pairings (
    id               INTEGER PRIMARY KEY,
    tournament_id    INTEGER NOT NULL,
    round_no         INTEGER NOT NULL,
    table_no         INTEGER CHECK (table_no IS NULL OR table_no >= 1),
    a_participant    INTEGER NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
    b_participant    INTEGER REFERENCES participants(id) ON DELETE CASCADE,
    games_a          INTEGER CHECK (games_a IS NULL OR games_a BETWEEN 0 AND 6),
    games_b          INTEGER CHECK (games_b IS NULL OR games_b BETWEEN 0 AND 6),
    intentional_draw INTEGER NOT NULL DEFAULT 0,
    status           TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'reported', 'conflict', 'confirmed')),
    report_a         TEXT CHECK (report_a IS NULL OR json_type(report_a) = 'object'),
    report_b         TEXT CHECK (report_b IS NULL OR json_type(report_b) = 'object'),
    confirmed_at     TEXT,
    confirmed_by     INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    FOREIGN KEY (tournament_id, round_no) REFERENCES rounds (tournament_id, no) ON DELETE CASCADE,
    CHECK ((b_participant IS NULL) = (table_no IS NULL)),
    CHECK ((status = 'confirmed') = (games_a IS NOT NULL AND games_b IS NOT NULL)),
    CHECK (a_participant IS NOT b_participant)
);

CREATE UNIQUE INDEX t_pairings_by_table ON t_pairings (tournament_id, round_no, table_no);

CREATE INDEX t_pairings_by_a ON t_pairings (a_participant);

CREATE INDEX t_pairings_by_b ON t_pairings (b_participant);

-- A pairing with captured Bo3s keeps its sides: re-pairing or swapping them
-- would leave the captured players on the wrong teams.
CREATE TRIGGER t_pairings_sides_fixed_after_capture BEFORE UPDATE OF a_participant, b_participant ON t_pairings
WHEN (NEW.a_participant IS NOT OLD.a_participant OR NEW.b_participant IS NOT OLD.b_participant)
 AND EXISTS (SELECT 1 FROM qualifier_bo3_submissions s WHERE s.pairing_id = OLD.id)
BEGIN
    SELECT RAISE(ABORT, 'a pairing with captured Bo3s keeps its sides');
END;

-- One deck per player of the roster; the lists go public once the tournament
-- is finished.
CREATE TABLE t_decks (
    id             INTEGER PRIMARY KEY,
    participant_id INTEGER NOT NULL REFERENCES participants(id) ON DELETE CASCADE,
    slot           INTEGER NOT NULL CHECK (slot BETWEEN 1 AND 8),
    player_id      INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
    name           TEXT CHECK (name IS NULL OR length(name) <= 60),
    -- The sorted combo id, like deck_submissions.inks.
    inks           TEXT NOT NULL,
    list           TEXT NOT NULL,
    submitted_at   TEXT NOT NULL,
    submitted_by   INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    UNIQUE (participant_id, slot),
    UNIQUE (participant_id, player_id)
);

CREATE INDEX t_decks_by_player ON t_decks (player_id);

-- A team's registration. The contact's email, name and Discord and the
-- roster are personal data: they go when the registration is declined or the
-- tournament is finished. An approved one keeps them until then, so admins
-- can reach the contact during the tournament.
CREATE TABLE quali_registrations (
    id            INTEGER PRIMARY KEY,
    tournament_id INTEGER NOT NULL REFERENCES tournaments(id) ON DELETE CASCADE,
    team_name     TEXT NOT NULL CHECK (length(team_name) BETWEEN 2 AND 60),
    email         TEXT,
    manager_name  TEXT,
    discord       TEXT,
    -- [{"name", "nickname"}]
    players       TEXT CHECK (players IS NULL OR json_type(players) = 'array'),
    status        TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'declined')),
    created_at    TEXT NOT NULL,
    decided_at    TEXT,
    decided_by    INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    team_id       INTEGER REFERENCES teams(id) ON DELETE SET NULL,
    CHECK ((status = 'pending') = (decided_at IS NULL))
);

CREATE UNIQUE INDEX quali_registrations_by_name ON quali_registrations (tournament_id, lower(team_name))
WHERE status <> 'declined';

-- Entries for /kalender beside the matchdays: league dates (a break, the
-- playoffs) and outside ones (a set release, a big tournament).
CREATE TABLE calendar_events (
    id         INTEGER PRIMARY KEY,
    title      TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 120),
    starts_on  TEXT NOT NULL,
    ends_on    TEXT CHECK (ends_on IS NULL OR ends_on >= starts_on),
    kind       TEXT NOT NULL CHECK (kind IN ('league', 'external', 'community')),
    location   TEXT CHECK (location IS NULL OR length(location) <= 120),
    url        TEXT,
    created_at TEXT NOT NULL
);

CREATE INDEX calendar_events_by_day ON calendar_events (starts_on);

-- A store's Set Championship. Results are entered or pasted by admins; only
-- the top 8 are kept, under the names the event published.
CREATE TABLE set_champs_events (
    id           INTEGER PRIMARY KEY,
    set_number   INTEGER NOT NULL CHECK (set_number > 0),
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    store_name   TEXT,
    city         TEXT,
    country      TEXT NOT NULL DEFAULT 'DE',
    region       TEXT,
    event_date   TEXT NOT NULL, -- YYYY-MM-DD
    player_count INTEGER CHECK (player_count IS NULL OR player_count >= 0),
    top_cut_size INTEGER CHECK (top_cut_size IS NULL OR top_cut_size >= 0),
    event_url    TEXT,
    -- The event's id where it came from (the play hub), for re-imports.
    source_id    TEXT UNIQUE,
    created_at   TEXT NOT NULL,
    updated_at   TEXT
);

CREATE INDEX set_champs_events_by_set ON set_champs_events (set_number, event_date);

CREATE TABLE set_champs_top8 (
    event_id    INTEGER NOT NULL REFERENCES set_champs_events(id) ON DELETE CASCADE,
    place       INTEGER NOT NULL CHECK (place BETWEEN 1 AND 8),
    player_name TEXT NOT NULL CHECK (length(player_name) BETWEEN 1 AND 100),
    gamertag    TEXT CHECK (gamertag IS NULL OR length(gamertag) <= 100),
    wins        INTEGER CHECK (wins IS NULL OR wins >= 0),
    losses      INTEGER CHECK (losses IS NULL OR losses >= 0),
    draws       INTEGER CHECK (draws IS NULL OR draws >= 0),
    PRIMARY KEY (event_id, place)
) WITHOUT ROWID;

-- Ranking points per top-8 place.
CREATE TABLE set_champs_points (
    place  INTEGER PRIMARY KEY CHECK (place BETWEEN 1 AND 8),
    points INTEGER NOT NULL CHECK (points BETWEEN 0 AND 1000)
);

INSERT INTO set_champs_points (place, points) VALUES (1, 10), (2, 7), (3, 5), (4, 5), (5, 3), (6, 3), (7, 3), (8, 3);

-- The league's sponsors (/sponsoren). Logos under uploads/sponsors.
CREATE TABLE sponsors (
    id          INTEGER PRIMARY KEY,
    slug        TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    tier        TEXT NOT NULL DEFAULT 'partner' CHECK (tier IN ('main', 'gold', 'silver', 'partner')),
    tagline     TEXT,
    description TEXT NOT NULL DEFAULT '', -- Markdown
    url         TEXT,
    logo_path   TEXT,
    position    INTEGER NOT NULL DEFAULT 0,
    active      INTEGER NOT NULL DEFAULT 1,
    created_at  TEXT NOT NULL,
    updated_at  TEXT
);

-- Recruit links (/r#<token>): an admin hands one out to find judges or
-- streamers; whoever follows it applies, and the admin invites them or not.
-- Accounts still exist only by invite. Only the token's SHA-256 is kept.
CREATE TABLE recruit_links (
    id         INTEGER PRIMARY KEY,
    token_hash BLOB NOT NULL UNIQUE,
    kind       TEXT NOT NULL CHECK (kind IN ('judge', 'streamer')),
    label      TEXT NOT NULL CHECK (length(label) BETWEEN 1 AND 100),
    max_uses   INTEGER CHECK (max_uses IS NULL OR max_uses > 0),
    uses       INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    created_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    expires_at TEXT NOT NULL,
    revoked_at TEXT
);

CREATE TABLE recruit_applications (
    id            INTEGER PRIMARY KEY,
    link_id       INTEGER REFERENCES recruit_links(id) ON DELETE SET NULL,
    kind          TEXT NOT NULL CHECK (kind IN ('judge', 'streamer')),
    name          TEXT NOT NULL,
    email         TEXT NOT NULL,
    discord       TEXT NOT NULL,
    stream_url    TEXT,
    message       TEXT,
    judge_test_id INTEGER REFERENCES judge_tests(id) ON DELETE SET NULL,
    created_at    TEXT NOT NULL,
    status        TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'invited', 'declined')),
    handled_at    TEXT,
    handled_by    INTEGER REFERENCES accounts(id) ON DELETE SET NULL
);

-- Background jobs (internal/jobs): one row per run, kept 90 days, so admins
-- see when each job last ran and how it went, and a daily job that already ran
-- today doesn't run again after a restart. status 'running' left behind by a
-- restart is marked 'error' when the scheduler starts.
CREATE TABLE job_runs (
    id           INTEGER PRIMARY KEY,
    job          TEXT NOT NULL CHECK (job <> ''),
    started_at   TEXT NOT NULL,
    finished_at  TEXT,
    status       TEXT NOT NULL CHECK (status IN ('running', 'ok', 'error')),
    error        TEXT,
    detail       TEXT,
    -- Set when an admin started the run by hand.
    triggered_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    CHECK ((status = 'running') = (finished_at IS NULL))
);

CREATE INDEX job_runs_by_job ON job_runs (job, started_at);

-- What internal/notify sent (mail, Discord) and the Twitch titles the jobs
-- set, so nothing goes out twice. key names the event and the recipient, e.g.
-- 'proposal.created:12:account:7'; no address is stored. 'skipped': not sent
-- on purpose (the channel was off, or the event predates the first run).
CREATE TABLE notifications_sent (
    key        TEXT PRIMARY KEY,
    channel    TEXT NOT NULL CHECK (channel IN ('mail', 'discord', 'twitch')),
    status     TEXT NOT NULL CHECK (status IN ('sent', 'error', 'skipped')),
    attempts   INTEGER NOT NULL DEFAULT 1 CHECK (attempts >= 1),
    error      TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
) WITHOUT ROWID;

-- Integrations an admin sets up in /admin/integrationen rather than in the
-- env file: the SMTP server, the Discord webhooks and the Twitch app. A row
-- overrides the env file's values; without one, those apply. value is JSON
-- without secrets; secret is a JSON object of the secrets (passwords, webhook
-- URLs), sealed with INKWELL_SECRET_KEY (internal/secretbox, 'settings:<key>'
-- as AAD).
CREATE TABLE settings (
    key        TEXT PRIMARY KEY CHECK (key IN ('mail', 'discord', 'twitch')),
    value      TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(value)),
    secret     BLOB,
    updated_at TEXT NOT NULL,
    updated_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL
) WITHOUT ROWID;

-- A streamer's own Twitch channel, connected by the streamer through OAuth,
-- for the title, commercial and raid buttons on streams on channel 'own'.
-- Tokens sealed like twitch_channels', with 'streamer:<id>' as AAD.
CREATE TABLE streamer_twitch (
    streamer_id    INTEGER PRIMARY KEY REFERENCES streamers(id) ON DELETE CASCADE,
    broadcaster_id TEXT NOT NULL,
    login          TEXT NOT NULL,
    tokens         BLOB NOT NULL,
    expires_at     TEXT NOT NULL,
    connected_at   TEXT NOT NULL
);

-- The match timer the judge runs in the draft room and streamers show through
-- an OBS browser source. elapsed_ms is what ran before started_at; started_at
-- is set only while it runs. table_no says which table it counts for (NULL:
-- the match as a whole).
CREATE TABLE match_timers (
    match_id   INTEGER PRIMARY KEY REFERENCES matches(id) ON DELETE CASCADE,
    table_no   INTEGER CHECK (table_no IS NULL OR table_no BETWEEN 1 AND 9),
    duration_s INTEGER NOT NULL DEFAULT 2400 CHECK (duration_s BETWEEN 60 AND 14400),
    started_at TEXT,
    elapsed_ms INTEGER NOT NULL DEFAULT 0 CHECK (elapsed_ms >= 0),
    updated_at TEXT NOT NULL,
    updated_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL
);

-- The dated events a season's calendar is laid out around: extension weeks
-- (DLCs, Easter), the makeup week, the finals and the preseason qualifier and
-- relegation. internal/calendar turns them into matchday windows.
CREATE TABLE season_events (
    id        INTEGER PRIMARY KEY,
    season_id INTEGER NOT NULL REFERENCES seasons(id) ON DELETE CASCADE,
    kind      TEXT NOT NULL CHECK (kind IN ('extension', 'makeup', 'finals', 'qualifier', 'relegation')),
    name      TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    date_from TEXT NOT NULL,
    date_to   TEXT NOT NULL CHECK (date_to >= date_from)
);

CREATE INDEX season_events_by_season ON season_events(season_id, date_from);

-- The move of every team from one season into the next (season-4.md §2,
-- internal/league.PreviewTransition): the source season's regular-season
-- tables frozen once complete, the officially finalized qualifier ranking,
-- the two relegation ties' results and, once, the publication that enters
-- next season's divisions. One transition per source and per target season.
CREATE TABLE league_transitions (
    id                     INTEGER PRIMARY KEY,
    from_season_id         INTEGER NOT NULL UNIQUE REFERENCES seasons(id) ON DELETE CASCADE,
    to_season_id           INTEGER NOT NULL UNIQUE REFERENCES seasons(id) ON DELETE CASCADE
        CHECK (to_season_id <> from_season_id),
    kind                   TEXT NOT NULL CHECK (kind IN ('expansion_2027', 'regular')),
    -- {"division1": [...], "division2": [...]}, each row with the team's id.
    standings              TEXT NOT NULL CHECK (json_valid(standings)),
    frozen_at              TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    frozen_by              INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    qualifier_finalized_at TEXT,
    qualifier_finalized_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    published_at           TEXT,
    published_by           INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    -- league.TransitionResult as published.
    result                 TEXT CHECK (result IS NULL OR json_valid(result)),
    CHECK ((published_at IS NULL) = (result IS NULL)),
    CHECK (published_at IS NULL OR qualifier_finalized_at IS NOT NULL)
);

-- A published transition is history: nothing of it changes any more, and no
-- row of an unpublished one moves into it.
CREATE TRIGGER league_transitions_published_update BEFORE UPDATE ON league_transitions
WHEN OLD.published_at IS NOT NULL
BEGIN
    SELECT RAISE(ABORT, 'league transition already published');
END;

CREATE TRIGGER league_transitions_published_delete BEFORE DELETE ON league_transitions
WHEN OLD.published_at IS NOT NULL
BEGIN
    SELECT RAISE(ABORT, 'league transition already published');
END;

-- The qualifier's final ranking, entered by hand so it doesn't depend on the
-- tournament's format, which the council has yet to decide.
CREATE TABLE transition_qualifier_places (
    transition_id INTEGER NOT NULL REFERENCES league_transitions(id) ON DELETE CASCADE,
    position      INTEGER NOT NULL CHECK (position >= 1),
    team_id       INTEGER NOT NULL REFERENCES teams(id),
    PRIMARY KEY (transition_id, position),
    UNIQUE (transition_id, team_id)
);

CREATE TRIGGER transition_qualifier_places_published_insert BEFORE INSERT ON transition_qualifier_places
WHEN (SELECT published_at FROM league_transitions WHERE id = NEW.transition_id) IS NOT NULL
BEGIN
    SELECT RAISE(ABORT, 'league transition already published');
END;

CREATE TRIGGER transition_qualifier_places_published_delete BEFORE DELETE ON transition_qualifier_places
WHEN (SELECT published_at FROM league_transitions WHERE id = OLD.transition_id) IS NOT NULL
BEGIN
    SELECT RAISE(ABORT, 'league transition already published');
END;

CREATE TRIGGER transition_qualifier_places_published_update BEFORE UPDATE ON transition_qualifier_places
WHEN (SELECT published_at FROM league_transitions WHERE id = OLD.transition_id) IS NOT NULL
  OR (SELECT published_at FROM league_transitions WHERE id = NEW.transition_id) IS NOT NULL
BEGIN
    SELECT RAISE(ABORT, 'league transition already published');
END;

-- A relegation tie's totals, upper team first. A tie level on tables and games
-- is decided only by a league official's ruling, never automatically.
CREATE TABLE transition_ties (
    transition_id   INTEGER NOT NULL REFERENCES league_transitions(id) ON DELETE CASCADE,
    tie             TEXT NOT NULL CHECK (tie IN ('division1_division2', 'division2_qualifier')),
    tables_upper    INTEGER NOT NULL CHECK (tables_upper BETWEEN 0 AND 4),
    tables_lower    INTEGER NOT NULL CHECK (tables_lower BETWEEN 0 AND 4),
    games_upper     INTEGER NOT NULL CHECK (games_upper BETWEEN 0 AND 8),
    games_lower     INTEGER NOT NULL CHECK (games_lower BETWEEN 0 AND 8),
    no_show_team_id INTEGER REFERENCES teams(id),
    winner_team_id  INTEGER NOT NULL REFERENCES teams(id),
    ruling          TEXT CHECK (ruling IS NULL OR length(trim(ruling)) BETWEEN 1 AND 2000),
    recorded_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    recorded_by     INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    PRIMARY KEY (transition_id, tie)
);

CREATE TRIGGER transition_ties_published_insert BEFORE INSERT ON transition_ties
WHEN (SELECT published_at FROM league_transitions WHERE id = NEW.transition_id) IS NOT NULL
BEGIN
    SELECT RAISE(ABORT, 'league transition already published');
END;

CREATE TRIGGER transition_ties_published_delete BEFORE DELETE ON transition_ties
WHEN (SELECT published_at FROM league_transitions WHERE id = OLD.transition_id) IS NOT NULL
BEGIN
    SELECT RAISE(ABORT, 'league transition already published');
END;

CREATE TRIGGER transition_ties_published_update BEFORE UPDATE ON transition_ties
WHEN (SELECT published_at FROM league_transitions WHERE id = OLD.transition_id) IS NOT NULL
  OR (SELECT published_at FROM league_transitions WHERE id = NEW.transition_id) IS NOT NULL
BEGIN
    SELECT RAISE(ABORT, 'league transition already published');
END;

-- Ligakonzept 2027 duel results (season-4.md §3). A duel is four individual
-- Bo3 tables, plus a captains' Bo1 in a level championship knockout; the legacy
-- pairings and games tables can't hold that (game_no 1–2, decider tables > 3),
-- so legacy matches keep them and dach2027 matches use these.
--
-- Every published revision is kept for the audit trail. At most one revision
-- of a match is current (superseded_at IS NULL); none while the result is
-- reopened. Revisions are only ever added, so matches, players and deck lists
-- referenced by a published result can't be deleted (no ON DELETE action).
CREATE TABLE dach_results (
    id              INTEGER PRIMARY KEY,
    match_id        INTEGER NOT NULL REFERENCES matches(id),
    revision        INTEGER NOT NULL CHECK (revision >= 1),
    -- 'room': confirmed by both teams in the live room, source_revision is the
    -- room's result revision. 'admin': a correction, source_revision is the
    -- revision it replaces (0 for none), so concurrent corrections conflict.
    source          TEXT NOT NULL CHECK (source IN ('room', 'admin')),
    source_revision INTEGER NOT NULL CHECK (source_revision >= 0),
    -- Hash of the result's content: a repeated submission is recognised by it.
    digest          TEXT NOT NULL,
    no_show         TEXT CHECK (no_show IN ('a', 'b')),
    tables_a        INTEGER NOT NULL,
    tables_b        INTEGER NOT NULL,
    tables_drawn    INTEGER NOT NULL,
    games_a         INTEGER NOT NULL,
    games_b         INTEGER NOT NULL,
    points_a        INTEGER NOT NULL,
    points_b        INTEGER NOT NULL,
    -- NULL for a drawn league duel and for a level relegation duel awaiting
    -- the league's ruling (season-4.md §3: advancement stays blocked).
    winner          TEXT CHECK (winner IN ('a', 'b')),
    decided_by      TEXT NOT NULL CHECK (decided_by IN (
        'tables', 'games', 'draw', 'no_show', 'captain', 'ruling', 'pending_ruling')),
    ruling_note     TEXT,
    ruling_by       INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    ruling_at       TEXT,
    confirmed_a     INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    confirmed_b     INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    reason          TEXT,
    published_by    INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    published_at    TEXT NOT NULL,
    superseded_at   TEXT,
    reopened_by     INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    reopen_reason   TEXT,
    UNIQUE (match_id, revision),
    UNIQUE (match_id, source, source_revision),
    CHECK ((winner IS NULL) = (decided_by IN ('draw', 'pending_ruling'))),
    CHECK ((decided_by = 'ruling') = (ruling_note IS NOT NULL)),
    CHECK ((decided_by = 'no_show') = (no_show IS NOT NULL))
);

CREATE UNIQUE INDEX dach_results_current ON dach_results(match_id) WHERE superseded_at IS NULL;

CREATE TABLE dach_result_tables (
    result_id INTEGER NOT NULL REFERENCES dach_results(id),
    -- 1–4 the individual Bo3s, 5 the captains' Bo1.
    table_no  INTEGER NOT NULL CHECK (table_no BETWEEN 1 AND 5),
    kind      TEXT NOT NULL CHECK (kind IN ('table', 'captain_decider')),
    status    TEXT NOT NULL CHECK (status IN ('completed', 'forfeit')),
    -- The players as they played, whatever rosters say later.
    player_a  INTEGER REFERENCES players(id),
    player_b  INTEGER REFERENCES players(id),
    deck_a    INTEGER REFERENCES deck_submissions(id),
    deck_b    INTEGER REFERENCES deck_submissions(id),
    games_a   INTEGER NOT NULL CHECK (games_a BETWEEN 0 AND 2),
    games_b   INTEGER NOT NULL CHECK (games_b BETWEEN 0 AND 2),
    -- The player ahead on games wins, also at 1–0 when the time ran out; level
    -- is a draw. A forfeited table goes to the other side whatever its games.
    outcome   TEXT NOT NULL CHECK (outcome IN ('a', 'b', 'draw')),
    forfeit   TEXT CHECK (forfeit IN ('a', 'b')),
    PRIMARY KEY (result_id, table_no),
    CHECK ((kind = 'captain_decider') = (table_no = 5)),
    CHECK ((status = 'forfeit') = (forfeit IS NOT NULL)),
    CHECK (status = 'forfeit' OR (player_a IS NOT NULL AND player_b IS NOT NULL AND player_a <> player_b))
);

CREATE INDEX dach_result_tables_by_player_a ON dach_result_tables(player_a);

CREATE INDEX dach_result_tables_by_player_b ON dach_result_tables(player_b);

CREATE TABLE dach_result_games (
    result_id INTEGER NOT NULL,
    table_no  INTEGER NOT NULL,
    game_no   INTEGER NOT NULL CHECK (game_no BETWEEN 1 AND 3),
    winner    TEXT NOT NULL CHECK (winner IN ('a', 'b')),
    on_play   TEXT CHECK (on_play IN ('a', 'b')),
    PRIMARY KEY (result_id, table_no, game_no),
    FOREIGN KEY (result_id, table_no) REFERENCES dach_result_tables(result_id, table_no)
);

-- A league admin confirming a duel result for a team (§3: only as an
-- exception, with a reason). Written in the transaction that appends the
-- room's confirm event, which it names, so neither exists without the other.
-- Kept for the audit trail: no ON DELETE action on the match or its events.
CREATE TABLE duel_admin_confirmations (
    id           INTEGER PRIMARY KEY,
    match_id     INTEGER NOT NULL,
    event_seq    INTEGER NOT NULL,
    team_id      INTEGER NOT NULL REFERENCES teams(id),
    revision     INTEGER NOT NULL CHECK (revision >= 1),
    account_id   INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    reason       TEXT NOT NULL CHECK (reason <> '' AND reason = trim(reason) AND length(reason) <= 1000),
    confirmed_at TEXT NOT NULL,
    UNIQUE (match_id, event_seq),
    UNIQUE (match_id, team_id, revision),
    FOREIGN KEY (match_id, event_seq) REFERENCES room_events(match_id, seq)
);

-- §2 minimum age 13: an account attests it for the player. No birth date is
-- kept. Attested once per player, not per season.
CREATE TABLE player_attestations (
    player_id   INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('min_age_13')),
    attested_at TEXT NOT NULL,
    attested_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    PRIMARY KEY (player_id, kind)
) WITHOUT ROWID;

-- dach2027 rosters are dated memberships, because a player may change teams
-- during the season and earlier lineups must keep naming the team they played
-- for.
--
-- §9: a player's stint on a team's roster in a season. kind: 'initial' joined
-- before the first matchday window, 'addition' and 'transfer' after it (both
-- count against the team's two additions). effective_matchday is the first
-- fixture slot the player may play: 0 before matchday 1, a matchday number,
-- or the slot after the last matchday for the finals; NULL until an admin
-- rules on a change the concept leaves open (ruling says how). A stint is
-- never deleted: leaving sets left_at.
CREATE TABLE roster_memberships (
    id                 INTEGER PRIMARY KEY,
    season_id          INTEGER NOT NULL,
    team_id            INTEGER NOT NULL,
    player_id          INTEGER NOT NULL REFERENCES players(id),
    kind               TEXT NOT NULL CHECK (kind IN ('initial', 'addition', 'transfer')),
    joined_at          TEXT NOT NULL,
    effective_matchday INTEGER CHECK (effective_matchday >= 0),
    ruling             TEXT,
    ruled_by           INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    left_at            TEXT CHECK (left_at IS NULL OR left_at >= joined_at),
    -- The stint a transfer ended on the other team.
    transfer_from      INTEGER REFERENCES roster_memberships(id),
    created_by         INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    left_by            INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    -- An addition or transfer entered by mistake is voided, not deleted: it ends,
    -- no longer counts against the team's two additions, and stays on record with
    -- the admin's reason.
    voided_at          TEXT CHECK (voided_at IS NULL OR left_at IS NOT NULL),
    voided_by          INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    void_reason        TEXT CHECK ((void_reason IS NULL) = (voided_at IS NULL)),
    -- The stint that ended in the same step to make room for this one.
    replaced_id        INTEGER REFERENCES roster_memberships(id),
    FOREIGN KEY (season_id, team_id) REFERENCES season_teams(season_id, team_id)
);

CREATE UNIQUE INDEX roster_memberships_one_team ON roster_memberships(season_id, player_id) WHERE left_at IS NULL;

CREATE INDEX roster_memberships_by_team ON roster_memberships(season_id, team_id);

-- §9 deputies: a roster player whose account stands in for the manager in
-- the duties listed in permissions (roster.Permissions). A grant is never
-- edited: changing it revokes the row and adds a new one, so the history
-- stays, also past a deleted account (account_id NULL). It lapses with the
-- player's membership. A grant counts only while the account is the one an
-- admin verified as the player's own (player_accounts).
CREATE TABLE team_deputies (
    id          INTEGER PRIMARY KEY,
    season_id   INTEGER NOT NULL,
    team_id     INTEGER NOT NULL,
    account_id  INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    player_id   INTEGER NOT NULL REFERENCES players(id),
    permissions TEXT NOT NULL CHECK (json_type(permissions) = 'array'),
    granted_at  TEXT NOT NULL,
    granted_by  INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    revoked_at  TEXT CHECK (revoked_at IS NULL OR revoked_at >= granted_at),
    revoked_by  INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    FOREIGN KEY (season_id, team_id) REFERENCES season_teams(season_id, team_id)
);

CREATE UNIQUE INDEX team_deputies_one_grant ON team_deputies(season_id, team_id, account_id) WHERE revoked_at IS NULL AND account_id IS NOT NULL;

CREATE INDEX team_deputies_by_account ON team_deputies(account_id) WHERE revoked_at IS NULL;

-- The individual Bo3s of a dach2027 qualifier pairing, entered by a league
-- admin for the ELO (season-4.md, provisional pending the council: every
-- confirmed, completed individual Bo3 of every Season 4 event is rated). They
-- are entered, never derived from t_pairings' game totals, and nothing here
-- fixes the qualifier's format or its number of tables.
--
-- A submission is a pairing's complete set of tables. Corrections add a
-- submission with the next revision and the revision they replace, so two
-- concurrent ones conflict; earlier revisions stay for the audit trail (no ON
-- DELETE action on the pairing or the players; the account that entered one
-- may go, which sets entered_by NULL).
CREATE TABLE qualifier_bo3_submissions (
    id            INTEGER PRIMARY KEY,
    pairing_id    INTEGER NOT NULL REFERENCES t_pairings(id),
    revision      INTEGER NOT NULL CHECK (revision >= 1),
    base_revision INTEGER NOT NULL CHECK (base_revision = revision - 1),
    -- Hash of the tables' content: a repeated submission is recognised by it.
    digest        TEXT NOT NULL,
    reason        TEXT CHECK (reason IS NULL OR (reason <> '' AND reason = trim(reason) AND length(reason) <= 1000)),
    entered_by    INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    entered_at    TEXT NOT NULL,
    -- The sides of the pairing the submission was captured for, as the capture
    -- checked the players against their rosters: the pairing's sides when
    -- entered, in its order.
    participant_a INTEGER NOT NULL REFERENCES participants(id),
    participant_b INTEGER NOT NULL REFERENCES participants(id),
    UNIQUE (pairing_id, revision),
    CHECK (revision = 1 OR reason IS NOT NULL)
);

CREATE TRIGGER qualifier_bo3_submissions_bind_sides BEFORE INSERT ON qualifier_bo3_submissions
WHEN NOT EXISTS (
    SELECT 1 FROM t_pairings p WHERE p.id = NEW.pairing_id
      AND p.a_participant = NEW.participant_a AND p.b_participant = NEW.participant_b)
BEGIN
    SELECT RAISE(ABORT, 'a qualifier submission must name its pairing''s sides in order');
END;

-- The bound sides are never rewritten (entered_by may still be set NULL when
-- the account goes).
CREATE TRIGGER qualifier_bo3_submissions_sides_fixed BEFORE UPDATE OF participant_a, participant_b ON qualifier_bo3_submissions
WHEN NEW.participant_a IS NOT OLD.participant_a OR NEW.participant_b IS NOT OLD.participant_b
BEGIN
    SELECT RAISE(ABORT, 'a qualifier submission''s sides are never rewritten');
END;

CREATE TABLE qualifier_bo3_tables (
    submission_id INTEGER NOT NULL REFERENCES qualifier_bo3_submissions(id),
    table_no      INTEGER NOT NULL CHECK (table_no >= 1),
    kind          TEXT NOT NULL CHECK (kind IN ('table', 'captain_decider')),
    status        TEXT NOT NULL CHECK (status IN ('completed', 'forfeit', 'conceded')),
    -- player_a for the pairing's a_participant, player_b for b_participant,
    -- as they played whatever the rosters say later.
    player_a      INTEGER REFERENCES players(id),
    player_b      INTEGER REFERENCES players(id),
    games_a       INTEGER NOT NULL CHECK (games_a BETWEEN 0 AND 2),
    games_b       INTEGER NOT NULL CHECK (games_b BETWEEN 0 AND 2),
    -- The player ahead on games wins, also at 1–0 when the time ran out; level
    -- is a draw.
    outcome       TEXT CHECK (outcome IN ('a', 'b', 'draw')),
    forfeit_by    TEXT CHECK (forfeit_by IN ('a', 'b', 'both')),
    PRIMARY KEY (submission_id, table_no),
    CHECK ((status = 'completed') = (outcome IS NOT NULL)),
    CHECK ((status = 'completed') = (forfeit_by IS NULL)),
    CHECK (player_a IS NULL OR player_a IS NOT player_b),
    CHECK (status <> 'completed' OR (player_a IS NOT NULL AND player_b IS NOT NULL))
);

CREATE INDEX qualifier_bo3_tables_by_player_a ON qualifier_bo3_tables(player_a);

CREATE INDEX qualifier_bo3_tables_by_player_b ON qualifier_bo3_tables(player_b);

-- Which account is a player's own, as an admin verified it. Operational
-- roster grants (team_deputies) count only for an account linked to their
-- player here.
--
-- A player has at most one account and an account at most one player. A link
-- is never edited: revoking sets revoked_at, and a new link is a new row.
-- account_id is NULL only once the account is deleted or erased, or the
-- player is erased; such rows are history.
CREATE TABLE player_accounts (
    id          INTEGER PRIMARY KEY,
    player_id   INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
    account_id  INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    reason      TEXT NOT NULL CHECK (reason <> '' AND reason = trim(reason) AND length(reason) <= 500),
    verified_at TEXT NOT NULL,
    verified_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    revoked_at  TEXT CHECK (revoked_at IS NULL OR revoked_at >= verified_at),
    revoked_by  INTEGER REFERENCES accounts(id) ON DELETE SET NULL
);

CREATE UNIQUE INDEX player_accounts_one_account ON player_accounts(player_id) WHERE revoked_at IS NULL AND account_id IS NOT NULL;

CREATE UNIQUE INDEX player_accounts_one_player ON player_accounts(account_id) WHERE revoked_at IS NULL AND account_id IS NOT NULL;

-- The championship of a dach2027 season (Ligakonzept 2027 §6, season-4.md §5):
-- only Liga 1 plays it, #1 v #4 and #2 v #3 on the finals weekend's first day,
-- the winners on its second. Seeding freezes Liga 1's complete table after the
-- makeups; the final is drawn from the semis' confirmed results, whose
-- revisions it records.
CREATE TABLE dach_championships (
    season_id      INTEGER PRIMARY KEY REFERENCES seasons(id),
    -- Liga 1 as frozen: [{"rank", "teamId", "points", ...}], in table order.
    standings      TEXT NOT NULL CHECK (json_type(standings) = 'array'),
    semi1_id       INTEGER NOT NULL UNIQUE REFERENCES matches(id),
    semi2_id       INTEGER NOT NULL UNIQUE REFERENCES matches(id),
    -- Civil dates in Europe/Berlin the semis and the final are played on.
    semis_on       TEXT NOT NULL,
    final_on       TEXT NOT NULL CHECK (final_on > semis_on),
    frozen_at      TEXT NOT NULL,
    frozen_by      INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    final_id       INTEGER UNIQUE REFERENCES matches(id),
    semi1_revision INTEGER,
    semi2_revision INTEGER,
    advanced_at    TEXT,
    advanced_by    INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    CHECK (semi1_id <> semi2_id),
    CHECK ((final_id IS NULL) = (advanced_at IS NULL)),
    CHECK ((final_id IS NULL) = (semi1_revision IS NULL)),
    CHECK ((final_id IS NULL) = (semi2_revision IS NULL))
);

-- The dach2027 duels CreateTransitionFixture created for the relegation ties
-- into a season (season-4.md §2). They are played in that target season, so
-- its rosters and ratings apply; the link tells them apart from any other
-- relegation-stage match of the season, such as a rematch entered by hand.
-- Keyed by the target season rather than the transition, so a transition
-- discarded and frozen anew still finds a duel already played.
CREATE TABLE transition_fixtures (
    season_id  INTEGER NOT NULL REFERENCES seasons(id) ON DELETE CASCADE,
    tie        TEXT NOT NULL CHECK (tie IN ('division1_division2', 'division2_qualifier')),
    match_id   INTEGER NOT NULL UNIQUE REFERENCES matches(id) ON DELETE CASCADE,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    created_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    PRIMARY KEY (season_id, tie)
);

-- A fixture is a relegation duel of the season it is linked to, at its tie's
-- stage: the link can't point into another season, and the match can't move.
CREATE TRIGGER transition_fixtures_match_insert BEFORE INSERT ON transition_fixtures
WHEN NOT EXISTS (SELECT 1 FROM matches m WHERE m.id = NEW.match_id AND m.season_id = NEW.season_id
    AND m.competition_format = 'dach2027'
    AND m.stage = CASE NEW.tie WHEN 'division1_division2' THEN 'div1_relegation' ELSE 'qualifier_relegation' END)
BEGIN
    SELECT RAISE(ABORT, 'transition fixture must be a dach2027 relegation duel of its season and tie');
END;

CREATE TRIGGER transition_fixtures_match_update BEFORE UPDATE ON transition_fixtures
WHEN NOT EXISTS (SELECT 1 FROM matches m WHERE m.id = NEW.match_id AND m.season_id = NEW.season_id
    AND m.competition_format = 'dach2027'
    AND m.stage = CASE NEW.tie WHEN 'division1_division2' THEN 'div1_relegation' ELSE 'qualifier_relegation' END)
BEGIN
    SELECT RAISE(ABORT, 'transition fixture must be a dach2027 relegation duel of its season and tie');
END;

-- The target season entries CreateTransitionFixture made for a tie team that
-- had none (season-4.md §2). Only these may be removed again, and only once
-- no fixture, roster or other row of the season uses them; an entry
-- that existed before the fixture is never removed. Publication makes the
-- entries history and drops the rows.
CREATE TABLE transition_fixture_entries (
    season_id  INTEGER NOT NULL,
    team_id    INTEGER NOT NULL,
    tie        TEXT NOT NULL CHECK (tie IN ('division1_division2', 'division2_qualifier')),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    PRIMARY KEY (season_id, team_id),
    FOREIGN KEY (season_id, team_id) REFERENCES season_teams(season_id, team_id) ON DELETE CASCADE
);

-- A player's own consent to their photo being public (Sebastian, 2026-12-19).
-- The account recording it states that the player is 16 or older and agreed;
-- no birth date is kept. Without a row the photo is stored but not shown, so
-- photos of players under 16 never are. Withdrawing deletes the row. The
-- team's consent (teams.publish_consent_at) covers only the team's own links
-- and Discord, not photos.
CREATE TABLE player_photo_consents (
    player_id    INTEGER PRIMARY KEY REFERENCES players(id) ON DELETE CASCADE,
    consented_at TEXT NOT NULL,
    recorded_by  INTEGER REFERENCES accounts(id) ON DELETE SET NULL
);

-- Teams of the original site that an admin took out of a season. Without this
-- row the next import would enter them again, because their edited_at markers
-- went with the entry. By source_id, so it outlasts a deleted team.
CREATE TABLE removed_season_teams (
    season_id        INTEGER NOT NULL REFERENCES seasons(id) ON DELETE CASCADE,
    team_source_id   TEXT NOT NULL,
    removed_at       TEXT NOT NULL,
    roster_edited_at TEXT,
    PRIMARY KEY (season_id, team_source_id)
) WITHOUT ROWID;
