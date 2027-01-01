import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useLocation } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import App from "../App";
import type { AdminAccount, AdminOverview, AuditEntry } from "../api/admin";
import type { Account } from "../api/auth";
import type { JudgeCall } from "../api/judge";
import { renderWithProviders } from "../test/render";

afterEach(() => vi.unstubAllGlobals());

const kim: Account = { id: 1, email: "kim@example.org", name: "Kim", roles: ["admin"] };

type Call = { method: string; url: string; body: unknown };

// fakeAdmin answers the auth and admin API from a little state and records every call.
const emptyOverview: AdminOverview = {
  season: { id: 3, name: "Saison 3", current: true },
  teamsWithoutLogo: [],
  shortRosters: [],
  minRoster: 5,
  matchdaysWithoutDates: [],
  resultsMissing: [],
  unpublished: [],
  disputedResults: [],
  openMessages: [],
  unpaidFees: [],
  feeDueOn: null,
  pendingRegistrations: [],
  system: [],
};

function fakeAdmin({ me = kim as Account | null, mail = false, overview = emptyOverview, judgeCalls = [] as JudgeCall[] | null } = {}) {
  const calls: Call[] = [];
  const accounts: AdminAccount[] = [
    { id: 1, email: "kim@example.org", name: "Kim", roles: ["admin"], state: "active", createdAt: "2026-11-01T10:00:00Z" },
    { id: 2, email: "alex@example.org", name: "Alex", roles: ["manager"], state: "active", createdAt: "2026-11-02T10:00:00Z" },
  ];
  const audit: AuditEntry[] = [
    { id: 3, at: "2026-11-06T09:00:00Z", actor: { id: 1, email: "kim@example.org", name: "Kim" }, action: "account.roles", target: "alex@example.org", detail: { from: ["judge"], to: ["manager"] } },
    { id: 2, at: "2026-11-05T09:00:00Z", actor: null, action: "account.invite", target: "kim@example.org", detail: { roles: ["admin"] } },
  ];
  const json = (body: unknown, status = 200) => Response.json(body, { status });
  const error = (status: number, code: string, message: string) => json({ error: { code, message } }, status);
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = init?.body ? JSON.parse(init.body as string) : undefined;
      calls.push({ method, url, body });
      const m = url.match(/^\/api\/admin\/accounts\/(\d+)\/(\w+)$/);
      const acc = m ? accounts.find((a) => a.id === Number(m[1])) : undefined;
      if (method === "POST" && acc && m) {
        if (m[2] === "roles") acc.roles = body.roles;
        if (m[2] === "disabled") acc.state = body.disabled ? "disabled" : "active";
        if (m[2] === "reset") return json({ account: acc, link: "https://liga.example/passwort-reset#neu", mailed: mail });
        if (m[2] === "erase") {
          accounts.splice(accounts.indexOf(acc), 1);
          return json(null);
        }
        return json(acc);
      }
      switch (`${method} ${url.replace(/\?.*/, "")}`) {
        case "GET /api/auth/me":
          return json({ account: me });
        case "GET /api/admin/accounts":
          return json({ accounts, roles: ["admin", "manager", "judge", "streamer"], mail });
        case "POST /api/admin/accounts/invite": {
          if (!body.email.includes("@")) return error(400, "bad_request", "Bitte gib eine E-Mail-Adresse ein.");
          const added: AdminAccount = { id: 3, email: body.email, name: "", roles: body.roles, state: "invited", createdAt: "2026-11-06T10:00:00Z" };
          accounts.push(added);
          return json({ account: added, link: "https://liga.example/account-signup#tok", mailed: mail });
        }
        case "GET /api/admin/overview":
          return json(overview);
        case "GET /api/judge/calls":
          return judgeCalls ? json(judgeCalls) : error(500, "internal", "Die Rufe lassen sich gerade nicht laden.");
        case "GET /api/admin/audit":
          return json({ entries: url.includes("before=") ? [] : audit, next: url.includes("before=") ? null : 2 });
      }
      return error(404, "not_found", "Gibt es nicht");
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

test("/admin sends visitors to the login and keeps others out", async () => {
  fakeAdmin({ me: null });
  const { unmount } = render("/admin/konten");
  await vi.waitFor(() => expect(screen.getByTestId("where")).toHaveTextContent("/login?next=%2Fadmin%2Fkonten"));
  unmount();

  const calls = fakeAdmin({ me: { ...kim, roles: ["judge"] } });
  render("/admin");
  expect(await screen.findByRole("heading", { name: /der Ligaleitung vorbehalten/ })).toBeInTheDocument();
  expect(calls.some((c) => c.url.startsWith("/api/admin/"))).toBe(false);
});

test("/admin shows open calls for a judge, and nothing about them otherwise", async () => {
  const team = (name: string) => ({ slug: name.toLowerCase(), name });
  const call: JudgeCall = {
    matchId: 301, seq: 20, at: "2026-12-01T11:55:00Z", table: null, team: "Crows", teamA: team("Crows"), teamB: team("Bears"),
    stage: "final", matchday: null, note: "Webcam weg", conflict: false, takenBy: null,
  };
  fakeAdmin({ judgeCalls: [call] });
  const { unmount } = render("/admin");
  expect(await screen.findByRole("heading", { name: "Judge-Rufe" })).toBeInTheDocument();
  expect(screen.getByText("Webcam weg")).toBeInTheDocument();
  unmount();

  const calls = fakeAdmin();
  render("/admin");
  expect(await screen.findByText("Saison: Saison 3")).toBeInTheDocument();
  await vi.waitFor(() => expect(calls.some((c) => c.url === "/api/judge/calls")).toBe(true));
  expect(screen.queryByRole("heading", { name: "Judge-Rufe" })).not.toBeInTheDocument();
});

test("/admin says so when the calls for a judge can't be loaded", async () => {
  fakeAdmin({ judgeCalls: null });
  render("/admin");
  expect(await screen.findByText("Die Rufe lassen sich gerade nicht laden.")).toBeInTheDocument();
});

test("/admin opens the overview, with what needs doing linked to its section", async () => {
  fakeAdmin({
    overview: {
      season: { id: 2, name: "Saison 2", current: false },
      teamsWithoutLogo: [],
      shortRosters: [{ id: 7, slug: "glimmer-gang", name: "Glimmer Gang", players: 3 }],
      minRoster: 5,
      matchdaysWithoutDates: [4, 5],
      resultsMissing: [{ id: 41, teamA: "Glimmer Gang", teamB: "Ink Crows", matchday: 3, stage: "regular" }],
      unpublished: [{ id: 50, teamA: "Ink Crows", teamB: "Glimmer Gang", matchday: 0, stage: "final" }],
      disputedResults: [{ id: 61, teamA: "Glimmer Gang", teamB: "Ink Crows", matchday: 2, stage: "regular", team: "Ink Crows" }],
      openMessages: [{ id: 3, name: "Lena", topic: "team" }],
      unpaidFees: [
        { id: 7, slug: "glimmer-gang", name: "Glimmer Gang", status: "open", overdue: true },
        { id: 8, slug: "ink-crows", name: "Ink Crows", status: "invoiced", overdue: false },
      ],
      feeDueOn: "2026-11-30",
      pendingRegistrations: [{ id: 4, teamName: "Neue Tinte", tournament: "Quali Saison 3" }],
      system: [{ kind: "imprint" }, { kind: "backup", at: "2026-11-08T02:00:00Z" }, { kind: "offsite" }, { kind: "job", job: "notify", at: "2026-11-09T10:00:00Z" }],
    },
  });
  render("/admin");
  expect(await screen.findByText("Saison: Saison 2")).toBeInTheDocument();
  expect(screen.getByRole("heading", { level: 1, name: "Übersicht" })).toBeInTheDocument();

  const rosters = within(screen.getByRole("heading", { name: "Kader zu klein" }).closest("div.frame")! as HTMLElement);
  // A season that isn't the current one stays in the links.
  expect(rosters.getByRole("link", { name: "Glimmer Gang" })).toHaveAttribute("href", "/admin/spieler?team=glimmer-gang&saison=2");
  expect(rosters.getByText("3 im Kader")).toBeInTheDocument();
  expect(rosters.getByText(/Weniger als 5 Personen/)).toBeInTheDocument();

  const logos = within(screen.getByRole("heading", { name: "Teams ohne Logo" }).closest("div.frame")! as HTMLElement);
  expect(logos.getByText("Nichts offen")).toBeInTheDocument();
  expect(logos.getByRole("link", { name: "Zu den Teams" })).toHaveAttribute("href", "/admin/teams?saison=2");

  const matchdays = within(screen.getByRole("heading", { name: "Spieltage ohne Termin" }).closest("div.frame")! as HTMLElement);
  expect(matchdays.getByText("4. Spieltag")).toBeInTheDocument();
  expect(matchdays.getByText("2")).toBeInTheDocument();

  const results = within(screen.getByRole("heading", { name: "Ergebnisse fehlen" }).closest("div.frame")! as HTMLElement);
  expect(results.getByRole("link", { name: "Glimmer Gang – Ink Crows" })).toHaveAttribute("href", "/admin/ergebnisse/41");
  expect(results.getByText("3. Spieltag")).toBeInTheDocument();
  const unpublished = within(screen.getByRole("heading", { name: "Nicht veröffentlicht" }).closest("div.frame")! as HTMLElement);
  expect(unpublished.getByText("Finale")).toBeInTheDocument();
  expect(unpublished.getByRole("link", { name: "Zu den Ergebnissen" })).toHaveAttribute("href", "/admin/ergebnisse?status=unveroeffentlicht&saison=2");

  const disputed = within(screen.getByRole("heading", { name: "Ergebnis angefochten" }).closest("div.frame")! as HTMLElement);
  expect(disputed.getByRole("link", { name: "Glimmer Gang – Ink Crows" })).toHaveAttribute("href", "/match/61");
  expect(disputed.getByText("Einspruch: Ink Crows")).toBeInTheDocument();

  const messages = within(screen.getByRole("heading", { name: "Offene Nachrichten" }).closest("div.frame")! as HTMLElement);
  expect(messages.getByText("Lena")).toBeInTheDocument();
  expect(messages.getByText("Team anmelden")).toBeInTheDocument();

  const fees = within(screen.getByRole("heading", { name: "Beiträge offen" }).closest("div.frame")! as HTMLElement);
  expect(fees.getByText(/am 30\. November 2026/)).toBeInTheDocument();
  expect(fees.getByText("Glimmer Gang").nextElementSibling).toHaveTextContent("Überfällig");
  expect(fees.getByText("Ink Crows").nextElementSibling).toHaveTextContent("In Rechnung gestellt");
  expect(fees.getByRole("link", { name: "Zu den Beiträgen" })).toHaveAttribute("href", "/admin/beitraege?saison=2");

  const system = within(screen.getByRole("heading", { name: "Betrieb" }).closest("div.frame")! as HTMLElement);
  expect(system.getByRole("link", { name: "Impressum hat noch keinen Text" })).toHaveAttribute("href", "/admin/seiten");
  expect(system.getByRole("link", { name: "Keine Datensicherung seit 08.11.2026, 03:00" })).toHaveAttribute("href", "/admin/jobs");
  expect(system.getByRole("link", { name: "Noch keine externe Sicherung" })).toHaveAttribute("href", "/admin/jobs");
  expect(system.getByRole("link", { name: "Fehlgeschlagen: Benachrichtigungen" })).toHaveAttribute("href", "/admin/jobs");
  const quali = within(screen.getByRole("heading", { name: "Quali-Anmeldungen" }).closest("div.frame")! as HTMLElement);
  expect(quali.getByText("Neue Tinte")).toBeInTheDocument();
  expect(quali.getByRole("link", { name: "Zur Qualifikation" })).toHaveAttribute("href", "/admin/qualifikation");
});

test("the overview names no due day for fees in a season under the 2027 concept", async () => {
  fakeAdmin({ overview: { ...emptyOverview, dach2027: true, unpaidFees: [{ id: 7, slug: "glimmer-gang", name: "Glimmer Gang", status: "open", overdue: false }] } });
  render("/admin");
  expect(await screen.findByText(/ein Beitrag zu zahlen ist, ist noch nicht entschieden/)).toBeInTheDocument();
  expect(screen.queryByText(/Fällig vor dem ersten Spieltag/)).not.toBeInTheDocument();
});

test("without a season the overview asks for one first", async () => {
  fakeAdmin({ overview: { ...emptyOverview, season: null } });
  render("/admin");
  expect(await screen.findByText(/leg zuerst eine an/)).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "Zu den Saisons" })).toHaveAttribute("href", "/admin/saisons");
  expect(screen.queryByRole("heading", { name: "Kader zu klein" })).not.toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "Offene Nachrichten" })).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "Betrieb" })).toBeInTheDocument();
  expect(screen.queryByRole("heading", { name: "Quali-Anmeldungen" })).not.toBeInTheDocument();
});

test("the sections come in groups, and the picker goes to another one", async () => {
  fakeAdmin();
  const user = userEvent.setup();
  render("/admin/konten");
  expect(await screen.findByRole("heading", { level: 1, name: "Konten" })).toBeInTheDocument();
  const nav = within(screen.getByRole("navigation", { name: "Verwaltung" }));
  expect(nav.getByRole("link", { name: "Konten" })).toHaveAttribute("aria-current", "page");
  // The overview link is only current on the overview itself.
  expect(nav.getByRole("link", { name: "Übersicht" })).not.toHaveAttribute("aria-current");
  expect(nav.getByText("Liga")).toBeInTheDocument();
  expect(nav.getByText("System")).toBeInTheDocument();

  const picker = screen.getByRole("combobox", { name: "Bereich" });
  expect(picker).toHaveTextContent("Konten");
  await user.click(picker);
  await user.click(await screen.findByRole("option", { name: "Aktivität" }));
  await vi.waitFor(() => expect(screen.getByTestId("where")).toHaveTextContent("/admin/aktivitaet"));
  expect(await screen.findByRole("heading", { level: 1, name: "Aktivität" })).toBeInTheDocument();
});

test("the account menu and /konto lead admins to the admin area", async () => {
  fakeAdmin();
  const user = userEvent.setup();
  const { unmount } = render("/tabelle");
  await user.click(await screen.findByRole("button", { name: "Konto: Kim" }));
  expect(await screen.findByRole("menuitem", { name: "Mein Konto" })).toHaveAttribute("href", "/konto");
  await user.click(screen.getByRole("menuitem", { name: "Verwaltung" }));
  await vi.waitFor(() => expect(screen.getByTestId("where")).toHaveTextContent(/^\/admin$/));
  unmount();

  fakeAdmin();
  render("/konto");
  expect(await screen.findByRole("link", { name: "Zur Verwaltung" })).toHaveAttribute("href", "/admin");
});

test("inviting shows the link to pass on when no mail goes out", async () => {
  const calls = fakeAdmin();
  const user = userEvent.setup();
  render("/admin/konten");
  await user.click(await screen.findByRole("button", { name: "Einladen" }));
  const dialog = within(await screen.findByRole("dialog"));
  await user.type(dialog.getByLabelText("E-Mail-Adresse"), "neu@example.org");
  await user.click(dialog.getByLabelText("Judge"));
  await user.click(dialog.getByRole("button", { name: "Einladung erstellen" }));

  const linkDialog = within(await screen.findByRole("dialog", { name: "Link erstellt" }));
  expect(linkDialog.getByLabelText("Link")).toHaveValue("https://liga.example/account-signup#tok");
  expect(linkDialog.getByText(/Es wird keine Mail verschickt/)).toBeInTheDocument();
  expect(calls.find((c) => c.url === "/api/admin/accounts/invite")?.body).toEqual({ email: "neu@example.org", roles: ["judge"] });
  await user.click(linkDialog.getByRole("button", { name: "Fertig" }));
  expect(await screen.findByText("neu@example.org")).toBeInTheDocument();
  expect(screen.getByText("Eingeladen")).toBeInTheDocument();
});

test("roles are changed and an account is locked after a confirmation", async () => {
  const calls = fakeAdmin();
  const user = userEvent.setup();
  render("/admin/konten");

  await user.click(await screen.findByRole("button", { name: "Aktionen für Alex" }));
  await user.click(await screen.findByRole("menuitem", { name: "Rollen ändern" }));
  let dialog = within(await screen.findByRole("dialog", { name: "Rollen von Alex" }));
  expect(dialog.getByLabelText("Teammanager")).toBeChecked();
  await user.click(dialog.getByLabelText("Streamer"));
  await user.click(dialog.getByRole("button", { name: "Speichern" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(calls.find((c) => c.url === "/api/admin/accounts/2/roles")?.body).toEqual({ roles: ["manager", "streamer"] });

  await user.click(screen.getByRole("button", { name: "Aktionen für Alex" }));
  await user.click(await screen.findByRole("menuitem", { name: "Sperren" }));
  dialog = within(await screen.findByRole("dialog", { name: "Alex sperren?" }));
  await user.click(dialog.getByRole("button", { name: "Sperren" }));
  expect(await screen.findByText("Gesperrt")).toBeInTheDocument();
  expect(calls.find((c) => c.url === "/api/admin/accounts/2/disabled")?.body).toEqual({ disabled: true });

  await user.click(screen.getByRole("button", { name: "Aktionen für Alex" }));
  await user.click(await screen.findByRole("menuitem", { name: "Löschen" }));
  dialog = within(await screen.findByRole("dialog", { name: "Konto von Alex löschen?" }));
  await user.click(dialog.getByRole("button", { name: "Löschen" }));
  await vi.waitFor(() => expect(screen.queryByRole("button", { name: "Aktionen für Alex" })).not.toBeInTheDocument());

  // Your own account can't be locked, erased, nor given a new link, from here.
  await user.click(screen.getByRole("button", { name: "Aktionen für Kim" }));
  const menu = within(await screen.findByRole("menu"));
  expect(menu.queryByRole("menuitem", { name: "Sperren" })).not.toBeInTheDocument();
  expect(menu.queryByRole("menuitem", { name: "Löschen" })).not.toBeInTheDocument();
  expect(menu.queryByRole("menuitem", { name: "Link zum Zurücksetzen" })).not.toBeInTheDocument();
});

test("a new reset link says whether it was mailed", async () => {
  fakeAdmin({ mail: true });
  const user = userEvent.setup();
  render("/admin/konten");
  await user.click(await screen.findByRole("button", { name: "Aktionen für Alex" }));
  await user.click(await screen.findByRole("menuitem", { name: "Link zum Zurücksetzen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Link erstellt" }));
  expect(dialog.getByText(/Eine Mail mit dem Link ist an alex@example.org unterwegs/)).toBeInTheDocument();
});

test("the activity log hides logins by default and pages back", async () => {
  const calls = fakeAdmin();
  const user = userEvent.setup();
  render("/admin/aktivitaet");
  expect(await screen.findByText("Judge → Teammanager")).toBeInTheDocument();
  expect(screen.getByText("Kommandozeile")).toBeInTheDocument();
  expect(screen.getByText("Rollen: Ligaleitung")).toBeInTheDocument();
  expect(calls.find((c) => c.url.startsWith("/api/admin/audit"))?.url).toBe("/api/admin/audit?logins=0");

  await user.click(screen.getByRole("button", { name: "Ältere laden" }));
  await vi.waitFor(() => expect(calls.some((c) => c.url === "/api/admin/audit?before=2&logins=0")).toBe(true));
  await vi.waitFor(() => expect(screen.queryByRole("button", { name: "Ältere laden" })).not.toBeInTheDocument());

  await user.click(screen.getByLabelText("Erfolgreiche Anmeldungen ausblenden"));
  await vi.waitFor(() => expect(calls.some((c) => c.url === "/api/admin/audit")).toBe(true));
});
