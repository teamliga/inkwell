# Deployment

One image, one SQLite file, no other services. `compose.yaml` runs the app and is configured by variables only; what a host needs on top is an overlay in `deploy/`.

| File | What it is |
|---|---|
| `compose.yaml` | The app, hardened, with its data directory. Needs `PUBLIC_URL`. |
| `deploy/port.yaml` | Publishes a port on the host's loopback, for a reverse proxy there or for trying it out. |
| `deploy/pangolin.yaml` | Joins the network of a [Pangolin](https://github.com/fosrl/pangolin) proxy and sets its labels. Needs `INSTANCE`, `PUBLIC_HOST` and `DATA_PATH`. |
| `deploy/pangolin-password.yaml` | On top of it: a shared password (`SITE_PASSWORD`) next to Pangolin's login. |
| `.doco-cd.yml` | The league's own staging stack. The only file with our hostnames and paths. |
| `.env.example` | Every variable, for a plain Docker host. |

## Your own copy

```bash
cp .env.example .env    # set PUBLIC_URL, INKWELL_SECRET_KEY, ADMIN_BOOTSTRAP_EMAIL
docker compose -f compose.yaml -f deploy/port.yaml up -d --build
docker compose logs app  # the first admin's invite link
```

Put a reverse proxy with TLS in front, which has to append the client's address to `X-Forwarded-For` (the login limits use the last entry). With another proxy than Pangolin, add an overlay next to `deploy/pangolin.yaml`. A fork deployed with doco-cd edits `.doco-cd.yml` and nothing else.

## Our stacks

The maintainer's Gitea holds a read-only mirror of the GitHub repository that never syncs by itself (interval 0). Nothing on GitHub reaches the apps VM until the maintainer presses "Synchronize Now" in the mirror's settings: Gitea then fetches the new commits and sends its webhook to [doco-cd](https://doco.cd), which builds the image on the VM. GitHub knows neither the VM nor the webhook's secret.

| | Production | Staging |
|---|---|---|
| Deployed by | nothing for now | the maintainer syncing the Gitea mirror |
| Address | https://inkwell.siebert.ai | https://inkwell-staging.siebert.ai |
| Compose project | `inkwell` | `inkwell-staging` |
| Data | `/opt/apps/inkwell/data` | `/opt/apps/inkwell/staging` |
| Secrets | `/opt/doco-cd/secrets/inkwell.env` | `/opt/doco-cd/secrets/inkwell-staging.env` |

**Production** will move to its own server. Until then `.doco-cd.yml` has no block for it: the stack on the apps VM keeps running the version it got last, and merges to `main` deploy nothing. When the server is ready, give production its own block (or its own doco-cd target) again, with `SSO: "true"` until go-live.

**To staging:** merge the feature PR into `staging`, look at what came in since the last sync, sync the mirror and check the site. The sync takes the tip of `staging`, so only organization owners can merge there. Everyone else, auto-merge included, is refused. A sync without new commits sends no webhook. **To `main`:** open a PR `staging` → `main` and merge it. One promotion can carry several features. A fix that can't wait for one takes the route under [Urgent fixes](#urgent-fixes).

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

A demo site offers these accounts for switching with one click, on the login page and in the account menu. The buttons send the email and password to the normal login; nothing logs in without a password. The logins are data, not code (`meta.demo_logins`), and the site offers them only if both are true: the server runs with `SEED=demo` or `SEED=season-4`, and the seed filled this very database. The seed leaves a database with seasons, teams or accounts alone, so neither the wrong setting nor a restored backup of staging is enough on its own. It isn't behind a build flag on purpose: staging would then test a different build than production runs.

- **Start over:** as the demo admin on `/demo`. If the site doesn't come up: `docker compose -p inkwell-staging stop`, `sudo rm /opt/apps/inkwell/staging/inkwell.db*`, `docker compose -p inkwell-staging start`.
- **Test a migration on real data:** stop the staging stack, `sudo rsync -a --delete /opt/apps/inkwell/data/ /opt/apps/inkwell/staging/`, and start it.
- **Remove it:** `docker compose -p inkwell-staging down`.

### Urgent fixes

A security update or a serious bug may not be able to wait until everything else on `staging` is ready. Such a fix, and nothing else, goes to `main` on its own:

1. **Into `staging` first**, through a pull request as usual, from Renovate or by hand. If it contains a migration, read the rule below before merging it.
2. **Then into `main`:** put the same commits on a branch from `main` and open a pull request against `main`. CI has to be green there too.
   ```bash
   git fetch origin
   git switch -c hotfix/short-name origin/main
   git cherry-pick -x <commit>...
   git push -u origin hotfix/short-name
   gh pr create --base main
   ```
3. **Once it has shipped, merge `main` back into `staging`**, so that the next promotion doesn't trip over the same change: `gh pr create --base staging --head main`. Use a merge commit, not a squash, or Git won't know that the two match. If it conflicts, merge `origin/main` into a branch from `staging`, resolve it there and open the pull request from that branch.

**With a migration**, this only works while `staging` has no other migration that `main` lacks. The database records how many migrations ran, not which ones. If `main` got 049 while 047 and 048 were still waiting on `staging`, the next promotion would skip 047 and run 049 a second time. Before step 1, this must print nothing:

```bash
git fetch origin && git diff --name-only origin/main origin/staging -- internal/store/migrations
```

If it lists files, fix the problem without a migration or promote `staging` as a whole. If it lists none, the fix takes the next number, with the same file on both branches, and no other migration is merged into `staging` until the fix is.

### Rollback

Migrations only go forward, and the server refuses a database newer than itself. Reverting a commit without a migration is enough on its own. Otherwise stop the stack, replace `inkwell.db` with a backup from before the deploy, delete `inkwell.db-wal` and `-shm`, and deploy the older commit.

## The repository

It lives at [teamliga/inkwell](https://github.com/teamliga/inkwell) since 22 December 2026, in an organization on GitHub's free plan, which can pass to an association without moving the repository. The history was rewritten for the move, so clones of the old Gitea repository don't fit it.

- The default branch is `staging`, so clones, forks, pull requests and Renovate start there.
- **`main` and `staging`** take pull requests with green CI only, from everyone, owners included: no direct pushes, no force pushes, no deletion (ruleset "Protected branches").
- **`staging`** can only be merged into by an organization owner, because it deploys to the maintainer's machine (ruleset "Staging: owners only"). Contributors open pull requests against it.
- **Nothing deploys from `main`**.
- **Dependency updates** are Renovate's job (`renovate.json`): pull requests against `staging` on Monday mornings, security fixes at any time. It can't merge them, because only organization owners can merge into `staging`. Dependabot's alerts stay on, since Renovate reads them, but its own update pull requests stay off.
- **Staging deploys through a Gitea mirror** that syncs only by hand. It replaced the old repository under the same name (now `apps/inkwell-archive`, read-only) and uses the webhook of the `apps` organization. Actions are off there, or Gitea would run `.github/workflows` on its own runner.
- No approvals are required while there is one maintainer, since nobody can approve their own pull request.
- The organization requires two-factor login.
- Secret scanning with push protection and private vulnerability reporting are on. Workflow runs of outside contributors need an approval.

A coding agent that uses an owner's login can change these rules. Give it a fine-grained token of its own that has "Pull requests: write" and "Contents: write", but not "Administration".
