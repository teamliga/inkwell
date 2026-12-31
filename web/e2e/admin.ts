import type { Page } from "@playwright/test";
import { de } from "../src/i18n/de";

// testdata/demo/003_admin.sql
export const demoAdmin = { email: "admin@example.org", password: "inkwell-demo-admin" };

export const adminState = "e2e/.auth/admin.json";

export const adminPages = [
  { path: "/admin", title: de.admin.sections.overview },
  { path: "/admin/saisons", title: de.admin.sections.seasons },
  { path: "/admin/spieltage", title: de.admin.sections.matchdays },
  { path: "/admin/teams", title: de.admin.sections.teams },
  { path: "/admin/spieler", title: de.admin.sections.players },
  { path: "/admin/konten", title: de.admin.sections.accounts },
  { path: "/admin/aktivitaet", title: de.admin.sections.activity },
  { path: "/admin/spielplan", title: de.admin.sections.schedule },
  { path: "/admin/ergebnisse", title: de.admin.sections.results },
  { path: "/admin/ergebnisse/105", title: de.admin.sections.results },
  { path: "/admin/playoffs", title: de.admin.sections.playoffs },
  { path: "/admin/verwarnungen", title: de.admin.sections.warnings },
  { path: "/admin/seiten", title: de.admin.sections.pages },
  { path: "/admin/news", title: de.admin.sections.newsAdmin },
  { path: "/admin/postfach", title: de.admin.sections.inbox },
  { path: "/admin/analyse", title: de.admin.sections.analytics },
  { path: "/admin/jobs", title: de.admin.sections.jobs },
  { path: "/admin/integrationen", title: de.admin.sections.integrations },
  { path: "/admin/umfragen", title: de.admin.sections.surveys },
  { path: "/admin/beitraege", title: de.admin.sections.billing },
  { path: "/admin/judges", title: de.admin.sections.judges },
  { path: "/admin/judge-test", title: de.admin.sections.judgeTest },
  { path: "/admin/streamer", title: de.admin.sections.streamer },
  { path: "/admin/streamer?ansicht=streams", title: de.admin.sections.streamer },
  { path: "/admin/set-champs", title: de.admin.sections.setChamps },
  { path: "/admin/gewinnspiele", title: de.admin.sections.contests },
  { path: "/admin/gewinnspiele?id=2", title: de.admin.sections.contests },
  { path: "/admin/sponsoren", title: de.admin.sections.sponsors },
  { path: "/admin/rekrutierung", title: de.admin.sections.recruit },
  { path: "/admin/kalender", title: de.admin.sections.calendarEntries },
  { path: "/admin/qualifikation", title: de.admin.sections.quali },
];

// testdata/demo: linked to one team of the current season, "rules" ticked.
export const demoManager = { email: "manager@example.org", password: "inkwell-demo-manager" };

export const managerState = "e2e/.auth/manager.json";

export const managerPages = [
  { path: "/manager", title: de.manager.sections.overview },
  { path: "/manager/profil", title: de.manager.sections.profile },
  { path: "/manager/kader", title: de.manager.sections.roster },
  { path: "/manager/decks", title: de.manager.sections.decks },
  { path: "/manager/decks/132", title: de.manager.sections.decks },
  { path: "/manager/termine", title: de.manager.sections.schedule },
  { path: "/manager/termine/132", title: de.manager.sections.schedule },
  { path: "/manager/umfragen", title: de.manager.sections.surveys },
  { path: "/manager/beitrag", title: de.manager.sections.billing },
  { path: "/manager/versand", title: de.manager.sections.shipping },
];

// testdata/demo/008_draft.sql: the judge of match 126, and the manager of its team B.
export const demoJudge = { email: "judge@example.org", password: "inkwell-demo-judge" };

export const judgeState = "e2e/.auth/judge.json";

export const judgePages = [
  { path: "/judge", title: de.judge.sections.overview },
  { path: "/judge/matches", title: de.judge.sections.matches },
  { path: "/judge/verfuegbarkeit", title: de.judge.sections.slots },
  { path: "/judge/verwarnungen", title: de.judge.sections.warnings },
  { path: "/judge/versand", title: de.judge.sections.kit },
];

// testdata/demo: the unsubmitted test link for "Demo Kandidat".
export const demoJudgeTest = "/judge-test#inkwell-demo-judge-test";

// testdata/demo: the caster link and overlay secret for Demo-Streamer's claimed match.
export const demoCaster = "/caster#inkwell-demo-caster";

export const demoOverlays = (["scoreboard", "decks", "lore"] as const).map((kind) => ({
  name: `overlay-${kind}`,
  path: `/overlay/${kind}#inkwell-demo-overlay`,
}));

// An overlay polls and may hold the room's stream open, so the network never
// goes idle; it is ready once the overlay and its room have answered.
export async function openOverlay(page: Page, path: string) {
  const overlay = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/overlay" && r.ok());
  const room = page.waitForResponse((r) => /^\/api\/room\/\d+$/.test(new URL(r.url()).pathname));
  const response = await page.goto(path);
  await overlay;
  await room;
  return response;
}

export const streamerTeamPages = [
  { path: "/streamer-team", title: de.streams.team.title },
  { path: "/streamer-team/demo-streamer", title: "Demo-Streamer" },
  { path: demoCaster, title: de.caster.title },
];

// testdata/demo/014_extras.sql: the open contest and the recruit link for judges.
export const demoRecruit = "/r#inkwell-demo-recruit";

export const extrasPages = [
  { path: "/set-champs", title: de.setChamps.title },
  { path: "/set-champs/ergebnisse", title: de.setChamps.resultsTitle },
  { path: "/set-champs/rangliste", title: de.setChamps.rankingTitle },
  { path: "/gewinnspiel", title: de.contests.title },
  { path: "/gewinnspiel/winterlos", title: "Winterlos" },
  { path: "/sponsoren", title: de.sponsors.title },
  { path: "/sponsoren/spielwiese-tintenhafen", title: "Spielwiese Tintenhafen" },
  { path: demoRecruit, title: de.recruit.titles.judge },
];

export const demoManager2 = { email: "manager2@example.org", password: "inkwell-demo-manager2" };

export const manager2State = "e2e/.auth/manager2.json";

// testdata/demo/010_streamers.sql: a public profile with a claimed match (127) and a past one with stats.
export const demoStreamer = { email: "streamer@example.org", password: "inkwell-demo-streamer" };

export const streamerState = "e2e/.auth/streamer.json";

export const streamerPages = [
  { path: "/streamer", title: de.streamer.sections.overview },
  { path: "/streamer/matches", title: de.streamer.sections.matches },
  { path: "/streamer/verfuegbarkeit", title: de.streamer.sections.slots },
  { path: "/streamer/overlay", title: de.streamer.sections.overlay },
  { path: "/streamer/profil", title: de.streamer.sections.profile },
  { path: "/streamer/verguetung", title: de.streamer.sections.compensation },
  { path: "/streamer/versand", title: de.streamer.sections.kit },
  { path: "/streamer/briefing/127", title: de.streamer.sections.overview },
];

// testdata/demo/012_tournaments.sql: the qualifier and one of its teams.
export const qualiPages = [
  { path: "/qualifikation", title: de.quali.info.title },
  { path: "/qualifikation/anmelden", title: de.quali.register.title },
  { path: "/quali-turnier", title: "Qualifikation Saison 3" },
  { path: "/quali-turnier/decklisten", title: de.quali.decks.title },
  { path: "/quali-turnier/team/Wolkenschmiede%20W%C3%BCrzburg", title: "Wolkenschmiede Würzburg" },
];
