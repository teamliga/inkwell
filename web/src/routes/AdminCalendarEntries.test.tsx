import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import App from "../App";
import type { CalendarEntry } from "../api/adminCalendarEntries";
import { de } from "../i18n/de";
import { renderWithProviders } from "../test/render";

afterEach(() => vi.unstubAllGlobals());

type Call = { method: string; url: string; body: unknown };

function fakeCalendar() {
  const calls: Call[] = [];
  let entries: CalendarEntry[] = [
    { id: 1, title: "Winterpause", startsOn: "2026-12-21", endsOn: "2027-01-04", kind: "league", location: null, url: null },
    { id: 2, title: "Neues Set erscheint", startsOn: "2027-02-20", endsOn: null, kind: "external", location: "Überall", url: "https://example.org/set" },
  ];
  const json = (body: unknown, status = 200) => Response.json(body, { status });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = typeof init?.body === "string" ? JSON.parse(init.body) : init?.body;
      calls.push({ method, url, body });
      switch (`${method} ${url}`) {
        case "GET /api/auth/me":
          return json({ account: { id: 1, email: "kim@example.org", name: "Kim", roles: ["admin"] } });
        case "GET /api/admin/calendar-events":
          return json({ entries });
        case "POST /api/admin/calendar-events":
          entries = [...entries, { ...body, id: 3 }];
          return json({ entries });
        case "POST /api/admin/calendar-events/1":
          entries = entries.map((e) => (e.id === 1 ? { ...body, id: 1 } : e));
          return json({ entries });
        case "POST /api/admin/calendar-events/2/delete":
          entries = entries.filter((e) => e.id !== 2);
          return json({ entries });
      }
      return json({ error: { code: "not_found", message: "Gibt es nicht" } }, 404);
    }),
  );
  return calls;
}

const render = (route: string) => renderWithProviders(<App />, { route });
const posts = (calls: Call[]) => calls.filter((c) => c.method === "POST");

test("/admin/kalender lists the calendar entries and sits beside the matchdays in the admin nav", async () => {
  const calls = fakeCalendar();
  render("/admin/kalender");
  expect((await screen.findByText("Winterpause")).closest("tr")).toHaveTextContent("Liga");
  const set = screen.getByText("Neues Set erscheint").closest("tr")!;
  expect(set).toHaveTextContent("Extern");
  expect(set).toHaveTextContent("Überall");
  expect(screen.getByRole("heading", { level: 1, name: "Kalendereinträge" })).toBeInTheDocument();
  const adminNav = within(screen.getByRole("navigation", { name: "Verwaltung" }));
  const link = adminNav.getByRole("link", { name: "Kalendereinträge" });
  expect(link).toHaveAttribute("aria-current", "page");
  expect(link).toHaveAttribute("href", "/admin/kalender");
  expect(link.parentElement).toHaveTextContent(/^Liga/);
  expect(within(link.parentElement!).getByRole("link", { name: "Spieltage" })).toBeInTheDocument();
  expect(adminNav.queryByRole("link", { name: "Community" })).not.toBeInTheDocument();
  expect(calls.some((c) => c.url.startsWith("/api/admin/community"))).toBe(false);
});

test("a calendar entry is added", async () => {
  const calls = fakeCalendar();
  const user = userEvent.setup();
  render("/admin/kalender");
  await screen.findByText("Winterpause");
  await user.click(screen.getByRole("button", { name: "Termin anlegen" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Termin anlegen" }));
  await user.type(dialog.getByLabelText("Titel"), "Saisonauftakt");
  await user.type(dialog.getByLabelText("Erster Tag"), "2027-03-01");
  await user.type(dialog.getByLabelText("Link"), "/tabelle");
  await user.click(dialog.getByRole("button", { name: "Anlegen" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(posts(calls)).toEqual([
    {
      method: "POST",
      url: "/api/admin/calendar-events",
      body: { title: "Saisonauftakt", startsOn: "2027-03-01", endsOn: null, kind: "league", location: null, url: "/tabelle" },
    },
  ]);
  expect(await screen.findByText("Saisonauftakt")).toBeInTheDocument();
});

test("a calendar entry is changed and another one deleted", async () => {
  const calls = fakeCalendar();
  const user = userEvent.setup();
  render("/admin/kalender");
  await user.click(await screen.findByRole("button", { name: "Aktionen für Winterpause" }));
  await user.click(await screen.findByRole("menuitem", { name: "Bearbeiten" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Termin bearbeiten" }));
  expect(dialog.getByLabelText("Titel")).toHaveValue("Winterpause");
  await user.type(dialog.getByLabelText("Ort"), "Discord");
  await user.click(dialog.getByRole("button", { name: "Speichern" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(await screen.findByText("Discord")).toBeInTheDocument();

  await user.click(screen.getByRole("button", { name: "Aktionen für Neues Set erscheint" }));
  await user.click(await screen.findByRole("menuitem", { name: /Löschen/ }));
  const confirm = within(await screen.findByRole("dialog", { name: "Neues Set erscheint löschen?" }));
  await user.click(confirm.getByRole("button", { name: "Löschen" }));
  await vi.waitFor(() => expect(screen.queryByText("Neues Set erscheint")).not.toBeInTheDocument());
  expect(posts(calls)).toEqual([
    {
      method: "POST",
      url: "/api/admin/calendar-events/1",
      body: { title: "Winterpause", startsOn: "2026-12-21", endsOn: "2027-01-04", kind: "league", location: "Discord", url: null },
    },
    { method: "POST", url: "/api/admin/calendar-events/2/delete", body: {} },
  ]);
});

test("/admin/community is gone", async () => {
  fakeCalendar();
  render("/admin/community");
  expect(await screen.findByRole("heading", { level: 1, name: "Seite nicht gefunden" })).toBeInTheDocument();
});

test("audit entries from the removed Community area keep their German labels", () => {
  const actions: Record<string, string> = de.admin.activity.actions;
  for (const a of [
    "community.store_create",
    "community.store_update",
    "community.store_delete",
    "community.event_create",
    "community.event_update",
    "community.event_delete",
    "community.results",
    "community.player_rename",
    "community.player_link",
    "community.player_unlink",
    "community.player_erase",
    "calendar.create",
    "calendar.update",
    "calendar.delete",
  ]) {
    expect(actions[a], a).toBeTruthy();
  }
});
