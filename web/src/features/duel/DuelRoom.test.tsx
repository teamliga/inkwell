import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { DuelLineupPlayer, DuelOptions, DuelResult, DuelTable, DuelView } from "../../api/duel";
import { FakeEventSource, installEventSource } from "../../test/eventSource";
import { renderWithProviders } from "../../test/render";
import { DuelRoom } from "./DuelRoom";

type Call = { method: string; url: string; body: unknown };

beforeEach(() => {
  installEventSource();
});
afterEach(() => vi.unstubAllGlobals());

const person = (name: string) => ({ slug: name.toLowerCase().replace(/\s+/g, "-"), name });

const namesA = ["Anna Alt", "Ben Bär", "Cem Cay", "Dora Dahl"];
const namesB = ["Emil Eck", "Fee Fuchs", "Gil Gans", "Hana Hof"];

const lineupPlayers = (names: string[], own: boolean): DuelLineupPlayer[] =>
  names.map((n, i) => ({
    player: person(n),
    ink: ["amber_steel", "ruby_sapphire", "amethyst_emerald", "amber_ruby"][i],
    inks: [["Amber", "Steel"], ["Ruby", "Sapphire"], ["Amethyst", "Emerald"], ["Amber", "Ruby"]][i],
    ...(own ? { deck: 100 + i, list: `4 Karte ${n}` } : {}),
  }));

const options: DuelOptions = {
  a: [...namesA, "Ida Igel"].map((n, i) => ({
    id: 10 + i,
    ...person(n),
    eligible: n !== "Ida Igel",
    decks: [{ id: 100 + i, inks: "amber_steel", legal: true }],
  })),
  b: [],
};

function view(over: Partial<DuelView> = {}): DuelView {
  return {
    matchId: 7,
    format: "dach2027",
    seq: 3,
    serverNow: "2027-02-15T17:05:00Z",
    phase: "lineup",
    gates: { lineups: "2027-02-15T18:00:00Z", reveal: "2027-02-15T18:30:00Z", checkIn: "2027-02-15T18:45:00Z", roll: "2027-02-15T18:50:00Z", start: "2027-02-15T19:00:00Z" },
    opened: false,
    viewer: { role: "spectator", side: null, can: [] },
    teams: { a: { name: "Glimmer Gang", slug: "glimmer-gang" }, b: { name: "Funkenflug", slug: "funkenflug" } },
    lineups: { a: { submitted: true, players: null }, b: { submitted: false, players: null } },
    checkedIn: { a: false, b: false },
    blockers: [],
    roll: { rounds: [], winner: null },
    teamA: null,
    nextSeat: null,
    tables: [],
    result: null,
    log: [],
    ...over,
  };
}

function table(no: number, over: Partial<DuelTable> = {}): DuelTable {
  const i = no - 1;
  return {
    no,
    round: no <= 2 ? 1 : no <= 4 ? 2 : 3,
    blind: no === 1 || no === 4 ? "a" : "b",
    a: { player: person(namesA[i % 4]), ink: "amber_steel", inks: ["Amber", "Steel"] },
    b: { player: person(namesB[i % 4]), ink: "ruby_sapphire", inks: ["Ruby", "Sapphire"] },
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
    ...over,
  };
}

const running = (no: number, over: Partial<DuelTable> = {}) =>
  table(no, { startedAt: "2027-02-15T19:00:00Z", timeAt: "2027-02-15T20:00:00Z", nextOnPlay: no === 1 || no === 4 ? "a" : "b", ...over });

function result(over: Partial<DuelResult> = {}): DuelResult {
  return {
    matchesA: 3,
    matchesB: 1,
    matchesDrawn: 0,
    gamesA: 6,
    gamesB: 3,
    winner: "a",
    pointsA: 3,
    pointsB: 0,
    revision: 41,
    final: false,
    publishedRevision: null,
    confirmed: { a: null, b: null },
    disputed: false,
    ...over,
  };
}

function stub(routes: Record<string, unknown | ((body: unknown) => unknown)>) {
  const calls: Call[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = init?.body ? JSON.parse(String(init.body)) : undefined;
      calls.push({ method, url, body });
      const answer = routes[`${method} ${url}`];
      if (answer === undefined) return Response.json({ error: { code: "not_found", message: "Gibt es nicht" } }, { status: 404 });
      return Response.json(typeof answer === "function" ? answer(body) : answer);
    }),
  );
  return calls;
}

const posts = (calls: Call[]) => calls.filter((c) => c.method === "POST").map((c) => c.body);

async function pick(user: ReturnType<typeof userEvent.setup>, label: string, option: string, scope = screen) {
  await user.click(scope.getByRole("combobox", { name: label }));
  await user.click(await screen.findByRole("option", { name: option }));
}

test("a spectator before the reveal sees who has submitted, but no players, actions or stream", async () => {
  const calls = stub({ "GET /api/duel/7": view() });
  renderWithProviders(<DuelRoom matchId={7} />);
  const lineups = await screen.findByRole("region", { name: "Aufstellungen" });
  expect(within(lineups).getByText("Eingereicht")).toBeInTheDocument();
  expect(within(lineups).getByText("Noch nicht eingereicht")).toBeInTheDocument();
  expect(within(lineups).getAllByText(/Zuschauer sehen Spieler und Farben Tisch für Tisch/)).toHaveLength(2);
  expect(screen.getByRole("timer")).toHaveTextContent("Aufstellung schließt in");
  expect(screen.getByRole("list", { name: "Ablauf" }).querySelector("[aria-current=step]")).toHaveTextContent("Aufstellung");
  expect(screen.queryByRole("button")).not.toBeInTheDocument();
  expect(FakeEventSource.instances).toHaveLength(0);
  expect(calls.some((c) => c.url.includes("/options"))).toBe(false);
});

test("the fallback shows while the room can't be loaded", async () => {
  stub({});
  renderWithProviders(<DuelRoom matchId={7} fallback={<p>Vorschau</p>} />);
  expect(await screen.findByText("Vorschau")).toBeInTheDocument();
});

test("a manager submits four eligible players, each with their legal deck", async () => {
  const calls = stub({
    "GET /api/duel/7": view({ viewer: { role: "team", side: "a", can: ["lineup"] }, lineups: { a: { submitted: false, players: [] }, b: { submitted: false, players: null } } }),
    "GET /api/duel/7/options": options,
    "POST /api/duel/7": view({ seq: 4, viewer: { role: "team", side: "a", can: ["lineup"] }, lineups: { a: { submitted: true, players: lineupPlayers(namesA, true) }, b: { submitted: false, players: null } } }),
  });
  const user = userEvent.setup();
  renderWithProviders(<DuelRoom matchId={7} />);
  const submit = await screen.findByRole("button", { name: "Aufstellung einreichen" });
  expect(submit).toBeDisabled();
  await user.click(screen.getByRole("combobox", { name: "Spieler 1" }));
  expect(screen.queryByRole("option", { name: "Ida Igel" })).not.toBeInTheDocument();
  await user.click(screen.getByRole("option", { name: "Anna Alt" }));
  for (const [i, name] of [[2, "Ben Bär"], [3, "Cem Cay"], [4, "Dora Dahl"]] as const) await pick(user, `Spieler ${i}`, name);
  await user.click(submit);
  await waitFor(() =>
    expect(posts(calls)).toEqual([
      { type: "lineup", lineup: [10, 11, 12, 13].map((id) => ({ player: id, deck: id + 90 })) },
    ]),
  );
  expect(await screen.findByRole("button", { name: "Aufstellung ändern" })).toBeInTheDocument();
});

test("after the reveal a team sees the opponent's players and inks but never their lists", async () => {
  stub({
    "GET /api/duel/7": view({
      phase: "revealed",
      viewer: { role: "team", side: "a", can: [] },
      lineups: { a: { submitted: true, players: lineupPlayers(namesA, true) }, b: { submitted: true, players: lineupPlayers(namesB, false) } },
    }),
  });
  renderWithProviders(<DuelRoom matchId={7} />);
  const opponent = await screen.findByRole("region", { name: "Funkenflug" });
  expect(within(opponent).getByText("Emil Eck")).toBeInTheDocument();
  expect(within(opponent).queryByText("Liste anzeigen")).not.toBeInTheDocument();
  const own = screen.getByRole("region", { name: "Glimmer Gang" });
  expect(within(own).getAllByText("Liste anzeigen")).toHaveLength(4);
  expect(screen.queryByText(/4 Karte Emil/)).not.toBeInTheDocument();
  expect(FakeEventSource.last.url).toBe("/api/duel/7/events");
});

test("an admin checks in for a side and names it, a team only for itself", async () => {
  const checkIn = view({ phase: "check_in", viewer: { role: "admin", side: null, can: ["check_in"] }, checkedIn: { a: true, b: false } });
  const calls = stub({ "GET /api/duel/7": checkIn, "POST /api/duel/7": { ...checkIn, seq: 4, checkedIn: { a: true, b: true } } });
  const user = userEvent.setup();
  renderWithProviders(<DuelRoom matchId={7} />);
  await user.click(await screen.findByRole("button", { name: "Funkenflug einchecken" }));
  expect(screen.queryByRole("button", { name: "Glimmer Gang einchecken" })).not.toBeInTheDocument();
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "check_in", team: "b" }]));
});

test("the roll lists what still blocks it and a team rolls again after a tie", async () => {
  const calls = stub({
    "GET /api/duel/7": view({ phase: "roll", viewer: { role: "team", side: "b", can: ["roll"] }, roll: { rounds: [{ a: 12, b: 12 }], winner: null }, blockers: [] }),
    "POST /api/duel/7": view({ seq: 5, phase: "roll", viewer: { role: "team", side: "b", can: [] }, roll: { rounds: [{ a: 12, b: 12 }, { b: 4 }], winner: null } }),
  });
  const user = userEvent.setup();
  renderWithProviders(<DuelRoom matchId={7} />);
  const roll = await screen.findByRole("region", { name: "Würfeln" });
  expect(roll).toHaveTextContent("Gleichstand");
  await user.click(within(roll).getByRole("button", { name: "Würfeln" }));
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "roll" }]));
});

test("the second die shows each team who won, in the place where they rolled", async () => {
  const rolling = (side: "a" | "b") => view({ phase: "roll", viewer: { role: "team", side, can: ["roll"] }, roll: { rounds: [{ a: 9, b: 9 }, { a: 15 }], winner: null } });
  const rolled = { phase: "seating" as const, roll: { rounds: [{ a: 9, b: 9 }, { a: 15, b: 3 }], winner: "a" as const }, teamA: "a" as const };
  stub({ "GET /api/duel/7": rolling("b"), "POST /api/duel/7": { ...rolling("b"), ...rolled, seq: 9 } });
  const user = userEvent.setup();
  const { unmount } = renderWithProviders(<DuelRoom matchId={7} />);
  const before = await screen.findByRole("region", { name: "Würfeln" });
  expect(before).toHaveTextContent("Vorher Gleichstand: 9:9");
  await user.click(within(before).getByRole("button", { name: "Würfeln" }));
  const after = await screen.findByRole("region", { name: "Würfelergebnis" });
  expect(after).toBe(before);
  expect(after).toHaveTextContent("Glimmer Gang gewinnt den Würfelwurf. Ihr seid Team B.");
  expect(within(after).getByRole("group", { name: "Glimmer Gang" })).toHaveTextContent("15Gewonnen");
  expect(within(after).getByRole("group", { name: "Funkenflug" })).not.toHaveTextContent("Gewonnen");
  expect(after.compareDocumentPosition(screen.getByRole("region", { name: "Sitzordnung" }))).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
  unmount();

  stub({ "GET /api/duel/7": { ...rolling("a"), ...rolled } });
  renderWithProviders(<DuelRoom matchId={7} />);
  expect(await screen.findByText("Ihr habt den Würfelwurf gewonnen und seid Team A.")).toBeInTheDocument();
});

test("the room still says who won the roll while the tables play", async () => {
  stub({ "GET /api/duel/7": view({ phase: "playing", roll: { rounds: [{ a: 3, b: 15 }], winner: "b" }, teamA: "b", tables: [running(1)] }) });
  renderWithProviders(<DuelRoom matchId={7} />);
  expect(await screen.findByText("Funkenflug hat den Würfelwurf 15:3 gewonnen und ist Team A.")).toBeInTheDocument();
});

test("the roll names missing lineups and check-ins", async () => {
  stub({ "GET /api/duel/7": view({ phase: "roll", blockers: ["lineup_b", "check_in_b"] }) });
  renderWithProviders(<DuelRoom matchId={7} />);
  const panel = await screen.findByRole("region", { name: "Check-in" });
  expect(panel).toHaveTextContent("Aufstellung von Funkenflug");
  expect(panel).toHaveTextContent("Check-in von Funkenflug");
});

test("a lineup whose player lost the age attestation says so and asks for a replacement", async () => {
  const players = lineupPlayers(namesA, true).map((p, i) => (i === 0 ? { ...p, notAttested: true } : p));
  stub({
    "GET /api/duel/7": view({
      phase: "roll",
      viewer: { role: "admin", side: null, can: ["lineup"] },
      blockers: ["attestation_a"],
      lineups: { a: { submitted: true, players }, b: { submitted: true, players: lineupPlayers(namesB, true) } },
    }),
    "GET /api/duel/7/options": { ...options, a: options.a.map((p) => (p.name === "Anna Alt" ? { ...p, eligible: false } : p)) },
  });
  renderWithProviders(<DuelRoom matchId={7} />);
  const lineups = await screen.findByRole("region", { name: "Aufstellungen" });
  expect(within(lineups).getAllByText("Altersbestätigung fehlt")).toHaveLength(1);
  expect(await within(lineups).findAllByRole("button", { name: "Aufstellung ändern" })).not.toHaveLength(0);
  expect(within(lineups).getAllByRole("combobox", { name: "Spieler 1" })[0]).toHaveTextContent("Spieler wählen");
  expect(screen.getByRole("region", { name: "Check-in" })).toHaveTextContent(/Altersbestätigung einer Person in der Aufstellung von/);
});

test("the team on turn seats a player after confirming; the other team waits", async () => {
  const seating = (side: "a" | "b") =>
    view({
      phase: "seating",
      roll: { rounds: [{ a: 15, b: 3 }], winner: "a" },
      teamA: "a",
      nextSeat: { table: 1, side: "a", blind: true },
      viewer: { role: "team", side, can: side === "a" ? ["seat"] : [] },
      lineups: { a: { submitted: true, players: lineupPlayers(namesA, side === "a") }, b: { submitted: true, players: lineupPlayers(namesB, side === "b") } },
      tables: [1, 2, 3, 4].map((no) => table(no, { a: { player: null }, b: { player: null } })),
    });
  const calls = stub({ "GET /api/duel/7": seating("a"), "GET /api/duel/7/options": options, "POST /api/duel/7": { ...seating("a"), seq: 9 } });
  const user = userEvent.setup();
  const { unmount } = renderWithProviders(<DuelRoom matchId={7} />);
  expect(await screen.findByRole("status")).toHaveTextContent("Ihr setzt an Tisch 1 – blind");
  await user.click(await screen.findByRole("button", { name: "Cem Cay an Tisch 1 setzen" }));
  const dialog = await screen.findByRole("dialog", { name: "Cem Cay an Tisch 1 setzen?" });
  await user.click(within(dialog).getByRole("button", { name: "Setzen" }));
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "seat", player: 12 }]));
  unmount();

  stub({ "GET /api/duel/7": seating("b") });
  renderWithProviders(<DuelRoom matchId={7} />);
  expect(await screen.findByRole("status")).toHaveTextContent("Glimmer Gang setzt an Tisch 1 (blind).");
  expect(screen.queryByRole("button", { name: /setzen$/ })).not.toBeInTheDocument();
});

test("the seating table shows each seated player with their inks, and who is still free", async () => {
  const open = { player: null };
  const seating = view({
    phase: "seating",
    roll: { rounds: [{ a: 15, b: 3 }], winner: "a" },
    teamA: "a",
    nextSeat: { table: 2, side: "a", blind: false },
    lineups: { a: { submitted: true, players: lineupPlayers(namesA, true) }, b: { submitted: true, players: lineupPlayers(namesB, false) } },
    tables: [table(1), table(2, { a: open }), table(3, { a: open, b: open }), table(4, { a: open, b: open })],
  });
  stub({ "GET /api/duel/7": { ...seating, viewer: { role: "team", side: "b", can: [] } } });
  const { unmount } = renderWithProviders(<DuelRoom matchId={7} />);
  const row = async (no: number) => within(within(await screen.findByRole("table", { name: "Sitzordnung" })).getByRole("row", { name: new RegExp(`^Tisch ${no}`) }));
  const [glimmer, funken] = (await row(1)).getAllByRole("cell");
  expect(glimmer).toHaveTextContent(namesA[0]);
  expect(glimmer).toHaveTextContent("Bernstein · Stahl");
  expect(glimmer).toHaveTextContent("beginnt");
  expect(funken).toHaveTextContent(namesB[0]);
  expect(funken).toHaveTextContent("Rubin · Saphir");
  expect(screen.getByRole("columnheader", { name: /^Glimmer Gang.*Team A$/ })).toBeInTheDocument();
  expect(screen.getByRole("columnheader", { name: /^Funkenflug.*Team B$/ })).toBeInTheDocument();
  expect((await row(2)).getAllByRole("cell")[0]).toHaveTextContent("Setzt jetzt");
  const free = within(screen.getByRole("region", { name: "Noch nicht gesetzt: Glimmer Gang" }));
  expect(free.getAllByRole("listitem")).toHaveLength(3);
  expect(free.queryByText(namesA[0])).not.toBeInTheDocument();
  unmount();

  stub({ "GET /api/duel/7": { ...seating, lineups: { a: { submitted: true, players: null }, b: { submitted: true, players: null } } } });
  renderWithProviders(<DuelRoom matchId={7} />);
  expect((await row(1)).getByText("Bernstein · Stahl")).toBeInTheDocument();
  expect(screen.queryByRole("region", { name: /^Noch nicht gesetzt/ })).not.toBeInTheDocument();
});

test("an admin seats for the side on turn only, and hears when the rosters can't be loaded", async () => {
  const seating = view({
    phase: "seating",
    teamA: "a",
    roll: { rounds: [{ a: 15, b: 3 }], winner: "a" },
    nextSeat: { table: 1, side: "a", blind: true },
    viewer: { role: "admin", side: null, can: ["seat"] },
    lineups: { a: { submitted: true, players: lineupPlayers(namesA, true) }, b: { submitted: true, players: lineupPlayers(namesB, true) } },
    tables: [1, 2, 3, 4].map((no) => table(no, { a: { player: null }, b: { player: null } })),
  });
  const calls = stub({ "GET /api/duel/7": seating, "GET /api/duel/7/options": options, "POST /api/duel/7": { ...seating, seq: 9 } });
  const user = userEvent.setup();
  const { unmount } = renderWithProviders(<DuelRoom matchId={7} />);
  await user.click(await screen.findByRole("button", { name: "Cem Cay an Tisch 1 setzen" }));
  expect(within(screen.getByRole("region", { name: "Noch nicht gesetzt: Funkenflug", hidden: true })).queryByRole("button", { hidden: true })).not.toBeInTheDocument();
  await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Setzen" }));
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "seat", team: "a", player: 12 }]));
  unmount();

  stub({ "GET /api/duel/7": seating });
  renderWithProviders(<DuelRoom matchId={7} />);
  expect(await screen.findByText("Der Kader konnte nicht geladen werden.")).toBeInTheDocument();
});

test("the tables show the score of the table and the match", async () => {
  const playing = (tables: DuelTable[]) =>
    view({ phase: "playing", viewer: { role: "team", side: "a", can: [] }, tables, result: result({ matchesA: 1, matchesB: 0 }) });
  stub({ "GET /api/duel/7": playing([1, 2, 3, 4].map((no) => table(no))) });
  const { unmount } = renderWithProviders(<DuelRoom matchId={7} />);
  const first = await screen.findByRole("group", { name: "Tisch 1" });
  expect(first).toHaveTextContent("gegen");
  unmount();

  const games = [{ no: 1, onPlay: "a" as const, winner: "b" as const }];
  stub({ "GET /api/duel/7": playing([running(1, { games, score: { a: 0, b: 1 } }), table(2), table(3), table(4)]) });
  renderWithProviders(<DuelRoom matchId={7} />);
  expect(await screen.findByRole("group", { name: "Tisch 1" })).toHaveTextContent("Spielstand 0:1");
  expect(screen.getByRole("region", { name: "Tische" })).toHaveTextContent("Matches1:0");
});

test("before the reveal a team reads when the other lineup opens", async () => {
  stub({ "GET /api/duel/7": view({ viewer: { role: "team", side: "a", can: [] }, lineups: { a: { submitted: true, players: lineupPlayers(namesA, true) }, b: { submitted: true, players: null } } }) });
  renderWithProviders(<DuelRoom matchId={7} />);
  expect(await screen.findByText("Spieler und Farben werden 30 Minuten vor Beginn aufgedeckt.")).toBeInTheDocument();
});

test("tables 1 and 2 run side by side and table 3 waits for round 1", async () => {
  const calls = stub({
    "GET /api/duel/7": view({
      phase: "playing",
      serverNow: "2027-02-15T19:20:00Z",
      viewer: { role: "team", side: "a", can: ["start", "game", "void", "time", "escalate"] },
      tables: [running(1), running(2, { done: true, outcome: "b", games: [{ no: 1, onPlay: "b", winner: "b" }, { no: 2, onPlay: "a", winner: "b" }], nextOnPlay: null }), table(3), table(4)],
      result: result({ matchesA: 0, matchesB: 1, gamesA: 0, gamesB: 2, winner: "" }),
      escalations: [],
    }),
    "POST /api/duel/7": view({ seq: 10, phase: "playing" }),
  });
  const user = userEvent.setup();
  renderWithProviders(<DuelRoom matchId={7} />);
  const round1 = await screen.findByRole("region", { name: "Runde 1: Tisch 1 und 2" });
  expect(within(round1).getAllByRole("group")).toHaveLength(2);
  expect(within(round1).getByRole("group", { name: "Tisch 1" })).toHaveTextContent("40:00");
  expect(within(round1).getByRole("group", { name: "Tisch 2" })).toHaveTextContent("Fee Fuchs gewinnt");
  const round2 = screen.getByRole("region", { name: "Runde 2: Tisch 3 und 4" });
  expect(within(round2).getByRole("button", { name: "Tisch 3 starten" })).toBeDisabled();
  expect(within(round2).getAllByText("Startet, sobald Runde 1 fertig ist.")).toHaveLength(2);
  expect(screen.queryByRole("button", { name: "Nach Zeit beenden" })).not.toBeInTheDocument();
  await user.click(within(round1).getByRole("button", { name: "Spiel 1: Anna Alt gewinnt" }));
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "game", table: 1, game: 1, winner: "a" }]));
});

test("after a game the next result can be reported at once; the loser's choice stays at the table", async () => {
  const playing = view({
    phase: "playing",
    viewer: { role: "team", side: "b", can: ["game"] },
    tables: [
      running(1, {
        games: [
          { no: 1, onPlay: "a", winner: "a" },
          { no: 2, onPlay: null, winner: "b" },
        ],
        nextOnPlay: null,
        score: { a: 1, b: 1 },
      }),
    ],
  });
  const calls = stub({ "GET /api/duel/7": playing, "POST /api/duel/7": { ...playing, seq: 9 } });
  const user = userEvent.setup();
  renderWithProviders(<DuelRoom matchId={7} />);
  const card = await screen.findByRole("group", { name: "Tisch 1" });
  const [first, second] = within(card).getAllByRole("listitem");
  expect(first).toHaveTextContent("Anna Alt ist auf dem Play");
  expect(second).not.toHaveTextContent("Play");
  expect(card).toHaveTextContent("Spiel 3 · Anna Alt wählt am Tisch Play oder Draw");
  expect(within(card).queryByRole("button", { name: /^(Play|Draw)$/ })).not.toBeInTheDocument();
  await user.click(within(card).getByRole("button", { name: "Spiel 3: Emil Eck gewinnt" }));
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "game", table: 1, game: 3, winner: "b" }]));
});

test("after 60 minutes the extra turns run at the table and a team ends it on time: ahead on games wins", async () => {
  const calls = stub({
    "GET /api/duel/7": view({
      phase: "playing",
      serverNow: "2027-02-15T20:09:00Z",
      viewer: { role: "team", side: "b", can: ["game", "time"] },
      tables: [running(1, { overtime: true, games: [{ no: 1, onPlay: "a", winner: "b" }], nextOnPlay: "a", score: { a: 0, b: 1 } })],
    }),
    "POST /api/duel/7": view({ seq: 12, phase: "playing" }),
  });
  const user = userEvent.setup();
  renderWithProviders(<DuelRoom matchId={7} />);
  const card = await screen.findByRole("group", { name: "Tisch 1" });
  expect(within(card).getByText("Zeit abgelaufen")).toBeInTheDocument();
  expect(within(card).getByRole("note")).toHaveTextContent("Am Tisch laufen die fünf Zusatzzüge");
  expect(within(card).getByRole("note")).toHaveTextContent("gewinnt, wer mehr Spiele gewonnen hat");
  expect(within(card).queryByRole("button", { name: /Zusatzzug/ })).not.toBeInTheDocument();
  await user.click(within(card).getByRole("button", { name: "Nach Zeit beenden" }));
  const dialog = await screen.findByRole("dialog", { name: "Tisch 1 nach Zeit beenden?" });
  expect(dialog).toHaveTextContent("Die 60 Minuten und die fünf Zusatzzüge sind gespielt. Emil Eck führt 1:0 und gewinnt damit den Tisch.");
  await user.click(within(dialog).getByRole("button", { name: "Nach Zeit beenden" }));
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "time", table: 1 }]));
});

test("a table level on games when the time is up ends as a draw", async () => {
  stub({
    "GET /api/duel/7": view({
      phase: "playing",
      serverNow: "2027-02-15T20:09:00Z",
      viewer: { role: "team", side: "a", can: ["game", "time"] },
      tables: [
        running(1, {
          overtime: true,
          games: [
            { no: 1, onPlay: "a", winner: "b" },
            { no: 2, onPlay: "a", winner: "a" },
          ],
          nextOnPlay: "b",
          score: { a: 1, b: 1 },
        }),
      ],
    }),
  });
  const user = userEvent.setup();
  renderWithProviders(<DuelRoom matchId={7} />);
  const card = await screen.findByRole("group", { name: "Tisch 1" });
  await user.click(within(card).getByRole("button", { name: "Nach Zeit beenden" }));
  const dialog = await screen.findByRole("dialog", { name: "Tisch 1 nach Zeit beenden?" });
  expect(dialog).toHaveTextContent("Es steht 1:1. Der Tisch endet remis und zählt 0 Matchpunkte.");
});

test("a table won on time says so", async () => {
  stub({
    "GET /api/duel/7": view({
      phase: "playing",
      tables: [running(1, { timeCalled: true, done: true, outcome: "b", games: [{ no: 1, onPlay: "a", winner: "b" }], nextOnPlay: null, score: { a: 0, b: 1 } })],
    }),
  });
  renderWithProviders(<DuelRoom matchId={7} />);
  const card = await screen.findByRole("group", { name: "Tisch 1" });
  expect(within(card).getByText("Emil Eck gewinnt (Zeit)")).toBeInTheDocument();
});

test("a table corrected to 2:0 after its end on time is an ordinary win", async () => {
  const games: DuelTable["games"] = [
    { no: 1, onPlay: "a", winner: "b" },
    { no: 2, onPlay: "a", winner: "b" },
  ];
  stub({
    "GET /api/duel/7": view({ phase: "playing", tables: [running(1, { timeCalled: true, done: true, outcome: "b", games, nextOnPlay: null, score: { a: 0, b: 2 } })] }),
  });
  renderWithProviders(<DuelRoom matchId={7} />);
  const card = await screen.findByRole("group", { name: "Tisch 1" });
  expect(within(card).getAllByText("Emil Eck gewinnt")).toHaveLength(3);
  expect(within(card).queryByText("Emil Eck gewinnt (Zeit)")).not.toBeInTheDocument();
});

test("a team can't end a table on time before the 60 minutes are up, an admin can", async () => {
  const early = (role: "team" | "admin") =>
    view({
      phase: "playing",
      serverNow: "2027-02-15T19:30:00Z",
      viewer: { role, side: role === "team" ? "a" : null, can: ["game", "time"] },
      tables: [running(1)],
    });
  stub({ "GET /api/duel/7": early("team") });
  const { unmount } = renderWithProviders(<DuelRoom matchId={7} />);
  const card = await screen.findByRole("group", { name: "Tisch 1" });
  expect(within(card).queryByRole("button", { name: "Nach Zeit beenden" })).not.toBeInTheDocument();
  unmount();

  stub({ "GET /api/duel/7": early("admin") });
  renderWithProviders(<DuelRoom matchId={7} />);
  const adminCard = await screen.findByRole("group", { name: "Tisch 1" });
  await userEvent.setup().click(within(adminCard).getByRole("button", { name: "Nach Zeit beenden" }));
  expect(await screen.findByRole("dialog", { name: "Tisch 1 nach Zeit beenden?" })).toHaveTextContent(
    "Die 60 Minuten sind noch nicht um: Du beendest den Tisch als Ligaleitung vorzeitig. Es steht 0:0.",
  );
});

test("a game won during the extra turns is reported as usual", async () => {
  const calls = stub({
    "GET /api/duel/7": view({
      phase: "playing",
      serverNow: "2027-02-15T20:05:00Z",
      viewer: { role: "team", side: "a", can: ["game", "time"] },
      tables: [running(1, { overtime: true, games: [{ no: 1, onPlay: "a", winner: "a" }], nextOnPlay: "b" })],
    }),
    "POST /api/duel/7": view({ seq: 13, phase: "playing" }),
  });
  const user = userEvent.setup();
  renderWithProviders(<DuelRoom matchId={7} />);
  const card = await screen.findByRole("group", { name: "Tisch 1" });
  await user.click(within(card).getByRole("button", { name: "Spiel 2: Anna Alt gewinnt" }));
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "game", table: 1, game: 2, winner: "a" }]));
});

test("the captains' Bo1 can't end on time", async () => {
  stub({
    "GET /api/duel/7": view({
      phase: "decider",
      serverNow: "2027-02-15T22:10:00Z",
      viewer: { role: "admin", side: null, can: ["game", "time"] },
      tables: [running(5, { overtime: true, startedAt: "2027-02-15T21:00:00Z", timeAt: "2027-02-15T22:00:00Z", nextOnPlay: "a" })],
    }),
  });
  renderWithProviders(<DuelRoom matchId={7} />);
  const card = await screen.findByRole("group", { name: "Kapitäns-Bo1" });
  expect(within(card).getByRole("note")).toHaveTextContent("entscheidet die Ligaleitung");
  expect(within(card).queryByRole("button", { name: "Nach Zeit beenden" })).not.toBeInTheDocument();
});

test("a spectator sees tables and score but no reports or escalations", async () => {
  stub({ "GET /api/duel/7": view({ phase: "playing", tables: [running(1), running(2)], result: result({ winner: "", matchesA: 0, matchesB: 0, gamesA: 0, gamesB: 0 }) }) });
  renderWithProviders(<DuelRoom matchId={7} />);
  await screen.findByRole("group", { name: "Tisch 1" });
  expect(screen.queryByRole("button")).not.toBeInTheDocument();
  expect(screen.queryByRole("region", { name: "Judge rufen" })).not.toBeInTheDocument();
  expect(screen.queryByText(/Stand 41/)).not.toBeInTheDocument();
});

test("both teams confirm the current revision; an outdated confirmation shows as such", async () => {
  const review = view({
    phase: "review",
    viewer: { role: "team", side: "b", can: ["confirm", "dispute"] },
    tables: [1, 2, 3, 4].map((no) => table(no, { done: true, outcome: "a" })),
    result: result({ confirmed: { a: 41, b: 38 } }),
  });
  const calls = stub({ "GET /api/duel/7": review, "POST /api/duel/7": { ...review, seq: 42, result: result({ confirmed: { a: 41, b: 41 } }) } });
  const user = userEvent.setup();
  renderWithProviders(<DuelRoom matchId={7} />);
  const panel = await screen.findByRole("region", { name: "Ergebnis" });
  expect(within(panel).getByText("Glimmer Gang gewinnt")).toBeInTheDocument();
  expect(within(panel).getByText("Bestätigt")).toBeInTheDocument();
  expect(within(panel).getByText("Bestätigung veraltet")).toBeInTheDocument();
  await user.click(within(panel).getByRole("button", { name: "Ergebnis bestätigen" }));
  const dialog = await screen.findByRole("dialog", { name: "Ergebnis bestätigen?" });
  expect(dialog).toHaveTextContent("Stand 41: 3:1");
  await user.click(within(dialog).getByRole("button", { name: "Ergebnis bestätigen" }));
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "confirm", revision: 41 }]));
  await waitFor(() => expect(within(panel).queryByRole("button", { name: "Ergebnis bestätigen" })).not.toBeInTheDocument());
});

test("an admin confirms for a team only with a reason, naming the team and the revision", async () => {
  const review = view({
    phase: "review",
    viewer: { role: "admin", side: null, can: ["confirm"] },
    tables: [1, 2, 3, 4].map((no) => table(no, { done: true, outcome: "a" })),
    result: result({ confirmed: { a: 41, b: null } }),
  });
  const calls = stub({ "GET /api/duel/7": review, "POST /api/duel/7": { ...review, seq: 42 } });
  const user = userEvent.setup();
  renderWithProviders(<DuelRoom matchId={7} />);
  const panel = await screen.findByRole("region", { name: "Ergebnis" });
  expect(within(panel).queryByRole("button", { name: "Für Glimmer Gang bestätigen" })).not.toBeInTheDocument();
  await user.click(within(panel).getByRole("button", { name: "Für Funkenflug bestätigen" }));
  const dialog = await screen.findByRole("dialog", { name: "Ergebnis bestätigen?" });
  expect(dialog).toHaveTextContent("als Ligaleitung für Funkenflug");
  const send = within(dialog).getByRole("button", { name: "Ergebnis bestätigen" });
  expect(send).toBeDisabled();
  await user.type(within(dialog).getByLabelText("Begründung (Pflicht)"), "   ");
  expect(send).toBeDisabled();
  await user.type(within(dialog).getByLabelText("Begründung (Pflicht)"), "Manager per Mail bestätigt");
  await user.click(send);
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "confirm", team: "b", revision: 41, note: "Manager per Mail bestätigt" }]));
});

test("after a closed dispute a team confirms the new current revision, not the one it saw before", async () => {
  const review = (over: Partial<DuelView>) =>
    view({ phase: "review", viewer: { role: "team", side: "a", can: ["confirm", "dispute"] }, tables: [table(1, { done: true, outcome: "a" })], ...over });
  const calls = stub({ "GET /api/duel/7": review({ seq: 51, result: result({ revision: 50, confirmed: { a: null, b: null } }) }), "POST /api/duel/7": review({ seq: 52, result: result({ revision: 50, confirmed: { a: 50, b: null } }) }) });
  const user = userEvent.setup();
  renderWithProviders(<DuelRoom matchId={7} />);
  const panel = await screen.findByRole("region", { name: "Ergebnis" });
  expect(within(panel).getByText("Stand 50")).toBeInTheDocument();
  expect(within(panel).getAllByText("Nicht bestätigt")).toHaveLength(2);
  await user.click(within(panel).getByRole("button", { name: "Ergebnis bestätigen" }));
  const dialog = await screen.findByRole("dialog", { name: "Ergebnis bestätigen?" });
  expect(dialog).toHaveTextContent("Stand 50");
  expect(within(dialog).queryByRole("textbox")).not.toBeInTheDocument();
  await user.click(within(dialog).getByRole("button", { name: "Ergebnis bestätigen" }));
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "confirm", revision: 50 }]));
});

test("a confirm dialog keeps the revision it showed when a newer one arrives", async () => {
  const review = (revision: number, seq: number) =>
    view({ seq, phase: "review", viewer: { role: "team", side: "a", can: ["confirm"] }, tables: [table(1, { done: true, outcome: "a" })], result: result({ revision }) });
  const calls = stub({ "GET /api/duel/7": review(41, 41), "POST /api/duel/7": review(43, 44) });
  const user = userEvent.setup();
  renderWithProviders(<DuelRoom matchId={7} />);
  await user.click(await screen.findByRole("button", { name: "Ergebnis bestätigen" }));
  const dialog = await screen.findByRole("dialog", { name: "Ergebnis bestätigen?" });
  act(() => FakeEventSource.last.emit("state", review(43, 43)));
  await waitFor(() => expect(screen.getByRole("region", { name: "Ergebnis", hidden: true })).toHaveTextContent("Stand 43"));
  await user.click(within(dialog).getByRole("button", { name: "Ergebnis bestätigen" }));
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "confirm", revision: 41 }]));
});

test("a dispute needs a reason, stops confirming, and only an admin closes it", async () => {
  const review = (over: Partial<DuelView>) =>
    view({ phase: "review", tables: [table(1, { done: true, outcome: "a" })], result: result(), ...over });
  const calls = stub({
    "GET /api/duel/7": review({ viewer: { role: "team", side: "a", can: ["confirm", "dispute"] } }),
    "POST /api/duel/7": review({ seq: 50, viewer: { role: "team", side: "a", can: [] }, result: result({ disputed: true }) }),
  });
  const user = userEvent.setup();
  const { unmount } = renderWithProviders(<DuelRoom matchId={7} />);
  await user.click(await screen.findByRole("button", { name: "Ergebnis anfechten" }));
  const dialog = await screen.findByRole("dialog", { name: "Ergebnis anfechten?" });
  const send = within(dialog).getByRole("button", { name: "Ergebnis anfechten" });
  expect(send).toBeDisabled();
  await user.type(within(dialog).getByLabelText("Begründung"), "Spiel 2 an Tisch 3 falsch eingetragen");
  await user.click(send);
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "dispute", note: "Spiel 2 an Tisch 3 falsch eingetragen" }]));
  expect(await screen.findByText(/Das Ergebnis ist angefochten/)).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Ergebnis bestätigen" })).not.toBeInTheDocument();
  unmount();

  const admin = stub({
    "GET /api/duel/7": review({
      viewer: { role: "admin", side: null, can: ["close_dispute", "void", "game"] },
      result: result({ disputed: true, dispute: { at: "2027-02-15T21:30:00Z", team: "a", note: "Spiel 2 an Tisch 3 falsch eingetragen" } }),
    }),
    "POST /api/duel/7": review({ seq: 51 }),
  });
  renderWithProviders(<DuelRoom matchId={7} />);
  const note = await screen.findByRole("note");
  expect(note).toHaveTextContent("Einspruch von Glimmer Gang, 15.02.2027, 22:30");
  expect(note).toHaveTextContent("Spiel 2 an Tisch 3 falsch eingetragen");
  await user.click(await screen.findByRole("button", { name: "Einspruch schließen" }));
  await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Einspruch schließen" }));
  await waitFor(() => expect(posts(admin)).toEqual([{ type: "close_dispute", note: "" }]));
});

test("an admin records a no-show for a side after confirming, for the current revision", async () => {
  const calls = stub({
    "GET /api/duel/7": view({
      phase: "check_in",
      viewer: { role: "admin", side: null, can: ["no_show", "open", "reset"] },
      result: result({ matchesA: 0, matchesB: 0, gamesA: 0, gamesB: 0, winner: "", pointsA: 0, revision: 6 }),
    }),
    "POST /api/duel/7": view({ seq: 8, phase: "published" }),
  });
  const user = userEvent.setup();
  renderWithProviders(<DuelRoom matchId={7} />);
  await user.click(await screen.findByRole("button", { name: "Funkenflug nicht angetreten" }));
  const dialog = await screen.findByRole("dialog", { name: "Funkenflug als nicht angetreten werten?" });
  await user.click(within(dialog).getByRole("button", { name: "Funkenflug nicht angetreten" }));
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "no_show", team: "b", revision: 6 }]));
});

test("an admin voids a no-show only with a reason, for the current revision", async () => {
  const published = view({
    phase: "published",
    viewer: { role: "admin", side: null, can: ["void_no_show", "reset"] },
    result: result({ noShow: "b", winner: "a", revision: 8, publishedRevision: 8, final: true }),
  });
  const calls = stub({ "GET /api/duel/7": published, "POST /api/duel/7": view({ seq: 9, phase: "check_in" }) });
  const user = userEvent.setup();
  renderWithProviders(<DuelRoom matchId={7} />);
  expect(await screen.findByText("Funkenflug ist nicht angetreten.")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Nichtantreten aufheben" }));
  const dialog = await screen.findByRole("dialog", { name: "Nichtantreten von Funkenflug aufheben?" });
  const send = within(dialog).getByRole("button", { name: "Nichtantreten aufheben" });
  expect(send).toBeDisabled();
  await user.type(within(dialog).getByLabelText("Begründung"), "Team war da, Discord fiel aus");
  await user.click(send);
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "void_no_show", revision: 8, note: "Team war da, Discord fiel aus" }]));
});

test("a reopened no-show is no result for spectators, but teams still see it", async () => {
  const reopened = view({ phase: "review", tables: [table(1)], result: result({ noShow: "b", winner: "a" }) });
  stub({ "GET /api/duel/7": reopened });
  const spectator = renderWithProviders(<DuelRoom matchId={7} />);
  expect(await screen.findByRole("heading", { name: /Tisch 1/ })).toBeInTheDocument();
  expect(screen.queryByText(/nicht angetreten/)).not.toBeInTheDocument();
  spectator.unmount();
  stub({ "GET /api/duel/7": { ...reopened, viewer: { role: "team", side: "a", can: [] } } });
  renderWithProviders(<DuelRoom matchId={7} />);
  expect(await screen.findByText(/nicht angetreten/)).toBeInTheDocument();
});

test("a published result locks the reset until it is reopened", async () => {
  stub({
    "GET /api/duel/7": view({
      phase: "published",
      viewer: { role: "admin", side: null, can: ["game", "void", "reset"] },
      tables: [1, 2, 3, 4].map((no) => table(no, { done: true, outcome: "a" })),
      result: result({ publishedRevision: 41, final: true, confirmed: { a: 41, b: 41 } }),
    }),
  });
  renderWithProviders(<DuelRoom matchId={7} />);
  expect(await screen.findByText(/Zurücksetzen lässt sich der Raum erst/)).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Raum zurücksetzen" })).not.toBeInTheDocument();
});

test("an admin resets a room whose result is not published", async () => {
  const calls = stub({
    "GET /api/duel/7": view({ phase: "playing", viewer: { role: "admin", side: null, can: ["reset"] }, tables: [running(1)], result: result({ revision: 30 }) }),
    "POST /api/duel/7": view({ seq: 31 }),
  });
  const user = userEvent.setup();
  renderWithProviders(<DuelRoom matchId={7} />);
  await user.click(await screen.findByRole("button", { name: "Raum zurücksetzen" }));
  await user.click(within(await screen.findByRole("dialog", { name: "Matchraum zurücksetzen?" })).getByRole("button", { name: "Raum zurücksetzen" }));
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "reset" }]));
  expect(screen.queryByText(/Zurücksetzen lässt sich der Raum erst/)).not.toBeInTheDocument();
});

test("a team calls the league and a judge closes the call", async () => {
  const calls = stub({
    "GET /api/duel/7": view({ phase: "playing", viewer: { role: "team", side: "a", can: ["escalate"] }, tables: [running(1)], escalations: [] }),
    "POST /api/duel/7": view({ seq: 20, phase: "playing", viewer: { role: "team", side: "a", can: ["escalate"] }, tables: [running(1)], escalations: [{ seq: 20, at: "2027-02-15T19:10:00Z", team: "a", table: null, note: "Webcam weg", taken: false, mine: false, closed: false }] }),
  });
  const user = userEvent.setup();
  const { unmount } = renderWithProviders(<DuelRoom matchId={7} />);
  await user.type(await screen.findByLabelText("Was ist passiert?"), "Webcam weg");
  await user.click(screen.getByRole("button", { name: "Judge rufen" }));
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "escalate", table: 0, note: "Webcam weg" }]));
  expect(await screen.findByText("Webcam weg")).toBeInTheDocument();
  unmount();

  const judge = stub({
    "GET /api/duel/7": view({ phase: "playing", viewer: { role: "judge", side: null, can: ["close_escalation"] }, tables: [running(1)], escalations: [{ seq: 20, at: "2027-02-15T19:10:00Z", team: "a", table: 1, note: "Webcam weg", taken: false, mine: false, closed: false }] }),
    "POST /api/duel/7": view({ seq: 21 }),
  });
  renderWithProviders(<DuelRoom matchId={7} />);
  await user.click(await screen.findByRole("button", { name: /^Erledigen: .*Tisch 1/ }));
  const dialog = await screen.findByRole("dialog", { name: "Meldung erledigen?" });
  await user.type(within(dialog).getByLabelText("Notiz (optional)"), "Kamera wieder an");
  await user.click(within(dialog).getByRole("button", { name: "Erledigen" }));
  await waitFor(() => expect(posts(judge)).toEqual([{ type: "close_escalation", escalation: 20, note: "Kamera wieder an" }]));
});

test("a judge takes a call, and the room shows that someone is on it", async () => {
  const call = { seq: 20, at: "2027-02-15T19:10:00Z", team: "a" as const, table: 1, note: "Webcam weg", taken: false, mine: false, closed: false };
  const room = (over: Partial<typeof call>, role: "judge" | "team" = "judge") =>
    view({ seq: 21, phase: "playing", viewer: { role, side: role === "team" ? "a" : null, can: role === "judge" ? ["take_escalation", "close_escalation"] : [] }, tables: [running(1)], escalations: [{ ...call, ...over }] });
  const calls = stub({ "GET /api/duel/7": room({}), "POST /api/duel/7": { ...room({ taken: true, mine: true }), seq: 22 } });
  const user = userEvent.setup();
  const { unmount } = renderWithProviders(<DuelRoom matchId={7} />);
  await user.click(await screen.findByRole("button", { name: /^Übernehmen: .*Tisch 1/ }));
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "take_escalation", escalation: 20 }]));
  expect(await screen.findByText("Von dir übernommen")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: /^Übernehmen/ })).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: /^Erledigen/ })).toBeInTheDocument();
  unmount();

  stub({ "GET /api/duel/7": room({ taken: true }, "team") });
  renderWithProviders(<DuelRoom matchId={7} />);
  expect(await screen.findByText("Judge kümmert sich")).toBeInTheDocument();
});

test("a level championship duel asks for captains without saying whom the other named", async () => {
  const calls = stub({
    "GET /api/duel/7": view({
      phase: "decider",
      viewer: { role: "team", side: "a", can: ["captain"] },
      captainsNamed: { a: false, b: true },
      lineups: { a: { submitted: true, players: lineupPlayers(namesA, true) }, b: { submitted: true, players: lineupPlayers(namesB, false) } },
      tables: [1, 2, 3, 4].map((no) => table(no, { done: true, outcome: no % 2 ? "a" : "b" })),
      result: result({ matchesA: 2, matchesB: 2, gamesA: 4, gamesB: 4, winner: "", pointsA: 0, pointsB: 0 }),
    }),
    "GET /api/duel/7/options": options,
    "POST /api/duel/7": view({ seq: 30, phase: "decider" }),
  });
  const user = userEvent.setup();
  renderWithProviders(<DuelRoom matchId={7} />);
  const panel = await screen.findByRole("region", { name: "Kapitäns-Bo1" });
  expect(within(panel).getByText("Benannt")).toBeInTheDocument();
  await user.click(within(panel).getByRole("combobox", { name: "Kapitän und Deck" }));
  // Only the evening's lineup, each with the deck they played.
  expect((await screen.findAllByRole("option")).map((o) => o.textContent)).toEqual([
    "Anna Alt (Bernstein · Stahl)",
    "Ben Bär (Rubin · Saphir)",
    "Cem Cay (Amethyst · Smaragd)",
    "Dora Dahl (Bernstein · Rubin)",
  ]);
  await user.click(screen.getByRole("option", { name: "Ben Bär (Rubin · Saphir)" }));
  await user.click(within(panel).getByRole("button", { name: "Kapitän benennen" }));
  await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Kapitän benennen" }));
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "captain", player: 11 }]));
});

test("naming a captain says so when the roster can't be loaded", async () => {
  stub({ "GET /api/duel/7": view({ phase: "decider", viewer: { role: "admin", side: null, can: ["captain"] }, captainsNamed: { a: false, b: false } }) });
  renderWithProviders(<DuelRoom matchId={7} />);
  expect(await screen.findByText("Der Kader konnte nicht geladen werden.")).toBeInTheDocument();
});

test("a team can enter who starts a game and take it back, but not for game 1", async () => {
  const playing = (nextOnPlay: "a" | null) =>
    view({
      phase: "playing",
      viewer: { role: "team", side: "b", can: ["on_play", "game"] },
      tables: [running(1, { games: [{ no: 1, onPlay: "a", winner: "a" }], nextOnPlay, score: { a: 1, b: 0 } }), running(2)],
    });
  const calls = stub({ "GET /api/duel/7": playing(null), "POST /api/duel/7": { ...playing("a"), seq: 9 } });
  const user = userEvent.setup();
  renderWithProviders(<DuelRoom matchId={7} />);
  const card = await screen.findByRole("group", { name: "Tisch 1" });
  expect(within(screen.getByRole("group", { name: "Tisch 2" })).queryByRole("combobox")).not.toBeInTheDocument();
  expect(within(card).getByRole("combobox", { name: "Wer beginnt? (optional)" })).toHaveTextContent("Nicht eingetragen");
  await pick(user, "Wer beginnt? (optional)", "Anna Alt beginnt");
  await waitFor(() => expect(card).toHaveTextContent("Spiel 2 · Anna Alt ist auf dem Play"));
  await pick(user, "Wer beginnt? (optional)", "Nicht eingetragen");
  await waitFor(() =>
    expect(posts(calls)).toEqual([
      { type: "on_play", table: 1, game: 2, onPlay: "a" },
      { type: "on_play", table: 1, game: 2, onPlay: "" },
    ]),
  );
});

test("the captains settle who starts their Bo1 at the table; a team reports it at once", async () => {
  const decider = running(5, { blind: null, nextOnPlay: null, a: { player: person("Ben Bär") }, b: { player: person("Fee Fuchs") } });
  const calls = stub({
    "GET /api/duel/7": view({ phase: "decider", viewer: { role: "team", side: "a", can: ["game"] }, tables: [decider] }),
    "POST /api/duel/7": view({ seq: 33 }),
  });
  const user = userEvent.setup();
  renderWithProviders(<DuelRoom matchId={7} />);
  const card = await screen.findByRole("group", { name: "Kapitäns-Bo1" });
  expect(card).toHaveTextContent("Wer beginnt, klären die Kapitäne am Tisch");
  await user.click(within(card).getByRole("button", { name: "Spiel 1: Fee Fuchs gewinnt" }));
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "game", table: 5, game: 1, winner: "b" }]));
});

test("a published duel shows both full lists to everyone", async () => {
  stub({
    "GET /api/duel/7": view({
      phase: "published",
      lineups: { a: { submitted: true, players: lineupPlayers(namesA, true) }, b: { submitted: true, players: lineupPlayers(namesB, true) } },
      tables: [table(1, { done: true, outcome: "a" })],
      result: result({ final: true, publishedRevision: 41 }),
    }),
  });
  renderWithProviders(<DuelRoom matchId={7} />);
  const lineups = await screen.findByRole("region", { name: "Aufstellungen" });
  expect(within(lineups).getAllByText("Liste anzeigen")).toHaveLength(8);
  expect(screen.getByRole("region", { name: "Ergebnis" })).toHaveTextContent("Veröffentlicht");
});

test("an older view from the stream doesn't replace a newer one", async () => {
  const playing = view({ seq: 9, phase: "playing", tables: [running(1)] });
  stub({ "GET /api/duel/7": playing });
  renderWithProviders(<DuelRoom matchId={7} />);
  await screen.findByRole("group", { name: "Tisch 1" });
  act(() => FakeEventSource.last.emit("state", view({ seq: 10, phase: "playing", tables: [running(1), running(2)] })));
  expect(await screen.findByRole("group", { name: "Tisch 2" })).toBeInTheDocument();
  act(() => FakeEventSource.last.emit("state", view({ seq: 8, phase: "seating" })));
  expect(screen.getByRole("group", { name: "Tisch 2" })).toBeInTheDocument();
});

test("a stream the server refuses is reopened after a pause, and says so meanwhile", async () => {
  const calls = stub({ "GET /api/duel/7": view({ phase: "playing", tables: [running(1)] }) });
  renderWithProviders(<DuelRoom matchId={7} />);
  await screen.findByRole("group", { name: "Tisch 1" });
  const first = FakeEventSource.last;
  act(() => first.fail());
  expect(screen.getByRole("status")).toHaveTextContent("Verbindung unterbrochen");
  await waitFor(() => expect(FakeEventSource.instances).toHaveLength(2), { timeout: 2500 });
  expect(calls.filter((c) => c.url === "/api/duel/7").length).toBeGreaterThanOrEqual(2);
  act(() => FakeEventSource.last.open());
  expect(screen.queryByRole("status")).not.toBeInTheDocument();
});

test("a player concedes their own Bo3 after confirming, for the revision the dialog showed", async () => {
  const playing = view({
    phase: "playing",
    viewer: { role: "team", side: "a", can: ["game", "void", "concede"] },
    tables: [running(1, { games: [{ no: 1, onPlay: "a", winner: "a" }], nextOnPlay: "b", score: { a: 1, b: 0 } })],
    result: result({ revision: 12 }),
  });
  const calls = stub({ "GET /api/duel/7": playing, "POST /api/duel/7": { ...playing, seq: 9 } });
  const user = userEvent.setup();
  renderWithProviders(<DuelRoom matchId={7} />);
  const tableCard = await screen.findByRole("group", { name: "Tisch 1" });
  expect(within(tableCard).queryByRole("button", { name: "Emil Eck gibt auf" })).not.toBeInTheDocument();
  await user.click(within(tableCard).getByRole("button", { name: "Anna Alt gibt auf" }));
  const dialog = await screen.findByRole("dialog", { name: "Anna Alt gibt Tisch 1 auf?" });
  expect(dialog).toHaveTextContent("insgesamt zwei Spielgewinne");
  expect(dialog).toHaveTextContent("nicht für die ELO");
  expect(dialog).toHaveTextContent("Vorläufige Regel");
  await user.click(within(dialog).getByRole("button", { name: "Anna Alt gibt auf" }));
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "concede", table: 1, revision: 12, note: "" }]));
});

test("a conceded table shows the games as played and the counted score; the conceding side takes it back with a reason", async () => {
  const conceded = view({
    phase: "playing",
    viewer: { role: "team", side: "b", can: ["game", "void", "concede", "void_concession"] },
    tables: [
      running(1, {
        games: [{ no: 1, onPlay: "a", winner: "b" }],
        nextOnPlay: null,
        conceded: "b",
        done: true,
        outcome: "a",
        score: { a: 2, b: 1 },
      }),
    ],
    result: result({ revision: 15 }),
  });
  const calls = stub({ "GET /api/duel/7": conceded, "POST /api/duel/7": { ...conceded, seq: 20 } });
  const user = userEvent.setup();
  renderWithProviders(<DuelRoom matchId={7} />);
  const tableCard = await screen.findByRole("group", { name: "Tisch 1" });
  expect(within(tableCard).getByText("Anna Alt gewinnt durch Aufgabe")).toBeInTheDocument();
  expect(within(tableCard).getByText("Emil Eck hat aufgegeben · Gewertet 2:1")).toBeInTheDocument();
  expect(within(tableCard).getByText("Emil Eck gewinnt")).toBeInTheDocument();
  expect(within(tableCard).queryByRole("button", { name: "Letztes Spiel zurücknehmen" })).not.toBeInTheDocument();
  expect(within(tableCard).queryByRole("button", { name: /gibt auf/ })).not.toBeInTheDocument();
  await user.click(within(tableCard).getByRole("button", { name: "Aufgabe zurücknehmen" }));
  const dialog = await screen.findByRole("dialog", { name: "Aufgabe an Tisch 1 zurücknehmen?" });
  const send = within(dialog).getByRole("button", { name: "Aufgabe zurücknehmen" });
  expect(send).toBeDisabled();
  await user.type(within(dialog).getByLabelText("Begründung"), "Falscher Tisch");
  await user.click(send);
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "void_concession", table: 1, revision: 15, note: "Falscher Tisch" }]));
});

test("an admin concedes for either side, naming it; the other team cannot take back a concession", async () => {
  const playing = view({
    phase: "playing",
    viewer: { role: "admin", side: null, can: ["game", "void", "concede", "reset"] },
    tables: [running(1)],
    result: result({ revision: 30 }),
  });
  const calls = stub({ "GET /api/duel/7": playing, "POST /api/duel/7": { ...playing, seq: 40 } });
  const user = userEvent.setup();
  const { unmount } = renderWithProviders(<DuelRoom matchId={7} />);
  await user.click(await screen.findByRole("button", { name: "Emil Eck gibt auf" }));
  const dialog = await screen.findByRole("dialog", { name: "Emil Eck gibt Tisch 1 auf?" });
  await user.type(within(dialog).getByLabelText("Notiz (optional)"), "Verbindung weg");
  await user.click(within(dialog).getByRole("button", { name: "Emil Eck gibt auf" }));
  await waitFor(() => expect(posts(calls)).toEqual([{ type: "concede", table: 1, revision: 30, team: "b", note: "Verbindung weg" }]));
  unmount();

  stub({
    "GET /api/duel/7": view({
      phase: "playing",
      viewer: { role: "team", side: "a", can: ["game", "void", "concede", "void_concession"] },
      tables: [running(1, { conceded: "b", done: true, outcome: "a", nextOnPlay: null, score: { a: 2, b: 0 } })],
      result: result({ revision: 31 }),
    }),
  });
  renderWithProviders(<DuelRoom matchId={7} />);
  expect(await screen.findByText("Emil Eck hat aufgegeben · Gewertet 2:0")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Aufgabe zurücknehmen" })).not.toBeInTheDocument();
});
