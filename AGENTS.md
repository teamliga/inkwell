# Working on Inkwell

For coding agents of any kind, and useful for people too. [README.md](README.md) explains the code, [CONTRIBUTING.md](CONTRIBUTING.md) the rules for changes, [docs/architecture.md](docs/architecture.md) how the areas work and why, [docs/DESIGN.md](docs/DESIGN.md) the design.

## Branches and pull requests

- The code lives at [github.com/teamliga/inkwell](https://github.com/teamliga/inkwell). Start every branch from its default branch `staging` and open the pull request against it.
- `main` only takes promotions: a pull request from `staging`, merged with a merge commit. The one exception is a fix that can't wait for the next promotion. It goes into `staging` first, then on a branch from `main` into `main`, and `main` is merged back ([docs/deployment.md](docs/deployment.md#urgent-fixes)). Renovate does the same on its own for security fixes, with one pull request against each branch.
- Nobody can push to `main` or `staging` directly, and nothing merges before CI is green. Only organization owners can merge into `staging`; the one exception is Renovate, whose security fixes merge themselves into both branches ([docs/deployment.md](docs/deployment.md#dependency-updates)). Don't loosen these rules to get something in.
- A pull request that changes only docs skips the slow CI jobs.

## Open work goes into issues

- Everything still to do is a [GitHub issue](https://github.com/teamliga/inkwell/issues): bugs, follow-ups, known gaps, open questions, work you leave out of a pull request. Don't write to-do lists, checkboxes, status notes, plans or `TODO` comments into the repository, and don't add Markdown files for them.
- Search the existing issues first (`gh issue list --state all --search "…"`). One issue per piece of work, so that someone else can pick it up without asking: what is wrong or missing and for whom, where in the code, and how to tell that it is done. Check against the code that it really is open. Add a label.
- Issues are public. Security problems go through [SECURITY.md](SECURITY.md) instead, and nothing private goes into an issue.
- `Closes #12` in the pull request closes the issue when it is merged into `staging`. If you can't create issues, list the open points in the pull request instead.
- The files in `docs/` say how things are and why. Change them in the pull request that changes the behaviour.

## Before you open a pull request

- Run `go vet ./... && go test ./...`, and in `web/`: `npm ci`, then `npm run lint && npm test && npm run build`. They need no accounts or secrets.
- For a visible change, look at it in a browser. `SEED=demo go run .` starts with a made-up league and accounts to log in with (README, Development).
- Browser tests: `npx playwright install chromium` once, then `npm run e2e` in `web/`. CI runs them too.
- Interface text is German and lives in `web/src/i18n/de.ts` and its parts. Code, comments and commits are English.
- Comments are rare: only for a reason the code can't show.
- Never edit a migration or a `testdata/demo/` file that is already merged. Add a new one.

## Deployment

- Merging into `staging` deploys nothing: the staging site updates when the maintainer syncs a Gitea mirror by hand. Merging into `main` publishes the image that production will fetch on its own, so treat it as a release ([docs/deployment.md](docs/deployment.md)).
- The mirror is read-only: never push to Gitea, and don't open pull requests there.

## Older references

- The project moved from Gitea on 22 December 2026 with a rewritten history. `gitea-42` in a commit message, and `PR #` numbers up to #99 in code or commits from before that day, mean the old Gitea repository, not a pull request on GitHub.
- Clones from before the move don't fit this history. Clone again instead of merging or pushing their branches.

This repository is public: no real players' data, no secrets and no private addresses in code, commits or pull requests.
