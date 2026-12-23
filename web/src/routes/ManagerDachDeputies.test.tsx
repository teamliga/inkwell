import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import App from "../App";
import type { DachDeputies, DachPermission } from "../api/managerDachDeputies";
import type { DeckCheck, ManagerDeckMatches, ManagerDecks } from "../api/managerDecks";
import { renderWithProviders } from "../test/render";
import { DachDeputies as Section } from "./manager/DachDeputies";

afterEach(() => vi.unstubAllGlobals());

type Call = { method: string; url: string; body: unknown };

const base = "/api/manager/team/crows/dach-deputies";
const season = { id: 4, name: "Saison 4" };
const permissions = ["lineup", "result", "roster", "schedule"] as DachDeputies["permissions"];

const empty: DachDeputies = {
  season,
  deputies: [],
  permissions,
  candidates: [
    { playerId: 1, name: "Anton Wolf", verified: true },
    { playerId: 2, name: "Bea Berg", verified: false },
  ],
  mine: [],
  canEdit: true,
};

const anton = { accountId: 60, playerId: 1, name: "Anton Wolf", permissions: ["roster", "schedule"], grantedAt: "2027-02-01T12:00:00Z", active: true } as const;

function fake(routes: Record<string, unknown>, post?: (url: string, body: unknown) => unknown) {
  const calls: Call[] = [];
  const json = (b: unknown, status = 200) => Response.json(b, { status });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
      calls.push({ method, url, body });
      if (method === "GET" && url in routes) return json(routes[url]);
      if (method === "POST" && post) return json(post(url, body));
      return json({ error: { code: "not_found", message: "Gibt es nicht" } }, 404);
    }),
  );
  return calls;
}

test("a manager grants a verified roster player chosen rights", async () => {
  const calls = fake({ [base]: empty }, () => ({ ...empty, deputies: [anton] }));
  const user = userEvent.setup();
  renderWithProviders(<Section slug="crows" />);
  expect(await screen.findByText("Noch keine Stellvertretung.")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Stellvertretung ernennen" }));
  const dialog = await screen.findByRole("dialog");
  expect(within(dialog).getByText("Konto nicht bestätigt: Bea Berg")).toBeInTheDocument();
  await user.click(within(dialog).getByRole("combobox", { name: "Person aus dem Kader" }));
  expect(screen.queryByRole("option", { name: "Bea Berg" })).not.toBeInTheDocument();
  await user.click(await screen.findByRole("option", { name: "Anton Wolf" }));
  const submit = within(dialog).getByRole("button", { name: "Ernennen" });
  expect(submit).toBeDisabled();
  await user.click(within(dialog).getByRole("checkbox", { name: /^Termine/ }));
  await user.click(within(dialog).getByRole("checkbox", { name: /^Kader/ }));
  await user.click(submit);
  await vi.waitFor(() => expect(calls.some((c) => c.method === "POST")).toBe(true));
  expect(calls.find((c) => c.method === "POST")).toEqual({ method: "POST", url: base, body: { player: 1, permissions: ["roster", "schedule"] } });
  const row = (await screen.findByRole("cell", { name: "Anton Wolf" })).closest("tr")!;
  expect(within(row).getByText("Kader")).toBeInTheDocument();
  expect(within(row).getByText("Termine")).toBeInTheDocument();
});

test("ending a grant asks first and a lapsed grant is marked", async () => {
  const calls = fake({ [base]: { ...empty, deputies: [{ ...anton, active: false }] } }, () => empty);
  const user = userEvent.setup();
  renderWithProviders(<Section slug="crows" />);
  expect(await screen.findByText("ruht")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Aktionen für Anton Wolf" }));
  await user.click(await screen.findByRole("menuitem", { name: "Stellvertretung beenden" }));
  const dialog = await screen.findByRole("dialog");
  await user.click(within(dialog).getByRole("button", { name: "Stellvertretung beenden" }));
  await vi.waitFor(() => expect(calls.some((c) => c.method === "POST")).toBe(true));
  expect(calls.find((c) => c.method === "POST")?.url).toBe(`${base}/60/revoke`);
  expect(await screen.findByText("Noch keine Stellvertretung.")).toBeInTheDocument();
});

test("a deputy sees their own rights and can't change the list", async () => {
  fake({ [base]: { ...empty, deputies: [anton], candidates: [], mine: ["roster", "schedule"], canEdit: false } });
  renderWithProviders(<Section slug="crows" />);
  expect(await screen.findByText("Du vertrittst das Team mit diesen Rechten: Kader, Termine.")).toBeInTheDocument();
  expect(screen.getByText("Stellvertretungen ernennen nur die Manager des Teams und die Ligaleitung.")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Stellvertretung ernennen" })).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Aktionen für Anton Wolf" })).not.toBeInTheDocument();
});

test("an account without the manager role opens its team's roster as a deputy", async () => {
  const roster = {
    season,
    division: 1,
    country: "DE",
    min: 6,
    max: 12,
    maxAdditions: 2,
    additionsUsed: 0,
    additionsLeft: 2,
    lastMatchday: 11,
    active: [{ id: 1, membershipId: 101, slug: "p1", name: "Anton Wolf", kind: "initial", joinedAt: "2027-02-01T12:00:00Z", effective: 0, ruling: null, leftAt: null, photoUrl: null, photoConsent: false, voided: false }],
    former: [],
    issues: [],
    canEdit: true,
    canSetCountry: false,
    canAttest: false,
  };
  fake({
    "/api/auth/me": { account: { id: 60, email: "a@example.org", name: "Anton", roles: [] } },
    "/api/public/logos": { teams: {} },
    "/api/deputy/teams": [{ slug: "crows", name: "Soot Crows", logoUrl: null, permissions: ["roster", "schedule"] }],
    "/api/manager/team/crows/dach-roster": roster,
    [base]: { ...empty, deputies: [anton], candidates: [], mine: ["roster", "schedule"], canEdit: false },
    "/api/manager/team/crows/dach-staff": { season, staff: [], canEdit: false },
  });
  renderWithProviders(<App />, { route: "/stellvertretung" });
  expect(await screen.findByRole("heading", { name: "Soot Crows" })).toBeInTheDocument();
  expect(await screen.findByText("Der Kader in Saison 4 · Liga 1.")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Person aufnehmen" })).toBeInTheDocument();
  expect(screen.queryByRole("combobox", { name: "Land des Teams" })).not.toBeInTheDocument();
  expect(await screen.findByText("Du vertrittst das Team mit diesen Rechten: Kader, Termine.")).toBeInTheDocument();
});

const roster = {
  season,
  division: 1,
  country: "DE",
  min: 6,
  max: 12,
  maxAdditions: 2,
  additionsUsed: 0,
  additionsLeft: 2,
  lastMatchday: 11,
  active: [{ id: 1, membershipId: 101, slug: "p1", name: "Anton Wolf", kind: "initial", joinedAt: "2027-02-01T12:00:00Z", effective: 0, ruling: null, leftAt: null, photoUrl: null, photoConsent: false, voided: false }],
  former: [],
  issues: [],
  canEdit: false,
  canSetCountry: false,
  canAttest: false,
};

const matchRef = {
  id: 51,
  label: "Soot Crows vs Bramble Badgers · Spieltag 2",
  stage: "regular" as const,
  matchdayNo: 2,
  scheduledAt: "2027-03-30T18:00:00Z",
  hasResult: false,
  published: false,
  isLive: false,
  isA: true,
  opponent: { slug: "badgers", name: "Bramble Badgers" },
};

const deckMatches: ManagerDeckMatches = {
  season,
  slots: 4,
  matches: [{ ...matchRef, slots: 4, submitted: 0, opponentSubmitted: 0, deadline: "2027-03-30T17:00:00Z", editable: "full" }],
};

const matchDecks: ManagerDecks = {
  match: matchRef,
  format: { legalSets: null, bannedCards: [], setNo: 13 },
  deadline: "2027-03-30T17:00:00Z",
  inkRevealAt: "2027-03-30T17:30:00Z",
  editable: "full",
  revealed: false,
  canForce: false,
  canEdit: true,
  slots: 4,
  roster: [{ id: 1, slug: "p1", name: "Anton Wolf" }],
  own: [],
  opponent: { submitted: 0, decks: null, lists: null },
};

const valid: DeckCheck = { valid: true, total: 60, ink: "amber_steel", inks: ["Amber", "Steel"], problems: [], cards: [], ignored: [] };

function deputyRoutes(perms: DachPermission[]) {
  return {
    "/api/auth/me": { account: { id: 60, email: "a@example.org", name: "Anton", roles: [] } },
    "/api/public/logos": { teams: {} },
    "/api/deputy/teams": [{ slug: "crows", name: "Soot Crows", logoUrl: null, permissions: perms }],
    "/api/manager/team/crows/dach-roster": roster,
    [base]: { ...empty, deputies: [{ ...anton, permissions: perms }], candidates: [], mine: perms, canEdit: false },
    "/api/manager/team/crows/dach-staff": { season, staff: [], canEdit: false },
    "/api/manager/team/crows/decks": deckMatches,
    "/api/manager/team/crows/matches/51/decks": matchDecks,
  };
}

test("a lineup deputy hands in a deck for their team from /stellvertretung", async () => {
  const calls = fake(deputyRoutes(["lineup"]), (url, body) => {
    if (url.endsWith("/decks/check")) return valid;
    const own = { slot: 1, id: 90, player: matchDecks.roster[0], name: null, ink: "amber_steel", inks: ["Amber", "Steel"], cardCount: 60,
      submittedAt: "2027-03-20T12:00:00Z", late: false, valid: true, problems: [], list: (body as { list: string }).list,
      pdfUrl: "/api/manager/team/crows/matches/51/decks/1/pdf", approved: false, rejected: false, reason: null, eligible: true };
    return { ...matchDecks, own: [own] };
  });
  const user = userEvent.setup();
  renderWithProviders(<App />, { route: "/stellvertretung" });
  expect(await screen.findByRole("heading", { name: "Decks" })).toBeInTheDocument();
  const link = await screen.findByRole("link", { name: /gegen Bramble Badgers/ });
  expect(link).toHaveAttribute("href", "/stellvertretung/decks/51");
  await user.click(link);

  const own = within(await screen.findByRole("region", { name: "Eure Decks" }));
  expect(screen.getByRole("link", { name: "Alle Spiele" })).toHaveAttribute("href", "/stellvertretung");
  await user.click(own.getAllByRole("button", { name: "Deck abgeben" })[0]);
  const dialog = within(await screen.findByRole("dialog", { name: "Deck 1 abgeben" }));
  await user.click(dialog.getByLabelText("Wer spielt das Deck?"));
  await user.click(await screen.findByRole("option", { name: "Anton Wolf" }));
  await user.click(dialog.getByLabelText("Deckliste"));
  await user.paste("4 Goofy - Ghost Hunter");
  expect(await dialog.findByText("Gültig")).toBeInTheDocument();
  await user.click(dialog.getByRole("button", { name: "Speichern" }));
  expect(await screen.findByText("Deck gespeichert.")).toBeInTheDocument();
  expect(calls.find((c) => c.method === "POST" && c.url.endsWith("/decks/1"))).toEqual({
    method: "POST",
    url: "/api/manager/team/crows/matches/51/decks/1",
    body: { player: 1, name: "", list: "4 Goofy - Ghost Hunter" },
  });
  expect(calls.some((c) => c.url.startsWith("/api/manager/teams") || c.url === "/api/manager/team/crows")).toBe(false);
});

test("a deputy without the lineup right sees no decks, not even by a typed link", async () => {
  const calls = fake(deputyRoutes(["roster"]));
  renderWithProviders(<App />, { route: "/stellvertretung/decks/51" });
  expect(await screen.findByRole("heading", { name: "Soot Crows" })).toBeInTheDocument();
  expect(await screen.findByText("Der Kader in Saison 4 · Liga 1.")).toBeInTheDocument();
  expect(screen.queryByRole("heading", { name: "Decks" })).not.toBeInTheDocument();
  expect(calls.some((c) => c.url.includes("/decks"))).toBe(false);
});

test("an account that deputizes for no team is told so", async () => {
  fake({
    "/api/auth/me": { account: { id: 61, email: "b@example.org", name: "Bea", roles: [] } },
    "/api/public/logos": { teams: {} },
    "/api/deputy/teams": [],
  });
  renderWithProviders(<App />, { route: "/stellvertretung" });
  expect(await screen.findByText("Keine Stellvertretung")).toBeInTheDocument();
});
