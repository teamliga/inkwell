import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import App from "../App";
import { featuredStream, type PublicStream, type PublicStreamer, type StreamerProfile } from "../api/streams";
import { renderWithProviders } from "../test/render";
import { fullSite, stubAPI } from "../test/stubAPI";

afterEach(() => vi.unstubAllGlobals());

const day = 86_400_000;

const demo: PublicStreamer = {
  id: 1,
  name: "Demo-Streamer",
  slug: "demo-streamer",
  photoUrl: "/media/streamers/demo-streamer",
  bio: "Streamt jeden Spieltag.",
  twitch: "https://twitch.tv/demo",
  youtube: null,
  instagram: null,
  twitterX: null,
  facebook: "javascript:alert(1)",
  streamUrl: null,
  streams: 3,
  ltdStreams: 2,
};

const quiet: PublicStreamer = { ...demo, id: 2, name: "Lu Licht", slug: "lu-licht", photoUrl: null, bio: null, twitch: null, facebook: null, streams: 1, ltdStreams: 0 };

function stream(id: number, over: Partial<PublicStream> = {}): PublicStream {
  return {
    id,
    matchId: id,
    streamDate: "2026-12-03",
    division: "1",
    spieltag: "7",
    teamAName: "Glimmer Gang",
    teamBName: "Mondlicht Mainz",
    pairing: "Glimmer Gang - Mondlicht Mainz",
    mainStreamer: "Demo-Streamer",
    coStreamer: null,
    channelType: "ltd1",
    streamUrl: "https://twitch.tv/ltd1",
    vodUrl: null,
    scheduledAt: new Date(Date.now() + 2 * day).toISOString(),
    isLive: false,
    hasResult: false,
    streamer: { slug: "demo-streamer", name: "Demo-Streamer" },
    teamA: { slug: "glimmer-gang", name: "Glimmer Gang" },
    teamB: { slug: "mondlicht-mainz", name: "Mondlicht Mainz" },
    ...over,
  };
}

const profile: StreamerProfile = {
  id: 1,
  name: "Demo-Streamer",
  slug: "demo-streamer",
  photoUrl: null,
  bio: "Streamt jeden Spieltag.",
  twitch: "https://twitch.tv/demo",
  youtube: "https://youtube.com/@demo",
  instagram: null,
  twitterX: null,
  facebook: null,
  streamUrl: null,
  stats: {
    streams: 3,
    ltdStreams: 2,
    matches: [
      { matchId: 101, date: "2026-11-01", teamA: "Glimmer Gang", teamB: "Lore Owls", teamASlug: "glimmer-gang", teamBSlug: "lore-owls", division: "1", spieltag: "6", channel: "ltd2", vodUrl: "https://twitch.tv/videos/1" },
    ],
  },
};

test("the streamer team lists public streamers with photo or monogram, links and counts", async () => {
  stubAPI({
    "/api/public/streamers": { streamers: [demo, quiet] },
    "/api/public/streams": {
      streams: [
        stream(127, { coStreamer: "Kim" }),
        stream(126, { isLive: true, scheduledAt: new Date(Date.now() - 3600_000).toISOString(), mainStreamer: null, streamer: null }),
        stream(101, { hasResult: true, scheduledAt: "2026-11-01T15:00:00Z", vodUrl: "https://twitch.tv/videos/1", pairing: "Glimmer Gang - Lore Owls" }),
      ],
    },
  });
  renderWithProviders(<App />, { route: "/streamer-team" });
  expect(await screen.findByRole("heading", { level: 1, name: "Streamer-Team" })).toBeInTheDocument();
  expect(document.title).toBe("Streamer-Team · Inkwell");
  const card = within((await screen.findByRole("link", { name: "Profil von Demo-Streamer" })).closest("article")!);
  expect(card.getByRole("link", { name: "Profil von Demo-Streamer" })).toHaveAttribute("href", "/streamer-team/demo-streamer");
  expect(card.getByText("3 Streams, davon 2 auf Liga-Kanälen")).toBeInTheDocument();
  expect(card.getByText("Streamt jeden Spieltag.")).toBeInTheDocument();
  expect(card.getByRole("link", { name: /Twitch/ })).toHaveAttribute("href", "https://twitch.tv/demo");
  expect(card.queryByRole("link", { name: /Facebook/ })).not.toBeInTheDocument();
  expect(document.querySelector('img[src="/media/streamers/demo-streamer"]')).not.toBeNull();
  expect(within(screen.getByRole("link", { name: "Profil von Lu Licht" }).closest("article")!).getByText("LL")).toBeInTheDocument();

  const next = within(await screen.findByRole("region", { name: "Demnächst live" }));
  const rows = next.getAllByRole("listitem");
  expect(rows).toHaveLength(2);
  expect(within(rows[0]).getByText("LIVE")).toBeInTheDocument();
  expect(within(rows[0]).getByRole("link", { name: /Jetzt zuschauen/ })).toHaveAttribute("href", "https://twitch.tv/ltd1");
  expect(within(rows[0]).queryByText(/^mit /)).not.toBeInTheDocument();
  expect(within(rows[1]).getByRole("link", { name: "mit Demo-Streamer und Kim" })).toHaveAttribute("href", "/streamer-team/demo-streamer");
  expect(within(rows[1]).getByRole("link", { name: /Auf Twitch/ })).toBeInTheDocument();
  expect(within(rows[1]).getByText(/Division 1 · Spieltag 7 · Liga-Kanal 1/)).toBeInTheDocument();
  const recent = within(screen.getByRole("region", { name: "Zuletzt gestreamt" }));
  expect(recent.getByRole("link", { name: "Glimmer Gang - Lore Owls" })).toHaveAttribute("href", "/match/101");
  expect(recent.getByRole("link", { name: /Aufzeichnung/ })).toHaveAttribute("href", "https://twitch.tv/videos/1");
});

test("the nav's league menu links the streamer team", async () => {
  stubAPI({ "/api/public/site": fullSite });
  const user = userEvent.setup();
  renderWithProviders(<App />);
  const nav = screen.getByRole("navigation", { name: "Hauptnavigation" });
  await user.click(within(nav).getByRole("button", { name: "Liga" }));
  expect(await within(nav).findByRole("link", { name: /^Streamer-Team/ })).toHaveAttribute("href", "/streamer-team");
});

test("a streamer's page shows the profile and the streamed matches", async () => {
  stubAPI({ "/api/public/streamers/demo-streamer": profile });
  renderWithProviders(<App />, { route: "/streamer-team/demo-streamer" });
  expect(await screen.findByRole("heading", { level: 1, name: "Demo-Streamer" })).toBeInTheDocument();
  expect(screen.getByText("Streamt jeden Spieltag.")).toBeInTheDocument();
  expect(screen.getByRole("link", { name: /YouTube/ })).toHaveAttribute("href", "https://youtube.com/@demo");
  const table = within(screen.getByRole("table"));
  const row = table.getAllByRole("row")[1];
  expect(within(row).getByText("01.11.2026")).toBeInTheDocument();
  expect(within(row).getByRole("link", { name: "Glimmer Gang – Lore Owls" })).toHaveAttribute("href", "/match/101");
  expect(within(row).getByText("Division 1 · Spieltag 6")).toBeInTheDocument();
  expect(within(row).getByText("Liga-Kanal 2")).toBeInTheDocument();
  expect(within(row).getByRole("link", { name: /Aufzeichnung/ })).toHaveAttribute("href", "https://twitch.tv/videos/1");
  expect(screen.getByRole("link", { name: /Zum Streamer-Team/ })).toHaveAttribute("href", "/streamer-team");
});

test("an unknown streamer gets a not-found page", async () => {
  stubAPI({});
  renderWithProviders(<App />, { route: "/streamer-team/niemand" });
  expect(await screen.findByRole("heading", { level: 1, name: "Diesen Streamer gibt es hier nicht." })).toBeInTheDocument();
});

test("a stream of a duel waiting for its confirmation stays listed, not as live", async () => {
  const played = stream(126, { inReview: true, scheduledAt: new Date(Date.now() - 3 * 3600_000).toISOString() });
  stubAPI({ "/api/public/streamers": { streamers: [demo] }, "/api/public/streams": { streams: [played] } });
  renderWithProviders(<App />, { route: "/streamer-team" });
  const next = within(await screen.findByRole("region", { name: "Demnächst live" }));
  expect(next.getByText("Bestätigung ausstehend")).toBeInTheDocument();
  expect(next.queryByText("LIVE")).not.toBeInTheDocument();
  expect(featuredStream([played])).toBeUndefined();
});
