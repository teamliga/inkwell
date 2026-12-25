# How Inkwell works, and why

Reference for the code: the ground rules, the league's domain, the architecture, how each area behaves and the decisions behind it. The rules for Season 4 (the 2027 concept) are in [season-4.md](season-4.md). What is still open is in the [issues](https://github.com/teamliga/inkwell/issues), not here.

## Context

The original Lorcana Teamliga site (luminariteamliga.de) runs Germany's Disney Lorcana team league. Its maintainers have stopped supporting it, and its source was never published. Inkwell rebuilds the site's **functionality** under its own name, with its own design and copy, so the league can keep running on software Sebastian controls. Staging is `https://inkwell-staging.siebert.ai`, behind a login; production gets its own server later ([deployment.md](deployment.md)).

It covers the original's ~55 routes. A one-off importer takes over the original's public data; after go-live there are no more imports.

## Ground rules

- **Copy functions, not the brand or the words.** Don't take the original's name, logo, artwork, page copy, rulebook text or visual identity (its dark/gold Cinzel look). Route paths and JSON shapes are interfaces, so we keep them. Write every text new. The rulebook, imprint and privacy texts come from the league as content it owns, entered in `/admin/seiten`.
- **Lorcana IP:** the footer carries a fan-content disclaimer. Card data and images come from the Lorcast API through our own cache. Ink icons are our own gems (`docs/DESIGN.md`).
- **DSGVO by default:**
  - self-hosted fonts and no third-party requests on page load (card images are proxied; the map is to load tiles only after a click)
  - cookieless first-party analytics
  - minimal personal data, deleted on request (player erase)
- **Player data and photos** are kept by the team's manager (or an admin), never by the players themselves. **Consent to publish** (Sebastian, 2026-12-18, reversing "every photo is public" of 2026-11-08): a team's links and its Discord link are stored but public only once one of the team's managers agreed on `/manager/profil` (`teams.publish_consent_at/_by`; withdrawing clears both). **A player's photo needs the player's own consent** (Sebastian, 2026-12-19, replacing the team's consent for photos): a row in `player_photo_consents` (migration 037), recorded by an admin, by a manager of the player's team in the current season (or a deputy with the roster right in a dach2027 season), or by a manager of a team in a qualifier that isn't over if the team keeps the player (`store.keptBy`), who states that the player is 16 or older and agreed. No birth date is kept, and photos of players under 16 are never shown. Withdrawing deletes the row; the consent moves with the player to another team (`store.shownPhoto`, the one place with this rule). Being in the league requires being on the site: names, results and decklists need no consent, and the 13+ attestation also states that the parents of a player under 16 agreed to the participation. The team that keeps a photo (`store.photoTeam`: current-season league roster, else latest league roster, else latest qualifier roster) only decides which managers see it while it is hidden. The consent is for the player's photo as such: it stays when the photo is replaced. The same people upload and remove the photo. A player none of them looks after asks the league officials: their page says so while it shows a photo, and so does the privacy policy. A streamer's photo, bio and links likewise wait for the streamer's own consent on `/streamer/profil`. Names, results, decklists and logos are always public. Until then, admins and the team's managers (or the streamer) still see the data, `/media/players/{slug}` and `/media/streamers/{slug}` serve it only to them (`private, no-store`), and imported rows arrive without consent. Only the data's owners give a team's or streamer's consent: an account in the team's `team_managers` or the account that owns the streamer profile; admins may only withdraw it. An admin who adds themselves as a team's manager can then agree for it; that is accepted because both steps are audited (`manager.add`, `team.consent`). A streamer profile without an account (imported, `account_id` NULL) can't receive consent until an admin links it to the streamer's account.
- **Rules of the server it runs on:**
  - no host ports, hardening kept, arm64 images
  - bind mounts under `/opt/apps/inkwell/`
  - secrets in `/opt/doco-cd/secrets/<instance>.env`

## What the original does (survey, 2026-11-03)

The original is a React SPA (Tailwind, Radix-style dialogs, Recharts, Leaflet) with a Node/Drizzle/SQLite backend. Its routes, kept verbatim:

| Area | Routes |
|---|---|
| League (public) | `/` `/home` `/tabelle` `/kalender` `/match/:id` `/teamuebersicht` `/team/:slug` `/players` `/player/:slug` `/decklisten` `/deck/:id` `/statistik` `/ranking` `/news` `/rueckblick` |
| Info | `/regelwerk` `/mitmachen` `/ueber-uns` `/partner` `/sponsoren` `/sponsoren/:slug` `/mediakit` `/impressum` `/datenschutz` |
| Accounts | `/login` `/passwort-reset/:token` `/account-signup/:token` `/manager-signup/:token` `/roster/:token` (dropped: managers keep the roster) `/r/:token` (draft room) |
| Dashboards | `/admin` `/manager` `/judge` `/judge-test/:token` (ours: `/judge-test#<token>`) `/streamer` `/caster/:token` (ours: `/caster#<token>`); ours also `/overlay/{scoreboard,decks,lore}#<secret>` |
| Streamers | `/streamer-team` `/streamer-team/:slug` |
| Tournaments | `/qualifikation` `/qualifikation/anmelden` `/quali-turnier` `/quali-turnier/decklisten` `/quali-turnier/team/:name` `/set-champs` `/set-champs/ergebnisse` `/set-champs/rangliste` |
| Community | `/community` `/community/termine` `/community/statistik` `/community/stores` `/community/stores/:id` `/community/events/:id` `/community/spieler/:id` |
| Giveaways | `/gewinnspiel` `/gewinnspiel/:slug` |

The server redirects the original's addresses with a token in the path to `/alter-link/<kind>`, a short page that says where to go now. The redirect drops the token, so it is in no later request, page count or log line of ours; a proxy in front that logs addresses still sees the first request.

The live draft room has no route of its own. `/match/:id` returns `mode` (`recap` for finished matches, preview/draft while a match runs) and renders a `DraftRoom` on `/api/room/:id/*` with an `EventSource`.

The original is still live. Its public JSON can be fetched with curl, at most 2 requests per second, with the User-Agent `Inkwell importer (+https://inkwell.siebert.ai)`. Sebastian keeps an archive of it (`inkwell-original-assets`, not in the repo).

## League domain

The source of truth is the rulebook, `https://luminariteamliga.de/downloads/LTD-Regelwerk-Saison-3.pdf` (as of 28.07.2026), including the Strafenkatalog in its appendix. Section numbers below refer to it. To get its text: `pdftotext` in a `node:24-alpine` container with `apk add poppler-utils`.

- **Teams** (§1.0, §1.2): 5–8 playing members, at most 10 people including manager and captain. Players must be 18+ and live in Germany; that is the manager's responsibility, with no confirmation step. Rosters are frozen from the season's first matchday or first result (§1.2 (3)); after that the captain may change once (§1.2 (5)). All roles count toward the cap of 8 roster entries.
- **Season** → **divisions** 1 and 2, about 10 teams each → **Spieltage** (matchdays) with a date range and a Lorcana **set**. One season is current. A dach2027 season's divisions are shown as Liga 1 and Liga 2 (`league.DivisionName`, `de.levels` in the web app); older seasons keep Division.
- **Team match:** 3 **Tische** (tables), one player pair each, best of 2 (games 1 and 2). The team with more games wins (3 points); level is a draw (1 point).
- **Overtime** (§3.2 (8)–(9)): 40 minutes per table, then 5 overtime turns. A game still unfinished is a **draw** (`games.winner = 'draw'`, overtime only), and a table can end after one game, so fewer than six games (e.g. 3:2, 2:2) is normal.
- **Decider** (§3.2 (12)): a knockout match level after three tables gets decider tables 4, 5, … (`is_decider` is generated from `table_no`), one game each, until one is won. It's assumed, though the rulebook doesn't say, that relegation matches use them too.
- **Standings** (§3.5 (2)): order by points, then game difference, then head to head (a mini table of the tied teams: points, then game difference), then games won; teams level on all of these share a rank. Points are match points minus the season's `point_deductions` (Strafenkatalog S4).
- **Postseason** (§2.2): the top 4 play semis (1 v 4, 2 v 3; the higher seed is team A), then a final and a 3rd-place match. Both divisions play them (Sebastian; `seasons.playoff_divisions`, default 2). A knockout match is won by games over all tables, deciders included.
- **Promotion/relegation** (§2.4) is one match per boundary. The model is per season (`seasons.direct_moves`):
  - 1, through the original's Saison 2: Div 1 #10 down, Div 1 #9 v Div 2 #2 (`div1_relegation`), Div 2 #1 up, Div 2 #10 out, Div 2 #9 v a qualifier team (`qualifier_relegation`).
  - 2, from the end of Saison 3: Div 1 #9–10 down, Div 1 #8 v Div 2 #3, Div 2 #1–2 up, Div 2 #9–10 out, Div 2 #8 v the qualifier team.
  - Both relegation matches belong to the ending season. The qualifier team is entered in that season with `season_teams.is_qualifier`, which keeps it out of the table.
- **Decklists:** the manager submits three decks per match (one per table) in `/manager`. Full lists go to the judge 60 minutes before (§3.2 (1)); the opponent sees only the inks per table from 30 minutes before (§3.2 (2)); full lists are public once the result is published. Managers can't change a deck once inks are revealed, only fill an empty slot until the start, flagged as late (Strafenkatalog 4.3.1). Validation: every card known, 60+ cards, at most 4 per name except card-specific limits read from Lorcast, 1–2 inks, legal in the season's format (`seasons.legal_sets`/`banned_cards`, default Lorcast core legality; the rulebook has no rotation rule). Admins may save an invalid deck with `force`. `blind_mode` is imported but has no effect (decision 2).
- **Scheduling** (§2.1, §2.5): 9 matchdays of 14 days. A regular match plays within its matchday's dates (Berlin). Managers propose dates at least 5 days ahead; the other team accepts or declines, the proposer may withdraw. Dates are due 5 days before the matchday starts (knockouts: 5 days before the match); an unanswered proposal becomes binding then (§2.5 (1); `jobs.RunSchedule`, every 5 minutes, and lazily on read). Later changes go through the admin's `spielplan`.
- **Fees** (§1.2 (6)–(7)): 200 € in Div 1, 60 € in Div 2, due before the first matchday. Inkwell only tracks the status (`team_billing`), set by admins. Season 4 has no due date, so nothing is overdue and no reminder goes out: the 2027 concept sets no fee (§12), and the league has not decided on one.
- **ELO** per single game (checked against the original's Saison 3: all 142 ratings match):
  - start 1200, K 32, both per season
  - a drawn overtime game scores ½
  - ratings kept exact and rounded only for display
  - playoffs optional per season; relegation never counts
  - per person, replayed on every request in date/match/table/game order
  - prizes per division (none in a dach2027 season)
- **Penalties** (Strafenkatalog): levels S1 Verwarnung, S2 Game-Verlust, S3 Match-Verlust, S4 Punktabzug, S5 Ausschluss and S6 Team-Ausschluss. A repeated offence escalates one level, and from S4 up the judge decides together with the head judges or the Ligarat.
- **Ink combos** are sorted pair ids (`amber_amethyst`, …) of the six inks Amber, Amethyst, Emerald, Ruby, Sapphire and Steel. The original orders them differently; `league.Combo` normalises.
- **Qualifier tournament:** Swiss with byes, drops, intentional draws, a round timer, results reported by both sides with conflict detection, and tiebreakers OMW/GW/OGW. Decklists go public after the tournament.

## Architecture

Go + SQLite + React: one static binary and one SQLite file on the shared arm64 VM (stay well under 512 MB). There are no extra services; SSE fan-out and jobs run in-process.

### Backend
- **Layout:** a small `main` at the root holds wiring, config, `spa.go` (templated `index.html` with per-route title, description, canonical and OpenGraph tags, plus page-view counting) and one `cmd_*.go` per subcommand: `seed`, `import`, `cards-sync`, `account`, `alias`. Domain code lives in `internal/`:
  - `store`: DB, migrations and all SQL
  - `api`: one file per area
  - `league`: standings, zones, relegation plan, knockout winner
  - `elo`, `decks` (parser), `cards` (Lorcast sync and image cache), `imagefile`, `importer`, `auth`, `mail`
  - `jobs`: the file sweep and pruning
  - `draft`: the live draft room as a pure state machine (Replay, Validate, Project)
  - `twitch` (OAuth and Helix client), `secretbox` (AES-GCM for stored secrets)
  - `swiss` (pairings and tiebreakers of the qualifier), `community` (the community rating), `notify` (mail and Discord notifications)
- **HTTP:** stdlib `ServeMux` with method+pattern routes.
  - Errors are `api.Error` (`BadRequest/Unauthorized/Forbidden/NotFound/Conflict`, German message). `.On(field)` names the request field, so forms show it there.
  - Public GETs are ETag-cached on `meta.data_version`. News isn't cached, because scheduled posts go live with time.
- **Writes:** every league write goes through `Store.Write`, which bumps `data_version`, and is audited in the same transaction with `audit(ctx, tx, by, action, target, detail)`. Updates audit only what changed (`changed()`); bodies of pages and posts are audited as changed with their length, never the text. Writes that don't touch public data (accounts, sessions, page views, contact messages) use `Store.writeAuth`.
- **Admin edits vs. the importer:** every admin change to an imported row sets its `edited_at` (seasons, teams, players, matchdays, season entries, rosters via `roster_edited_at`, and matches). The importer then keeps that row and reports it as kept. A team taken out of a season has no row left, so `removed_season_teams` remembers it: the importer leaves the team out, unless the source has matches for it there. A duplicate player whose slug is now an alias hands its results to the main player and is deleted. If it holds anything else entered here, such as edited details, a photo consent or an account, it stays and the import names it. New admin features that change imported data must set it too.
- **Auth:**
  - Accounts exist only by invite. The roles are `admin`, `manager`, `judge` and `streamer`, and admin passes every role check (`api.authed`).
  - Passwords are Argon2id (19 MiB × 2, at most two at a time).
  - Sessions are a random token in an `HttpOnly`, `SameSite=Lax` `__Host-` cookie, stored as SHA-256, ending after 14 days idle or 90 days.
  - CSRF protection is `Sec-Fetch-Site`/`Origin` plus JSON-only POSTs (`a.mutation`, 16 KiB; `a.mutationUpTo(limit, h)` for larger bodies).
  - Logins are rate-limited in memory.
  - Invite and reset links live in one `tokens` table; caster, recruit and judge-test links have tables of their own, since they belong to no account.
  - The first admin comes from `ADMIN_BOOTSTRAP_EMAIL`. `inkwell account invite|reset|roles|disable|enable|list` works when no admin can log in.
- **Files** (`internal/imagefile`): uploads of at most 8 MB, decoded, at most 4096 × 4096, re-encoded at no more than 1024 px without metadata, named by content hash.
  - Public files: `uploads/teams` (served at `/media/teams/{slug}`) and `private/players` (served at `/media/players/{slug}`, publicly only with the player's own consent, see the ground rules).
  - Requests never delete files; the nightly sweep removes unreferenced ones after 6 hours. Erasing a player and removing a photo delete the file at once.
- **Cards:** synced daily from Lorcast into `sets`/`cards` (`CARD_SYNC=off` turns it off; `go run . cards-sync [url|dir]` runs it by hand). `/media/cards/{id}` proxies and caches images. Deck lists are parsed when read, so they resolve against cards synced later. Lines without a readable count are left out. The managers' deck check names them, except section headers like "Characters (20)", but they don't make a deck invalid.
- **Security headers:** a strict CSP (`connect-src 'self'`, `img-src 'self' data: blob:`) with a per-response style nonce for Radix, `frame-ancestors 'self'`, nosniff and a referrer policy.
- **Jobs** (`internal/jobs`): an in-process scheduler with persisted `job_runs`; see "How the areas work". `INKWELL_SECRET_KEY` seals kit addresses, Twitch tokens and contest shipping addresses (`internal/secretbox`).
- **Compression:** Gzip in the Go server (`gzip.go`) for text responses: scripts, styles, HTML, JSON, XML, the calendar; not images, fonts, PDFs, ranges, bodies under 1 KB or the draft room's event streams.
- **SEO:** `/sitemap.xml` (sources in `sitemapSources`, `sitemap.go`) and `/robots.txt` (`noIndex`; robots rules match by prefix, so never add a short prefix like `/r`).

### Frontend
- **Stack:**
  - React 19, React Router, Vite, TypeScript and Vitest
  - Tailwind v4 (tokens in `web/src/styles/tokens.css`)
  - Radix wrapped in the `web/src/ui/` kit (Button, Card, Dialog with `dirty`, Select with groups, Combobox, DropdownMenu with `hint`, Table with `TGroup`, Toast with an action, Badge, Skeleton, RouteProgress, …)
  - TanStack Query with `<Query>` boundaries, lucide-react, @fontsource
  - Playwright with axe for e2e
  - Leaflet (community store map, its own lazy chunk; tiles from tile.openstreetmap.org only after the visitor clicks "Karte laden", CSP `img-src` allows that host). Recharts isn't added; charts are hand-drawn SVG.
- **Layout:**
  - `web/src/routes/`: pages, lazy per area (`routes/admin/…`)
  - `web/src/api/`: typed hooks per area
  - `web/src/features/`: shared domain components (TeamCrest, PlayerAvatar, InkPair, MatchCard, StandingsTable, Bracket, Markdown, ContactForm, …)
  - `web/src/features/admin/`: the shared admin parts (`useDialog`/`DialogSwitch`, `ConfirmDialog` with `tone` and `typed`, `SeasonPicker`/`useSeasonParam`/`inSeason`, `AdminTable`/`RowMenu`/`DangerItem`, `ImportedBadge`, `ImageField`, `MarkdownEditor`)
- **i18n:** German only, but every string lives in `web/src/i18n/de/*.ts`, assembled into one `de` by `i18n/de.ts`. Admin texts are `de/admin.ts` plus one `de/admin<Area>.ts` per section, spread into `de.admin`.
- **Gotchas:**
  - `cn()` only joins classes, so expose variants as props.
  - Radix needs the CSP nonce (`lib/csp.ts`).
  - Vitest blanks CSS imports unless they're listed in `test.css.include`.
  - While a Radix menu or dialog is open, it hides everything else from role queries.

### Design system: "Sternstunde"
`docs/DESIGN.md` is the guide (palette, type, motifs, components, navigation). Indigo night surfaces with a starfield in dark mode, "Morgenpapier" in light mode, gold as the single accent, and the six inks as faceted gems with their German names.
- **Tokens:** each is one `light-dark()` value in `web/src/styles/tokens.css`, and `data-theme` pins the scheme (a manual toggle stored in `localStorage`). `contrast.test.ts` checks every text/background pair for WCAG AA, and the e2e axe run fails on serious violations. Don't dim text with `opacity`; use `text-muted`.
- **Type and motion:** *Fraunces* for headings and scores, *Plus Jakarta Sans* for UI text, `tabular-nums` for numbers. Utilities `frame`, `frame-strong`, `hero-glow`, `glimmer`, `label-caps`. Motion is 150–250 ms and off under `prefers-reduced-motion`.
- **Shell:** grouped mega-menus from `web/src/shell/nav.ts` (new areas become one entry each), the ⌘K palette, the live banner, the "Mein Team" shortcut, the phone tab bar with a "Mehr" sheet, a skip link.
- **Built:** TeamCrest, PlayerAvatar (the photo when there is one), InkPair (gems), MatchCard, StandingsTable (zone bars, S/R/N form, deduction badge), Bracket, EmptyState, Skeleton.
- **Phones:** 16 px gutter and no horizontal page scroll at 375 px. Tables drop columns (`max-sm:hidden`) rather than turning into cards.
- **Dashboards** share the admin layout: grouped sidebar from `lg` up, a section picker below it, `max-w-7xl`. The header's account menu links to every role dashboard the account has.

## Data model

The schema is `001_schema.sql`, squashed on 2026-11-05 before any real data existed; a database migrated by the old files is refused (`ErrPreSquash`). New migrations are numbered files in `internal/store/migrations/`. The runner counts applied files, so numbers must land in order, and a deployed migration never changes. Imported rows keep `source_id` (unique) for idempotent re-import. Times are RFC 3339 text in UTC, calendar days `YYYY-MM-DD`.

The list ends at 022. Later files say at their top what they are for.

- `001_schema.sql`:
  - `meta` (`data_version`, `cards_synced_at`, `demo_seed`, `demo_logins`, `demo_scenario`, `demo_guide`, `schema_baseline`)
  - `seasons`, with rules and ELO settings: `playoff_divisions`, `direct_moves`, `start_elo`, `k_factor`, `elo_includes_playoffs`, `elo_prizes`
  - `teams`, `players`, `season_teams` (division, `is_qualifier`), `rosters` (role captain/player/sub), `matchdays` (dates, `set_no`)
  - `matches`: stage `regular|semi1|semi2|final|third|div1_relegation|qualifier_relegation`, plus `scheduled_at`, `published`, `has_result`, official `score_a/b`, `is_live`, `in_review` (a dach2027 duel waiting for both confirmations, shown as such instead of live), `featured`, `blind_mode`, `judge_id`/`streamer_id` (account ids, no FK yet)
  - `pairings`, `games`, `deck_submissions` (match, team, slot, player, inks, list)
  - `sets`, `cards`, `pages`, `news`
- `002_import.sql`: `games.a_on_play` nullable (the original never recorded it) and `player_aliases` (old slug → canonical slug, no chains).
- `003_auth.sql`: `accounts`, `account_roles`, `sessions`, `tokens`, `audit_log`.
- `004_player_photos.sql`: `players.image_set_at` (admin photo changes, which the importer leaves alone).
- `005_player_erase.sql`: `players.erased_at`, `audit_log.player_id`.
- `006_admin_edits.sql`: `edited_at` on seasons, teams, players, matchdays and season entries, plus `season_teams.roster_edited_at`.
- `007_match_edits.sql`: `matches.edited_at`.
- `008_warnings.sql`: `warning_categories` (seeded from the Strafenkatalog), `warnings`, `point_deductions`.
- `009_inbox_analytics.sql`: `page_views` (day, path, count) and `contact_messages`.
- `010_managers.sql`: `team_managers` (team ↔ account) and `onboarding_steps` (the manually ticked steps).
- `011_phase3.sql`: drops `players.image_consent_at`; `season_teams.captain_changed_at`; `seasons.legal_sets`/`banned_cards`; `deck_submissions.submitted_by`; `schedule_slots`, `schedule_proposals` (pending/accepted/declined/withdrawn/superseded, `respond_by`, `by_default`), `match_chat`; `surveys`, `survey_responses`; `team_billing`.
- `012_draft.sql`: `room_events` (match, seq, type, team, account, JSON payload; the draft room's record, replayed after the last `reset`) and the judge's check on `deck_submissions` (`approved_by/at`, `rejected_by/at`, `rejected_reason`), materialised from the events.
- `013_judges.sql`: `judge_slots` (availability windows), `judge_kits` (the kit address, AES-GCM sealed, deleted once shipped), `judge_questions`, `judge_tests` (token hash, a snapshot of the active questions, answers, score).
- `014_streamers.sql`: `streamers` (public profiles; `account_id` optional, `overlay_hash`, `active_match_id`), `streamer_slots`, `streamer_onboarding`, `streams` (one per streamed match: main streamer, co-streamer, channel ltd1/ltd2/own, reported stats), `streamer_payouts`, `stream_lore`, `seasons.stream_rate_cents`; drops `matches.streamer_id`.
- `015_casters_twitch.sql`: `caster_links` (token hash per match), `twitch_channels` (sealed tokens per league channel), `twitch_oauth_states`.
- `016_tournaments.sql`: `tournaments`, `participants`, `rounds`, `t_pairings`, `t_decks`, `quali_registrations`.
- `017_community.sql`: `stores` (lat/lng), `community_players` (display name, optional link to a league player), `community_events`, `community_results`, `calendar_events`.
- `018_extras.sql`: `set_champs_events`, `set_champs_top8`, `set_champs_points`, `contests`, `contest_entries`, `sponsors` (and a `sponsoren` page row for the intro), `recruit_links`, `recruit_applications`.
- `019_jobs.sql`: `job_runs`, `notifications_sent` (unique key per notification).
- `020_foreign_keys.sql`: rebuilds `matches`, `games` and `pages` so `matches.judge_id`, `games.recorded_by` and `pages.updated_by` reference `accounts(id) ON DELETE SET NULL` (bad references nulled first). A later migration that adds an index or trigger on these tables must come after 020.
- `021_integrations.sql`: `settings` (key `mail`/`discord`/`twitch`, JSON value, sealed secrets), `streamer_twitch` (a streamer's own channel and sealed tokens), `twitch_oauth_states` rebuilt with channel `own` and `streamer_id`.
- `022_manager_judge.sql`: `match_timers` (the judge's match timer: table, duration, `started_at` while running, `elapsed_ms`), `team_addresses` (a team's sealed shipping and billing address) and `seasons.max_matches_per_day` (0: no limit).

## API surface

**Public endpoints stay shape-compatible with the original**, so tools like `teamliga-draft` can switch hosts. Fields are only added, never renamed. Shapes were checked against the original's live endpoints.
- Team and division refs stay strings where the original uses strings, with slugs added alongside.
- `matchDate` is German local time without a zone everywhere; ours is `scheduledAt` in RFC 3339.
- `season=current` is accepted wherever `season` is.
- `/api/teams` is a bare array.
- Also in the original's shape: `/api/public/calendar-events`, `/api/public/tournament-current[/decks]`, `/api/public/contest[s]`, `/api/set-champs/events|ranking`, `/api/public/community/{status,stats,upcoming,rankings,stores,store/:id,event/:id,player/:id}` and `/api/recruit/*` (shape kept; ours needs a recruit token). Ours: `/api/public/community/events`.

| | Built |
|---|---|
| Original's shape | `/api/public/streams`, `/api/public/streamers[/:slug]`, `/api/table/:division`, `/api/public/postseason`, `/api/public/matches`, `/api/public/match/:id`, `/api/teams`, `/api/public/team/:slug`, `/api/players/index`, `/api/player/:slug`, `/api/public/decks`, `/api/public/deck/:id`, `/api/public/decklists-status`, `/api/public/elo`, `/api/public/stats`, `/api/public/news` |
| Ours | `POST /api/judge-test` and `/api/judge-test/submit`, `POST /api/caster`, `POST /api/overlay` (tokens and secrets in the body), `/api/public/page/:slug`, `/api/public/site` (which optional areas and pages have content), `/api/public/recap`, `/api/public/news/:slug`, `/api/public/logos`, `POST /api/public/contact`, `POST /api/public/view`, `/calendar.ics[?team=]`, `/media/{cards,teams,players,streamers}/…` |
| Draft room | `/api/room/:id` (the caller's View, public), `/events` (SSE), `open`, `decks/:deck/{approve,reject}`, `decks/:deck[/pdf]`, `override`, `roll`, `pick`, `games`, `games/void`, `tables/:no/end`, `finish`, `reset`, `chat`, `warnings`; `POST /api/admin/reconstruct-drafts` |
| Authenticated | `/api/auth/*`, `/api/admin/*`, `/api/manager/*` (team, roster, decks, schedule, chat, surveys, billing). `/api/judge/*` (matches, claim/release, calls, slots, warnings, kit), `/api/streamer/*` (profile, onboarding, matches, claim/release/update/activate/stats, lore, slots, compensation, kit, overlay secret, briefing, caster links, Twitch actions), `/api/admin/twitch/*`, `/api/admin/integrations/*` (mail, Discord, Twitch app; test, reset), `/api/streamer/twitch/{connect,disconnect}` (own channel), `GET /api/twitch/callback`. `/api/admin/quali*`, `/api/manager/quali*` (check-in, roster, decks, reports), `/api/admin/{community,set-champs,contests,sponsors,recruit,jobs}`. Their paths mirror the original's where they exist; their shapes are ours. |

**What's public:**
- Nothing of a result (score, games, lineup, inks) shows before `matches.published`. A live match is published while it runs.
- Full decklists show once their match is finished and published (`/api/public/deck/{id}/pdf` too). Before that only the two teams see anything: own decks always, the opponent's inks from 30 minutes before the start.
- Player stats count only finished, published matches. They leave out awarded games and count drawn games as played.
- `/statistik` counts regular matches only.
- A Season 4 duel level on tables can still have a winner. Its winner and how it was decided come from `store.DuelResult`, never from comparing the two scores: the API sends `winner` (or `result`) and `decidedBy`. Outside the table, a duel's score is its tables won, 4:0 for a no-show.
- `Store.Standings` ranks a season by its own format, so every page that names a rank or points agrees with `/tabelle`. `Store.Appearances` lists the tables behind the play statistics: for Season 4 the individual Bo3s played to an end, without conceded or forfeited tables and without the captains' Bo1. There is no overtime in Season 4; the pages show Bo3s drawn on time instead.
- A team page's rank and record are those of the season the team plays in a division: the current one, or else the latest (`TeamProfile.Main`). Its roster is the current season's if the team is entered in it at all, for a relegation too (`RosterSeason`). The division in the header goes with the rank.
- The team page's position chart (`Store.TablePositions`) ranks the division anew for each matchday from the results of the matchdays up to it. A postponed match counts for its own matchday, so playing it can change earlier positions. A point deduction counts from the first matchday that ends on or after the day it was issued; the newest position counts every deduction and equals `/tabelle`. The chart needs two matchdays.
- A roster card's games, win rate and ELO are of the roster's season: the games for this team, counted as on the player page, and the rating of `/elo`. A player without a game shows none.
- `/tabelle` names the division's newest matchday with a published result and, while some of its matches have none, how many are played (`Store.MatchdayProgress`).
- `/tabelle` shows a transition's relegation duels under the season whose table they follow (`Store.Relegations`), although they are played in the season they lead into. Once the expansion into Season 4 is frozen, Season 3's zones and preview follow it: nobody goes down directly and #10 plays relegation (`Rules.Expansion`).
- Player `discord` is never public.

## CI

How changes get in is in [CONTRIBUTING.md](../CONTRIBUTING.md), how they reach a server in [deployment.md](deployment.md).

CI (`.github/workflows/ci.yml`) runs on PRs and on pushes to `main`/`staging`, on GitHub's runners: `go`, `web`, `e2e`, `compose`, `image` (an amd64 smoke build; doco-cd builds arm64 on the VM) and `secrets` (gitleaks over the whole history). All six are required for a merge. A PR that changes only `docs/` or the root's Markdown files skips `go`, `web`, `e2e` and `image`; pushes always run everything.

## How the areas work

How each was built is in the git history.

- **Foundations:** CI, the `internal/` layout, typed errors, ETags, security headers, templated meta, the frontend kit and shell (footer with disclaimer, theme toggle), and the demo seed. The seed is `testdata/demo/NNN_*.sql`, maintained by hand. `SEED=demo` fills an empty database and marks it (`meta.demo_seed`); later starts load only newer files, and a database without the marker is never touched. Demo admin: `admin@example.org` / `inkwell-demo-admin`.
- **The public league site:**
  - `/tabelle` (division and season in the URL, zones, form, bracket, relegation preview)
  - `/kalender` and the `/calendar.ics` export
  - `/match/:id` in recap mode
  - `/teamuebersicht` and `/team/:slug`
  - `/players` and `/player/:slug`
  - `/decklisten` and `/deck/:id`
  - `/statistik`, `/ranking` (ELO)
  - `/news` (matchday recaps written from results, plus hand-written posts) and `/news/:slug`
  - `/rueckblick` (season recap)
  - Home and the static pages
  - Markdown is our own subset renderer (`features/Markdown.tsx`), which builds React elements and never HTML.
- **The importer:** `go run . import --from https://luminariteamliga.de` or `--from-archive DIR`, with `--dry-run` for a diff.
  - **What it imports:** seasons 2–3 (teams, players, rosters, matchdays, matches incl. relegation from `/api/public/postseason`, games, decks), photos and logos.
  - **Verification:** each run ends with a report comparing our standings and ELO with the original's.
  - **Duplicates:** duplicate player slugs merge through `player_aliases`. Add the approved ones with `inkwell alias` before an import.
  - **Admin edits:** rows an admin edited, and erased players, are kept. Rosters are rewritten only where no admin touched them.
  - **Original API quirks:** `/api/public/matches` ignores `?season=` and leaves out relegation matches.
- **Accounts:** auth (see Architecture), `/login`, `/konto`, password reset, invites. Mail is SMTP from the env file, off without `SMTP_HOST`, and logged with `MAIL_LOG=1` (staging).
- **The admin** (`/admin`, admins only, lazily loaded):
  - **Overview:** open to-dos, each card linking to its section.
  - **Liga:** `saisons`, `spieltage` (with the original's calendar import, `ORIGINAL_URL`), `teams` (logos, entries), `spieler` (photos, rosters built from the team, copy from the previous season, erase).
  - **Spielbetrieb:**
    - `spielplan`: matches, details, round-robin generator
    - `ergebnisse`: result editor, publish, live, reset
    - `playoffs`: semis from the table, then final and 3rd place, plus relegation
    - `verwarnungen`: warnings, categories, point deductions
  - **Inhalte:** `seiten`, `news`.
  - **System:** `konten` (accounts, roles, invite links), `aktivitaet` (audit log), `postfach` (contact form messages), `analyse` (page views by day, area of the site and path).
  - **Adding a section:** follow an existing one, e.g. matchdays: `internal/store/<area>.go`, `internal/api/admin_<area>.go` registered from `routeAdmin`, `web/src/routes/admin/<Area>.tsx`, `web/src/api/admin<Area>.ts`, `web/src/i18n/de/admin<Area>.ts`, a sidebar entry in `AdminLayout.tsx`, labels for its audit actions in `de/admin.ts` (`activity.actions`), and the page in `web/e2e/admin.ts` for axe and screenshots.
- **Shared UX:** rosters built from the team, long lists with filters in the URL, confirm dialogs that say what follows, undo toasts, field errors at their fields, unsaved-change guards, the route progress bar. Imports keep admin edits.
- **Team managers:**
  - `team_managers` links accounts to teams (several per team, several teams per account). Admins add a manager by email in the team's row menu on `/admin/teams`: a new or pending address gets an invite (role `manager`) to `/manager-signup#<token>`, whose mail names every team the account manages; an active account is linked at once. Removing a pending account's last team takes back its manager role and, if it has no other role, its invite.
  - `/manager` (lazy, the shared `features/DashboardLayout`, team in `?team=`; admins see every team): Übersicht with the onboarding checklist and the team's matches, Profil (Discord, founded, the team's links, logo; sets `teams.edited_at`; and the team's consent to publish, audited `team.consent`/`team.consent_withdraw`), Kader. `/api/manager/*` answers 404 for a team the account doesn't manage.
  - Onboarding steps: `profile`, `logo` and `roster` (≥ 5 in the current season) are computed; `rules` and `discord` are ticked by the manager (`onboarding_steps`). In a dach2027 season `country` and `dach_roster` (6 to 12 players, each with the 13+ attestation) replace `roster`, and the manager ticks `helpers` (deputies and observers), `dach_rules` and `discord`. The ticks are kept per team across seasons, so the 2027 rules have a step of their own.
  - Demo manager: `manager@example.org` / `inkwell-demo-manager`, managing Tintenfische Köln.
- **The live draft room** (Season 3 format; its rules are [below](#the-draft-room-season-3-format)): `internal/draft` replays `room_events` into phases waiting → check (S−60) → preparation (S−30) → roll (S−10 and all six decks approved, or the judge's override) → pick_start → pick_counter → playing → decider_pick (level knockouts) → review → finished. `store.RoomCommand` validates a command and writes its events and their effects in one transaction: deck reviews, and from `seated` on the tables and games through the same `saveResult` as `/admin/ergebnisse`, live and published at once; `finish` writes the complete result. Public standings, stats and ELO still count only `has_result` matches. Every answer and SSE push is the caller's projection (spectator, team, judge, admin), so hidden picks, lists and reasons never reach anyone else. An in-process hub pushes per room (25 s ping, gate timers, 200 streams per room, 1000 in all, 8 per IP, ended on shutdown). Judge = the account in `matches.judge_id` with role `judge`, or an admin. Demo: `judge@example.org` / `inkwell-demo-judge` and `manager2@example.org` / `inkwell-demo-manager2` for match 126.
- **Judges:**
  - `/judge` (lazy, `DashboardLayout`): Übersicht (open calls for a judge from all Season 4 duels, own matches, link to the draft room), Matches (the current season's dated, unjudged, unfinished matches; `fits` marks those inside one of the judge's windows), Verfügbarkeit (windows up to 24 h, at most 100 in the future), Verwarnungen (those the judge issued), Versand (judge-kit address).
  - **Calls for a judge** (Season 4): judges are on call, not assigned to a duel. `GET /api/judge/calls` lists the open ones for judges and admins (polled every 20 seconds on `/judge`, and on `/admin` while there are any). Once a team called, any judge who belongs to neither team is a judge in that duel (`DuelRoom.JudgeCalled`, `store.duelActor`), until the room is reset. Taking a call (`escalation_taken`, once) shows the teams and the other judges that someone is on it; any judge can still close it. A judge of one of the teams sees that there is a call, but not its note, and can't claim that duel; an admin can still assign them.
  - Claim sets `matches.judge_id` only while it is empty (409 otherwise; a claim within the last hour asks first); a judge releases their own claim before S−60 (an undated one any time), later only an admin in `spielplan`. Both go through `Store.Write` (`judge.claim`/`judge.release`) and push open rooms. Only dated matches can be claimed.
  - Kit address: sealed with AES-256-GCM (`internal/secretbox`, key `INKWELL_SECRET_KEY`: 64 hex chars or base64 of 32 bytes; malformed stops startup; unset turns the address off). The AAD binds it to the account. Admins reveal it explicitly (`judge.kit_viewed`) and mark it shipped, which deletes it (`judge.kit_shipped`). A changed key makes stored addresses unreadable; the judge enters it again.
  - Judge test: `/admin/judge-test` keeps a question pool (2–8 options, one or more correct, 1–100 points, active flag) and creates links for candidates (pass percent default 80, valid 1–90 days, default 14). A link snapshots the active questions; the token is shown once and stored as SHA-256. `/judge-test#<token>` (the token stays in the fragment, like every link token) is answered once; a question scores only when the chosen set equals the correct set; the candidate sees score and passed, never the answers. Admins see each answer per link.
  - `/admin/judges` lists every judge account (status, upcoming claims, last match, windows, kit status). Both sections sit in the sidebar group "Personal".
  - Demo: `judge@example.org` has three windows; test token `inkwell-demo-judge-test`.
- **Casters and streamers:**
  - **Profiles:** `streamers` are public on `/streamer-team[/:slug]` when `public`; imported ones have no account until an admin links one. A streamer account without a profile gets one on its first dashboard request. Photos at `/media/streamers/{slug}`; photo, bio and links show only once the streamer agreed on `/streamer/profil` (audited `streamer.consent`/`streamer.consent_withdraw`), name and streams always. Discord is never public.
  - **`/streamer`** (admins pick a profile with `?streamer=`): onboarding (computed profile, photo, twitch, discord; ticked obs, rules; `call` only by admins), matches (claim with a channel: ltd1/ltd2 are busy when another stream on them starts within 3 h; release before S−60 like judges; co-streamer, active toggle, stats after the start), availability, profile, overlay, compensation (season `stream_rate_cents` × the season's league-channel streams with stats; admins record payouts). In a dach2027 season streams run on the own channel only, without stats or pay (Ligakonzept 2027 §12): those parts are hidden, except the pay of the last season before it while anyone has some on record. Also the kit address (shared `kit_addresses`, audited `kit.viewed`/`kit.shipped` for both roles).
  - **Streams** replace `matches.streamer_id`: `/admin/spielplan`'s streamer field and `/admin/streamer` (streams view, CSV export of the stats) write the match's `streams` row. Stats aren't public; profiles and streams are league data (`Store.Write`).
  - **Overlays:** `/overlay/{scoreboard,decks,lore}#<secret>`, outside the site shell with a transparent background, for a 1920×1080 OBS browser source. The secret is per streamer (rotating it invalidates old URLs). The page polls `POST /api/overlay` every 3 s for the active match (the one set active, else running, else next upcoming) and lore. For a Season 3 match it also follows the room's public SSE; for a duel the answer carries the room as a spectator sees it, whoever asks. Scoreboard, decks, lore and timer show a duel's round being played: two tables, or the captains' Bo1; `?tisch=<n>` before the `#` limits decks, lore and timer to one table.
  - **Caster briefing:** `/caster#<token>`, made by the match's streamer or an admin, valid until 2 days after the match. Teams with rank, points, form, roster with ELO, ink combos, last matches, head to head, and decks under the room's rules (inks from S−30, players from `seated`, lists after publishing). The streamer sees the same at `/streamer/briefing/:id`.
  - **Twitch:** admins connect ltd1/ltd2 by OAuth (state hashed, 10 minutes, single use, bound to the admin); tokens sealed, refreshed on expiry or 401. The match's streamer sets the title, runs a commercial or starts a raid for a match on a connected league channel. Off unless `TWITCH_CLIENT_ID`, `TWITCH_CLIENT_SECRET` and `INKWELL_SECRET_KEY` are set. No automatic stats import (Helix has no per-stream viewer history).
  - **Importer:** streamers (with photos) and streams from `/api/public/streamers|streams`, matched by Berlin day and team names; streams whose streamer name isn't in the list are reported and skipped (about 60 of 157 in the live data, often a shortened name).
  - **Home** shows a live stream, or the next one within 7 days, as a link (no embed).
  - Demo: `streamer@example.org` / `inkwell-demo-streamer` streams match 127 on ltd1; overlay secret `inkwell-demo-overlay`; caster token `inkwell-demo-caster`.
- **The qualifier:**
  - Teams register publicly at `/qualifikation/anmelden` (contact, manager name, roster of 5–8; rate-limited, honeypot; no anonymous photo uploads). Admins get a mail per registration and approve or decline in `/admin/qualifikation`; approving enters a new team, or an existing one the admin picks, and invites the contact as manager (`/manager-signup#<token>`). A new team whose name another team already has is refused (409), so a registration can never take over a team by its name. For each registered name the admin says which known player it is; known players keep their name and photo from their own team, so the qualifier team's managers can't change them (`store.keptBy`); the others become new players (`t_roster.new_player`, migration 040), who are deleted again when they leave the roster or the tournament is deleted and nothing else names them. Until round 1 the managers add known players through a search (`Store.TournamentCandidates`: everyone on no roster of this tournament) or add a new one; as on the league roster, a player who was only in an earlier qualifier is then kept by the new team. Contact data is purged on decline, when the tournament finishes, and at the latest 90 days after its start.
  - The tournament is team v team, 3 tables best of 2 like a league match; win 3, draw 1. `internal/swiss`: round 1 by seed, then score groups with float-down, rematches only as a fallback, the bye (6:0 win, left out of the percentages) to the lowest team without one, drops, intentional draws (0:0 with the ID flag). Standings: match points, OMW, GW, OGW (33 % floor), seed.
  - Admins run it in `/admin/qualifikation`: rounds, round timer, pairing edits, results, drops, finish. Managers of a team in a tournament get a "Quali" section in `/manager`: check in before round 1 (teams not checked in are dropped then), roster and decks until round 1, names and photos until the finish, and result reports. Both sides report; matching reports confirm, differing ones are a conflict the admin resolves. Only confirmed results are public.
  - Public: `/qualifikation`, `/quali-turnier` (standings, pairings, round timer, polled every 10 s), `/quali-turnier/decklisten` (inks from round 1, full lists after the finish), `/quali-turnier/team/:name`. The public tournament is the running one, else setup, else the newest finished one.
  - Demo: two checked-in teams, managers `quali@example.org` / `inkwell-demo-quali` and `quali2@example.org` / `inkwell-demo-quali2`, one pending registration.
  - `/admin/playoffs` enters the winner of the season's finished qualifier tournament (`tournaments.season_id`) as its qualifier team, and shows the next season's divisions from the final table and the published relegation results (`SeasonOutcome`; without a qualifier team, Division 2's qualifier spot stays). "Teams eintragen" enters them in a later season (`ApplyOutcome`): missing entries are added, entries without matches move, a qualifier team that won becomes active; teams leaving the league are left alone.
- **Set Champs:** events with their top 8 (under the names the event published), global points per placement (default 10/7/5/5/3/3/3/3), CSV/JSON paste import with a preview; `/set-champs`, `/set-champs/ergebnisse`, `/set-champs/rangliste`; admin `/admin/set-champs`.
- **Community:** stores, events, results and a placement-based community rating (`internal/community`: round-robin ELO over placements, start 1000, K 32 × a category factor, tiers, seasons by set) at `/community` with `termine`, `statistik`, `stores[/:id]`, `events/:id`, `spieler/:id`; rankings filter by category, season, min events and search in the URL. `/admin/community` (stores, events, result paste import, community players with an optional link to a league player, calendar entries). Calendar entries also show on `/kalender`, in `/calendar.ics` and `/api/public/calendar-events`. Erasing a league player unlinks its community players; erasing a community player anonymises it but keeps its placings.
- **Contests, sponsors, recruit links:**
  - `/gewinnspiel[/:slug]`: a raffle (the original's are art contests with voting; its JSON shape is kept with `entries: []`). One entry per email, honeypot, consent, rate limit. Admins draw winners with crypto/rand (audited with entry ids, never emails) and notify them by mail with `/gewinnspiel/versand#<token>`; the address is sealed (`internal/secretbox`), revealed explicitly (audited) and deleted on shipping. Entries are purged 90 days after the end, winners after 180.
  - `/sponsoren[/:slug]`: sponsors by tier and admin order, logos at `/media/sponsors/{slug}` (in the file sweep), https links only; the `sponsoren` page text is the intro.
  - Recruit links `/r#<token>` (admin-made, hashed): judge or streamer applications; judge applicants get the judge test, admins invite after review. In the original `/r/:token` is a draft-room link and recruiting is an open form.
  - Demo: contests `winterlos` (open) and `herbstlaub` (drawn), three sponsors, recruit token `inkwell-demo-recruit`.
- **Jobs and notifications:**
  - `internal/jobs` runs an in-process scheduler with persisted `job_runs` (kept 90 days, at most 500 per job); nightly jobs (03:00 server time) don't re-run after a restart if they already ran since the last 03:00. Nightly: file sweep, retention prune, `VACUUM INTO` backup to `BACKUP_DIR` (default `DATA_DIR/backups`, `inkwell-<UTC>.db`, newest 14 kept, nothing else touched), with `RESTIC_REPOSITORY` set the copy off the host (`offsite`: its own `VACUUM INTO` plus `uploads/` and `private/`, through the restic binary in the image, which encrypts, deduplicates and expires; the forget runs with `--max-unused 0`, so erased data doesn't linger in the repository), cleanup of expired sessions, used or expired tokens, Twitch OAuth states, caster links past their end and unanswered judge tests 30 days after expiry. Every 5 minutes: due proposals become binding and push their rooms. Hourly: card sync. With Twitch on: the default title on ltd1/ltd2 15 minutes before a stream, once, skipped if someone set one by hand. `/admin/jobs` (System) shows the runs and runs a job by hand (`job.run`).
  - `internal/notify` works out events from the database every 2 minutes (kicked by the API after relevant writes) and sends each once (`notifications_sent`, at most 3 attempts; the first run marks what exists as skipped; nothing older than 48 hours is sent late; the nightly prune deletes old records, but keeps those an ordinary edit could make due again: results while their season is current, posts as long as they exist). Mail to active managers: proposals made, accepted, declined or bound by default; new surveys and a reminder 48 hours before closing; fees 14 and 3 days before the first matchday (not in Season 4). Discord (`DISCORD_WEBHOOK_URL`, mentions off, one wait on 429): results (grouped, played within 7 days), corrections of posted results (the last posted score is a `discord.score:<match>:<score>` record), complete matchdays, news posts, the day's streams from 9:00, and open calls for a judge from a Season 4 duel (without what the team wrote; one that is taken or closed by then is skipped).
  - The admin overview lists unpaid fees. The admin overview has a "Betrieb" card (Impressum or Datenschutz without a text, no mail server, no successful backup or, if set up, copy off the host in 26 hours, jobs whose latest run failed) and a card for pending qualifier registrations.
- **Privacy in what's built:**
  - Page views store no cookies, ids, addresses or user agents, and never token paths. The beacon counts only known pages, at most 500 paths a day, pruned after 400 days.
  - Contact messages are kept 180 days after handling, two years at most. Admins get a notice mail without the sender's data.
  - The audit log names a warning's player by id. It is pruned nightly (2026-12-22): logins and failed logins, which hold an email and an IP address, after 90 days, everything else after three years, except `tournament.rating_season`, which the app reads.
  - An account is erased in place (`Store.EraseAccount`, migration 038): SQLite would give a deleted row's id to a later account. Everyone with an account can download their data (`/api/auth/export`). A streamer's profile row stays too, with `erased_keys` (hashes), which the importer checks; deleting that row would let the next import create the streamer again.
  - A team's shipping and billing address (`team_addresses`) stay until a manager deletes them or the team is deleted; unlike kit and contest addresses they are needed every season, so nothing prunes them. The audit log records that one was saved, viewed or deleted, never its content.
- **Optional areas and integrations:**
  - **Optional content is hidden until it exists.** `store.SiteContent` / `/api/public/site` says which areas have content: sponsors (active), contests (published and started), Set Champs (events), community (stores or events), streamer team (public profiles), qualifier (a public tournament), and which content pages have a text. The mega menu, the phone "Mehr" sheet, ⌘K, the footer and the sitemap link only those; a menu or footer column left empty goes. The routes stay reachable by URL. Mitmachen always shows (contact form). Rules, imprint and privacy texts are written by admins in `/admin/seiten`.
  - **Integrations in the admin** (`/admin/integrationen`, System; `internal/settings`): SMTP server, Discord webhooks per purpose (default, results and matchdays, news, streams, calls for a judge) and the Twitch app. Calls for a judge go only to their own webhook, never to the default or the env file's: spectators don't see them in the room, and the default channel may be public. Stored values win over the env file, which stays the fallback (and the only way on a server without `INKWELL_SECRET_KEY` for anything with a secret). Secrets are sealed (AAD `settings:<key>`), write-only, never audited; changes are audited as `settings.save`/`settings.reset`. Test buttons send a mail to the admin and a message per webhook. The mail sender and webhooks are read per send, so no restart is needed.
  - **Streamers use their own Twitch.** A streamer connects their channel on `/streamer/profil` (OAuth, same scopes); streams on channel `own` then get the title, commercial and raid buttons, without the league channels' time window. League channels ltd1/ltd2 stay optional (`/admin/streamer`); the automatic title job only touches them.
- **Good to know:**
  - The fixture league (`SEED=demo`) has fixed dates around November 2026. The e2e build keeps them current with its own clock; anywhere else it ages. Staging runs `SEED=season-4` (`internal/demo`) instead, which is rebuilt around today every night.
  - Vitest at full parallelism can time out on long admin tests on a loaded machine; `--maxWorkers=4` passes.

## The draft room (Season 3 format)

`internal/draft` (pure state machine and per-viewer projection), `internal/store/room.go`, `internal/api/room*.go` and the `DraftRoom` on `/match/:id`. Season 4's duel room is in [season-4.md](season-4.md).

**Phases** (S = `scheduled_at`; an undated match moves only via `open`, which also passes every time gate):

| Phase | Starts | Who acts |
|---|---|---|
| waiting | before S−60 | managers use /manager/decks |
| check | S−60 (lists to the judge) | judge: approve, reject (with reason), override, open; managers resubmit a rejected slot until the start (flagged late) |
| preparation | S−30 | all six decks' inks visible to both teams; check continues |
| roll | S−10 (or open) and all six approved, or the judge's override | each manager rolls a d20 (server, crypto/rand); a tie rolls again |
| pick_start | roll with a winner | each manager picks the start deck hidden; revealed together |
| pick_counter | start decks revealed | each manager picks the counter deck hidden; the remaining one follows; `seated` |
| playing | `seated` | managers and judge report games, end a table; judge voids or corrects |
| decider_pick | knockout level after the tables | each manager picks the decider deck |
| review | all tables done (a regular match may end level) | judge finishes; at a knockout still level after table 9, the judge awards it |
| finished | `finish` | — |

**Events** (`room_events`, JSON object payloads; replay starts after the last `reset`): open, deck_approve, deck_reject, deck_resubmit, deck_override, roll, roll_result, pick (hidden), reveal, seated, game, game_void, table_end, decider_open, decider_seated, warning, finish (with `award` for an awarded knockout), reset. `RoomCommand` replays, validates and writes the events and their effects in one IMMEDIATE transaction: deck review columns, and from `seated` on the pairings and games via `saveResult`, with `is_live` set (and `published` at `seated` only, so an admin's unpublish holds); `finish` writes the complete result. `/admin/reconstruct-drafts` rebuilds all this from the events.

**Decided here, as the rulebook doesn't say:**
1. Judge = the account in `matches.judge_id` with role `judge`, or any admin. Admins may act for a team (`team: "a"|"b"`).
2. Either manager or the judge reports a game; the first report counts. Only judge or admin correct (report again) or void (a table's last game only, not once a later decider is open). Judge or admin finish.
3. `open` lets judge or admin start early; while open, decks follow the empty-only rule. Once the seeding began (a roll winner), a rejected deck can't be resubmitted.
4. Override needs three decks per team; a missing deck is a forfeit via /admin/ergebnisse.
5. Decider on the play: the roll winner at even tables (4, 6, …), the loser at odd ones (5, 7, …); a drawn decider opens the next. Kept as the default (2026-11-09); it lives in `internal/draft`.
6. `table_end` after one game only if game 1 went to overtime; correcting it to no overtime reopens the table.
7. Room chat is the match's scheduling chat (`match_chat`): managers, judge and admins; spectators can't read it.
8. Judge warnings use `CreateWarning` with the match, no deduction, not shown to spectators.
9. Spectators see phase, timers, rolls and "picked" flags; players and inks per table from `seated`; tables, score and game log only to participants until the match is published. Full lists never appear in the room.
10. `ResetResult` appends `reset`, clears the deck reviews, and the room checks again. If an admin stops the live match after `seated`, game reports, voids, table ends, picks and finish answer 409 until it is live again (which publishes it again) or has a result.
11. Once the room seated the tables (since its last reset), the room's events hold the games: `/admin/ergebnisse` can only save a complete result, which ends the room, or reset it (`ErrRoomHoldsGames`). Corrections during the match go through the room. A semi whose final and third place match exist keeps its winner (`ErrSemiFollowed`) until those are deleted.

**View** (`GET /api/room/:id`, every mutation answer and SSE `state` push): `matchId, seq, serverNow, phase, gates, opened, override, stopped, viewer{role, side, can[]}, teams, decks, roll, picks{round, table, a, b, revealed}, tables[{no, a, b, games[{no, onPlay, winner, overtime, awarded, voidable}], done, nextOnPlay, canEnd}], score, warnings?, log`. SSE: `event: state` with `id: <seq>` (the first state is always sent), `event: chat` to participants only, a 25 s ping; caps of 200 streams per room, 1000 in all and 8 per IP; the viewer is rechecked every 5 minutes; streams end on shutdown. Schedule, result, deck and chat changes elsewhere push to open rooms (except `jobs.RunSchedule`).

## Manager and judge areas compared with the old tool

From the league's descriptions of its old tool (25/26 November 2026):

- **Manager:** the start page counts down to the scheduling deadline of the next match without a date; matches name judge and streamer and link the stream or its recording; `/manager/versand` keeps a shipping and a billing address (sealed like kit addresses, AAD `team-address:<team>:<kind>`; admins read them on `/admin/teams`, audited as `team.address_viewed`) and downloads the DSGVO export (`GET /api/manager/team/{slug}/export`, audited as `team.data_export`: account, sessions, own audit entries, team, the other managers by name, rosters, fees, slots, proposals, chat, survey answers, warnings without the judge's note, addresses; nothing a manager can't see elsewhere); a match's date page shows the league calendar of its period (other dated matches of the season, other matches' pending proposals, streamer windows; a streamer without a public profile is not named, here or on the match rows). A season can limit the matches per day (`/admin/saisons`, default none): managers then can't propose or accept a date on a full day; admins still can in the Spielplan, and a proposal that becomes binding by default (§2.5) is not checked.
- **Judge:** `/judge/matches` has the views Zu vergeben, Terminiert, Offen and Veröffentlicht over the whole season, with judge, streamer and stream link, and a way into every draft room before claiming; `/judge/verwarnungen` lists all warnings with who issued them (the newest 500, and says so when cut); `/judge/versand` counts the matches judged to the end (a booster each), and `/admin/judges` shows that count per judge.
- **Deck check:** the judge sees the full decklists from the lists' deadline (as before, and as in the old tool: Dennis corrected the document on this) and can correct one in the room (`POST /api/room/{id}/decks/{deck}/correct`, judge of the match or admin, a valid list only, until the seeding begins; audited as `deck.correct`). Player and hand-in time stay, so a correction never makes a deck late; the deck goes back to pending and the team sees the new list.
- **Draft room:** the match timer (40 minutes, then overtime by itself; start for a table, pause, resume, reset; judge and admins; `GET /api/public/match/{id}/timer`, `POST /api/room/{id}/timer`; polled, not part of the room's event log; finishing the match stops it, a room reset clears it; a table must be one the match has) and a Links panel for judge and admins. OBS: `/overlay/timer` and `/overlay/timer-zahl`, by `?match=<id>` (public) or a streamer's `#<secret>`. A duel needs no such timer: each table's 60 minutes start with the table, and the same address answers with the open tables' clocks.

Different on purpose:

- Notifications are mail plus Discord webhooks. Pinging a manager's personal account would need a bot with DM rights.
- Phases released one by one by the judge: the room keeps its time gates (S−60/−30/−10) with the judge's "Raum jetzt öffnen" and override.
- A judge can still release a claim until the deck check starts (the old tool allowed no release at all).
- Decklists are due 60 minutes before the start (§3.2 (1)); the old tool asked for them one hour before the colours go public, so 90 minutes before.
- Managers can report games too (the first report counts, the judge corrects); in the old tool only the judge entered results.
- On the manager start page: results are listed newest first (the old tool: ascending), an upcoming match without a date says "Termin offen" without a warning colour and its row doesn't link to its date page or chat. The league calendar covers the match's own matchday period from now on, not the next matchday or the past. The billing data is an address only. Warnings aren't counted per player.
- Judges claim matches themselves; nothing assigns them from their availability. The onboarding checklist covers the roster registration, so the start page has no notice for it.

## Ops and secrets

`/opt/doco-cd/secrets/inkwell.env` for production and `/opt/doco-cd/secrets/inkwell-staging.env` for staging (Sebastian adds them; `.doco-cd.yml` names them as `APP_ENV_FILE`). Staging gets its own values, never production's: its own `INKWELL_SECRET_KEY`, and no SMTP, Discord or Twitch credentials that reach real people or channels unless a step needs testing against them. SMTP, Discord and the Twitch app can instead be set up by an admin in `/admin/integrationen`, which wins over the env file; on staging that also turns `MAIL_LOG` off, so only do it there with a test mailbox:
- `INKWELL_SECRET_KEY` (kit addresses, Twitch tokens; 64 hex chars, e.g. `openssl rand -hex 32`)
- `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS`, `MAIL_FROM`
- `DISCORD_WEBHOOK_URL`
- `TWITCH_CLIENT_ID`, `TWITCH_CLIENT_SECRET`
- `PUBLIC_URL` (set per stack in `.doco-cd.yml`; canonical links, mail links, User-Agent)
- `ADMIN_BOOTSTRAP_EMAIL` (first admin invite printed to logs once)

Calendar import (env, no secret): `ORIGINAL_URL` (default `https://luminariteamliga.de`, or a directory, or `off`); it needs outbound HTTPS to the original from the container.

Card sync settings (env, no secrets): `LORCAST_URL` (default `https://api.lorcast.com/v0`, or a directory) and `CARD_SYNC=off` to disable the daily sync. Outbound HTTPS to `api.lorcast.com` and `cards.lorcast.io` is needed from the container.

Backups (nightly, `BACKUP_DIR`, default `DATA_DIR/backups`) in `/opt/apps/inkwell/data/backups` (staging's in `/opt/apps/inkwell/staging/backups`); with `RESTIC_REPOSITORY`, `RESTIC_PASSWORD` and the storage's keys in the env file, a copy also goes off the VM ([deployment.md](deployment.md#backups-and-restore)). Memory should stay well under 512 MB; revisit if SSE fan-out or PDF generation grows.

## Testing and verification

- **Go:** unit tests per package (standings, rules, ELO with hand-computed fixtures, deck parser and validation, Swiss pairings and tiebreakers, the room state machine and its views, importer), and `httptest` API tests against `testdata/demo/` (`newTestAPI`, `loggedIn` helpers in `internal/api`).
- **Importer:** recorded **synthetic** JSON fixtures in `testdata/import/` (no real player data; generator `testdata/import/gen_fixture.py`). The live run's verification report must show standings and ELO identical to the original's.
- **Frontend:** Vitest + Testing Library per page with a stubbed API (`web/src/test/`), e.g. `AdminMatchdays.test.tsx`.
- **e2e** (`web/e2e/`, `npm run e2e`, CI's `e2e` job): `go run -tags e2e .` with `SEED=demo` on a fresh data dir. The `e2e` build tag adds a clock (`clock_e2e.go`) that runs `E2E_CLOCK_OFFSET_MS` off the real one; `playwright.config.ts` computes the offset so the server reads 2026-11-09 11:00 UTC when the run starts, and specs that compute times use `e2e/clock.ts`'s `now()`. Production builds never contain the clock. It covers login, the admin team/logo/roster flow, a result that reaches the table, focus return by keyboard, axe on every admin page at 375/1280 in light and dark, and the screenshot set in `web/test-results/screenshots/`. The draft room runs in four browser contexts at once over SSE (`draft-room.spec.ts`). A second server with `SEED=season-4` runs beside it for the `season-4-*.spec.ts` files: both managers, an admin and a spectator play a whole Season 4 duel (`season-4-duel.spec.ts`).
- **Locally:** run the web checks under Node 26 (`npm run lint && npm test && npm run build`), and e2e with `npx playwright install chromium` for the pinned Playwright version, then `npx playwright test` (it starts the Go server itself).
- **Visual check per UI PR:** look at the changed pages in the e2e screenshots.
- **After each merge into `staging`:** check the webhook delivery in the Gitea mirror, `https://inkwell-staging.siebert.ai/healthz`, and the changed pages on staging. For a step with a migration, also check that the existing data still renders.

## Decisions

Where the rulebook leaves something open, Inkwell takes a default that is easy to change. The numbers stay as they were, since code refers to them.

2. **Draft room rules** (decided 2026-11-08). §3.2 (5)–(7) covers the seeding (start deck, then counter and remaining deck, each picked hidden and revealed together; table 1 = start A v counter B, 2 = counter A v start B, 3 = remaining v remaining) and §3.2 (1)–(2) the deck check. Sebastian decided:
   - "Spiel" in §3.2 (5) means table: the d20 winner is on the play in game 1 at tables 1 and 3, the loser at table 2; game 2 swaps.
   - The roll happens on the site: each manager clicks to roll their own d20, the server rolls and logs both results in `room_events`; a tie rolls again.
   - Deck check: the judge approves or rejects each deck with a reason; a rejected slot can be resubmitted until the start (flagged late, 4.3.1), and seeding waits until all six are approved or the judge overrides.
   - Blind mode has no purpose: both teams see all ink pairs from the start of preparation (30 minutes before). `matches.blind_mode` stays for import compatibility but changes nothing.
3. **League details** (defaults kept, 2026-11-09):
   - "Matchdifferenz" is read as game difference (§3.2 (11)).
   - Head to head isn't re-applied to a subgroup still level after a mini table of 3+ teams; games won decide.
   - Relegation matches get deciders like other knockouts.
4. Admins (the league) write the rulebook, imprint and privacy texts later in `/admin/seiten`; until then those pages are hidden. Inkwell stays its own brand by default; the name lives in `de.site` (`web/src/i18n/de/shell.ts`), the templated meta in `spa.go` and the mail texts, so a rename is a text change.
5. An admin sets up the SMTP provider in `/admin/integrationen`; Discord webhooks (per purpose) and the Twitch app are set up there too; streamers connect their own Twitch accounts. League channels are optional.
6. **Tournaments, community and notifications** (defaults kept, 2026-11-09; Set Champs points are already editable in `/admin/set-champs`, the rest are constants in `internal/swiss`, `internal/community` and `internal/notify`):
   - Qualifier: team v team with 3 tables best of 2, win 3 / draw 1, a bye as 6:0 outside the percentages, tiebreaks MP → OMW → GW → OGW → seed; unchecked teams dropped at round 1; registration contact data purged at the finish.
   - Contests are raffles, not the original's art contests with voting.
   - Recruit links are admin-made application links for judges and streamers.
   - The community rating formula (start 1000, K 32 × category factor) and Set Champs points 10/7/5/5/3/3/3/3, global rather than per set.
   - Notification timing: fees 14 and 3 days before the first matchday, survey reminder 48 h before closing, streams of the day at 9:00, Discord results only for matches played within 7 days.
