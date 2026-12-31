import { expect, test } from "@playwright/test";
import { de } from "../src/i18n/de";

test("Set Champs doesn't exist on a server that leaves it off", async ({ page, request }) => {
  expect((await request.get("/api/set-champs/events")).status()).toBe(404);
  const site = await (await request.get("/api/public/site")).json();
  expect(site.features.setChamps).toBe(false);
  expect(site.areas.setChamps).toBe(false);
  for (const path of ["/set-champs", "/set-champs/ergebnisse", "/set-champs/rangliste", "/admin/set-champs"]) {
    await page.goto(path);
    await expect(page.getByRole("heading", { level: 1, name: de.notFound.title })).toBeVisible();
  }
});
