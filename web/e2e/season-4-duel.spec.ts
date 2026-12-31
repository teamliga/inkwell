import { expect, test, type Browser, type Page } from "@playwright/test";
import type { DuelOptions, DuelSide, DuelView } from "../src/api/duel";
import type { Demo } from "../src/api/demo";
import { inkLabel } from "../src/features/InkPair";
import { de } from "../src/i18n/de";
import { auditRoom } from "./axe";

const t = de.duel;

// Tables 1 and 2 are over before 3 and 4 start: 3:1 in matches, 7:3 in games for side a.
const games: Record<number, DuelSide[]> = { 1: ["a", "a"], 2: ["b", "a", "b"], 3: ["a", "a"], 4: ["b", "a", "a"] };

async function open(browser: Browser, path: string, account?: string) {
  const context = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const page = await context.newPage();
  if (account) {
    await page.goto(`/login?next=${encodeURIComponent(path)}`);
    await page.getByRole("button", { name: account, exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`${path}$`));
  } else {
    await page.goto(path);
  }
  await expect(page.getByRole("heading", { level: 2, name: new RegExp(`^${t.title}`) })).toBeVisible();
  return page;
}

async function json<T>(page: Page, path: string): Promise<T> {
  const response = await page.request.get(path);
  expect(response.ok(), path).toBe(true);
  return response.json();
}

async function choose(page: Page, label: string, option: string) {
  await page.getByRole("combobox", { name: label, exact: true }).click();
  await page.getByRole("option", { name: option, exact: true }).click();
}

async function confirm(page: Page, title: string, action: string) {
  const dialog = page.getByRole("dialog", { name: title });
  await dialog.getByRole("button", { name: action, exact: true }).click();
  await expect(dialog).toBeHidden();
}

const phase = (page: Page, p: DuelView["phase"]) => expect(page.getByText(t.phases[p], { exact: true })).toBeVisible();

const table = (page: Page, no: number) => page.getByRole("group", { name: t.tables.table(no), exact: true });

test("a Season 4 duel from the lineups to the published result, both managers and a spectator at once", async ({ browser, request }) => {
  test.setTimeout(300_000);
  // SEED=season-4 builds its league in the background once the server is up.
  let demo: Demo | undefined;
  await expect
    .poll(
      async () => {
        const response = await request.get("/api/public/demo");
        demo = response.ok() ? await response.json() : undefined;
        return !!demo?.scenario && !demo.resetting;
      },
      { timeout: 120_000 },
    )
    .toBe(true);
  const { path } = demo!.groups[0].steps.find((s) => s.title === "Duell komplett spielen")!;
  const api = path.replace("/match/", "/api/duel/");
  const view = (page: Page) => json<DuelView>(page, api);

  const admin = await open(browser, path, "Demo-Admin");
  await admin.getByRole("button", { name: t.reset }).click();
  await confirm(admin, t.resetTitle, t.reset);
  await phase(admin, "lineup");

  const spectator = await open(browser, path);
  const managers = [await open(browser, path, "Gruppe 1 · Manager A"), await open(browser, path, "Gruppe 1 · Manager B")];

  const names = {} as Record<DuelSide, string[]>;
  const decks: number[] = [];
  const everyone: string[] = [];
  for (const page of managers) {
    const { viewer } = await view(page);
    const side = viewer.side!;
    const options = (await json<DuelOptions>(page, `${api}/options`))[side].filter((p) => p.eligible && p.decks.some((d) => d.legal));
    const players = options.slice(0, 4);
    names[side] = players.map((p) => p.name);
    decks.push(...players.map((p) => p.decks.find((d) => d.legal)!.id));
    everyone.push(...names[side]);
    for (const [i, p] of players.entries()) {
      await choose(page, t.lineup.player(i + 1), p.name);
      const deck = page.getByRole("combobox", { name: t.lineup.deck(i + 1), exact: true });
      await deck.click();
      await page.getByRole("option", { name: new RegExp(`#${p.decks.find((d) => d.legal)!.id}$`) }).click();
    }
    await page.getByRole("button", { name: t.lineup.submit }).click();
    await expect(page.getByRole("button", { name: t.lineup.update })).toBeVisible();
  }
  expect(everyone).toHaveLength(8);
  const [first, second] = managers;
  await auditRoom(first, "duel-lineup-team");

  // Until the reveal only the team itself knows who plays, spectators learn it seat by seat.
  await spectator.reload();
  const opponentOfFirst = names[(await view(second)).viewer.side!];
  const unseen = async (page: Page, hidden: string[]) => {
    for (const name of hidden) await expect(page.getByText(name)).toHaveCount(0);
    const data = JSON.stringify(await view(page));
    for (const name of hidden) expect(data).not.toContain(name);
  };
  for (const page of [first, spectator]) {
    const lineups = page.getByRole("region").filter({ has: page.getByRole("heading", { name: t.lineup.title, exact: true }) });
    await expect(lineups.getByText(t.lineup.submitted, { exact: true })).toHaveCount(2);
  }
  await unseen(first, opponentOfFirst);
  await unseen(spectator, everyone);

  const hiddenDecks = async (when: string) => {
    for (const page of [spectator, first]) {
      for (const id of decks) {
        for (const file of ["", "/pdf"]) {
          const response = await page.request.get(`/api/public/deck/${id}${file}`);
          expect(response.status(), `${when}: deck ${id}${file}`).toBe(404);
        }
      }
    }
    expect(JSON.stringify(await view(spectator)), when).not.toContain('"list"');
    await expect(spectator.getByText(t.lineup.showList)).toHaveCount(0);
    const { viewer, lineups, tables } = await view(first);
    const other = viewer.side === "a" ? "b" : "a";
    expect(JSON.stringify([lineups[other], tables.map((tb) => tb[other])]), when).not.toContain('"list"');
  };
  await hiddenDecks("lineups in");

  await admin.getByRole("button", { name: t.open }).click();
  await confirm(admin, t.openTitle, t.open);
  await spectator.reload();
  const pages = [...managers, admin, spectator];
  for (const page of pages) await phase(page, "roll");
  for (const page of [...managers, admin]) {
    for (const name of everyone) await expect(page.getByText(name, { exact: true }).first()).toBeVisible();
  }
  await unseen(spectator, everyone);

  for (const page of managers) {
    await page.getByRole("button", { name: t.checkIn.action }).click();
    await expect(page.getByRole("button", { name: t.checkIn.action })).toHaveCount(0);
  }
  await expect(spectator.getByText(t.checkIn.done, { exact: true })).toHaveCount(2);

  for (let round = 1; (await view(admin)).phase === "roll"; round++) {
    expect(round, "twenty ties in a row").toBeLessThan(20);
    // A tie keeps the button on screen, so wait for the roll itself.
    for (const page of managers) {
      const rolled = page.waitForResponse((r) => r.request().method() === "POST" && new URL(r.url()).pathname === api);
      await page.getByRole("button", { name: t.roll.roll, exact: true }).click();
      expect((await rolled).ok(), "the roll went through").toBe(true);
    }
  }
  for (const page of pages) await phase(page, "seating");

  const bySide = {} as Record<DuelSide, Page>;
  for (const page of managers) bySide[(await view(page)).viewer.side!] = page;
  const { teams, roll } = await view(spectator);
  const winner = roll.winner!;
  await expect(spectator.getByText(t.roll.winner(teams[winner].name))).toBeVisible();

  const turns: string[] = [];
  for (let next = (await view(admin)).nextSeat; next; next = (await view(admin)).nextSeat) {
    const page = bySide[next.side];
    turns.push(`${next.table}${next.side === winner ? "A" : "B"}`);
    await expect(page.getByText(t.seating.yourTurn(next.table, next.blind))).toBeVisible();
    if (turns.length === 1) await auditRoom(page, "duel-seating-team");
    await expect(spectator.getByText(t.seating.turn(teams[next.side].name, next.table, next.blind))).toBeVisible();
    const { lineups, tables } = await view(page);
    const seatedNow = new Set(tables.map((tb) => tb[next.side].player?.name));
    const name = names[next.side].find((n) => !seatedNow.has(n))!;
    const ink = inkLabel(lineups[next.side].players!.find((p) => p.player.name === name)!.ink.toLowerCase());
    await page.getByRole("button", { name: t.seating.seatFor(name, next.table), exact: true }).click();
    await confirm(page, t.seating.seatTitle(name, next.table), t.seating.seat);
    if (turns.length === 1) {
      const row = spectator.getByRole("table", { name: t.seating.title }).getByRole("row", { name: t.tables.table(next.table) });
      await expect(row.getByText(name)).toBeVisible();
      await expect(row.getByText(ink, { exact: true })).toBeVisible();
      await unseen(spectator, everyone.filter((n) => n !== name));
      await hiddenDecks("first seat");
    }
  }
  // The last two players are left for table 4.
  expect(turns).toEqual(["1A", "1B", "2B", "2A", "3B", "3A"]);
  for (const page of pages) await phase(page, "playing");
  const seated = (await view(spectator)).tables;
  expect(new Set(seated.flatMap((tb) => [tb.a.player!.name, tb.b.player!.name]))).toEqual(new Set(everyone));

  await expect(table(bySide.a, 1).getByText(t.tables.needsObservers)).toBeVisible();
  for (const side of ["a", "b"] as const) {
    // Who plays in one round watches in the other.
    for (const [no, from] of [[1, 3], [2, 4], [3, 1], [4, 2]]) {
      const observer = seated.find((tb) => tb.no === from)![side].player!.name;
      await choose(bySide[side], t.tables.setObserver(teams[side].name, t.tables.table(no)), observer);
      for (const page of [bySide.a, bySide.b, admin]) await expect(table(page, no).getByText(`${t.tables.observer}: ${observer}`, { exact: true })).toBeVisible();
    }
  }
  expect(JSON.stringify(await view(spectator))).not.toContain('"observer"');
  await expect(spectator.getByText(t.tables.observer)).toHaveCount(0);

  const player = (no: number, side: DuelSide) => seated.find((tb) => tb.no === no)![side].player!.name;
  for (const round of [[1, 2], [3, 4]]) {
    for (const no of [3, 4].filter((n) => !round.includes(n))) {
      await expect(table(bySide.a, no).getByText(t.tables.waitsForRound)).toBeVisible();
      await expect(table(bySide.a, no).getByRole("button", { name: t.tables.startFor(t.tables.table(no)) })).toBeDisabled();
    }
    for (const no of round) {
      await table(bySide.a, no).getByRole("button", { name: t.tables.startFor(t.tables.table(no)) }).click();
      await expect(table(spectator, no).getByRole("timer")).toBeVisible();
    }
    if (round[0] === 1) {
      await auditRoom(bySide.b, "duel-playing-team");
      await auditRoom(spectator, "duel-playing-spectator");
      await hiddenDecks("playing");
    }
    for (const no of round) {
      for (const [i, won] of games[no].entries()) {
        if (i > 0) {
          const loser = games[no][i - 1] === "a" ? "b" : "a";
          const chooser = table(bySide[loser], no);
          await expect(chooser.getByText(t.tables.yourChoice)).toBeVisible();
          await chooser.getByRole("button", { name: t.tables.play, exact: true }).click();
        }
        // Either team reports; the managers take turns.
        const reporter = table(i % 2 ? bySide.b : bySide.a, no);
        await reporter.getByRole("button", { name: t.tables.reportFor(t.tables.game(i + 1), player(no, won)) }).click();
        await expect(table(spectator, no).getByRole("listitem").filter({ hasText: t.tables.game(i + 1) })).toContainText(t.tables.won(player(no, won)));
      }
    }
  }

  for (const page of pages) await phase(page, "review");
  await expect(spectator.getByText(t.result.winner(teams.a.name), { exact: true })).toBeVisible();
  for (const [side, page] of Object.entries(bySide)) {
    await hiddenDecks(`before the confirmation of side ${side}`);
    await expect(spectator.getByRole("region", { name: de.match.deckOf(teams.a.name) })).toHaveCount(0);
    await page.getByRole("button", { name: t.result.confirm, exact: true }).click();
    await confirm(page, t.result.confirmTitle, t.result.confirm);
  }

  for (const page of pages) {
    await expect(page.getByRole("heading", { level: 2, name: new RegExp(`^${t.title}`) })).toHaveCount(0);
    await expect(page.getByLabel(de.match.result, { exact: true })).toHaveText("3:1");
    for (const side of ["a", "b"] as const) {
      const region = page.getByRole("region", { name: de.match.deckOf(teams[side].name), exact: true });
      await expect(region.getByRole("listitem")).toHaveCount(4);
      for (const name of names[side]) await expect(region.getByText(name).first()).toBeVisible();
    }
  }
  await auditRoom(spectator, "duel-published-spectator");
  for (const id of decks) expect((await spectator.request.get(`/api/public/deck/${id}/pdf`)).status()).toBe(200);
  await spectator.getByRole("region", { name: de.match.deckOf(teams.a.name), exact: true }).getByRole("listitem").first().getByRole("link").first().click();
  await expect(spectator).toHaveURL(/\/deck\/\d+$/);
  await expect(spectator.getByText(de.deck.playedBy, { exact: true })).toBeVisible();

  for (const page of pages) await page.context().close();
});
