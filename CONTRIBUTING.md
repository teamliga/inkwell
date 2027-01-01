# Contributing

Inkwell is built for the Luminari Teamliga, and the maintainer usually works through [the open issues](https://github.com/teamliga/inkwell/issues) quickly. Bug reports and ideas are welcome there, in German or English, especially from people in the league.

If you'd like to write code, please ask in the issue first and wait for an answer, because someone may already be working on it. If there is no issue yet, open one.

1. Branch off `staging` and open the pull request against `staging`, both GitHub's default here. Without write access, fork the repository first. Write `Closes #12` in the pull request if it finishes an issue. The maintainer merges it, because `staging` deploys to their own server; `main` only takes promotions from `staging`, [urgent fixes](docs/deployment.md#urgent-fixes) that are in `staging` already, and Renovate's [security fixes](docs/deployment.md#dependency-updates).
2. Run the checks: `go vet ./... && go test ./...`, and in `web/`: `npm run lint && npm test && npm run build`. CI also runs the browser tests; locally that is `npx playwright install chromium` once, then `npm run e2e`.
3. The interface is German, and every string lives in `web/src/i18n/de.ts` and its parts. Code, comments and commits are English.
4. A new table or column needs a new migration. Never edit an existing one.
5. Storing something new about a person, or loading something from another host, also changes `internal/legal/datenschutz.md`.

You keep the copyright to your contribution. By submitting it, you license it under the repository's license, the [GNU AGPL, version 3](LICENSE), and also give the maintainer, Sebastian Siebert, the permanent, worldwide and free right to use it and publish it under other licenses. Only submit what you have the right to license this way.

Coding agents are welcome. Their instructions are in [AGENTS.md](AGENTS.md), which most of them read by themselves; point yours there if it doesn't. You answer for what you submit, so read it first.

Never put real players' data in tests, fixtures, issues or screenshots. `testdata/` is made up.

How to run the site with demo data and how the code is organised is in the [README](README.md), the design in [docs/DESIGN.md](docs/DESIGN.md).
