import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useLocation } from "react-router";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import App from "../App";
import type { Role } from "../api/auth";
import type { JudgeCall, JudgeMatch, JudgeMatches, JudgeSlot, JudgeTest, JudgeWarning } from "../api/judge";
import { renderWithProviders } from "../test/render";

// The fixtures' dates are fixed and the tests check them as calendar text, while
// the page decides from today what is upcoming: pin today before the earliest one.
// Only Date is faked, so userEvent and waitFor keep their real timers.
beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(new Date("2026-12-01T12:00:00Z"));
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

type Call = { method: string; url: string; body: unknown };

const match = (id: number, over: Partial<JudgeMatch> = {}): JudgeMatch => ({
  id,
  stage: "regular",
  matchday: "Spieltag 7",
  matchdayDates: { from: "2026-11-30", to: "2026-12-13" },
  division: 1,
  scheduledAt: "2026-12-03T18:30:00Z",
  teamA: { slug: "glimmer-gang", name: "Glimmer Gang" },
  teamB: { slug: "mondlicht-mainz", name: "Mondlicht Mainz" },
  hasResult: false,
  fits: false,
  canRelease: true,
  published: false,
  claimable: false,
  judge: null,
  streamer: null,
  streamUrl: null,
  vodUrl: null,
  ...over,
});

const kartenkobolde = { slug: "kartenkobolde", name: "Kartenkobolde" };

type State = { calls: JudgeCall[]; matches: JudgeMatches; slots: JudgeSlot[]; warnings: JudgeWarning[]; test: JudgeTest | null };

function initial(): State {
  return {
    calls: [],
    matches: {
      mine: [
        match(126),
        match(127, { teamA: kartenkobolde, scheduledAt: "2026-11-08T19:00:00Z", canRelease: false }),
        match(128, { teamB: { slug: "lore-owls", name: "Lore Owls" }, matchday: null, matchdayDates: null, stage: "semi1", division: 1, scheduledAt: null }),
      ],
      open: [
        match(140, { teamA: kartenkobolde, teamB: { slug: "lore-owls", name: "Lore Owls" }, scheduledAt: "2026-12-05T15:00:00Z", fits: true, division: 2 }),
        match(141, { teamB: kartenkobolde, matchday: null, matchdayDates: null, stage: "final", division: null, scheduledAt: "2026-12-12T18:00:00Z" }),
      ],
      all: [
        match(120, {
          teamA: kartenkobolde,
          scheduledAt: "2026-10-20T18:00:00Z",
          hasResult: true,
          published: true,
          judge: { name: "Conny", mine: false },
          streamer: "Lumi",
          streamUrl: "https://www.twitch.tv/ltd1",
          vodUrl: "https://www.twitch.tv/videos/1",
        }),
        match(126, { judge: { name: "Jo", mine: true }, streamer: "Lumi", streamUrl: "https://www.twitch.tv/ltd1" }),
        match(140, { teamA: kartenkobolde, teamB: { slug: "lore-owls", name: "Lore Owls" }, scheduledAt: "2026-12-05T15:00:00Z", fits: true, division: 2, claimable: true }),
        match(142, { teamA: { slug: "lore-owls", name: "Lore Owls" }, scheduledAt: null, matchday: "Spieltag 9", matchdayDates: { from: "2026-12-28", to: "2027-01-10" } }),
      ],
    },
    slots: [{ id: 5, startsAt: "2026-12-05T13:00:00Z", endsAt: "2026-12-05T19:00:00Z", note: "Samstag frei" }],
    warnings: [
      {
        id: 3,
        issuedAt: "2026-10-01T18:00:00Z",
        matchId: 105,
        team: kartenkobolde,
        player: { slug: "kim", name: "Kim" },
        category: { code: "late", name: "Verspätung", level: "S1" },
        note: "Zehn Minuten zu spät",
        revokedAt: null,
        issuedBy: "Jo",
        mine: true,
      },
      {
        id: 2,
        issuedAt: "2026-09-01T18:00:00Z",
        matchId: null,
        team: { slug: "glimmer-gang", name: "Glimmer Gang" },
        player: null,
        category: { code: "deck", name: "Deckliste", level: "S2" },
        note: "",
        revokedAt: "2026-09-02T10:00:00Z",
        issuedBy: "Conny",
        mine: false,
      },
    ],
    test: {
      name: "Demo Kandidat",
      expiresAt: "2027-12-31T22:59:00Z",
      submitted: false,
      questions: [
        { id: 0, prompt: "Wer prüft die Decks?", options: ["Die Teams", "Der Judge", "Niemand"], multiple: false, points: 2 },
        { id: 1, prompt: "Was gehört in die Deckliste?", options: ["Alle Karten", "Die Tinten", "Das Lieblingsessen"], multiple: true, points: 3 },
      ],
      result: null,
    },
  };
}

function fake({ roles = ["judge"] as Role[], state = initial() } = {}) {
  const calls: Call[] = [];
  const json = (b: unknown, status = 200) => Response.json(b, { status });
  const err = (status: number, message: string, field?: string) => json({ error: { code: "x", message, field } }, status);
  const s = state;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const sent = typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
      calls.push({ method, url, body: sent });
      if (url === "/api/auth/me") return json({ account: { id: 7, email: "jo@example.org", name: "Jo", roles } });
      if (url === "/api/public/logos") return json({ teams: {} });
      if (url === "/api/public/matches?season=current") {
        const day = (no: number, dateFrom: string | null, dateTo: string | null) => ({ id: no, season: 1, no, dateFrom, dateTo, setNo: null });
        const matchdays = [day(6, "2026-11-16", "2026-11-29"), day(7, "2026-11-30", "2026-12-13"), day(8, "2026-12-14", "2026-12-27"), day(9, null, null)];
        return json({ matches: [], generatedAt: 0, season: 1, currentSeason: 1, seasonOptions: [], matchdays });
      }
      if (url === "/api/judge/calls") return json(s.calls);
      if (url === "/api/duel/301" && sent?.type === "take_escalation") {
        if (s.calls.some((c) => c.seq === sent.escalation && c.takenBy)) return err(409, "Um diese Meldung kümmert sich schon jemand.");
        s.calls = s.calls.map((c) => (c.seq === sent.escalation ? { ...c, takenBy: { name: "Jo", mine: true } } : c));
        return json({ matchId: 301, seq: 99 });
      }
      if (url === "/api/judge/matches") return json(s.matches);
      const claim = url.match(/^\/api\/judge\/matches\/(\d+)\/(claim|release)$/);
      if (claim) {
        const id = Number(claim[1]);
        if (claim[2] === "claim") {
          const m = s.matches.open.find((x) => x.id === id)!;
          const mine = { ...m, claimable: false, judge: { name: "Jo", mine: true } };
          s.matches = { ...s.matches, mine: [...s.matches.mine, mine], open: s.matches.open.filter((x) => x.id !== id), all: s.matches.all.map((x) => (x.id === id ? mine : x)) };
        } else {
          const m = s.matches.mine.find((x) => x.id === id)!;
          s.matches = { ...s.matches, mine: s.matches.mine.filter((x) => x.id !== id), open: [...s.matches.open, m] };
        }
        return json(s.matches);
      }
      if (url === "/api/judge/slots" && method === "GET") return json(s.slots);
      if (url === "/api/judge/slots") {
        if (!sent.startsAt) return err(400, "Bitte gib an, ab wann du kannst.", "startsAt");
        s.slots = [...s.slots, { id: 6, startsAt: "2026-12-12T13:00:00Z", endsAt: "2026-12-12T19:00:00Z", note: sent.note || null }];
        return json(s.slots);
      }
      if (url === "/api/judge/slots/5/delete") {
        s.slots = s.slots.filter((x) => x.id !== 5);
        return json(s.slots);
      }
      if (url === "/api/judge/warnings") return json(s.warnings);
      if (url === "/api/judge-test" && sent?.token === "tok" && s.test) return json(s.test);
      if (url === "/api/judge-test/submit" && sent?.token === "tok" && s.test) {
        if (s.test.submitted) return err(409, "Dieser Test ist schon abgegeben.");
        const result = { score: 3, maxScore: 5, passed: false };
        s.test = { ...s.test, submitted: true, result };
        return json(result);
      }
      return err(404, "Gibt es nicht");
    }),
  );
  return calls;
}

function Where() {
  const { pathname, search } = useLocation();
  return <span data-testid="where">{pathname + search}</span>;
}

const render = (route: string) =>
  renderWithProviders(
    <>
      <App />
      <Where />
    </>,
    { route },
  );

const call = (seq: number, over: Partial<JudgeCall> = {}): JudgeCall => ({
  matchId: 301,
  seq,
  at: "2026-12-01T11:55:00Z",
  table: 2,
  team: "Glimmer Gang",
  teamA: { slug: "glimmer-gang", name: "Glimmer Gang" },
  teamB: { slug: "mondlicht-mainz", name: "Mondlicht Mainz" },
  stage: "regular",
  matchday: 3,
  note: "Webcam weg",
  conflict: false,
  takenBy: null,
  ...over,
});

test("/judge lists the open calls, and a judge takes one", async () => {
  const state = initial();
  state.calls = [
    call(20),
    call(21, { teamA: kartenkobolde, note: "Regelfrage", takenBy: { name: "Conny", mine: false } }),
    call(22, { teamB: kartenkobolde, note: null, conflict: true }),
  ];
  const calls = fake({ state });
  const user = userEvent.setup();
  render("/judge");
  const row = (await screen.findByText("Webcam weg")).closest("li")!;
  expect(within(row).getByText("3. Spieltag · Tisch 2 · von Glimmer Gang · 01.12.2026, 12:55")).toBeInTheDocument();
  expect(within(row).getByRole("link", { name: "Zum Duell Glimmer Gang – Mondlicht Mainz" })).toHaveAttribute("href", "/match/301");

  const taken = screen.getByText("Regelfrage").closest("li")!;
  expect(within(taken).getByText("Übernommen von Conny")).toBeInTheDocument();
  expect(within(taken).queryByRole("button")).not.toBeInTheDocument();
  const own = screen.getByText(/Du gehörst zu einem der beiden Teams/).closest("li")!;
  expect(within(own).queryByRole("button")).not.toBeInTheDocument();
  expect(within(own).queryByRole("link")).not.toBeInTheDocument();

  await user.click(within(row).getByRole("button", { name: "Ruf aus Glimmer Gang – Mondlicht Mainz übernehmen (Tisch 2, von Glimmer Gang, 01.12.2026, 12:55)" }));
  expect(await within(row).findByText("Von dir übernommen")).toBeInTheDocument();
  expect(calls.find((c) => c.method === "POST")).toMatchObject({ url: "/api/duel/301", body: { type: "take_escalation", escalation: 20 } });
});

test("taking a call someone else just took says so and shows who", async () => {
  const state = initial();
  state.calls = [call(20)];
  fake({ state });
  const user = userEvent.setup();
  render("/judge");
  const take = await screen.findByRole("button", { name: /^Ruf aus/ });
  state.calls = [call(20, { takenBy: { name: "Conny", mine: false } })];
  await user.click(take);
  expect(await screen.findByText("Übernommen von Conny")).toBeInTheDocument();
  expect(screen.getByText("Um diese Meldung kümmert sich schon jemand.")).toBeInTheDocument();
});

test("/judge says when no team is calling", async () => {
  fake();
  render("/judge");
  expect(await screen.findByText("Gerade ruft kein Team nach einem Judge.")).toBeInTheDocument();
});

test("the overview lists my matches with their draft room and asks before releasing one", async () => {
  const calls = fake();
  const user = userEvent.setup();
  render("/judge");
  const mine = within(await screen.findByRole("region", { name: "Deine Matches" }));
  const first = mine.getByText("Glimmer Gang – Mondlicht Mainz").closest("li")!;
  expect(within(first).getByText(/Spieltag 7 · Division 1 · Do\., 03\.12\., 19:30/)).toBeInTheDocument();
  expect(within(first).getByRole("link", { name: "Zum Draft-Raum" })).toHaveAttribute("href", "/match/126");
  const locked = mine.getByText("Kartenkobolde – Mondlicht Mainz").closest("li")!;
  expect(within(locked).queryByRole("button", { name: "Freigeben" })).not.toBeInTheDocument();
  expect(within(locked).getByText(/Freigeben geht nur bis 60 Minuten/)).toBeInTheDocument();

  const undated = mine.getByText("Glimmer Gang – Lore Owls").closest("li")!;
  expect(within(undated).getByText("Halbfinale 1 · Division 1 · Noch kein Termin")).toBeInTheDocument();
  expect(within(undated).getByRole("button", { name: "Freigeben" })).toBeInTheDocument();

  await user.click(within(first).getByRole("button", { name: "Freigeben" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Match freigeben?" }));
  expect(dialog.getByText(/Glimmer Gang – Mondlicht Mainz am Do\., 03\.12\., 19:30 ist danach wieder offen/)).toBeInTheDocument();
  expect(calls.some((c) => c.method === "POST")).toBe(false);
  await user.click(dialog.getByRole("button", { name: "Freigeben" }));
  await vi.waitFor(() => expect(screen.queryByText("Glimmer Gang – Mondlicht Mainz")).not.toBeInTheDocument());
  expect(calls.filter((c) => c.method === "POST").map((c) => c.url)).toEqual(["/api/judge/matches/126/release"]);
});

test("claiming an open match moves it to the overview", async () => {
  const calls = fake();
  const user = userEvent.setup();
  render("/judge/matches");
  const open = within(await screen.findByRole("region", { name: "Offene Matches" }));
  const fitting = open.getByText("Kartenkobolde – Lore Owls").closest("li")!;
  expect(within(fitting).getByText("Passt")).toBeInTheDocument();
  const final = open.getByText("Glimmer Gang – Kartenkobolde").closest("li")!;
  expect(within(final).getByText(/^Finale · Sa\., 12\.12\., 19:00$/)).toBeInTheDocument();
  expect(within(final).queryByText("Passt")).not.toBeInTheDocument();

  await user.click(open.getByRole("button", { name: "Kartenkobolde – Lore Owls übernehmen" }));
  await vi.waitFor(() => expect(open.queryByText("Kartenkobolde – Lore Owls")).not.toBeInTheDocument());
  expect(calls.find((c) => c.method === "POST")?.url).toBe("/api/judge/matches/140/claim");

  await user.click(within(screen.getByRole("navigation", { name: "Judge-Bereich" })).getByRole("link", { name: "Übersicht" }));
  const mine = within(await screen.findByRole("region", { name: "Deine Matches" }));
  expect(mine.getByText("Kartenkobolde – Lore Owls")).toBeInTheDocument();
});

test("the availability filter keeps only fitting matches and stays in the URL", async () => {
  fake();
  const user = userEvent.setup();
  render("/judge/matches");
  const open = within(await screen.findByRole("region", { name: "Offene Matches" }));
  await user.click(open.getByLabelText("Nur was zu meiner Verfügbarkeit passt"));
  expect(open.queryByText("Glimmer Gang – Kartenkobolde")).not.toBeInTheDocument();
  expect(open.getByText("Kartenkobolde – Lore Owls")).toBeInTheDocument();
  expect(screen.getByTestId("where")).toHaveTextContent("/judge/matches?passt=1");
});

test("a window is added in German time, sent as UTC, and deleted", async () => {
  const calls = fake();
  const user = userEvent.setup();
  render("/judge/verfuegbarkeit");
  const slots = within(await screen.findByRole("region", { name: "Meine Zeitfenster" }));
  expect(slots.getByText("Samstag frei")).toBeInTheDocument();
  const days = within(await slots.findByRole("region", { name: "Die nächsten Spieltage" })).getAllByRole("listitem");
  expect(days.map((d) => d.textContent?.replace(/\u00a0/g, " "))).toEqual(["Spieltag 7Mo., 30.11. – So., 13.12.2026läuft", "Spieltag 8Mo., 14.12. – So., 27.12.2026"]);
  await user.click(slots.getByRole("button", { name: "Zeitfenster eintragen" }));
  expect(calls.some((c) => c.method === "POST")).toBe(false);

  await user.type(slots.getByLabelText("Von"), "2026-12-12T14:00");
  await user.clear(slots.getByLabelText("Bis"));
  await user.type(slots.getByLabelText("Bis"), "2026-12-12T20:00");
  await user.type(slots.getByLabelText("Notiz (optional)"), " Lieber Div 2 ");
  await user.click(slots.getByRole("button", { name: "Zeitfenster eintragen" }));
  await vi.waitFor(() => expect(slots.getByText("Lieber Div 2")).toBeInTheDocument());
  expect(calls.find((c) => c.method === "POST")?.body).toEqual({ startsAt: "2026-12-12T14:00", endsAt: "2026-12-12T20:00", note: "Lieber Div 2" });
  expect(slots.getByText("Sa., 12.12., 14:00–20:00")).toBeInTheDocument();

  await user.click(slots.getByRole("button", { name: "Zeitfenster Sa., 05.12., 14:00–20:00 löschen" }));
  await vi.waitFor(() => expect(slots.queryByText("Samstag frei")).not.toBeInTheDocument());
});

test("the season's calendar shows who judges and streams each match, and every match leads to its room", async () => {
  const user = userEvent.setup();
  const calls = fake();
  render("/judge/matches?ansicht=terminiert");
  const mine = (await screen.findByText("Glimmer Gang – Mondlicht Mainz")).closest("li")!;
  expect(within(mine).getByText("Judge: du")).toBeInTheDocument();
  expect(within(mine).getByText("Stream: Lumi")).toBeInTheDocument();
  expect(within(mine).getByRole("link", { name: "Zum Stream" })).toHaveAttribute("href", "https://www.twitch.tv/ltd1");
  expect(within(mine).getByRole("link", { name: "Glimmer Gang – Mondlicht Mainz ansehen" })).toHaveAttribute("href", "/match/126");
  expect(within(mine).queryByRole("button", { name: /übernehmen/ })).not.toBeInTheDocument();
  // An undated match isn't terminiert, a played one neither.
  expect(screen.queryByText("Lore Owls – Mondlicht Mainz")).not.toBeInTheDocument();
  expect(screen.queryByText("Judge: Conny")).not.toBeInTheDocument();

  // A match nobody judges yet can be watched before, and claimed from here.
  const free = screen.getByText("Kartenkobolde – Lore Owls").closest("li")!;
  expect(within(free).getByText("Noch kein Judge")).toBeInTheDocument();
  expect(within(free).getByRole("link", { name: "Kartenkobolde – Lore Owls ansehen" })).toHaveAttribute("href", "/match/140");
  await user.click(within(free).getByRole("button", { name: "Kartenkobolde – Lore Owls übernehmen" }));
  await vi.waitFor(() => expect(calls.some((c) => c.url === "/api/judge/matches/140/claim")).toBe(true));
  await within(free).findByText("Judge: du");

  await user.click(screen.getByRole("tab", { name: "Offen" }));
  expect(screen.getByTestId("where")).toHaveTextContent("/judge/matches?ansicht=offen");
  const unfixed = (await screen.findByText("Lore Owls – Mondlicht Mainz")).closest("li")!;
  expect(within(unfixed).getByText("Spieltag 9 · Mo., 28.12. – So., 10.01.2027 · Division 1 · Noch kein Termin")).toBeInTheDocument();

  await user.click(screen.getByRole("tab", { name: "Veröffentlicht" }));
  const played = (await screen.findByText("Judge: Conny")).closest("li")!;
  expect(within(played).getByRole("link", { name: "Aufzeichnung" })).toHaveAttribute("href", "https://www.twitch.tv/videos/1");
  expect(screen.queryByText("Judge: du")).not.toBeInTheDocument();
});

test("all warnings are listed with who issued them, revoked ones marked, and can be narrowed to mine", async () => {
  const user = userEvent.setup();
  fake();
  render("/judge/verwarnungen");
  const late = (await screen.findByText("Zehn Minuten zu spät")).closest("li")!;
  expect(within(late).getByText("Kim")).toBeInTheDocument();
  expect(within(late).getByText("von dir")).toBeInTheDocument();
  expect(within(screen.getByText("Deckliste").closest("li")!).getByText("von Conny")).toBeInTheDocument();
  expect(within(late).getByText("Verspätung")).toBeInTheDocument();
  expect(within(late).getByRole("link", { name: "Zum Match" })).toHaveAttribute("href", "/match/105");
  const team = screen.getByText("Deckliste").closest("li")!;
  expect(within(team).getByText("Zurückgezogen")).toBeInTheDocument();
  expect(within(team).getByText(/ganzes Team/)).toBeInTheDocument();
  await user.click(screen.getByRole("checkbox", { name: "Nur meine" }));
  expect(screen.queryByText("Deckliste")).not.toBeInTheDocument();
  expect(screen.getByText("Zehn Minuten zu spät")).toBeInTheDocument();
  expect(screen.getByTestId("where")).toHaveTextContent("/judge/verwarnungen?meine=1");
});

test("the judge area is closed to accounts without the role and listed in the account menu", async () => {
  fake({ roles: ["manager"] });
  const { unmount } = render("/judge");
  expect(await screen.findByRole("heading", { level: 1, name: "Der Judge-Bereich ist für Judges." })).toBeInTheDocument();
  unmount();

  fake();
  const user = userEvent.setup();
  render("/tabelle");
  await user.click(await screen.findByRole("button", { name: "Konto: Jo" }));
  expect(await screen.findByRole("menuitem", { name: "Judge-Bereich" })).toHaveAttribute("href", "/judge");
  expect(screen.queryByRole("menuitem", { name: "Teambereich" })).not.toBeInTheDocument();
});

test("the judge test is answered, submitted once after confirming, and shows the result", async () => {
  const calls = fake({ roles: [] });
  const user = userEvent.setup();
  render("/judge-test#tok");
  expect(await screen.findByRole("heading", { level: 1, name: "Judge-Test" })).toBeInTheDocument();
  expect(await screen.findByText("Hallo Demo Kandidat!")).toBeInTheDocument();
  const first = within(screen.getByRole("group", { name: /Wer prüft die Decks\?/ }));
  expect(first.getByText("2 Punkte · Eine Antwort")).toBeInTheDocument();
  expect(first.getAllByRole("radio")).toHaveLength(3);
  await user.click(first.getByLabelText("Der Judge"));
  const second = within(screen.getByRole("group", { name: /Was gehört in die Deckliste\?/ }));
  expect(second.getByText("3 Punkte · Mehrere Antworten möglich")).toBeInTheDocument();
  await user.click(second.getByLabelText("Alle Karten"));
  await user.click(second.getByLabelText("Die Tinten"));
  await user.click(second.getByLabelText("Das Lieblingsessen"));
  await user.click(second.getByLabelText("Das Lieblingsessen"));

  await user.click(screen.getByRole("button", { name: "Test abgeben" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Test abgeben?" }));
  expect(calls.some((c) => c.url === "/api/judge-test/submit")).toBe(false);
  await user.click(dialog.getByRole("button", { name: "Test abgeben" }));
  expect(await screen.findByText("3 von 5 Punkte")).toBeInTheDocument();
  expect(screen.getByText("Nicht bestanden")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Test abgeben" })).not.toBeInTheDocument();
  expect(calls.filter((c) => c.url === "/api/judge-test/submit")).toEqual([{ method: "POST", url: "/api/judge-test/submit", body: { token: "tok", answers: { "0": [1], "1": [0, 1] } } }]);
  expect(calls.filter((c) => c.url.startsWith("/api/judge-test")).every((c) => c.method === "POST" && !c.url.includes("tok"))).toBe(true);
});

test("the confirm names the questions still open", async () => {
  fake({ roles: [] });
  const user = userEvent.setup();
  render("/judge-test#tok");
  await user.click(await screen.findByRole("button", { name: "Test abgeben" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Test abgeben?" }));
  expect(dialog.getByText(/2 Fragen sind noch offen und zählen dann null Punkte/)).toBeInTheDocument();
});

test("a submitted test shows its result, an unknown link a friendly notice", async () => {
  const state = initial();
  state.test = { ...state.test!, submitted: true, result: { score: 5, maxScore: 5, passed: true } };
  fake({ roles: [], state });
  const { unmount } = render("/judge-test#tok");
  expect(await screen.findByText("5 von 5 Punkte")).toBeInTheDocument();
  expect(screen.getByText("Bestanden")).toBeInTheDocument();
  expect(screen.getByText("Dieser Test ist schon abgegeben.")).toBeInTheDocument();
  expect(screen.queryByRole("radio")).not.toBeInTheDocument();
  unmount();

  fake({ roles: [] });
  const second = render("/judge-test#kaputt");
  expect(await screen.findByRole("heading", { level: 1, name: "Dieser Link gilt nicht" })).toBeInTheDocument();
  second.unmount();

  const calls = fake({ roles: [] });
  render("/judge-test");
  expect(await screen.findByRole("heading", { level: 1, name: "Dieser Link gilt nicht" })).toBeInTheDocument();
  expect(calls.some((c) => c.url.startsWith("/api/judge-test"))).toBe(false);
});

test("claiming a match whose deck check has begun asks first, since it can't be released then", async () => {
  const state = initial();
  state.matches.open = [match(150, { teamA: kartenkobolde, teamB: { slug: "lore-owls", name: "Lore Owls" }, scheduledAt: new Date(Date.now() + 30 * 60_000).toISOString() })];
  const calls = fake({ state });
  const user = userEvent.setup();
  render("/judge/matches");
  const open = within(await screen.findByRole("region", { name: "Offene Matches" }));
  await user.click(open.getByRole("button", { name: "Kartenkobolde – Lore Owls übernehmen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Match so kurz vorher übernehmen?" }));
  expect(dialog.getByText(/nicht mehr selbst freigeben/)).toBeInTheDocument();
  expect(calls.some((c) => c.method === "POST")).toBe(false);
  await user.click(dialog.getByRole("button", { name: "Übernehmen" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(calls.filter((c) => c.method === "POST").map((c) => c.url)).toEqual(["/api/judge/matches/150/claim"]);
  expect(open.queryByText("Kartenkobolde – Lore Owls")).not.toBeInTheDocument();
});
