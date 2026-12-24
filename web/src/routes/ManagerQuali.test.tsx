import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import App from "../App";
import type { ManagerQuali, QualiMatch } from "../api/managerQuali";
import type { Tournament } from "../api/quali";
import { renderWithProviders } from "../test/render";

afterEach(() => vi.unstubAllGlobals());

type Call = { method: string; url: string; body: unknown };

const tournament: Tournament = {
  id: 1,
  name: "Qualifikation Saison 3",
  slug: "qualifikation-saison-3",
  status: "setup",
  currentRound: 0,
  roundsTotal: 3,
  gamesPerMatch: 6,
  ratingSeasonId: null,
  format: "legacy",
  publicVisible: true,
  timerEndsAt: null,
  decksPublished: false,
  seasonName: "Saison 3",
  startsAt: "2026-12-12T09:00:00Z",
  registrationUntil: null,
  registrationOpen: false,
  roundMinutes: 60,
  info: null,
  participants: 2,
};

const players = ["Wolke Eins", "Wolke Zwei", "Wolke Drei", "Wolke Vier", "Wolke Fünf"].map((name, i) => ({
  id: i + 1,
  slug: name.toLowerCase().replace(" ", "-"),
  name,
  nickname: null,
  photoUrl: null as string | null,
  photoConsent: false,
  hasDeck: i === 0,
  editable: i !== 1,
}));

function quali(over: Partial<ManagerQuali> = {}): ManagerQuali {
  return {
    tournament,
    participant: { id: 11, seed: 1, checkedInAt: null, droppedAt: null },
    standing: null,
    canCheckIn: true,
    rosterEditable: true,
    decksEditable: true,
    canForce: false,
    minPlayers: 5,
    maxPlayers: 8,
    format: { legalSets: null, bannedCards: null },
    players,
    decks: [
      {
        slot: 1,
        id: 5,
        player: { id: 1, slug: "wolke-eins", name: "Wolke Eins" },
        name: "Bernstein",
        ink: "amber_steel",
        inks: ["amber", "steel"],
        cardCount: 60,
        valid: true,
        problems: [],
        list: "4 Mickey Mouse - Brave Little Tailor",
        submittedAt: "2026-11-07T10:00:00Z",
      },
    ],
    matches: [],
    ...over,
  };
}

const match: QualiMatch = {
  pairingId: 31,
  round: 1,
  table: 1,
  opponent: { slug: "federkiel-freiburg", name: "Federkiel Freiburg" },
  isA: true,
  status: "pending",
  current: true,
  result: null,
  own: null,
  theirsIn: false,
  theirs: null,
};

function fake(start: ManagerQuali | { tournament: null }) {
  const calls: Call[] = [];
  let state = start;
  const json = (b: unknown, status = 200) => Response.json(b, { status });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const sent = typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
      calls.push({ method, url, body: sent });
      if (url === "/api/auth/me") return json({ account: { id: 2, email: "quali@example.org", name: "Quali", roles: ["manager"] } });
      if (url === "/api/manager/teams") return json([{ slug: "wolkenschmiede-wuerzburg", name: "Wolkenschmiede Würzburg", logoUrl: null }]);
      const base = "/api/manager/team/wolkenschmiede-wuerzburg/quali";
      if (url === base) return json(state);
      const s = state as ManagerQuali;
      if (url === `${base}/checkin`) {
        state = { ...s, participant: { ...s.participant!, checkedInAt: sent.checkedIn ? "2026-11-08T10:00:00Z" : null } };
        return json(state);
      }
      if (url === `${base}/decks/check`)
        return json({ valid: false, total: 4, ink: "amber", inks: ["Amber"], problems: [], cards: [], ignored: [{ line: 2, text: "Ariel - On Human Legs" }] });
      if (url === `${base}/candidates?q=evi`) return json([{ id: 9, slug: "eva-ernst", name: "Eva Ernst", nickname: "Evi", lastTeam: { slug: "funkenflug", name: "Funkenflug Hamburg" } }]);
      if (url === `${base}/candidates?q=kaputt`) return json({ error: { code: "bad_request", message: "Fehler" } }, 400);
      if (url.startsWith(`${base}/candidates`)) return json([]);
      if (url === `${base}/add`) {
        state = { ...s, players: [...s.players, { ...s.players[1], id: sent.player, slug: "eva-ernst", name: "Eva Ernst" }] };
        return json(state);
      }
      if (url === `${base}/report`) {
        state = { ...s, matches: s.matches.map((m) => ({ ...m, status: "reported" as const, own: { gamesFor: sent.gamesFor, gamesAgainst: sent.gamesAgainst, intentionalDraw: sent.intentionalDraw, at: "2026-12-12T10:00:00Z" } })) };
        return json(state);
      }
      const photo = url.match(/\/players\/(\d+)\/(photo|photo-consent)$/);
      if (photo && method === "POST") {
        const change = photo[2] === "photo" ? { photoUrl: "/media/players/x?v=1" } : { photoConsent: sent.consent };
        state = { ...s, players: s.players.map((p) => (p.id === Number(photo[1]) ? { ...p, ...change } : p)) };
        return json(state);
      }
      return json({ error: { code: "not_found", message: "Gibt es nicht" } }, 404);
    }),
  );
  return calls;
}

const render = (route: string) => renderWithProviders(<App />, { route });
const posts = (calls: Call[]) => calls.filter((c) => c.method === "POST");

test("the Quali section shows only for a team in a tournament, with check-in, roster and decks", async () => {
  const calls = fake(quali());
  const user = userEvent.setup();
  render("/manager/quali");
  const nav = within(await screen.findByRole("navigation", { name: "Teambereich" }));
  expect(await nav.findByRole("link", { name: "Quali" })).toHaveAttribute("aria-current", "page");
  expect(screen.getByText(/Euer Team spielt in „Qualifikation Saison 3“/)).toBeInTheDocument();
  expect(screen.getByText("Wolke Fünf")).toBeInTheDocument();
  expect(screen.getByText("Bernstein")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Deck abgeben" })).toBeInTheDocument();

  await user.click(screen.getByRole("button", { name: "Aktionen für Wolke Eins" }));
  expect(await screen.findByRole("menuitem", { name: /Aus dem Kader nehmen/ })).toHaveAttribute("aria-disabled", "true");
  expect(screen.getByRole("menuitem", { name: "Bearbeiten" })).toBeInTheDocument();
  await user.keyboard("{Escape}");

  expect(screen.getAllByText(/Von einem anderen Team bekannt/)).toHaveLength(1);
  await user.click(screen.getByRole("button", { name: "Aktionen für Wolke Zwei" }));
  expect(await screen.findByRole("menuitem", { name: /Aus dem Kader nehmen/ })).toBeInTheDocument();
  expect(screen.queryByRole("menuitem", { name: "Bearbeiten" })).not.toBeInTheDocument();
  await user.keyboard("{Escape}");

  await user.click(screen.getByRole("button", { name: "Jetzt einchecken" }));
  expect(await screen.findByText("Eingecheckt am 08.11.2026, 11:00.")).toBeInTheDocument();
  expect(posts(calls)).toEqual([{ method: "POST", url: "/api/manager/team/wolkenschmiede-wuerzburg/quali/checkin", body: { checkedIn: true } }]);
});

test("the deck check names the lines it didn't count", async () => {
  fake(quali());
  const user = userEvent.setup();
  render("/manager/quali");
  await user.click(await screen.findByRole("button", { name: "Deck abgeben" }));
  const dialog = within(await screen.findByRole("dialog"));
  await user.click(dialog.getByLabelText("Deckliste"));
  await user.paste("4 Goofy - Ghost Hunter\nAriel - On Human Legs");
  expect(await dialog.findByText("Zeile 2: Ariel - On Human Legs")).toBeInTheDocument();
});

test("a manager adds a player the site knows through the search", async () => {
  const calls = fake(quali());
  const user = userEvent.setup();
  render("/manager/quali");
  await user.type(await screen.findByRole("combobox", { name: "Person aufnehmen" }), "evi");
  const option = await screen.findByRole("option", { name: /Eva Ernst/ });
  expect(option).toHaveTextContent("zuletzt Funkenflug Hamburg");
  await user.click(option);
  expect(await screen.findByText("Eva Ernst ist im Kader")).toBeInTheDocument();
  expect(within(screen.getByRole("region", { name: "Turnierkader" })).getByText("Eva Ernst")).toBeInTheDocument();
  expect(posts(calls)).toEqual([{ method: "POST", url: "/api/manager/team/wolkenschmiede-wuerzburg/quali/add", body: { player: 9 } }]);

  await user.click(screen.getByRole("button", { name: "Neue Person" }));
  expect(await screen.findByRole("dialog", { name: "Neue Person" })).toHaveTextContent(/noch keine Seite hier haben/);
});

test("a failed search doesn't say that nobody was found", async () => {
  fake(quali());
  const user = userEvent.setup();
  render("/manager/quali");
  const search = await screen.findByRole("combobox", { name: "Person aufnehmen" });
  await user.type(search, "niemand");
  expect(await screen.findByText(/Niemand gefunden/)).toBeInTheDocument();
  await user.clear(search);
  await user.type(search, "kaputt");
  expect(await screen.findByText(/Die Suche hat nicht geklappt/)).toBeInTheDocument();
  expect(screen.queryByText(/Niemand gefunden/)).not.toBeInTheDocument();
});

test("no one is added once the tournament runs", async () => {
  fake(quali({ rosterEditable: false }));
  render("/manager/quali");
  await screen.findByText("Wolke Fünf");
  expect(screen.queryByRole("combobox", { name: "Person aufnehmen" })).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Neue Person" })).not.toBeInTheDocument();
});

test("without a tournament the section stays hidden and the page says so", async () => {
  fake({ tournament: null });
  render("/manager/quali");
  expect(await screen.findByText("Euer Team spielt gerade in keinem Turnier.")).toBeInTheDocument();
  const nav = within(screen.getByRole("navigation", { name: "Teambereich" }));
  expect(nav.queryByRole("link", { name: "Quali" })).not.toBeInTheDocument();
});

test("a manager reports the current match, including an intentional draw", async () => {
  const calls = fake(quali({ tournament: { ...tournament, status: "running", currentRound: 1 }, rosterEditable: false, decksEditable: false, canCheckIn: false, matches: [match] }));
  const user = userEvent.setup();
  render("/manager/quali");
  expect(await screen.findByText("gegen Federkiel Freiburg")).toBeInTheDocument();
  expect(screen.getByText("Der Gegner hat noch nicht gemeldet.")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Deck abgeben" })).not.toBeInTheDocument();
  await user.type(screen.getByLabelText("Spiele für euch"), "4");
  await user.type(screen.getByLabelText("Spiele für den Gegner"), "2");
  await user.click(screen.getByRole("button", { name: "Melden" }));
  expect(await screen.findByText("Eure Meldung: 4:2")).toBeInTheDocument();

  await user.click(screen.getByLabelText("Abgesprochenes Unentschieden (ID)"));
  expect(screen.queryByLabelText("Spiele für euch")).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Meldung ändern" }));
  expect(await screen.findByText("Eure Meldung: abgesprochenes Unentschieden")).toBeInTheDocument();
  expect(posts(calls).map((c) => c.body)).toEqual([
    { pairing: 31, gamesFor: 4, gamesAgainst: 2, intentionalDraw: false },
    { pairing: 31, gamesFor: 0, gamesAgainst: 0, intentionalDraw: true },
  ]);
});

test("a manager uploads a photo and records the player's consent on the qualifier roster", async () => {
  vi.stubGlobal("URL", Object.assign(URL, { createObjectURL: () => "blob:x", revokeObjectURL: () => {} }));
  const calls = fake(quali());
  const user = userEvent.setup();
  render("/manager/quali");
  await user.click(await screen.findByRole("button", { name: "Aktionen für Wolke Eins" }));
  await user.click(await screen.findByRole("menuitem", { name: "Foto" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Foto von Wolke Eins" }));
  await user.upload(dialog.getByLabelText("Neues Foto"), new File(["x"], "x.png", { type: "image/png" }));
  await user.click(dialog.getByRole("button", { name: "Hochladen" }));
  expect(await screen.findByText("Foto gespeichert")).toBeInTheDocument();
  await user.click(dialog.getByRole("checkbox", { name: /mindestens 16 Jahre alt/ }));
  await user.click(dialog.getByRole("checkbox", { name: /hat mir gegenüber zugestimmt/ }));
  await user.click(dialog.getByRole("button", { name: "Foto freigeben" }));
  expect(await dialog.findByText(/Die Einwilligung ist eingetragen/)).toBeInTheDocument();
  const base = "/api/manager/team/wolkenschmiede-wuerzburg/quali/players/1";
  expect(posts(calls).map((c) => c.url)).toEqual([`${base}/photo`, `${base}/photo-consent`]);
  expect(posts(calls)[1].body).toEqual({ consent: true, over16: true });
  await user.click(dialog.getByRole("button", { name: "Fertig" }));
  expect(await screen.findByText("Foto öffentlich")).toBeInTheDocument();
});
