import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import App from "../App";
import type { DeckCheck, ManagerDeckMatches, ManagerDecks, OwnDeck } from "../api/managerDecks";
import { renderWithProviders } from "../test/render";

afterEach(() => vi.unstubAllGlobals());

type Call = { method: string; url: string; body: unknown };

const ref = {
  label: "Glimmer Gang vs Funkenflug Hamburg · Spieltag 5",
  stage: "regular" as const,
  matchdayNo: 5,
  scheduledAt: "2026-11-20T18:00:00Z",
  hasResult: false,
  published: false,
  isLive: false,
  isA: true,
  opponent: { slug: "funkenflug", name: "Funkenflug Hamburg" },
};

const list: ManagerDeckMatches = {
  season: { id: 3, name: "Saison 3" },
  slots: 3,
  matches: [
    { ...ref, id: 12, slots: 3, submitted: 1, opponentSubmitted: 0, deadline: "2026-11-20T17:00:00Z", editable: "full" },
    { ...ref, id: 11, label: "Kartenkobolde vs Glimmer Gang · Spieltag 1", matchdayNo: 1, scheduledAt: "2026-10-01T18:00:00Z", hasResult: true, published: true, isA: false, opponent: { slug: "kartenkobolde", name: "Kartenkobolde" }, slots: 3, submitted: 3, opponentSubmitted: 3, deadline: "2026-10-01T17:00:00Z", editable: "none" },
  ],
};

const anton: OwnDeck = {
  slot: 1,
  id: 70,
  player: { id: 1, slug: "anton-wolf", name: "Anton Wolf" },
  name: "Bernstein-Stahl",
  ink: "amber_steel",
  inks: ["Amber", "Steel"],
  cardCount: 60,
  submittedAt: "2026-11-19T10:00:00Z",
  late: false,
  valid: true,
  problems: [],
  list: "4 Goofy - Ghost Hunter",
  pdfUrl: "/api/manager/team/glimmer-gang/matches/12/decks/1/pdf",
  eligible: true,
};

const decks = (over: Partial<ManagerDecks> = {}): ManagerDecks => ({
  match: { ...ref, id: 12 },
  format: { legalSets: null, bannedCards: [] },
  deadline: "2026-11-20T17:00:00Z",
  inkRevealAt: "2026-11-20T17:30:00Z",
  editable: "full",
  revealed: false,
  canForce: false,
  canEdit: true,
  slots: 3,
  roster: [
    { id: 1, slug: "anton-wolf", name: "Anton Wolf" },
    { id: 2, slug: "bea-berg", name: "Bea Berg" },
    { id: 3, slug: "cem-celik", name: "Cem Çelik" },
  ],
  own: [anton],
  opponent: { submitted: 2, decks: null, lists: null },
  ...over,
});

const valid: DeckCheck = { valid: true, total: 60, ink: "emerald_ruby", inks: ["Emerald", "Ruby"], problems: [], cards: [], ignored: [] };
const tooFew: DeckCheck = { valid: false, total: 59, ink: "emerald_ruby", inks: ["Emerald", "Ruby"], problems: [{ code: "too_few", count: 59 }], cards: [], ignored: [] };

function fakeManager(state: ManagerDecks) {
  const calls: Call[] = [];
  const json = (b: unknown, status = 200) => Response.json(b, { status });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const sent = typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
      calls.push({ method, url, body: sent });
      const base = "/api/manager/team/glimmer-gang";
      switch (`${method} ${url}`) {
        case "GET /api/auth/me":
          return json({ account: { id: 7, email: "mo@example.org", name: "Mo", roles: ["manager"] } });
        case "GET /api/manager/teams":
          return json([{ slug: "glimmer-gang", name: "Glimmer Gang", logoUrl: null }]);
        case "GET /api/public/logos":
          return json({ teams: {} });
        case `GET ${base}/decks`:
          return json(list);
        case `GET ${base}/matches/12/decks`:
          return json(state);
        case `POST ${base}/matches/12/decks/check`:
          if (sent.list.startsWith("Ariel")) return json({ ...valid, ignored: [{ line: 1, text: "Ariel - On Human Legs" }] });
          return json(sent.list.startsWith("3") ? tooFew : valid);
        case `POST ${base}/matches/12/decks/2`: {
          const player = state.roster.find((p) => p.id === sent.player)!;
          state.own = [...state.own, { ...anton, slot: 2, id: 71, player, name: sent.name || null, ink: "emerald_ruby", list: sent.list }];
          return json(state);
        }
        case `POST ${base}/matches/12/decks/1/delete`:
          state.own = state.own.filter((d) => d.slot !== 1);
          return json(state);
      }
      return json({ error: { code: "not_found", message: "Gibt es nicht" } }, 404);
    }),
  );
  return calls;
}

const render = (route: string) => renderWithProviders(<App />, { route });

test("/manager/decks lists the team's matches with their deck status", async () => {
  fakeManager(decks());
  render("/manager/decks");
  const upcoming = within(await screen.findByRole("region", { name: "Anstehend" }));
  const link = upcoming.getByRole("link", { name: /gegen Funkenflug Hamburg/ });
  expect(link).toHaveAttribute("href", "/manager/decks/12");
  expect(within(link).getByText("1/3 Decks")).toBeInTheDocument();
  expect(within(link).getByText("Offen")).toBeInTheDocument();
  expect(within(link).getByText(/Abgabe bis 20\.11\.2026, 18:00/)).toBeInTheDocument();
  const played = within(screen.getByRole("region", { name: "Gespielt" }));
  expect(played.getByText("Abgeschlossen")).toBeInTheDocument();
  expect(played.getByText("3/3 Decks")).toBeInTheDocument();
});

test("a late deck cites the old penalties only up to Season 3", async () => {
  const warning = async (slots: number) => {
    fakeManager(decks({ slots, own: [], deadline: "2020-11-20T17:00:00Z" }));
    const { unmount } = render("/manager/decks/12");
    const own = within(await screen.findByRole("region", { name: "Eure Decks" }));
    await userEvent.click(own.getAllByRole("button", { name: "Deck abgeben" })[0]);
    const text = (await screen.findByText(/das Deck gilt als verspätet/)).textContent;
    unmount();
    return text;
  };
  expect(await warning(3)).toContain("Strafenkatalog 4.3.1");
  expect(await warning(4)).toBe("Die Abgabefrist ist vorbei; das Deck gilt als verspätet.");
});

test("the check names the lines it didn't count, even in a valid deck", async () => {
  fakeManager(decks({ own: [] }));
  const user = userEvent.setup();
  render("/manager/decks/12");
  const own = within(await screen.findByRole("region", { name: "Eure Decks" }));
  await user.click(own.getAllByRole("button", { name: "Deck abgeben" })[0]);
  const dialog = within(await screen.findByRole("dialog", { name: "Deck 1 abgeben" }));
  await user.click(dialog.getByLabelText("Deckliste"));
  await user.paste("Ariel - On Human Legs");
  expect(await dialog.findByText("Gültig")).toBeInTheDocument();
  expect(dialog.getByText("1 Zeile wurde nicht mitgezählt:")).toBeInTheDocument();
  expect(dialog.getByText("Zeile 1: Ariel - On Human Legs")).toBeInTheDocument();
  await user.clear(dialog.getByLabelText("Deckliste"));
  await user.paste("4 Mad Hatter - Unruly Eccentric");
  await waitFor(() => expect(dialog.queryByText(/nicht mitgezählt/)).not.toBeInTheDocument());
});

test("a manager pastes a list, sees it checked, and hands it in", async () => {
  const calls = fakeManager(decks());
  const user = userEvent.setup();
  render("/manager/decks/12");
  const own = within(await screen.findByRole("region", { name: "Eure Decks" }));
  expect(own.getByText("Anton Wolf")).toBeInTheDocument();
  expect(own.getByRole("link", { name: "Deck 1 als PDF" })).toHaveAttribute("href", anton.pdfUrl);
  expect(screen.getByText("Die Tintenfarben siehst du ab 20.11.2026, 18:30.")).toBeInTheDocument();
  expect(screen.getByText("2 von 3 Decks abgegeben.")).toBeInTheDocument();

  await user.click(own.getAllByRole("button", { name: "Deck abgeben" })[0]);
  const dialog = within(await screen.findByRole("dialog", { name: "Deck 2 abgeben" }));
  await user.click(dialog.getByLabelText("Wer spielt das Deck?"));
  expect(screen.queryByRole("option", { name: "Anton Wolf" })).not.toBeInTheDocument();
  await user.click(await screen.findByRole("option", { name: "Bea Berg" }));
  await user.type(dialog.getByLabelText("Deckname (optional)"), "Hutmacher");
  await user.click(dialog.getByLabelText("Deckliste"));
  await user.paste("3 Mad Hatter - Unruly Eccentric");
  expect(await dialog.findByText("59 Karten, es müssen mindestens 60 sein")).toBeInTheDocument();
  expect(dialog.getByText("Ungültig")).toBeInTheDocument();
  await user.clear(dialog.getByLabelText("Deckliste"));
  await user.paste("4 Mad Hatter - Unruly Eccentric");
  expect(await dialog.findByText("Gültig")).toBeInTheDocument();
  expect(dialog.queryByLabelText("Trotzdem speichern")).not.toBeInTheDocument();
  await user.click(dialog.getByRole("button", { name: "Speichern" }));

  expect(await screen.findByText("Deck gespeichert.")).toBeInTheDocument();
  expect(calls.find((c) => c.method === "POST" && c.url.endsWith("/decks/2"))?.body).toEqual({
    player: 2,
    name: "Hutmacher",
    list: "4 Mad Hatter - Unruly Eccentric",
  });
  expect(within(screen.getByRole("region", { name: "Eure Decks" })).getByText("Bea Berg")).toBeInTheDocument();
});

test("a deck is removed after confirming", async () => {
  const calls = fakeManager(decks());
  const user = userEvent.setup();
  render("/manager/decks/12");
  const own = within(await screen.findByRole("region", { name: "Eure Decks" }));
  await user.click(own.getByRole("button", { name: "Entfernen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Deck 1 entfernen?" }));
  await user.click(dialog.getByRole("button", { name: "Entfernen" }));
  expect(await screen.findByText("Deck entfernt.")).toBeInTheDocument();
  expect(calls.some((c) => c.method === "POST" && c.url.endsWith("/decks/1/delete"))).toBe(true);
  expect(within(screen.getByRole("region", { name: "Eure Decks" })).queryByText("Anton Wolf")).not.toBeInTheDocument();
});

test("once the inks are revealed, only empty slots can be filled and the opponent's inks show", async () => {
  fakeManager(
    decks({
      editable: "empty_only",
      revealed: true,
      opponent: { submitted: 2, decks: [{ slot: 1, ink: "amethyst_sapphire", inks: ["Amethyst", "Sapphire"] }, { slot: 2, ink: "ruby", inks: ["Ruby"] }], lists: null },
    }),
  );
  render("/manager/decks/12");
  const own = within(await screen.findByRole("region", { name: "Eure Decks" }));
  expect(own.queryByRole("button", { name: "Ändern" })).not.toBeInTheDocument();
  expect(own.queryByRole("button", { name: "Entfernen" })).not.toBeInTheDocument();
  expect(own.getAllByRole("button", { name: "Deck abgeben" })).toHaveLength(2);
  const opponent = within(screen.getByRole("region", { name: "Gegner: Funkenflug Hamburg" }));
  expect(opponent.getByText("Amethyst · Saphir")).toBeInTheDocument();
  expect(opponent.queryByText("Liste ansehen")).not.toBeInTheDocument();
  expect(screen.getByText("Nur leere Plätze")).toBeInTheDocument();
});

test("after the published result the opponent's lists are linked", async () => {
  fakeManager(
    decks({
      editable: "none",
      revealed: true,
      match: { ...ref, id: 12, hasResult: true, published: true },
      opponent: {
        submitted: 1,
        decks: [{ slot: 1, ink: "ruby", inks: ["Ruby"] }],
        lists: [{ slot: 1, deckId: 90, player: { slug: "fee", name: "Fee Funk" }, name: null, ink: "ruby", url: "/deck/90", pdfUrl: "/api/public/deck/90/pdf" }],
      },
    }),
  );
  render("/manager/decks/12");
  const opponent = within(await screen.findByRole("region", { name: "Gegner: Funkenflug Hamburg" }));
  expect(opponent.getByText("Fee Funk")).toBeInTheDocument();
  expect(opponent.getByRole("link", { name: "Liste ansehen" })).toHaveAttribute("href", "/deck/90");
  expect(opponent.getByRole("link", { name: "Deck 1 als PDF" })).toHaveAttribute("href", "/api/public/deck/90/pdf");
  expect(within(screen.getByRole("region", { name: "Eure Decks" })).queryByRole("button", { name: "Deck abgeben" })).not.toBeInTheDocument();
});

test("a rejected deck shows the reason and can be handed in again", async () => {
  fakeManager(decks({ editable: "empty_only", revealed: true, own: [{ ...anton, rejected: true, reason: "Zu wenig Karten" }] }));
  const user = userEvent.setup();
  render("/manager/decks/12");
  const own = within(await screen.findByRole("region", { name: "Eure Decks" }));
  expect(own.getByText("Abgelehnt")).toBeInTheDocument();
  expect(own.getByText("Die Ligaleitung hat das Deck abgelehnt: Zu wenig Karten")).toBeInTheDocument();
  expect(own.queryByRole("button", { name: "Ändern" })).not.toBeInTheDocument();
  expect(screen.getByRole("link", { name: "Zum Draft-Raum" })).toHaveAttribute("href", "/match/12");
  await user.click(own.getByRole("button", { name: "Neu einreichen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Deck 1 abgeben" }));
  expect(dialog.getByLabelText("Deckliste")).toHaveValue(anton.list);
});

test("a 2027 duel has four slots, the matchday's set, and flags a player no longer eligible", async () => {
  fakeManager(
    decks({
      slots: 4,
      format: { legalSets: null, bannedCards: [], setNo: 12 },
      own: [{ ...anton, eligible: false, problems: [{ code: "not_released", card: "Isabela Madrigal - Kind Cultivator" }], valid: false }],
    }),
  );
  render("/manager/decks/12");
  const own = within(await screen.findByRole("region", { name: "Eure Decks" }));
  expect(own.getByText("Deck 4")).toBeInTheDocument();
  expect(own.getAllByRole("button", { name: "Deck abgeben" })).toHaveLength(3);
  expect(own.getByText("Nicht spielberechtigt")).toBeInTheDocument();
  expect(own.getByText("Erst ab einem späteren Set legal als dem dieses Spiels: Isabela Madrigal - Kind Cultivator")).toBeInTheDocument();
  expect(screen.getByText(/Legal sind Karten bis Set 12, dem Set dieses Spieltags/)).toBeInTheDocument();
  expect(screen.getByText("2 von 4 Decks abgegeben.")).toBeInTheDocument();
});

test("a 2027 final takes its set from the finals weekend's opening day", async () => {
  fakeManager(decks({ slots: 4, format: { legalSets: null, bannedCards: [], setNo: 15, cutoff: "finals", cutoffDay: "2027-11-27" } }));
  render("/manager/decks/12");
  expect(await screen.findByText(/Legal sind Karten bis Set 15, dem Set zum Beginn des Finalwochenendes am 27\. November 2027/)).toBeInTheDocument();
  expect(screen.getByText(/Promokarten zählen als die Karte selbst/)).toBeInTheDocument();
});

test("a 2027 duel without a known set says no deck is valid", async () => {
  fakeManager(
    decks({
      slots: 4,
      format: { legalSets: null, bannedCards: [], cutoff: "relegation", noCutoff: true },
      own: [{ ...anton, problems: [{ code: "no_cutoff" }], valid: false }],
    }),
  );
  render("/manager/decks/12");
  const own = within(await screen.findByRole("region", { name: "Eure Decks" }));
  expect(own.getByText("Für dieses Spiel steht noch nicht fest, welches Set gilt.")).toBeInTheDocument();
  expect(screen.getByText(/Bis die Ligaleitung das klärt, ist kein Deck gültig/)).toBeInTheDocument();
  expect(screen.queryByText(/Legal sind Karten bis Set/)).not.toBeInTheDocument();
});

test("without the lineup right the decks are read-only", async () => {
  fakeManager(decks({ slots: 4, canEdit: false }));
  render("/manager/decks/12");
  const own = within(await screen.findByRole("region", { name: "Eure Decks" }));
  expect(own.getByText("Anton Wolf")).toBeInTheDocument();
  expect(own.queryByRole("button", { name: "Deck abgeben" })).not.toBeInTheDocument();
  expect(own.queryByRole("button", { name: "Ändern" })).not.toBeInTheDocument();
  expect(screen.getByText(/fehlt dir die Berechtigung für die Aufstellung/)).toBeInTheDocument();
});
