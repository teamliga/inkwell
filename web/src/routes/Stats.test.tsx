import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import { useLocation } from "react-router";
import type { EloPlayer, EloResponse } from "../api/elo";
import type { ComboStat, StatsResponse } from "../api/stats";
import { renderWithProviders } from "../test/render";
import { stubAPI } from "../test/stubAPI";
import Ranking from "./Ranking";
import Statistik from "./Statistik";

afterEach(() => vi.unstubAllGlobals());

function Search() {
  return <span data-testid="search">{useLocation().search}</span>;
}

const seasons = [
  { id: 2, name: "Saison 2", current: true },
  { id: 1, name: "Saison 1", current: false },
];

function combo(combo: string, label: string, decks: number, wins: number, losses: number, draws = 0): ComboStat {
  const games = wins + losses + draws;
  return { combo, label, decks, games, wins, losses, draws, winrate: Math.round((wins / games) * 10000) / 100, inks: label.split(" / ") };
}

const steel = combo("amber_steel", "Amber / Steel", 12, 14, 9, 1);
const stats: StatsResponse = {
  division: "all",
  spieltag: "all",
  set: "all",
  season: 2,
  availableSeasons: [1, 2],
  currentSeason: 2,
  availableSpieltage: [1, 2, 3],
  availableSets: [
    { setNumber: 10, label: "Set 10", spieltage: [1, 2] },
    { setNumber: 11, label: "Set 11", spieltage: [3] },
  ],
  summary: {
    publishedMatches: 12,
    matchesWithInks: 11,
    matchesWithoutInks: 1,
    totalSingleGames: 70,
    overtimeSingleGames: 7,
    overtimePercent: 10,
    drawnSingleGames: 2,
    timedDraws: 0,
  },
  inkCombos: [steel, combo("amethyst_ruby", "Amethyst / Ruby", 6, 7, 5), combo("emerald", "Emerald", 2, 4, 0)],
  highlightCombo: steel,
  highlightMinDecks: 5,
  overtimeBySpieltag: [
    { spieltag: 1, totalGames: 24, overtimeGames: 2, percent: 8.3 },
    { spieltag: 2, totalGames: 24, overtimeGames: 4, percent: 16.7 },
    { spieltag: 3, totalGames: 22, overtimeGames: 1, percent: 4.5 },
  ],
  seasonOptions: seasons,
  divisions: [1, 2],
  format: "legacy",
  generatedAt: 0,
};

test("shows the summary, combos and overtime per matchday", async () => {
  stubAPI({ "/api/public/stats": stats });
  const user = userEvent.setup();
  renderWithProviders(<Statistik />, { route: "/statistik" });

  expect(await screen.findByText("Stärkste Kombination")).toBeInTheDocument();
  expect(screen.getByText("1 Match ohne eingetragene Inks.")).toBeInTheDocument();
  const tiles = screen.getAllByRole("definition").map((d) => d.textContent);
  expect(tiles).toEqual(["12", "70", "10 %", "2"]);
  const meters = screen.getAllByRole("meter");
  expect(meters.map((m) => m.getAttribute("aria-label"))).toEqual([
    "Siegquote Bernstein · Stahl",
    "Siegquote Amethyst · Rubin",
    "Siegquote Smaragd",
  ]);

  const chart = screen.getByRole("list", { name: "Anteil der Games mit Overtime je Spieltag" });
  expect(within(chart).getAllByRole("button").map((b) => b.getAttribute("aria-label"))).toEqual([
    "Spieltag 1: 8,3 % (2 von 24 Games)",
    "Spieltag 2: 16,7 % (4 von 24 Games)",
    "Spieltag 3: 4,5 % (1 von 22 Games)",
  ]);
  await user.click(screen.getByRole("button", { name: "Als Tabelle" }));
  const rows = within(screen.getByRole("table")).getAllByRole("row").map((r) => r.textContent);
  expect(rows[2]).toBe("Spieltag 224416,7 %");
});

test("a Season 4 season shows timed draws instead of overtime", async () => {
  stubAPI({ "/api/public/stats": { ...stats, format: "dach2027", summary: { ...stats.summary, overtimeSingleGames: 0, overtimePercent: 0, timedDraws: 9 } } });
  renderWithProviders(<Statistik />, { route: "/statistik" });
  expect(await screen.findByText("Remis auf Zeit")).toBeInTheDocument();
  expect(screen.getAllByRole("definition").map((d) => d.textContent)).toEqual(["12", "70", "9"]);
  expect(screen.queryByText(/Overtime|OT/)).not.toBeInTheDocument();
});

test("filters come from the URL and go to the API", async () => {
  const fetch = stubAPI({
    "/api/public/stats?set=11": { ...stats, set: 11 },
    "/api/public/stats?division=2&set=11": { ...stats, set: 11, division: "2", summary: { ...stats.summary, publishedMatches: 0 } },
  });
  const user = userEvent.setup();
  const first = renderWithProviders(<Statistik />, { route: "/statistik?set=11" });
  await screen.findByText("Stärkste Kombination");
  expect(screen.getByRole("combobox", { name: "Set" })).toHaveTextContent("Set 11");
  expect(screen.getByRole("combobox", { name: "Spieltag" })).toHaveTextContent("Alle Spieltage");
  expect(fetch).toHaveBeenCalledWith("/api/public/stats?set=11", expect.anything());
  fetch.mockClear();
  first.unmount();

  renderWithProviders(
    <>
      <Statistik />
      <Search />
    </>,
    { route: "/statistik?division=2&set=11" },
  );
  expect(await screen.findByText("Für diese Auswahl gibt es noch keine beendeten Matches.")).toBeInTheDocument();
  expect(fetch).toHaveBeenCalledWith("/api/public/stats?division=2&set=11", expect.anything());
  await user.click(screen.getByRole("button", { name: "Filter zurücksetzen" }));
  expect(screen.getByTestId("search")).toHaveTextContent(/^$/);
});

test("the deck threshold hides rarely played combos", async () => {
  stubAPI({ "/api/public/stats": stats });
  renderWithProviders(<Statistik />, { route: "/statistik?min=5" });
  await screen.findByText("Stärkste Kombination");
  expect(screen.getByRole("combobox", { name: "Mindestens" })).toHaveTextContent("5 Tische");
  expect(screen.getAllByRole("meter")).toHaveLength(2);
});

test("a threshold above every combo says so", async () => {
  stubAPI({ "/api/public/stats": stats });
  renderWithProviders(<Statistik />, { route: "/statistik?min=50" });
  expect(await screen.findByText("Keine Kombination mit so vielen Tischen.")).toBeInTheDocument();
});

function player(rank: number, name: string, elo: number, extra: Partial<EloPlayer> = {}): EloPlayer {
  const slug = name.toLowerCase().replace(/\s+/g, "-");
  return {
    playerId: rank,
    name,
    teamName: "Ink Crows",
    slug,
    division: "Division 1",
    imageUrl: null,
    elo,
    games: 8,
    wins: 5,
    losses: 3,
    peak: elo + 4,
    logoSlug: null,
    rank,
    draws: 0,
    teamSlug: "ink-crows",
    divisionNo: 1,
    ...extra,
  };
}

const elo: EloResponse = {
  season: 2,
  currentSeason: 2,
  isCurrent: true,
  availableSeasons: [2, 1],
  startElo: 1200,
  kFactor: 32,
  includesPlayoffs: true,
  divisions: [
    {
      division: "Division 1",
      divisionNo: 1,
      players: [
        player(1, "Zoe Weiß", 1288),
        player(2, "Bo Berg", 1240, { draws: 1, teamName: "Battle Bears", teamSlug: "battle-bears" }),
        player(3, "Cem Cakir", 1200, { games: 0, wins: 0, losses: 0 }),
      ],
    },
    { division: "Division 2", divisionNo: 2, players: [player(1, "Anna Alt", 1216, { divisionNo: 2 })] },
  ],
  seasonOptions: seasons,
  generatedAt: 0,
};

test("ranks players per division and explains the rules", async () => {
  stubAPI({ "/api/public/elo": elo });
  const user = userEvent.setup();
  renderWithProviders(
    <>
      <Ranking />
      <Search />
    </>,
    { route: "/ranking" },
  );
  const table = await screen.findByRole("table", { name: "Division 1" });
  const rows = within(table).getAllByRole("row").slice(1);
  expect(rows.map((r) => within(r).getAllByRole("cell").map((c) => c.textContent))).toEqual([
    ["1", "ZWZoe WeißICInk Crows", "1288", "1292", "8", "5–3"],
    ["2", "BBBo BergBBBattle Bears", "1240", "1244", "8", "5–3–1"],
    ["3", "CCCem CakirICInk Crows", "1200", "1204", "0", "0–0"],
  ]);
  expect(within(rows[1]).getByRole("link", { name: "Bo Berg" })).toHaveAttribute("href", "/player/bo-berg");
  expect(screen.getByText(/mit 1200 Punkten/)).toBeInTheDocument();
  expect(screen.getByText(/um 32 × \(Ergebnis − Erwartung\)/)).toBeInTheDocument();
  expect(screen.getByText("Playoffs zählen mit, die Relegation nicht.")).toBeInTheDocument();
  expect(screen.queryByText(/Preis/)).not.toBeInTheDocument();

  await user.type(screen.getByRole("searchbox", { name: "Suche" }), "bears");
  expect(within(screen.getByRole("table")).getAllByRole("row")).toHaveLength(2);

  await user.click(screen.getByRole("tab", { name: "Division 2" }));
  expect(screen.getByTestId("search")).toHaveTextContent("division=2");
  expect(screen.getByText("Niemand passt zu dieser Suche.")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Suche zurücksetzen" }));
  expect(within(await screen.findByRole("table", { name: "Division 2" })).getByText("Anna Alt")).toBeInTheDocument();
});

test("an empty season says so", async () => {
  stubAPI({ "/api/public/elo": { ...elo, season: null, divisions: [], seasonOptions: [] } });
  renderWithProviders(<Ranking />, { route: "/ranking" });
  expect(await screen.findByText("Noch keine Saison angelegt.")).toBeInTheDocument();
});

const dachElo: EloResponse = {
  ...elo,
  format: "dach2027",
  ratingMethod: "bo3",
  qualifier: { status: "rated", provisional: true, tournaments: 1, missingPairings: [] },
  divisions: [
    elo.divisions[0],
    {
      division: "Qualifikation",
      divisionNo: 0,
      players: [player(1, "Quinn Quali", 1010, { divisionNo: 0, games: 1, wins: 1, losses: 0, teamName: "Ducks", teamSlug: "ducks" })],
    },
  ],
};

test("a dach2027 season counts Bo3s and says the qualifier counts provisionally", async () => {
  stubAPI({ "/api/public/elo": dachElo });
  const user = userEvent.setup();
  renderWithProviders(
    <>
      <Ranking />
      <Search />
    </>,
    { route: "/ranking" },
  );
  const table = await screen.findByRole("table", { name: "Division 1" });
  expect(within(table).getByTitle("Gewertete Bo3s")).toHaveTextContent("Bo3");
  expect(screen.getByText(/Jedes einzelne Bo3 verändert/)).toBeInTheDocument();
  expect(screen.getByText("Die Bo3s der Qualifikation zählen vorläufig mit, bis der Ligarat entscheidet.")).toBeInTheDocument();
  expect(screen.getByText(/Forfeits und Aufgaben zählen nicht/)).toBeInTheDocument();
  expect(screen.getByText("Es zählen Qualifikation, beide Relegationen, reguläre Saison, Halbfinals und Finale.")).toBeInTheDocument();
  expect(screen.queryByText(/Relegation nicht/)).not.toBeInTheDocument();
  expect(screen.queryByRole("status")).not.toBeInTheDocument();

  await user.click(screen.getByRole("tab", { name: "Qualifikation" }));
  expect(screen.getByTestId("search")).toHaveTextContent("division=0");
  expect(within(await screen.findByRole("table", { name: "Qualifikation" })).getByText("Quinn Quali")).toBeInTheDocument();
});

test("a dach2027 season without every qualifier Bo3 warns that the ratings are incomplete", async () => {
  stubAPI({
    "/api/public/elo": { ...dachElo, qualifier: { status: "missing", provisional: true, tournaments: 1, missingPairings: [3, 4] } },
  });
  renderWithProviders(<Ranking />, { route: "/ranking" });
  expect(await screen.findByRole("status")).toHaveTextContent(
    "Die Wertung ist unvollständig: Für 2 bestätigte Paarungen der Qualifikation sind die Bo3s noch nicht erfasst.",
  );
  expect(screen.queryByText(/zählen vorläufig mit/)).not.toBeInTheDocument();
});

test("a legacy season keeps counting games", async () => {
  stubAPI({ "/api/public/elo": elo });
  renderWithProviders(<Ranking />, { route: "/ranking" });
  const table = await screen.findByRole("table", { name: "Division 1" });
  expect(within(table).getByTitle("Gespielte Games")).toHaveTextContent("Games");
  expect(screen.queryByRole("status")).not.toBeInTheDocument();
});
