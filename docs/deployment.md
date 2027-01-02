# Deployment

One image, one SQLite file, no other services. `compose.yaml` runs the app and is configured by variables only; what a host needs on top is an overlay in `deploy/`.

| File | What it is |
|---|---|
| `compose.yaml` | The app, hardened, with its data directory. Needs `PUBLIC_URL`. |
| `deploy/port.yaml` | Publishes a port on the host's loopback, for a reverse proxy there or for trying it out. |
| `deploy/pangolin.yaml` | Joins the network of a [Pangolin](https://github.com/fosrl/pangolin) proxy and sets its labels. Needs `INSTANCE`, `PUBLIC_HOST` and `DATA_PATH`. |
| `deploy/pangolin-password.yaml` | On top of it: a shared password (`SITE_PASSWORD`) next to Pangolin's login. |
| `deploy/image.yaml` | Runs the image published for `main` instead of building from the checkout. |
| `deploy/systemd/` | A timer that fetches that image every night and restarts the app when it changed. |
| `.doco-cd.yml` | The league's own staging stack. The only file with our hostnames and paths. |
| `.env.example` | Every variable, for a plain Docker host. |

## Your own copy

```bash
cp .env.example .env    # set PUBLIC_URL, INKWELL_SECRET_KEY, ADMIN_BOOTSTRAP_EMAIL
docker compose -f compose.yaml -f deploy/port.yaml up -d --build
docker compose logs app  # the first admin's invite link
```

Put a reverse proxy with TLS in front, which has to append the client's address to `X-Forwarded-For` (the login limits use the last entry). With another proxy than Pangolin, add an overlay next to `deploy/pangolin.yaml`. A fork deployed with doco-cd edits `.doco-cd.yml` and nothing else.

## A server that updates itself

Every merge into `main` publishes the image as `ghcr.io/teamliga/inkwell:main` and under the commit's hash, for amd64 and arm64 (`.github/workflows/publish.yml`). A server can follow it without GitHub knowing the server:

```bash
sudo install -d -o "$USER" /opt/inkwell
git clone --branch main https://github.com/teamliga/inkwell.git /opt/inkwell && cd /opt/inkwell
cp .env.example .env    # also set COMPOSE_FILE=compose.yaml:deploy/port.yaml:deploy/image.yaml
docker compose up -d
sudo cp deploy/systemd/inkwell-update.* /etc/systemd/system/
sudo systemctl enable --now inkwell-update.timer
```

- **What arrives on its own:** the image, every night at 4:30 UTC, after the nightly backup. That is the application with its dependencies and base images, so a security fix merged into `main` is live the next morning without anyone logging in. The restart takes seconds but cuts off whoever is on the site, which is why it doesn't happen during the day. `sudo systemctl start inkwell-update` fetches the image right away.
- **What doesn't:** `compose.yaml`, `deploy/` and `.env` on the server. They decide what the container may touch on the host, so they change only when somebody runs `git pull` there. Read the changes to these files before a pull.
- **Migrations** run when the new image starts. Before they change the database, the server copies it to `backups/before-migration-NNN.db`, NNN being the first migration it is about to apply. If the copy can't be written, it doesn't migrate and doesn't start.
- **To stay on a version or go back to one,** set `IMAGE=ghcr.io/teamliga/inkwell:<commit>` in `.env` and run `docker compose up -d`. The timer then finds nothing new. Going back across a migration also needs the database from before it ([Rollback](#rollback)).
- **A stack that was stopped or removed by hand stays that way:** the timer only updates an app that is running or trying to start. So `docker compose stop` is enough before a restore, and `docker compose up -d` brings the updates back. The one exception is an update that was cut off after it had stopped the old container, by a reboot for instance: the next run finishes it.
- **If an update fails:** a fetch that failed shows in `systemctl status inkwell-update`, a version that doesn't start in `docker compose ps` and `docker compose logs app`. Nothing goes back by itself, but the next published image is still fetched.
- Images that were replaced are deleted after each update.
- The server's own packages are not part of this: turn on the distribution's unattended upgrades.

## Our stacks

The maintainer's Gitea holds a read-only mirror of the GitHub repository that never syncs by itself (interval 0). Nothing on GitHub reaches the apps VM until the maintainer presses "Synchronize Now" in the mirror's settings: Gitea then fetches the new commits and sends its webhook to [doco-cd](https://doco.cd), which builds the image on the VM. GitHub knows neither the VM nor the webhook's secret.

| | Production | Staging |
|---|---|---|
| Deployed by | nothing for now | the maintainer syncing the Gitea mirror |
| Address | https://inkwell.siebert.ai | https://inkwell-staging.siebert.ai |
| Compose project | `inkwell` | `inkwell-staging` |
| Data | `/opt/apps/inkwell/data` | `/opt/apps/inkwell/staging` |
| Secrets | `/opt/doco-cd/secrets/inkwell.env` | `/opt/doco-cd/secrets/inkwell-staging.env` |

**Production** will move to its own server and [update itself](#a-server-that-updates-itself) from the image published for `main`, without doco-cd and with nothing about that server in this repository. Until then `.doco-cd.yml` has no block for it, and the stack on the apps VM keeps running the version it got last. A login stays in front of the new server until go-live.

**To staging:** merge the feature PR into `staging`, look at what came in since the last sync, sync the mirror and check the site. The sync takes the tip of `staging`, so only organization owners can merge there, and Renovate, whose security fixes merge themselves ([Dependency updates](#dependency-updates)). Everyone else is refused, with auto-merge too. A sync without new commits sends no webhook. **To `main`:** open a PR `staging` → `main` and merge it. One promotion can carry several features. A fix that can't wait for one takes the route under [Urgent fixes](#urgent-fixes).

**To change a setting** (hostname, login in front, data path), edit the stack's block in `.doco-cd.yml` on the branch it deploys from. A new domain is `PUBLIC_HOST` and `PUBLIC_URL`. Secrets go into the VM's env file (mode 600), never into git. Staging never shares production's.

To see what a stack will look like without deploying it, pass the block's `environment` to `docker compose -f compose.yaml -f deploy/pangolin.yaml config`.

### Rules on the VM

- `name` in `.doco-cd.yml` is the compose project. Changing it after the first deploy starts a second stack.
- No host ports: Pangolin reaches the container over the network `pangolin-apps` under the alias `INSTANCE`.
- The VM is arm64 and shared. Base images need arm64 builds; keep the memory and CPU limits and the dropped capabilities. If something needs a capability, add just that one. Never use `privileged`, the Docker socket or bind mounts outside `/opt/apps/inkwell/`.
- Bind mounts only, with absolute paths: a relative one resolves inside doco-cd's container.

### Staging

Staging runs with `SEED=season-4`: a league in the Season 4 format for people to test with. `/demo` lists a prepared match for every step, for three test groups with their own managers, judge and streamer, so that several people can test side by side. The admin and the tables are shared.

- **Starting points:** the demo admin rebuilds the league on `/demo` as "Vor der Saison", "Mitten in der Saison" or "Saisonende". This replaces everything, for all groups.
- **Every night at 3:00 UTC** (the job `demo-reset`) it is rebuilt with the starting point chosen last. All dates are laid out around the day of the reset.
- **What survives a reset:** the settings in `/admin/integrationen`, the synced cards, the job history and the logins of the demo accounts. Everything else is replaced, uploads included.
- **What it touches:** only an empty database or one the demo seed filled (`meta.demo_seed`). It leaves real data alone, whatever `SEED` says.

The league is made by `internal/demo`, through the store's own rules, on top of the fixture league below. A change to the scenarios shows after the next reset.

With `SEED=demo`, which the tests and local setups use, an empty database is filled with the fixture league and stays as it is. The demo data is numbered files like migrations (`testdata/demo/NNN_*.sql`): each start loads only files newer than the last one loaded (`meta.demo_seed`), so don't edit a merged one, add another. A database that had data before the first seed is never touched.

The demo league's accounts, admin included, have passwords that are in this repository. So staging always has Pangolin in front (`SSO: "true"`). Testers get in with a shared password, or with a Pangolin account.

The password is `SITE_PASSWORD` in the VM's `/opt/doco-cd/secrets/inkwell-staging.env`; a deploy without it fails. To change it, edit the file and deploy again. Don't set one in Pangolin's dashboard: applying the container's labels removes it.

A demo site offers these accounts for switching with one click, on the login page and in the bar at the top of every page. The bar names the account that is logged in with its team, and offers the other accounts of the test step on the open page and the account used before. The buttons send the email and password to the normal login; nothing logs in without a password. The logins are data, not code (`meta.demo_logins`), and the site offers them only if both are true: the server runs with `SEED=demo` or `SEED=season-4`, and the seed filled this very database. The seed leaves a database with seasons, teams or accounts alone, so neither the wrong setting nor a restored backup of staging is enough on its own. It isn't behind a build flag on purpose: staging would then test a different build than production runs.

- **Start over:** as the demo admin on `/demo`. If the site doesn't come up: `docker compose -p inkwell-staging stop`, `sudo rm /opt/apps/inkwell/staging/inkwell.db*`, `docker compose -p inkwell-staging start`.
- **A database from before a squash of the migrations** is refused at start (`ErrPreSquash` in the log). It held no real data, so delete it the same way; the demo league is built again at the next start.
- **`/healthz` answers 503:** the server can't read its database; the log says why. `no such table` or `unable to open database file` means that the file was deleted while the server ran. `docker compose -p inkwell-staging restart app` creates it again.
- **Test a migration on real data:** stop the staging stack, `sudo rsync -a --delete /opt/apps/inkwell/data/ /opt/apps/inkwell/staging/`, and start it.
- **Remove it:** `docker compose -p inkwell-staging down`.

### Urgent fixes

A serious bug, or a security problem that Renovate has no fix for, may not be able to wait until everything else on `staging` is ready. Such a fix, and nothing else, goes to `main` on its own. (Known vulnerabilities in dependencies take this way without anyone: [Dependency updates](#dependency-updates).)

1. **Into `staging` first**, through a pull request as usual. If it contains a migration, read the rule below before merging it.
2. **Then into `main`:** put the same commits on a branch from `main` and open a pull request against `main`. CI has to be green there too.
   ```bash
   git fetch origin
   git switch -c hotfix/short-name origin/main
   git cherry-pick -x <commit>...
   git push -u origin hotfix/short-name
   gh pr create --base main
   ```
3. **Once it has shipped, merge `main` back into `staging`**, so that the next promotion doesn't trip over the same change: `gh pr create --base staging --head main`. Use a merge commit, not a squash, or Git won't know that the two match. If it conflicts, merge `origin/main` into a branch from `staging`, resolve it there and open the pull request from that branch.

**With a migration**, this only works while `staging` has no other migration that `main` lacks. The database records how many migrations ran, not which ones. If `main` got 004 while 002 and 003 were still waiting on `staging`, the next promotion would skip 002 and run 004 a second time. Before step 1, this must print nothing:

```bash
git fetch origin && git diff --name-only origin/main origin/staging -- internal/store/migrations
```

If it lists files, fix the problem without a migration or promote `staging` as a whole. If it lists none, the fix takes the next number, with the same file on both branches, and no other migration is merged into `staging` until the fix is.

### Rollback

Migrations only go forward, and the server refuses a database newer than itself. Reverting a commit without a migration is enough on its own. Otherwise stop the stack, replace `inkwell.db` with `backups/before-migration-NNN.db`, the copy the server made before it applied migration NNN, delete `inkwell.db-wal` and `-shm`, and deploy the older commit; on a server that updates itself, pin `IMAGE` to it before starting, or the newer image migrates the database again. What was entered after that copy is lost. The copies are deleted after 14 days, like the nightly backups.

### Backups and restore

Every night at 3:00 the server writes a copy of the database to `backups/` in the data directory and keeps the newest 14. They help against a bad migration, a failed import or a mistake, but they are on the same machine and hold no logos or photos.

**The copy off the machine** is a second nightly job, "Externe Sicherung" in `/admin/jobs`. It stores the database, `uploads/` and `private/` in an encrypted [restic](https://restic.net) repository and keeps the last 14 nights. The card images aren't in it, since the server fetches them again. The maintainer sets it up in the stack's env file:

```bash
RESTIC_REPOSITORY=s3:https://s3.example.org/bucket
RESTIC_PASSWORD=...
AWS_ACCESS_KEY_ID=...
AWS_SECRET_ACCESS_KEY=...
```

- **The password** is any long random string (`openssl rand -hex 32`). Write these lines without quotes or trailing comments: `docker run --env-file`, which the restore uses, takes them literally.
- **Storage:** anything restic reaches over HTTPS, such as S3-compatible storage, Backblaze B2 or its own REST server ([all variables](https://restic.readthedocs.io/en/stable/040_backup.html#environment-variables)). SFTP doesn't work: the image has no SSH client. A REST server's login goes into `RESTIC_REST_USERNAME` and `RESTIC_REST_PASSWORD`; the job refuses one in the address, because error messages would show it.
- **At another provider or at least another site** than the server, with a repository and a key of its own for each stack. The key has to be allowed to delete, and the bucket must not keep old versions, or erased data stays there.
- **Keep `RESTIC_PASSWORD`, the storage's keys and `INKWELL_SECRET_KEY` somewhere other than the server.** Without the first nobody can read the copies, and without the last the restored SMTP password, webhooks and Twitch tokens stay unreadable. None of them is in the backup.
- **Privacy policy:** the draft in `/admin/seiten` names the copy once the job is on. The published page has to name the provider, and the provider needs a data processing agreement.

The job creates the repository on its first run, right after the start. If it fails or hasn't succeeded for 26 hours, the admin overview says so under "Betrieb". When a deploy cuts a run short, its lock can block the repository for 30 minutes ("already locked"); the next run after that removes it.

**After a failed import or a mistake**, the maintainer goes back to a copy on the machine. Before an import, run "Datensicherung" in `/admin/jobs` by hand, so that nothing entered since the night is lost.

1. Stop the stack: `docker compose -p <project> stop`.
2. In the data directory, move `inkwell.db`, `inkwell.db-wal` and `inkwell.db-shm` aside, and copy `uploads/` and `private/` aside too (`cp -a`). Once the server runs on the older database, it deletes pictures that database doesn't know, often within seconds. Without the copy, there is no way back to the newer state.
3. Copy the backup to `inkwell.db`.
4. Pictures replaced or deleted since the backup are missing on the disk. If they matter, put them back from that night's copy off the machine.
5. Everything put back has to belong to the user 65532 (`chown`), or the server can't read it. Then start the stack, and delete what was put aside once the site looks right.

**If the machine is lost**, the maintainer restores onto a new one. The env file comes from wherever its copy is kept, and `DATA` is the new, empty data directory:

```bash
docker build -t inkwell .
sudo install -d -o 65532 -g 65532 "$DATA"
restic() { docker run --rm --env-file "$ENV_FILE" -v "$DATA:/data" --entrypoint restic inkwell "$@"; }
restic snapshots
restic restore latest --target /data        # or a snapshot's ID instead of latest
sudo mv "$DATA/offsite/inkwell.db" "$DATA/inkwell.db"
sudo rmdir "$DATA/offsite"
```

Then start the stack as usual. The same commands with a scratch directory as `DATA` try a restore without touching the site; `restic check --read-data` also reads every stored byte. Start such a trial without the mail, Discord and `RESTIC_` settings, or it sends notifications and writes into the real repository. Settings from `/admin/integrationen` are in the database and need `INKWELL_SECRET_KEY`, so leave that out too.

After any restore, erase again whoever was erased since the backup was made.

## The repository

It lives at [teamliga/inkwell](https://github.com/teamliga/inkwell) since 22 December 2026, in an organization on GitHub's free plan, which can pass to an association without moving the repository. The history was rewritten for the move, so clones of the old Gitea repository don't fit it.

- The default branch is `staging`, so clones, forks, pull requests and Renovate start there.
- **`main` and `staging`** take pull requests with green CI only, from everyone, owners included: no direct pushes, no force pushes, no deletion (ruleset "Protected branches").
- **`staging`** can only be merged into by an organization owner, because it deploys to the maintainer's machine (ruleset "Staging: owners only"). Contributors open pull requests against it. The Renovate app is exempt from this one rule, for the pull requests that merge themselves. The other rules hold for it too: a pull request, and green CI.
- **A merge into `main` publishes the image** that a server following it [fetches on its own](#a-server-that-updates-itself). Production will be such a server, so from then on a merge into `main` is a release. The image is a public package of the organization, so a server needs no login for it. GitHub creates a package as private: an owner makes it public once, after the first publish.
- **Dependency updates** are Renovate's job (`renovate.json`, [below](#dependency-updates)). Dependabot's alerts stay on, since Renovate reads them, but its own update pull requests stay off.
- **Staging deploys through a Gitea mirror** that syncs only by hand. It replaced the old repository under the same name (now `apps/inkwell-archive`, read-only) and uses the webhook of the `apps` organization. Actions are off there, or Gitea would run `.github/workflows` on its own runner.
- No approvals are required while there is one maintainer, since nobody can approve their own pull request.
- The organization requires two-factor login.
- Secret scanning with push protection and private vulnerability reporting are on. Workflow runs of outside contributors need an approval.

### Dependency updates

Security fixes reach production without anyone merging or deploying them. What that covers and what it doesn't is below.

| What | Against | Merges |
|---|---|---|
| A fix for a known vulnerability in a Go module, an npm package or an action | `staging` and `main`, as soon as it exists | by itself once CI is green |
| A rebuilt `golang` or runtime image (`Dockerfile`, and the same Go image in CI) | `staging` and `main`, as soon as it exists | by itself once CI is green |
| Every other update | `staging`, on Monday mornings, in at most four pull requests | when an owner merges it |

- **The vulnerabilities** come from GitHub's Dependabot alerts and from [OSV](https://osv.dev). A fix is the lowest version without the vulnerability, not the newest one.
- **The two images** are how fixes in Go's standard library and in the base system arrive: the server is compiled with the first and runs on the second, and no alert announces a new build of either.
- **The Monday updates don't pile up**, however long they wait. They come as one pull request for everything, a second one for major versions, one for Playwright, whose packages and browser image have to move together, and one that refreshes the lock files. While one of them is open, Renovate adds what is new to it instead of opening another.
- **The way to production:** the pull request against `main` merges, the image is published, and a [server that updates itself](#a-server-that-updates-itself) runs it the next morning. Nothing else reaches `main` without a promotion.
- **Renovate merges them itself** on its next run after CI went green, not through GitHub's auto-merge. That way it leaves a branch alone that somebody else pushed to, so nobody gets a commit into `staging` by adding it to one of Renovate's branches.
- **What checks such a change** is CI and nothing else. A fix that breaks something CI doesn't test is live the next morning. `gh pr list --state merged --author "app/renovate"` lists what came in this way; the fixes for vulnerabilities carry the label `security`.
- **A red pull request stays open.** Then the fix needs a person: usually the code has to follow a changed dependency.
- **The two branches get the same fix in two commits.** Git merges that without a conflict at the next promotion as long as both changed the same lines the same way. If `staging` has moved further in the meantime, say to a newer version of the same package, the promotion conflicts in `go.mod` or a lock file: merge `origin/main` into a branch from `staging`, keep the newer version, and promote from there.
- **What it doesn't cover:**
  - An npm package that is only in `package-lock.json`, not in `package.json`. On `staging` the weekly lock file refresh brings its fix, and `main` gets it with the next promotion.
  - A vulnerability that only `main` still has, in a module that isn't a direct dependency. Dependabot's alerts look at `staging` alone; OSV looks at both branches but only at direct dependencies. Promoting often keeps this window small.
  - A fix nobody has published yet, and the server's own system ([A server that updates itself](#a-server-that-updates-itself)).

  GitHub notifies the owners about a new alert. One that is still open a few days later needs a person.
- To stop this, remove `automerge` from `renovate.json`. The rule that keeps everything else away from `main` is in the same file.

A coding agent that uses an owner's login can change these rules. Give it a fine-grained token of its own that has "Pull requests: write" and "Contents: write", but not "Administration".
