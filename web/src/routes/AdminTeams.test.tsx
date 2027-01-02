import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import App from "../App";
import type { AdminTeam, TeamManager } from "../api/admin";
import { renderWithProviders } from "../test/render";

afterEach(() => vi.unstubAllGlobals());

type Call = { method: string; url: string; body: unknown };

const seasons = [
  { id: 3, name: "Saison 3", current: true },
  { id: 2, name: "Saison 2", current: false },
];

const team = (over: Partial<AdminTeam>): AdminTeam => ({
  id: 1,
  slug: "tintenfische-koeln",
  name: "Tintenfische Köln",
  short: "TFK",
  founded: "2023",
  discord: null,
  logoScale: 1,
  active: true,
  sortOrder: 0,
  logo: null,
  imported: false,
  seasons: 1,
  entry: { division: 1, qualifier: false },
  players: 6,
  matches: 4,
  managers: 0,
  homepage: null,
  instagram: null,
  twitch: null,
  youtube: null,
  twitterX: null,
  consent: null,
  ...over,
});

// fakeTeams answers the auth and team API from a little state and records every call.
function fakeTeams(dach2027 = false) {
  const calls: Call[] = [];
  const teams: AdminTeam[] = [
    team({ logo: "abc.png", imported: true, managers: 2, consent: { at: "2026-11-08T16:00:00Z", by: "Mo" }, homepage: "https://tfk.example" }),
    team({ id: 2, slug: "glimmer-gang", name: "Glimmer Gang", short: null, entry: { division: 2, qualifier: false }, players: 0, matches: 0 }),
    team({ id: 3, slug: "kartenkobolde", name: "Kartenkobolde", seasons: 0, entry: null, players: 0, matches: 0, active: false }),
  ];
  const managers: TeamManager[] = [
    { accountId: 5, email: "mo@example.org", name: "Mo", active: true, addedAt: "2026-10-01T10:00:00Z" },
    { accountId: 6, email: "neu@example.org", name: "", active: false, addedAt: "2026-11-01T10:00:00Z" },
  ];
  const json = (body: unknown, status = 200) => Response.json(body, { status });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = typeof init?.body === "string" ? JSON.parse(init.body) : init?.body;
      calls.push({ method, url, body });
      if (url === "/api/admin/teams/1/managers") {
        if (method === "GET") return json(managers);
        const manager = { accountId: 9, email: body.email, name: "", active: false, addedAt: "2026-11-08T10:00:00Z" };
        managers.push(manager);
        return json({ manager, link: "http://x/manager-signup#tok", mailed: false });
      }
      const gone = url.match(/^\/api\/admin\/teams\/1\/managers\/(\d+)\/delete$/);
      if (gone) {
        managers.splice(managers.findIndex((x) => x.accountId === Number(gone[1])), 1);
        return new Response(null, { status: 204 });
      }
      const m = url.match(/^\/api\/admin\/teams\/(\d+)(.*)$/);
      if (method === "POST" && m) {
        const tm = teams.find((x) => x.id === Number(m[1]))!;
        if (m[2] === "/delete") {
          teams.splice(teams.indexOf(tm), 1);
          return new Response(null, { status: 204 });
        }
        if (m[2] === "/logo") return json(Object.assign(tm, { logo: "new.png" }));
        if (m[2] === "/logo/delete") return json(Object.assign(tm, { logo: null }));
        if (m[2] === "/seasons/3") return json(Object.assign(tm, { entry: body, seasons: tm.seasons + 1 }));
        if (m[2] === "/seasons/3/delete") return json(Object.assign(tm, { entry: null }));
        return json(Object.assign(tm, body));
      }
      if (method === "GET" && url.startsWith("/api/admin/teams")) {
        const season = Number(new URL(url, "http://x").searchParams.get("season") ?? 3);
        return json({ season: { ...seasons.find((s) => s.id === season), dach2027 }, seasons, teams, dach2027 });
      }
      switch (`${method} ${url}`) {
        case "GET /api/auth/me":
          return json({ account: { id: 1, email: "kim@example.org", name: "Kim", roles: ["admin"] } });
        case "GET /api/public/logos":
          return json({ teams: Object.fromEntries(teams.filter((x) => x.logo).map((x) => [x.slug, x.logo!.replace(/\.\w+$/, "")])) });
        case "POST /api/admin/teams": {
          const added = team({ ...body, id: 20, seasons: 0, entry: null, players: 0, matches: 0 });
          teams.push(added);
          return json(added);
        }
      }
      return json({ error: { code: "not_found", message: "Gibt es nicht" } }, 404);
    }),
  );
  return calls;
}

const render = (route: string) => renderWithProviders(<App />, { route });

test("/admin/teams lists the teams with their division and logo", async () => {
  fakeTeams();
  render("/admin/teams");
  const row = (await screen.findByText("Tintenfische Köln")).closest("tr")!;
  expect(within(row).getByText("Division 1")).toBeInTheDocument();
  expect(within(row).getByText("Importiert")).toBeInTheDocument();
  await vi.waitFor(() => expect(row.querySelector("img")).toHaveAttribute("src", "/media/teams/tintenfische-koeln?v=abc"));
  const kobolde = screen.getByText("Kartenkobolde").closest("tr")!;
  expect(within(kobolde).getByText("Nicht dabei")).toBeInTheDocument();
  expect(within(kobolde).getByText("Inaktiv")).toBeInTheDocument();
  const adminNav = within(screen.getByRole("navigation", { name: "Verwaltung" }));
  expect(adminNav.getByRole("link", { name: "Teams" })).toHaveAttribute("aria-current", "page");
});

test("a Season 4 team's roster is in Kader & Wechsel", async () => {
  fakeTeams(true);
  const user = userEvent.setup();
  render("/admin/teams");
  await user.click(await screen.findByRole("button", { name: "Aktionen für Glimmer Gang" }));
  await user.click(await screen.findByRole("menuitem", { name: "Kader bearbeiten" }));
  await vi.waitFor(() => expect(screen.getAllByRole("link", { name: "Kader & Wechsel" })[0]).toHaveAttribute("aria-current", "page"));
});

test("the teams are grouped by division, those not entered last", async () => {
  fakeTeams();
  render("/admin/teams");
  const groups = await screen.findAllByRole("rowheader", { name: / · / });
  expect(groups.map((g) => g.textContent)).toEqual(["Division 1 · 1 Team", "Division 2 · 1 Team", "In dieser Saison nicht dabei · 1 Team"]);
});

test("in Season 4 the teams play in Liga 1 and Liga 2", async () => {
  fakeTeams(true);
  const user = userEvent.setup();
  render("/admin/teams");
  const groups = await screen.findAllByRole("rowheader", { name: / · / });
  expect(groups.map((g) => g.textContent)).toEqual(["Liga 1 · 1 Team", "Liga 2 · 1 Team", "In dieser Saison nicht dabei · 1 Team"]);
  await user.click(screen.getByRole("button", { name: "Aktionen für Glimmer Gang" }));
  await user.click(await screen.findByRole("menuitem", { name: "Liga ändern" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByLabelText("Liga")).toHaveValue(2);
  expect(dialog.getByText("Die Liga bestimmt, in welcher Tabelle das Team steht.")).toBeInTheDocument();
});

test("a new team's address follows its name", async () => {
  const calls = fakeTeams();
  const user = userEvent.setup();
  render("/admin/teams");
  await user.click(await screen.findByRole("button", { name: "Neues Team" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Neues Team" }));
  await user.type(dialog.getByLabelText("Name"), "Funkenflug Hamburg");
  expect(dialog.getByLabelText("Adresse")).toHaveValue("funkenflug-hamburg");
  await user.type(dialog.getByLabelText("Kürzel"), "FFH");
  await user.click(dialog.getByRole("button", { name: "Anlegen" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(calls.find((c) => c.method === "POST")?.body).toEqual({
    slug: "funkenflug-hamburg",
    name: "Funkenflug Hamburg",
    short: "FFH",
    founded: null,
    discord: null,
    logoScale: 1,
    active: true,
    sortOrder: 0,
    homepage: null,
    instagram: null,
    twitch: null,
    youtube: null,
    twitterX: null,
  });
});

test("editing keeps the address and warns when it changes", async () => {
  const calls = fakeTeams();
  const user = userEvent.setup();
  render("/admin/teams");
  await user.click(await screen.findByRole("button", { name: "Aktionen für Glimmer Gang" }));
  await user.click(await screen.findByRole("menuitem", { name: "Bearbeiten" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Glimmer Gang bearbeiten" }));
  await user.clear(dialog.getByLabelText("Name"));
  await user.type(dialog.getByLabelText("Name"), "Glanz Gang");
  expect(dialog.getByLabelText("Adresse")).toHaveValue("glimmer-gang");
  await user.clear(dialog.getByLabelText("Adresse"));
  await user.type(dialog.getByLabelText("Adresse"), "glanz-gang");
  expect(dialog.getByText("Links auf /team/glimmer-gang funktionieren danach nicht mehr.")).toBeInTheDocument();
  await user.click(dialog.getByRole("button", { name: "Speichern" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(calls.find((c) => c.url === "/api/admin/teams/2")?.body).toMatchObject({ slug: "glanz-gang", name: "Glanz Gang", short: null });
});

test("a team with matches can't leave or be deleted; one without can", async () => {
  const calls = fakeTeams();
  const user = userEvent.setup();
  render("/admin/teams");
  await user.click(await screen.findByRole("button", { name: "Aktionen für Tintenfische Köln" }));
  expect(await screen.findByRole("menuitem", { name: /^Aus Saison 3 austragen.*Spieler oder Spiele/ })).toHaveAttribute("aria-disabled", "true");
  expect(screen.getByRole("menuitem", { name: /^Löschen.*spielt in einer Saison/ })).toHaveAttribute("aria-disabled", "true");
  await user.keyboard("{Escape}");

  await user.click(screen.getByRole("button", { name: "Aktionen für Glimmer Gang" }));
  await user.click(await screen.findByRole("menuitem", { name: "Aus Saison 3 austragen" }));
  await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Austragen" }));
  await vi.waitFor(() => expect(calls.some((c) => c.url === "/api/admin/teams/2/seasons/3/delete")).toBe(true));
});

test("a team is entered in the season shown", async () => {
  const calls = fakeTeams();
  const user = userEvent.setup();
  render("/admin/teams");
  await user.click(await screen.findByRole("button", { name: "Aktionen für Kartenkobolde" }));
  await user.click(await screen.findByRole("menuitem", { name: "In Saison 3 eintragen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Kartenkobolde in Saison 3" }));
  await user.clear(dialog.getByLabelText("Division"));
  await user.type(dialog.getByLabelText("Division"), "2");
  await user.click(dialog.getByLabelText("Qualifikant"));
  await user.click(dialog.getByRole("button", { name: "In Saison 3 eintragen" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(calls.find((c) => c.url === "/api/admin/teams/3/seasons/3")?.body).toEqual({ division: 2, qualifier: true });
});

test("a team with matches keeps its division", async () => {
  fakeTeams();
  const user = userEvent.setup();
  render("/admin/teams");
  await user.click(await screen.findByRole("button", { name: "Aktionen für Tintenfische Köln" }));
  await user.click(await screen.findByRole("menuitem", { name: "Division ändern" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByLabelText("Division")).toBeDisabled();
  expect(dialog.getByRole("button", { name: "Speichern" })).toBeDisabled();
});

test("a logo is uploaded as the file itself", async () => {
  const calls = fakeTeams();
  vi.stubGlobal("URL", Object.assign(URL, { createObjectURL: () => "blob:preview", revokeObjectURL: () => {} }));
  const user = userEvent.setup();
  render("/admin/teams");
  await user.click(await screen.findByRole("button", { name: "Aktionen für Glimmer Gang" }));
  await user.click(await screen.findByRole("menuitem", { name: "Logo ändern" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Logo von Glimmer Gang" }));
  expect(dialog.getByText(/Noch kein Logo/)).toBeInTheDocument();
  const file = new File([new Uint8Array([137, 80, 78, 71])], "logo.png", { type: "image/png" });
  await user.upload(dialog.getByLabelText("Bilddatei"), file);
  expect(dialog.getByAltText("Vorschau")).toHaveAttribute("src", "blob:preview");
  await user.click(dialog.getByRole("button", { name: "Hochladen" }));
  expect(await screen.findByText("Logo gespeichert")).toBeInTheDocument();
  const upload = calls.find((c) => c.url === "/api/admin/teams/2/logo")!;
  expect(upload.body).toBe(file);
});

test("removing a logo asks first", async () => {
  const calls = fakeTeams();
  const user = userEvent.setup();
  render("/admin/teams");
  await user.click(await screen.findByRole("button", { name: "Aktionen für Tintenfische Köln" }));
  await user.click(await screen.findByRole("menuitem", { name: "Logo ändern" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Logo von Tintenfische Köln" }));
  await user.click(dialog.getByRole("button", { name: "Logo entfernen" }));
  const confirm = within(await screen.findByRole("dialog", { name: "Logo von Tintenfische Köln entfernen?" }));
  expect(confirm.getByText("Alle Seiten zeigen dann wieder das Monogramm.")).toBeInTheDocument();
  await user.click(confirm.getByRole("button", { name: "Abbrechen" }));
  expect(calls.some((c) => c.url === "/api/admin/teams/1/logo/delete")).toBe(false);
  await user.click(dialog.getByRole("button", { name: "Logo entfernen" }));
  await user.click(within(await screen.findByRole("dialog", { name: "Logo von Tintenfische Köln entfernen?" })).getByRole("button", { name: "Logo entfernen" }));
  expect(await screen.findByText("Logo entfernt")).toBeInTheDocument();
  expect(calls.some((c) => c.url === "/api/admin/teams/1/logo/delete")).toBe(true);
});

test("each team shows its manager count, and the dialog adds a manager with the link to pass on", async () => {
  const calls = fakeTeams();
  const user = userEvent.setup();
  render("/admin/teams");
  const row = (await screen.findByText("Tintenfische Köln")).closest("tr")!;
  expect(within(row).getByText("2")).toBeInTheDocument();
  await user.click(within(row).getByRole("button", { name: "Aktionen für Tintenfische Köln" }));
  await user.click(await screen.findByRole("menuitem", { name: "Manager" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Manager von Tintenfische Köln" }));
  expect(await dialog.findByText("Mo")).toBeInTheDocument();
  const invited = within(dialog.getByText("neu@example.org").closest("li")!);
  expect(invited.getByText("Einladung offen")).toBeInTheDocument();

  await user.type(dialog.getByLabelText("E-Mail-Adresse"), "kai@example.org");
  await user.click(dialog.getByRole("button", { name: "Hinzufügen" }));
  expect(await dialog.findByDisplayValue("http://x/manager-signup#tok")).toBeInTheDocument();
  expect(dialog.getByText(/Gib den Einladungslink an kai@example.org weiter/)).toBeInTheDocument();
  expect(calls.find((c) => c.method === "POST" && c.url === "/api/admin/teams/1/managers")?.body).toEqual({ email: "kai@example.org" });
  expect(await dialog.findByText("kai@example.org")).toBeInTheDocument();
});

test("removing a manager says what follows and asks first", async () => {
  const calls = fakeTeams();
  const user = userEvent.setup();
  render("/admin/teams");
  await user.click(await screen.findByRole("button", { name: "Aktionen für Tintenfische Köln" }));
  await user.click(await screen.findByRole("menuitem", { name: "Manager" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Manager von Tintenfische Köln" }));
  await user.click(await dialog.findByRole("button", { name: "Mo entfernen" }));
  const confirm = within(await screen.findByRole("dialog", { name: "Mo als Manager von Tintenfische Köln entfernen?" }));
  expect(confirm.getByText(/behält seine Anmeldung/)).toBeInTheDocument();
  expect(calls.some((c) => c.url.endsWith("/delete"))).toBe(false);
  await user.click(confirm.getByRole("button", { name: "Entfernen" }));
  await vi.waitFor(() => expect(calls.some((c) => c.url === "/api/admin/teams/1/managers/5/delete")).toBe(true));
  expect(await screen.findByText("Manager entfernt")).toBeInTheDocument();
  const back = within(await screen.findByRole("dialog", { name: "Manager von Tintenfische Köln" }));
  await vi.waitFor(() => expect(back.queryByText("Mo")).not.toBeInTheDocument());
});

test("the list shows which teams haven't agreed to publish, and the dialog edits links and says who agreed", async () => {
  const calls = fakeTeams();
  const user = userEvent.setup();
  render("/admin/teams");
  const glimmer = (await screen.findByText("Glimmer Gang")).closest("tr")!;
  expect(within(glimmer).getByText("Nicht freigegeben")).toBeInTheDocument();
  const tfk = screen.getByText("Tintenfische Köln").closest("tr")!;
  expect(within(tfk).queryByText("Nicht freigegeben")).not.toBeInTheDocument();

  await user.click(screen.getByRole("button", { name: "Aktionen für Tintenfische Köln" }));
  await user.click(await screen.findByRole("menuitem", { name: "Bearbeiten" }));
  let dialog = within(await screen.findByRole("dialog", { name: "Tintenfische Köln bearbeiten" }));
  expect(dialog.getByText(/freigegeben am .* von Mo\./)).toBeInTheDocument();
  expect(dialog.getByLabelText("Website")).toHaveValue("https://tfk.example");
  await user.type(dialog.getByLabelText("YouTube"), "https://youtube.example/tfk");
  await user.clear(dialog.getByLabelText("Website"));
  await user.click(dialog.getByRole("button", { name: "Speichern" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(calls.find((c) => c.url === "/api/admin/teams/1")?.body).toMatchObject({ homepage: null, youtube: "https://youtube.example/tfk", twitch: null });

  await user.click(screen.getByRole("button", { name: "Aktionen für Glimmer Gang" }));
  await user.click(await screen.findByRole("menuitem", { name: "Bearbeiten" }));
  dialog = within(await screen.findByRole("dialog", { name: "Glimmer Gang bearbeiten" }));
  expect(dialog.getByText(/noch nicht zugestimmt/)).toBeInTheDocument();
});
