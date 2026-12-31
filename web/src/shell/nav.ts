import { de } from "../i18n/de";

const t = de.nav;
const c = de.community.menu;

// An item with an area shows only once that area has content (the API's
// /api/public/site), an item with a page once that page has a text.
export type Area = "sponsors" | "contests" | "setChamps" | "community" | "streamerTeam" | "qualifier" | "demo";
export type NavItem = { to: string; label: string; description: string; area?: Area; page?: PageSlug };
export type NavColumn = { label?: string; items: NavItem[] };

// A section is either a mega-menu (columns) or a direct link (to). Detail
// routes under `detail` count as the section's pages too.
export type NavSection = {
  id: string;
  label: string;
  to?: string;
  columns?: NavColumn[];
  detail?: string[];
};

export const sections: NavSection[] = [
  {
    id: "league",
    label: t.sections.league,
    detail: ["/team", "/player", "/match"],
    columns: [
      {
        label: t.columns.competition,
        items: [
          { to: "/tabelle", label: t.table, description: t.descriptions.table },
          { to: "/kalender", label: t.calendar, description: t.descriptions.calendar },
          { to: "/rueckblick", label: t.recap, description: t.descriptions.recap },
        ],
      },
      {
        label: t.columns.people,
        items: [
          { to: "/teamuebersicht", label: t.teams, description: t.descriptions.teams },
          { to: "/players", label: t.players, description: t.descriptions.players },
          { to: "/streamer-team", label: t.streamerTeam, description: t.descriptions.streamerTeam, area: "streamerTeam" },
        ],
      },
      {
        label: t.columns.takePart,
        items: [
          { to: "/regelwerk", label: t.rules, description: t.descriptions.rules, page: "regelwerk" },
          { to: "/mitmachen", label: t.join, description: t.descriptions.join },
          { to: "/gewinnspiel", label: t.contests, description: t.descriptions.contests, area: "contests" },
        ],
      },
    ],
  },
  {
    id: "decks",
    label: t.sections.decks,
    detail: ["/deck"],
    columns: [
      {
        items: [
          { to: "/decklisten", label: t.decks, description: t.descriptions.decks },
          { to: "/statistik", label: t.stats, description: t.descriptions.stats },
          { to: "/ranking", label: t.ranking, description: t.descriptions.ranking },
        ],
      },
    ],
  },
  {
    id: "tournaments",
    label: t.sections.tournaments,
    columns: [
      {
        items: [
          { to: "/set-champs", label: t.setChamps, description: t.descriptions.setChamps, area: "setChamps" },
          { to: "/set-champs/ergebnisse", label: t.setChampsResults, description: t.descriptions.setChampsResults, area: "setChamps" },
          { to: "/set-champs/rangliste", label: t.setChampsRanking, description: t.descriptions.setChampsRanking, area: "setChamps" },
        ],
      },
      {
        label: t.columns.qualifier,
        items: [
          { to: "/qualifikation", label: t.qualifier, description: t.descriptions.qualifier, area: "qualifier" },
          { to: "/quali-turnier", label: t.qualifierLive, description: t.descriptions.qualifierLive, area: "qualifier" },
        ],
      },
    ],
  },
  {
    id: "community",
    label: c.section,
    columns: [
      {
        items: [
          { to: "/community", label: c.hub, description: c.descriptions.hub, area: "community" },
          { to: "/community/termine", label: c.events, description: c.descriptions.events, area: "community" },
          { to: "/community/statistik", label: c.stats, description: c.descriptions.stats, area: "community" },
          { to: "/community/stores", label: c.stores, description: c.descriptions.stores, area: "community" },
        ],
      },
    ],
  },
  { id: "news", label: t.sections.news, to: "/news" },
];

export const sectionItems = (s: NavSection) => s.columns?.flatMap((c) => c.items) ?? [];

const under = (pathname: string, prefix: string) => pathname === prefix || pathname.startsWith(`${prefix}/`);

export function sectionFor(pathname: string): NavSection | undefined {
  return sections.find(
    (s) =>
      (s.to && under(pathname, s.to)) ||
      sectionItems(s).some((i) => under(pathname, i.to)) ||
      s.detail?.some((d) => pathname.startsWith(`${d}/`)),
  );
}

// The static pages, in the footer. Their slugs are the API's page slugs.
export const pageSlugs = ["regelwerk", "mitmachen", "ueber-uns", "partner", "mediakit", "impressum", "datenschutz"] as const;
export type PageSlug = (typeof pageSlugs)[number];

// What the API says has content (/api/public/site); undefined while it loads,
// when only the league's own pages show.
export type SiteContent = {
  pages: string[];
  areas: Partial<Record<Area, boolean>>;
  demoLogins?: DemoLogin[];
};

export type DemoLogin = { name: string; email: string; password: string; group?: string; team?: string };

// Pages that carry more than their text: Mitmachen has the contact form.
const alwaysShown: readonly PageSlug[] = ["mitmachen"];

export const pageShown = (slug: PageSlug, site?: SiteContent) => alwaysShown.includes(slug) || !!site?.pages?.includes(slug);

export function itemShown(i: NavItem, site?: SiteContent) {
  if (i.area) return !!site?.areas?.[i.area];
  if (i.page) return pageShown(i.page, site);
  return true;
}

// visibleSections are the sections with what has content; a menu left
// without any item goes, so an empty league shows no empty tournaments menu.
export function visibleSections(site?: SiteContent): NavSection[] {
  return sections.flatMap((s) => {
    if (!s.columns) return [s];
    const columns = s.columns.map((c) => ({ ...c, items: c.items.filter((i) => itemShown(i, site)) })).filter((c) => c.items.length > 0);
    return columns.length > 0 ? [{ ...s, columns }] : [];
  });
}

export type InfoLink = { to: string; label: string };

// infoLinks are the info pages outside the menus, for the phone sheet and ⌘K:
// the content pages with a text, and Sponsoren once there are sponsors.
export function infoLinks(site: SiteContent | undefined, titles: Record<PageSlug, string>, sponsors: string): InfoLink[] {
  const inMenus = new Set(sections.flatMap((s) => sectionItems(s).map((i) => i.to)));
  const out = pageSlugs.filter((slug) => !inMenus.has(`/${slug}`) && pageShown(slug, site)).map((slug) => ({ to: `/${slug}`, label: titles[slug] }));
  if (site?.areas?.sponsors) out.push({ to: "/sponsoren", label: sponsors });
  return out;
}
