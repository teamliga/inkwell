import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import App from "../App";
import type { Demo } from "../api/demo";
import type { SiteContent } from "../shell/nav";
import { named } from "../test/names";
import { renderWithProviders } from "../test/render";

beforeEach(() => localStorage.clear());
afterEach(() => vi.unstubAllGlobals());

const site: SiteContent = {
  pages: [],
  areas: { demo: true },
  demoLogins: [
    { name: "Demo-Admin", email: "admin@example.org", password: "a" },
    { name: "Gruppe 1 · Manager A", email: "g1.a@example.org", password: "b", group: "Gruppe 1", team: "Glimmer Gang" },
    { name: "Gruppe 1 · Manager B", email: "g1.b@example.org", password: "b", group: "Gruppe 1", team: "Funkenflug" },
    { name: "Gruppe 2 · Manager A", email: "g2.a@example.org", password: "b", group: "Gruppe 2" },
    { name: "Gruppe 2 · Judge", email: "g2.judge@example.org", password: "b", group: "Gruppe 2" },
  ],
};

const demo: Demo = {
  scenario: "midseason",
  builtAt: "2026-12-22T02:00:00Z",
  resetting: false,
  scenarios: [
    { id: "midseason", name: "Mitten in der Saison", description: "Spieltag 5 läuft." },
    { id: "finals", name: "Saisonende", description: "Halbfinale." },
  ],
  groups: [
    { name: "Gruppe 1", steps: [{ title: "Duell spielen", text: "Zu zweit.", logins: ["g1.a@example.org", "g1.b@example.org"], path: "/match/7" }] },
    { name: "Gruppe 2", steps: [{ title: "Duell spielen", text: "Zu zweit.", logins: ["g2.a@example.org"], path: "/match/8" }] },
  ],
};

function fakeDemo(account: { email: string; name: string; roles: string[] } | null) {
  const calls: { method: string; url: string; body: unknown }[] = [];
  const state = { demo };
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = init?.body ? JSON.parse(init.body as string) : undefined;
      calls.push({ method, url, body });
      switch (`${method} ${url}`) {
        case "GET /api/public/site":
          return Response.json(site);
        case "GET /api/auth/me":
          return Response.json({ account: account && { id: 1, ...account } });
        case "GET /api/public/demo":
          return Response.json(state.demo);
        case "POST /api/auth/login":
          return Response.json({ account: { id: 2, email: body.email, name: "", roles: ["manager"] } });
        case "POST /api/admin/demo/reset":
          state.demo = { ...demo, resetting: true };
          return Response.json(state.demo);
      }
      return Response.json({ error: { code: "not_found", message: "Gibt es nicht" } }, { status: 404 });
    }),
  );
  const location = { pathname: "/demo", origin: "https://liga.example", assign: vi.fn(), reload: vi.fn() };
  vi.stubGlobal("location", location);
  return { calls, state, location };
}

test("a step logs in as its account and opens where it starts", async () => {
  const { calls, location } = fakeDemo(null);
  const user = userEvent.setup();
  renderWithProviders(<App />, { route: "/demo" });
  await user.click(await screen.findByRole("tab", { name: "Gruppe 2" }));
  await user.click(await screen.findByRole("button", { name: "Duell spielen: Als Manager A öffnen" }));
  await waitFor(() => expect(location.assign).toHaveBeenCalledWith("/match/8"));
  expect(calls.find((c) => c.method === "POST")?.body).toEqual({ email: "g2.a@example.org", password: "b" });
  expect(screen.getByText("Zurücksetzen kann nur der Demo-Admin.")).toBeInTheDocument();
});

const bar = () => screen.findByRole("complementary", { name: "Testseite mit erfundenen Daten" });

test("the bar offers the test group picked last, and the others on request", async () => {
  fakeDemo({ email: "admin@example.org", name: "Demo-Admin", roles: ["admin"] });
  const user = userEvent.setup();
  renderWithProviders(<App />, { route: "/demo" });
  await user.click(await screen.findByRole("tab", { name: "Gruppe 2" }));
  await user.click(within(await bar()).getByRole("button", { name: named("Demo-Konto wechseln, angemeldet als", "Demo-Admin") }));
  const menu = await screen.findByRole("menu");
  expect(within(menu).getByText("Demo-Konten · Gruppe 2")).toBeInTheDocument();
  expect(within(menu).getByRole("menuitem", { name: "Judge" })).toBeInTheDocument();
  expect(within(menu).getAllByRole("menuitem", { name: /^Manager A/ })).toHaveLength(1);
  expect(within(menu).getByRole("menuitem", { name: "Demo-Admin" })).toHaveAttribute("aria-disabled", "true");

  await user.click(within(menu).getByRole("menuitem", { name: "Gruppe 1" }));
  expect(within(menu).getByRole("menuitem", { name: /^Manager B.*Funkenflug$/ })).toBeInTheDocument();
  expect(within(menu).queryByRole("menuitem", { name: "Judge" })).not.toBeInTheDocument();
});

test("on a step's page the bar names the account with its team and switches to the step's other account", async () => {
  const { calls, location } = fakeDemo({ email: "g1.a@example.org", name: "Gruppe 1 · Manager A", roles: ["manager"] });
  const user = userEvent.setup();
  renderWithProviders(<App />, { route: "/match/7" });
  const region = await bar();
  expect(await within(region).findByRole("button", { name: named("Demo-Konto wechseln, angemeldet als", "Manager A", "·", "Glimmer Gang") })).toBeInTheDocument();
  expect(within(region).queryByRole("button", { name: named("Wechseln zu", "Manager A", "·", "Glimmer Gang") })).not.toBeInTheDocument();
  await user.click(await within(region).findByRole("button", { name: named("Wechseln zu", "Manager B", "·", "Funkenflug") }));
  await waitFor(() => expect(location.assign).toHaveBeenCalledWith("/match/7"));
  expect(calls.find((c) => c.method === "POST")?.body).toEqual({ email: "g1.b@example.org", password: "b" });
  expect(localStorage.getItem("inkwell-demo-previous")).toBe("g1.a@example.org");
});

test("elsewhere the bar offers the account used before, also to someone logged out", async () => {
  localStorage.setItem("inkwell-demo-previous", "g1.a@example.org");
  const { calls, location } = fakeDemo(null);
  const user = userEvent.setup();
  renderWithProviders(<App />, { route: "/demo" });
  const region = await bar();
  expect(await within(region).findByRole("button", { name: named("Nicht angemeldet", "– Demo-Konto wählen") })).toBeInTheDocument();
  expect(within(region).queryByRole("button", { name: /Manager B/ })).not.toBeInTheDocument();
  await user.click(within(region).getByRole("button", { name: named("Anmelden als", "Manager A", "·", "Glimmer Gang") }));
  await waitFor(() => expect(location.reload).toHaveBeenCalled());
  expect(calls.find((c) => c.method === "POST")?.body).toEqual({ email: "g1.a@example.org", password: "b" });
});

test("a step of another test group offers that group's account, named with the group", async () => {
  const { location } = fakeDemo({ email: "admin@example.org", name: "Demo-Admin", roles: ["admin"] });
  const user = userEvent.setup();
  renderWithProviders(<App />, { route: "/match/8?tab=decks" });
  await user.click(await within(await bar()).findByRole("button", { name: named("Wechseln zu", "Gruppe 2 · Manager A") }));
  await waitFor(() => expect(location.assign).toHaveBeenCalledWith("/match/8?tab=decks"));
});

test("the admin starts over from another point; the page reloads once it is there", async () => {
  const { calls, state, location } = fakeDemo({ email: "admin@example.org", name: "Demo-Admin", roles: ["admin"] });
  const user = userEvent.setup();
  renderWithProviders(<App />, { route: "/demo" });
  await user.click(await screen.findByRole("combobox", { name: "Ausgangspunkt" }));
  await user.click(await screen.findByRole("option", { name: "Saisonende" }));
  await user.click(screen.getByRole("button", { name: "Zurücksetzen" }));
  const dialog = await screen.findByRole("dialog");
  expect(within(dialog).getByText(/„Saisonende“/)).toBeInTheDocument();
  await user.click(within(dialog).getByRole("button", { name: "Zurücksetzen" }));
  expect(await screen.findByText(/wird gerade neu aufgebaut/)).toBeInTheDocument();
  expect(calls.find((c) => c.url === "/api/admin/demo/reset")?.body).toEqual({ scenario: "finals" });
  expect(location.reload).not.toHaveBeenCalled();
  state.demo = { ...demo, scenario: "finals", builtAt: "2026-12-22T12:00:00Z" };
  await waitFor(() => expect(location.reload).toHaveBeenCalled(), { timeout: 5000 });
});

test("a reset that ends without a new league says so", async () => {
  const { state } = fakeDemo({ email: "admin@example.org", name: "Demo-Admin", roles: ["admin"] });
  state.demo = { ...demo, resetting: true };
  renderWithProviders(<App />, { route: "/demo" });
  await screen.findByText(/wird gerade neu aufgebaut/);
  state.demo = demo;
  expect(await screen.findByText(/hat nicht geklappt/, undefined, { timeout: 5000 })).toBeInTheDocument();
});
