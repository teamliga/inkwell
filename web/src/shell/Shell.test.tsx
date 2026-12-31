import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useLocation } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import type { Account } from "../api/auth";
import { matchesPollInterval, type MatchesResponse, type MatchListItem } from "../api/matches";
import type { PlayersResponse } from "../api/players";
import type { TeamListItem } from "../api/teams";
import App from "../App";
import { fullSite, stubAPI } from "../test/stubAPI";
import { renderWithProviders } from "../test/render";

afterEach(() => {
  vi.unstubAllGlobals();
  localStorage.clear();
});

function team(name: string, slug: string): TeamListItem {
  return {
    id: slug.length,
    name,
    short: null,
    division: "1",
    logoSlug: null,
    logoScale: 1,
    active: 1,
    sortOrder: 0,
    slug,
    divisionNo: 1,
    isQualifier: false,
    founded: null,
    players: 4,
  };
}

const teams = [team("Tintenfische Köln", "tintenfische-koeln"), team("Ember Foxes", "ember-foxes")];

const players: PlayersResponse = {
  season: 2,
  currentSeason: 2,
  seasonOptions: [],
  generatedAt: 0,
  players: [
    {
      slug: "zoe-weiss",
      name: "Zoë Weiß",
      role: null,
      imageUrl: null,
      nickname: null,
      rosterRole: "player",
      team: { name: "Ember Foxes", short: null, logoSlug: null, slug: "ember-foxes", division: "1", divisionNo: 1 },
    },
  ],
};

function match(id: number, extra: Partial<MatchListItem> = {}): MatchListItem {
  return {
    id,
    teamA: "Tintenfische Köln",
    teamB: "Ember Foxes",
    division: "1",
    logoA: null,
    logoB: null,
    matchDate: null,
    published: true,
    spieltag: "1",
    isPlayoff: false,
    stageLabel: null,
    streamUrl: null,
    isLive: false,
    featured: false,
    winner: null,
    winsA: 0,
    winsB: 0,
    hasResult: false,
    season: 2,
    slugA: "tintenfische-koeln",
    slugB: "ember-foxes",
    divisionNo: 1,
    stage: "regular",
    matchdayId: 1,
    status: "scheduled",
    scheduledAt: null,
    vodUrl: null,
    deciders: 0,
    overtime: 0,
    ...extra,
  };
}

function matches(list: MatchListItem[]): MatchesResponse {
  return { matches: list, generatedAt: 0, season: 2, currentSeason: 2, seasonOptions: [], matchdays: [] };
}

const admin: Account = { id: 1, email: "kim@example.org", name: "Kim", roles: ["admin"] };

function Where() {
  const { pathname } = useLocation();
  return <p data-testid="where">{pathname}</p>;
}

function renderApp(route = "/") {
  return renderWithProviders(
    <>
      <Where />
      <App />
    </>,
    { route },
  );
}

test("the header groups the pages into sections", async () => {
  stubAPI({});
  const user = userEvent.setup();
  renderApp();
  const nav = screen.getByRole("navigation", { name: "Hauptnavigation" });
  expect(within(nav).getByRole("link", { name: "News" })).toHaveAttribute("href", "/news");
  expect(within(nav).getByRole("button", { name: "Decks & Statistik" })).toBeInTheDocument();
  await user.click(within(nav).getByRole("button", { name: "Liga" }));
  const links: [string, string][] = [
    ["Tabelle", "/tabelle"],
    ["Kalender", "/kalender"],
    ["Teams", "/teamuebersicht"],
    ["Spieler", "/players"],
    ["Rückblick", "/rueckblick"],
  ];
  for (const [name, href] of links) {
    expect(await within(nav).findByRole("link", { name: new RegExp(`^${name}`) })).toHaveAttribute("href", href);
  }
  expect(within(nav).getByRole("link", { name: /^Tabelle/ })).toHaveTextContent(/Tabelle.+/);
});

test("optional areas and empty pages stay out of the menus and the footer until they have content", async () => {
  stubAPI({ "/api/public/site": { pages: [], areas: {} } });
  const user = userEvent.setup();
  renderApp();
  const nav = screen.getByRole("navigation", { name: "Hauptnavigation" });
  expect(within(nav).queryByRole("button", { name: "Turniere" })).not.toBeInTheDocument();
  await user.click(within(nav).getByRole("button", { name: "Liga" }));
  expect(await within(nav).findByRole("link", { name: /^Mitmachen/ })).toBeInTheDocument();
  expect(within(nav).queryByRole("link", { name: /^Regelwerk/ })).not.toBeInTheDocument();
  expect(within(nav).queryByRole("link", { name: /^Gewinnspiel/ })).not.toBeInTheDocument();
  const footer = screen.getByRole("navigation", { name: "Infoseiten" });
  expect(within(footer).queryByRole("link", { name: "Sponsoren" })).not.toBeInTheDocument();
  expect(within(footer).queryByRole("link", { name: "Impressum" })).not.toBeInTheDocument();
  expect(within(footer).getByRole("link", { name: "Quellcode" })).toHaveAttribute("href", "https://github.com/teamliga/inkwell");
});

test("an area with content gets its links", async () => {
  stubAPI({ "/api/public/site": { pages: ["regelwerk", "impressum"], areas: { sponsors: true, contests: true, setChamps: true } } });
  const user = userEvent.setup();
  renderApp();
  const footer = screen.getByRole("navigation", { name: "Infoseiten" });
  expect(await within(footer).findByRole("link", { name: "Sponsoren" })).toHaveAttribute("href", "/sponsoren");
  expect(within(footer).getByRole("link", { name: "Impressum" })).toHaveAttribute("href", "/impressum");
  const nav = screen.getByRole("navigation", { name: "Hauptnavigation" });
  await user.click(within(nav).getByRole("button", { name: "Liga" }));
  expect(await within(nav).findByRole("link", { name: /^Regelwerk/ })).toHaveAttribute("href", "/regelwerk");
  expect(within(nav).getByRole("link", { name: /^Gewinnspiel/ })).toHaveAttribute("href", "/gewinnspiel");
  expect(within(nav).getByRole("button", { name: "Turniere" })).toBeInTheDocument();
});

test("the Community area is gone: no menu for it, and its old addresses are the 404 page", async () => {
  stubAPI({ "/api/public/site": { ...fullSite, areas: { ...fullSite.areas, community: true } } });
  const user = userEvent.setup();
  renderApp("/community/stores");
  expect(screen.getByRole("heading", { level: 1, name: "Seite nicht gefunden" })).toBeInTheDocument();
  const nav = screen.getByRole("navigation", { name: "Hauptnavigation" });
  expect(await within(nav).findByRole("button", { name: "Turniere" })).toBeInTheDocument();
  expect(within(nav).queryByRole("button", { name: "Community" })).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Mehr" }));
  const sheet = within(await screen.findByRole("dialog", { name: "Mehr" }));
  expect(sheet.getByRole("link", { name: "Streamer-Team" })).toHaveAttribute("href", "/streamer-team");
  expect(sheet.queryByText(/Community|Läden/)).not.toBeInTheDocument();
});

test("a detail page marks its section as current", () => {
  stubAPI({});
  renderApp("/team/x");
  const nav = screen.getByRole("navigation", { name: "Hauptnavigation" });
  expect(within(nav).getByRole("button", { name: "Liga" })).toHaveAttribute("aria-current", "true");
  expect(within(nav).getByRole("button", { name: "Decks & Statistik" })).not.toHaveAttribute("aria-current");
});

test("Ctrl+K opens the command palette, which finds a team and goes there", async () => {
  stubAPI({ "/api/teams": teams, "/api/players/index": players });
  const user = userEvent.setup();
  renderApp();
  await user.keyboard("{Control>}k{/Control}");
  const dialog = await screen.findByRole("dialog");
  const input = within(dialog).getByRole("combobox");
  expect(input).toHaveFocus();
  await user.type(input, "tintenfische");
  expect(await within(dialog).findByRole("option", { name: /Tintenfische Köln/ })).toBeInTheDocument();
  await user.type(input, "{ArrowDown}{Enter}");
  expect(screen.getByTestId("where")).toHaveTextContent("/team/tintenfische-koeln");
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
});

test("the palette matches without case or accents and opens from the search button", async () => {
  stubAPI({ "/api/teams": teams, "/api/players/index": players });
  const user = userEvent.setup();
  renderApp();
  await user.click(screen.getByRole("button", { name: "Suchen …" }));
  const dialog = await screen.findByRole("dialog");
  await user.type(within(dialog).getByRole("combobox"), "zoe weiss");
  expect(await within(dialog).findByRole("option", { name: /Zoë Weiß/ })).toBeInTheDocument();
  await user.keyboard("{Escape}");
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
});

test("> lists only actions, and only for an account with a role", async () => {
  stubAPI({ "/api/teams": teams, "/api/players/index": players, "/api/auth/me": { account: admin } });
  const user = userEvent.setup();
  const { unmount } = renderApp();
  await screen.findByRole("button", { name: "Konto: Kim" });
  await user.keyboard("{Control>}k{/Control}");
  let dialog = await screen.findByRole("dialog");
  await user.type(within(dialog).getByRole("combobox"), ">");
  expect(await within(dialog).findByRole("option", { name: "Ergebnis eintragen" })).toBeInTheDocument();
  const options = within(dialog).getAllByRole("option");
  expect(options.map((o) => o.textContent)).toEqual([
    "Ergebnis eintragen",
    "Spielplan bearbeiten",
    "Teams verwalten",
    "Spieler verwalten",
    "Konten verwalten",
  ]);
  unmount();

  stubAPI({ "/api/teams": teams, "/api/players/index": players, "/api/auth/me": { account: null } });
  renderApp();
  await user.keyboard("{Control>}k{/Control}");
  dialog = await screen.findByRole("dialog");
  await user.type(within(dialog).getByRole("combobox"), ">");
  expect(within(dialog).queryByRole("option")).not.toBeInTheDocument();
});

test("a visitor finds the login in the header, an account its menu", async () => {
  stubAPI({ "/api/teams": teams, "/api/players/index": players, "/api/auth/me": { account: null } });
  const { unmount } = renderApp();
  const login = await within(screen.getByRole("banner")).findByRole("link", { name: "Anmelden" });
  expect(login).toHaveAttribute("href", "/login");
  unmount();

  stubAPI({ "/api/teams": teams, "/api/players/index": players, "/api/auth/me": { account: admin } });
  renderApp();
  const header = screen.getByRole("banner");
  expect(await within(header).findByRole("button", { name: "Konto: Kim" })).toBeInTheDocument();
  expect(within(header).queryByRole("link", { name: "Anmelden" })).not.toBeInTheDocument();
});

test("a live match gets a banner on public pages, not in the admin", async () => {
  stubAPI({
    "/api/public/matches?season=current": matches([match(7, { isLive: true, status: "live", winsA: 2, winsB: 1 })]),
    "/api/auth/me": { account: admin },
  });
  const { unmount } = renderApp("/news");
  const banner = await screen.findByRole("link", { name: /^LIVE/ });
  expect(banner).toHaveAttribute("href", "/match/7");
  expect(banner).toHaveTextContent("Tintenfische Köln 2:1 Ember Foxes");
  unmount();

  renderApp("/admin");
  expect(await screen.findByRole("heading", { level: 1, name: "Übersicht" })).toBeInTheDocument();
  expect(screen.queryByRole("link", { name: /^LIVE/ })).not.toBeInTheDocument();
});

test("several live matches are counted", async () => {
  stubAPI({
    "/api/public/matches?season=current": matches([
      match(7, { isLive: true, status: "live" }),
      match(8, { isLive: true, status: "live" }),
    ]),
  });
  renderApp("/news");
  expect(await screen.findByRole("link", { name: /2 Matches live/ })).toHaveAttribute("href", "/match/7");
});

test("the visitor's team gets a header shortcut and a phone tab", async () => {
  localStorage.setItem("inkwell.myTeam", "tintenfische-koeln");
  stubAPI({ "/api/teams": teams });
  renderApp("/news");
  const header = screen.getByRole("banner");
  expect(await within(header).findByRole("link", { name: /^Mein Team/ })).toHaveAttribute("href", "/team/tintenfische-koeln");
  expect(within(header).getByRole("link", { name: /^Mein Team/ })).toHaveTextContent("Tintenfische Köln");
  const tabs = within(screen.getByRole("navigation", { name: "Schnellzugriff" }));
  const items = tabs.getAllByRole("link");
  expect(items.map((l) => l.getAttribute("href"))).toEqual(["/", "/tabelle", "/kalender", "/team/tintenfische-koeln"]);
  expect(items[3]).toHaveAccessibleName("Mein Team");
});

test("without a team the phone tab leads to all teams", () => {
  stubAPI({});
  renderApp("/news");
  const tabs = within(screen.getByRole("navigation", { name: "Schnellzugriff" }));
  expect(tabs.getAllByRole("link")[3]).toHaveAttribute("href", "/teamuebersicht");
  expect(screen.queryByRole("link", { name: /^Mein Team/ })).not.toBeInTheDocument();
});

test("the skip link is the first focusable element", async () => {
  stubAPI({});
  const user = userEvent.setup();
  renderApp("/news");
  await user.tab();
  const skip = screen.getByRole("link", { name: "Zum Inhalt springen" });
  expect(skip).toHaveFocus();
  expect(skip).toHaveAttribute("href", "#main");
});

test("the phone tab falls back to all teams when the stored team is unknown", async () => {
  localStorage.setItem("inkwell.myTeam", "aufgeloest");
  stubAPI({ "/api/teams": teams });
  renderApp("/news");
  const tabs = within(screen.getByRole("navigation", { name: "Schnellzugriff" }));
  await vi.waitFor(() => expect(tabs.getAllByRole("link")[3]).toHaveAttribute("href", "/teamuebersicht"));
  expect(screen.queryByRole("link", { name: /^Mein Team/ })).not.toBeInTheDocument();
});

test("the match list polls on a match day and while a match is live, not otherwise", () => {
  const now = new Date("2026-11-08T12:00:00Z");
  expect(matchesPollInterval(matches([match(1, { scheduledAt: "2026-11-08T19:00:00Z" })]), now)).toBe(60_000);
  expect(matchesPollInterval(matches([match(1, { isLive: true, status: "live" })]), now)).toBe(60_000);
  expect(matchesPollInterval(matches([match(1, { scheduledAt: "2026-11-09T19:00:00Z" })]), now)).toBe(false);
  expect(matchesPollInterval(matches([match(1, { scheduledAt: "2026-11-08T10:00:00Z", status: "finished" })]), now)).toBe(false);
  expect(matchesPollInterval(undefined, now)).toBe(false);
});
