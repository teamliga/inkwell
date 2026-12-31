import { Navigate, useLocation, useMatch } from "react-router";
import { useMe } from "../../api/auth";
import { useSite } from "../../api/content";
import { DashboardLayout, type Section, type SectionGroup } from "../../features/DashboardLayout";
import { de } from "../../i18n/de";
import { adminDuelConfirmations } from "../../i18n/de/adminDuelConfirmations";
import { useTitle } from "../../lib/useTitle";
import NotFound from "../NotFound";
import { EmptyState, Skeleton } from "../../ui";

const t = de.admin;

const overview: Section = { to: "/admin", label: t.sections.overview };
const setChampsGroup: SectionGroup = {
  label: t.sectionGroups.tournaments,
  sections: [{ to: "/admin/set-champs", label: t.sections.setChamps }],
};
const groups: SectionGroup[] = [
  {
    label: t.sectionGroups.league,
    sections: [
      { to: "/admin/saisons", label: t.sections.seasons },
      { to: "/admin/spieltage", label: t.sections.matchdays },
      { to: "/admin/kalender", label: t.sections.calendarEntries },
      { to: "/admin/teams", label: t.sections.teams },
      { to: "/admin/spieler", label: t.sections.players },
      { to: "/admin/umfragen", label: t.sections.surveys },
      { to: "/admin/beitraege", label: t.sections.billing },
    ],
  },
  {
    label: t.sectionGroups.play,
    sections: [
      { to: "/admin/spielplan", label: t.sections.schedule },
      { to: "/admin/ergebnisse", label: t.sections.results },
      { to: "/admin/playoffs", label: t.sections.playoffs },
      { to: "/admin/qualifikation", label: t.sections.quali },
      { to: "/admin/uebergang", label: t.transition.section },
      { to: "/admin/admin-bestaetigungen", label: adminDuelConfirmations.section },
      { to: "/admin/kader", label: t.dachRosters.section },
      { to: "/admin/verwarnungen", label: t.sections.warnings },
    ],
  },
  setChampsGroup,
  {
    label: t.sectionGroups.staff,
    sections: [
      { to: "/admin/judges", label: t.sections.judges },
      { to: "/admin/judge-test", label: t.sections.judgeTest },
      { to: "/admin/streamer", label: t.sections.streamer },
      { to: "/admin/rekrutierung", label: t.sections.recruit },
    ],
  },
  {
    label: t.sectionGroups.content,
    sections: [
      { to: "/admin/seiten", label: t.sections.pages },
      { to: "/admin/news", label: t.sections.newsAdmin },
      { to: "/admin/gewinnspiele", label: t.sections.contests },
      { to: "/admin/sponsoren", label: t.sections.sponsors },
    ],
  },
  {
    label: t.sectionGroups.system,
    sections: [
      { to: "/admin/konten", label: t.sections.accounts },
      { to: "/admin/aktivitaet", label: t.sections.activity },
      { to: "/admin/postfach", label: t.sections.inbox },
      { to: "/admin/analyse", label: t.sections.analytics },
      { to: "/admin/jobs", label: t.sections.jobs },
      { to: "/admin/integrationen", label: t.sections.integrations },
    ],
  },
];

// AdminLayout frames /admin/*: only the league's admins get past it. The API
// checks the role on every call; this only keeps others from a page of errors.
export default function AdminLayout() {
  useTitle(t.title);
  const { account, isPending } = useMe();
  const { pathname } = useLocation();
  const site = useSite();
  const setChamps = site.data?.features?.setChamps;
  const onSetChamps = !!useMatch("/admin/set-champs/*");
  if (isPending || (onSetChamps && site.isPending)) return <Skeleton className="h-64" />;
  // Before the account checks, like any address that doesn't exist.
  if (onSetChamps && site.data && !setChamps) return <NotFound />;
  if (!account) return <Navigate to={`/login?next=${encodeURIComponent(pathname)}`} replace />;
  if (!account.roles.includes("admin")) return <EmptyState title={t.forbidden} titleAs="h1" />;
  return <DashboardLayout title={t.title} overview={overview} groups={setChamps ? groups : groups.filter((g) => g !== setChampsGroup)} />;
}
