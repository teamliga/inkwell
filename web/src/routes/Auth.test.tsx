import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Route, Routes, useLocation } from "react-router";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import App from "../App";
import { safeNext, type Account } from "../api/auth";
import type { SiteContent } from "../shell/nav";
import { named } from "../test/names";
import { renderWithProviders } from "../test/render";
import Konto from "./Konto";
import Login from "./Login";
import ManagerSignup from "./ManagerSignup";
import PasswordReset from "./PasswordReset";
import Signup from "./Signup";

beforeEach(() => localStorage.clear());
afterEach(() => vi.unstubAllGlobals());

const kim: Account = { id: 1, email: "kim@example.org", name: "Kim", roles: ["admin", "judge"] };

type Call = { method: string; url: string; body: unknown };

// fakeAuth answers the auth API from a little state; it records every call.
function fakeAuth({ account = null as Account | null, links = {} as Record<string, string>, teams = [] as { slug: string; name: string }[], site = { pages: [], areas: {} } as SiteContent, login = kim } = {}) {
  const calls: Call[] = [];
  let me = account;
  const json = (body: unknown, status = 200) => Response.json(body, { status });
  const error = (status: number, code: string, message: string) => json({ error: { code, message } }, status);
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = init?.body ? JSON.parse(init.body as string) : undefined;
      calls.push({ method, url, body });
      switch (`${method} ${url}`) {
        case "GET /api/public/site":
          return json(site);
        case "GET /api/auth/me":
          return json({ account: me });
        case "POST /api/auth/login":
          if (body.password !== "richtig richtig") return error(401, "unauthorized", "E-Mail oder Passwort stimmt nicht.");
          me = login;
          return json({ account: me });
        case "POST /api/auth/logout":
          me = null;
          return json({ account: null });
        case "POST /api/auth/link":
          return links[body.token] ? json({ kind: body.kind, email: links[body.token], name: "", teams }) : error(410, "link_invalid", "weg");
        case "POST /api/auth/signup":
        case "POST /api/auth/reset":
          me = { ...kim, name: body.name ?? kim.name };
          return json({ account: me });
        case "POST /api/auth/password":
          return body.current === "alt alt alt" ? json({ account: me }) : error(400, "wrong_password", "Das aktuelle Passwort stimmt nicht.");
        case "POST /api/auth/reset-request":
          return new Response(null, { status: 204 });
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

function withRoutes(route: string) {
  return renderWithProviders(
    <>
      <Routes>
        <Route path="/login" element={<Login />} />
        <Route path="/konto" element={<Konto />} />
        <Route path="/passwort-reset" element={<PasswordReset />} />
        <Route path="/account-signup" element={<Signup />} />
        <Route path="/manager-signup" element={<ManagerSignup />} />
        <Route path="*" element={null} />
      </Routes>
      <Where />
    </>,
    { route },
  );
}

test("login shows a wrong password and returns to next on success", async () => {
  const calls = fakeAuth();
  const user = userEvent.setup();
  withRoutes("/login?next=/admin");
  await user.type(screen.getByLabelText("E-Mail"), "kim@example.org");
  await user.type(screen.getByLabelText("Passwort"), "falsch");
  await user.click(screen.getByRole("button", { name: "Anmelden" }));
  expect(await screen.findByText("E-Mail oder Passwort stimmt nicht.")).toBeInTheDocument();

  await user.clear(screen.getByLabelText("Passwort"));
  await user.type(screen.getByLabelText("Passwort"), "richtig richtig");
  await user.click(screen.getByRole("button", { name: "Anmelden" }));
  await vi.waitFor(() => expect(screen.getByTestId("where")).toHaveTextContent("/admin"));
  expect(calls.filter((c) => c.method === "POST").at(-1)?.body).toEqual({ email: "kim@example.org", password: "richtig richtig" });
});

const demoSite = {
  pages: [],
  areas: {},
  demoLogins: [
    { name: "Demo-Admin", email: "admin@example.org", password: "richtig richtig" },
    { name: "Demo-Judge", email: "judge@example.org", password: "veraltet" },
  ],
};

function fakeLocation(pathname: string) {
  const location = { pathname, origin: "https://liga.example", assign: vi.fn(), reload: vi.fn() };
  vi.stubGlobal("location", location);
  return location;
}

test("a demo site logs in with one click, through the normal login", async () => {
  const calls = fakeAuth({ site: demoSite });
  const location = fakeLocation("/login");
  const user = userEvent.setup();
  withRoutes("/login?next=/match/126");
  await user.click(await screen.findByRole("button", { name: "Demo-Judge" }));
  expect(await screen.findByText("E-Mail oder Passwort stimmt nicht.")).toBeInTheDocument();
  expect(location.assign).not.toHaveBeenCalled();

  await user.click(screen.getByRole("button", { name: "Demo-Admin" }));
  await vi.waitFor(() => expect(location.assign).toHaveBeenCalledWith("/match/126"));
  expect(calls.filter((c) => c.method === "POST").map((c) => c.url)).toEqual(["/api/auth/login", "/api/auth/login"]);
  expect(calls.filter((c) => c.method === "POST").at(-1)?.body).toEqual({ email: "admin@example.org", password: "richtig richtig" });
});

test("a demo account isn't sent to an area it has no role for", async () => {
  fakeAuth({ site: demoSite, login: { ...kim, roles: ["judge"] } });
  const location = fakeLocation("/login");
  const user = userEvent.setup();
  withRoutes("/login?next=/admin/konten?seite=2");
  await user.click(await screen.findByRole("button", { name: "Demo-Admin" }));
  await vi.waitFor(() => expect(location.assign).toHaveBeenCalledWith("/judge"));
});

test("the bar of a demo site switches: an area makes way, any other page stays", async () => {
  const user = userEvent.setup();
  for (const [pathname, stays] of [
    ["/judge/matches", false],
    ["/match/126", true],
  ] as const) {
    const calls = fakeAuth({ account: { ...kim, email: "judge@example.org" }, site: demoSite });
    const location = fakeLocation(pathname);
    const { unmount } = renderWithProviders(<App />, { route: "/konto" });
    await user.click(await screen.findByRole("button", { name: named("Demo-Konto wechseln, angemeldet als", "Demo-Judge") }));
    expect(await screen.findByRole("menuitem", { name: "Demo-Judge" })).toHaveAttribute("aria-disabled", "true");
    await user.click(screen.getByRole("menuitem", { name: "Demo-Admin" }));
    await vi.waitFor(() => expect(stays ? location.reload : location.assign).toHaveBeenCalledOnce());
    if (!stays) expect(location.assign).toHaveBeenCalledWith("/judge");
    expect(calls.some((c) => c.url === "/api/public/demo")).toBe(false);
    unmount();
  }
  expect(localStorage.getItem("inkwell-demo-previous")).toBe("judge@example.org");
});

test("the bar names an account of one's own, and doesn't offer the way back to it", async () => {
  fakeAuth({ account: kim, site: demoSite });
  const location = fakeLocation("/match/126");
  const user = userEvent.setup();
  renderWithProviders(<App />, { route: "/konto" });
  await user.click(await screen.findByRole("button", { name: named("Demo-Konto wechseln, angemeldet als", "Kim") }));
  await user.click(await screen.findByRole("menuitem", { name: "Demo-Admin" }));
  await vi.waitFor(() => expect(location.reload).toHaveBeenCalledOnce());
  expect(localStorage.getItem("inkwell-demo-previous")).toBeNull();
});

test("a site without demo data offers no accounts", async () => {
  fakeAuth({ account: kim });
  const user = userEvent.setup();
  renderWithProviders(<App />, { route: "/konto" });
  await user.click(await screen.findByRole("button", { name: "Konto: Kim" }));
  expect(await screen.findByRole("menuitem", { name: "Abmelden" })).toBeInTheDocument();
  expect(screen.queryByRole("complementary", { name: "Testseite mit erfundenen Daten" })).not.toBeInTheDocument();
});

test("next only ever leads to a path on this site", () => {
  expect(safeNext("/kalender?team=a")).toBe("/kalender?team=a");
  expect(safeNext("/match/126#chat")).toBe("/match/126#chat");
  for (const evil of ["//evil.example", "/\t/evil.example", "/\n\\evil.example", "/.//evil.example", "/x/..//evil.example"]) {
    expect(safeNext(evil), evil).toBe("/konto");
  }
  expect(safeNext("/\\evil.example")).toBe("/konto");
  expect(safeNext("https://evil.example")).toBe("/konto");
  expect(safeNext(null)).toBe("/konto");
});

test("signup checks the link and the repeated password", async () => {
  const calls = fakeAuth({ links: { tok: "kim@example.org" } });
  const user = userEvent.setup();
  withRoutes("/account-signup#tok");
  expect(await screen.findByText(/mit kim@example.org eingeladen/)).toBeInTheDocument();
  await user.type(screen.getByLabelText("Name"), "Kim");
  await user.type(screen.getByLabelText("Neues Passwort"), "lang genug, wirklich");
  await user.type(screen.getByLabelText("Passwort wiederholen"), "lang genug, wirklch");
  await user.click(screen.getByRole("button", { name: "Konto einrichten" }));
  expect(await screen.findByText("Die beiden Passwörter sind nicht gleich.")).toBeInTheDocument();
  expect(calls.some((c) => c.url === "/api/auth/signup")).toBe(false);

  await user.clear(screen.getByLabelText("Passwort wiederholen"));
  await user.type(screen.getByLabelText("Passwort wiederholen"), "lang genug, wirklich");
  await user.click(screen.getByRole("button", { name: "Konto einrichten" }));
  await vi.waitFor(() => expect(screen.getByTestId("where")).toHaveTextContent("/konto"));
  expect(calls.find((c) => c.url === "/api/auth/signup")?.body).toEqual({ token: "tok", name: "Kim", password: "lang genug, wirklich" });
  expect(await screen.findByText("Willkommen, Kim!")).toBeInTheDocument();
});

test("a manager invite names the teams and leads to the team area", async () => {
  const calls = fakeAuth({
    links: { mgr: "mo@example.org" },
    teams: [
      { slug: "glimmer-gang", name: "Glimmer Gang" },
      { slug: "kartenkobolde", name: "Kartenkobolde" },
    ],
  });
  const user = userEvent.setup();
  withRoutes("/manager-signup#mgr");
  expect(await screen.findByRole("heading", { level: 1, name: "Teambereich für Glimmer Gang und Kartenkobolde" })).toBeInTheDocument();
  expect(screen.getByText(/mit mo@example.org als Teammanager eingeladen/)).toBeInTheDocument();
  await user.type(screen.getByLabelText("Name"), "Mo");
  await user.type(screen.getByLabelText("Neues Passwort"), "lang genug, wirklich");
  await user.type(screen.getByLabelText("Passwort wiederholen"), "lang genug, wirklich");
  await user.click(screen.getByRole("button", { name: "Konto einrichten" }));
  await vi.waitFor(() => expect(screen.getByTestId("where")).toHaveTextContent(/^\/manager$/));
  expect(calls.find((c) => c.url === "/api/auth/signup")?.body).toEqual({ token: "mgr", name: "Mo", password: "lang genug, wirklich" });
});

test("an unknown manager invite says so", async () => {
  fakeAuth();
  withRoutes("/manager-signup#weg");
  expect(await screen.findByRole("heading", { level: 1, name: /ungültig, abgelaufen/ })).toBeInTheDocument();
  expect(screen.getByText("Bitte die Ligaleitung um eine neue Einladung.")).toBeInTheDocument();
});

test("a used or unknown link says so", async () => {
  fakeAuth();
  withRoutes("/passwort-reset#alt");
  expect(await screen.findByRole("heading", { level: 1, name: /ungültig, abgelaufen/ })).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "Neuen Link anfordern" })).toHaveAttribute("href", "/passwort-reset");
});

test("the reset request answers the same for every address", async () => {
  const calls = fakeAuth();
  const user = userEvent.setup();
  withRoutes("/passwort-reset");
  await user.type(screen.getByLabelText("E-Mail"), "wer@example.org");
  await user.click(screen.getByRole("button", { name: "Link schicken" }));
  expect(await screen.findByRole("status")).toHaveTextContent("Falls es ein Konto für wer@example.org gibt");
  expect(calls.at(-1)).toMatchObject({ url: "/api/auth/reset-request", body: { email: "wer@example.org" } });
});

test("/konto sends visitors to the login", async () => {
  fakeAuth();
  withRoutes("/konto");
  await vi.waitFor(() => expect(screen.getByTestId("where")).toHaveTextContent("/login?next=/konto"));
});

test("/konto shows the account, changes the password and logs out", async () => {
  const calls = fakeAuth({ account: kim });
  const user = userEvent.setup();
  withRoutes("/konto");
  expect(await screen.findByText("kim@example.org")).toBeInTheDocument();
  expect(screen.getByText("Ligaleitung")).toBeInTheDocument();
  expect(screen.getByText("Judge")).toBeInTheDocument();

  await user.type(screen.getByLabelText("Aktuelles Passwort"), "daneben");
  await user.type(screen.getByLabelText("Neues Passwort"), "ganz neues Passwort");
  await user.type(screen.getByLabelText("Passwort wiederholen"), "ganz neues Passwort");
  await user.click(screen.getByRole("button", { name: "Passwort ändern" }));
  expect(await screen.findByText("Das aktuelle Passwort stimmt nicht.")).toBeInTheDocument();
  await user.clear(screen.getByLabelText("Aktuelles Passwort"));
  await user.type(screen.getByLabelText("Aktuelles Passwort"), "alt alt alt");
  await user.click(screen.getByRole("button", { name: "Passwort ändern" }));
  expect(await screen.findByText("Passwort geändert")).toBeInTheDocument();
  expect(screen.getByLabelText("Aktuelles Passwort")).toHaveValue("");

  await user.click(screen.getByRole("button", { name: "Abmelden" }));
  await vi.waitFor(() => expect(screen.getByTestId("where")).toHaveTextContent(/^\/$/));
  expect(calls.some((c) => c.url === "/api/auth/logout")).toBe(true);
});

test("the shell offers the login to visitors and the account to members", async () => {
  fakeAuth();
  const { unmount } = renderWithProviders(<App />, { route: "/impressum" });
  const footer = within(screen.getByRole("navigation", { name: "Infoseiten" }));
  expect(await footer.findByRole("link", { name: "Anmelden" })).toHaveAttribute("href", "/login");
  expect(screen.queryByRole("button", { name: /^Konto/ })).not.toBeInTheDocument();
  unmount();

  fakeAuth({ account: kim });
  renderWithProviders(<App />, { route: "/impressum" });
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Konto: Kim" }));
  expect(await screen.findByRole("menuitem", { name: "Mein Konto" })).toHaveAttribute("href", "/konto");
  expect(screen.getByRole("menuitem", { name: "Verwaltung" })).toHaveAttribute("href", "/admin");
  await user.keyboard("{Escape}");
  expect(within(screen.getByRole("navigation", { name: "Infoseiten" })).queryByRole("link", { name: "Anmelden" })).not.toBeInTheDocument();
});
