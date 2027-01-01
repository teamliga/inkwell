# Inkwell

*Ink well, play well.*

A reimplementation of the [Luminari Teamliga](https://luminariteamliga.de) site for a German Disney Lorcana team league: match days, standings, teams, players and decklists, and the tools for team managers, judges and streamers, with a live room for each match.

An unofficial fan project, not affiliated with Disney or Ravensburger.

Feature branches go to `staging`, the default branch, which the maintainer deploys to a test site, and `staging` is promoted to `main`. Only an [urgent fix](docs/deployment.md#urgent-fixes) may reach `main` ahead of the rest. Production has no automatic deployment yet. How that works, and how to run your own copy, is in [docs/deployment.md](docs/deployment.md). Open work is in the [issues](https://github.com/teamliga/inkwell/issues).

## League format

A team match is three BO2 pairings (each player plays one game on the play and one on the draw). The team with more of the six games wins (3 points); 3:3 is a draw (1 point). The table breaks ties by game difference, then head to head (§3.5), then games won. A pairing can end after one game when time runs out (that game is flagged `games.overtime`; one still unfinished after the five overtime turns is a `draw`, which nobody wins), and forfeits can also leave fewer than six games, so a match counts once its result is marked as entered (`matches.has_result`), not when six games exist. When the official score isn't the games played (e.g. a match awarded after a forfeit), `matches.score_a/score_b` override it; single awarded games are flagged `games.awarded` so play/draw statistics can skip them. A match's division is its teams' division in `season_teams`; the table counts only `stage = 'regular'` matches (the others are playoffs and relegation) of the season marked `is_current`, and leaves out teams entered only for the qualifier relegation (`season_teams.is_qualifier`). `matches.published` gates everything public about a result: until it is set, the calendar, match page and ICS feed show no score, games or lineup, even if the result is entered (a live match is published while it runs). A playoff match level after three tables gets decider pairings (table 4, 5, …; `pairings.is_decider` is derived from the table number) until one is won. The rules are the league's [Regelwerk](https://luminariteamliga.de/downloads/LTD-Regelwerk-Saison-3.pdf).

## Stack

- **API**: Go: wiring and the SPA handler at the root (`*.go`), domain code in `internal/` (`store`, `league`, `api`, `cards`, `decks`, `elo`, `importer`, `auth`, `mail`). SQLite via the pure-Go `modernc.org/sqlite` (no cgo), stored in `$DATA_DIR/inkwell.db`. Migrations are `internal/store/migrations/NNN_*.sql`, applied in order at startup with foreign keys off (so table rebuilds don't cascade-delete) and checked with `foreign_key_check`; `PRAGMA user_version` counts how many have run, and the server refuses a database newer than the build. Never edit a migration that has been deployed. Add a new one.
- **Frontend**: React + Vite + TypeScript in `web/`, with React Router for client-side routes, Tailwind v4 (tokens in `web/src/styles/tokens.css`), Radix primitives wrapped in `web/src/ui/` and TanStack Query (`web/src/api/`). Pages live in `web/src/routes/`, every UI string in `web/src/i18n/de.ts`. `npm run dev` also serves the kit at `/_kit`. The Go server serves `web/dist` (`$WEB_DIR`) and answers unknown non-API paths with `index.html`, whose `<title>`, description, canonical and OpenGraph tags it fills per route (base URL `$PUBLIC_URL`). API errors are JSON (`{"error":{"code","message"}}`); public GETs carry an `ETag` from `meta.data_version`, so all writes to public data go through `Store.Write` (accounts, sessions and links don't bump it).
- **Image**: Node builds the SPA, Go builds a static binary, and both end up in distroless `nonroot`.

Public JSON lives under `/api/public/`. Where the original site has an equivalent endpoint, keep its shape, so tools written against it (e.g. `teamliga-draft`) can switch over: `/api/public/matches` lists every season like the original (`?season=` an id or `current` narrows it), with `matchDate` in German local time without a zone as there, and our `scheduledAt` in RFC 3339 next to it; `/api/public/match/{id}` has the original's `mode`, `tables` and `decks`; `/api/public/decks` and `/api/public/deck/{id}` its deck list and deck view. Card data comes from [Lorcast](https://lorcast.com), synced daily; card images are proxied and cached at `/media/cards/{id}`. `/calendar.ics` (optionally `?team=slug`) is an iCalendar feed of all dated matches. `/api/public/elo?season=` is the original's ELO ranking (replayed from the games on each request, with the season's `start_elo`, `k_factor`, `elo_includes_playoffs` and `elo_prizes`), and `/api/public/stats?season=&division=&spieltag=&set=` its ink combo and overtime statistics. `/api/public/news?season=` has the original's matchday recaps (built from the results on read) plus our posts written by hand (table `news`). Ours: `/api/public/recap?season=` (season recap) and `/api/public/page/{slug}` (static page Markdown, table `pages`). Ink combo ids are the inks sorted alphabetically (`amethyst_ruby`), where the original has its own order (`ruby_amethyst`).

## Development

You need Go 1.26 or newer and Node 26 (CI uses Go 1.27 and Node 26). There is nothing else to install or sign up for. In two terminals:

```bash
SEED=demo go run .                     # API on :8080, data in ./data; an empty ./data gets the fixture league
                                       # SET_CHAMPS=on in front adds the Set Champs area, which is off otherwise
cd web && npm ci && npm run dev        # the site on http://localhost:5173, proxies the API to :8080
```

The login page and a bar at the top of every page then offer the demo accounts (admin, managers, judge, streamer) with one click. To start over, stop the server and delete `./data`. Without `SEED` the server keeps whatever is in `./data`; after `npm run build` it also serves the site itself on :8080.

```bash
go run . seed                     # load the fixture league (testdata/demo/) into an empty ./data, or add new demo files
go run . cards-sync               # sync cards from Lorcast (or: go run . cards-sync testdata/lorcast, offline)
```

With Docker: `cp .env.example .env`, then `docker compose -f compose.yaml -f deploy/port.yaml up --build` serves http://localhost:8080. Set `SEED=demo` in `.env` for the fixture league, or `SEED=season-4` for the testers' Season 4 league (`/demo`, see [docs/deployment.md](docs/deployment.md#staging)).

Checks: `go vet ./... && go test ./...` and, in `web/`, `npm run lint && npm test && npm run build`.

## Import

`inkwell import` reads the original site's public JSON (at most two requests a second) and imports it into a temporary copy of the database first, then compares our `/api/table` and `/api/public/elo` there with the original's for every season. Only if that report passes does it write to the real database (in one transaction) and save the files; otherwise it writes nothing and exits non-zero. `--force` writes despite a failed report.

```bash
go run . import --dry-run                 # print the diff and the report, write nothing
go run . import                           # the real run, gated by the report; running it again only applies what changed
go run . import --record /tmp/site        # also save every response, then replay offline:
go run . import --from-archive /tmp/site --dry-run
go run . alias add nova owl-nova "renamed in Saison 2"   # also: alias rm <alias>, alias list
```

Rows are matched by `source_id`, so a second import updates in place; rows that disappeared from the source are listed as stale and never deleted. Seasons, matches and decks keep the original's ids. The import refuses a database holding the demo seed. Players who changed slug on the original are merged only through aliases (`player_aliases`): the import prints suggested `alias add` lines but never merges on its own. A merged duplicate with data entered here keeps that data and stays; the import names it. `--no-files` skips logos and photos; `--old-rules-through N` (default 2) is the last season with one playoff division and one direct move. Logos go to `$DATA_DIR/uploads/teams/`, player photos to `$DATA_DIR/private/players/` (served at `/media/players/{slug}`). Teams' links come from their pages when they are https URLs (others are left out with a warning) and arrive without publish consent. The original's qualifier (`/api/public/tournament-current`) is imported once it is complete, under the season whose relegation it decides; its participants, rounds and pairings are replaced on every run, and the report checks Inkwell's standings for it against the original's.
Images are re-encoded (at most 1024 px) and named by the hash of that output, so after a Go or `golang.org/x/image` upgrade the next import may save them under new names and leave the old files orphaned.

## Accounts

Accounts exist only by invite; there is no open registration. An account has roles (`admin`, `manager`, `judge`, `streamer`; an admin passes every role check), logs in at `/login` and manages itself at `/konto`. Passwords are Argon2id (19 MiB, 2 passes, at most two hashes at a time, to stay inside the memory limit), at least 10 characters. The session is an `HttpOnly`, `SameSite=Lax` cookie (`__Host-inkwell_session` over https) holding a random token, of which the database keeps only the SHA-256; it ends after 14 days unused and 90 days after login at the latest. A password change or reset ends every other session. POSTs must come from our own pages (`Sec-Fetch-Site`, else `Origin`) and carry JSON, which is the CSRF protection. Failed logins are limited per email (5 in 15 minutes) and per address (20, taken from the last `X-Forwarded-For` entry Pangolin adds), in memory.

Links (`/account-signup#<token>`, valid 7 days; `/passwort-reset#<token>`, 1 hour) carry the token in the fragment, so it never reaches a server or proxy log. They are single-use, stored as hashes, and a new one replaces the previous one. Reset mails go out by SMTP (`SMTP_HOST`, `SMTP_PORT` default 587 with STARTTLS required, 465 for TLS, `SMTP_USER`, `SMTP_PASS`, `MAIL_FROM`); without `SMTP_HOST` they are off, or written to the log with `MAIL_LOG=1` (staging). These are environment variables ([.env.example](.env.example)). An admin can instead set up the mail server in `/admin/integrationen` (System), which wins over the env file; the password is sealed with `INKWELL_SECRET_KEY` and never shown again, and a button sends a test mail to the admin.

The first admin: put `ADMIN_BOOTSTRAP_EMAIL=you@example.org` in the env file. On a start with no accounts in the database, the server invites that address as admin and prints the link to its log, once. From then on admins manage accounts at `/admin/konten`: invite (with roles), change roles, make a new invite or reset link, lock and unlock. A new link is mailed when SMTP is set up and always shown to the admin once, to pass on by hand if the mail doesn't arrive. An admin can't remove their own admin role or lock themselves, so one admin always remains. `/admin/saisons` holds the seasons: rules, ELO settings, which season is current, and new seasons. `/admin/spieltage` holds each season's calendar: matchdays with dates and set, edited one by one or taken over from the original site's calendar (`/api/public/calendar-events`, sets from its stats), with a preview before anything changes. The import reads `ORIGINAL_URL` (default `https://luminariteamliga.de`; a directory recorded with `import --record` works too, `off` turns it off). `/admin/teams` holds the teams: details, logo (re-encoded and served at `/media/teams/{slug}`) and each season's division. `/admin/spieler` holds the players and each season's rosters: details and photo. Photos are stored in `private/players/` under the data directory and served at `/media/players/{slug}`, whether imported from the original site or uploaded by an admin or the team's manager; a photo removed there doesn't come back with another import run. A photo is public only with the player's own consent, recorded by an admin or a manager of their team, and never for players under 16. The team's links and its Discord link are public only once one of the team's managers agreed to publish them on `/manager/profil`. Until then only admins and the team's managers see them. Streamers agree for their own photo, bio and links on `/streamer/profil`. Names, results, decklists and logos are always public. A player who asks to be deleted but has results is anonymised there (*Anonymisieren*): the results stay, under „Gelöschte Person“. Team managers keep a shipping and a billing address on `/manager/versand` (sealed with `INKWELL_SECRET_KEY` like the kit addresses; admins read them in the team's row menu on `/admin/teams`, each look audited) and download everything stored about their account and team there (DSGVO Art. 15). A season can limit how many matches managers put on one day (`/admin/saisons`, *Spiele pro Tag*; 0, the default, is no limit). These addresses are kept until a manager deletes them or the team is deleted. During the deck check the match's judge can correct a decklist in the draft room (a valid list only, until the seeding begins); the deck then waits for approval again. The judge's match timer runs in the draft room and is public at `/api/public/match/{id}/timer`; OBS shows it with `/overlay/timer?match=<id>` or `/overlay/timer-zahl?match=<id>`. `/admin/aktivitaet` shows the audit log. The same tasks also work with the image's binary, for when no admin can log in (the container is `<compose project>-app-1`):

```bash
docker exec inkwell-app-1 /server account list
docker exec inkwell-app-1 /server account invite kim@example.org judge   # prints the invite link
docker exec inkwell-app-1 /server account reset kim@example.org          # prints a reset link
docker exec inkwell-app-1 /server account roles kim@example.org manager judge
docker exec inkwell-app-1 /server account disable kim@example.org        # also: enable
docker exec inkwell-app-1 /server account erase kim@example.org          # anonymise for good
```

Logins, failed logins (unknown emails too), invites, resets, password changes, role changes, disabling, season and matchday changes are recorded in `audit_log`, with the acting account (none for the command line).

## Privacy

- **No cookie banner, on purpose.** A visitor gets no cookie, no stored data and no request to a third party. The only cookie is the session of someone who logs in; the only local storage is a theme or a team the visitor picked. `web/e2e/privacy.spec.ts` keeps it that way.
- **Imprint and privacy policy** are pages in `/admin/seiten`. For both, the editor offers a draft (`internal/legal/*.md`) with the retention periods taken from the code and only the integrations that are set up. What only the operator knows is a `[[placeholder]]`, and a page with an open one can't be saved. Change what is stored or for how long, and change the draft with it; the published text has to be updated by hand.
- **Access (Art. 15):** everyone with an account downloads their data on `/konto` (`GET /api/auth/export`); managers also get their team's on `/manager/versand`.
- **Erasure (Art. 17):** players are anonymised in `/admin/spieler`, accounts in `/admin/konten` (*Löschen*). An erased account stays as an empty row, so its id is never given to someone else; its streamer profile is emptied, and matches still to come need a new judge or streamer. Hashes of a streamer's former names and links stay behind, so an import doesn't bring them back. Backups still hold it until they rotate out (14 nights).
- **Retention:** the nightly job deletes page counts, contact messages, chats, applications, contest entries, judge tests, registrations' contact data and the activity log (logins, with the IP address of failed ones, after 90 days; the rest after three years). The periods are constants in `internal/store`.

## Background jobs and notifications

The server runs its background work in-process (`internal/jobs`). Every run is a row in `job_runs` (kept 90 days, at most 500 per job), so a nightly job that already ran since 03:00 server time doesn't run again after a restart. `/admin/jobs` shows each job's latest runs and starts one by hand (audited as `job.run`).

- Nightly: the backup, its copy off the host (if set up), the file sweep, the retention prune and the cleanup of expired sessions, used or expired links, Twitch OAuth states, caster links past their end and judge tests (never answered: 30 days after the link expired; answered: after 365 days).
- Backups: `VACUUM INTO` a file `inkwell-<UTC time>.db` in `$BACKUP_DIR` (default `$DATA_DIR/backups`). The newest 14 are kept. Before migrations change an existing database, the server copies it there as `before-migration-NNN.db`; the backup job deletes these copies after 14 days, and nothing else in the folder. With `RESTIC_REPOSITORY` set, a second job (`offsite`) stores the database, logos and photos encrypted somewhere else with [restic](https://restic.net), also for 14 nights. Setting that up and restoring are in [docs/deployment.md](docs/deployment.md#backups-and-restore).
- Every 5 minutes: unanswered date proposals become binding at their deadline, and their draft rooms are updated. Hourly: the card sync (unless `CARD_SYNC=off`). Every 5 minutes with Twitch on: the default title on a connected league channel 15 minutes before a stream, unless someone set one by hand.
- Every 2 minutes, and right after the writes that cause them: notifications (`internal/notify`). Mails go to the active manager accounts of the teams concerned: a new date proposal, an accepted or declined one, a date that became binding, a new survey (and a reminder 2 days before it closes), an unpaid fee two weeks and three days before the first matchday. Without SMTP they are skipped. With a Discord webhook (set up in `/admin/integrationen`, one per purpose or a default, else `DISCORD_WEBHOOK_URL` from the env file), results, a matchday once all its results are in, news posts and, from 9:00, the day's streams are posted there; calls for a judge from a Season 4 duel are posted only to their own webhook. Mentions are switched off. A posted result whose score changes later is posted again as a correction. Each message is recorded in `notifications_sent` and goes out once; a failed one is tried 3 times. The first run only marks what already exists, so turning notifications on doesn't announce old events, and nothing older than 48 hours is announced late. The nightly prune deletes the records of messages that are over.

Twitch: an admin enters the Twitch app (client ID and secret, redirect URL `PUBLIC_URL/api/twitch/callback`) in `/admin/integrationen`, or the env file sets `TWITCH_CLIENT_ID`/`TWITCH_CLIENT_SECRET`; both need `INKWELL_SECRET_KEY`. Streamers then connect their own channel on `/streamer/profil`; the league's channels ltd1/ltd2 are optional (`/admin/streamer`).

Optional areas (sponsors, raffles, Set Champs, the streamer team, the qualifier) and the info pages (rules, imprint, privacy, …) are linked in the menus, footer and sitemap only once they have content (`/api/public/site`); their URLs work either way. Set Champs is the exception: it is off unless the server runs with `SET_CHAMPS=on`, and its URLs are then the 404 page.

`/robots.txt` keeps crawlers out of the dashboards, token pages and the API, and points to `/sitemap.xml`, which lists the public pages on `$PUBLIC_URL`.

## Documentation

- [docs/architecture.md](docs/architecture.md): the domain, the code, how each area behaves and why.
- [docs/season-4.md](docs/season-4.md): the rules for Season 4 as built, on top of the [league's concept](docs/ligakonzept-2027.md).
- [docs/DESIGN.md](docs/DESIGN.md): the design language.
- [docs/deployment.md](docs/deployment.md): running it, our stacks and the repository's rules.

What is planned or broken is in the [issues](https://github.com/teamliga/inkwell/issues), not in these files.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md); report security problems as described in [SECURITY.md](SECURITY.md).

## License

Copyright © 2026 Sebastian Siebert and contributors. [GNU AGPL, version 3](LICENSE): use, change and host it freely, but offer the source of your version to its users.

Not covered: the card data in `testdata/lorcast` (from Lorcast; Disney Lorcana belongs to Disney and Ravensburger) and the league's own document `docs/ligakonzept-2027.md` with its image.
