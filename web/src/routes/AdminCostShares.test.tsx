import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import App from "../App";
import type { AdminCostShares, TeamCostShare } from "../api/adminCostShares";
import { formatEuro, parseEuro } from "../lib/money";
import { renderWithProviders } from "../test/render";

afterEach(() => vi.unstubAllGlobals());

type Call = { method: string; url: string; body: unknown };

const seasons = [
  { id: 3, name: "Saison 3", current: true },
  { id: 2, name: "Saison 2", current: false },
];

const row = (id: number, name: string, over: Partial<TeamCostShare> = {}): TeamCostShare => ({
  team: { id, slug: name.toLowerCase(), name },
  division: 1,
  status: "open",
  paidOn: null,
  note: null,
  updatedAt: null,
  ...over,
});

function fakeCostShares(over: Partial<AdminCostShares> = {}) {
  const calls: Call[] = [];
  const data: AdminCostShares = {
    season: seasons[0],
    seasons,
    amountCents: 1000,
    teams: [row(1, "Glimmer"), row(2, "Funken", { status: "paid", paidOn: "2026-11-01", note: "Überwiesen" }), row(3, "Kobolde", { division: 2, status: "waived" })],
    ...over,
  };
  const json = (b: unknown, status = 200) => Response.json(b, { status });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
      calls.push({ method, url, body });
      if (url === "/api/auth/me") return json({ account: { id: 1, email: "kim@example.org", name: "Kim", roles: ["admin"] } });
      if (method === "GET" && url.startsWith("/api/admin/cost-shares")) return json(data);
      if (method === "POST" && url === "/api/admin/cost-shares/3") {
        if (body.amountCents > 100000000) return json({ error: { code: "bad_request", message: "Der Betrag ist zu hoch.", field: "amountCents" } }, 400);
        data.amountCents = body.amountCents;
        return json({ amountCents: data.amountCents });
      }
      if (method === "POST" && url === "/api/admin/cost-shares/3/1") {
        data.teams[0] = row(1, "Glimmer", body);
        return json(data.teams[0]);
      }
      return json({ error: { code: "not_found", message: "Gibt es nicht" } }, 404);
    }),
  );
  return calls;
}

const posts = (calls: Call[]) => calls.filter((c) => c.method === "POST");

test("euros are German and read back as cents", () => {
  expect(formatEuro(20000).replace(/\s/g, " ")).toBe("200,00 €");
  expect(parseEuro("200")).toBe(20000);
  expect(parseEuro("60,5")).toBe(6050);
  expect(parseEuro("1.200,00 €")).toBe(120000);
  expect(parseEuro("viel")).toBeNull();
  expect(parseEuro("-5")).toBeNull();
});

test("/admin/kostenbeteiligung shows the share per team and each team's status", async () => {
  fakeCostShares();
  renderWithProviders(<App />, { route: "/admin/kostenbeteiligung" });
  const glimmer = (await screen.findByText("Glimmer")).closest("tr")!;
  expect(within(glimmer).getByText("Offen")).toBeInTheDocument();
  const funken = screen.getByText("Funken").closest("tr")!;
  expect(within(funken).getByText("Bezahlt")).toBeInTheDocument();
  expect(within(funken).getByText("am 1. November 2026")).toBeInTheDocument();
  expect(within(funken).getByText("Überwiesen")).toBeInTheDocument();
  const kobolde = screen.getByText("Kobolde").closest("tr")!;
  expect(within(kobolde).getByText("Entfällt")).toBeInTheDocument();
  expect(kobolde).toHaveTextContent("Division 2");
  expect(screen.getByRole("heading", { level: 1, name: "Kostenbeteiligung" })).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "Kostenbeteiligung" })).toHaveAttribute("aria-current", "page");
  expect(screen.getByRole("heading", { name: "Anteil je Team" })).toBeInTheDocument();
  expect(screen.getByLabelText("Betrag in Euro")).toHaveValue("10");
  expect(screen.queryByText("Für diese Saison ist noch kein Anteil festgelegt.")).not.toBeInTheDocument();
});

test("the page doesn't read like a bill", async () => {
  fakeCostShares();
  renderWithProviders(<App />, { route: "/admin/kostenbeteiligung" });
  await screen.findByText("Glimmer");
  expect(document.body).not.toHaveTextContent(/Rechnung|fällig|Forderung|Mahnung|Gebühr|Beitrag|Regelwerk|Ligakonzept|spielberechtigt/i);
});

test("a season without an amount says so, and an admin sets one", async () => {
  const calls = fakeCostShares({ amountCents: null });
  const user = userEvent.setup();
  renderWithProviders(<App />, { route: "/admin/kostenbeteiligung" });
  expect(await screen.findByText("Für diese Saison ist noch kein Anteil festgelegt.")).toBeInTheDocument();
  const glimmer = screen.getByText("Glimmer").closest("tr")!;
  expect(within(glimmer).queryByText("Offen")).not.toBeInTheDocument();
  expect(within(screen.getByText("Funken").closest("tr")!).getByText("Bezahlt")).toBeInTheDocument();
  const amount = screen.getByLabelText("Betrag in Euro");
  expect(amount).toHaveValue("");
  const save = within(amount.closest("form")!).getByRole("button", { name: "Speichern" });
  expect(save).toBeDisabled();
  await user.type(amount, "12,5");
  await user.click(save);
  await vi.waitFor(() => expect(screen.queryByText("Für diese Saison ist noch kein Anteil festgelegt.")).not.toBeInTheDocument());
  expect(posts(calls)).toEqual([{ method: "POST", url: "/api/admin/cost-shares/3", body: { amountCents: 1250 } }]);
  expect(await screen.findByText("Anteil gespeichert.")).toBeInTheDocument();
  expect(screen.getByLabelText("Betrag in Euro")).toHaveValue("12,5");
});

test("emptying the amount takes the season's share back", async () => {
  const calls = fakeCostShares();
  const user = userEvent.setup();
  renderWithProviders(<App />, { route: "/admin/kostenbeteiligung" });
  const amount = await screen.findByLabelText("Betrag in Euro");
  await user.clear(amount);
  await user.click(within(amount.closest("form")!).getByRole("button", { name: "Speichern" }));
  expect(await screen.findByText("Für diese Saison ist noch kein Anteil festgelegt.")).toBeInTheDocument();
  expect(posts(calls)[0].body).toEqual({ amountCents: null });
});

test("an amount that isn't one is refused before it is sent, and the API's refusal shows at the field", async () => {
  const calls = fakeCostShares();
  const user = userEvent.setup();
  renderWithProviders(<App />, { route: "/admin/kostenbeteiligung" });
  const amount = await screen.findByLabelText("Betrag in Euro");
  const save = within(amount.closest("form")!).getByRole("button", { name: "Speichern" });
  await user.clear(amount);
  await user.type(amount, "viel");
  await user.click(save);
  expect(await screen.findByText("Bitte gib einen Betrag wie 10 oder 12,50 an.")).toBeInTheDocument();
  expect(posts(calls)).toHaveLength(0);

  await user.clear(amount);
  await user.type(amount, "2000000");
  await user.click(save);
  expect(await screen.findByText("Der Betrag ist zu hoch.")).toBeInTheDocument();
});

test("the status dialog saves status, payment day and note, and has no amount", async () => {
  const calls = fakeCostShares();
  const user = userEvent.setup();
  renderWithProviders(<App />, { route: "/admin/kostenbeteiligung" });
  const glimmer = (await screen.findByText("Glimmer")).closest("tr")!;
  await user.click(within(glimmer).getByRole("button", { name: "Aktionen für Glimmer" }));
  await user.click(await screen.findByRole("menuitem", { name: "Status ändern" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Kostenbeteiligung von Glimmer" }));
  expect(dialog.queryByLabelText("Bezahlt am")).not.toBeInTheDocument();
  expect(dialog.queryByLabelText("Betrag in Euro")).not.toBeInTheDocument();
  await user.click(dialog.getByLabelText("Status"));
  expect((await screen.findAllByRole("option")).map((o) => o.textContent)).toEqual(["Offen", "Bezahlt", "Entfällt"]);
  await user.click(screen.getByRole("option", { name: "Bezahlt" }));
  await user.type(dialog.getByLabelText("Bezahlt am"), "2026-11-07");
  await user.type(dialog.getByLabelText("Notiz"), "Bar beim Ligatreffen");
  await user.click(dialog.getByRole("button", { name: "Speichern" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(posts(calls)).toEqual([
    { method: "POST", url: "/api/admin/cost-shares/3/1", body: { status: "paid", paidOn: "2026-11-07", note: "Bar beim Ligatreffen" } },
  ]);
  const saved = (await screen.findByText("Bar beim Ligatreffen")).closest("tr")!;
  expect(within(saved).getByText("am 7. November 2026")).toBeInTheDocument();
});

test("a payment day is dropped when the status isn't paid", async () => {
  const calls = fakeCostShares({ teams: [row(1, "Glimmer", { status: "paid", paidOn: "2026-11-01" })] });
  const user = userEvent.setup();
  renderWithProviders(<App />, { route: "/admin/kostenbeteiligung" });
  const glimmer = (await screen.findByText("Glimmer")).closest("tr")!;
  await user.click(within(glimmer).getByRole("button", { name: "Aktionen für Glimmer" }));
  await user.click(await screen.findByRole("menuitem", { name: "Status ändern" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Kostenbeteiligung von Glimmer" }));
  await user.click(dialog.getByLabelText("Status"));
  await user.click(await screen.findByRole("option", { name: "Entfällt" }));
  await user.click(dialog.getByRole("button", { name: "Speichern" }));
  await vi.waitFor(() => expect(posts(calls)).toHaveLength(1));
  expect(posts(calls)[0].body).toEqual({ status: "waived", paidOn: null, note: null });
});
