import { expect, test, type Browser } from "@playwright/test";
import { de } from "../src/i18n/de";
import { followSystemTheme } from "./theme";
import { adminPages, adminState, demoCaster, demoJudgeTest, demoOverlays, judgePages, judgeState, managerPages, managerState, openOverlay, qualiPages, streamerPages, streamerState } from "./admin";

// Kept as files for a look by eye (CI lists them in its log); nothing compares them,
// but no page may be wider than its window.
const dir = "test-results/screenshots";

const publicPages = [
  { name: "home", path: "/" },
  { name: "tabelle", path: "/tabelle" },
  { name: "kalender", path: "/kalender" },
  { name: "match", path: "/match/167" },
  { name: "teamuebersicht", path: "/teamuebersicht" },
  { name: "team", path: "/team/tintenfische-koeln" },
  { name: "players", path: "/players" },
  { name: "player", path: "/player/anton-wolf" },
  { name: "decklisten", path: "/decklisten" },
  { name: "deck", path: "/deck/861" },
  { name: "statistik", path: "/statistik" },
  { name: "ranking", path: "/ranking" },
  { name: "news", path: "/news" },
  { name: "rueckblick", path: "/rueckblick" },
  { name: "regelwerk", path: "/regelwerk" },
  { name: "login", path: "/login" },
  { name: "judge-test", path: demoJudgeTest, title: de.judge.test.title },
  { name: "streamer-team", path: "/streamer-team", title: de.streams.team.title },
  { name: "streamer-team-demo-streamer", path: "/streamer-team/demo-streamer", title: "Demo-Streamer" },
  { name: "caster", path: demoCaster, title: de.caster.title },
];

const named = (pages: { path: string; title: string }[]) => pages.map(({ path, title }) => ({ name: path.slice(1).replace(/[^\w-]+/g, "-"), path, title }));
const admin = named(adminPages);
const manager = named(managerPages);
const quali = named(qualiPages);
const judge = named(judgePages);
const streamer = named(streamerPages);

// Each test below walks all its pages four times (two widths, two schemes) in
// one go, which takes up to three minutes on the CI runner when it runs several
// jobs at once; hence the generous timeouts.
const widths = [375, 1280];
const schemes = ["light", "dark"] as const;

async function shoot(browser: Browser, pages: { name: string; path: string; title?: string }[], storageState?: string) {
  for (const width of widths) {
    for (const colorScheme of schemes) {
      const context = await browser.newContext({ viewport: { width, height: 900 }, colorScheme, storageState, locale: "de-DE", timezoneId: "Europe/Berlin" });
      await followSystemTheme(context);
      const page = await context.newPage();
      for (const { name, path, title } of pages) {
        const response = await page.goto(path);
        expect(response?.ok(), path).toBe(true);
        if (title) await expect(page.getByRole("heading", { level: 1, name: title })).toBeVisible();
        await page.waitForLoadState("networkidle");
        await expect(page.getByText(de.errors.loadFailed)).toHaveCount(0);
        const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        expect.soft(overflow, `${path} scrolls sideways at ${width} px`).toBe(0);
        await page.screenshot({ path: `${dir}/${name}-${width}-${colorScheme}.png`, fullPage: true, animations: "disabled" });
      }
      await context.close();
    }
  }
}

test("public pages", async ({ browser }) => {
  test.setTimeout(420_000);
  await shoot(browser, [...publicPages, ...quali]);
});

test("admin pages", async ({ browser }) => {
  test.setTimeout(420_000);
  await shoot(browser, admin, adminState);
});

test("manager pages", async ({ browser }) => {
  test.setTimeout(300_000);
  await shoot(browser, manager, managerState);
});

test("judge pages", async ({ browser }) => {
  test.setTimeout(300_000);
  await shoot(browser, judge, judgeState);
});

test("streamer pages", async ({ browser }) => {
  test.setTimeout(300_000);
  await shoot(browser, streamer, streamerState);
});

// The overlays as OBS sees them: a 1920×1080 browser source with nothing behind the panels.
test("overlays", async ({ browser }) => {
  const context = await browser.newContext({ viewport: { width: 1920, height: 1080 }, locale: "de-DE", timezoneId: "Europe/Berlin" });
  const page = await context.newPage();
  for (const { name, path } of demoOverlays) {
    const response = await openOverlay(page, path);
    expect(response?.ok(), path).toBe(true);
    await expect(page.getByText(de.overlay.invalid)).toHaveCount(0);
    await page.screenshot({ path: `${dir}/${name}-1920.png`, omitBackground: true, animations: "disabled" });
  }
  await context.close();
});
