import { screen, within } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { useLocation } from "react-router";
import type { NewsResponse, RecapResponse } from "../api/content";
import type { MatchListItem } from "../api/matches";
import { renderWithProviders } from "../test/render";
import { stubAPI } from "../test/stubAPI";
import ContentPage from "./ContentPage";
import Home, { headlineMatches } from "./Home";
import News from "./News";
import Rueckblick from "./Rueckblick";

afterEach(() => vi.unstubAllGlobals());

function Search() {
  return <span data-testid="search">{useLocation().search}</span>;
}

const seasons = [
  { id: 2, name: "Saison 2", current: true },
  { id: 1, name: "Saison 1", current: false },
];

const news: NewsResponse = {
  season: 2,
  currentSeason: 2,
  seasonOptions: seasons,
  generatedAt: 0,
  posts: [
    { id: 3, slug: "oben", title: "Willkommen", body: "Hallo **Liga**", season: null, publishedAt: "2026-09-01T08:00:00Z", pinned: true },
  ],
  items: [
    {
      spieltag: "2",
      dateFrom: "2026-09-21",
      dateTo: "2026-10-04",
      headline: "Spieltag 2: Night Owls gewinnt 4:0 gegen Playing Ducks",
      intro: "Vom 2. Spieltag sind 2 von 3 Matches gespielt, in Division 1 und 2.",
      matches: [
        { teamA: "Ink Crows", teamB: "Battle Bears", winner: "D", winsA: 3, winsB: 3, division: "1", matchDate: "2026-09-22T20:00", id: 11, slugA: "crows", slugB: "bears", logoA: null, logoB: null, divisionNo: 1, overtime: 0, awarded: false },
        { teamA: "Playing Ducks", teamB: "Night Owls", winner: "B", winsA: 0, winsB: 4, division: "2", matchDate: "2026-09-23T20:00", id: 12, slugA: "ducks", slugB: "owls", logoA: null, logoB: null, divisionNo: 2, overtime: 1, awarded: false },
      ],
      matchdayId: 5,
      matchdayNo: 2,
      setNo: 10,
      headlineMatchId: 12,
      draws: 1,
      scheduled: 3,
    },
  ],
};

test("news shows posts and matchday recaps", async () => {
  stubAPI({ "/api/public/news": news });
  renderWithProviders(<News />, { route: "/news" });
  const post = await screen.findByRole("article", { name: "Willkommen" });
  expect(within(post).getByText("Angeheftet")).toBeInTheDocument();
  expect(within(post).getByText("Liga").tagName).toBe("STRONG");
  expect(within(post).getByText("Veröffentlicht am 1. September 2026")).toBeInTheDocument();

  const recap = screen.getByRole("article", { name: "Spieltag 2: Night Owls gewinnt 4:0 gegen Playing Ducks" });
  expect(within(recap).getByText("2 von 3 Matches gespielt")).toBeInTheDocument();
  expect(within(recap).getByText("1 Unentschieden")).toBeInTheDocument();
  const div2 = within(recap).getByRole("region", { name: "Division 2" });
  expect(within(div2).getByRole("link", { name: "Playing Ducks 0:4 Night Owls" })).toHaveAttribute("href", "/match/12");
});

test("the news season comes from the URL", async () => {
  const fetch = stubAPI({ "/api/public/news?season=1": { ...news, season: 1, items: [], posts: [] } });
  renderWithProviders(
    <>
      <News />
      <Search />
    </>,
    { route: "/news?saison=1" },
  );
  expect(await screen.findByText("Für diese Saison gibt es noch keine News.")).toBeInTheDocument();
  expect(fetch).toHaveBeenCalledWith("/api/public/news?season=1", expect.anything());
  expect(screen.getByRole("combobox", { name: "Saison" })).toHaveTextContent("Saison 1");
  expect(screen.getByTestId("search")).toHaveTextContent("?saison=1");
});

function match(id: number, status: MatchListItem["status"], scheduledAt: string | null, extra: Partial<MatchListItem> = {}): MatchListItem {
  return {
    id, teamA: "Ink Crows", teamB: "Battle Bears", division: "1", logoA: null, logoB: null, matchDate: null, published: status === "finished",
    spieltag: "1", isPlayoff: false, stageLabel: null, streamUrl: null, isLive: status === "live", featured: false, winner: "A", winsA: 4, winsB: 2,
    hasResult: status === "finished", season: 2, slugA: "crows", slugB: "bears", divisionNo: 1, stage: "regular", matchdayId: 1,
    status, scheduledAt, vodUrl: null, deciders: 0, overtime: 0, ...extra,
  };
}

const recap: RecapResponse = {
  season: 1,
  seasonName: "Saison 1",
  format: "legacy",
  currentSeason: 2,
  isCurrent: false,
  complete: true,
  divisions: [
    {
      division: "Division 1",
      divisionNo: 1,
      hasPlayoffs: true,
      leader: { rank: 1, team: "Night Owls", slug: "owls", points: 20, logoSlug: null, wins: 6, draws: 2, losses: 1, gameWins: 35, gameLosses: 19 },
      champion: { team: "Ink Crows", slug: "crows", logoSlug: null },
      runnerUp: { team: "Night Owls", slug: "owls", logoSlug: null },
      third: { team: "Battle Bears", slug: "bears", logoSlug: null },
      topPlayers: [
        { playerId: 1, name: "Zoe Weiß", teamName: "Ink Crows", slug: "zoe", division: "Division 1", imageUrl: null, elo: 1283, games: 6, wins: 6, losses: 0, peak: 1283, logoSlug: null, rank: 1, draws: 0, teamSlug: "crows", divisionNo: 1 },
      ],
    },
    { division: "Division 2", divisionNo: 2, hasPlayoffs: true, leader: null, champion: null, runnerUp: null, third: null, topPlayers: [] },
  ],
  totals: { matches: 100, scheduled: 100, games: 586, overtimeGames: 35, overtimePercent: 6, drawnGames: 16, deciders: 6, players: 113, timedDraws: 0 },
  inks: {
    mostPlayed: { combo: "emerald_sapphire", label: "Emerald / Sapphire", decks: 55, games: 109, wins: 48, losses: 57, draws: 4, winrate: 44.04, inks: ["Emerald", "Sapphire"] },
    best: { combo: "amber_emerald", label: "Amber / Emerald", decks: 20, games: 38, wins: 22, losses: 15, draws: 1, winrate: 57.89, inks: ["Amber", "Emerald"] },
    minDecks: 5,
  },
  biggestWins: [match(7, "finished", "2025-09-08T18:00:00Z", { winsA: 6, winsB: 0, winner: "A" })],
  seasonOptions: seasons,
  generatedAt: 0,
};

test("the recap doesn't wait for a final the division doesn't play", async () => {
  stubAPI({ "/api/public/recap": { ...recap, format: "dach2027", divisions: [recap.divisions[0], { ...recap.divisions[1], hasPlayoffs: false }] } });
  renderWithProviders(<Rueckblick />, { route: "/rueckblick" });
  await screen.findByRole("region", { name: "Division 2" });
  expect(screen.queryByText("Das Finale steht noch aus.")).not.toBeInTheDocument();
  expect(screen.getByText("Gewinnt den Wanderpokal der Liga")).toBeInTheDocument();
  expect(screen.getByText("Ink Crows · 1283 ELO · 6 Bo3s")).toBeInTheDocument();
});

test("the recap shows champions, leaders, numbers, inks and wins", async () => {
  const fetch = stubAPI({ "/api/public/recap?season=1": recap });
  renderWithProviders(<Rueckblick />, { route: "/rueckblick?saison=1" });
  expect(await screen.findByRole("heading", { level: 1, name: "Saisonrückblick Saison 1" })).toBeInTheDocument();
  expect(fetch).toHaveBeenCalledWith("/api/public/recap?season=1", expect.anything());
  const d1 = screen.getByRole("region", { name: "Division 1" });
  expect(within(d1).getByText("Meister").nextSibling).toHaveTextContent("Ink Crows");
  expect(within(d1).queryByText(/Wanderpokal/)).not.toBeInTheDocument();
  expect(within(d1).getByText("Erster der Hauptrunde")).toBeInTheDocument();
  expect(within(d1).getByText("20 Punkte · 6–2–1 · Games 35:19")).toBeInTheDocument();
  expect(within(d1).getByRole("link", { name: "Zoe Weiß" })).toHaveAttribute("href", "/player/zoe");
  const d2 = screen.getByRole("region", { name: "Division 2" });
  expect(within(d2).getByText("Das Finale steht noch aus.")).toBeInTheDocument();
  expect(screen.getAllByRole("definition").map((d) => d.textContent)).toEqual(["100", "586", "113", "6 %", "16", "6"]);
  expect(screen.getByText("55 Tische · 44,04 % Siege")).toBeInTheDocument();
  expect(screen.getByRole("link", { name: /Alle Statistiken/ })).toHaveAttribute("href", "/statistik?saison=1");
  expect(screen.getByRole("link", { name: "Ink Crows gegen Battle Bears" })).toHaveAttribute("href", "/match/7");
  expect(screen.queryByText(/läuft noch/)).not.toBeInTheDocument();
});

test("a running season's recap says it is the state so far", async () => {
  stubAPI({ "/api/public/recap": { ...recap, season: 2, seasonName: "Saison 2", isCurrent: true, complete: false } });
  renderWithProviders(<Rueckblick />, { route: "/rueckblick" });
  expect(await screen.findByText(/Saison 2 läuft noch/)).toBeInTheDocument();
  expect(within(screen.getByRole("region", { name: "Division 1" })).getByText("Tabellenführer")).toBeInTheDocument();
});

test("a static page renders its Markdown, or says it follows", async () => {
  stubAPI({
    "/api/public/page/ueber-uns": { slug: "ueber-uns", title: "Über uns", body: "## Wer wir sind\n\nEin *Fan*-Projekt.", updatedAt: "2026-09-01T10:00:00Z" },
    "/api/public/page/impressum": { slug: "impressum", title: "Impressum", body: "", updatedAt: null },
  });
  const first = renderWithProviders(<ContentPage slug="ueber-uns" />);
  expect(screen.getByRole("heading", { level: 1, name: "Über uns" })).toBeInTheDocument();
  expect(await screen.findByRole("heading", { level: 2, name: "Wer wir sind" })).toBeInTheDocument();
  expect(screen.getByText("Stand: 1. September 2026")).toBeInTheDocument();
  expect(document.title).toBe("Über uns · Inkwell");
  first.unmount();

  renderWithProviders(<ContentPage slug="impressum" />);
  expect(await screen.findByText("Dieser Text folgt in Kürze.")).toBeInTheDocument();
});

test("the front page leads with live, else next, else latest matches", () => {
  const done = match(1, "finished", "2026-09-08T18:00:00Z");
  const later = match(2, "scheduled", "2026-09-30T18:00:00Z");
  const soon = match(3, "scheduled", "2026-09-20T18:00:00Z");
  const live = match(4, "live", "2026-09-19T18:00:00Z");
  expect(headlineMatches([done, later, soon, live])).toEqual({ kind: "live", matches: [live] });
  expect(headlineMatches([done, later, soon]).matches.map((m) => m.id)).toEqual([3, 2]);
  expect(headlineMatches([done, match(5, "finished", "2026-09-09T18:00:00Z")]).matches.map((m) => m.id)).toEqual([5, 1]);
});

test("the front page shows the matchday, standings, news and top ELO", async () => {
  const row = (rank: number, team: string, slug: string, points: number) => ({
    team, slug, rank, points, played: 3, wins: 1, draws: 0, losses: 2, gameWins: 6, gameLosses: 12, logoSlug: null, form: [], playoffs: false, move: "",
  });
  const table = (division: number, rows: ReturnType<typeof row>[]) => ({
    division: `Division ${division}`, divisionNo: division, rows, season: 2, currentSeason: 2, seasons: [2], seasonOptions: seasons, divisions: [1, 2], generatedAt: 0,
  });
  const today = new Date().toISOString().slice(0, 10);
  stubAPI({
    "/api/public/matches?season=current": {
      matches: [match(1, "live", "2026-09-08T18:00:00Z", { streamUrl: "https://twitch.example/liga" })],
      generatedAt: 0, season: 2, currentSeason: 2, seasonOptions: seasons,
      matchdays: [{ id: 1, season: 2, no: 3, dateFrom: today, dateTo: today, setNo: null }],
    },
    "/api/table/1": table(1, [{ ...row(1, "Ink Crows", "crows", 9), playoffs: true }]),
    "/api/table/2": table(2, [row(1, "Night Owls", "owls", 7)]),
    "/api/public/news": news,
    "/api/public/elo": {
      season: 2, currentSeason: 2, isCurrent: true, availableSeasons: [2], startElo: 1200, kFactor: 32, includesPlayoffs: true,
      seasonOptions: seasons, generatedAt: 0,
      divisions: [{ division: "Division 1", divisionNo: 1, players: recap.divisions[0].topPlayers }],
    },
  });
  renderWithProviders(<Home />);
  expect(await screen.findByRole("heading", { level: 2, name: /^Spieltag 3/ })).toBeInTheDocument();
  expect(screen.getByText("Jetzt live")).toBeInTheDocument();
  expect(screen.getByText("Saison 2 · Spieltag 3")).toBeInTheDocument();
  expect(screen.getByRole("link", { name: /Zum Live-Match/ })).toHaveAttribute("href", "/match/1");
  expect(screen.getByRole("link", { name: "LIVE: Ink Crows gegen Battle Bears, 4:2" })).toHaveAttribute("href", "/match/1");
  const crows = within(await screen.findByRole("region", { name: "Division 1" })).getByText("Ink Crows").closest("li")!;
  expect(within(crows).getByText("Playoffs:")).toHaveClass("sr-only");
  expect(screen.getByRole("link", { name: /Stream ansehen/ })).toHaveAttribute("href", "https://twitch.example/liga");
  expect(within(await screen.findByRole("region", { name: "Division 2" })).getByText("Night Owls")).toBeInTheDocument();
  expect(await screen.findByRole("link", { name: "Willkommen" })).toHaveAttribute("href", "/news");
  expect(screen.getByRole("link", { name: news.items[0].headline })).toBeInTheDocument();
  expect(within(await screen.findByRole("region", { name: "Top-ELO Division 1" })).getByText("1283")).toBeInTheDocument();
  expect(screen.getByRole("link", { name: /So geht's/ })).toHaveAttribute("href", "/mitmachen");
});
