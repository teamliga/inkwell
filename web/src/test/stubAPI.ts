import { vi } from "vitest";

// stubAPI answers fetches by exact URL and 404s anything else, like the API does.
export function stubAPI(routes: Record<string, unknown>) {
  const fetch = vi.fn(async (url: string) => {
    const body = routes[url];
    if (body === undefined) return Response.json({ error: { code: "not_found", message: "Gibt es nicht" } }, { status: 404 });
    return Response.json(body);
  });
  vi.stubGlobal("fetch", fetch);
  return fetch;
}

// fullSite is /api/public/site with every optional area and page filled,
// for tests that look at the whole navigation.
export const fullSite = {
  pages: ["regelwerk", "mitmachen", "ueber-uns", "partner", "mediakit", "impressum", "datenschutz", "sponsoren"],
  areas: { sponsors: true, contests: true, setChamps: true, streamerTeam: true, qualifier: true },
  features: { setChamps: true },
};
