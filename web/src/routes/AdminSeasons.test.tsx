import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import App from "../App";
import type { AdminSeason, AuditEntry } from "../api/admin";
import { renderWithProviders } from "../test/render";

afterEach(() => vi.unstubAllGlobals());

type Call = { method: string; url: string; body: unknown };

const counts = (teams: number) => ({ teams, matchdays: teams ? 9 : 0, matches: teams ? 45 : 0, news: 0 });

// fakeSeasons answers the auth and season API from a little state and records every call.
function fakeSeasons(audit: AuditEntry[] = [], added: AdminSeason[] = []) {
  const calls: Call[] = [];
  const seasons: AdminSeason[] = [
    ...added,
    { id: 3, name: "Saison 3", startsOn: "2026-02-01", current: true, imported: true, playoffDivisions: 2, directMoves: 2, startElo: 1200, kFactor: 32, eloIncludesPlayoffs: true, matchesPerDay: 2, format: { legalSets: null, bannedCards: [] }, competitionFormat: "legacy", counts: counts(10) },
    { id: 2, name: "Saison 2", startsOn: "2025-08-01", current: false, imported: true, playoffDivisions: 2, directMoves: 1, startElo: 1200, kFactor: 32, eloIncludesPlayoffs: true, matchesPerDay: 0, format: { legalSets: ["11", "12"], bannedCards: ["Goofy - Ghost Hunter"] }, competitionFormat: "legacy", counts: counts(10) },
    { id: 9, name: "Test", startsOn: "2026-10-01", current: false, imported: false, playoffDivisions: 2, directMoves: 2, startElo: 1200, kFactor: 32, eloIncludesPlayoffs: true, matchesPerDay: 0, format: { legalSets: null, bannedCards: [] }, competitionFormat: "legacy", counts: counts(0) },
  ];
  const sets = [
    { code: "12", name: "Wilds Unknown", releasedAt: "2026-05-15" },
    { code: "11", name: "Winterspell", releasedAt: "2026-02-13" },
    { code: "10", name: "Whispers in the Well", releasedAt: "2025-11-07" },
  ];
  const json = (body: unknown, status = 200) => Response.json(body, { status });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = init?.body ? JSON.parse(init.body as string) : undefined;
      calls.push({ method, url, body });
      const m = url.match(/^\/api\/admin\/seasons\/(\d+)(?:\/(\w+))?$/);
      const se = m ? seasons.find((s) => s.id === Number(m[1])) : undefined;
      if (method === "POST" && se && m) {
        if (m[2] === "current") seasons.forEach((s) => (s.current = s === se));
        else if (m[2] === "format") se.format = body;
        else if (m[2] === "delete") {
          seasons.splice(seasons.indexOf(se), 1);
          return new Response(null, { status: 204 });
        } else Object.assign(se, body);
        return json(se);
      }
      switch (`${method} ${url.replace(/\?.*/, "")}`) {
        case "GET /api/auth/me":
          return json({ account: { id: 1, email: "kim@example.org", name: "Kim", roles: ["admin"] } });
        case "GET /api/admin/seasons":
          return json({ seasons, sets });
        case "POST /api/admin/seasons": {
          const { current, ...settings } = body;
          const added: AdminSeason = { id: 10, ...settings, current, imported: false, format: { legalSets: null, bannedCards: [] }, competitionFormat: "legacy", counts: counts(0) };
          seasons.unshift(added);
          return json(added);
        }
        case "GET /api/admin/audit":
          return json({ entries: audit, next: null });
      }
      return json({ error: { code: "not_found", message: "Gibt es nicht" } }, 404);
    }),
  );
  return calls;
}

const render = (route: string) => renderWithProviders(<App />, { route });

test("/admin/saisons lists seasons with their rules", async () => {
  fakeSeasons();
  render("/admin/saisons");
  const row = (await screen.findByText("Saison 2")).closest("tr")!;
  expect(within(row).getAllByText(/1 direkt steigt auf\/ab/).length).toBeGreaterThan(0);
  expect(within(row).getByText("Importiert")).toBeInTheDocument();
  expect(within(screen.getByText("Saison 3").closest("tr")!).getByText("Aktuell")).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "Saisons" })).toHaveAttribute("aria-current", "page");
});

test("a new season under the 2027 concept keeps the hidden old rules out of the request", async () => {
  const calls = fakeSeasons();
  const user = userEvent.setup();
  render("/admin/saisons");
  await user.click(await screen.findByRole("button", { name: "Neue Saison" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Neue Saison" }));
  await user.type(dialog.getByLabelText("Name"), "Saison 4");
  await user.type(dialog.getByLabelText("Saisonstart"), "2027-02-15");
  // The format hides this field, so a value it would refuse must not go out.
  await user.clear(dialog.getByLabelText("Divisionen mit Playoffs"));
  await user.type(dialog.getByLabelText("Divisionen mit Playoffs"), "11");
  await user.click(dialog.getByRole("combobox", { name: "Wettbewerbsformat" }));
  await user.click(await screen.findByRole("option", { name: "Ligakonzept 2027 (DACH)" }));
  expect(dialog.queryByLabelText("Divisionen mit Playoffs")).not.toBeInTheDocument();
  await user.click(dialog.getByRole("button", { name: "Anlegen" }));
  await vi.waitFor(() => expect(calls.find((c) => c.method === "POST")?.body).toMatchObject({ competitionFormat: "dach2027", playoffDivisions: 2 }));
});

test("editing a season under the 2027 concept hides the old rules", async () => {
  const calls = fakeSeasons([], [
    { id: 4, name: "Saison 4", startsOn: "2027-02-15", current: false, imported: false, playoffDivisions: 2, directMoves: 2, startElo: 1200, kFactor: 32, eloIncludesPlayoffs: false, matchesPerDay: 0, format: { legalSets: null, bannedCards: [] }, competitionFormat: "dach2027", counts: counts(24) },
  ]);
  const user = userEvent.setup();
  render("/admin/saisons");
  const row = (await screen.findByText("Saison 4")).closest("tr")!;
  expect(row).not.toHaveTextContent("direkt");
  await user.click(within(row).getByRole("button", { name: "Aktionen für Saison 4" }));
  await user.click(await screen.findByRole("menuitem", { name: "Bearbeiten" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Saison 4 bearbeiten" }));
  for (const label of [/Divisionen mit Playoffs/, /Direkte Auf- und Absteiger/, /Playoff-Spiele zählen mit/]) {
    expect(dialog.queryByLabelText(label)).not.toBeInTheDocument();
  }
  await user.click(dialog.getByRole("button", { name: "Speichern" }));
  await vi.waitFor(() => expect(calls.find((c) => c.method === "POST")?.body).toMatchObject({ eloIncludesPlayoffs: false }));
});

test("a new season starts from the newest one's settings", async () => {
  const calls = fakeSeasons();
  const user = userEvent.setup();
  render("/admin/saisons");
  await user.click(await screen.findByRole("button", { name: "Neue Saison" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Neue Saison" }));
  expect(dialog.getByLabelText("Spiele pro Tag")).toHaveValue(2);
  await user.type(dialog.getByLabelText("Name"), "Saison 4");
  await user.type(dialog.getByLabelText("Saisonstart"), "2026-09-01");
  await user.clear(dialog.getByLabelText("K-Faktor"));
  await user.type(dialog.getByLabelText("K-Faktor"), "24");
  await user.click(dialog.getByLabelText("Gleich zur aktuellen Saison machen"));
  await user.click(dialog.getByRole("button", { name: "Anlegen" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(calls.find((c) => c.method === "POST")?.body).toEqual({
    name: "Saison 4",
    startsOn: "2026-09-01",
    playoffDivisions: 2,
    directMoves: 2,
    startElo: 1200,
    kFactor: 24,
    eloIncludesPlayoffs: true,
   
    // Copied from the newest season, like the other settings.
    matchesPerDay: 2,
    current: true,
    competitionFormat: "legacy",
  });
  expect(await screen.findByText("Saison 4")).toBeInTheDocument();
});

test("editing, switching the current season and deleting an empty one", async () => {
  const calls = fakeSeasons();
  const user = userEvent.setup();
  render("/admin/saisons");

  await user.click(await screen.findByRole("button", { name: "Aktionen für Saison 2" }));
  await user.click(await screen.findByRole("menuitem", { name: "Bearbeiten" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Saison 2 bearbeiten" }));
  expect(dialog.queryByLabelText("Gleich zur aktuellen Saison machen")).not.toBeInTheDocument();
  await user.click(dialog.getByLabelText(/Playoff-Spiele zählen mit/));
  await user.click(dialog.getByRole("button", { name: "Speichern" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(calls.find((c) => c.url === "/api/admin/seasons/2")?.body).toMatchObject({ name: "Saison 2", directMoves: 1, eloIncludesPlayoffs: false });

  await user.click(screen.getByRole("button", { name: "Aktionen für Saison 2" }));
  await user.click(await screen.findByRole("menuitem", { name: "Zur aktuellen Saison machen" }));
  expect(await screen.findByText("Saison 2 ist jetzt die aktuelle Saison")).toBeInTheDocument();
  await vi.waitFor(() => expect(within(screen.getByText("Saison 2").closest("tr")!).getByText("Aktuell")).toBeInTheDocument());

  // A season with content can't be deleted; an empty one can, after a confirmation.
  await user.click(screen.getByRole("button", { name: "Aktionen für Saison 3" }));
  expect(await screen.findByRole("menuitem", { name: /^Löschen.*schon Inhalte/ })).toHaveAttribute("aria-disabled", "true");
  await user.keyboard("{Escape}");
  await user.click(screen.getByRole("button", { name: "Aktionen für Test" }));
  await user.click(await screen.findByRole("menuitem", { name: "Löschen" }));
  await user.click(within(await screen.findByRole("dialog", { name: "Test löschen?" })).getByRole("button", { name: "Löschen" }));
  await vi.waitFor(() => expect(screen.queryByText("Test")).not.toBeInTheDocument());
  expect(calls.some((c) => c.url === "/api/admin/seasons/9/delete")).toBe(true);
});

test("closing a dialog opened from a row's menu puts focus back on that menu's button", async () => {
  fakeSeasons();
  const user = userEvent.setup();
  render("/admin/saisons");
  const menu = await screen.findByRole("button", { name: "Aktionen für Saison 2" });
  menu.focus();
  await user.keyboard("{Enter}");
  await screen.findByRole("menuitem", { name: "Bearbeiten" });
  await user.keyboard("{Enter}");
  await screen.findByRole("dialog", { name: "Saison 2 bearbeiten" });
  await user.keyboard("{Escape}");
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  await vi.waitFor(() => expect(menu).toHaveFocus());
});

test("the activity log spells out season changes", async () => {
  fakeSeasons([
    { id: 2, at: "2026-11-06T09:00:00Z", actor: { id: 1, email: "kim@example.org", name: "Kim" }, action: "season.update", target: "Saison 3", detail: { from: { kFactor: 32, eloIncludesPlayoffs: true }, to: { kFactor: 24, eloIncludesPlayoffs: false } } },
    { id: 1, at: "2026-11-05T09:00:00Z", actor: { id: 1, email: "kim@example.org", name: "Kim" }, action: "season.current", target: "Saison 3", detail: { was: "Saison 2" } },
  ]);
  render("/admin/aktivitaet");
  expect(await screen.findByText("K-Faktor: 32 → 24, ELO mit Playoffs: ja → nein")).toBeInTheDocument();
  expect(screen.getByText("vorher: Saison 2")).toBeInTheDocument();
  expect(screen.getByText("hat eine Saison geändert")).toBeInTheDocument();
});

test("the deck format: core by default, or chosen sets with extra bans", async () => {
  const calls = fakeSeasons();
  const user = userEvent.setup();
  render("/admin/saisons");
  const row = (await screen.findByText("Saison 2")).closest("tr")!;
  expect(within(row).getByText("2 Sets · 1 gebannt")).toBeInTheDocument();
  expect(within(screen.getByText("Saison 3").closest("tr")!).getByText("Kernformat")).toBeInTheDocument();

  await user.click(screen.getByRole("button", { name: "Aktionen für Saison 3" }));
  await user.click(await screen.findByRole("menuitem", { name: "Deckformat" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Deckformat der Saison 3" }));
  expect(dialog.getByLabelText(/Karten des Kernformats/)).toBeChecked();
  expect(dialog.queryByLabelText("Winterspell (11)")).not.toBeInTheDocument();
  await user.click(dialog.getByLabelText(/Karten ausgewählter Sets/));
  await user.click(dialog.getByRole("button", { name: "Speichern" }));
  expect(await dialog.findByText("Wähle mindestens ein Set.")).toBeInTheDocument();
  await user.click(dialog.getByLabelText("Winterspell (11)"));
  await user.click(dialog.getByLabelText("Wilds Unknown (12)"));
  await user.click(dialog.getByLabelText("Zusätzlich gebannte Karten"));
  await user.paste("Hiram Flaversham - Toymaker\n\n  Goofy - Ghost Hunter ");
  await user.click(dialog.getByRole("button", { name: "Speichern" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(calls.find((c) => c.url === "/api/admin/seasons/3/format")?.body).toEqual({
    legalSets: ["11", "12"],
    bannedCards: ["Hiram Flaversham - Toymaker", "Goofy - Ghost Hunter"],
  });
  expect(await screen.findByText("Deckformat gespeichert.")).toBeInTheDocument();

  await user.click(screen.getByRole("button", { name: "Aktionen für Saison 2" }));
  await user.click(await screen.findByRole("menuitem", { name: "Deckformat" }));
  const second = within(await screen.findByRole("dialog", { name: "Deckformat der Saison 2" }));
  expect(second.getByLabelText("Winterspell (11)")).toBeChecked();
  expect(second.getByLabelText("Whispers in the Well (10)")).not.toBeChecked();
  expect(second.getByLabelText("Zusätzlich gebannte Karten")).toHaveValue("Goofy - Ghost Hunter");
});

test("switching a season to the 2027 competition format", async () => {
  const calls = fakeSeasons();
  const user = userEvent.setup();
  render("/admin/saisons");
  const row = (await screen.findByText("Test")).closest("tr")!;
  await user.click(within(row).getByRole("button", { name: /Aktionen für Test/ }));
  await user.click(await screen.findByRole("menuitem", { name: "Wettbewerbsformat …" }));
  const dialog = within(await screen.findByRole("dialog"));
  await user.click(dialog.getByLabelText(/Ligakonzept 2027/));
  await user.click(dialog.getByRole("button", { name: "Speichern" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(calls.find((c) => c.method === "POST")).toEqual({
    method: "POST",
    url: "/api/admin/seasons/9/competition",
    body: { competitionFormat: "dach2027" },
  });
  expect(await within(screen.getByText("Test").closest("tr")!).findAllByText("Ligakonzept 2027 (DACH)")).not.toHaveLength(0);
});
