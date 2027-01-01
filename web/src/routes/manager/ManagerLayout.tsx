import { Navigate, useLocation, useSearchParams } from "react-router";
import { useMe } from "../../api/auth";
import { useManagerTeams, type ManagerTeamRef } from "../../api/manager";
import { useManagerQuali } from "../../api/managerQuali";
import { DashboardLayout, type Section, type SectionGroup } from "../../features/DashboardLayout";
import { de } from "../../i18n/de";
import { useTitle } from "../../lib/useTitle";
import { EmptyState, Query, Select, Skeleton } from "../../ui";
import type { ManagerContext } from "./context";

const t = de.manager;

const overview: Section = { to: "/manager", label: t.sections.overview };
const quali: Section = { to: "/manager/quali", label: t.quali.section };
const groups: SectionGroup[] = [
  {
    label: t.sectionGroups.team,
    sections: [
      { to: "/manager/profil", label: t.sections.profile },
      { to: "/manager/kader", label: t.sections.roster },
    ],
  },
  {
    label: t.sectionGroups.play,
    sections: [
      { to: "/manager/decks", label: t.sections.decks },
      { to: "/manager/termine", label: t.sections.schedule },
    ],
  },
  {
    label: t.sectionGroups.org,
    sections: [
      { to: "/manager/umfragen", label: t.sections.surveys },
      { to: "/manager/kostenbeteiligung", label: t.sections.costShare },
      { to: "/manager/daten", label: t.sections.data },
    ],
  },
];

// ManagerLayout frames /manager/*: a team's managers, and admins for every team.
export default function ManagerLayout() {
  useTitle(t.title);
  const { account, isPending } = useMe();
  const { pathname } = useLocation();
  const teams = useManagerTeams();
  if (isPending) return <Skeleton className="h-64" />;
  if (!account) return <Navigate to={`/login?next=${encodeURIComponent(pathname)}`} replace />;
  if (!account.roles.includes("manager") && !account.roles.includes("admin")) return <EmptyState title={t.forbidden} titleAs="h1" />;
  return (
    <Query query={teams} loading={<Skeleton className="h-64" />}>
      {(list) =>
        list.length === 0 ? (
          <EmptyState title={t.noTeams} titleAs="h1">
            <p>{t.noTeamsHint}</p>
          </EmptyState>
        ) : (
          <TeamDashboard teams={list} />
        )
      }
    </Query>
  );
}

function TeamDashboard({ teams }: { teams: ManagerTeamRef[] }) {
  const [params, setParams] = useSearchParams();
  const asked = params.get("team");
  const team = teams.find((x) => x.slug === asked) ?? teams[0];
  const search = asked === team.slug ? `?team=${encodeURIComponent(team.slug)}` : "";
  const context: ManagerContext = { slug: team.slug, search };
  const inQuali = !!useManagerQuali(team.slug).data?.tournament;
  const sections = inQuali ? groups.map((g) => (g.label === t.sectionGroups.play ? { ...g, sections: [...g.sections, quali] } : g)) : groups;
  const picker = teams.length > 1 && (
    <Select
      label={t.teamPicker}
      value={team.slug}
      onValueChange={(slug) => setParams({ team: slug })}
      className="w-full sm:w-64"
      options={teams.map((x) => ({ value: x.slug, label: x.name }))}
    />
  );
  return <DashboardLayout title={t.title} overview={overview} groups={sections} search={search} tools={picker} context={context} />;
}
