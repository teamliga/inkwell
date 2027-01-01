import { act, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import App from "../App";
import type { DuelTable, DuelView } from "../api/duel";
import type { OverlayState } from "../api/overlay";
import { useRoom, type RoomView } from "../api/room";
import type { TableTimer } from "../api/timer";
import { renderWithProviders } from "../test/render";

vi.mock("../api/room", async (original) => ({ ...(await original<typeof import("../api/room")>()), useRoom: vi.fn() }));

type Call = { url: string; body: unknown };

function view(over: Partial<RoomView> = {}): RoomView {
  return {
    matchId: 127,
    seq: 40,
    serverNow: "2026-12-03T18:40:00Z",
    phase: "playing",
    gates: { lists: null, prep: null, seeding: null, start: null },
    opened: false,
    override: false,
    stopped: false,
    viewer: { role: "spectator", side: null, can: [] },
    teams: { a: { slug: "glimmer-gang", name: "Glimmer Gang" }, b: { slug: "mondlicht-mainz", name: "Mondlicht Mainz" } },
    decks: { a: [], b: [] },
    roll: { rounds: [], winner: "a" },
    picks: { round: null, a: { picked: true }, b: { picked: true } },
    tables: [
      {
        no: 1,
        a: { player: { slug: "anton-wolf", name: "Anton Wolf" }, ink: "amber_steel" },
        b: { player: { slug: "kim-kurz", name: "Kim Kurz" }, ink: "amethyst_ruby" },
        games: [
          { no: 1, onPlay: "a", winner: "a", overtime: false, awarded: false, voidable: false },
          { no: 2, onPlay: "b", winner: "a", overtime: false, awarded: false, voidable: false },
        ],
        done: true,
        canEnd: false,
        nextOnPlay: null,
      },
      {
        no: 2,
        a: { player: { slug: "bea-berg", name: "Bea Berg" } },
        b: { player: { slug: "lu-licht", name: "Lu Licht" }, ink: "emerald_sapphire" },
        games: [{ no: 1, onPlay: "a", winner: "b", overtime: false, awarded: false, voidable: false }],
        done: false,
        canEnd: false,
        nextOnPlay: "b",
      },
    ],
    score: { a: 1, b: 0 },
    log: [],
    ...over,
  };
}

const state: OverlayState = {
  streamer: { name: "Demo-Streamer" },
  match: {
    id: 127,
    stage: "regular",
    matchday: "Spieltag 7",
    division: 1,
    scheduledAt: "2026-12-03T18:30:00Z",
    teamA: { slug: "glimmer-gang", name: "Glimmer Gang", logoUrl: null },
    teamB: { slug: "mondlicht-mainz", name: "Mondlicht Mainz", logoUrl: null },
  },
  lore: [
    { table: 2, a: 7, b: 25 },
    { table: 1, a: 12, b: 3 },
  ],
};

function fake(answer: OverlayState | null = state, tables?: TableTimer[]) {
  const calls: Call[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const body = typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
      calls.push({ url, body });
      if (url === "/api/overlay" && body?.secret === "geheim" && answer) return Response.json(answer);
      if (url === "/api/public/logos") return Response.json({ teams: {} });
      if (url === "/api/public/match/127/timer") {
        if (tables) {
          return Response.json({ matchId: 127, table: null, durationMs: 3_600_000, elapsedMs: 0, running: false, overtime: false, serverNow: "2027-03-25T18:40:00.000Z", tables });
        }
        return Response.json({ matchId: 127, table: 2, durationMs: 2_400_000, elapsedMs: 600_000, running: false, overtime: false, serverNow: "2026-12-03T18:40:00.000Z" });
      }
      return Response.json({ error: { code: "not_found", message: "Gibt es nicht" } }, { status: 404 });
    }),
  );
  return calls;
}

const roomFor = (v: RoomView | undefined) =>
  vi.mocked(useRoom).mockReturnValue({ query: { data: v } as ReturnType<typeof useRoom>["query"], connection: "live" });

beforeEach(() => roomFor(view()));

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.mocked(useRoom).mockReset();
});

test("the scoreboard polls the overlay, follows the room and leaves out the site", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  const calls = fake();
  renderWithProviders(<App />, { route: "/overlay/scoreboard#geheim" });
  expect(await screen.findByText("Glimmer Gang")).toBeInTheDocument();
  expect(screen.getByText("Mondlicht Mainz")).toBeInTheDocument();
  expect(screen.getByText("1:0")).toBeInTheDocument();
  expect(screen.getByText("1 zu 0")).toBeInTheDocument();
  expect(screen.getByText("Spieltag 7 · Division 1")).toBeInTheDocument();
  expect(screen.getByText("Spiele laufen")).toBeInTheDocument();
  expect(screen.getByText("Tisch 1: 2 zu 0")).toBeInTheDocument();
  expect(screen.getByText("Tisch 2: 0 zu 1")).toBeInTheDocument();
  expect(vi.mocked(useRoom)).toHaveBeenCalledWith(127);
  expect(screen.queryByRole("navigation", { name: "Hauptnavigation" })).not.toBeInTheDocument();
  expect(screen.queryByRole("contentinfo")).not.toBeInTheDocument();
  expect(document.documentElement.dataset.overlay).toBe("");
  expect(document.documentElement.dataset.theme).toBe("dark");

  const polls = () => calls.filter((c) => c.url === "/api/overlay");
  expect(polls()).toHaveLength(1);
  await act(() => vi.advanceTimersByTimeAsync(3000));
  expect(polls()).toHaveLength(2);
  await act(() => vi.advanceTimersByTimeAsync(3000));
  expect(polls()).toHaveLength(3);
  expect(polls().every((c) => (c.body as { secret: string }).secret === "geheim")).toBe(true);
  expect(calls.every((c) => !c.url.includes("geheim"))).toBe(true);
});

test("before the room opens, the scoreboard counts down to the start", async () => {
  roomFor(view({ phase: "waiting", serverNow: "2026-12-03T18:00:00Z", gates: { lists: null, prep: null, seeding: null, start: "2026-12-03T18:30:00Z" }, tables: [], score: { a: 0, b: 0 } }));
  fake();
  renderWithProviders(<App />, { route: "/overlay/scoreboard#geheim" });
  expect(await screen.findByText("Vor dem Match")).toBeInTheDocument();
  const timer = screen.getByRole("timer");
  expect(timer).toHaveTextContent("Beginn in");
  expect(timer).toHaveTextContent(/30:00|29:5\d/);
});

test("the decks overlay shows each table's players and inks once seated", async () => {
  fake();
  renderWithProviders(<App />, { route: "/overlay/decks#geheim" });
  expect(await screen.findByText("Anton Wolf")).toBeInTheDocument();
  expect(screen.getByText("Bernstein · Stahl")).toBeInTheDocument();
  expect(screen.getByText("Amethyst · Rubin")).toBeInTheDocument();
  expect(screen.getByText("Bea Berg")).toBeInTheDocument();
  expect(screen.getByText("Inks folgen")).toBeInTheDocument();
});

test("the decks overlay waits for the seating", async () => {
  roomFor(view({ phase: "check", tables: [] }));
  fake();
  renderWithProviders(<App />, { route: "/overlay/decks#geheim" });
  expect(await screen.findByText("Aufstellung folgt")).toBeInTheDocument();
});

test("the lore overlay shows two counters per table, capped at 20", async () => {
  fake();
  renderWithProviders(<App />, { route: "/overlay/lore#geheim" });
  const first = within(await screen.findByRole("group", { name: "Anton Wolf: 12 Lore" }));
  expect(first.getByText("12")).toBeInTheDocument();
  expect(screen.getByRole("group", { name: "Kim Kurz: 3 Lore" })).toBeInTheDocument();
  expect(screen.getByRole("group", { name: "Lu Licht: 20 Lore" })).toBeInTheDocument();
  const tables = screen.getAllByText(/^Tisch \d$/).map((el) => el.textContent);
  expect(tables).toEqual(["Tisch 1", "Tisch 2"]);
});

test("an unknown secret gets a small notice and stops polling", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  const calls = fake(null);
  renderWithProviders(<App />, { route: "/overlay/scoreboard#kaputt" });
  expect(await screen.findByText("Overlay-Link ungültig")).toBeInTheDocument();
  await act(() => vi.advanceTimersByTimeAsync(9000));
  expect(calls.filter((c) => c.url === "/api/overlay")).toHaveLength(1);
  expect(vi.mocked(useRoom)).not.toHaveBeenCalled();
});

test("no active match says so", async () => {
  fake({ ...state, match: null, lore: [] });
  renderWithProviders(<App />, { route: "/overlay/lore#geheim" });
  expect(await screen.findByText("Kein Match aktiv")).toBeInTheDocument();
});

test("the timer overlay shows the judge's timer for a match, without any secret", async () => {
  const calls = fake();
  renderWithProviders(<App />, { route: "/overlay/timer?match=127" });
  expect(await screen.findByRole("timer", { name: "Noch 30:00" })).toHaveTextContent("30:00");
  expect(screen.getByText("Tisch 2")).toBeInTheDocument();
  expect(calls.some((c) => c.url === "/api/overlay")).toBe(false);
  expect(document.documentElement.dataset.overlay).toBe("");
});

test("the number-only timer is just the digits, and follows the streamer's active match", async () => {
  fake();
  renderWithProviders(<App />, { route: "/overlay/timer-zahl#geheim" });
  expect(await screen.findByRole("timer")).toHaveTextContent("30:00");
  expect(screen.queryByText("Tisch 2")).not.toBeInTheDocument();
  expect(vi.mocked(useRoom)).not.toHaveBeenCalled();
});

test("a timer link for a match that doesn't exist says so", async () => {
  fake();
  renderWithProviders(<App />, { route: "/overlay/timer?match=5" });
  expect(await screen.findByText("Overlay-Link ungültig")).toBeInTheDocument();
});

function duelTable(no: number, a: string, b: string, over: Partial<DuelTable> = {}): DuelTable {
  return {
    no,
    round: no > 4 ? 3 : no > 2 ? 2 : 1,
    blind: "a",
    a: { player: { slug: a.toLowerCase(), name: a }, ink: "amber_steel" },
    b: { player: { slug: b.toLowerCase(), name: b }, ink: "amethyst_ruby" },
    startedAt: null,
    timeAt: null,
    overtime: false,
    timeCalled: false,
    conceded: null,
    games: [],
    score: { a: 0, b: 0 },
    done: false,
    outcome: null,
    nextOnPlay: null,
    chooser: null,
    ...over,
  };
}

const won = (winner: "a" | "b", no: number) => ({ no, onPlay: "a" as const, winner });

function duel(over: Partial<DuelView> = {}): DuelView {
  return {
    matchId: 127,
    format: "dach2027",
    seq: 30,
    serverNow: "2027-03-25T18:40:00.000Z",
    phase: "playing",
    gates: { lineups: null, reveal: null, checkIn: null, roll: null, start: "2027-03-25T18:00:00Z" },
    opened: false,
    viewer: { role: "spectator", side: null, can: [] },
    teams: { a: { slug: "glimmer-gang", name: "Glimmer Gang" }, b: { slug: "mondlicht-mainz", name: "Mondlicht Mainz" } },
    lineups: { a: { submitted: true, players: null }, b: { submitted: true, players: null } },
    checkedIn: { a: true, b: true },
    blockers: [],
    roll: { rounds: [], winner: "a" },
    teamA: "a",
    nextSeat: null,
    tables: [
      duelTable(1, "Anton", "Kim", { games: [won("a", 1), won("b", 2), won("a", 3)], score: { a: 2, b: 1 }, done: true, outcome: "a" }),
      duelTable(2, "Bea", "Lu", { games: [won("b", 1)], score: { a: 0, b: 1 } }),
      duelTable(3, "Cem", "Mia"),
      duelTable(4, "Dana", "Noa"),
    ],
    result: { matchesA: 1, matchesB: 0, matchesDrawn: 0, gamesA: 2, gamesB: 2, winner: "", pointsA: 0, pointsB: 0, revision: 9, final: false, publishedRevision: null, confirmed: { a: null, b: null }, disputed: false },
    log: [],
    ...over,
  };
}

const duelState = (over: Partial<DuelView> = {}): OverlayState => ({
  ...state,
  match: { ...state.match!, format: "dach2027" },
  lore: [1, 2, 3, 4].map((table) => ({ table, a: table, b: 0 })),
  duel: duel(over),
});

test("a Season 4 scoreboard counts tables, best of three, without the Season 3 room", async () => {
  fake(duelState());
  renderWithProviders(<App />, { route: "/overlay/scoreboard#geheim" });
  expect(await screen.findByText("1:0")).toBeInTheDocument();
  expect(screen.getByText("Runde 1")).toBeInTheDocument();
  expect(screen.getByText("Spiele 2:2")).toBeInTheDocument();
  expect(screen.getByText("Tisch 1: 2 zu 1")).toBeInTheDocument();
  expect(screen.getByText("Tisch 4: 0 zu 0")).toBeInTheDocument();
  expect(screen.queryByText(/Decider/)).not.toBeInTheDocument();
  expect(vi.mocked(useRoom)).not.toHaveBeenCalled();
});

test("a Season 4 scoreboard names the winner of a duel level on tables", async () => {
  fake(duelState({ phase: "published", result: { ...duel().result!, matchesA: 2, matchesB: 2, gamesA: 5, gamesB: 4, winner: "a", final: true } }));
  renderWithProviders(<App />, { route: "/overlay/scoreboard#geheim" });
  expect(await screen.findByText("2:2")).toBeInTheDocument();
  expect(screen.getByText("Glimmer Gang gewinnt")).toBeInTheDocument();
  expect(screen.getByText("Spiele 5:4")).toBeInTheDocument();
});

test("a Season 4 no-show counts 4:0", async () => {
  fake(duelState({ phase: "published", tables: [], result: { ...duel().result!, matchesA: 0, gamesA: 0, gamesB: 0, noShow: "a", winner: "b", final: true } }));
  renderWithProviders(<App />, { route: "/overlay/scoreboard#geheim" });
  expect(await screen.findByText("0:4")).toBeInTheDocument();
  expect(screen.getByText("Glimmer Gang ist nicht angetreten.")).toBeInTheDocument();
});

test("before a duel is seated, the overlays show nothing but the countdown", async () => {
  const waiting = duelState({ phase: "revealed", serverNow: "2027-03-25T17:40:00.000Z", tables: [], result: null });
  fake(waiting);
  const { unmount } = renderWithProviders(<App />, { route: "/overlay/scoreboard#geheim" });
  expect(await screen.findByText("Vor dem Match")).toBeInTheDocument();
  expect(screen.getByRole("timer")).toHaveTextContent(/20:00|19:5\d/);
  expect(screen.getByText("–")).toBeInTheDocument();
  unmount();
  renderWithProviders(<App />, { route: "/overlay/decks#geheim" });
  expect(await screen.findByText("Aufstellung folgt")).toBeInTheDocument();
});

test("seated before the start, a Season 4 scoreboard keeps counting down", async () => {
  const tables = [duelTable(1, "Anton", "Kim"), duelTable(2, "Bea", "Lu"), duelTable(3, "Cem", "Mia"), duelTable(4, "Dana", "Noa")];
  fake(duelState({ serverNow: "2027-03-25T17:52:00.000Z", tables, result: { ...duel().result!, matchesA: 0, gamesA: 0, gamesB: 0 } }));
  renderWithProviders(<App />, { route: "/overlay/scoreboard#geheim" });
  expect(await screen.findByText("Runde 1")).toBeInTheDocument();
  expect(screen.getByRole("timer")).toHaveTextContent(/8:00|7:5\d/);
});

test("a reopened no-show is no result yet", async () => {
  fake(duelState({ phase: "review", result: { ...duel().result!, matchesA: 0, gamesA: 0, gamesB: 0, noShow: "a", winner: "b" } }));
  renderWithProviders(<App />, { route: "/overlay/scoreboard#geheim" });
  expect(await screen.findByText("–")).toBeInTheDocument();
  expect(screen.queryByText(/nicht angetreten/)).not.toBeInTheDocument();
});

test("a corrected game of round 1 leaves the overlays on the running round 2", async () => {
  const startedAt = "2027-03-25T19:10:00Z";
  const tables = [
    duelTable(1, "Anton", "Kim", { startedAt: "2027-03-25T18:00:00Z", games: [won("a", 1), won("b", 2)], score: { a: 1, b: 1 } }),
    duelTable(2, "Bea", "Lu", { startedAt: "2027-03-25T18:00:00Z", done: true, outcome: "a" }),
    duelTable(3, "Cem", "Mia", { startedAt }),
    duelTable(4, "Dana", "Noa", { startedAt }),
  ];
  fake(duelState({ tables }));
  const board = renderWithProviders(<App />, { route: "/overlay/scoreboard#geheim" });
  expect(await screen.findByText("Runde 2")).toBeInTheDocument();
  board.unmount();
  renderWithProviders(<App />, { route: "/overlay/decks#geheim" });
  expect(await screen.findByText("Cem")).toBeInTheDocument();
  expect(screen.queryByText("Anton")).not.toBeInTheDocument();
});

test("the captains' game is all the overlays show while it decides", async () => {
  const done = { done: true, startedAt: "2027-03-25T18:00:00Z" };
  const tables = [
    duelTable(1, "Anton", "Kim", { ...done, outcome: "a" }),
    duelTable(2, "Bea", "Lu", { ...done, outcome: "a" }),
    duelTable(3, "Cem", "Mia", { ...done, outcome: "b" }),
    duelTable(4, "Dana", "Noa", { ...done, outcome: "b" }),
    duelTable(5, "Anton", "Lu"),
  ];
  fake({ ...duelState({ phase: "decider", tables }), lore: [1, 2, 3, 4, 5].map((table) => ({ table, a: table, b: 0 })) });
  const decks = renderWithProviders(<App />, { route: "/overlay/decks#geheim" });
  expect(await screen.findByText("Lu")).toBeInTheDocument();
  expect(screen.queryByText("Cem")).not.toBeInTheDocument();
  decks.unmount();
  renderWithProviders(<App />, { route: "/overlay/lore#geheim" });
  expect(await screen.findByRole("group", { name: "Anton: 5 Lore" })).toBeInTheDocument();
  expect(screen.getAllByRole("group", { name: /Lore$/ })).toHaveLength(2);
});

test("Season 4 decks and lore show the round being played, or one table", async () => {
  fake(duelState());
  const decks = renderWithProviders(<App />, { route: "/overlay/decks#geheim" });
  expect(await screen.findByText("Anton")).toBeInTheDocument();
  expect(screen.getByText("Lu")).toBeInTheDocument();
  expect(screen.queryByText("Cem")).not.toBeInTheDocument();
  decks.unmount();
  const lore = renderWithProviders(<App />, { route: "/overlay/lore#geheim" });
  expect(await screen.findByRole("group", { name: "Bea: 2 Lore" })).toBeInTheDocument();
  expect(screen.queryByText("Tisch 3")).not.toBeInTheDocument();
  lore.unmount();
  renderWithProviders(<App />, { route: "/overlay/decks?tisch=2#geheim" });
  expect(await screen.findByText("Bea")).toBeInTheDocument();
  expect(screen.queryByText("Anton")).not.toBeInTheDocument();
});

test("a duel's timer shows each running table, or one", async () => {
  const running = (table: number, elapsedMs: number): TableTimer => ({ table, durationMs: 3_600_000, elapsedMs, running: false });
  fake(duelState(), [running(1, 3_605_000), running(2, 600_000)]);
  const both = renderWithProviders(<App />, { route: "/overlay/timer?match=127" });
  expect(await screen.findByText("Tisch 1 · Zeit abgelaufen")).toBeInTheDocument();
  expect(screen.getAllByRole("timer").map((x) => x.textContent)).toEqual(["+00:05", "50:00"]);
  both.unmount();
  renderWithProviders(<App />, { route: "/overlay/timer-zahl?tisch=2#geheim" });
  expect((await screen.findAllByRole("timer")).map((x) => x.textContent)).toEqual(["50:00"]);
});
