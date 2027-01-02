import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import App from "../App";
import type { Integrations } from "../api/adminIntegrations";
import { renderWithProviders } from "../test/render";

afterEach(() => vi.unstubAllGlobals());

type Call = { method: string; url: string; body?: unknown };

function fakeIntegrations(secretKey = true) {
  const calls: Call[] = [];
  const state: Integrations = {
    secretKey,
    mail: { source: "log", host: "", port: "", user: "", from: "", hasPassword: false, updatedAt: null, error: null },
    discord: { source: "off", hooks: { default: false, results: false, news: false, streams: false, judges: false }, env: false, updatedAt: null, error: null },
  };
  const json = (body: unknown, status = 200) => Response.json(body, { status });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const body = init?.body ? JSON.parse(String(init.body)) : undefined;
      calls.push({ method, url, body });
      if (url === "/api/auth/me") return json({ account: { id: 1, email: "admin@example.org", name: "Kim", roles: ["admin"] } });
      if (method === "GET" && url === "/api/admin/integrations") return json(state);
      if (method === "POST" && url === "/api/admin/integrations/mail") {
        if (!body.from.includes("@")) return json({ error: { code: "bad_request", message: "Gib die Absenderadresse an.", field: "from" } }, 400);
        state.mail = { ...state.mail, ...body, source: "settings", hasPassword: !!body.password, updatedAt: "2026-11-09T12:00:00Z" };
        return json(state);
      }
      if (method === "POST" && url === "/api/admin/integrations/mail/test") return json({ to: "admin@example.org" });
      if (method === "POST" && url === "/api/admin/integrations/discord") {
        state.discord = { ...state.discord, source: "settings", hooks: { ...state.discord.hooks, results: true }, updatedAt: "2026-11-09T12:01:00Z" };
        return json(state);
      }
      if (method === "POST" && url === "/api/admin/integrations/discord/test") return json({ error: { code: "discord", message: "Discord hat die Testnachricht nicht angenommen: discord: 404 Not Found" } }, 502);
      return json({ error: { code: "not_found", message: "Gibt es nicht" } }, 404);
    }),
  );
  return calls;
}

test("/admin/integrationen sets up the mail server and never echoes the password", async () => {
  const calls = fakeIntegrations();
  const user = userEvent.setup();
  renderWithProviders(<App />, { route: "/admin/integrationen" });
  expect(await screen.findByRole("heading", { level: 1, name: "Integrationen" })).toBeInTheDocument();
  const mail = within((await screen.findByRole("heading", { name: "E-Mail" })).closest("section")!);
  expect(mail.getByText("Nur ins Server-Log (Testbetrieb)")).toBeInTheDocument();

  await user.type(mail.getByLabelText("SMTP-Server"), "smtp.example.org");
  await user.type(mail.getByLabelText("Benutzername"), "liga");
  await user.type(mail.getByLabelText("Passwort"), "geheim");
  await user.type(mail.getByLabelText(/^Absender/), "x");
  await user.click(mail.getByRole("button", { name: "Speichern" }));
  expect(await mail.findByText("Gib die Absenderadresse an.")).toBeInTheDocument();
  expect(mail.getByLabelText(/^Absender/)).toHaveAttribute("aria-invalid", "true");

  await user.clear(mail.getByLabelText(/^Absender/));
  await user.type(mail.getByLabelText(/^Absender/), "liga@example.org");
  await user.click(mail.getByRole("button", { name: "Speichern" }));
  const saved = within((await screen.findByText("Hier eingerichtet")).closest("section")!);
  expect(calls.filter((c) => c.url === "/api/admin/integrations/mail").at(-1)?.body).toEqual({
    host: "smtp.example.org",
    port: "587",
    user: "liga",
    from: "liga@example.org",
    password: "geheim",
  });
  expect(saved.getByLabelText("Passwort")).toHaveValue("");
  expect(saved.getByText(/gespeichert\. Leer lassen/)).toBeInTheDocument();

  await user.click(saved.getByRole("button", { name: "Testmail an mich" }));
  expect(await screen.findByText("Testmail an admin@example.org verschickt")).toBeInTheDocument();
});

test("a Discord webhook per purpose, with its test", async () => {
  const calls = fakeIntegrations();
  const user = userEvent.setup();
  renderWithProviders(<App />, { route: "/admin/integrationen" });
  const discord = within((await screen.findByRole("heading", { name: "Discord" })).closest("section")!);
  await user.type(discord.getByLabelText("Ergebnisse und Spieltage"), "https://discord.com/api/webhooks/1/x");
  await user.click(discord.getByRole("button", { name: "Speichern" }));
  expect(await screen.findAllByText("Gespeichert")).not.toHaveLength(0);
  expect(calls.find((c) => c.url === "/api/admin/integrations/discord")?.body).toEqual({ hooks: { results: "https://discord.com/api/webhooks/1/x" } });

  const after = within(screen.getByRole("heading", { name: "Discord" }).closest("section")!);
  expect(after.getByRole("button", { name: "Entfernen: Ergebnisse und Spieltage" })).toBeInTheDocument();
  await user.click(after.getByRole("button", { name: "Testnachricht: News" }));
  expect(await after.findByText(/404 Not Found/)).toBeInTheDocument();
});

test("without the secret key the page says why secrets can't be stored", async () => {
  fakeIntegrations(false);
  renderWithProviders(<App />, { route: "/admin/integrationen" });
  expect(await screen.findByRole("note")).toHaveTextContent("INKWELL_SECRET_KEY");
  const discord = within(screen.getByRole("heading", { name: "Discord" }).closest("section")!);
  expect(discord.getByLabelText("News")).toBeDisabled();
});
