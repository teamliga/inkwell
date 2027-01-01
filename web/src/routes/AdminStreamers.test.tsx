import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useLocation } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import App from "../App";
import type { AdminStreamer, AdminStreamers, AdminStreams, AdminTwitch } from "../api/adminStreamers";
import { renderWithProviders } from "../test/render";

afterEach(() => vi.unstubAllGlobals());

type Call = { method: string; url: string; body: unknown };

const streamer = (id: number, over: Partial<AdminStreamer> = {}): AdminStreamer => ({
  id,
  slug: `s${id}`,
  name: `Streamer ${id}`,
  public: true,
  account: null,
  upcoming: 0,
  streams: 0,
  statsMissing: 0,
  dueCents: 0,
  paidCents: 0,
  paidAt: null,
  onboarding: { done: 0, total: 7 },
  callDone: false,
  ...over,
});

const list = (): AdminStreamers => ({
  season: { id: 2, name: "Saison 2", rateCents: 1500 },
  paid: true,
  streamers: [
    streamer(3, {
      slug: "demo-streamer",
      name: "Demo-Streamer",
      account: { id: 9, email: "streamer@example.org", status: "active" },
      upcoming: 1,
      streams: 2,
      statsMissing: 1,
      dueCents: 1500,
      onboarding: { done: 5, total: 7 },
    }),
    streamer(4, { name: "Altprofil", public: false }),
  ],
});

const streams = (): AdminStreams => ({
  streams: [
    {
      matchId: 127,
      scheduledAt: "2026-12-03T18:30:00Z",
      stage: "regular",
      matchday: "Spieltag 7",
      division: 1,
      teamA: { slug: "glimmer-gang", name: "Glimmer Gang" },
      teamB: { slug: "mondlicht-mainz", name: "Mondlicht Mainz" },
      streamer: { id: 3, slug: "demo-streamer", name: "Demo-Streamer" },
      channel: "ltd1",
      coStreamer: null,
      stats: null,
    },
  ],
  streamers: [
    { id: 3, slug: "demo-streamer", name: "Demo-Streamer" },
    { id: 4, slug: "s4", name: "Altprofil" },
  ],
});

const twitch = (): AdminTwitch => ({
  enabled: true,
  channels: [
    { channel: "ltd1", login: "lorcanaliga", connectedAt: "2026-11-01T10:00:00Z" },
    { channel: "ltd2", login: null, connectedAt: null },
  ],
});

function fake(over: { list?: AdminStreamers; streams?: AdminStreams } = {}) {
  const calls: Call[] = [];
  const state = { list: list(), streams: streams(), twitch: twitch(), ...over };
  const json = (b: unknown, status = 200) => Response.json(b, { status });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const sent = typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
      calls.push({ method, url, body: sent });
      if (url === "/api/auth/me") return json({ account: { id: 1, email: "kim@example.org", name: "Kim", roles: ["admin"] } });
      if (url === "/api/public/logos") return json({ teams: {} });
      if (url === "/api/admin/streamers" && method === "GET") return json(state.list);
      if (url === "/api/admin/streamers") {
        if (sent.email === "weg@example.org") return json({ error: { code: "x", message: "Dieses Konto ist gesperrt.", field: "email" } }, 409);
        state.list.streamers.push(streamer(5, { name: sent.name, account: sent.email ? { id: 12, email: sent.email, status: "pending" } : null }));
        return json(state.list);
      }
      if (url === "/api/admin/streamers/rate") {
        state.list.season!.rateCents = sent.rateCents;
        return json(state.list);
      }
      if (url === "/api/admin/streamers/3/call") {
        state.list.streamers[0].callDone = sent.done;
        return json(state.list);
      }
      if (url === "/api/admin/twitch") return json(state.twitch);
      if (url === "/api/admin/twitch/ltd1/disconnect") {
        state.twitch.channels[0] = { channel: "ltd1", login: null, connectedAt: null };
        return json(state.twitch);
      }
      if (url === "/api/admin/streams") return json(state.streams);
      if (url === "/api/admin/streams/127") {
        const to = state.streams.streamers.find((s) => s.id === sent.streamerId)!;
        state.streams.streams[0] = { ...state.streams.streams[0], streamer: to, channel: sent.channel, coStreamer: sent.coStreamer || null };
        return json(state.streams);
      }
      return json({ error: { code: "not_found", message: "Gibt es nicht" } }, 404);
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

test("/admin/streamer lists the profiles with account, onboarding, streams and money, under Personal", async () => {
  fake();
  render("/admin/streamer");
  const demo = (await screen.findByText("Demo-Streamer")).closest("tr")!;
  expect(within(demo).getByText("streamer@example.org")).toBeInTheDocument();
  expect(within(demo).getByText("Aktiv")).toBeInTheDocument();
  expect(within(demo).getByText("5/7")).toBeInTheDocument();
  expect(within(demo).getByText("1 anstehend")).toBeInTheDocument();
  expect(within(demo).getByText("2 Streams")).toBeInTheDocument();
  expect(within(demo).getByText("1 ohne Zahlen")).toBeInTheDocument();
  expect(within(demo).getByText("15,00 € fällig")).toBeInTheDocument();
  const old = screen.getByText("Altprofil").closest("tr")!;
  expect(within(old).getByText("Kein Konto")).toBeInTheDocument();
  expect(within(old).getByText("Versteckt")).toBeInTheDocument();
  const nav = within(screen.getByRole("navigation", { name: "Verwaltung" }));
  expect(nav.getByRole("link", { name: "Streamer" })).toHaveAttribute("aria-current", "page");
  expect(screen.getByLabelText("Betrag in Euro")).toHaveValue("15");
});

test("a streamer is created with an email, and a refused email lands at its field", async () => {
  const calls = fake();
  const user = userEvent.setup();
  render("/admin/streamer");
  await user.click(await screen.findByRole("button", { name: "Neuer Streamer" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Neuer Streamer" }));
  await user.type(dialog.getByLabelText("Name"), " Neo ");
  const email = dialog.getByLabelText("E-Mail (optional)");
  await user.type(email, "weg@example.org");
  await user.click(dialog.getByRole("button", { name: "Anlegen" }));
  expect(await dialog.findByText("Dieses Konto ist gesperrt.")).toBeInTheDocument();
  expect(email).toHaveAttribute("aria-invalid", "true");

  await user.clear(email);
  await user.type(email, "neo@example.org");
  await user.click(dialog.getByRole("button", { name: "Anlegen" }));
  const row = (await screen.findByText("Neo")).closest("tr")!;
  expect(within(row).getByText("Eingeladen")).toBeInTheDocument();
  expect(posts(calls).at(-1)).toEqual({ method: "POST", url: "/api/admin/streamers", body: { name: "Neo", email: "neo@example.org" } });
});

test("the rate is saved in cents, and the call step is ticked from the row menu", async () => {
  const calls = fake();
  const user = userEvent.setup();
  render("/admin/streamer");
  const rate = await screen.findByLabelText("Betrag in Euro");
  await user.clear(rate);
  await user.type(rate, "17,50");
  await user.click(screen.getByRole("button", { name: "Satz speichern" }));
  await vi.waitFor(() => expect(posts(calls).at(-1)?.body).toEqual({ rateCents: 1750 }));

  await user.click(screen.getByRole("button", { name: "Aktionen für Demo-Streamer" }));
  await user.click(await screen.findByRole("menuitem", { name: "Gespräch als geführt markieren" }));
  await vi.waitFor(() => expect(within(screen.getByText("Demo-Streamer").closest("tr")!).getByText("Gespräch geführt")).toBeInTheDocument());
  expect(posts(calls).at(-1)).toEqual({ method: "POST", url: "/api/admin/streamers/3/call", body: { done: true } });
});

test("deleting a streamer with streams is blocked", async () => {
  fake();
  const user = userEvent.setup();
  render("/admin/streamer");
  await user.click(await screen.findByRole("button", { name: "Aktionen für Demo-Streamer" }));
  expect(await screen.findByRole("menuitem", { name: /Löschen/ })).toHaveAttribute("aria-disabled", "true");
});

test("the Twitch box connects by plain link, disconnects after confirming, and says how OAuth went", async () => {
  const calls = fake();
  const user = userEvent.setup();
  render("/admin/streamer?twitch=ok");
  expect(await screen.findByText("Twitch-Kanal verbunden.")).toBeInTheDocument();
  await vi.waitFor(() => expect(screen.getByTestId("where")).toHaveTextContent(/^\/admin\/streamer$/));
  expect(await screen.findByText(/Verbunden als lorcanaliga/)).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "Liga-Kanal 2 mit Twitch verbinden" })).toHaveAttribute("href", "/api/admin/twitch/connect/ltd2");
  expect(screen.getByRole("link", { name: "Liga-Kanal 1 mit Twitch verbinden" })).toHaveAttribute("href", "/api/admin/twitch/connect/ltd1");

  await user.click(screen.getByRole("button", { name: "Liga-Kanal 1 trennen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Liga-Kanal 1 trennen?" }));
  expect(posts(calls)).toEqual([]);
  await user.click(dialog.getByRole("button", { name: "Trennen" }));
  await vi.waitFor(() => expect(screen.queryByText(/Verbunden als lorcanaliga/)).not.toBeInTheDocument());
  expect(posts(calls).map((c) => c.url)).toEqual(["/api/admin/twitch/ltd1/disconnect"]);
});

test("a failed Twitch connection says so", async () => {
  fake();
  render("/admin/streamer?twitch=error");
  expect(await screen.findByText(/Twitch hat die Verbindung nicht bestätigt/)).toBeInTheDocument();
});

test("the streams tab assigns a stream to another streamer and links the CSV", async () => {
  const calls = fake();
  const user = userEvent.setup();
  render("/admin/streamer");
  await user.click(await screen.findByRole("tab", { name: "Streams" }));
  expect(screen.getByTestId("where")).toHaveTextContent("/admin/streamer?ansicht=streams");
  expect(await screen.findByRole("link", { name: "Zahlen als CSV" })).toHaveAttribute("href", "/api/admin/streams.csv");
  const row = (await screen.findByText("Glimmer Gang – Mondlicht Mainz")).closest("tr")!;
  expect(within(row).getByText("Liga-Kanal 1")).toBeInTheDocument();
  expect(within(row).getByText("Fehlen")).toBeInTheDocument();

  await user.click(within(row).getByRole("button", { name: "Stream für Glimmer Gang – Mondlicht Mainz zuteilen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Stream zuteilen" }));
  await user.click(dialog.getByRole("combobox", { name: "Streamer" }));
  await user.click(await screen.findByRole("option", { name: "Altprofil" }));
  await user.click(dialog.getByRole("combobox", { name: "Kanal" }));
  await user.click(await screen.findByRole("option", { name: "Liga-Kanal 2" }));
  await user.type(dialog.getByLabelText("Co-Streamer (optional)"), "Kim");
  await user.click(dialog.getByRole("button", { name: "Speichern" }));
  await vi.waitFor(() => expect(within(screen.getByText("Glimmer Gang – Mondlicht Mainz").closest("tr")!).getByText("Altprofil")).toBeInTheDocument());
  expect(posts(calls).at(-1)).toEqual({ method: "POST", url: "/api/admin/streams/127", body: { streamerId: 4, channel: "ltd2", coStreamer: "Kim" } });
});

test("audit labels name the streamer actions", async () => {
  const { de } = await import("../i18n/de");
  const actions = de.admin.activity.actions;
  for (const a of [
    "streamer.create", "streamer.update", "streamer.delete", "streamer.photo", "streamer.link", "streamer.onboarding",
    "stream.claim", "stream.release", "stream.update", "stream.stats", "stream.assign", "streamer.payout", "season.stream_rate",
    "caster_link.create", "caster_link.delete", "twitch.connect", "twitch.disconnect", "twitch.title", "twitch.commercial", "twitch.raid",
  ]) {
    expect(actions[a], a).toBeTruthy();
  }
});

test("a dach2027 season has no rate, pay, stats or channel to pick", async () => {
  const s4 = streams();
  s4.streams[0] = { ...s4.streams[0], format: "dach2027", channel: "own" };
  const calls = fake({ list: { ...list(), season: null, paid: false }, streams: s4 });
  const user = userEvent.setup();
  renderWithProviders(<App />, { route: "/admin/streamer" });
  await user.click(await screen.findByRole("button", { name: /Demo-Streamer/ }));
  expect(await screen.findByRole("menuitem", { name: "Profil bearbeiten" })).toBeInTheDocument();
  expect(screen.queryByRole("menuitem", { name: "Auszahlung eintragen" })).not.toBeInTheDocument();
  await user.keyboard("{Escape}");
  expect(screen.queryByText("Satz pro Stream")).not.toBeInTheDocument();
  expect(screen.queryByRole("columnheader", { name: "Vergütung" })).not.toBeInTheDocument();

  await user.click(screen.getByRole("tab", { name: "Streams" }));
  await user.click(await screen.findByRole("button", { name: /^Stream für .* zuteilen$/ }));
  expect(screen.queryByRole("link", { name: "Zahlen als CSV" })).not.toBeInTheDocument();
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.queryByRole("combobox", { name: "Kanal" })).not.toBeInTheDocument();
  await user.type(dialog.getByLabelText("Co-Streamer (optional)"), "Kim");
  await user.click(dialog.getByRole("button", { name: "Speichern" }));
  await waitFor(() => expect(calls.find((c) => c.url === "/api/admin/streams/127")?.body).toEqual({ streamerId: 3, channel: "own", coStreamer: "Kim" }));
});
