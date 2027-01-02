import { screen, within } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import type { PublicStream } from "../api/streams";
import { renderWithProviders } from "../test/render";
import { stubAPI } from "../test/stubAPI";
import Home from "./Home";

afterEach(() => vi.unstubAllGlobals());

const day = 86_400_000;
const inDays = (n: number) => new Date(Date.now() + n * day).toISOString();

function stream(id: number, over: Partial<PublicStream> = {}): PublicStream {
  return {
    id,
    matchId: id,
    streamDate: null,
    division: "1",
    spieltag: "7",
    teamAName: "Glimmer Gang",
    teamBName: "Mondlicht Mainz",
    pairing: `Glimmer Gang - Mondlicht Mainz ${id}`,
    mainStreamer: "Demo-Streamer",
    coStreamer: null,
    channelType: "ltd1",
    streamUrl: `https://twitch.tv/ltd${id}`,
    vodUrl: null,
    scheduledAt: inDays(3),
    isLive: false,
    hasResult: false,
    streamer: { slug: "demo-streamer", name: "Demo-Streamer" },
    teamA: { slug: "glimmer-gang", name: "Glimmer Gang" },
    teamB: { slug: "mondlicht-mainz", name: "Mondlicht Mainz" },
    ...over,
  };
}

const featured = () => screen.findByRole("region", { name: /Nächster Stream|LIVE/ });

test("a live stream is featured with links to the stream and the match", async () => {
  stubAPI({ "/api/public/streams": { streams: [stream(130, { scheduledAt: inDays(1) }), stream(127, { isLive: true, scheduledAt: inDays(-0.05) })] } });
  renderWithProviders(<Home />);
  const card = within(await featured());
  expect(card.getByText("LIVE")).toBeInTheDocument();
  expect(card.getByText("Glimmer Gang - Mondlicht Mainz 127")).toBeInTheDocument();
  expect(card.getByText("Gestreamt von Demo-Streamer")).toBeInTheDocument();
  expect(card.getByRole("link", { name: /Zum Stream/ })).toHaveAttribute("href", "https://twitch.tv/ltd127");
  expect(card.getByRole("link", { name: "Zum Match" })).toHaveAttribute("href", "/match/127");
  expect(document.querySelector("iframe")).toBeNull();
});

test("a stream of a hidden profile names nobody", async () => {
  stubAPI({ "/api/public/streams": { streams: [stream(127, { isLive: true, mainStreamer: null, streamer: null })] } });
  renderWithProviders(<Home />);
  const card = within(await featured());
  expect(card.getByRole("link", { name: /Zum Stream/ })).toBeInTheDocument();
  expect(card.queryByText(/Gestreamt von/)).not.toBeInTheDocument();
});

test("otherwise the next stream within a week is featured", async () => {
  stubAPI({
    "/api/public/streams": {
      streams: [stream(140, { scheduledAt: inDays(5) }), stream(135, { scheduledAt: inDays(2) }), stream(101, { hasResult: true, scheduledAt: inDays(-3) })],
    },
  });
  renderWithProviders(<Home />);
  const card = within(await featured());
  expect(card.getByText("Nächster Stream")).toBeInTheDocument();
  expect(card.getByText("Glimmer Gang - Mondlicht Mainz 135")).toBeInTheDocument();
});

test("no live stream and none within a week shows no card", async () => {
  const fetch = stubAPI({ "/api/public/streams": { streams: [stream(150, { scheduledAt: inDays(8) }), stream(101, { hasResult: true, scheduledAt: inDays(-3) })] } });
  renderWithProviders(<Home />);
  await vi.waitFor(() => expect(fetch.mock.calls.some(([url]) => url === "/api/public/streams")).toBe(true));
  await new Promise((r) => setTimeout(r, 0));
  expect(screen.queryByText("Nächster Stream")).not.toBeInTheDocument();
  expect(screen.queryByRole("link", { name: /Zum Stream/ })).not.toBeInTheDocument();
});
