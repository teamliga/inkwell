import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import App from "../App";
import type { AdminJudges, AdminJudgeTest, TestLink } from "../api/adminJudges";
import { renderWithProviders } from "../test/render";

afterEach(() => vi.unstubAllGlobals());

type Call = { method: string; url: string; body: unknown };

const judges = (): AdminJudges => ({
  judges: [
    {
      id: 4,
      name: "Jo Judge",
      email: "jo@example.org",
      status: "active",
      upcoming: 2,
      judged: 4,
      lastMatchAt: "2026-10-28T18:30:00Z",
      slots: 3,
    },
    {
      id: 5,
      name: "Neu",
      email: "neu@example.org",
      status: "pending",
      upcoming: 0,
      judged: 0,
      lastMatchAt: null,
      slots: 0,
    },
  ],
});

const link = (id: number, over: Partial<TestLink> = {}): TestLink => ({
  id,
  name: "Demo Kandidat",
  email: null,
  createdAt: "2026-11-01T10:00:00Z",
  expiresAt: "2026-11-15T10:00:00Z",
  submittedAt: null,
  score: null,
  maxScore: 7,
  passPercent: 80,
  passed: null,
  expired: false,
  ...over,
});

const judgeTest = (): AdminJudgeTest => ({
  questions: [
    { id: 1, prompt: "Wer prüft die Decks?", options: ["Die Teams", "Der Judge"], correct: [1], points: 2, active: true },
    { id: 2, prompt: "Alte Frage", options: ["Ja", "Nein", "Vielleicht"], correct: [0, 2], points: 5, active: false },
  ],
  links: [link(9, { name: "Sam", email: "sam@example.org", submittedAt: "2026-11-02T10:00:00Z", score: 6, passed: true }), link(8)],
});

function fake() {
  const calls: Call[] = [];
  const state = { judges: judges(), test: judgeTest() };
  const json = (b: unknown, status = 200) => Response.json(b, { status });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const sent = typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
      calls.push({ method, url, body: sent });
      if (url === "/api/auth/me") return json({ account: { id: 1, email: "kim@example.org", name: "Kim", roles: ["admin"] } });
      if (url === "/api/admin/judges") return json(state.judges);
      if (url === "/api/admin/judge-test") return json(state.test);
      if (url === "/api/admin/judge-test/links") {
        state.test.links.unshift(link(10, { name: sent.name }));
        return json({ link: state.test.links[0], url: "https://liga.example/judge-test#geheim123" });
      }
      if (url === "/api/admin/judge-test/links/9") {
        return json({
          link: state.test.links[0],
          answers: [
            { prompt: "Wer prüft die Decks?", options: ["Die Teams", "Der Judge"], correct: [1], chosen: [1], points: 2, earned: 2 },
            { prompt: "Was gehört in die Liste?", options: ["Karten", "Tinten"], correct: [0, 1], chosen: null, points: 5, earned: 0 },
          ],
        });
      }
      if (url === "/api/admin/judge-test/questions") {
        state.test.questions.push({ id: 3, ...sent });
        return json(state.test);
      }
      if (url === "/api/admin/judge-test/links/8/delete") {
        state.test.links = state.test.links.filter((l) => l.id !== 8);
        return json(state.test);
      }
      return json({ error: { code: "not_found", message: "Gibt es nicht" } }, 404);
    }),
  );
  return calls;
}

const render = (route: string) => renderWithProviders(<App />, { route });

test("/admin/judges lists every judge with matches and windows, under Personal", async () => {
  fake();
  render("/admin/judges");
  const jo = (await screen.findByText("Jo Judge")).closest("tr")!;
  expect(within(jo).getByText("Aktiv")).toBeInTheDocument();
  expect(within(jo).getByText("2 anstehend")).toBeInTheDocument();
  expect(within(jo).getByText("4 betreut in dieser Saison (4 Booster)")).toBeInTheDocument();
  expect(within(jo).getByText("zuletzt 28.10.2026, 19:30")).toBeInTheDocument();
  expect(within(jo).getByText("3 Zeitfenster")).toBeInTheDocument();
  const neu = screen.getByText("Neu").closest("tr")!;
  expect(within(neu).getByText("Eingeladen")).toBeInTheDocument();
  const nav = within(screen.getByRole("navigation", { name: "Verwaltung" }));
  expect(nav.getByText("Personal")).toBeInTheDocument();
  expect(nav.getByRole("link", { name: "Judges" })).toHaveAttribute("aria-current", "page");
  expect(nav.getByRole("link", { name: "Judge-Test" })).toHaveAttribute("href", "/admin/judge-test");
});

test("a new test link shows its URL once, with a copy button", async () => {
  const calls = fake();
  const user = userEvent.setup();
  render("/admin/judge-test");
  await user.click(await screen.findByRole("button", { name: "Neuer Testlink" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Neuer Testlink" }));
  expect(dialog.getByLabelText("Bestehen ab (%)")).toHaveValue(80);
  expect(dialog.getByLabelText("Gültig (Tage)")).toHaveValue(14);
  await user.type(dialog.getByLabelText("Name"), "Alex");
  await user.click(dialog.getByRole("button", { name: "Anlegen" }));
  const created = within(await screen.findByRole("dialog", { name: "Testlink angelegt" }));
  expect(created.getByLabelText("Link")).toHaveValue("https://liga.example/judge-test#geheim123");
  expect(created.getByText("Der Link wird nur jetzt angezeigt.")).toBeInTheDocument();
  expect(created.getByRole("button", { name: "Link kopieren" })).toBeInTheDocument();
  expect(calls.find((c) => c.url === "/api/admin/judge-test/links")?.body).toEqual({ name: "Alex", passPercent: 80, days: 14 });

  await user.click(created.getByRole("button", { name: "Fertig" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(await screen.findByText("Alex")).toBeInTheDocument();
  expect(screen.queryByDisplayValue(/geheim123/)).not.toBeInTheDocument();
  expect(screen.queryByText(/geheim123/)).not.toBeInTheDocument();
});

test("a submitted link's result opens per answer, an open link is deleted after confirming", async () => {
  const calls = fake();
  const user = userEvent.setup();
  render("/admin/judge-test");
  const sam = (await screen.findByText("Sam")).closest("tr")!;
  expect(within(sam).getByText("6/7")).toBeInTheDocument();
  expect(within(sam).getByText("Bestanden")).toBeInTheDocument();
  await user.click(within(sam).getByRole("button", { name: "Aktionen für Sam" }));
  await user.click(await screen.findByRole("menuitem", { name: "Ergebnis ansehen" }));
  const result = within(await screen.findByRole("dialog", { name: "Ergebnis von Sam" }));
  expect(await result.findByText("Wer prüft die Decks?")).toBeInTheDocument();
  expect(result.getByText("Nicht beantwortet")).toBeInTheDocument();
  expect(result.getByText("2/2")).toBeInTheDocument();
  await user.keyboard("{Escape}");

  const open = screen.getByText("Demo Kandidat").closest("tr")!;
  expect(within(open).getByText("Offen")).toBeInTheDocument();
  await user.click(within(open).getByRole("button", { name: "Aktionen für Demo Kandidat" }));
  await user.click(await screen.findByRole("menuitem", { name: "Löschen" }));
  const confirm = within(await screen.findByRole("dialog", { name: "Testlink für Demo Kandidat löschen?" }));
  await user.click(confirm.getByRole("button", { name: "Löschen" }));
  await vi.waitFor(() => expect(screen.queryByText("Demo Kandidat")).not.toBeInTheDocument());
  expect(calls.filter((c) => c.method === "POST").at(-1)?.url).toBe("/api/admin/judge-test/links/8/delete");
});

test("a question is created with its options, the correct ones ticked", async () => {
  const calls = fake();
  const user = userEvent.setup();
  render("/admin/judge-test");
  const questions = within(await screen.findByRole("region", { name: "Fragen" }));
  expect(questions.getByText("2 Antworten, 1 richtig")).toBeInTheDocument();
  expect(questions.getByText("Inaktiv")).toBeInTheDocument();
  await user.click(questions.getByRole("button", { name: "Neue Frage" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Neue Frage" }));
  await user.type(dialog.getByLabelText("Frage"), "Wann beginnt der Deck-Check?");
  await user.type(dialog.getByLabelText("Antwort 1"), "60 Minuten vorher");
  await user.type(dialog.getByLabelText("Antwort 2"), "Nach dem Match");
  await user.click(dialog.getByRole("button", { name: "Antwort hinzufügen" }));
  await user.type(dialog.getByLabelText("Antwort 3"), "Eine Stunde vorher");
  expect(dialog.getByRole("button", { name: "Anlegen" })).toBeDisabled();
  await user.click(dialog.getByLabelText("Antwort 1 ist richtig"));
  await user.click(dialog.getByLabelText("Antwort 3 ist richtig"));
  await user.clear(dialog.getByLabelText("Punkte"));
  await user.type(dialog.getByLabelText("Punkte"), "3");
  await user.click(dialog.getByRole("button", { name: "Anlegen" }));
  await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(calls.find((c) => c.url === "/api/admin/judge-test/questions")?.body).toEqual({
    prompt: "Wann beginnt der Deck-Check?",
    options: ["60 Minuten vorher", "Nach dem Match", "Eine Stunde vorher"],
    correct: [0, 2],
    points: 3,
    active: true,
  });
});
