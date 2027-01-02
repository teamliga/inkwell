import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import type { Matchday, MatchesResponse, MatchListItem } from "../api/matches";
import { renderWithProviders } from "../test/render";
import Kalender from "./Kalender";

afterEach(() => vi.unstubAllGlobals());

const seasons = [
  { id: 2, name: "Saison 2", current: true },
  { id: 1, name: "Saison 1", current: false },
];

let nextID = 1;
function match(teamA: string, teamB: string, extra: Partial<MatchListItem> = {}): MatchListItem {
  const slug = (n: string) => n.toLowerCase().replace(/\s+/g, "-");
  return {
    id: nextID++,
    teamA,
    teamB,
    division: "1",
    logoA: null,
    logoB: null,
    matchDate: "2026-09-08T20:30",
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
    slugA: slug(teamA),
    slugB: slug(teamB),
    divisionNo: 1,
    stage: "regular",
    matchdayId: 1,
    status: "scheduled",
    scheduledAt: "2026-09-08T18:30:00Z",
    vodUrl: null,
    deciders: 0,
    overtime: 0,
    ...extra,
  };
}

const matchdays: Matchday[] = [
  { id: 1, season: 2, no: 1, dateFrom: "2026-09-07", dateTo: "2026-09-20", setNo: 10 },
  { id: 2, season: 2, no: 2, dateFrom: "2026-09-21", dateTo: "2026-10-04", setNo: 10 },
];

const matches = [
  match("Ink Crows", "Battle Bears", { status: "finished", hasResult: true, winner: "A", winsA: 4, winsB: 2, overtime: 1 }),
  match("Ember Foxes", "Steel Hearts", { divisionNo: 2, division: "2", status: "finished", hasResult: true, winner: "D", winsA: 3, winsB: 3 }),
  match("Battle Bears", "Ember Foxes", { matchdayId: 2, status: "live", isLive: true, winsA: 1, winsB: 2, streamUrl: "https://twitch.example/x" }),
  match("Ink Crows", "Steel Hearts", { matchdayId: 2, status: "pending" }),
  match("Ink Crows", "Ember Foxes", { stage: "final", isPlayoff: true, stageLabel: "Finale", spieltag: "Finale", matchdayId: null }),
];

function response(extra: Partial<MatchesResponse> = {}): MatchesResponse {
  return { matches, generatedAt: 0, season: 2, currentSeason: 2, seasonOptions: seasons, matchdays, ...extra };
}

function stubAPI(routes: Record<string, unknown>) {
  const fetch = vi.fn(async (url: string) => {
    const body = routes[url];
    if (body === undefined) return Response.json({ error: { code: "not_found", message: `no stub for ${url}` } }, { status: 404 });
    return Response.json(body);
  });
  vi.stubGlobal("fetch", fetch);
  return fetch;
}

test("a duel level on tables shows its winner and how it was decided", async () => {
  const duel = match("Ink Crows", "Battle Bears", { status: "finished", hasResult: true, winner: "B", winsA: 2, winsB: 2, decidedBy: "games" });
  stubAPI({ "/api/public/matches?season=current": response({ matches: [duel] }) });
  renderWithProviders(<Kalender />, { route: "/kalender" });
  const card = await screen.findByRole("link", { name: "Ink Crows gegen Battle Bears" });
  expect(card).toHaveTextContent("2:2nach Spielen");
  expect(within(card).getByText("Battle Bears")).toHaveClass("font-semibold");
  expect(within(card).getByText("Ink Crows")).not.toHaveClass("font-semibold");
});

test("a Season 4 calendar speaks of Liga 1 and Liga 2", async () => {
  stubAPI({
    "/api/public/matches?season=current": response({
      matches: matches.map((m) => ({ ...m, dach2027: true })),
      seasonOptions: seasons.map((s) => ({ ...s, dach2027: s.id === 2 })),
    }),
  });
  renderWithProviders(<Kalender />, { route: "/kalender" });
  expect((await screen.findAllByRole("link", { name: "Ink Crows gegen Battle Bears" }))[0]).toHaveTextContent("Liga 1");
  await userEvent.click(screen.getByLabelText("Liga"));
  expect((await screen.findAllByRole("option")).map((o) => o.textContent)).toEqual(["Alle Ligen", "Liga 1", "Liga 2"]);
});

test("groups the season's matches by matchday, then the playoffs", async () => {
  stubAPI({ "/api/public/matches?season=current": response() });
  renderWithProviders(<Kalender />, { route: "/kalender" });
  const md1 = await screen.findByRole("region", { name: "Spieltag 1" });
  expect(md1).toHaveTextContent("Mo., 07.09. – So., 20.09.2026");
  expect(md1).toHaveTextContent("Set 10");
  const crows = within(md1).getByRole("link", { name: "Ink Crows gegen Battle Bears" });
  expect(crows).toHaveAttribute("href", `/match/${matches[0].id}`);
  expect(crows).toHaveTextContent("4:2");
  expect(crows).toHaveTextContent("OT");
  expect(within(crows).getByText("Ink Crows")).toHaveClass("font-semibold");

  const md2 = screen.getByRole("region", { name: "Spieltag 2" });
  const live = within(md2).getByRole("link", { name: "Battle Bears gegen Ember Foxes" });
  expect(live).toHaveTextContent("LIVE");
  expect(live).toHaveTextContent("1:2");
  expect(within(md2).getByRole("link", { name: "Ink Crows gegen Steel Hearts" })).toHaveTextContent(/Ergebnis ausstehend.*–/);
  expect(screen.getByRole("region", { name: "Playoffs" })).toHaveTextContent("Finale");
  expect(screen.getByRole("link", { name: /Kalender abonnieren/ })).toHaveAttribute("href", "/calendar.ics");
});

test("filters by team and offers that team's calendar", async () => {
  stubAPI({ "/api/public/matches?season=current": response() });
  renderWithProviders(<Kalender />, { route: "/kalender?team=steel-hearts" });
  await screen.findByRole("region", { name: "Spieltag 1" });
  expect(screen.getAllByRole("link", { name: /gegen/ })).toHaveLength(2);
  expect(screen.queryByRole("region", { name: "Playoffs" })).not.toBeInTheDocument();
  expect(screen.getByRole("combobox", { name: "Team" })).toHaveTextContent("Steel Hearts");
  expect(screen.getByRole("link", { name: /Steel Hearts abonnieren/ })).toHaveAttribute("href", "/calendar.ics?team=steel-hearts");
});

test("filters by division and resets an empty selection", async () => {
  stubAPI({ "/api/public/matches?season=current": response() });
  renderWithProviders(<Kalender />, { route: "/kalender?division=2" });
  const md1 = await screen.findByRole("region", { name: "Spieltag 1" });
  expect(within(md1).getAllByRole("link")).toHaveLength(1);
  expect(md1).toHaveTextContent("Ember Foxes");
});

test("says so when a filter leaves nothing, and resets it", async () => {
  stubAPI({ "/api/public/matches?season=current": response({ matches: matches.slice(0, 1) }) });
  renderWithProviders(<Kalender />, { route: "/kalender?division=2" });
  expect(await screen.findByText("Keine Matches für diese Auswahl.")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Filter zurücksetzen" }));
  expect(await screen.findByRole("region", { name: "Spieltag 1" })).toBeInTheDocument();
});

test("loads another season from the URL", async () => {
  const fetch = stubAPI({ "/api/public/matches?season=1": response({ season: 1, matches: matches.slice(0, 1) }) });
  renderWithProviders(<Kalender />, { route: "/kalender?saison=1" });
  await screen.findByRole("region", { name: "Spieltag 1" });
  expect(screen.getByRole("combobox", { name: "Saison" })).toHaveTextContent("Saison 1");
  expect(fetch).toHaveBeenCalledWith("/api/public/matches?season=1", expect.anything());
});

test("tells no season apart from no matches", async () => {
  stubAPI({ "/api/public/matches?season=current": response({ season: null, matches: [], matchdays: [], seasonOptions: [] }) });
  const { unmount } = renderWithProviders(<Kalender />);
  expect(await screen.findByText("Noch keine Saison angelegt.")).toBeInTheDocument();
  unmount();
  stubAPI({ "/api/public/matches?season=current": response({ matches: [] }) });
  renderWithProviders(<Kalender />);
  expect(await screen.findByText("Noch keine Matches angesetzt.")).toBeInTheDocument();
});

test("lists the other entries that haven't ended, linking inside the site", async () => {
  stubAPI({
    "/api/public/matches?season=current": response(),
    "/api/public/calendar-events": {
      generatedAt: 0,
      events: [
        { date: "2026-09-07", endDate: "2026-09-20", type: "matchday", season: 2, spieltag: 1, title: "Spieltag 1", id: null, location: null, url: null },
        { date: "2020-01-01", endDate: null, type: "external", season: null, spieltag: null, title: "Längst vorbei", id: 1, location: null, url: null },
        { date: "2099-03-06", endDate: "2099-03-07", type: "community", season: null, spieltag: null, title: "Frühjahrs-Challenge", id: 2, location: "Drachenhort, Leipzig", url: "/news" },
      ],
    },
  });
  renderWithProviders(<Kalender />, { route: "/kalender" });
  const entries = within(await screen.findByRole("region", { name: "Weitere Termine" }));
  const item = entries.getByText("Frühjahrs-Challenge").closest("li")!;
  expect(item).toHaveTextContent("Drachenhort, Leipzig");
  expect(item).toHaveTextContent("Community");
  expect(within(item).getByRole("link", { name: "Mehr dazu" })).toHaveAttribute("href", "/news");
  expect(entries.queryByText("Längst vorbei")).not.toBeInTheDocument();
  expect(entries.queryByText("Spieltag 1")).not.toBeInTheDocument();
});
