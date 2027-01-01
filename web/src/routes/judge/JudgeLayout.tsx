import { Navigate, useLocation } from "react-router";
import { useMe } from "../../api/auth";
import { DashboardLayout, type Section, type SectionGroup } from "../../features/DashboardLayout";
import { de } from "../../i18n/de";
import { useTitle } from "../../lib/useTitle";
import { EmptyState, Skeleton } from "../../ui";

const t = de.judge;

const overview: Section = { to: "/judge", label: t.sections.overview };
const groups: SectionGroup[] = [
  {
    label: t.sectionGroups.play,
    sections: [
      { to: "/judge/matches", label: t.sections.matches },
      { to: "/judge/verfuegbarkeit", label: t.sections.slots },
      { to: "/judge/verwarnungen", label: t.sections.warnings },
    ],
  },
];

export default function JudgeLayout() {
  useTitle(t.title);
  const { account, isPending } = useMe();
  const { pathname } = useLocation();
  if (isPending) return <Skeleton className="h-64" />;
  if (!account) return <Navigate to={`/login?next=${encodeURIComponent(pathname)}`} replace />;
  if (!account.roles.includes("judge") && !account.roles.includes("admin")) return <EmptyState title={t.forbidden} titleAs="h1" />;
  return <DashboardLayout title={t.title} overview={overview} groups={groups} />;
}
