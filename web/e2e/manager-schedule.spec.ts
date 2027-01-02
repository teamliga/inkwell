import { expect, test } from "@playwright/test";
import { de } from "../src/i18n/de";
import { managerState } from "./admin";

const t = de.manager.schedule;

test.use({ storageState: managerState });

// testdata/demo/006_scheduling.sql: Mondlicht Mainz proposed Thu 3.12., 19:30
// for match 132, which has no date yet, and the admin wrote in its chat.
test("the demo manager accepts the opponent's proposal and writes in the chat", async ({ page }) => {
  await page.goto("/manager/termine");
  await expect(page.getByRole("heading", { level: 1, name: de.manager.sections.schedule })).toBeVisible();
  const matches = page.getByRole("region", { name: t.matchesTitle });
  await expect(matches.getByRole("link", { name: /Mondlicht Mainz/ }).getByText(t.status.awaiting_us)).toBeVisible();
  await expect(matches.getByRole("link", { name: /Mondlicht Mainz/ }).getByText("Mo., 30.11. – So., 13.12.2026")).toBeVisible();
  await expect(page.getByRole("region", { name: t.calendarTitle }).getByRole("link", { name: t.calendarSubscribe })).toHaveAttribute("href", /^webcal:\/\/.+\/calendar\.ics\?team=tintenfische-koeln$/);

  await matches.getByRole("link", { name: /Mondlicht Mainz/ }).click();
  await expect(page).toHaveURL(/\/manager\/termine\/132$/);
  const proposals = page.getByRole("region", { name: t.proposalsTitle });
  await expect(proposals.getByText(t.fromThem("Mondlicht Mainz"))).toBeVisible();
  await expect(page.getByText(t.noDate)).toBeVisible();
  await proposals.getByRole("button", { name: t.accept }).click();
  await page.getByRole("dialog", { name: t.acceptConfirm }).getByRole("button", { name: t.accept }).click();
  await expect(page.getByText(t.fixedAt("Do., 03.12., 19:30"))).toBeVisible();
  await expect(proposals.getByText(t.proposalStatus.accepted)).toBeVisible();

  const chat = page.getByRole("region", { name: t.chatTitle });
  await expect(chat.getByText(/Bitte einigt euch hier/)).toBeVisible();
  await chat.getByLabel(t.chatLabel).fill("Donnerstag passt uns, bis dann!");
  await chat.getByRole("button", { name: t.chatSend }).click();
  await expect(chat.getByText("Donnerstag passt uns, bis dann!")).toBeVisible();
  await page.reload();
  await expect(page.getByRole("region", { name: t.chatTitle }).getByText("Donnerstag passt uns, bis dann!")).toBeVisible();
});
