import { Link, Navigate, useLocation, useSearchParams } from "react-router";
import { useAdminStreamers } from "../../api/adminStreamers";
import { useMe } from "../../api/auth";
import { useStreamerMe } from "../../api/streamer";
import { DashboardLayout, type Section, type SectionGroup } from "../../features/DashboardLayout";
import { de } from "../../i18n/de";
import { useTitle } from "../../lib/useTitle";
import { EmptyState, ErrorState, Select, Skeleton } from "../../ui";
import type { StreamerContext } from "./context";

const t = de.streamer;

const overview: Section = { to: "/streamer", label: t.sections.overview };
const groupsFor = (paid: boolean): SectionGroup[] => [
  {
    label: t.sectionGroups.stream,
    sections: [
      { to: "/streamer/matches", label: t.sections.matches },
      { to: "/streamer/verfuegbarkeit", label: t.sections.slots },
      { to: "/streamer/overlay", label: t.sections.overlay },
    ],
  },
  {
    label: t.sectionGroups.me,
    sections: [{ to: "/streamer/profil", label: t.sections.profile }],
  },
  ...(paid ? [{ label: t.sectionGroups.org, sections: [{ to: "/streamer/verguetung", label: t.sections.compensation }] }] : []),
];

// StreamerLayout frames /streamer/*: streamers see their own profile, admins
// pick one in ?streamer=<slug>.
export default function StreamerLayout() {
  useTitle(t.title);
  const { account, isPending } = useMe();
  const { pathname } = useLocation();
  if (isPending) return <Skeleton className="h-64" />;
  if (!account) return <Navigate to={`/login?next=${encodeURIComponent(pathname)}`} replace />;
  const isAdmin = account.roles.includes("admin");
  if (!account.roles.includes("streamer") && !isAdmin) return <EmptyState title={t.forbidden} titleAs="h1" />;
  return <StreamerDashboard isAdmin={isAdmin} />;
}

function StreamerDashboard({ isAdmin }: { isAdmin: boolean }) {
  const [params, setParams] = useSearchParams();
  const sel = params.get("streamer") ?? "";
  // The first request creates a streamer's profile, so the pages wait for it.
  const me = useStreamerMe(sel);
  const list = useAdminStreamers(isAdmin);
  const options = list.data?.streamers.map((s) => ({ value: s.slug, label: s.name })) ?? [];
  const picker = isAdmin && options.length > 0 && (
    <Select
      label={t.picker}
      value={me.data?.slug ?? sel}
      placeholder={t.pickTitle}
      onValueChange={(slug) => setParams({ streamer: slug })}
      className="w-full sm:w-64"
      options={options}
    />
  );
  if (me.isPending) return <Skeleton className="h-64" />;
  if (me.isError) {
    if (!isAdmin) return <ErrorState message={me.error.message} onRetry={() => void me.refetch()} />;
    return (
      <div className="flex flex-col gap-4">
        <EmptyState title={t.pickTitle} titleAs="h1">
          <p>{list.data && options.length === 0 ? t.noProfiles : t.pickHint}</p>
          {list.data && options.length === 0 && <Link to="/admin/streamer">{t.toAdmin}</Link>}
        </EmptyState>
        {picker && <div className="mx-auto w-full sm:w-64">{picker}</div>}
      </div>
    );
  }
  const search = sel ? `?streamer=${encodeURIComponent(sel)}` : "";
  const context: StreamerContext = { sel, search, isAdmin, paid: me.data.paid };
  return <DashboardLayout title={t.title} overview={overview} groups={groupsFor(me.data.paid)} search={search} tools={picker} context={context} />;
}
