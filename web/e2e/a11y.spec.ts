import { expect, test } from "@playwright/test";
import { de } from "../src/i18n/de";
import { adminPages, adminState, demoOverlays, extrasPages, judgePages, judgeState, managerPages, managerState, openOverlay, qualiPages, streamerPages, streamerState, streamerTeamPages } from "./admin";
import { seriousViolations } from "./axe";
import { followSystemTheme } from "./theme";

const variants = [
  { name: "1280 light", viewport: { width: 1280, height: 800 }, colorScheme: "light" },
  { name: "1280 dark", viewport: { width: 1280, height: 800 }, colorScheme: "dark" },
  { name: "375 light", viewport: { width: 375, height: 812 }, colorScheme: "light" },
  { name: "375 dark", viewport: { width: 375, height: 812 }, colorScheme: "dark" },
] as const;

test.beforeEach(({ context }) => followSystemTheme(context));

const areas = [
  { name: "admin", state: adminState, pages: adminPages },
  { name: "manager", state: managerState, pages: managerPages },
  { name: "judge", state: judgeState, pages: judgePages },
  { name: "streamer", state: streamerState, pages: streamerPages },
  { name: "streamer team", state: undefined, pages: streamerTeamPages },
  { name: "extras", state: undefined, pages: extrasPages },
  { name: "qualifier", state: undefined, pages: qualiPages },
];

for (const area of areas) {
  for (const v of variants) {
    test.describe(`axe, ${area.name}, ${v.name}`, () => {
      test.use({ viewport: v.viewport, colorScheme: v.colorScheme, storageState: area.state });
      for (const { path, title } of area.pages) {
        test(path, async ({ page }) => {
          await page.goto(path);
          await expect(page.getByRole("heading", { level: 1, name: title })).toBeVisible();
          await page.waitForLoadState("networkidle");
          const serious = await seriousViolations(page);
          expect(serious, serious.join("\n\n")).toEqual([]);
        });
      }
    });
  }
}

// The overlays' text sits on solid panels, so contrast counts as anywhere else.
test.describe("axe, overlays, 1920", () => {
  test.use({ viewport: { width: 1920, height: 1080 } });
  for (const { path } of demoOverlays) {
    test(path, async ({ page }) => {
      await openOverlay(page, path);
      await expect(page.getByText(de.overlay.invalid)).toHaveCount(0);
      const serious = await seriousViolations(page);
      expect(serious, serious.join("\n\n")).toEqual([]);
    });
  }
});
