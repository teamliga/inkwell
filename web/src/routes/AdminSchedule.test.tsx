import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import App from "../App";
import type { AdminSchedule, ScheduleMatch, SchedulePlan, ScheduleTeam } from "../api/adminSchedule";
import { renderWithProviders } from "../test/render";

afterEach(() => vi.unstubAllGlobals());

type Call = { method: string; url: string; body: unknown };

const team = (id: number, name: string, division: number): ScheduleTeam => ({ id, name, slug: name.toLowerCase(), division });
const [alpha, beta, gamma, delta, epsilon] = [team(1, "Alpha", 1), team(2, "Beta", 1), team(3, "Gamma", 1), team(4, "Delta", 2), team(5, "Epsilon", 2)];

const base: Omit<ScheduleMatch, "id" | "teamA" | "teamB"> = {
  stage: "regular",
  stageLabel: null,
  matchdayId: 1,
  matchdayNo: 1,
  scheduledAt: null,
  matchDate: null,
  published: false,
  hasResult: false,
  official: false,
  isLive: false,
  featured: false,
  blindMode: false,
  streamUrl: null,
  vodUrl: null,
  judge: null,
  streamer: null,
  imported: false,
  games: 0,
  decks: 0,
  dateOverdue: false,
};

function schedule(): AdminSchedule {
  return {
    season: { id: 3, name: "Saison 3", current: true },
    seasons: [{ id: 3, name: "Saison 3", current: true }],
    matchdays: [
      { id: 1, no: 1, dateFrom: "2026-09-07", dateTo: "2026-09-20", reportBy: "" },
      { id: 2, no: 2, dateFrom: "2026-09-21", dateTo: "2026-10-04", reportBy: "" },
    ],
    teams: [alpha, beta, gamma, delta, epsilon],
    matches: [
      {
        ...base,
        id: 10,
        teamA: alpha,
        teamB: beta,
        scheduledAt: "2026-09-10T17:30:00Z",
        matchDate: "2026-09-10T19:30",
        published: true,
        hasResult: true,
        games: 6,
        judge: { id: 7, name: "Kim" },
      },
      { ...base, id: 11, teamA: delta, teamB: epsilon, featured: true, imported: true },
      { ...base, id: 12, matchdayId: 2, matchdayNo: 2, teamA: gamma, teamB: alpha },
      { ...base, id: 20, stage: "final", stageLabel: "Finale", matchdayId: null, matchdayNo: null, teamA: alpha, teamB: beta },
    ],
    judges: [{ id: 7, name: "Kim" }],
    streamers: [{ id: 8, name: "Sam" }],
  };
}

const plan: SchedulePlan = {
  matches: [
    { matchdayNo: 1, teamA: gamma, teamB: alpha },
    { matchdayNo: 2, teamA: beta, teamB: gamma },
  ],
  skipped: 1,
  unplaced: [{ matchdayNo: 2, teamA: alpha, teamB: beta }],
  applied: false,
  check: null,
};

// fakeSchedule answers the auth and schedule API and records every call. A
// match of Alpha and Gamma on matchday 2 exists already.
function fakeSchedule(data = schedule()) {
  const calls: Call[] = [];
  const json = (body: unknown, status = 200) => Response.json(body, { status });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = init?.body ? JSON.parse(init.body as string) : undefined;
      calls.push({ method, url, body });
      if (method === "GET" && url.startsWith("/api/admin/schedule")) return json(data);
      switch (`${method} ${url}`) {
        case "GET /api/auth/me":
          return json({ account: { id: 1, email: "kim@example.org", name: "Kim", roles: ["admin"] } });
        case "POST /api/admin/schedule": {
          if (body.matchday === 2 && [body.teamA, body.teamB].includes(1) && [body.teamA, body.teamB].includes(3)) {
            return json({ error: { code: "conflict", message: "Diese Paarung gibt es an diesem Spieltag schon.", field: "teamB" } }, 409);
          }
          const added = { ...base, id: 30, matchdayId: body.matchday, matchdayNo: 2, teamA: beta, teamB: gamma };
          data.matches.push(added);
          return json(added);
        }
        case "POST /api/admin/schedule/generate":
          return json({ ...plan, applied: !body.dryRun });
      }
      return json({ error: { code: "not_found", message: "Gibt es nicht" } }, 404);
    }),
  );
  return calls;
}

const render = (route: string) => renderWithProviders(<App />, { route });

const row = (text: string) => screen.getAllByText(text).map((el) => el.closest("tr")!);

test("/admin/spielplan lists the matches by matchday and stage, filtered by division", async () => {
  fakeSchedule();
  const user = userEvent.setup();
  render("/admin/spielplan");
  expect(await screen.findByRole("rowheader", { name: "Spieltag 1 · 07.09.–20.09.2026" })).toBeInTheDocument();
  expect(screen.getByRole("rowheader", { name: "Finale" })).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "Spielplan" })).toHaveAttribute("aria-current", "page");

  const [played, final] = row("Alpha – Beta");
  expect(within(played).getByText("veröffentlicht")).toBeInTheDocument();
  expect(within(played).getByText("Ergebnis")).toBeInTheDocument();
  expect(within(played).getByText("Judge: Kim")).toBeInTheDocument();
  expect(within(played).getAllByText(/19:30/).length).toBeGreaterThan(0);
  const [other] = row("Delta – Epsilon");
  expect(within(other).getAllByText("kein Termin").length).toBeGreaterThan(0);
  expect(within(other).getByText("Importiert")).toBeInTheDocument();
  expect(within(other).getByText("featured")).toBeInTheDocument();
  expect(within(final).queryByText("veröffentlicht")).not.toBeInTheDocument();

  await user.click(screen.getByLabelText("Division"));
  await user.click(await screen.findByRole("option", { name: "Division 2" }));
  expect(await screen.findByText("Delta – Epsilon")).toBeInTheDocument();
  expect(screen.queryByText("Alpha – Beta")).not.toBeInTheDocument();
  expect(screen.queryByRole("rowheader", { name: /Spieltag 2/ })).not.toBeInTheDocument();
});

test("a played match links to its result and can't be deleted; knockout matches go to the playoffs", async () => {
  fakeSchedule();
  const user = userEvent.setup();
  render("/admin/spielplan");
  const [, final] = await vi.waitFor(() => row("Alpha – Beta"));
  await user.click(within(row("Alpha – Beta")[0]).getByRole("button", { name: "Aktionen für Alpha – Beta" }));
  expect(await screen.findByRole("menuitem", { name: "Ergebnis eintragen" })).toHaveAttribute("href", "/admin/ergebnisse/10");
  expect(screen.getByRole("menuitem", { name: /^Löschen.*schon ein Ergebnis/ })).toHaveAttribute("aria-disabled", "true");
  await user.keyboard("{Escape}");

  await user.click(within(final).getByRole("button", { name: "Aktionen für Alpha – Beta" }));
  expect(await screen.findByRole("menuitem", { name: "Unter Playoffs bearbeiten" })).toHaveAttribute("href", "/admin/playoffs");
  expect(screen.getByRole("menuitem", { name: "Ergebnis eintragen" })).toHaveAttribute("href", "/admin/ergebnisse/20");
  expect(screen.queryByRole("menuitem", { name: /Löschen/ })).not.toBeInTheDocument();
});

test("an official score alone keeps the match and its teams", async () => {
  const data = schedule();
  Object.assign(data.matches[1], { official: true });
  fakeSchedule(data);
  const user = userEvent.setup();
  render("/admin/spielplan");
  await user.click(await screen.findByRole("button", { name: "Aktionen für Delta – Epsilon" }));
  expect(await screen.findByRole("menuitem", { name: /^Löschen.*schon ein Ergebnis/ })).toHaveAttribute("aria-disabled", "true");
  await user.click(screen.getByRole("menuitem", { name: "Bearbeiten" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Delta – Epsilon bearbeiten" }));
  expect(dialog.getByText("Für das Spiel ist schon etwas eingetragen, die Teams bleiben.")).toBeInTheDocument();
});

async function openCreate() {
  const user = userEvent.setup();
  render("/admin/spielplan");
  await user.click(await screen.findByRole("button", { name: "Spiel anlegen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Spiel anlegen" }));
  const pick = async (label: string, option: string) => {
    await user.click(dialog.getByLabelText(label));
    await user.click(await screen.findByRole("option", { name: option }));
  };
  return { user, dialog, pick };
}

test("a refused pairing shows at Team B", async () => {
  fakeSchedule();
  const { user, dialog, pick } = await openCreate();
  await pick("Spieltag", "Spieltag 2 · 21.09.–04.10.2026");
  await pick("Team A", "Alpha");
  await pick("Team B", "Gamma");
  await user.click(dialog.getByRole("button", { name: "Anlegen" }));
  const error = await dialog.findByText("Diese Paarung gibt es an diesem Spieltag schon.");
  expect(error.previousElementSibling).toHaveTextContent("Gamma");
});

test("a new match is posted with its German local date", async () => {
  const calls = fakeSchedule();
  const { user, dialog, pick } = await openCreate();
  await pick("Spieltag", "Spieltag 2 · 21.09.–04.10.2026");
  await pick("Team A", "Beta");
  await pick("Team B", "Gamma");
  expect(dialog.getByText(/^Innerhalb des Spieltags \(21\.09\.–04\.10\.2026\)/)).toBeInTheDocument();
  await user.type(dialog.getByLabelText("Datum"), "2026-09-25");
  await user.type(dialog.getByLabelText("Uhrzeit"), "19:30");
  await user.click(dialog.getByLabelText("Stream-Link"));
  await user.paste("https://twitch.tv/liga");
  await pick("Streamer", "Sam");
  await user.click(dialog.getByLabelText("Blind-Modus im Draftraum"));
  await user.click(dialog.getByRole("button", { name: "Anlegen" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(calls.find((c) => c.method === "POST" && c.url === "/api/admin/schedule")?.body).toEqual({
    season: 3,
    matchday: 2,
    teamA: 2,
    teamB: 3,
    scheduledAt: "2026-09-25T19:30",
    streamUrl: "https://twitch.tv/liga",
    vodUrl: null,
    featured: false,
    blindMode: true,
    judge: null,
    streamer: 8,
  });
  expect(await screen.findByText("Spiel angelegt")).toBeInTheDocument();
});

test("generating the schedule previews the new matches before creating them", async () => {
  const calls = fakeSchedule();
  const user = userEvent.setup();
  render("/admin/spielplan");
  await user.click(await screen.findByRole("button", { name: "Spielplan erzeugen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Spielplan erzeugen" }));
  expect(await dialog.findByText("2 Spiele kommen dazu:")).toBeInTheDocument();
  expect(dialog.getByText("Gamma – Alpha").closest("li")).toHaveTextContent("Spieltag 107.09.–20.09.2026");
  expect(dialog.getByText("Beta – Gamma").closest("li")).toHaveTextContent("Spieltag 221.09.–04.10.2026");
  expect(dialog.getByText("1 Paarung gibt es schon.")).toBeInTheDocument();
  expect(dialog.getByText("1 Paarung passt nicht auf ihren Spieltag")).toBeInTheDocument();
  expect(calls.find((c) => c.url === "/api/admin/schedule/generate")?.body).toEqual({ season: 3, division: 1, dryRun: true });

  await user.click(dialog.getByRole("button", { name: "Spiele anlegen" }));
  expect(await screen.findByText("2 Spiele angelegt")).toBeInTheDocument();
  expect(calls.filter((c) => c.url === "/api/admin/schedule/generate").map((c) => c.body)).toContainEqual({ season: 3, division: 1, dryRun: false });
});

test("a 2027 round robin shows its check; an overdue date is flagged", async () => {
  const data = schedule();
  data.matchdays[0].reportBy = "2026-09-13";
  data.matches[0].dateOverdue = true;
  const calls = fakeSchedule(data);
  const check = { ok: false, teams: 12, pairs: 64, wantPairs: 66, repeats: 0, perMatchday: [6, 5], wantPerMatchday: 6, minAppearances: 10, maxAppearances: 11, elsewhere: 0, relegationPending: true };
  vi.mocked(fetch).mockImplementation(async (input, init) => {
    const url = String(input);
    calls.push({ method: init?.method ?? "GET", url, body: init?.body ? JSON.parse(init.body as string) : undefined });
    if (url === "/api/admin/schedule/generate") return Response.json({ ...plan, check });
    if (url.startsWith("/api/admin/schedule")) return Response.json(data);
    return Response.json({ account: { id: 1, email: "kim@example.org", name: "Kim", roles: ["admin"] } });
  });
  const user = userEvent.setup();
  render("/admin/spielplan");
  const badge = await screen.findByText("Kein Termin gemeldet");
  expect(badge).toHaveAttribute("title", "Die Meldefrist lief am 13. September 2026 ab. Die Liga legt den Termin fest.");

  await user.click(screen.getByRole("button", { name: "Spielplan erzeugen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Spielplan erzeugen" }));
  expect(await dialog.findByText("64 von 66 Paarungen")).toBeInTheDocument();
  expect(dialog.getByText("Spiele je Spieltag: 6, 5 (je 6)")).toBeInTheDocument();
  expect(dialog.getByText(/Relegationen vor der Saison/)).toBeInTheDocument();
  expect(dialog.getByRole("button", { name: "Spiele anlegen" })).toBeDisabled();
});
