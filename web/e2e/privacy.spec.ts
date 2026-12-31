import { expect, test } from "@playwright/test";

// The privacy policy (internal/legal/datenschutz.md) promises this, and it is
// why the site needs no cookie banner. Something new here needs a line there,
// and consent unless it is strictly necessary (§ 25 TDDDG).
const pages = ["/", "/tabelle", "/kalender", "/teamuebersicht", "/players", "/decklisten", "/news", "/mitmachen", "/streamer-team", "/login", "/datenschutz"];

test("a visitor gets no cookies, no stored data and no third-party requests", async ({ page, context, baseURL }) => {
  const foreign: string[] = [];
  page.on("request", (r) => {
    const url = new URL(r.url());
    if (url.protocol.startsWith("http") && url.origin !== baseURL) foreign.push(r.url());
  });
  for (const path of pages) {
    await page.goto(path);
    await expect(page.getByRole("heading", { level: 1 }).first()).toBeVisible();
    await page.waitForLoadState("networkidle");
    expect(await page.evaluate(() => [...Object.keys(localStorage), ...Object.keys(sessionStorage)]), path).toEqual([]);
  }
  expect(await context.cookies()).toEqual([]);
  expect(foreign).toEqual([]);
});
