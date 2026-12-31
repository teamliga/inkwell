import { defineConfig, devices } from "@playwright/test";

// The project has no Node typings; this file runs in Node all the same.
declare const process: { env: Record<string, string | undefined> };

// The fixture league (testdata/demo) is dated around November 2026. The e2e
// server's clock (clock_e2e.go) and the tests (e2e/clock.ts) run this far off
// the real one, so the league's dates never age. Computed once; the workers
// inherit it.
process.env.E2E_CLOCK_OFFSET_MS ??= String(Date.parse("2026-11-09T11:00:00Z") - Date.now());
const demoURL = "http://localhost:4180";
const season4URL = "http://localhost:4181";

const server = (seed: string, url: string, env: Record<string, string> = {}) => ({
  // A fresh data directory per run, so the seed starts from an empty database.
  // testdata/demo is read relative to the working directory, the repository root.
  // The e2e build, with the clock above.
  command: 'data=$(mktemp -d) && cd .. && DATA_DIR="$data" exec go run -tags e2e .',
  url: `${url}/healthz`,
  // Without a module cache the first build of modernc.org/sqlite takes minutes.
  timeout: 300_000,
  reuseExistingServer: false,
  stdout: "pipe" as const,
  env: {
    SEED: seed,
    WEB_DIR: "web/dist",
    PORT: new URL(url).port,
    // http, so the session cookie is a plain (not __Host-, not Secure) one.
    PUBLIC_URL: url,
    // The fixture cards, read from the directory; images are fetched only
    // when a page asks for one, and no e2e page does.
    LORCAST_URL: "testdata/lorcast",
    ORIGINAL_URL: "off",
    CGO_ENABLED: "0",
    E2E_CLOCK_OFFSET_MS: process.env.E2E_CLOCK_OFFSET_MS!,
    ...env,
  },
});

const season4 = "season-4-*.spec.ts";

export default defineConfig({
  testDir: "e2e",
  forbidOnly: true,
  reporter: [["list"]],
  use: { ...devices["Desktop Chrome"], baseURL: demoURL, locale: "de-DE", timezoneId: "Europe/Berlin" },
  projects: [
    { name: "setup", testMatch: "auth.setup.ts" },
    { name: "e2e", dependencies: ["setup"], testIgnore: season4 },
    { name: "season-4", testMatch: season4, use: { baseURL: season4URL } },
  ],
  // The fixture league runs with Set Champs on, so its pages stay under test;
  // the Season 4 demo runs as a deployment does, with the area off.
  webServer: [server("demo", demoURL, { SET_CHAMPS: "on" }), server("season-4", season4URL)],
});
