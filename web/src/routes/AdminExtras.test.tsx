import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import App from "../App";
import type { AdminContest, AdminEntries, AdminEntry } from "../api/contests";
import type { AdminRecruit } from "../api/recruit";
import type { AdminSetChamps, SetChampsEvent } from "../api/setChamps";
import type { AdminSponsor } from "../api/sponsors";
import { de } from "../i18n/de";
import { renderWithProviders } from "../test/render";
import { fullSite } from "../test/stubAPI";

afterEach(() => vi.unstubAllGlobals());

type Call = { method: string; url: string; body: unknown };

function fakeAPI(routes: Record<string, (body: unknown) => unknown>) {
  const calls: Call[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
      calls.push({ method, url, body });
      if (url === "/api/auth/me") return Response.json({ account: { id: 1, email: "kim@example.org", name: "Kim", roles: ["admin"] } });
      const handler = routes[`${method} ${url}`];
      if (!handler) return Response.json({ error: { code: "not_found", message: "Gibt es nicht" } }, { status: 404 });
      return Response.json(handler(body));
    }),
  );
  return calls;
}

const posts = (calls: Call[]) => calls.filter((c) => c.method === "POST");

type User = ReturnType<typeof userEvent.setup>;

// Pasting keeps the many-field dialogs inside the default timeout when the whole suite runs.
async function fill(user: User, el: HTMLElement, text: string) {
  await user.click(el);
  await user.paste(text);
}

const render = (route: string) => renderWithProviders(<App />, { route });

const scEvent: SetChampsEvent = {
  id: 1,
  setNumber: 10,
  name: "Spielwiese Set Champs",
  storeName: "Spielwiese",
  city: "Köln",
  country: "DE",
  region: null,
  eventDate: "2026-10-10",
  playerCount: 24,
  topCutSize: 8,
  eventUrl: null,
  winnerName: "Ada Sieg",
  winnerGamertag: null,
  sourceId: null,
  top8: [{ place: 1, playerName: "Ada Sieg", gamertag: null, wins: 6, losses: 1, draws: 0 }],
};

const setChamps = (): AdminSetChamps => ({ events: [scEvent], sets: [10], generatedAt: 0, points: [10, 7, 5, 5, 3, 3, 3, 3] });

test("the admin has no Set Champs section while the server has the area off", async () => {
  const calls = fakeAPI({ "GET /api/admin/set-champs": setChamps, "GET /api/public/site": () => ({ ...fullSite, features: { setChamps: false } }) });
  for (const path of ["/admin/set-champs", "/admin/set-champs/", "/admin/Set-Champs"]) {
    const { unmount } = render(path);
    expect(await screen.findByRole("heading", { level: 1, name: "Seite nicht gefunden" })).toBeInTheDocument();
    expect(screen.queryByRole("navigation", { name: "Verwaltung" })).not.toBeInTheDocument();
    unmount();
  }
  render("/admin/sponsoren");
  const nav = within(await screen.findByRole("navigation", { name: "Verwaltung" }));
  expect(nav.getByRole("link", { name: "Sponsoren" })).toBeInTheDocument();
  expect(nav.queryByText("Turniere")).not.toBeInTheDocument();
  expect(nav.queryByRole("link", { name: "Set Champs" })).not.toBeInTheDocument();
  expect(calls.some((c) => c.url.startsWith("/api/admin/set-champs"))).toBe(false);
});

test("/admin/set-champs lists the events under Turniere and creates one with only the filled places", async () => {
  const calls = fakeAPI({ "GET /api/public/site": () => fullSite, "GET /api/admin/set-champs": setChamps, "POST /api/admin/set-champs/events": setChamps });
  const user = userEvent.setup();
  render("/admin/set-champs");
  const row = (await screen.findByText("Spielwiese Set Champs")).closest("tr")!;
  expect(within(row).getByText("Ada Sieg")).toBeInTheDocument();
  const nav = within(screen.getByRole("navigation", { name: "Verwaltung" }));
  expect(nav.getByText("Turniere")).toBeInTheDocument();
  expect(nav.getByRole("link", { name: "Set Champs" })).toHaveAttribute("aria-current", "page");

  await user.click(screen.getByRole("button", { name: "Event anlegen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Event anlegen" }));
  await fill(user, dialog.getByLabelText("Name des Events"), "Kartenhaus Cup");
  await user.type(dialog.getByLabelText("Set"), "10");
  await user.type(dialog.getByLabelText("Datum"), "2026-11-07");
  await fill(user, dialog.getByLabelText("Platz 1: Name"), "Cleo Karte");
  await user.type(dialog.getByLabelText("Platz 1: Siege"), "5");
  await user.type(dialog.getByLabelText("Platz 2: Gamertag"), "bo");
  await user.click(dialog.getByRole("button", { name: "Anlegen" }));
  await vi.waitFor(() => expect(posts(calls)).toHaveLength(1));
  expect(posts(calls)[0].body).toMatchObject({
    name: "Kartenhaus Cup",
    setNumber: 10,
    eventDate: "2026-11-07",
    country: "DE",
    top8: [
      { place: 1, playerName: "Cleo Karte", gamertag: null, wins: 5, losses: null, draws: null },
      { place: 2, playerName: "", gamertag: "bo", wins: null, losses: null, draws: null },
    ],
  });
});

test("the import checks first, shows errors and the preview, and saves only on Importieren", async () => {
  const calls = fakeAPI({
    "GET /api/admin/set-champs": setChamps,
    "GET /api/public/site": () => fullSite,
    "POST /api/admin/set-champs/import": (b) => ({
      items: [{ action: "update", id: 1, event: { ...scEvent, top8: [...scEvent.top8, { ...scEvent.top8[0], place: 2, playerName: "Bo" }] }, before: scEvent }],
      errors: [],
      saved: (b as { save: boolean }).save,
    }),
  });
  const user = userEvent.setup();
  render("/admin/set-champs");
  const importButton = await screen.findByRole("button", { name: "Importieren" });
  expect(importButton).toBeDisabled();
  await fill(user, screen.getByLabelText("CSV oder JSON"), "eventName;place");
  await user.click(screen.getByRole("button", { name: "Prüfen" }));
  expect(await screen.findByText("Geändert")).toBeInTheDocument();
  expect(screen.getByText("Top 8: 1 → 2")).toBeInTheDocument();
  expect(posts(calls)[0].body).toEqual({ text: "eventName;place", save: false });
  await user.click(screen.getByRole("button", { name: "Importieren" }));
  expect(await screen.findByText("1 Event importiert.")).toBeInTheDocument();
  expect(posts(calls)[1].body).toEqual({ text: "eventName;place", save: true });
});

test("import errors block the save", async () => {
  fakeAPI({
    "GET /api/admin/set-champs": setChamps,
    "GET /api/public/site": () => fullSite,
    "POST /api/admin/set-champs/import": () => ({ items: [], errors: [{ line: 3, message: "Platz 9 gibt es nicht." }], saved: false }),
  });
  const user = userEvent.setup();
  render("/admin/set-champs");
  await fill(user, await screen.findByLabelText("CSV oder JSON"), "x");
  await user.click(screen.getByRole("button", { name: "Prüfen" }));
  expect(await screen.findByText("Platz 9 gibt es nicht.")).toBeInTheDocument();
  expect(screen.getByText("Zeile/Event 3:")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Importieren" })).toBeDisabled();
});

const contest = (over: Partial<AdminContest> = {}): AdminContest => ({
  id: 1,
  slug: "winterlos",
  title: "Winterlos",
  description: "",
  prize: "Spielmatte",
  question: "Wie viele Tische?",
  correctAnswer: "drei",
  winners: 1,
  startsAt: "2026-11-01T00:00:00Z",
  endsAt: "2026-11-07T23:00:00Z",
  published: true,
  phase: "ended",
  drawnAt: null,
  entries: 2,
  drawn: 0,
  ...over,
});

const entry = (id: number, over: Partial<AdminEntry> = {}): AdminEntry => ({
  id,
  name: `Gast ${id}`,
  email: `gast${id}@example.org`,
  answer: "drei",
  createdAt: "2026-11-03T09:00:00Z",
  valid: true,
  disqualified: false,
  winner: false,
  wonAt: null,
  notifiedAt: null,
  hasAddress: false,
  addressAt: null,
  shippedAt: null,
  ...over,
});

function contestState() {
  const state: AdminEntries = { contest: contest(), entries: [entry(1), entry(2, { answer: "vier", valid: false })], shippingEnabled: true, mail: false };
  return {
    state,
    routes: {
      "GET /api/admin/contests": () => ({ contests: [state.contest], shippingEnabled: true, mail: false }),
      "GET /api/admin/contests/1/entries": () => state,
      "POST /api/admin/contests/1/draw": () => {
        state.contest = { ...state.contest, phase: "drawn", drawn: 1, drawnAt: "2026-11-08T10:00:00Z" };
        state.entries[0] = { ...state.entries[0], winner: true, wonAt: "2026-11-08T10:00:00Z" };
        return state;
      },
      "POST /api/admin/contests/1/notify": () => ({ links: [{ entryId: 1, name: "Gast 1", url: "https://liga.example/gewinnspiel/versand#gewinn1", mailed: false }] }),
      "POST /api/admin/contests": () => ({ contests: [state.contest], shippingEnabled: true, mail: false }),
    },
  };
}

test("/admin/gewinnspiele?id= shows the entries, draws after confirming and marks the winner", async () => {
  const { routes } = contestState();
  const calls = fakeAPI(routes);
  const user = userEvent.setup();
  render("/admin/gewinnspiele?id=1");
  expect(await screen.findByRole("heading", { name: "Teilnahmen: Winterlos" })).toBeInTheDocument();
  expect(within(screen.getByText("Gast 2").closest("tr")!).getByText("Falsche Antwort")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Gewinner benachrichtigen" })).toBeDisabled();
  await user.click(screen.getByRole("button", { name: "Gewinner ziehen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Gewinner jetzt ziehen?" }));
  await user.click(dialog.getByRole("button", { name: "Gewinner ziehen" }));
  await vi.waitFor(() => expect(within(screen.getByText("Gast 1").closest("tr")!).getByText("Gewinner")).toBeInTheDocument());
  expect(posts(calls).map((c) => c.url)).toEqual(["/api/admin/contests/1/draw"]);
  expect(screen.getByRole("button", { name: "Gewinner ziehen" })).toBeDisabled();

  await user.click(screen.getByRole("button", { name: "Gewinner benachrichtigen" }));
  const confirm = within(await screen.findByRole("dialog", { name: "Gewinner benachrichtigen" }));
  await user.click(confirm.getByRole("button", { name: "Gewinner benachrichtigen" }));
  const links = within(await screen.findByRole("dialog", { name: "Links für die Gewinner" }));
  expect(links.getByLabelText("Gast 1")).toHaveValue("https://liga.example/gewinnspiel/versand#gewinn1");
  expect(links.getByText("Nicht verschickt")).toBeInTheDocument();
});

test("a new contest sends the Berlin times as the fields hold them", async () => {
  const { routes } = contestState();
  const calls = fakeAPI(routes);
  const user = userEvent.setup();
  render("/admin/gewinnspiele");
  await user.click(await screen.findByRole("button", { name: "Gewinnspiel anlegen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Gewinnspiel anlegen" }));
  await fill(user, dialog.getByLabelText("Titel"), "Frühlingslos");
  expect(dialog.getByLabelText("Adresse")).toHaveValue("fruehlingslos");
  await user.type(dialog.getByLabelText("Beginn"), "2027-03-01T10:00");
  await user.type(dialog.getByLabelText("Ende"), "2027-03-31T20:00");
  await user.click(dialog.getByRole("button", { name: "Anlegen" }));
  await vi.waitFor(() => expect(posts(calls)).toHaveLength(1));
  expect(posts(calls)[0].body).toEqual({
    slug: "fruehlingslos",
    title: "Frühlingslos",
    description: "",
    prize: "",
    question: "",
    correctAnswer: "",
    winners: 1,
    startsAt: "2027-03-01T10:00",
    endsAt: "2027-03-31T20:00",
    published: false,
  });
});

const sponsor = (id: number, name: string): AdminSponsor => ({
  id,
  slug: name.toLowerCase(),
  name,
  tier: "partner",
  tagline: null,
  description: "",
  url: null,
  logoUrl: null,
  active: true,
  position: id,
});

test("/admin/sponsoren moves a sponsor down by sending the new order", async () => {
  const list = [sponsor(1, "Alpha"), sponsor(2, "Beta"), sponsor(3, "Gamma")];
  const calls = fakeAPI({
    "GET /api/admin/sponsors": () => ({ sponsors: list, tiers: ["main", "gold", "silver", "partner"] }),
    "POST /api/admin/sponsors/order": () => ({ sponsors: [list[1], list[0], list[2]], tiers: ["main", "gold", "silver", "partner"] }),
  });
  const user = userEvent.setup();
  render("/admin/sponsoren");
  expect(await screen.findByRole("button", { name: "Alpha nach oben" })).toBeDisabled();
  await user.click(screen.getByRole("button", { name: "Alpha nach unten" }));
  await vi.waitFor(() => expect(posts(calls)).toHaveLength(1));
  expect(posts(calls)[0]).toMatchObject({ url: "/api/admin/sponsors/order", body: { ids: [2, 1, 3] } });
  await vi.waitFor(() => expect(screen.getByRole("button", { name: "Beta nach oben" })).toBeDisabled());
});

const recruit = (): AdminRecruit => ({
  links: [{ id: 1, kind: "judge", label: "Discord", maxUses: 20, uses: 1, createdAt: "2026-11-01T00:00:00Z", expiresAt: "2026-12-01T00:00:00Z", revokedAt: null, usable: true }],
  applications: [
    {
      id: 7,
      kind: "judge",
      name: "Rita",
      email: "rita@example.org",
      discord: "rita_r",
      streamUrl: null,
      message: "Ich judge seit zwei Jahren.",
      linkLabel: "Discord",
      createdAt: "2026-11-05T10:00:00Z",
      status: "open",
      handledAt: null,
      test: {
        id: 3,
        name: "Rita",
        email: "rita@example.org",
        createdAt: "2026-11-05T10:00:00Z",
        expiresAt: "2026-11-19T10:00:00Z",
        submittedAt: "2026-11-05T11:00:00Z",
        score: 6,
        maxScore: 7,
        passPercent: 80,
        passed: true,
        expired: false,
      },
    },
  ],
  mail: false,
});

test("/admin/rekrutierung shows applications with the judge test and invites with a link to pass on", async () => {
  const calls = fakeAPI({
    "GET /api/admin/recruit": recruit,
    "POST /api/admin/recruit/applications/7/invite": () => {
      const r = recruit();
      r.applications[0].status = "invited";
      return { ...r, invite: "https://liga.example/account-signup#einladung", mailed: false };
    },
  });
  const user = userEvent.setup();
  render("/admin/rekrutierung");
  const row = (await screen.findByText("Rita")).closest("tr")!;
  expect(within(row).getByText("6 von 7")).toBeInTheDocument();
  expect(within(row).getByText("Bestanden")).toBeInTheDocument();
  expect(within(row).getByText("Offen")).toBeInTheDocument();
  expect(within(row).getByText(/über Discord/)).toBeInTheDocument();
  expect(within(screen.getByText("1 von 20").closest("tr")!).getByText("Aktiv")).toBeInTheDocument();

  await user.click(within(row).getByRole("button", { name: "Aktionen für Rita" }));
  await user.click(await screen.findByRole("menuitem", { name: "Einladen" }));
  const confirm = within(await screen.findByRole("dialog", { name: "Rita als Judge einladen?" }));
  await user.click(confirm.getByRole("button", { name: "Einladen" }));
  const link = within(await screen.findByRole("dialog", { name: "Einladungslink" }));
  expect(link.getByLabelText("Link")).toHaveValue("https://liga.example/account-signup#einladung");
  expect(posts(calls).map((c) => c.url)).toEqual(["/api/admin/recruit/applications/7/invite"]);
});

test("a new recruit link shows its URL once", async () => {
  const calls = fakeAPI({
    "GET /api/admin/recruit": recruit,
    "POST /api/admin/recruit/links": () => ({ link: recruit().links[0], url: "https://liga.example/r#geheim" }),
  });
  const user = userEvent.setup();
  render("/admin/rekrutierung");
  await user.click(await screen.findByRole("button", { name: "Link anlegen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Rekrutierungslink anlegen" }));
  await fill(user, dialog.getByLabelText("Name des Links"), "Forum");
  await user.click(dialog.getByRole("button", { name: "Anlegen" }));
  const created = within(await screen.findByRole("dialog", { name: "Link angelegt" }));
  expect(created.getByLabelText("Link")).toHaveValue("https://liga.example/r#geheim");
  expect(posts(calls)[0].body).toEqual({ kind: "judge", label: "Forum", maxUses: null, days: 30 });
  await user.click(created.getByRole("button", { name: "Fertig" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(screen.queryByDisplayValue(/geheim/)).not.toBeInTheDocument();
});

test("every new audit action has a German label", () => {
  const actions: Record<string, string> = de.admin.activity.actions;
  for (const a of [
    "set_champs.create",
    "set_champs.update",
    "set_champs.delete",
    "set_champs.points",
    "set_champs.import",
    "contest.create",
    "contest.update",
    "contest.delete",
    "contest.draw",
    "contest.entry_disqualified",
    "contest.entry_requalified",
    "contest.notify",
    "contest.address_viewed",
    "contest.shipped",
    "sponsor.create",
    "sponsor.update",
    "sponsor.delete",
    "sponsor.order",
    "sponsor.logo",
    "sponsor.logo_remove",
    "recruit.link_create",
    "recruit.link_revoke",
    "recruit.apply",
    "recruit.invite",
    "recruit.decline",
    "recruit.delete",
  ]) {
    expect(actions[a], a).toBeTruthy();
  }
});
