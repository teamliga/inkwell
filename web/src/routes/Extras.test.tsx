import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import App from "../App";
import type { SetChampsEvent, SetChampsEvents, SetChampsRanking } from "../api/setChamps";
import type { Sponsor } from "../api/sponsors";
import { renderWithProviders } from "../test/render";
import { fullSite, stubAPI } from "../test/stubAPI";

afterEach(() => vi.unstubAllGlobals());

const render = (route: string) => renderWithProviders(<App />, { route });

type Call = { method: string; url: string; body: unknown };

// fakeAPI answers by method and URL; a handler may return [status, body].
function fakeAPI(routes: Record<string, (body: unknown) => unknown>) {
  const calls: Call[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
      calls.push({ method, url, body });
      const handler = routes[`${method} ${url}`];
      if (!handler) return Response.json({ error: { code: "not_found", message: "Gibt es nicht" } }, { status: 404 });
      const out = handler(body);
      if (Array.isArray(out)) return Response.json(out[1], { status: out[0] as number });
      return Response.json(out);
    }),
  );
  return calls;
}

const event = (id: number, over: Partial<SetChampsEvent> = {}): SetChampsEvent => ({
  id,
  setNumber: 10,
  name: `Set Champs ${id}`,
  storeName: "Spielwiese",
  city: "Köln",
  country: "DE",
  region: null,
  eventDate: "2026-10-10",
  playerCount: 24,
  topCutSize: 8,
  eventUrl: null,
  winnerName: "Ada Sieg",
  winnerGamertag: "ada",
  sourceId: null,
  top8: [
    { place: 1, playerName: "Ada Sieg", gamertag: "ada", wins: 6, losses: 1, draws: 0 },
    { place: 2, playerName: "Bo Zwei", gamertag: null, wins: 5, losses: 2, draws: 0 },
  ],
  ...over,
});

const events: SetChampsEvents = {
  events: [
    event(3, { name: "Winterpokal", eventDate: "2027-01-10", top8: [], winnerName: null, winnerGamertag: null }),
    event(2, { name: "Kartenhaus Cup", storeName: "Kartenhaus", city: "Bonn", top8: [{ place: 1, playerName: "Cleo Karte", gamertag: null, wins: 4, losses: 0, draws: 0 }] }),
    event(1, { setNumber: 9, name: "Altmeister" }),
  ],
  sets: [10, 9],
  generatedAt: 0,
};

const ranking = (set: number | null): SetChampsRanking => ({
  players: [
    { playerId: null, key: "tag:ada", name: "Ada Sieg", gamertag: "ada", events: 2, top8: 2, wins: 12, bestPlace: 1, profilePic: null, points: 20, rank: 1 },
    { playerId: null, key: "name:bo zwei", name: "Bo Zwei", gamertag: null, events: 1, top8: 1, wins: 5, bestPlace: 2, profilePic: null, points: 7, rank: 2 },
  ],
  sets: [10, 9],
  totalEvents: 3,
  uniquePlayers: 2,
  totalParticipations: 3,
  eventsInFilter: set ? 1 : 2,
  generatedAt: 0,
  set,
  points: [10, 7, 5, 5, 3, 3, 3, 3],
});

test("/set-champs/ergebnisse shows decided events with their top 8 and searches players", async () => {
  stubAPI({ "/api/set-champs/events": events, "/api/public/site": fullSite });
  const user = userEvent.setup();
  render("/set-champs/ergebnisse");
  expect(await screen.findByRole("heading", { level: 1, name: "Set Champs: Ergebnisse" })).toBeInTheDocument();
  expect(await screen.findByText("Kartenhaus Cup")).toBeInTheDocument();
  expect(screen.getByText("Altmeister")).toBeInTheDocument();
  expect(screen.queryByText("Winterpokal")).not.toBeInTheDocument();
  await user.type(screen.getByRole("searchbox", { name: "Suchen" }), "cleo");
  expect(screen.getByText("Kartenhaus Cup")).toBeInTheDocument();
  expect(screen.queryByText("Altmeister")).not.toBeInTheDocument();
});

test("/set-champs/rangliste asks for the set in ?set= and lists points per player", async () => {
  const fetch = stubAPI({ "/api/set-champs/ranking?set=10": ranking(10), "/api/public/site": fullSite });
  render("/set-champs/rangliste?set=10");
  const ada = (await screen.findByText("Ada Sieg")).closest("tr")!;
  expect(within(ada).getAllByRole("cell")[0]).toHaveTextContent("1.");
  expect(within(ada).getByText("20")).toBeInTheDocument();
  expect(screen.getByText(/Punkte je Platz: 1\. 10 · 2\. 7/)).toBeInTheDocument();
  expect(screen.getByText(/1 Event$/)).toBeInTheDocument();
  expect(fetch.mock.calls.map((c) => c[0])).toContain("/api/set-champs/ranking?set=10");
});

const sponsor = (slug: string, over: Partial<Sponsor> = {}): Sponsor => ({
  slug,
  name: slug,
  tier: "partner",
  tagline: null,
  description: "",
  url: null,
  logoUrl: null,
  ...over,
});

test("/sponsoren shows the intro page and the sponsors by tier", async () => {
  stubAPI({
    "/api/public/sponsors": {
      sponsors: [sponsor("spielwiese", { name: "Spielwiese", tier: "main", tagline: "Wo die Liga spielt" }), sponsor("wuerfelturm", { name: "Würfelturm" })],
    },
    "/api/public/page/sponsoren": { slug: "sponsoren", title: "Sponsoren", body: "Danke an alle, die uns **unterstützen**." },
  });
  render("/sponsoren");
  expect(await screen.findByText("unterstützen")).toBeInTheDocument();
  const main = screen.getByRole("region", { name: "Hauptsponsoren" });
  expect(within(main).getByRole("link", { name: "Mehr über Spielwiese" })).toHaveAttribute("href", "/sponsoren/spielwiese");
  expect(within(main).getByText("Wo die Liga spielt")).toBeInTheDocument();
  expect(within(screen.getByRole("region", { name: "Partner" })).getByText("Würfelturm")).toBeInTheDocument();
  expect(screen.queryByRole("region", { name: "Gold-Sponsoren" })).not.toBeInTheDocument();
});

test("/sponsoren/:slug shows the sponsor and its https link; an unknown one is not found", async () => {
  stubAPI({ "/api/public/sponsors/spielwiese": sponsor("spielwiese", { name: "Spielwiese", tier: "gold", url: "https://spielwiese.example", description: "Seit 2019." }) });
  render("/sponsoren/spielwiese");
  expect(await screen.findByRole("heading", { level: 1, name: "Spielwiese" })).toBeInTheDocument();
  expect(screen.getByText("Gold")).toBeInTheDocument();
  expect(screen.getByRole("link", { name: /Zur Website/ })).toHaveAttribute("href", "https://spielwiese.example");
});

test("an unknown sponsor is not found", async () => {
  stubAPI({});
  render("/sponsoren/gibtsnicht");
  expect(await screen.findByRole("heading", { level: 1, name: "Diesen Sponsor gibt es hier nicht." })).toBeInTheDocument();
});

test("a judge recruit link takes the application and leads on to the judge test", async () => {
  const calls = fakeAPI({
    "POST /api/recruit": () => ({ kind: "judge", label: "Discord", expiresAt: "2026-12-01T00:00:00Z" }),
    "POST /api/recruit/judge": () => ({ ok: true, testToken: "test123" }),
  });
  const user = userEvent.setup();
  render("/r#werben");
  expect(await screen.findByRole("heading", { level: 1, name: "Werde Judge in der Liga" })).toBeInTheDocument();
  expect(screen.queryByLabelText("Dein Kanal (optional)")).not.toBeInTheDocument();
  await user.type(screen.getByLabelText("Name oder Nickname"), "Rita");
  await user.type(screen.getByLabelText("E-Mail-Adresse"), "rita@example.org");
  await user.type(screen.getByLabelText("Discord-Name"), "rita_r");
  await user.click(screen.getByRole("button", { name: "Bewerbung abschicken" }));
  expect(await screen.findByRole("heading", { name: "Danke für deine Bewerbung!" })).toBeInTheDocument();
  expect(screen.getByRole("link", { name: /Judge-Test/ })).toHaveAttribute("href", "/judge-test#test123");
  expect(calls.find((c) => c.url === "/api/recruit/judge")?.body).toEqual({
    token: "werben",
    name: "Rita",
    email: "rita@example.org",
    discordUsername: "rita_r",
    streamUrl: "",
    message: "",
    website: "",
  });
});

test("/r without a valid token says so", async () => {
  fakeAPI({ "POST /api/recruit": () => [404, { error: { code: "not_found", message: "Gibt es nicht" } }] });
  render("/r#alt");
  expect(await screen.findByRole("heading", { level: 1, name: "Dieser Link gilt nicht (mehr)." })).toBeInTheDocument();
});

test("the Set Champs pages are the 404 page while the server has the area off", async () => {
  for (const site of [{ ...fullSite, features: { setChamps: false } }, { pages: [], areas: {} }]) {
    const fetch = stubAPI({ "/api/set-champs/events": events, "/api/set-champs/ranking": ranking(null), "/api/public/site": site });
    for (const path of ["/set-champs", "/set-champs/ergebnisse", "/set-champs/rangliste"]) {
      const { unmount } = render(path);
      expect(await screen.findByRole("heading", { level: 1, name: "Seite nicht gefunden" })).toBeInTheDocument();
      unmount();
    }
    expect(fetch.mock.calls.some((c) => String(c[0]).startsWith("/api/set-champs"))).toBe(false);
  }
});

test("without an answer about the site, a Set Champs page shows its own error instead of a 404", async () => {
  stubAPI({});
  render("/set-champs/ergebnisse");
  expect(await screen.findByRole("heading", { level: 1, name: "Set Champs: Ergebnisse" }, { timeout: 5000 })).toBeInTheDocument();
  expect(screen.queryByText("Seite nicht gefunden")).not.toBeInTheDocument();
});

test("the nav has Turniere with the Set Champs pages, and the footer links Sponsoren", async () => {
  stubAPI({ "/api/set-champs/events": events, "/api/set-champs/ranking": ranking(null), "/api/public/site": fullSite });
  render("/set-champs");
  expect(await screen.findByRole("heading", { level: 1, name: "Set Champs" })).toBeInTheDocument();
  expect((await screen.findAllByRole("link", { name: "Sponsoren" }))[0]).toHaveAttribute("href", "/sponsoren");
  expect(screen.getAllByText("Turniere").length).toBeGreaterThan(0);
});
