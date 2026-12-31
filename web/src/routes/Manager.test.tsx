import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useLocation } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import App from "../App";
import type { Role } from "../api/auth";
import type { ManagerTeam, OnboardingStep, ManagerTeamRef } from "../api/manager";
import type { TeamAddresses } from "../api/managerData";
import type { TeamSchedule } from "../api/managerSchedule";
import { renderWithProviders } from "../test/render";

afterEach(() => vi.unstubAllGlobals());

type Call = { method: string; url: string; body: unknown };

const body = (slug: string, name: string, over: Partial<ManagerTeam> = {}): ManagerTeam => ({
  team: {
    slug,
    name,
    short: null,
    discord: "https://discord.gg/abc",
    founded: "2023",
    logoUrl: null,
    logoScale: 1,
    homepage: "",
    instagram: "",
    twitch: "",
    youtube: "",
    twitterX: "",
    consent: null,
    canConsent: true,
  },
  season: { id: 3, name: "Saison 3" },
  division: 1,
  roster: [
    { slug: "anton-wolf", name: "Anton Wolf", role: "captain" },
    { slug: "bea-berg", name: "Bea Berg", role: "player" },
    { slug: "cem-celik", name: "Cem Çelik", role: "sub" },
  ],
  matches: [
    {
      id: 11,
      stage: "regular",
      matchday: "Spieltag 1",
      scheduledAt: "2026-10-01T18:00:00Z",
      opponent: { slug: "kartenkobolde", name: "Kartenkobolde" },
      isA: true,
      published: true,
      hasResult: true,
      scoreFor: 2,
      scoreAgainst: 2,
      result: "W",
      decidedBy: "games",
      judge: "Conny",
      streamer: "Lumi",
      streamUrl: "https://www.twitch.tv/ltd1",
      vodUrl: "https://www.twitch.tv/videos/11",
    },
    {
      id: 12,
      stage: "regular",
      matchday: "Spieltag 5",
      scheduledAt: "2026-11-20T18:00:00Z",
      opponent: { slug: "funkenflug", name: "Funkenflug Hamburg" },
      isA: false,
      published: false,
      hasResult: false,
      scoreFor: null,
      scoreAgainst: null,
      result: null,
      judge: null,
      streamer: "Lumi",
      streamUrl: "https://www.twitch.tv/ltd1",
      vodUrl: null,
    },
  ],
  onboarding: [
    { step: "profile", done: true, manual: false, doneAt: "2026-10-01T10:00:00Z" },
    { step: "logo", done: false, manual: false, doneAt: null },
    { step: "roster", done: true, manual: false, doneAt: "2026-10-01T10:00:00Z" },
    { step: "rules", done: false, manual: true, doneAt: null },
    { step: "discord", done: false, manual: true, doneAt: null },
  ],
  ...over,
});

const undated = (id: number, team: string, respondBy: string, status: "open" | "proposed" | "awaiting_us"): TeamSchedule["matches"][number] => ({
  id,
  label: team,
  stage: "regular",
  matchdayNo: 9,
  opponent: { slug: team.toLowerCase().replace(/\s+/g, "-"), name: team },
  isA: true,
  hasResult: false,
  scheduledAt: null,
  window: null,
  respondBy,
  agreementOnly: false,
  provisional: false,
  status,
});

type Fake = { refs?: ManagerTeamRef[]; roles?: Role[]; schedule?: TeamSchedule["matches"]; addresses?: TeamAddresses; onboarding?: OnboardingStep[] };

function fakeManager({ refs = [{ slug: "glimmer-gang", name: "Glimmer Gang", logoUrl: null }], roles = ["manager"], schedule = [], addresses, onboarding }: Fake = {}) {
  let stored = addresses ?? { enabled: true, shipping: { address: null, updatedAt: null }, billing: { address: null, updatedAt: null } };
  const calls: Call[] = [];
  const teams = new Map(
    refs.map((r) => {
      const team = body(r.slug, r.name);
      team.team.canConsent = roles.includes("manager");
      if (onboarding) team.onboarding = onboarding;
      return [r.slug, team] as const;
    }),
  );
  const json = (b: unknown, status = 200) => Response.json(b, { status });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const sent = typeof init?.body === "string" ? JSON.parse(init.body) : init?.body;
      calls.push({ method, url, body: sent });
      if (url === "/api/auth/me") return json({ account: { id: 7, email: "mo@example.org", name: "Mo", roles } });
      if (url === "/api/manager/teams") return json(refs);
      if (url === "/api/public/logos") return json({ teams: {} });
      const m = url.match(/^\/api\/manager\/team\/([^/]+)(\/.*)?$/);
      const team = m && teams.get(m[1]);
      if (team && method === "GET" && !m[2]) return json(team);
      if (team && m[2] === "/schedule") return json({ season: team.season, calendarUrl: "", slots: [], matches: schedule });
      if (team && m[2] === "/addresses") return json(stored);
      const kind = team && m[2]?.match(/^\/addresses\/(shipping|billing)(\/delete)?$/);
      if (kind) {
        if (!kind[2] && !sent.zip) return json({ error: { code: "bad_request", message: "Bitte gib die Postleitzahl an.", field: "zip" } }, 400);
        stored = { ...stored, [kind[1]]: kind[2] ? { address: null, updatedAt: null } : { address: sent, updatedAt: "2026-11-08T12:00:00Z" } };
        return json(stored);
      }
      if (team && method === "POST") {
        const step = m[2]?.match(/^\/onboarding\/(\w+)$/)?.[1];
        if (step) {
          team.onboarding = team.onboarding.map((s) => (s.step === step ? { ...s, done: sent.done } : s));
          return json(team);
        }
        if (m[2] === "/profile") {
          if (!sent.discord.startsWith("https://")) return json({ error: { code: "invalid", message: "Bitte eine https-Adresse.", field: "discord" } }, 400);
          if (sent.homepage && !sent.homepage.startsWith("https://")) {
            return json({ error: { code: "invalid", message: "Der Homepage-Link muss eine https-Adresse sein.", field: "homepage" } }, 400);
          }
          team.team = { ...team.team, ...sent };
          return json(team);
        }
        if (m[2] === "/consent") {
          team.team = { ...team.team, consent: sent.consent ? { at: "2026-12-18T10:00:00Z", by: "Mo" } : null };
          return json(team);
        }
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

test("the checklist shows what's done, links what's open and ticks the manual steps", async () => {
  const calls = fakeManager();
  const user = userEvent.setup();
  render("/manager");
  const list = within(await screen.findByRole("region", { name: "Erste Schritte" }));
  expect(list.getByText("2 von 5 erledigt")).toBeInTheDocument();
  const logo = within(list.getByText("Logo hochladen").closest("li")!);
  expect(logo.getByText("Offen")).toBeInTheDocument();
  expect(logo.getByRole("link", { name: "Zum Logo" })).toHaveAttribute("href", "/manager/profil");
  const profile = within(list.getByText("Teamprofil ausfüllen").closest("li")!);
  expect(profile.getByText("Erledigt")).toBeInTheDocument();
  expect(profile.queryByRole("link")).not.toBeInTheDocument();

  const discord = list.getByRole("checkbox", { name: "Dem Liga-Discord beigetreten" });
  expect(discord).not.toBeChecked();
  await user.click(discord);
  await vi.waitFor(() => expect(list.getByText("3 von 5 erledigt")).toBeInTheDocument());
  expect(discord).toBeChecked();
  expect(calls.find((c) => c.method === "POST")).toEqual({ method: "POST", url: "/api/manager/team/glimmer-gang/onboarding/discord", body: { done: true } });
});

test("a season under the 2027 concept has its own first steps", async () => {
  fakeManager({
    onboarding: [
      { step: "country", done: false, manual: false, doneAt: null },
      { step: "dach_roster", done: false, manual: false, doneAt: null },
      { step: "helpers", done: false, manual: true, doneAt: null },
      { step: "dach_rules", done: false, manual: true, doneAt: null },
    ],
  });
  render("/manager");
  const list = within(await screen.findByRole("region", { name: "Erste Schritte" }));
  expect(list.getByText("Land des Teams angeben")).toBeInTheDocument();
  expect(list.getByText(/jede mindestens 13 Jahre alt/)).toBeInTheDocument();
  expect(list.getByRole("checkbox", { name: "Stellvertretung geklärt" })).not.toBeChecked();
  expect(list.getAllByRole("link", { name: "Zum Kader" }).map((a) => a.getAttribute("href"))).toEqual(Array(3).fill("/manager/kader"));
  expect(list.getByRole("link", { name: "Zum Regelwerk" })).toHaveAttribute("href", "/regelwerk");
});

test("the overview lists upcoming matches before results", async () => {
  fakeManager();
  render("/manager");
  const matches = within(await screen.findByRole("region", { name: "Spiele" }));
  const headings = matches.getAllByRole("heading", { level: 3 }).map((h) => h.textContent);
  expect(headings).toEqual(["Anstehend", "Ergebnisse"]);
  expect(matches.getByText("gegen Funkenflug Hamburg")).toBeInTheDocument();
  expect(matches.getByText(/Spieltag 5 ·/)).toBeInTheDocument();
  expect(matches.queryByText("Ergebnis noch nicht veröffentlicht")).not.toBeInTheDocument();
  expect(matches.getByText("2:2")).toBeInTheDocument();
  expect(matches.getByText("nach Spielen")).toBeInTheDocument();
  expect(matches.getByTitle("Sieg")).toBeInTheDocument();
  expect(matches.getByRole("link", { name: /^gegen Kartenkobolde/ })).toHaveAttribute("href", "/match/11");
});

test("the team picker only shows with more than one team and switches the team", async () => {
  fakeManager();
  const { unmount } = render("/manager");
  expect(await screen.findByRole("region", { name: "Erste Schritte" })).toBeInTheDocument();
  expect(screen.queryByRole("combobox", { name: "Team" })).not.toBeInTheDocument();
  unmount();

  const calls = fakeManager({
    refs: [
      { slug: "glimmer-gang", name: "Glimmer Gang", logoUrl: null },
      { slug: "tintenfische-koeln", name: "Tintenfische Köln", logoUrl: null },
    ],
    roles: ["admin"],
  });
  const user = userEvent.setup();
  render("/manager");
  const picker = await screen.findByRole("combobox", { name: "Team" });
  expect(picker).toHaveTextContent("Glimmer Gang");
  await user.click(picker);
  await user.click(await screen.findByRole("option", { name: "Tintenfische Köln" }));
  await vi.waitFor(() => expect(screen.getByTestId("where")).toHaveTextContent("/manager?team=tintenfische-koeln"));
  await vi.waitFor(() => expect(calls.some((c) => c.url === "/api/manager/team/tintenfische-koeln")).toBe(true));
  const nav = within(screen.getByRole("navigation", { name: "Teambereich" }));
  expect(nav.getByRole("link", { name: "Profil" })).toHaveAttribute("href", "/manager/profil?team=tintenfische-koeln");
});

test("an account without a team learns that an admin links it", async () => {
  fakeManager({ refs: [] });
  render("/manager");
  expect(await screen.findByRole("heading", { level: 1, name: "Noch kein Team verknüpft" })).toBeInTheDocument();
  expect(screen.getByText(/keinem Team zugeordnet/)).toBeInTheDocument();
});

test("the manager area is closed to accounts without the role", async () => {
  fakeManager({ roles: ["judge"] });
  render("/manager");
  expect(await screen.findByRole("heading", { level: 1, name: "Der Teambereich ist für Teammanager." })).toBeInTheDocument();
});

test("the profile saves Discord and founding year and shows field errors", async () => {
  const calls = fakeManager();
  const user = userEvent.setup();
  render("/manager/profil");
  const discord = await screen.findByLabelText("Discord-Link");
  expect(discord).toHaveValue("https://discord.gg/abc");
  expect(screen.queryByText("Nicht gespeichert")).not.toBeInTheDocument();
  await user.clear(discord);
  await user.type(discord, "discord.gg/neu");
  expect(screen.getByText("Nicht gespeichert")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Speichern" }));
  expect(await screen.findByText("Bitte eine https-Adresse.")).toBeInTheDocument();

  await user.clear(discord);
  await user.type(discord, "https://discord.gg/neu");
  await user.clear(screen.getByLabelText("Gegründet"));
  await user.type(screen.getByLabelText("Gegründet"), "2024");
  await user.click(screen.getByRole("button", { name: "Speichern" }));
  expect(await screen.findByText("Profil gespeichert")).toBeInTheDocument();
  expect(calls.filter((c) => c.url === "/api/manager/team/glimmer-gang/profile").at(-1)?.body).toEqual({
    discord: "https://discord.gg/neu",
    founded: "2024",
    homepage: "",
    instagram: "",
    twitch: "",
    youtube: "",
    twitterX: "",
  });
  await vi.waitFor(() => expect(screen.queryByText("Nicht gespeichert")).not.toBeInTheDocument());
});

test("the start page counts down, big and red, to the deadline of the match without a date", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true, now: new Date("2026-11-24T14:37:00Z") });
  try {
    fakeManager({
      schedule: [undated(141, "Kartenkobolde", "2026-11-30T23:00:00Z", "open"), undated(140, "Team Secret Rare", "2026-11-24T23:00:00Z", "proposed")],
    });
    render("/manager");
    const alert = within(await screen.findByRole("region", { name: "Termin offen" }));
    expect(alert.getByText("Noch 8 Stunden und 23 Minuten, bis das Spiel gegen Team Secret Rare terminiert sein muss.")).toBeInTheDocument();
    expect(alert.getByText(/Spieltag 9 · Frist: .* · Euer Vorschlag ist noch unbeantwortet\./)).toBeInTheDocument();
    expect(alert.getByText("Ein weiteres Spiel hat auch noch keinen Termin.")).toBeInTheDocument();
    expect(alert.getByRole("link", { name: "Zum Termin" })).toHaveAttribute("href", "/manager/termine/140");
    // It counts down every minute, so it must not be an alert a screen reader repeats.
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  } finally {
    vi.useRealTimers();
  }
});

test("a passed deadline says so, and with every match dated there is no alert", async () => {
  fakeManager({ schedule: [undated(140, "Team Secret Rare", "2020-01-01T00:00:00Z", "open")] });
  const first = render("/manager");
  expect(await screen.findByText("Die Frist für den Termin gegen Team Secret Rare ist abgelaufen. Meldet euch bei der Ligaleitung.")).toBeInTheDocument();
  first.unmount();
  fakeManager();
  render("/manager");
  await screen.findByRole("region", { name: "Erste Schritte" });
  expect(screen.queryByRole("region", { name: "Termin offen" })).not.toBeInTheDocument();
});

test("matches name their streamer and judge and link the stream, played ones the recording", async () => {
  fakeManager();
  render("/manager");
  const played = (await screen.findByText("gegen Kartenkobolde")).closest("li")!;
  expect(within(played).getByText("Stream: Lumi")).toBeInTheDocument();
  expect(within(played).getByText("Judge: Conny")).toBeInTheDocument();
  expect(within(played).getByRole("link", { name: "Match-Ansicht im Stream: Spiel gegen Kartenkobolde" })).toHaveAttribute("href", "https://www.twitch.tv/videos/11");
  const upcoming = screen.getByText("gegen Funkenflug Hamburg").closest("li")!;
  expect(within(upcoming).queryByText(/^Judge:/)).not.toBeInTheDocument();
  expect(within(upcoming).getByRole("link", { name: "Zum Stream: Spiel gegen Funkenflug Hamburg" })).toHaveAttribute("href", "https://www.twitch.tv/ltd1");
});

test("shipping and billing address are kept apart, and the data export downloads", async () => {
  const user = userEvent.setup();
  const calls = fakeManager();
  render("/manager/versand");
  const shipping = within(await screen.findByRole("region", { name: "Versandadresse" }));
  const billing = within(screen.getByRole("region", { name: "Rechnungsadresse" }));
  expect(billing.getByText(/Die Rechnung für den Ligabeitrag geht dann an die Versandadresse/)).toBeInTheDocument();
  await user.type(shipping.getByLabelText("Name oder Verein"), "Glimmer Gang e. V.");
  await user.type(shipping.getByLabelText("Straße und Hausnummer"), "Funkelweg 3");
  await user.type(shipping.getByLabelText("Ort"), "Köln");
  await user.type(shipping.getByLabelText("PLZ"), "50667");
  await user.click(shipping.getByRole("button", { name: "Adresse speichern" }));
  await vi.waitFor(() =>
    expect(calls.filter((c) => c.method === "POST").at(-1)).toMatchObject({
      url: "/api/manager/team/glimmer-gang/addresses/shipping",
      body: { name: "Glimmer Gang e. V.", zip: "50667", country: "Deutschland" },
    }),
  );
  const saved = within(await screen.findByRole("region", { name: "Versandadresse" }));
  expect(await saved.findByText(/Gespeichert am/)).toBeInTheDocument();
  expect(saved.getByLabelText("Ort")).toHaveValue("Köln");
  // The billing address is still its own, empty form.
  expect(within(screen.getByRole("region", { name: "Rechnungsadresse" })).getByLabelText("Ort")).toHaveValue("");

  const download = within(screen.getByRole("region", { name: "Datenauskunft (DSGVO)" })).getByRole("link", { name: "Datenauskunft herunterladen" });
  expect(download).toHaveAttribute("href", "/api/manager/team/glimmer-gang/export");
  expect(download).toHaveAttribute("download");
  expect(screen.getByRole("link", { name: "Versand & Rechnung" })).toHaveAttribute("href", "/manager/versand");
});

test("without the key the shipping page explains itself but still offers the export", async () => {
  fakeManager({ addresses: { enabled: false, shipping: { address: null, updatedAt: null }, billing: { address: null, updatedAt: null } } });
  render("/manager/versand");
  expect(await screen.findByText("Adressen lassen sich noch nicht hinterlegen")).toBeInTheDocument();
  expect(screen.queryByRole("region", { name: "Versandadresse" })).not.toBeInTheDocument();
  expect(screen.getByRole("link", { name: "Datenauskunft herunterladen" })).toBeInTheDocument();
});

test("the profile edits the team's links, which stay hidden until the team agrees", async () => {
  const calls = fakeManager();
  const user = userEvent.setup();
  render("/manager/profil");
  const homepage = await screen.findByLabelText("Website");
  expect(screen.getAllByText("Nicht öffentlich, bis euer Team der Veröffentlichung zustimmt.").length).toBeGreaterThan(0);
  await user.type(homepage, "http://glimmer.example");
  await user.click(screen.getByRole("button", { name: "Speichern" }));
  expect(await screen.findByText("Der Homepage-Link muss eine https-Adresse sein.")).toBeInTheDocument();
  await user.clear(homepage);
  await user.type(homepage, "https://glimmer.example");
  await user.type(screen.getByLabelText("Instagram"), "https://instagram.example/glimmer");
  await user.click(screen.getByRole("button", { name: "Speichern" }));
  expect(await screen.findByText("Profil gespeichert")).toBeInTheDocument();
  expect(calls.filter((c) => c.url === "/api/manager/team/glimmer-gang/profile").at(-1)?.body).toMatchObject({
    homepage: "https://glimmer.example",
    instagram: "https://instagram.example/glimmer",
    twitch: "",
  });
});

test("a manager gives and withdraws the team's consent to publish", async () => {
  const calls = fakeManager();
  const user = userEvent.setup();
  render("/manager/profil");
  const card = within((await screen.findByRole("heading", { name: "Veröffentlichung" })).closest("section, div[class*=card], article") ?? document.body);
  expect(card.getByText(/Noch keine Zustimmung/)).toBeInTheDocument();
  await user.click(card.getByRole("button", { name: "Zustimmen" }));
  expect(await card.findByText(/Zugestimmt am .* von Mo\./)).toBeInTheDocument();
  expect(calls.filter((c) => c.url === "/api/manager/team/glimmer-gang/consent").at(-1)?.body).toEqual({ consent: true });
  expect(screen.queryByText("Nicht öffentlich, bis euer Team der Veröffentlichung zustimmt.")).not.toBeInTheDocument();
  await user.click(card.getByRole("button", { name: "Zustimmung zurückziehen" }));
  await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Zurückziehen" }));
  expect(await card.findByText(/Noch keine Zustimmung/)).toBeInTheDocument();
  expect(calls.filter((c) => c.url === "/api/manager/team/glimmer-gang/consent").at(-1)?.body).toEqual({ consent: false });
});

test("an admin who doesn't manage the team can withdraw its consent but not give it", async () => {
  fakeManager({ roles: ["admin"] });
  render("/manager/profil?team=glimmer-gang");
  expect(await screen.findByText(/Noch keine Zustimmung/)).toBeInTheDocument();
  expect(screen.getByText("Zustimmen können nur die Manager des Teams selbst.")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Zustimmen" })).not.toBeInTheDocument();
});
