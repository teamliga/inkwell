import { Suspense } from "react";
import { Route, Routes, useLocation } from "react-router";
import Deck from "./routes/Deck";
import Decklisten from "./routes/Decklisten";
import ContentPage from "./routes/ContentPage";
import Home from "./routes/Home";
import Kalender from "./routes/Kalender";
import Konto from "./routes/Konto";
import Login from "./routes/Login";
import Match from "./routes/Match";
import News from "./routes/News";
import NewsPost from "./routes/NewsPost";
import NotFound from "./routes/NotFound";
import { SetChampsOnly } from "./shell/SetChampsOnly";
import OldLink from "./routes/OldLink";
import PasswordReset from "./routes/PasswordReset";
import Player from "./routes/Player";
import Players from "./routes/Players";
import Ranking from "./routes/Ranking";
import Rueckblick from "./routes/Rueckblick";
import ManagerSignup from "./routes/ManagerSignup";
import Signup from "./routes/Signup";
import Statistik from "./routes/Statistik";
import StreamerProfile from "./routes/StreamerProfile";
import StreamerTeam from "./routes/StreamerTeam";
import Tabelle from "./routes/Tabelle";
import Team from "./routes/Team";
import Teamuebersicht from "./routes/Teamuebersicht";
import { pageSlugs } from "./shell/nav";
import { Shell } from "./shell/Shell";
import { lazyRoute } from "./lib/lazyRoute";
import { usePageViews } from "./lib/pageViews";
import { ErrorBoundary, RouteProgress } from "./ui";

// Each dashboard is its own chunk: visitors never load them.
const AdminLayout = lazyRoute(() => import("./routes/admin/AdminLayout"));
const AdminOverview = lazyRoute(() => import("./routes/admin/Overview"));
const AdminAccounts = lazyRoute(() => import("./routes/admin/Accounts"));
const AdminActivity = lazyRoute(() => import("./routes/admin/Activity"));
const AdminSeasons = lazyRoute(() => import("./routes/admin/Seasons"));
const AdminMatchdays = lazyRoute(() => import("./routes/admin/Matchdays"));
const AdminTeams = lazyRoute(() => import("./routes/admin/Teams"));
const AdminPlayers = lazyRoute(() => import("./routes/admin/Players"));
const AdminSchedule = lazyRoute(() => import("./routes/admin/Schedule"));
const AdminResults = lazyRoute(() => import("./routes/admin/Results"));
const AdminPlayoffs = lazyRoute(() => import("./routes/admin/Playoffs"));
const AdminTransition = lazyRoute(() => import("./routes/admin/Transition"));
const AdminDuelConfirmations = lazyRoute(() => import("./routes/admin/DuelConfirmations"));
const AdminDachRosters = lazyRoute(() => import("./routes/admin/DachRosters"));
const AdminWarnings = lazyRoute(() => import("./routes/admin/Warnings"));
const AdminPages = lazyRoute(() => import("./routes/admin/Pages"));
const AdminNews = lazyRoute(() => import("./routes/admin/NewsAdmin"));
const AdminAnalytics = lazyRoute(() => import("./routes/admin/Analytics"));
const AdminJobs = lazyRoute(() => import("./routes/admin/Jobs"));
const AdminIntegrations = lazyRoute(() => import("./routes/admin/Integrations"));
const AdminInbox = lazyRoute(() => import("./routes/admin/Inbox"));
const AdminSurveys = lazyRoute(() => import("./routes/admin/Surveys"));
const AdminBilling = lazyRoute(() => import("./routes/admin/Billing"));
const AdminJudges = lazyRoute(() => import("./routes/admin/Judges"));
const AdminJudgeTest = lazyRoute(() => import("./routes/admin/JudgeTest"));
const AdminStreamers = lazyRoute(() => import("./routes/admin/Streamers"));
const AdminSetChamps = lazyRoute(() => import("./routes/admin/SetChamps"));
const AdminContests = lazyRoute(() => import("./routes/admin/Contests"));
const AdminSponsors = lazyRoute(() => import("./routes/admin/Sponsors"));
const AdminRecruit = lazyRoute(() => import("./routes/admin/Recruit"));
const AdminCalendarEntries = lazyRoute(() => import("./routes/admin/CalendarEntries"));
const AdminQuali = lazyRoute(() => import("./routes/admin/Qualifikation"));

const ManagerLayout = lazyRoute(() => import("./routes/manager/ManagerLayout"));
const ManagerOverview = lazyRoute(() => import("./routes/manager/Overview"));
const ManagerProfile = lazyRoute(() => import("./routes/manager/Profile"));
const ManagerRoster = lazyRoute(() => import("./routes/manager/Roster"));
const ManagerDecks = lazyRoute(() => import("./routes/manager/Decks"));
const ManagerDeckMatch = lazyRoute(() => import("./routes/manager/DeckMatch"));
const ManagerSchedule = lazyRoute(() => import("./routes/manager/Schedule"));
const ManagerScheduleMatch = lazyRoute(() => import("./routes/manager/ScheduleMatch"));
const ManagerSurveys = lazyRoute(() => import("./routes/manager/Surveys"));
const ManagerBilling = lazyRoute(() => import("./routes/manager/Billing"));
const ManagerShipping = lazyRoute(() => import("./routes/manager/Shipping"));
const ManagerQuali = lazyRoute(() => import("./routes/manager/Quali"));
const Stellvertretung = lazyRoute(() => import("./routes/Stellvertretung"));
const StellvertretungStart = lazyRoute(() => import("./routes/Stellvertretung").then((m) => ({ default: m.StellvertretungStart })));
const StellvertretungDeckMatch = lazyRoute(() => import("./routes/Stellvertretung").then((m) => ({ default: m.StellvertretungDeckMatch })));

const Demo = lazyRoute(() => import("./routes/Demo"));
const Qualifikation = lazyRoute(() => import("./routes/Qualifikation"));
const QualiAnmelden = lazyRoute(() => import("./routes/QualiAnmelden"));
const QualiTurnier = lazyRoute(() => import("./routes/QualiTurnier"));
const QualiDecklisten = lazyRoute(() => import("./routes/QualiDecklisten"));
const QualiTeam = lazyRoute(() => import("./routes/QualiTeam"));

const JudgeLayout = lazyRoute(() => import("./routes/judge/JudgeLayout"));
const JudgeOverview = lazyRoute(() => import("./routes/judge/Overview"));
const JudgeMatches = lazyRoute(() => import("./routes/judge/Matches"));
const JudgeSlots = lazyRoute(() => import("./routes/judge/Slots"));
const JudgeWarnings = lazyRoute(() => import("./routes/judge/Warnings"));
const JudgeKit = lazyRoute(() => import("./routes/judge/Kit"));
const JudgeTest = lazyRoute(() => import("./routes/JudgeTest"));
const Caster = lazyRoute(() => import("./routes/Caster"));
const Overlay = lazyRoute(() => import("./routes/overlay/Overlay"));

const SetChampsOverview = lazyRoute(() => import("./routes/setchamps/Overview"));
const SetChampsResults = lazyRoute(() => import("./routes/setchamps/Results"));
const SetChampsRanking = lazyRoute(() => import("./routes/setchamps/Ranking"));
const Contests = lazyRoute(() => import("./routes/contests/Contests"));
const Contest = lazyRoute(() => import("./routes/contests/Contest"));
const ContestShipping = lazyRoute(() => import("./routes/contests/Shipping"));
const Sponsors = lazyRoute(() => import("./routes/sponsors/Sponsors"));
const Sponsor = lazyRoute(() => import("./routes/sponsors/Sponsor"));
const Recruit = lazyRoute(() => import("./routes/Recruit"));

const StreamerLayout = lazyRoute(() => import("./routes/streamer/StreamerLayout"));
const StreamerOverview = lazyRoute(() => import("./routes/streamer/Overview"));
const StreamerMatches = lazyRoute(() => import("./routes/streamer/Matches"));
const StreamerSlots = lazyRoute(() => import("./routes/streamer/Slots"));
const StreamerOwnProfile = lazyRoute(() => import("./routes/streamer/Profile"));
const StreamerOverlay = lazyRoute(() => import("./routes/streamer/Overlay"));
const StreamerCompensation = lazyRoute(() => import("./routes/streamer/Compensation"));
const StreamerKit = lazyRoute(() => import("./routes/streamer/Kit"));
const StreamerBriefing = lazyRoute(() => import("./routes/streamer/Briefing"));

const showKit = import.meta.env.DEV || import.meta.env.VITE_KIT === "1";
const Kit = showKit ? lazyRoute(() => import("./routes/Kit")) : null;

export default function App() {
  const { pathname } = useLocation();
  usePageViews();
  // Overlays sit over a stream in OBS, so they come without the site around them.
  if (pathname.startsWith("/overlay/")) {
    return (
      <Suspense>
        <Routes>
          <Route path="/overlay/:kind" element={<Overlay />} />
        </Routes>
      </Suspense>
    );
  }
  return (
    <Shell>
      <RouteProgress />
      <ErrorBoundary key={pathname}>
        <Suspense>
          <Routes>
            <Route path="/" element={<Home />} />
            <Route path="/home" element={<Home />} />
            <Route path="/demo" element={<Demo />} />
            <Route path="/tabelle" element={<Tabelle />} />
            <Route path="/kalender" element={<Kalender />} />
            <Route path="/match/:id" element={<Match />} />
            <Route path="/teamuebersicht" element={<Teamuebersicht />} />
            <Route path="/team/:slug" element={<Team />} />
            <Route path="/players" element={<Players />} />
            <Route path="/player/:slug" element={<Player />} />
            <Route path="/decklisten" element={<Decklisten />} />
            <Route path="/deck/:id" element={<Deck />} />
            <Route path="/statistik" element={<Statistik />} />
            <Route path="/ranking" element={<Ranking />} />
            <Route path="/news" element={<News />} />
            <Route path="/news/:slug" element={<NewsPost />} />
            <Route path="/rueckblick" element={<Rueckblick />} />
            <Route path="/streamer-team" element={<StreamerTeam />} />
            <Route path="/streamer-team/:slug" element={<StreamerProfile />} />
            <Route element={<SetChampsOnly />}>
              <Route path="/set-champs" element={<SetChampsOverview />} />
              <Route path="/set-champs/ergebnisse" element={<SetChampsResults />} />
              <Route path="/set-champs/rangliste" element={<SetChampsRanking />} />
            </Route>
            <Route path="/gewinnspiel" element={<Contests />} />
            <Route path="/gewinnspiel/versand" element={<ContestShipping />} />
            <Route path="/gewinnspiel/:slug" element={<Contest />} />
            <Route path="/sponsoren" element={<Sponsors />} />
            <Route path="/sponsoren/:slug" element={<Sponsor />} />
            <Route path="/r" element={<Recruit />} />
            <Route path="/qualifikation" element={<Qualifikation />} />
            <Route path="/qualifikation/anmelden" element={<QualiAnmelden />} />
            <Route path="/quali-turnier" element={<QualiTurnier />} />
            <Route path="/quali-turnier/decklisten" element={<QualiDecklisten />} />
            <Route path="/quali-turnier/team/:name" element={<QualiTeam />} />
            <Route path="/login" element={<Login />} />
            <Route path="/konto" element={<Konto />} />
            <Route path="/stellvertretung" element={<Stellvertretung />}>
              <Route index element={<StellvertretungStart />} />
              <Route path="decks/:id" element={<StellvertretungDeckMatch />} />
            </Route>
            <Route path="/alter-link/:kind" element={<OldLink />} />
            <Route path="/passwort-reset" element={<PasswordReset />} />
            <Route path="/account-signup" element={<Signup />} />
            <Route path="/manager-signup" element={<ManagerSignup />} />
            <Route path="/manager" element={<ManagerLayout />}>
              <Route index element={<ManagerOverview />} />
              <Route path="profil" element={<ManagerProfile />} />
              <Route path="kader" element={<ManagerRoster />} />
              <Route path="decks" element={<ManagerDecks />} />
              <Route path="decks/:id" element={<ManagerDeckMatch />} />
              <Route path="termine" element={<ManagerSchedule />} />
              <Route path="termine/:id" element={<ManagerScheduleMatch />} />
              <Route path="umfragen" element={<ManagerSurveys />} />
              <Route path="beitrag" element={<ManagerBilling />} />
              <Route path="versand" element={<ManagerShipping />} />
              <Route path="quali" element={<ManagerQuali />} />
            </Route>
            <Route path="/judge" element={<JudgeLayout />}>
              <Route index element={<JudgeOverview />} />
              <Route path="matches" element={<JudgeMatches />} />
              <Route path="verfuegbarkeit" element={<JudgeSlots />} />
              <Route path="verwarnungen" element={<JudgeWarnings />} />
              <Route path="versand" element={<JudgeKit />} />
            </Route>
            <Route path="/judge-test" element={<JudgeTest />} />
            <Route path="/streamer" element={<StreamerLayout />}>
              <Route index element={<StreamerOverview />} />
              <Route path="matches" element={<StreamerMatches />} />
              <Route path="verfuegbarkeit" element={<StreamerSlots />} />
              <Route path="profil" element={<StreamerOwnProfile />} />
              <Route path="overlay" element={<StreamerOverlay />} />
              <Route path="verguetung" element={<StreamerCompensation />} />
              <Route path="versand" element={<StreamerKit />} />
              <Route path="briefing/:matchId" element={<StreamerBriefing />} />
            </Route>
            <Route path="/caster" element={<Caster />} />
            <Route path="/admin" element={<AdminLayout />}>
              <Route index element={<AdminOverview />} />
              <Route path="konten" element={<AdminAccounts />} />
              <Route path="saisons" element={<AdminSeasons />} />
              <Route path="spieltage" element={<AdminMatchdays />} />
              <Route path="teams" element={<AdminTeams />} />
              <Route path="spieler" element={<AdminPlayers />} />
              <Route path="aktivitaet" element={<AdminActivity />} />
              <Route path="spielplan" element={<AdminSchedule />} />
              <Route path="ergebnisse" element={<AdminResults />} />
              <Route path="ergebnisse/:id" element={<AdminResults />} />
              <Route path="playoffs" element={<AdminPlayoffs />} />
              <Route path="uebergang" element={<AdminTransition />} />
              <Route path="admin-bestaetigungen" element={<AdminDuelConfirmations />} />
              <Route path="kader" element={<AdminDachRosters />} />
              <Route path="verwarnungen" element={<AdminWarnings />} />
              <Route path="seiten" element={<AdminPages />} />
              <Route path="news" element={<AdminNews />} />
              <Route path="analyse" element={<AdminAnalytics />} />
              <Route path="jobs" element={<AdminJobs />} />
              <Route path="integrationen" element={<AdminIntegrations />} />
              <Route path="postfach" element={<AdminInbox />} />
              <Route path="umfragen" element={<AdminSurveys />} />
              <Route path="beitraege" element={<AdminBilling />} />
              <Route path="judges" element={<AdminJudges />} />
              <Route path="judge-test" element={<AdminJudgeTest />} />
              <Route path="streamer" element={<AdminStreamers />} />
              <Route path="set-champs" element={<AdminSetChamps />} />
              <Route path="gewinnspiele" element={<AdminContests />} />
              <Route path="sponsoren" element={<AdminSponsors />} />
              <Route path="rekrutierung" element={<AdminRecruit />} />
              <Route path="kalender" element={<AdminCalendarEntries />} />
              <Route path="qualifikation" element={<AdminQuali />} />
            </Route>
            {pageSlugs.map((slug) => (
              <Route key={slug} path={`/${slug}`} element={<ContentPage key={slug} slug={slug} />} />
            ))}
            {Kit && <Route path="/_kit" element={<Kit />} />}
            <Route path="*" element={<NotFound />} />
          </Routes>
        </Suspense>
      </ErrorBoundary>
    </Shell>
  );
}
