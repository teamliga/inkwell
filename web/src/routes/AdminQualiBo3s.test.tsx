import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import App from "../App";
import type { AdminPairing, AdminTournament, AdminTournamentDetail } from "../api/adminQuali";
import type { QualiBo3s } from "../api/adminQualiBo3s";
import { renderWithProviders } from "../test/render";

afterEach(() => vi.unstubAllGlobals());

type Call = { method: string; url: string; body: unknown };

const tournament: AdminTournament = {
  id: 1,
  slug: "qualifikation-saison-4",
  name: "Qualifikation Saison 4",
  seasonId: 4,
  seasonName: "Saison 4",
  startsAt: "2027-02-06T09:00:00Z",
  ratingSeasonId: 4,
  ratingSeasonName: "Saison 4",
  format: "dach2027",
  registrationUntil: null,
  registrationOpen: false,
  public: true,
  roundsTotal: 3,
  roundMinutes: 60,
  info: "",
  status: "complete",
  currentRound: 1,
  participants: 2,
  pending: 0,
  createdAt: "2027-01-01T10:00:00Z",
  finishedAt: "2027-02-06T15:00:00Z",
};

const pairing: AdminPairing = {
  reportConflict: false,
  id: 31,
  table: 1,
  teamA: "Wolkenschmiede Würzburg",
  aParticipantId: 11,
  bParticipantId: 12,
  teamB: "Federkiel Freiburg",
  slugA: "wolkenschmiede-wuerzburg",
  slugB: "federkiel-freiburg",
  aGameWins: 4,
  bGameWins: 2,
  intentionalDraw: false,
  resultStatus: "confirmed",
  outcome: "a",
  matchId: null,
  draftPhase: null,
  spectator: null,
  reportA: null,
  reportB: null,
} as AdminPairing;

const detail: AdminTournamentDetail = {
  tournament,
  participants: [],
  rounds: [{ round: 1, status: "complete", startedAt: "2027-02-06T09:00:00Z", timerEndsAt: null, pairings: [pairing] }],
  standings: [],
  registrations: [],
  rating: { locked: true, assignment: null },
  conflicts: 0,
  canStartRound: false,
  blocked: "finished",
  canFinish: false,
};

const table1 = { table: 1, kind: "table" as const, status: "completed" as const, playerA: 101, playerB: 201, gamesA: 2, gamesB: 1, winner: "a" as const };

function bo3s(over: Partial<QualiBo3s> = {}): QualiBo3s {
  return {
    pairing: 31,
    tournament: 1,
    seasonId: 4,
    ratingSeasonId: 4,
    format: "dach2027",
    round: 1,
    status: "confirmed",
    gamesA: 4,
    gamesB: 2,
    a: { participant: 11, teamId: 1, teamName: "Wolkenschmiede Würzburg", roster: [{ id: 101, name: "Anna Amsel" }, { id: 102, name: "Ben Buche" }] },
    b: { participant: 12, teamId: 2, teamName: "Federkiel Freiburg", roster: [{ id: 201, name: "Cora Cedar" }, { id: 202, name: "Dino Distel" }] },
    currentRevision: 0,
    revisions: [],
    ...over,
  };
}

const revision1 = { revision: 1, reason: null, enteredBy: 1, enteredAt: "2027-02-06T16:00:00Z", tables: [table1] };

function fake(start: QualiBo3s, post?: (body: Record<string, unknown>) => Response) {
  const calls: Call[] = [];
  let state = start;
  const json = (b: unknown, status = 200) => Response.json(b, { status });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const sent = typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
      calls.push({ method, url, body: sent });
      if (url === "/api/auth/me") return json({ account: { id: 1, email: "kim@example.org", name: "Kim", roles: ["admin"] } });
      if (url === "/api/admin/quali") return json({ tournaments: [tournament] });
      if (url === "/api/admin/quali/1") return json(detail);
      if (url === "/api/admin/quali/pairings/31/bo3s") {
        if (method === "GET") return json(state);
        if (post) return post(sent);
        const rev = state.currentRevision + 1;
        state = { ...state, currentRevision: rev, revisions: [...state.revisions, { revision: rev, reason: sent.reason || null, enteredBy: 1, enteredAt: "2027-02-07T10:00:00Z", tables: sent.tables }] };
        return json({ ...state, revision: rev, created: true });
      }
      if (url === "/api/admin/seasons") return json({ seasons: [], sets: [] });
      return json({ error: { code: "not_found", message: "Gibt es nicht" } }, 404);
    }),
  );
  return {
    calls,
    set: (next: QualiBo3s) => {
      state = next;
    },
  };
}

const render = () => renderWithProviders(<App />, { route: "/admin/qualifikation" });
const posts = (calls: Call[]) => calls.filter((c) => c.method === "POST");

async function pick(user: ReturnType<typeof userEvent.setup>, scope: ReturnType<typeof within>, label: string, option: string) {
  await user.click(scope.getByRole("combobox", { name: label }));
  await user.click(await screen.findByRole("option", { name: option }));
}

test("a legacy qualifier keeps its page: no Bo3 column, no capture card, no actions once finished", async () => {
  const { calls } = fake(bo3s({ format: "legacy", ratingSeasonId: null }));
  render();
  expect(await screen.findByRole("heading", { name: "Qualifikation Saison 4" })).toBeInTheDocument();
  await vi.waitFor(() => expect(calls.some((c) => c.url === "/api/admin/quali/pairings/31/bo3s")).toBe(true));
  expect(screen.queryByRole("columnheader", { name: "Einzel" })).not.toBeInTheDocument();
  expect(screen.queryByText("Einzelergebnisse für die ELO")).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: /Aktionen für Wolkenschmiede/ })).not.toBeInTheDocument();
  expect(calls.filter((c) => c.url === "/api/admin/quali/pairings/31/bo3s")).toHaveLength(1);
});

test("a missing capture is flagged, and the admin enters each Bo3 by hand, provisionally", async () => {
  const { calls } = fake(bo3s());
  const user = userEvent.setup();
  render();
  const card = (await screen.findByText("Einzelergebnisse für die ELO")).closest("div.flex-col") as HTMLElement;
  expect(within(card).getByText("ELO vorläufig")).toBeInTheDocument();
  expect(await screen.findByText("Es fehlen:")).toBeInTheDocument();
  expect(screen.getByRole("columnheader", { name: "Einzel" })).toBeInTheDocument();
  expect(screen.getByText("Fehlt").closest("tr")).toHaveTextContent("Wolkenschmiede Würzburg – Federkiel Freiburg");

  await user.click(screen.getByRole("button", { name: "Einzelergebnisse: Wolkenschmiede Würzburg – Federkiel Freiburg" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Einzelergebnisse Wolkenschmiede Würzburg – Federkiel Freiburg" }));
  expect(dialog.getByText(/Vorläufig, bis der Ligarat entscheidet/)).toBeInTheDocument();
  expect(dialog.getByText(/Teamergebnis zum Vergleich: 4:2/)).toBeInTheDocument();
  expect(dialog.getByText(/Noch nicht erfasst/)).toBeInTheDocument();
  expect(dialog.getByLabelText("Tisch 1: Spiele Wolkenschmiede Würzburg")).toHaveValue(null);

  await pick(user, dialog, "Tisch 1: Spieler Wolkenschmiede Würzburg", "Anna Amsel");
  await pick(user, dialog, "Tisch 1: Spieler Federkiel Freiburg", "Cora Cedar");
  await pick(user, dialog, "Tisch 1: Ausgang", "Gespielt");
  await user.type(dialog.getByLabelText("Tisch 1: Spiele Wolkenschmiede Würzburg"), "1");
  await user.type(dialog.getByLabelText("Tisch 1: Spiele Federkiel Freiburg"), "2");
  await pick(user, dialog, "Tisch 1: Sieger", "Wolkenschmiede Würzburg");
  await user.click(dialog.getByRole("button", { name: "Erfassen" }));
  expect(await dialog.findByText(/Sieger und Spielstand passen nicht zusammen/)).toBeInTheDocument();
  expect(posts(calls)).toHaveLength(0);

  await pick(user, dialog, "Tisch 1: Sieger", "Federkiel Freiburg");
  await user.click(dialog.getByRole("button", { name: "Tisch hinzufügen" }));
  await pick(user, dialog, "Tisch 2: Ausgang", "Aufgegeben / nicht angetreten");
  await user.type(dialog.getByLabelText("Tisch 2: Spiele Wolkenschmiede Würzburg"), "0");
  await user.type(dialog.getByLabelText("Tisch 2: Spiele Federkiel Freiburg"), "0");
  await pick(user, dialog, "Tisch 2: Aufgegeben von", "Federkiel Freiburg");
  await user.click(dialog.getByRole("button", { name: "Erfassen" }));

  expect(await screen.findByText("Einzelergebnisse gespeichert (Version 1).")).toBeInTheDocument();
  expect(posts(calls)).toEqual([
    {
      method: "POST",
      url: "/api/admin/quali/pairings/31/bo3s",
      body: {
        tournamentId: 1,
        baseRevision: 0,
        reason: "",
        tables: [
          { table: 1, kind: "table", status: "completed", playerA: 101, playerB: 201, gamesA: 1, gamesB: 2, winner: "b" },
          { table: 2, kind: "table", status: "forfeit", playerA: null, playerB: null, gamesA: 0, gamesB: 0, forfeitBy: "b" },
        ],
      },
    },
  ]);
  expect(await screen.findByText("Alle gespielten Begegnungen sind erfasst.")).toBeInTheDocument();
});

test("a Bo3 ahead 1:0 when the time ran out is entered as a win, not as a draw", async () => {
  const { calls } = fake(bo3s());
  const user = userEvent.setup();
  render();
  await user.click(await screen.findByRole("button", { name: "Einzelergebnisse: Wolkenschmiede Würzburg – Federkiel Freiburg" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Einzelergebnisse Wolkenschmiede Würzburg – Federkiel Freiburg" }));
  await pick(user, dialog, "Tisch 1: Spieler Wolkenschmiede Würzburg", "Anna Amsel");
  await pick(user, dialog, "Tisch 1: Spieler Federkiel Freiburg", "Cora Cedar");
  await pick(user, dialog, "Tisch 1: Ausgang", "Gespielt");
  await user.type(dialog.getByLabelText("Tisch 1: Spiele Wolkenschmiede Würzburg"), "1");
  await user.type(dialog.getByLabelText("Tisch 1: Spiele Federkiel Freiburg"), "0");
  await pick(user, dialog, "Tisch 1: Sieger", "Unentschieden (Zeit)");
  await user.click(dialog.getByRole("button", { name: "Erfassen" }));
  expect(await dialog.findByText(/es gewinnt, wer mehr Spiele hat, auch 1:0 nach Zeit/)).toBeInTheDocument();
  expect(posts(calls)).toHaveLength(0);

  await pick(user, dialog, "Tisch 1: Sieger", "Wolkenschmiede Würzburg");
  await user.click(dialog.getByRole("button", { name: "Erfassen" }));
  expect(await screen.findByText("Einzelergebnisse gespeichert (Version 1).")).toBeInTheDocument();
  expect(posts(calls)).toEqual([
    expect.objectContaining({
      body: expect.objectContaining({ tables: [{ table: 1, kind: "table", status: "completed", playerA: 101, playerB: 201, gamesA: 1, gamesB: 0, winner: "a" }] }),
    }),
  ]);
});

test("a correction needs a reason, shows the history, and a stale save asks to reload", async () => {
  const later = { revision: 2, reason: "Spieler vertauscht", enteredBy: 2, enteredAt: "2027-02-07T09:00:00Z", tables: [{ ...table1, playerA: 102 }] };
  const server = fake(bo3s({ currentRevision: 1, revisions: [revision1] }), () => {
    server.set(bo3s({ currentRevision: 2, revisions: [revision1, later] }));
    return Response.json({ error: { code: "stale", message: "Die Einzelergebnisse wurden inzwischen geändert. Bitte neu laden.", field: "baseRevision" } }, { status: 409 });
  });
  const user = userEvent.setup();
  render();
  const row = (await screen.findByText("Erfasst")).closest("tr")!;
  await user.click(within(row).getByRole("button", { name: "Aktionen für Wolkenschmiede Würzburg gegen Federkiel Freiburg" }));
  expect(screen.queryByRole("menuitem", { name: "Ergebnis eintragen" })).not.toBeInTheDocument();
  await user.click(await screen.findByRole("menuitem", { name: "Einzelergebnisse" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Einzelergebnisse Wolkenschmiede Würzburg – Federkiel Freiburg" }));

  const history = within(dialog.getByRole("list", { name: "Verlauf" }));
  expect(history.getByText("Version 1")).toBeInTheDocument();
  expect(history.getByText("Ersterfassung")).toBeInTheDocument();
  expect(history.getByText("Tisch 1: Anna Amsel 2:1 Cora Cedar · Sieger Wolkenschmiede Würzburg")).toBeInTheDocument();
  expect(dialog.getByLabelText("Tisch 1: Spiele Wolkenschmiede Würzburg")).toHaveValue(2);

  const save = dialog.getByRole("button", { name: "Korrektur speichern" });
  await user.clear(dialog.getByLabelText("Tisch 1: Spiele Federkiel Freiburg"));
  await user.type(dialog.getByLabelText("Tisch 1: Spiele Federkiel Freiburg"), "0");
  expect(save).toBeDisabled();
  await user.type(dialog.getByLabelText("Begründung der Korrektur"), "Tippfehler");
  await user.click(save);

  expect(await dialog.findByText(/Inzwischen hat jemand Version 2 gespeichert/)).toBeInTheDocument();
  expect(posts(server.calls).at(-1)!.body).toMatchObject({ baseRevision: 1, reason: "Tippfehler", tables: [{ gamesA: 2, gamesB: 0 }] });
  expect(dialog.getByRole("button", { name: "Korrektur speichern" })).toBeDisabled();

  await user.click(dialog.getByRole("button", { name: "Neu laden" }));
  expect(await dialog.findByText("Spieler vertauscht")).toBeInTheDocument();
  expect(dialog.queryByText(/Inzwischen hat jemand/)).not.toBeInTheDocument();
  expect(dialog.getByLabelText("Tisch 1: Spiele Federkiel Freiburg")).toHaveValue(1);
  expect(dialog.getByRole("combobox", { name: "Tisch 1: Spieler Wolkenschmiede Würzburg" })).toHaveTextContent("Ben Buche");
});

test("a qualifier rated for no season says so instead of offering the form", async () => {
  fake(bo3s({ ratingSeasonId: null }));
  const user = userEvent.setup();
  render();
  await user.click(await screen.findByRole("button", { name: "Einzelergebnisse: Wolkenschmiede Würzburg – Federkiel Freiburg" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByText(/keine ELO-Saison gesetzt/)).toBeInTheDocument();
  expect(dialog.queryByRole("button", { name: "Erfassen" })).not.toBeInTheDocument();
});
