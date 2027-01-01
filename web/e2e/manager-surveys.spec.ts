import { expect, test } from "@playwright/test";
import { de } from "../src/i18n/de";
import { adminState, managerState } from "./admin";

const t = de.manager.surveys;
const a = de.admin.surveys;
const c = de.manager.costShare;
const title = "Streaming und Termine in Saison 2";

test.use({ storageState: managerState });

test("the manager answers the demo survey and the admin sees the response", async ({ page, browser }) => {
  await page.goto("/manager/umfragen");
  await expect(page.getByRole("heading", { level: 1, name: de.manager.sections.surveys })).toBeVisible();
  const card = page.getByRole("region", { name: title });
  await expect(card.getByText(t.notAnswered)).toBeVisible();

  await card.getByRole("button", { name: t.save }).click();
  await expect(card.getByText("Diese Frage braucht eine Antwort.").first()).toBeVisible();

  await card.getByRole("radio", { name: "Am Wochenende" }).check();
  await card.getByRole("checkbox", { name: "Twitch" }).check();
  await card.getByRole("radio", { name: t.yes }).check();
  await card.getByLabel("Was sollen wir an der Liga verbessern?").fill("Mehr Streams");
  await card.getByRole("button", { name: t.save }).click();
  await expect(page.getByText(t.saved, { exact: true })).toBeVisible();
  await expect(card.getByText(t.answered, { exact: true })).toBeVisible();

  await page.reload();
  await expect(page.getByRole("region", { name: title }).getByRole("radio", { name: "Am Wochenende" })).toBeChecked();

  await page.goto("/manager");
  const obligations = page.getByRole("region", { name: c.overviewTitle });
  await expect(obligations.getByText(c.noOpenSurvey)).toBeVisible();
  await expect(obligations.getByText(/Kostenbeteiligung offen: 10,00/)).toBeVisible();
  await page.goto("/manager/kostenbeteiligung");
  await expect(page.getByRole("heading", { level: 1, name: de.manager.sections.costShare })).toBeVisible();
  const share = page.getByRole("region", { name: c.seasonTitle("Saison 2") });
  await expect(share.getByText(c.statuses.open, { exact: true })).toBeVisible();
  await expect(share.getByText(/10,00/)).toBeVisible();
  await expect(share.getByText("Überweisung angekündigt.")).toBeVisible();

  const admin = await browser.newContext({ storageState: adminState });
  const adminPage = await admin.newPage();
  await adminPage.goto("/admin/umfragen");
  await adminPage.getByRole("button", { name: a.actionsFor(title) }).click();
  await adminPage.getByRole("menuitem", { name: a.viewResponses }).click();
  const dialog = adminPage.getByRole("dialog", { name: a.responsesTitle(title) });
  const row = dialog.getByRole("row").filter({ hasText: "Tintenfische Köln" });
  await expect(row).toContainText("Am Wochenende");
  await expect(row).toContainText("Mehr Streams");
  await expect(row).toContainText("Twitch");

  const csv = await adminPage.request.get(`/api/admin/surveys/1/responses.csv`);
  expect(csv.ok()).toBe(true);
  expect(await csv.text()).toMatch(/^﻿Team;Eingereicht;/);
  await admin.close();
});
