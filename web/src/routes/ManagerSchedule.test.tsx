import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import App from "../App";
import type { Role } from "../api/auth";
import type { ChatMessage, MatchChat, MatchSchedule, TeamSchedule } from "../api/managerSchedule";
import { renderWithProviders } from "../test/render";

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

type Call = { method: string; url: string; body: unknown };

const match = {
  id: 132,
  label: "Mondlicht Mainz vs Glimmer Gang · Spieltag 7",
  stage: "regular" as const,
  matchdayNo: 7,
  opponent: { slug: "mondlicht-mainz", name: "Mondlicht Mainz" },
  isA: false,
  hasResult: false,
  scheduledAt: null,
  window: { from: "2026-11-29T23:00:00Z", to: "2026-12-13T23:00:00Z" },
  respondBy: "2026-11-24T23:00:00Z",
  agreementOnly: false,
  provisional: false,
};

const list = (): TeamSchedule => ({
  season: { id: 2, name: "Saison 2" },
  calendarUrl: "https://liga.example/calendar.ics?team=glimmer-gang",
  slots: [{ id: 5, startsAt: "2026-12-02T17:00:00Z", endsAt: "2026-12-02T21:00:00Z", note: "Mittwochabend" }],
  matches: [
    { ...match, status: "awaiting_us", makeup: null },
    { ...match, id: 140, label: "x", matchdayNo: 8, opponent: { slug: "kartenkobolde", name: "Kartenkobolde" }, scheduledAt: "2026-12-16T18:30:00Z", status: "fixed", makeup: null },
  ],
});

const detail = (): MatchSchedule => ({
  match,
  window: match.window,
  respondBy: match.respondBy,
  scheduledAt: null,
  canPropose: true,
  proposals: [
    {
      id: 1,
      startsAt: "2026-12-03T18:30:00Z",
      status: "pending",
      mine: false,
      byDefault: false,
      respondBy: "2026-11-24T23:00:00Z",
      createdAt: "2026-11-08T13:00:00Z",
      createdBy: "Lea",
      decidedAt: null,
    },
  ],
  ownSlots: [],
  opponentSlots: [{ id: 9, startsAt: "2026-12-03T17:00:00Z", endsAt: "2026-12-03T22:00:00Z", note: "Donnerstag" }],
  busy: [],
  league: {
    perDay: 2,
    matches: [
      { matchId: 150, label: "Lore Owls vs Kartenkobolde · Spieltag 7", scheduledAt: "2026-11-30T18:00:00Z" },
      { matchId: 151, label: "Tintenfische Köln vs Funkenflug Hamburg · Spieltag 7", scheduledAt: "2026-11-30T19:30:00Z" },
      { matchId: 152, label: "Federkiele vs Nachtfalter · Spieltag 7", scheduledAt: "2026-12-04T18:00:00Z" },
    ],
    proposals: [{ matchId: 153, label: "Sternenstaub vs Runenrat · Spieltag 7", startsAt: "2026-12-04T19:30:00Z" }],
    streamers: [
      { streamer: "Lumi", startsAt: "2026-12-03T17:00:00Z", endsAt: "2026-12-03T22:00:00Z" },
      { streamer: null, startsAt: "2026-12-05T13:00:00Z", endsAt: "2026-12-05T19:00:00Z" },
    ],
  },
  postponed: false,
  makeup: null,
  awaitingRuling: false,
});

const message = (id: number, body: string, over: Partial<ChatMessage> = {}): ChatMessage => ({
  id,
  body,
  createdAt: "2026-11-08T13:05:00Z",
  mine: false,
  author: { name: "Admin", team: null },
  ...over,
});

function fake({ roles = ["manager"] as Role[] } = {}) {
  const calls: Call[] = [];
  const schedule = list();
  const match = detail();
  const chat: MatchChat = { canWrite: true, messages: [message(1, "Bitte einigt euch bis zum 24.11.")] };
  const json = (b: unknown, status = 200) => Response.json(b, { status });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const sent = typeof init?.body === "string" ? JSON.parse(init.body) : init?.body;
      calls.push({ method, url, body: sent });
      if (url === "/api/auth/me") return json({ account: { id: 7, email: "mo@example.org", name: "Mo", roles } });
      if (url === "/api/manager/teams") return json([{ slug: "glimmer-gang", name: "Glimmer Gang", logoUrl: null }]);
      if (url === "/api/public/logos") return json({ teams: {} });
      if (url === "/api/public/matches?season=current") {
        const day = (no: number, dateFrom: string, dateTo: string) => ({ id: no, season: 2, no, dateFrom, dateTo, setNo: null });
        const matchdays = [day(6, "2026-11-16", "2026-11-29"), day(7, "2026-11-30", "2026-12-13"), day(8, "2026-12-14", "2026-12-27")];
        return json({ matches: [], generatedAt: 0, season: 2, currentSeason: 2, seasonOptions: [], matchdays });
      }
      const base = "/api/manager/team/glimmer-gang";
      if (url === `${base}/schedule`) return json(schedule);
      if (url === `${base}/schedule/slots`) {
        if (!sent.startsAt) return json({ error: { code: "bad_request", message: "Bitte gib an, ab wann ihr könnt.", field: "startsAt" } }, 400);
        schedule.slots.push({ id: 6, startsAt: "2026-12-05T13:00:00Z", endsAt: "2026-12-05T19:00:00Z", note: sent.note || null });
        return json(schedule);
      }
      if (url === `${base}/schedule/slots/5/delete`) {
        schedule.slots = schedule.slots.filter((s) => s.id !== 5);
        return json(schedule);
      }
      if (url === `${base}/matches/132/schedule`) return json(match);
      if (url === `${base}/matches/132/schedule/propose`) {
        if (sent.startsAt === "2026-12-01T19:00") return json({ error: { code: "conflict", message: "Wähl einen späteren Termin.", field: "startsAt" } }, 409);
        match.proposals.unshift({ ...match.proposals[0], id: 2, startsAt: "2026-12-05T14:00:00Z", mine: true });
        return json(match);
      }
      if (url === `${base}/matches/132/schedule/1/accept`) {
        match.proposals[0] = { ...match.proposals[0], status: "accepted" };
        match.scheduledAt = match.proposals[0].startsAt;
        match.canPropose = false;
        return json(match);
      }
      if (url === `${base}/matches/132/chat` && method === "GET") return json(chat);
      if (url === `${base}/matches/132/chat`) {
        const msg = message(2, sent.body, { mine: true, author: { name: "Mo", team: { slug: "glimmer-gang", name: "Glimmer Gang" } } });
        chat.messages.push(msg);
        return json(msg);
      }
      if (url === `${base}/matches/132/chat/1/delete`) {
        chat.messages = chat.messages.filter((m) => m.id !== 1);
        return new Response(null, { status: 204 });
      }
      return json({ error: { code: "not_found", message: "Gibt es nicht" } }, 404);
    }),
  );
  return calls;
}

const render = (route: string) => renderWithProviders(<App />, { route });

test("the list shows each match's state, links its page and offers the calendar", async () => {
  fake();
  render("/manager/termine");
  const matches = within(await screen.findByRole("region", { name: "Spiele" }));
  const first = matches.getByRole("link", { name: /gegen Mondlicht Mainz/ });
  expect(first).toHaveAttribute("href", "/manager/termine/132");
  expect(within(first).getByText("Antwort nötig")).toBeInTheDocument();
  expect(within(first).getByText(/Frist: 25\.11\.2026, 00:00/)).toBeInTheDocument();
  expect(within(first).getByText("Spieltag 7")).toBeInTheDocument();
  expect(within(first).getByText("Mo., 30.11. – So., 13.12.2026")).toBeInTheDocument();
  expect(within(matches.getByRole("link", { name: /Kartenkobolde/ })).getByText("Termin steht")).toBeInTheDocument();
  const calendar = within(screen.getByRole("region", { name: "Kalender" }));
  expect(calendar.getByRole("link", { name: "Kalender abonnieren" })).toHaveAttribute("href", "webcal://liga.example/calendar.ics?team=glimmer-gang");
  expect(calendar.getByRole("link", { name: "Als Datei laden" })).toHaveAttribute("href", "https://liga.example/calendar.ics?team=glimmer-gang");
});

test("the coming matchdays stand by the availability form with their dates", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true, now: new Date("2026-12-13T22:30:00Z") });
  fake();
  render("/manager/termine");
  const slots = within(await screen.findByRole("region", { name: "Wann wir können" }));
  const days = within(await slots.findByRole("region", { name: "Die nächsten Spieltage" })).getAllByRole("listitem");
  expect(days.map((d) => d.textContent?.replace(/\u00a0/g, " "))).toEqual(["Spieltag 7Mo., 30.11. – So., 13.12.2026läuft", "Spieltag 8Mo., 14.12. – So., 27.12.2026"]);
});

test("slots are added in German time and deleted", async () => {
  const calls = fake();
  const user = userEvent.setup();
  render("/manager/termine");
  const slots = within(await screen.findByRole("region", { name: "Wann wir können" }));
  expect(slots.getByText("Mittwochabend")).toBeInTheDocument();
  await user.click(slots.getByRole("button", { name: "Zeitfenster eintragen" }));
  expect(calls.some((c) => c.url.endsWith("/schedule/slots"))).toBe(false);

  await user.type(slots.getByLabelText("Von"), "2026-12-05T14:00");
  await user.clear(slots.getByLabelText("Bis"));
  await user.type(slots.getByLabelText("Bis"), "2026-12-05T20:00");
  await user.type(slots.getByLabelText("Notiz (optional)"), " Samstag ");
  await user.click(slots.getByRole("button", { name: "Zeitfenster eintragen" }));
  await vi.waitFor(() => expect(slots.getByText("Samstag")).toBeInTheDocument());
  expect(calls.find((c) => c.url.endsWith("/schedule/slots"))?.body).toEqual({ startsAt: "2026-12-05T14:00", endsAt: "2026-12-05T20:00", note: "Samstag" });

  await user.click(slots.getByRole("button", { name: /Zeitfenster Mi\., 02\.12\., 18:00–22:00 löschen/ }));
  await vi.waitFor(() => expect(slots.queryByText("Mittwochabend")).not.toBeInTheDocument());
});

test("the opponent's proposal is accepted after confirming, and the date shows", async () => {
  const calls = fake();
  const user = userEvent.setup();
  render("/manager/termine/132");
  const proposals = within(await screen.findByRole("region", { name: "Vorschläge" }));
  expect(proposals.getByText("Vorschlag von Mondlicht Mainz von Lea")).toBeInTheDocument();
  expect(screen.getByText("Mo., 30.11. – So., 13.12.2026")).toBeInTheDocument();
  expect(proposals.getByText(/^Spieltag 7: Mo\., 30\.11\. – So\., 13\.12\.2026\. Deutsche Zeit\./)).toBeInTheDocument();
  expect(screen.getByText("Noch kein Termin")).toBeInTheDocument();
  await user.click(proposals.getByRole("button", { name: "Annehmen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Diesen Termin annehmen?" }));
  await user.click(dialog.getByRole("button", { name: "Annehmen" }));
  await vi.waitFor(() => expect(screen.getByText("Termin: Do., 03.12., 19:30")).toBeInTheDocument());
  expect(within(screen.getByRole("region", { name: "Vorschläge" })).getByText("Angenommen")).toBeInTheDocument();
  expect(calls.filter((c) => c.method === "POST").map((c) => c.url)).toEqual(["/api/manager/team/glimmer-gang/matches/132/schedule/1/accept"]);
});

test("a refused proposal shows the error at the field, a new one can be withdrawn", async () => {
  const calls = fake();
  const user = userEvent.setup();
  render("/manager/termine/132");
  const proposals = within(await screen.findByRole("region", { name: "Vorschläge" }));
  const field = proposals.getByLabelText("Datum und Uhrzeit");
  expect(field).toHaveAttribute("min", "2026-11-30T00:00");
  expect(field).toHaveAttribute("max", "2026-12-13T23:59");
  await user.type(field, "2026-12-01T19:00");
  await user.click(proposals.getByRole("button", { name: "Vorschlagen" }));
  expect(await proposals.findByText("Wähl einen späteren Termin.")).toBeInTheDocument();
  expect(field).toHaveAttribute("aria-invalid", "true");
  expect(calls.find((c) => c.url.endsWith("/propose"))?.body).toEqual({ startsAt: "2026-12-01T19:00" });

  await user.clear(field);
  await user.type(field, "2026-12-05T15:00");
  await user.click(proposals.getByRole("button", { name: "Vorschlagen" }));
  await vi.waitFor(() => expect(proposals.getByText("Unser Vorschlag von Lea")).toBeInTheDocument());
  expect(proposals.getByRole("button", { name: "Zurückziehen" })).toBeInTheDocument();
});

test("a chat message is sent and shows; only admins see the delete button", async () => {
  const calls = fake();
  const user = userEvent.setup();
  render("/manager/termine/132");
  const chat = within(await screen.findByRole("region", { name: "Chat" }));
  expect(await chat.findByText("Bitte einigt euch bis zum 24.11.")).toBeInTheDocument();
  expect(chat.getByText("Admin · Ligaleitung")).toBeInTheDocument();
  expect(chat.queryByRole("button", { name: "Nachricht löschen" })).not.toBeInTheDocument();
  await user.type(chat.getByLabelText("Nachricht"), "Donnerstag passt!");
  await user.click(chat.getByRole("button", { name: "Senden" }));
  await vi.waitFor(() => expect(chat.getByText("Donnerstag passt!")).toBeInTheDocument());
  expect(chat.getByText("Du")).toBeInTheDocument();
  expect(chat.getByLabelText("Nachricht")).toHaveValue("");
  expect(calls.find((c) => c.method === "POST")?.body).toEqual({ body: "Donnerstag passt!" });
});

test("an admin deletes a chat message", async () => {
  fake({ roles: ["admin"] });
  const user = userEvent.setup();
  render("/manager/termine/132");
  const chat = within(await screen.findByRole("region", { name: "Chat" }));
  await chat.findByText("Bitte einigt euch bis zum 24.11.");
  await user.click(chat.getByRole("button", { name: "Nachricht löschen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Nachricht löschen?" }));
  await user.click(dialog.getByRole("button", { name: "Nachricht löschen" }));
  await vi.waitFor(() => expect(screen.queryByText("Bitte einigt euch bis zum 24.11.")).not.toBeInTheDocument());
});

test("the chat is polled every 15 seconds", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  const calls = fake();
  render("/manager/termine/132");
  const chat = within(await screen.findByRole("region", { name: "Chat" }));
  await chat.findByText("Bitte einigt euch bis zum 24.11.");
  const polls = () => calls.filter((c) => c.method === "GET" && c.url.endsWith("/matches/132/chat")).length;
  const before = polls();
  await vi.advanceTimersByTimeAsync(14_000);
  expect(polls()).toBe(before);
  await vi.advanceTimersByTimeAsync(1_500);
  expect(polls()).toBe(before + 1);
});

test("the league calendar shows which day is taken, what others have proposed, and when streamers can", async () => {
  fake();
  render("/manager/termine/132");
  const league = within(await screen.findByRole("region", { name: "Liga-Kalender" }));
  const full = within(league.getByText("Montag, 30.11.").closest("li")!);
  expect(full.getByText("Achtung, hier sind 2 von 2 Spielen terminiert")).toBeInTheDocument();
  expect(full.getByText(/Lore Owls vs Kartenkobolde/)).toBeInTheDocument();
  const friday = within(league.getByText("Freitag, 04.12.").closest("li")!);
  expect(friday.getByText("1 von 2 terminiert")).toBeInTheDocument();
  expect(friday.getByText("vorgeschlagen")).toBeInTheDocument();
  expect(friday.getByText(/Sternenstaub vs Runenrat/)).toBeInTheDocument();
  expect(league.getByText(/Der Tag kann wieder frei werden/)).toBeInTheDocument();
  expect(league.getByText("Do., 03.12., 18:00–23:00").closest("li")).toHaveTextContent("Lumi");
  expect(league.getByText("Sa., 05.12., 14:00–20:00").closest("li")).toHaveTextContent("Streamer ohne öffentliches Profil");
});

test("without a limit on the season, the league calendar counts the day but calls none full", async () => {
  fake();
  const original = globalThis.fetch;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const res = await original(url, init);
      if (url !== "/api/manager/team/glimmer-gang/matches/132/schedule") return res;
      const body = (await res.json()) as MatchSchedule;
      return Response.json({ ...body, league: { ...body.league, perDay: 0 } });
    }),
  );
  render("/manager/termine/132");
  const league = within(await screen.findByRole("region", { name: "Liga-Kalender" }));
  expect(within(league.getByText("Montag, 30.11.").closest("li")!).getByText("2 terminiert")).toBeInTheDocument();
  expect(league.queryByText(/Achtung/)).not.toBeInTheDocument();
  expect(league.getByText("Was in dem Zeitraum in der ganzen Liga ansteht, bei allen Teams.")).toBeInTheDocument();
});

// overrideJSON passes fake()'s answers through, changing the one for url.
function overrideJSON<T>(url: string, change: (body: T) => T) {
  const original = globalThis.fetch;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (u: string, init?: RequestInit) => {
      const res = await original(u, init);
      if (u !== url) return res;
      return Response.json(change((await res.json()) as T));
    }),
  );
}

const dach = { ...match, agreementOnly: true, provisional: true, window: { from: "2027-10-24T22:00:00Z", to: "2027-11-14T23:00:00Z" } };

test("a Season 4 list explains agreement-only dates, marks them provisional and shows league rulings and postponements", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true, now: new Date("2027-11-10T12:00:00Z") });
  fake();
  overrideJSON<TeamSchedule>("/api/manager/team/glimmer-gang/schedule", (body) => ({
    ...body,
    season: { id: 4, name: "Saison 4" },
    agreementOnly: true,
    provisional: true,
    matches: [
      { ...dach, respondBy: "2027-10-31T23:00:00Z", status: "ruling", makeup: null },
      { ...dach, id: 141, opponent: { slug: "kartenkobolde", name: "Kartenkobolde" }, respondBy: null, status: "postponed", makeup: { from: "2027-11-14T23:00:00Z", to: "2027-11-21T23:00:00Z" } },
    ],
  }));
  render("/manager/termine");
  expect(await screen.findByText(/wird nie von selbst verbindlich/)).toBeInTheDocument();
  expect(screen.getByText("Vorläufige Regel")).toBeInTheDocument();
  expect(screen.getByText(/der Ligarat noch nicht beschlossen/)).toBeInTheDocument();
  const matches = within(screen.getByRole("region", { name: "Spiele" }));
  const ruling = within(matches.getByRole("link", { name: /Mondlicht Mainz/ }));
  expect(ruling.getByText("Ligaleitung entscheidet")).toBeInTheDocument();
  expect(ruling.queryByText(/Frist/)).not.toBeInTheDocument();
  expect(ruling.queryByText("Nachholwoche")).not.toBeInTheDocument();
  const postponed = within(matches.getByRole("link", { name: /Kartenkobolde/ }));
  expect(postponed.getByText("Verschoben")).toBeInTheDocument();
  expect(postponed.getByText("Nachholwoche").parentElement).toHaveTextContent("NachholwocheMo., 15.11. – So., 21.11.2027");
  const days = within(await screen.findByRole("region", { name: "Die nächsten Spieltage" }));
  expect(days.getByText("Nachholwoche")).toBeInTheDocument();
});

test("a Season 4 list without matches yet explains the new rules, not the old ones", async () => {
  fake();
  overrideJSON<TeamSchedule>("/api/manager/team/glimmer-gang/schedule", (body) => ({
    ...body,
    season: { id: 4, name: "Saison 4" },
    agreementOnly: true,
    provisional: true,
    matches: [],
  }));
  render("/manager/termine");
  expect(await screen.findByText(/wird nie von selbst verbindlich/)).toBeInTheDocument();
  expect(screen.queryByText(/§2\.5/)).not.toBeInTheDocument();
});

test("a postponed Season 4 match is proposed in the makeup week, and a lapsed proposal says so", async () => {
  fake();
  overrideJSON<MatchSchedule>("/api/manager/team/glimmer-gang/matches/132/schedule", (body) => ({
    ...body,
    match: { ...dach, respondBy: null },
    window: dach.window,
    respondBy: null,
    postponed: true,
    makeup: { from: "2027-11-14T23:00:00Z", to: "2027-11-21T23:00:00Z" },
    proposals: [
      { ...body.proposals[0], startsAt: "2027-11-03T18:00:00Z", respondBy: "2027-10-31T23:00:00Z", status: "superseded", decidedAt: "2027-10-31T23:05:00Z" },
    ],
  }));
  render("/manager/termine/132");
  expect(await screen.findByText(/Einigt euch auf einen Termin in der Nachholwoche\./)).toBeInTheDocument();
  expect(screen.getByText("Vorläufige Regel")).toBeInTheDocument();
  expect(screen.queryByText(/Termin vereinbaren bis/)).not.toBeInTheDocument();
  const proposals = within(screen.getByRole("region", { name: "Vorschläge" }));
  expect(proposals.getByText("Verfallen ohne Antwort")).toBeInTheDocument();
  const field = proposals.getByLabelText("Datum und Uhrzeit");
  expect(field).toHaveAttribute("min", "2027-11-15T00:00");
  expect(field).toHaveAttribute("max", "2027-11-21T23:59");
  expect(screen.getByText("Mo., 15.11. – So., 21.11.2027")).toBeInTheDocument();
  expect(proposals.getByText(/^Nachholwoche: Mo\., 15\.11\. – So\., 21\.11\.2027\. Deutsche Zeit\./)).toBeInTheDocument();
});

function dachDetail(ruling: boolean) {
  overrideJSON<MatchSchedule>("/api/manager/team/glimmer-gang/matches/132/schedule", (body) => ({
    ...body,
    match: { ...dach, respondBy: "2027-10-31T23:00:00Z" },
    window: dach.window,
    respondBy: "2027-10-31T23:00:00Z",
    proposals: [],
    canPropose: !ruling,
    awaitingRuling: ruling,
  }));
}

test("a Season 4 match shows its reporting deadline and that a date needs both teams", async () => {
  fake();
  dachDetail(false);
  render("/manager/termine/132");
  expect(await screen.findByText("Termin vereinbaren bis 01.11.2027, 00:00 (Tag 7 des Fensters)")).toBeInTheDocument();
  expect(screen.getByText(/Ein Termin gilt nur, wenn beide Teams zustimmen/)).toBeInTheDocument();
});

test("after the reporting deadline a Season 4 match waits for the league", async () => {
  fake();
  dachDetail(true);
  render("/manager/termine/132");
  expect(await screen.findByText(/Die Ligaleitung legt den Termin fest/)).toBeInTheDocument();
  expect(screen.queryByText(/Termin vereinbaren bis/)).not.toBeInTheDocument();
  expect(screen.getByText(/die Meldefrist ist vorbei/)).toBeInTheDocument();
});
