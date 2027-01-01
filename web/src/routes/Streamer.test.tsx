import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useLocation } from "react-router";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import App from "../App";
import type { Role } from "../api/auth";
import type { CasterLink, Compensation, LoreTable, StreamerProfile, StreamMatch, StreamMatches } from "../api/streamer";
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

const match = (id: number, over: Partial<StreamMatch> = {}): StreamMatch => ({
  id,
  stage: "regular",
  matchday: "Spieltag 7",
  division: 1,
  scheduledAt: "2026-12-03T18:30:00Z",
  teamA: { slug: "glimmer-gang", name: "Glimmer Gang" },
  teamB: { slug: "mondlicht-mainz", name: "Mondlicht Mainz" },
  hasResult: false,
  isLive: false,
  fits: false,
  channel: "ltd1",
  coStreamer: null,
  active: false,
  canRelease: true,
  stats: null,
  twitch: { connected: false },
  ...over,
});

const kobolde = { slug: "kartenkobolde", name: "Kartenkobolde" };

const profile = (): StreamerProfile => ({
  id: 3,
  slug: "demo-streamer",
  name: "Demo-Streamer",
  bio: "",
  photoUrl: null,
  twitch: "https://twitch.tv/demo",
  youtube: "",
  instagram: "",
  twitterX: "",
  facebook: "",
  streamUrl: "",
  discord: "demo#1",
  public: true,
  consent: null,
  canConsent: true,
  onboarding: [
    { step: "profile", done: false, manual: false, doneAt: null },
    { step: "photo", done: false, manual: false, doneAt: null },
    { step: "twitch", done: true, manual: false, doneAt: null },
    { step: "discord", done: true, manual: false, doneAt: null },
    { step: "obs", done: false, manual: true, doneAt: null },
    { step: "rules", done: true, manual: true, doneAt: "2026-11-01T10:00:00Z" },
    { step: "call", done: false, manual: true, doneAt: null },
  ],
  overlay: { hasSecret: false },
  twitchConnection: { enabled: true, login: null, connectedAt: null },
  paid: true,
});

type State = { me: StreamerProfile; matches: StreamMatches; lore: LoreTable[]; links: CasterLink[]; compensation: Compensation };

function initial(): State {
  return {
    me: profile(),
    matches: {
      mine: [
        match(127, { active: true, coStreamer: "Kim" }),
        match(105, { scheduledAt: "2026-10-01T18:00:00Z", hasResult: true, canRelease: false, teamA: kobolde }),
      ],
      open: [
        match(140, { teamA: kobolde, teamB: { slug: "lore-owls", name: "Lore Owls" }, fits: true, channel: null, canRelease: false }),
        match(141, { teamB: kobolde, channel: null, canRelease: false }),
      ],
    },
    lore: [
      { table: 1, a: 19, b: 0 },
      { table: 2, a: 3, b: 4 },
    ],
    links: [],
    compensation: { season: { id: 4, name: "Saison 4" }, rateCents: 1500, streams: 3, dueCents: 4500, paidCents: 1000, paidAt: "2026-11-02T10:00:00Z" },
  };
}

function fake({ roles = ["streamer"] as Role[], state = initial() } = {}) {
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
      if (url === "/api/auth/me") return json({ account: { id: 7, email: "sam@example.org", name: "Sam", roles } });
      if (url === "/api/public/logos") return json({ teams: {} });
      if (url === "/api/admin/streamers") {
        return json({ season: null, streamers: [{ id: 3, slug: "demo-streamer", name: "Demo-Streamer" }, { id: 4, slug: "zweite", name: "Zweite" }] });
      }
      if (url === "/api/streamer/me" && roles.includes("streamer")) return json(s.me);
      if (url === "/api/streamer/me") return err(404, "Wähle einen Streamer.");
      if (url === "/api/streamer/me?streamer=zweite") return json({ ...s.me, slug: "zweite", name: "Zweite" });
      if (url === "/api/streamer/onboarding/obs") {
        s.me = { ...s.me, onboarding: s.me.onboarding.map((o) => (o.step === "obs" ? { ...o, done: sent.done } : o)) };
        return json(s.me);
      }
      if (url === "/api/streamer/matches") return json(s.matches);
      const action = url.match(/^\/api\/streamer\/matches\/(\d+)\/(claim|release|update|activate|stats)$/);
      if (action) {
        const id = Number(action[1]);
        if (action[2] === "claim") {
          if (sent.channel === "ltd2") return err(409, "Auf Liga-Kanal 2 läuft dann schon ein Stream.", "channel");
          const m = s.matches.open.find((x) => x.id === id)!;
          s.matches = { mine: [...s.matches.mine, { ...m, channel: sent.channel }], open: s.matches.open.filter((x) => x.id !== id) };
        }
        if (action[2] === "stats") {
          if (!sent.startedAt) return err(400, "Bitte gib an, wann der Stream begann.", "startedAt");
          s.matches = { ...s.matches, mine: s.matches.mine.map((x) => (x.id === id ? { ...x, stats: sent } : x)) };
        }
        return json(s.matches);
      }
      if (url === "/api/streamer/overlay/secret") {
        s.me = { ...s.me, overlay: { hasSecret: true } };
        const base = "https://liga.example/overlay";
        return json({ secret: "geheim", urls: { scoreboard: `${base}/scoreboard#geheim`, decks: `${base}/decks#geheim`, lore: `${base}/lore#geheim`, timer: `${base}/timer#geheim`, timerNumber: `${base}/timer-zahl#geheim` } });
      }
      if (url === "/api/streamer/matches/127/lore" && method === "GET") return json({ tables: s.lore });
      if (url === "/api/streamer/matches/127/lore") {
        s.lore = s.lore.map((r) => (r.table === sent.table ? sent : r));
        return json({ tables: s.lore });
      }
      if (url === "/api/streamer/compensation") return json(s.compensation);
      if (url === "/api/streamer/matches/127/caster-links" && method === "GET") return json(s.links);
      if (url === "/api/streamer/matches/127/caster-links") {
        s.links = [{ id: 1, label: sent.label ?? "", createdAt: "2026-11-08T10:00:00Z", expiresAt: "2026-12-05T18:30:00Z" }];
        return json({ link: s.links[0], url: "https://liga.example/caster#tok123" });
      }
      if (url === "/api/streamer/consent") {
        s.me = { ...s.me, consent: sent.consent ? { at: "2026-12-18T10:00:00Z", by: null } : null };
        return json(s.me);
      }
      if (url === "/api/streamer/twitch/disconnect") {
        s.me = { ...s.me, twitchConnection: { ...s.me.twitchConnection, login: null, connectedAt: null } };
        return json(s.me);
      }
      if (url === "/api/streamer/matches/127/twitch/title") return json({ title: sent.title ?? "Lorcana Teamliga · Spieltag 7 · Glimmer Gang vs Mondlicht Mainz" });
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

const posts = (calls: Call[]) => calls.filter((c) => c.method === "POST");

test("the overview shows the checklist with the call step read-only and ticks a manual step", async () => {
  const calls = fake();
  const user = userEvent.setup();
  render("/streamer");
  const list = within(await screen.findByRole("region", { name: "Einrichtung" }));
  expect(list.getByText("3 von 7 erledigt")).toBeInTheDocument();
  const callStep = list.getByText("Kennenlerngespräch").closest("li")!;
  expect(within(callStep).queryByRole("checkbox")).not.toBeInTheDocument();
  expect(within(callStep).getByText("Offen")).toBeInTheDocument();
  expect(within(list.getByText("Profil ausfüllen").closest("li")!).getByRole("link", { name: "Zum Profil" })).toHaveAttribute("href", "/streamer/profil");

  await user.click(list.getByLabelText("Overlay in OBS eingerichtet"));
  await vi.waitFor(() => expect(list.getByText("4 von 7 erledigt")).toBeInTheDocument());
  expect(posts(calls)).toEqual([{ method: "POST", url: "/api/streamer/onboarding/obs", body: { done: true } }]);
});

test("my streams link to the draft room and the briefing, and a past match asks for its stats", async () => {
  fake();
  render("/streamer");
  const mine = within(await screen.findByRole("region", { name: "Deine Streams" }));
  const next = mine.getByText("Glimmer Gang – Mondlicht Mainz").closest("li")!;
  expect(within(next).getByRole("link", { name: "Zum Draft-Raum" })).toHaveAttribute("href", "/match/127");
  expect(within(next).getByRole("link", { name: "Briefing" })).toHaveAttribute("href", "/streamer/briefing/127");
  expect(within(next).getByText("Im Overlay")).toBeInTheDocument();
  expect(within(next).getByText("mit Kim")).toBeInTheDocument();
  expect(within(next).queryByText("Pflicht")).not.toBeInTheDocument();
  expect(within(next).getByLabelText("Im Overlay zeigen")).toBeChecked();
  const past = mine.getByText("Kartenkobolde – Mondlicht Mainz").closest("li")!;
  expect(within(past).getByText("Pflicht")).toBeInTheDocument();
  expect(within(past).getByRole("button", { name: "Zahlen eintragen" })).toBeInTheDocument();
});

test("the stats form needs every field and lands errors at their field", async () => {
  const calls = fake();
  const user = userEvent.setup();
  render("/streamer");
  const mine = within(await screen.findByRole("region", { name: "Deine Streams" }));
  await user.click(within(mine.getByText("Kartenkobolde – Mondlicht Mainz").closest("li")!).getByRole("button", { name: "Zahlen eintragen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Stream-Zahlen" }));
  const labels = ["Stream-Beginn", "Stream-Ende", "Zuschauer in der Spitze", "Einzelne Zuschauer", "Einzelne Chatter", "Live-Aufrufe", "Neue Follower", "Neue Abos"];
  for (const label of labels) expect(dialog.getByLabelText(label)).toBeRequired();
  expect(dialog.getByLabelText("Stream-Beginn")).toHaveValue("2026-10-01T20:00");

  await user.clear(dialog.getByLabelText("Stream-Beginn"));
  dialog.getByLabelText("Stream-Beginn").removeAttribute("required");
  await user.type(dialog.getByLabelText("Stream-Ende"), "2026-10-01T23:00");
  const values = ["120", "800", "90", "1500", "12", "3"];
  for (const [i, label] of labels.slice(2).entries()) await user.type(dialog.getByLabelText(label), values[i]);
  await user.click(dialog.getByRole("button", { name: "Zahlen speichern" }));
  expect(await dialog.findByText("Bitte gib an, wann der Stream begann.")).toBeInTheDocument();
  expect(dialog.getByLabelText("Stream-Beginn")).toHaveAttribute("aria-invalid", "true");

  await user.type(dialog.getByLabelText("Stream-Beginn"), "2026-10-01T20:00");
  await user.click(dialog.getByRole("button", { name: "Zahlen speichern" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(posts(calls).at(-1)).toEqual({
    method: "POST",
    url: "/api/streamer/matches/105/stats",
    body: { startedAt: "2026-10-01T20:00", endedAt: "2026-10-01T23:00", peakViewers: 120, uniqueViewers: 800, uniqueChatters: 90, liveViews: 1500, followers: 12, subs: 3 },
  });
  expect(within(mine.getByText("Kartenkobolde – Mondlicht Mainz").closest("li")!).queryByText("Pflicht")).not.toBeInTheDocument();
});

test("claiming an open match asks for the channel, shows a busy channel at the field, and moves it to the overview", async () => {
  const calls = fake();
  const user = userEvent.setup();
  render("/streamer/matches");
  const open = within(await screen.findByRole("region", { name: "Offene Matches" }));
  const fitting = open.getByText("Kartenkobolde – Lore Owls").closest("li")!;
  expect(within(fitting).getByText("Passt")).toBeInTheDocument();
  await user.click(open.getByRole("button", { name: "Kartenkobolde – Lore Owls streamen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Match streamen" }));
  expect(dialog.getByLabelText(/Liga-Kanal 1/)).toBeChecked();
  await user.click(dialog.getByLabelText(/Liga-Kanal 2/));
  await user.click(dialog.getByRole("button", { name: "Streamen" }));
  expect(await dialog.findByText("Auf Liga-Kanal 2 läuft dann schon ein Stream.")).toBeInTheDocument();

  await user.click(dialog.getByLabelText(/Eigener Kanal/));
  await user.click(dialog.getByRole("button", { name: "Streamen" }));
  await vi.waitFor(() => expect(open.queryByText("Kartenkobolde – Lore Owls")).not.toBeInTheDocument());
  expect(posts(calls).map((c) => [c.url, c.body])).toEqual([
    ["/api/streamer/matches/140/claim", { channel: "ltd2" }],
    ["/api/streamer/matches/140/claim", { channel: "own" }],
  ]);

  await user.click(open.getByLabelText("Nur was zu meiner Verfügbarkeit passt"));
  expect(screen.getByTestId("where")).toHaveTextContent("/streamer/matches?passt=1");
  expect(open.getByText("Kein offenes Match passt in deine Zeitfenster.")).toBeInTheDocument();
});

test("the overlay links are shown once after making them, and making new ones asks first", async () => {
  const calls = fake();
  const user = userEvent.setup();
  const { unmount } = render("/streamer/overlay");
  const links = within(await screen.findByRole("region", { name: "Overlay-Links" }));
  expect(screen.getByText(/1920 × 1080/)).toBeInTheDocument();
  expect(links.getByText("Du hast noch keine Overlay-Links.")).toBeInTheDocument();
  await user.click(links.getByRole("button", { name: "Overlay-Links erzeugen" }));
  expect(await links.findByLabelText("Spielstand")).toHaveValue("https://liga.example/overlay/scoreboard#geheim");
  expect(links.getByLabelText("Timer, nur die Zahl")).toHaveValue("https://liga.example/overlay/timer-zahl#geheim");
  expect(links.getByLabelText("Decks")).toHaveValue("https://liga.example/overlay/decks#geheim");
  expect(links.getByLabelText("Lore")).toHaveValue("https://liga.example/overlay/lore#geheim");
  expect(links.getByRole("button", { name: "Spielstand-Link kopieren" })).toBeInTheDocument();
  expect(posts(calls).map((c) => c.url)).toEqual(["/api/streamer/overlay/secret"]);
  unmount();

  render("/streamer/overlay");
  const again = within(await screen.findByRole("region", { name: "Overlay-Links" }));
  expect(again.getByText(/zeigen wir sie nur einmal/)).toBeInTheDocument();
  expect(again.queryByDisplayValue(/#geheim/)).not.toBeInTheDocument();
  await user.click(again.getByRole("button", { name: "Neue Links erzeugen" }));
  expect(await screen.findByRole("dialog", { name: "Neue Overlay-Links erzeugen?" })).toBeInTheDocument();
  expect(posts(calls)).toHaveLength(1);
});

test("the lore buttons count per table and stop at 0 and 20", async () => {
  const calls = fake();
  const user = userEvent.setup();
  render("/streamer/overlay");
  const lore = within(await screen.findByRole("region", { name: "Lore" }));
  const more = await lore.findByRole("button", { name: "Lore Glimmer Gang an Tisch 1 erhöhen" });
  const less = lore.getByRole("button", { name: "Lore Mondlicht Mainz an Tisch 1 senken" });
  expect(less).toBeDisabled();
  await user.click(more);
  await vi.waitFor(() => expect(lore.getByRole("button", { name: "Lore Glimmer Gang an Tisch 1 erhöhen" })).toBeDisabled());
  expect(lore.getByLabelText("Glimmer Gang: 20")).toBeInTheDocument();
  expect(posts(calls).map((c) => c.body)).toEqual([{ table: 1, a: 20, b: 0 }]);

  await user.click(lore.getByRole("button", { name: "Lore Mondlicht Mainz an Tisch 2 senken" }));
  await vi.waitFor(() => expect(posts(calls)).toHaveLength(2));
  expect(posts(calls)[1].body).toEqual({ table: 2, a: 3, b: 3 });
});

test("compensation shows the season's money in euros", async () => {
  fake();
  render("/streamer/verguetung");
  const panel = within(await screen.findByRole("region", { name: "Saison 4" }));
  expect(panel.getByText("15,00 €")).toBeInTheDocument();
  expect(panel.getByText("45,00 €")).toBeInTheDocument();
  expect(panel.getByText("10,00 €")).toBeInTheDocument();
  expect(panel.getByText("35,00 €")).toBeInTheDocument();
  expect(panel.getByText(/Zuletzt ausgezahlt am 02\.11\.2026/)).toBeInTheDocument();
});

test("the briefing page makes a caster link shown once, and sets the Twitch title on a connected channel", async () => {
  const state = initial();
  state.matches.mine[0] = { ...state.matches.mine[0], twitch: { connected: true } };
  const calls = fake({ state });
  const user = userEvent.setup();
  render("/streamer/briefing/127");
  const casters = within(await screen.findByRole("region", { name: "Caster-Links" }));
  await user.type(casters.getByLabelText("Für wen (optional)"), "Alex");
  await user.click(casters.getByRole("button", { name: "Caster-Link erzeugen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Caster-Link erzeugt" }));
  expect(dialog.getByLabelText("Link")).toHaveValue("https://liga.example/caster#tok123");
  await user.click(dialog.getByRole("button", { name: "Fertig" }));
  expect(await casters.findByText("Alex")).toBeInTheDocument();
  expect(casters.queryByDisplayValue(/tok123/)).not.toBeInTheDocument();

  const twitch = within(screen.getByRole("region", { name: "Twitch" }));
  await user.click(twitch.getByRole("button", { name: "Titel setzen" }));
  expect(await screen.findByText(/Titel gesetzt: Lorcana Teamliga/)).toBeInTheDocument();
  expect(posts(calls).map((c) => [c.url, c.body])).toEqual([
    ["/api/streamer/matches/127/caster-links", { label: "Alex" }],
    ["/api/streamer/matches/127/twitch/title", {}],
  ]);
});

test("the profile connects the streamer's own Twitch channel and confirms the callback once", async () => {
  const state = initial();
  state.me = { ...state.me, twitchConnection: { enabled: true, login: "samstreamt", connectedAt: "2026-11-08T10:00:00Z" } };
  const calls = fake({ state });
  const user = userEvent.setup();
  render("/streamer/profil?twitch=ok");
  expect(await screen.findByText("Twitch-Kanal verbunden.")).toBeInTheDocument();
  await waitFor(() => expect(screen.getByTestId("where")).toHaveTextContent(/^\/streamer\/profil$/));
  const card = screen;
  expect(card.getByText(/Verbunden als samstreamt seit/)).toBeInTheDocument();
  expect(card.getByRole("link", { name: "Neu verbinden" })).toHaveAttribute("href", "/api/streamer/twitch/connect");
  await user.click(card.getByRole("button", { name: "Trennen" }));
  await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Trennen" }));
  expect(await screen.findByText("Twitch-Kanal getrennt.")).toBeInTheDocument();
  expect(posts(calls).map((c) => c.url)).toContain("/api/streamer/twitch/disconnect");
  expect(await screen.findByRole("link", { name: "Mit Twitch verbinden" })).toBeInTheDocument();
});

test("without a Twitch app the profile says the league hasn't set it up", async () => {
  const state = initial();
  state.me = { ...state.me, twitchConnection: { enabled: false, login: null, connectedAt: null } };
  fake({ state });
  render("/streamer/profil");
  expect(await screen.findByText("Die Liga hat Twitch noch nicht eingerichtet.")).toBeInTheDocument();
  expect(screen.queryByRole("link", { name: "Mit Twitch verbinden" })).not.toBeInTheDocument();
});

test("without a connected channel the briefing has no Twitch actions", async () => {
  fake();
  render("/streamer/briefing/127");
  expect(await screen.findByRole("region", { name: "Caster-Links" })).toBeInTheDocument();
  expect(screen.queryByRole("region", { name: "Twitch" })).not.toBeInTheDocument();
});

test("an admin without a profile picks one, and the pick stays in the URL", async () => {
  const calls = fake({ roles: ["admin"] });
  const user = userEvent.setup();
  render("/streamer");
  expect(await screen.findByRole("heading", { level: 1, name: "Wähle einen Streamer" })).toBeInTheDocument();
  await user.click(await screen.findByRole("combobox", { name: "Streamer" }));
  await user.click(await screen.findByRole("option", { name: "Zweite" }));
  expect(await screen.findByRole("heading", { level: 1, name: "Übersicht" })).toBeInTheDocument();
  expect(screen.getByTestId("where")).toHaveTextContent("/streamer?streamer=zweite");
  expect(calls.some((c) => c.url === "/api/streamer/me?streamer=zweite")).toBe(true);
});

test("the streamer area is closed to other roles and listed in the account menu and on /konto", async () => {
  fake({ roles: ["manager"] });
  const { unmount } = render("/streamer");
  expect(await screen.findByRole("heading", { level: 1, name: "Der Streamer-Bereich ist für Streamer." })).toBeInTheDocument();
  unmount();

  fake();
  const user = userEvent.setup();
  const second = render("/tabelle");
  await user.click(await screen.findByRole("button", { name: "Konto: Sam" }));
  expect(await screen.findByRole("menuitem", { name: "Streamer-Bereich" })).toHaveAttribute("href", "/streamer");
  second.unmount();

  fake();
  render("/konto");
  expect(await screen.findByRole("link", { name: "Zum Streamer-Bereich" })).toHaveAttribute("href", "/streamer");
});

test("the streamer gives and withdraws consent to show photo, bio and links", async () => {
  const calls = fake();
  const user = userEvent.setup();
  render("/streamer/profil");
  expect(await screen.findByText(/Noch keine Zustimmung/)).toBeInTheDocument();
  expect(screen.getAllByText("Nicht öffentlich, bis du der Veröffentlichung zustimmst.").length).toBeGreaterThan(0);
  await user.click(screen.getByRole("button", { name: "Zustimmen" }));
  expect(await screen.findByText(/Zugestimmt am/)).toBeInTheDocument();
  expect(posts(calls).find((c) => c.url === "/api/streamer/consent")?.body).toEqual({ consent: true });
  expect(screen.queryByText("Nicht öffentlich, bis du der Veröffentlichung zustimmst.")).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Zustimmung zurückziehen" }));
  await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Zurückziehen" }));
  expect(await screen.findByText(/Noch keine Zustimmung/)).toBeInTheDocument();
  expect(posts(calls).filter((c) => c.url === "/api/streamer/consent").at(-1)?.body).toEqual({ consent: false });
});

test("an admin looking at a streamer's profile isn't offered to agree in their place", async () => {
  const state = initial();
  state.me = { ...state.me, canConsent: false };
  fake({ state });
  render("/streamer/profil");
  expect(await screen.findByText("Zustimmen kann nur der Streamer selbst.")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Zustimmen" })).not.toBeInTheDocument();
});

test("a dach2027 season streams on the own channel, without stats or pay", async () => {
  const state = initial();
  state.me.paid = false;
  state.matches.mine = [match(127, { format: "dach2027", channel: "own", scheduledAt: "2026-11-30T18:30:00Z", hasResult: true, canRelease: false })];
  state.matches.open = [match(140, { format: "dach2027", teamA: kobolde, channel: null, canRelease: false })];
  const calls = fake({ state });
  renderWithProviders(<App />, { route: "/streamer/verguetung" });
  expect(await screen.findByRole("heading", { name: "Deine Streams" })).toBeInTheDocument();
  expect(await screen.findByText("Eigener Kanal")).toBeInTheDocument();
  expect(screen.getByText(/ · Liga 1 · /)).toBeInTheDocument();
  expect(screen.queryByRole("link", { name: "Vergütung" })).not.toBeInTheDocument();
  expect(within(screen.getByRole("navigation", { name: "Streamer-Bereich" })).queryByText("Organisation")).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Zahlen eintragen" })).not.toBeInTheDocument();
  expect(screen.queryByText(/Zahlen fehlen/)).not.toBeInTheDocument();

  const user = userEvent.setup();
  await user.click(screen.getByRole("button", { name: "Bearbeiten" }));
  const edit = within(await screen.findByRole("dialog"));
  expect(edit.queryByRole("radio")).not.toBeInTheDocument();
  await user.click(edit.getByRole("button", { name: "Abbrechen" }));

  await user.click(screen.getAllByRole("link", { name: "Matches" })[0]);
  await user.click(await screen.findByRole("button", { name: /Kartenkobolde.* streamen/ }));
  const claim = within(await screen.findByRole("dialog"));
  expect(claim.getByText(/auf deinem eigenen Kanal/)).toBeInTheDocument();
  expect(claim.queryByRole("radio")).not.toBeInTheDocument();
  await user.click(claim.getByRole("button", { name: "Streamen" }));
  await waitFor(() => expect(calls.find((c) => c.url === "/api/streamer/matches/140/claim")?.body).toEqual({ channel: "own" }));
});
