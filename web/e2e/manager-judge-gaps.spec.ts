import { expect, test } from "@playwright/test";
import { de } from "../src/i18n/de";
import { adminState, judgeState, managerState } from "./admin";

// What the league's old tool had in its manager and judge areas, against the
// demo league (testdata/demo).

test.describe("judge", () => {
  test.use({ storageState: judgeState });

  test("the season's calendar names who judges each match and leads into every draft room", async ({ page }) => {
    const t = de.judge.open;
    await page.goto("/judge/matches");
    await page.getByRole("tab", { name: t.views.terminiert }).click();
    await expect(page).toHaveURL(/ansicht=terminiert$/);
    const board = page.getByRole("region", { name: t.views.terminiert });
    // Other specs play and reset the demo judge's own match 126 on the same server,
    // so this looks at matches they leave alone: nobody judges them yet, and each
    // can be watched before it is claimed.
    const free = board.getByRole("listitem").filter({ hasText: t.noJudge }).first();
    await expect(free.getByRole("link", { name: /ansehen$/ })).toHaveAttribute("href", /^\/match\/\d+$/);
    await expect(free.getByText(/^(Stream: |Noch kein Streamer)/)).toBeVisible();

    await page.getByRole("tab", { name: t.views.veroeffentlicht }).click();
    await expect(page.getByRole("region", { name: t.views.veroeffentlicht }).getByRole("listitem").first()).toBeVisible();
  });

  test("the warnings list covers the whole league and says who issued each", async ({ page }) => {
    await page.goto("/judge/verwarnungen");
    await expect(page.getByText(/^von /).first()).toBeVisible();
    // The box follows the URL, so click it and wait for that.
    await page.getByRole("checkbox", { name: de.judge.warnings.onlyMine }).click();
    await expect(page).toHaveURL(/meine=1$/);
  });
});

test.describe("timer", () => {
  test.use({ storageState: adminState });

  // Match 128 is nobody's room in the other specs; an admin may run any timer.
  test("the timer started in the draft room shows in the OBS overlay, without a login", async ({ page, browser }) => {
    const t = de.room.timer;
    await page.goto("/match/128");
    const panel = page.getByRole("region", { name: t.title });
    await panel.getByRole("button", { name: /^(Starten|Neu starten)$/ }).click();
    await expect(panel.getByRole("button", { name: t.pause })).toBeVisible();
    await expect(panel.getByRole("timer")).toHaveText(/^(40:00|39:\d\d)$/);
    await expect(page.getByRole("region", { name: de.room.links.title }).getByText(/\/overlay\/timer-zahl\?match=128$/)).toBeVisible();

    const anonymous = await browser.newContext({ storageState: undefined });
    const overlay = await anonymous.newPage();
    await overlay.goto("/overlay/timer-zahl?match=128");
    await expect(overlay.getByRole("timer")).toHaveText(/^39:\d\d$/);
    await anonymous.close();

    await panel.getByRole("button", { name: t.reset }).click();
    await expect(panel.getByRole("timer")).toHaveText("40:00");
  });
});

test.describe("manager", () => {
  test.use({ storageState: managerState });

  test("a match's date page shows the league's calendar of its period", async ({ page }) => {
    const t = de.manager.schedule;
    await page.goto("/manager/termine/132");
    const league = page.getByRole("region", { name: t.leagueTitle });
    await expect(league.getByText(t.leagueFixed).first()).toBeVisible();
    await expect(league.getByText(t.streamersTitle)).toBeVisible();
  });

  test("the data page offers the data export", async ({ page }) => {
    const t = de.manager.data;
    await page.goto("/manager/daten");
    const response = await page.request.get("/api/manager/team/tintenfische-koeln/export");
    expect(response.ok()).toBe(true);
    expect(response.headers()["content-disposition"]).toContain("inkwell-datenauskunft-tintenfische-koeln-");
    const body = await response.json();
    expect(body.data.account[0].email).toBe("manager@example.org");
    await expect(page.getByRole("link", { name: t.download })).toHaveAttribute("href", "/api/manager/team/tintenfische-koeln/export");
  });
});
