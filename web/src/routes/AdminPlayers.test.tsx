import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import App from "../App";
import type { AdminPlayer } from "../api/admin";
import { renderWithProviders } from "../test/render";

afterEach(() => vi.unstubAllGlobals());

type Call = { method: string; url: string; body: unknown };

const seasons = [
  { id: 3, name: "Saison 3", current: true },
  { id: 2, name: "Saison 2", current: false },
];

const teams = [
  { id: 1, slug: "tintenfische-koeln", name: "Tintenfische Köln", division: 1 },
  { id: 2, slug: "glimmer-gang", name: "Glimmer Gang", division: 2 },
];

const player = (over: Partial<AdminPlayer>): AdminPlayer => ({
  id: 1,
  slug: "mira-tinte",
  name: "Mira Tinte",
  nickname: "Mira",
  discord: null,
  photo: null,
  photoConsent: false,
  imported: false,
  aliases: [],
  erased: false,
  seasons: 1,
  games: 4,
  decks: 2,
  roster: { teamId: 1, team: "Tintenfische Köln", role: "captain" },
  seasonGames: 3,
  seasonPlayed: 3,
  ...over,
});

// fakePlayers answers the auth and player API from a little state and records every call.
function fakePlayers(dach2027 = false) {
  const calls: Call[] = [];
  const players: AdminPlayer[] = [
    player({ photo: "abc.jpg", imported: true, aliases: ["mira"] }),
    player({ id: 2, slug: "jo-glanz", name: "Jo Glanz", nickname: null, roster: { teamId: 2, team: "Glimmer Gang", role: "player" }, seasonGames: 0, seasonPlayed: 0, games: 0, decks: 0 }),
    player({ id: 3, slug: "neu-ling", name: "Neu Ling", nickname: null, roster: null, seasons: 0, games: 0, decks: 0, seasonGames: 0, seasonPlayed: 0 }),
  ];
  const json = (body: unknown, status = 200) => Response.json(body, { status });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = typeof init?.body === "string" ? JSON.parse(init.body) : init?.body;
      calls.push({ method, url, body });
      const m = url.match(/^\/api\/admin\/players\/(\d+)(.*)$/);
      if (method === "POST" && m) {
        const p = players.find((x) => x.id === Number(m[1]))!;
        if (m[2] === "/delete") {
          players.splice(players.indexOf(p), 1);
          return new Response(null, { status: 204 });
        }
        if (m[2] === "/photo") return json(Object.assign(p, { photo: "new.jpg" }));
        if (m[2] === "/photo/delete") return json(Object.assign(p, { photo: null }));
        if (m[2] === "/seasons/3") {
          const tm = teams.find((x) => x.id === body.team)!;
          return json(Object.assign(p, { roster: { teamId: tm.id, team: tm.name, role: body.role } }));
        }
        if (m[2] === "/seasons/3/delete") return json(Object.assign(p, { roster: null }));
        if (m[2] === "/erase") return json(Object.assign(p, { slug: "geloescht-1", name: "Gelöschte Person", nickname: null, photo: null, aliases: [], erased: true }));
        return json(Object.assign(p, body));
      }
      if (method === "GET" && url.startsWith("/api/admin/players")) {
        const season = Number(new URL(url, "http://x").searchParams.get("season") ?? 3);
        return json({ season: seasons.find((s) => s.id === season), seasonImported: season === 2, seasons, teams, players, minRoster: 5, maxRoster: 8, dach2027 });
      }
      if (method === "GET" && url.startsWith("/api/admin/teams")) {
        return json({ season: seasons[0], seasons, teams: [] });
      }
      switch (`${method} ${url}`) {
        case "POST /api/admin/seasons/3/rosters/copy":
          return json(body.team ? { copied: 0, skipped: 0 } : { copied: 4, skipped: 1 });
        case "GET /api/auth/me":
          return json({ account: { id: 1, email: "kim@example.org", name: "Kim", roles: ["admin"] } });
        case "POST /api/admin/players": {
          if (body.slug === "vergeben") return json({ error: { code: "conflict", message: "Diese Adresse hat schon ein anderer Spieler.", field: "slug" } }, 409);
          const added = player({ ...body, id: 20, seasons: 0, games: 0, decks: 0, roster: null, seasonGames: 0, seasonPlayed: 0 });
          players.push(added);
          return json(added);
        }
      }
      return json({ error: { code: "not_found", message: "Gibt es nicht" } }, 404);
    }),
  );
  return calls;
}

const render = (route: string) => renderWithProviders(<App />, { route });

test("/admin/spieler sends a Season 4 team's roster to Kader & Wechsel", async () => {
  fakePlayers(true);
  render("/admin/spieler?team=glimmer-gang");
  expect(await screen.findByRole("link", { name: "Zu Kader & Wechsel" })).toHaveAttribute("href", expect.stringContaining("/admin/kader"));
  expect(screen.queryByText(/Regelwerk §1\.0/)).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: /übernehmen/ })).not.toBeInTheDocument();
});

test("/admin/spieler lists everyone with their roster", async () => {
  fakePlayers();
  render("/admin/spieler");
  const row = (await screen.findByText("Mira Tinte")).closest("tr")!;
  expect(within(row).getByText("Tintenfische Köln")).toBeInTheDocument();
  expect(within(row).getByText(/Captain/)).toBeInTheDocument();
  expect(within(row).getByText("Importiert")).toBeInTheDocument();
  expect(within(row).getByText(/früher mira/)).toBeInTheDocument();
  // Photos aren't loaded into the list.
  expect(row.querySelector("img")).toBeNull();
  expect(within(screen.getByText("Neu Ling").closest("tr")!).getByText("Kein Kader")).toBeInTheDocument();
  expect(screen.getByText("3 Personen")).toBeInTheDocument();
  expect(screen.queryByText(/stammt aus dem Import/)).not.toBeInTheDocument();
  const adminNav = within(screen.getByRole("navigation", { name: "Verwaltung" }));
  expect(adminNav.getByRole("link", { name: "Spieler" })).toHaveAttribute("aria-current", "page");
});

test("?team= shows one team's roster", async () => {
  fakePlayers();
  render("/admin/spieler?team=glimmer-gang");
  expect(await screen.findByText("Jo Glanz")).toBeInTheDocument();
  expect(screen.queryByText("Mira Tinte")).not.toBeInTheDocument();
  expect(screen.getByText("1 von 3 Personen")).toBeInTheDocument();
});

test("the search finds names and old addresses", async () => {
  fakePlayers();
  const user = userEvent.setup();
  render("/admin/spieler");
  await user.type(await screen.findByLabelText("Suche"), "MIRA");
  expect(screen.getByText("1 von 3 Personen")).toBeInTheDocument();
});

test("?q= is the search, and typing writes it", async () => {
  fakePlayers();
  const user = userEvent.setup();
  render("/admin/spieler?q=jo");
  expect(await screen.findByText("Jo Glanz")).toBeInTheDocument();
  expect(screen.getByLabelText("Suche")).toHaveValue("jo");
  expect(screen.getByText("1 von 3 Personen")).toBeInTheDocument();
  await user.clear(screen.getByLabelText("Suche"));
  expect(screen.getByText("3 Personen")).toBeInTheDocument();
  await user.type(screen.getByLabelText("Suche"), "neu");
  expect(screen.getByText("1 von 3 Personen")).toBeInTheDocument();
});

test("the reset clears ?foto= and ?q= but keeps the team", async () => {
  fakePlayers();
  const user = userEvent.setup();
  render("/admin/spieler?team=glimmer-gang&foto=mit&q=jo");
  expect(await screen.findByText("Niemand passt zu diesen Filtern.")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Filter zurücksetzen" }));
  expect(screen.getByText("Jo Glanz")).toBeInTheDocument();
  expect(screen.getByText("1 von 3 Personen")).toBeInTheDocument();
  expect(screen.getByLabelText("Suche")).toHaveValue("");
});

test("the photo filter keeps only players with a photo", async () => {
  fakePlayers();
  render("/admin/spieler?foto=mit");
  expect(await screen.findByText("Mira Tinte")).toBeInTheDocument();
  expect(screen.queryByText("Jo Glanz")).not.toBeInTheDocument();
  expect(screen.getByText("1 von 3 Personen")).toBeInTheDocument();
});

test("?gruppe=team groups the list by team, players on no roster last", async () => {
  fakePlayers();
  render("/admin/spieler?gruppe=team");
  const groups = await screen.findAllByRole("rowheader", { name: / · / });
  expect(groups.map((g) => g.textContent)).toEqual([
    "Tintenfische Köln · Division 1 · 1 Person",
    "Glimmer Gang · Division 2 · 1 Person",
    "Ohne Kader · 1 Person",
  ]);
  expect(screen.getByRole("columnheader", { name: "Tische in Saison 3" })).toBeInTheDocument();
});

test("an imported season says another import replaces its rosters", async () => {
  fakePlayers();
  render("/admin/spieler?saison=2");
  expect(await screen.findByText(/Ein weiterer Import ersetzt die Kader, außer denen/)).toBeInTheDocument();
});

test("a new player's address follows the name", async () => {
  const calls = fakePlayers();
  const user = userEvent.setup();
  render("/admin/spieler");
  await user.click(await screen.findByRole("button", { name: "Neue Person" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Neue Person" }));
  await user.type(dialog.getByLabelText("Name"), "Lea Größe");
  expect(dialog.getByLabelText("Adresse")).toHaveValue("lea-groesse");
  await user.type(dialog.getByLabelText("Discord-Name"), "lea.g");
  await user.click(dialog.getByRole("button", { name: "Anlegen" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(calls.find((c) => c.method === "POST")?.body).toEqual({ slug: "lea-groesse", name: "Lea Größe", nickname: null, discord: "lea.g" });
});

test("a photo is shown to the admin, replaced and removed", async () => {
  const calls = fakePlayers();
  vi.stubGlobal("URL", Object.assign(URL, { createObjectURL: () => "blob:preview", revokeObjectURL: () => {} }));
  const user = userEvent.setup();
  render("/admin/spieler");
  await user.click(await screen.findByRole("button", { name: "Aktionen für Mira Tinte" }));
  await user.click(await screen.findByRole("menuitem", { name: "Foto" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Foto von Mira Tinte" }));
  expect(dialog.getByAltText("Foto von Mira Tinte")).toHaveAttribute("src", "/api/admin/players/1/photo?v=abc.jpg");

  const file = new File([new Uint8Array([255, 216, 255])], "mira.jpg", { type: "image/jpeg" });
  await user.upload(dialog.getByLabelText("Neues Foto"), file);
  await user.click(dialog.getByRole("button", { name: "Hochladen" }));
  expect(await screen.findByText("Foto gespeichert")).toBeInTheDocument();
  expect(calls.find((c) => c.url === "/api/admin/players/1/photo")!.body).toBe(file);
  // The dialog stays open with the new photo.
  await vi.waitFor(() => expect(dialog.getByAltText("Foto von Mira Tinte")).toHaveAttribute("src", "/api/admin/players/1/photo?v=new.jpg"));

  // Removing asks first, and says what follows.
  await user.click(dialog.getByRole("button", { name: "Foto entfernen" }));
  const confirm = within(await screen.findByRole("dialog", { name: "Foto von Mira Tinte entfernen?" }));
  expect(confirm.getByText(/wieder das Monogramm/)).toBeInTheDocument();
  expect(calls.some((c) => c.url === "/api/admin/players/1/photo/delete")).toBe(false);
  await user.click(confirm.getByRole("button", { name: "Foto entfernen" }));
  await vi.waitFor(() => expect(calls.some((c) => c.url === "/api/admin/players/1/photo/delete")).toBe(true));
  expect(await dialog.findByText("Kein Foto.")).toBeInTheDocument();
});

test("an image is checked before it is uploaded", async () => {
  fakePlayers();
  const user = userEvent.setup({ applyAccept: false });
  render("/admin/spieler");
  await user.click(await screen.findByRole("button", { name: "Aktionen für Mira Tinte" }));
  await user.click(await screen.findByRole("menuitem", { name: "Foto" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Foto von Mira Tinte" }));
  await user.upload(dialog.getByLabelText("Neues Foto"), new File(["x"], "mira.svg", { type: "image/svg+xml" }));
  expect(await dialog.findByText("Das ist kein PNG-, JPEG-, WebP- oder GIF-Bild.")).toBeInTheDocument();
  expect(dialog.getByRole("button", { name: "Hochladen" })).toBeDisabled();
  const big = new File([new Uint8Array(8 * 1024 * 1024 + 1)], "mira.png", { type: "image/png" });
  await user.upload(dialog.getByLabelText("Neues Foto"), big);
  expect(await dialog.findByText("Die Datei ist zu groß: höchstens 8 MB.")).toBeInTheDocument();
  expect(dialog.getByRole("button", { name: "Hochladen" })).toBeDisabled();
});

test("a player who played is anonymised on request, after typing their name", async () => {
  const calls = fakePlayers();
  const user = userEvent.setup();
  render("/admin/spieler");
  await user.click(await screen.findByRole("button", { name: "Aktionen für Mira Tinte" }));
  await user.click(await screen.findByRole("menuitem", { name: "Anonymisieren" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Mira Tinte anonymisieren?" }));
  expect(dialog.getByText(/Freie Texte anderer musst du selbst prüfen/)).toBeInTheDocument();
  const button = dialog.getByRole("button", { name: "Endgültig anonymisieren" });
  expect(button).toBeDisabled();
  await user.type(dialog.getByLabelText("Zur Bestätigung „Mira Tinte“ eingeben"), "Mira Tinte");
  await user.click(button);
  await vi.waitFor(() => expect(calls.some((c) => c.url === "/api/admin/players/1/erase")).toBe(true));
  expect(await screen.findByText("Person anonymisiert")).toBeInTheDocument();
  expect(await screen.findByText("Gelöschte Person")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Aktionen für Gelöschte Person" }));
  expect(await screen.findByRole("menuitem", { name: /Bearbeiten.*anonymisiert/ })).toHaveAttribute("aria-disabled", "true");
  expect(screen.queryByRole("menuitem", { name: "Anonymisieren" })).not.toBeInTheDocument();
});

test("a server error about a field shows at the field", async () => {
  fakePlayers();
  const user = userEvent.setup();
  render("/admin/spieler");
  await user.click(await screen.findByRole("button", { name: "Neue Person" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Neue Person" }));
  await user.type(dialog.getByLabelText("Name"), "Vergeben");
  await user.click(dialog.getByRole("button", { name: "Anlegen" }));
  const slug = dialog.getByLabelText("Adresse");
  await vi.waitFor(() => expect(slug).toHaveAttribute("aria-invalid", "true"));
  expect(slug).toHaveAccessibleDescription(/Diese Adresse hat schon ein anderer Spieler/);
});

test("closing a dialog with unsaved changes asks first", async () => {
  fakePlayers();
  const user = userEvent.setup();
  render("/admin/spieler");
  await user.click(await screen.findByRole("button", { name: "Aktionen für Mira Tinte" }));
  await user.click(await screen.findByRole("menuitem", { name: "Bearbeiten" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Mira Tinte bearbeiten" }));
  await user.type(dialog.getByLabelText("Spitzname"), "!");
  await user.keyboard("{Escape}");
  expect(dialog.getByText("Deine Änderungen sind noch nicht gespeichert.")).toBeInTheDocument();
  await user.click(dialog.getByRole("button", { name: "Weiter bearbeiten" }));
  expect(dialog.getByLabelText("Spitzname")).toHaveValue("Mira!");
  await user.click(dialog.getByRole("button", { name: "Abbrechen" }));
  await user.click(dialog.getByRole("button", { name: "Verwerfen" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());

  // Without changes it just closes.
  await user.click(screen.getByRole("button", { name: "Aktionen für Mira Tinte" }));
  await user.click(await screen.findByRole("menuitem", { name: "Bearbeiten" }));
  await screen.findByRole("dialog", { name: "Mira Tinte bearbeiten" });
  await user.keyboard("{Escape}");
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
});

test("a player who played this season keeps the team, but the role can change", async () => {
  const calls = fakePlayers();
  const user = userEvent.setup();
  render("/admin/spieler");
  await user.click(await screen.findByRole("button", { name: "Aktionen für Mira Tinte" }));
  expect(await screen.findByRole("menuitem", { name: /Aus dem Kader Saison 3 nehmen.*schon gespielt/ })).toHaveAttribute("aria-disabled", "true");
  expect(screen.getByRole("menuitem", { name: /^Löschen.*Geht nicht/ })).toHaveAttribute("aria-disabled", "true");
  expect(screen.getByRole("menuitem", { name: "Anonymisieren" })).not.toHaveAttribute("aria-disabled");
  await user.click(screen.getByRole("menuitem", { name: "Kader in Saison 3" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Mira Tinte in Saison 3" }));
  expect(dialog.queryByRole("combobox", { name: "Team" })).not.toBeInTheDocument();
  await user.click(dialog.getByRole("combobox", { name: "Rolle" }));
  await user.click(await screen.findByRole("option", { name: "Ersatz" }));
  await user.click(dialog.getByRole("button", { name: "Speichern" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(calls.find((c) => c.url === "/api/admin/players/1/seasons/3")?.body).toEqual({ team: 1, role: "sub" });
});

test("a player without a roster is put on one, and one who never played can go", async () => {
  const calls = fakePlayers();
  const user = userEvent.setup();
  render("/admin/spieler");
  await user.click(await screen.findByRole("button", { name: "Aktionen für Neu Ling" }));
  await user.click(await screen.findByRole("menuitem", { name: "Kader in Saison 3" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Neu Ling in Saison 3" }));
  // No team is picked for them, so Save waits for one.
  expect(dialog.getByRole("combobox", { name: "Team" })).toHaveTextContent("Team wählen");
  expect(dialog.getByRole("button", { name: "Speichern" })).toBeDisabled();
  await user.click(dialog.getByRole("combobox", { name: "Team" }));
  await user.click(await screen.findByRole("option", { name: "Glimmer Gang (Division 2)" }));
  await user.click(dialog.getByRole("button", { name: "Speichern" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(calls.find((c) => c.url === "/api/admin/players/3/seasons/3")?.body).toEqual({ team: 2, role: "player" });

  await user.click(screen.getByRole("button", { name: "Aktionen für Jo Glanz" }));
  // Off the roster at once, and back with one click.
  await user.click(await screen.findByRole("menuitem", { name: "Aus dem Kader Saison 3 nehmen" }));
  await vi.waitFor(() => expect(calls.some((c) => c.url === "/api/admin/players/2/seasons/3/delete")).toBe(true));
  expect(await screen.findByText("Jo Glanz ist nicht mehr im Kader von Glimmer Gang")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Rückgängig" }));
  await vi.waitFor(() => expect(calls.filter((c) => c.url === "/api/admin/players/2/seasons/3").at(-1)?.body).toEqual({ team: 2, role: "player" }));
  expect(await screen.findByText("Rückgängig gemacht")).toBeInTheDocument();
});

test("a team's roster is built from a search, with its size against the rules", async () => {
  const calls = fakePlayers();
  const user = userEvent.setup();
  render("/admin/spieler?team=glimmer-gang");
  const panel = within(await screen.findByRole("region", { name: "Kader Glimmer Gang, Saison 3" }));
  expect(panel.getByText("1 Spieler")).toBeInTheDocument();
  expect(panel.getByText(/Zu klein: Ein Kader braucht mindestens 5 Spieler/)).toBeInTheDocument();

  const search = panel.getByRole("combobox", { name: "Spieler hinzufügen" });
  await user.click(search);
  expect(screen.getByRole("option", { name: /Mira Tinte/ })).toHaveAttribute("aria-disabled", "true");
  expect(screen.getByRole("option", { name: /Mira Tinte/ })).toHaveTextContent("spielt für Tintenfische Köln");
  expect(screen.queryByRole("option", { name: /Jo Glanz/ })).not.toBeInTheDocument();
  await user.type(search, "neu");
  expect(screen.getAllByRole("option")).toHaveLength(1);
  // Enter alone picks nobody; an option has to be moved to first.
  await user.keyboard("{Enter}");
  expect(calls.some((c) => c.url === "/api/admin/players/3/seasons/3")).toBe(false);
  await user.keyboard("{ArrowDown}{Enter}");
  await vi.waitFor(() => expect(calls.find((c) => c.url === "/api/admin/players/3/seasons/3")?.body).toEqual({ team: 2, role: "player" }));
  expect(await screen.findByText("Neu Ling ist im Kader")).toBeInTheDocument();
  expect(await panel.findByText("2 Spieler")).toBeInTheDocument();

  await user.click(panel.getByRole("button", { name: "Aus der Vorsaison übernehmen" }));
  await vi.waitFor(() => expect(calls.find((c) => c.url === "/api/admin/seasons/3/rosters/copy")?.body).toEqual({ team: 2 }));
  expect(await screen.findByText("Nichts zu übernehmen")).toBeInTheDocument();
});

test("a role changes right in the roster's row", async () => {
  const calls = fakePlayers();
  const user = userEvent.setup();
  render("/admin/spieler?team=tintenfische-koeln");
  await user.click(await screen.findByRole("combobox", { name: "Rolle von Mira Tinte" }));
  await user.click(await screen.findByRole("option", { name: "Ersatz" }));
  await vi.waitFor(() => expect(calls.find((c) => c.url === "/api/admin/players/1/seasons/3")?.body).toEqual({ team: 1, role: "sub" }));
  expect(await screen.findByText("Mira Tinte ist jetzt Ersatz")).toBeInTheDocument();
  // The closing select blocks clicks, also on the toast, a moment longer than the toast takes.
  await vi.waitFor(() => user.click(screen.getByRole("button", { name: "Rückgängig" })), 3000);
  await vi.waitFor(() => expect(calls.filter((c) => c.url === "/api/admin/players/1/seasons/3").at(-1)?.body).toEqual({ team: 1, role: "captain" }));
});

test("every team's roster is taken over from the previous season", async () => {
  const calls = fakePlayers();
  const user = userEvent.setup();
  render("/admin/spieler");
  await user.click(await screen.findByRole("button", { name: "Kader übernehmen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Kader für Saison 3 aus der Vorsaison übernehmen?" }));
  await user.click(dialog.getByRole("button", { name: "Übernehmen" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(calls.find((c) => c.url === "/api/admin/seasons/3/rosters/copy")?.body).toEqual({});
  expect(await screen.findByText("4 Spieler übernommen")).toBeInTheDocument();
  expect(screen.getByText("1 Spieler steht schon in einem anderen Kader.")).toBeInTheDocument();
});

test("the teams page links to a team's roster", async () => {
  fakePlayers();
  const user = userEvent.setup();
  const json = (body: unknown) => Response.json(body);
  const players = globalThis.fetch;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) =>
      url.startsWith("/api/admin/teams")
        ? json({
            season: seasons[0],
            seasons,
            teams: [
              {
                id: 2,
                slug: "glimmer-gang",
                name: "Glimmer Gang",
                short: null,
                founded: null,
                discord: null,
                logoScale: 1,
                active: true,
                sortOrder: 0,
                logo: null,
                imported: false,
                seasons: 1,
                entry: { division: 2, qualifier: false },
                players: 1,
                matches: 0,
              },
            ],
          })
        : players(url, init),
    ),
  );
  render("/admin/teams");
  await user.click(await screen.findByRole("button", { name: "Aktionen für Glimmer Gang" }));
  await user.click(await screen.findByRole("menuitem", { name: "Kader bearbeiten" }));
  expect(await screen.findByText("Jo Glanz")).toBeInTheDocument();
  expect(screen.queryByText("Mira Tinte")).not.toBeInTheDocument();
});
