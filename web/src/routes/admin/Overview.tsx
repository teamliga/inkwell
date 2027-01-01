import { ArrowRight, CircleCheck } from "lucide-react";
import { Link } from "react-router";
import { useAdminOverview, type AdminOverview, type OpenMatch, type SystemIssue } from "../../api/admin";
import { inSeason } from "../../features/admin/SeasonPicker";
import { JudgeCalls } from "../../features/JudgeCalls";
import { de } from "../../i18n/de";
import { formatDateTime, formatDay } from "../../lib/format";
import { Badge, Card, CardBody, CardHeader, CardTitle, Query, Skeleton } from "../../ui";

const t = de.admin.overview;

// Long lists are cut here; the section has the rest.
const shown = 6;

type Item = { key: string | number; label: string; to?: string; detail?: string };

type Todo = { title: string; hint: string; items: Item[]; to: string; toLabel: string };

function TodoCard({ title, hint, items, to, toLabel }: Todo) {
  const rest = items.length - shown;
  return (
    <Card>
      <CardHeader>
        <CardTitle>{title}</CardTitle>
        {items.length > 0 ? <Badge tone="warning">{items.length}</Badge> : <Badge tone="success">0</Badge>}
      </CardHeader>
      <CardBody className="flex flex-col gap-3">
        {items.length === 0 ? (
          <p className="flex items-center gap-2 text-sm text-muted">
            <CircleCheck className="size-4 text-ink-emerald" aria-hidden />
            {t.nothingOpen}
          </p>
        ) : (
          <>
            <p className="text-sm text-muted">{hint}</p>
            <ul className="flex flex-col gap-1 text-sm">
              {items.slice(0, shown).map((it) => (
                <li key={it.key} className="flex items-baseline justify-between gap-3">
                  {it.to ? <Link to={it.to}>{it.label}</Link> : <span>{it.label}</span>}
                  {it.detail && <span className="shrink-0 text-muted tabular-nums">{it.detail}</span>}
                </li>
              ))}
              {rest > 0 && <li className="text-muted">{t.more(rest)}</li>}
            </ul>
          </>
        )}
        <Link to={to} className="inline-flex items-center gap-1 self-start pt-1 text-sm font-medium">
          {toLabel}
          <ArrowRight className="size-4" aria-hidden />
        </Link>
      </CardBody>
    </Card>
  );
}

const matchItem = (m: OpenMatch): Item => ({
  key: m.id,
  label: t.pairing(m.teamA, m.teamB),
  to: `/admin/ergebnisse/${m.id}`,
  detail: m.matchday ? t.matchday(m.matchday) : (t.stage[m.stage] ?? m.stage),
});

const systemItem = (issue: SystemIssue, i: number): Item => {
  const s = t.systemIssue;
  const when = issue.at ? (formatDateTime(issue.at) ?? issue.at) : undefined;
  switch (issue.kind) {
    case "imprint":
    case "privacy":
      return { key: issue.kind, label: s[issue.kind], to: "/admin/seiten" };
    case "mail":
      return { key: issue.kind, label: s.mail, to: "/admin/integrationen" };
    case "backup":
      return { key: issue.kind, label: when ? s.backupSince(when) : s.backupNever, to: "/admin/jobs" };
    case "offsite":
      return { key: issue.kind, label: when ? s.offsiteSince(when) : s.offsiteNever, to: "/admin/jobs" };
    case "job":
      return { key: `job-${issue.job ?? i}`, label: s.job(de.admin.jobs.names[issue.job ?? ""] ?? issue.job ?? ""), to: "/admin/jobs", detail: when };
  }
};

// The cards that don't belong to a season: messages, the system, and
// qualifier registrations while there are some.
function generalTodos(data: AdminOverview): Todo[] {
  const out: Todo[] = [
    {
      title: t.messages,
      hint: t.messagesHint,
      items: data.openMessages.map((m) => ({ key: m.id, label: m.name, detail: de.admin.inbox.topics[m.topic] ?? m.topic })),
      to: "/admin/postfach",
      toLabel: t.toInbox,
    },
    { title: t.system, hint: t.systemHint, items: data.system.map(systemItem), to: "/admin/integrationen", toLabel: t.toIntegrations },
  ];
  if (data.pendingRegistrations.length > 0) {
    out.push({
      title: t.registrations,
      hint: t.registrationsHint,
      items: data.pendingRegistrations.map((r) => ({ key: r.id, label: r.teamName, detail: r.tournament })),
      to: "/admin/qualifikation",
      toLabel: t.toQuali,
    });
  }
  return out;
}

function Cards({ data }: { data: AdminOverview }) {
  const season = data.season;
  const general = generalTodos(data);
  if (!season) {
    return (
      <>
        <Card>
          <CardBody className="flex flex-col gap-3">
            <p className="text-sm">{t.noSeason}</p>
            <Link to="/admin/saisons" className="inline-flex items-center gap-1 self-start text-sm font-medium">
              {t.toSeasons}
              <ArrowRight className="size-4" aria-hidden />
            </Link>
          </CardBody>
        </Card>
        <TodoGrid todos={general} />
      </>
    );
  }
  const todos: Todo[] = [
    {
      title: t.results,
      hint: t.resultsHint,
      items: data.resultsMissing.map(matchItem),
      to: inSeason("/admin/ergebnisse", season),
      toLabel: t.toResults,
    },
    {
      title: t.unpublished,
      hint: t.unpublishedHint,
      items: data.unpublished.map(matchItem),
      to: inSeason("/admin/ergebnisse", season, { status: "unveroeffentlicht" }),
      toLabel: t.toResults,
    },
    ...(data.dach2027 || data.disputedResults.length > 0
      ? [
          {
            title: t.disputed,
            hint: t.disputedHint,
            items: data.disputedResults.map((d) => ({ key: d.id, label: t.pairing(d.teamA, d.teamB), to: `/match/${d.id}`, detail: t.disputedBy(d.team) })),
            to: inSeason("/admin/ergebnisse", season),
            toLabel: t.toResults,
          },
        ]
      : []),
    {
      title: t.rosters,
      hint: t.rostersHint(data.minRoster, !!data.dach2027),
      items: data.shortRosters.map((r) => ({
        key: r.id,
        label: r.name,
        to: data.dach2027 ? inSeason("/admin/kader", season) : inSeason("/admin/spieler", season, { team: r.slug }),
        detail: t.rosterSize(r.players),
      })),
      to: inSeason(data.dach2027 ? "/admin/kader" : "/admin/spieler", season),
      toLabel: t.toPlayers,
    },
    {
      title: t.logos,
      hint: t.logosHint,
      items: data.teamsWithoutLogo.map((x) => ({ key: x.id, label: x.name })),
      to: inSeason("/admin/teams", season),
      toLabel: t.toTeams,
    },
    {
      title: t.fees,
      hint: data.dach2027 ? t.feesHintDach : data.feeDueOn ? t.feesHint(formatDay(data.feeDueOn) ?? data.feeDueOn) : t.feesHintUndated,
      items: data.unpaidFees.map((f) => ({
        key: f.id,
        label: f.name,
        detail: f.overdue ? de.admin.billing.overdue : de.admin.billing.statuses[f.status],
      })),
      to: inSeason("/admin/beitraege", season),
      toLabel: t.toFees,
    },
    {
      title: t.matchdays,
      hint: t.matchdaysHint,
      items: data.matchdaysWithoutDates.map((no) => ({ key: no, label: t.matchday(no) })),
      to: inSeason("/admin/spieltage", season),
      toLabel: t.toMatchdays,
    },
    ...general,
  ];
  return (
    <>
      <p className="text-sm font-medium">{t.season(season.name)}</p>
      <TodoGrid todos={todos} />
    </>
  );
}

// TodoGrid puts the cards with something open first; cards keep their own
// height, so a short one doesn't stretch to its neighbour's list.
function TodoGrid({ todos }: { todos: Todo[] }) {
  const sorted = [...todos].sort((a, b) => Number(b.items.length > 0) - Number(a.items.length > 0));
  return (
    <div className="grid items-start gap-4 md:grid-cols-2">
      {sorted.map((todo) => (
        <TodoCard key={todo.title} {...todo} />
      ))}
    </div>
  );
}

export default function Overview() {
  const query = useAdminOverview();
  return (
    <div className="flex flex-col gap-4">
      <p className="max-w-prose text-sm text-muted">{t.intro}</p>
      <JudgeCalls quiet />
      <Query query={query} loading={<Skeleton className="h-64" />}>
        {(data) => <Cards data={data} />}
      </Query>
    </div>
  );
}
