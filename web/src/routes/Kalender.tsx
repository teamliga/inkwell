import { CalendarPlus, CalendarSearch } from "lucide-react";
import { useMemo } from "react";
import { useSearchParams } from "react-router";
import { useMatches, type Matchday, type MatchesResponse, type MatchListItem } from "../api/matches";
import { CalendarEntries } from "../features/CalendarEntries";
import { MatchCard } from "../features/MatchCard";
import { de } from "../i18n/de";
import { dayInBerlin, formatWeekdayRange } from "../lib/format";
import { currentMatchday } from "../lib/matchdays";
import { useTitle } from "../lib/useTitle";
import { Badge, Button, Card, EmptyState, Query, Select, Skeleton } from "../ui";

const t = de.calendar;
const all = "alle";

function positiveInt(value: string | null) {
  const n = Number(value);
  return Number.isInteger(n) && n > 0 ? n : undefined;
}

function CalendarSkeleton() {
  return (
    <div aria-busy className="space-y-3">
      <span className="sr-only">{de.common.loading}</span>
      <Skeleton className="h-6 w-48" />
      {Array.from({ length: 4 }, (_, i) => (
        <Skeleton key={i} className="h-20 w-full" />
      ))}
    </div>
  );
}

const anchor = (md: Matchday) => `spieltag-${md.no}`;

type Group = { key: string; title: string; matchday?: Matchday; matches: MatchListItem[] };

function groups(data: MatchesResponse, matches: MatchListItem[]): Group[] {
  const byMatchday = new Map<number, MatchListItem[]>();
  const playoffs: MatchListItem[] = [];
  const relegation: MatchListItem[] = [];
  for (const m of matches) {
    if (m.isPlayoff) playoffs.push(m);
    else if (m.stage !== "regular") relegation.push(m);
    else if (m.matchdayId !== null) byMatchday.set(m.matchdayId, [...(byMatchday.get(m.matchdayId) ?? []), m]);
  }
  const out: Group[] = data.matchdays
    .filter((md) => byMatchday.has(md.id))
    .map((md) => ({ key: anchor(md), title: t.matchday(md.no), matchday: md, matches: byMatchday.get(md.id)! }));
  if (playoffs.length) out.push({ key: "playoffs", title: t.playoffs, matches: playoffs });
  if (relegation.length) out.push({ key: "relegation", title: t.relegation, matches: relegation });
  return out;
}

function GroupSection({ group, current, team }: { group: Group; current: boolean; team?: string }) {
  const md = group.matchday;
  const range = md?.dateFrom && md.dateTo ? formatWeekdayRange({ from: md.dateFrom, to: md.dateTo }) : null;
  return (
    <section id={group.key} aria-labelledby={`${group.key}-title`} className="scroll-mt-20">
      <div className="mb-3 flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <h2 id={`${group.key}-title`} className="text-xl">
          {group.title}
        </h2>
        {range && <span className="tabular-nums">{range}</span>}
        {md?.setNo != null && <Badge>{t.set(md.setNo)}</Badge>}
        {current && <Badge tone="accent">{t.current}</Badge>}
      </div>
      <ul className="grid gap-2 sm:grid-cols-2">
        {group.matches.map((m) => (
          <li key={m.id}>
            <MatchCard match={m} highlight={team} />
          </li>
        ))}
      </ul>
    </section>
  );
}

function Schedule({ data, division, team, onReset }: { data: MatchesResponse; division?: number; team?: string; onReset: () => void }) {
  const filtered = data.matches.filter(
    (m) => (division === undefined || m.divisionNo === division) && (team === undefined || m.slugA === team || m.slugB === team),
  );
  const list = groups(data, filtered);
  const current = currentMatchday(data.matchdays, dayInBerlin(new Date()));
  if (data.season === null) return <EmptyState title={t.noSeason} />;
  if (data.matches.length === 0) return <EmptyState title={t.noMatches} />;
  if (list.length === 0) {
    return (
      <EmptyState title={t.noMatchesFiltered}>
        <Button variant="secondary" onClick={onReset}>
          {t.resetFilters}
        </Button>
      </EmptyState>
    );
  }
  const jump = current && list.some((g) => g.matchday?.id === current.id) && list[0].matchday?.id !== current.id;
  return (
    <div className="space-y-8">
      {jump && (
        <Button
          variant="secondary"
          size="sm"
          onClick={() => document.getElementById(anchor(current))?.scrollIntoView({ behavior: "smooth", block: "start" })}
        >
          <CalendarSearch /> {t.toCurrent}
        </Button>
      )}
      {list.map((g) => (
        <GroupSection key={g.key} group={g} current={g.matchday?.id === current?.id} team={team} />
      ))}
    </div>
  );
}

export default function Kalender() {
  useTitle(t.title);
  const [params, setParams] = useSearchParams();
  const season = positiveInt(params.get("saison"));
  const division = positiveInt(params.get("division"));
  const team = params.get("team") || undefined;
  const query = useMatches(season);

  const update = (changes: Record<string, string | number | undefined>) =>
    setParams(
      (p) => {
        const next = new URLSearchParams(p);
        for (const [key, value] of Object.entries(changes)) {
          if (value === undefined) next.delete(key);
          else next.set(key, String(value));
        }
        return next;
      },
      { replace: true },
    );

  const data = query.data;
  const teams = useMemo(() => {
    const names = new Map<string, string>();
    for (const m of data?.matches ?? []) {
      if (division !== undefined && m.divisionNo !== division) continue;
      names.set(m.slugA, m.teamA);
      names.set(m.slugB, m.teamB);
    }
    return [...names].sort((a, b) => a[1].localeCompare(b[1], "de"));
  }, [data, division]);
  const divisions = useMemo(() => [...new Set((data?.matches ?? []).map((m) => m.divisionNo))].sort((a, b) => a - b), [data]);
  const teamName = teams.find(([slug]) => slug === team)?.[1];
  const options = data?.seasonOptions ?? [];
  const level = de.levels(options.find((o) => o.id === data?.season)?.dach2027);

  return (
    <>
      <div className="mb-6 flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-3xl">{t.title}</h1>
          <p className="mt-2 max-w-xl text-muted">{t.intro}</p>
        </div>
        {options.length > 1 && data?.season != null && (
          <Select
            label={t.season}
            value={String(data.season)}
            onValueChange={(v) => {
              const id = Number(v);
              // Teams and divisions differ between seasons, so the filters start over.
              update({ saison: options.find((o) => o.id === id)?.current ? undefined : id, team: undefined, division: undefined });
            }}
            options={options.map((o) => ({ value: String(o.id), label: o.name }))}
          />
        )}
      </div>

      {data && data.matches.length > 0 && (
        <Card className="mb-8 flex flex-wrap items-end gap-4 p-4">
          {divisions.length > 1 && (
            <Select
              label={level.one}
              value={division === undefined ? all : String(division)}
              onValueChange={(v) => update({ division: v === all ? undefined : Number(v), team: undefined })}
              options={[{ value: all, label: level.all }, ...divisions.map((d) => ({ value: String(d), label: level.name(d) }))]}
            />
          )}
          <Select
            label={t.team}
            value={teamName ? team! : all}
            onValueChange={(v) => update({ team: v === all ? undefined : v })}
            options={[{ value: all, label: t.allTeams }, ...teams.map(([slug, name]) => ({ value: slug, label: name }))]}
            className="min-w-56"
          />
          <Button asChild variant="secondary" title={t.subscribeHint} className="sm:ml-auto">
            <a href={teamName ? `/calendar.ics?team=${encodeURIComponent(team!)}` : "/calendar.ics"}>
              <CalendarPlus /> {teamName ? t.subscribeTeam(teamName) : t.subscribe}
            </a>
          </Button>
        </Card>
      )}

      <CalendarEntries />

      <Query query={query} loading={<CalendarSkeleton />}>
        {(d) => (
          <Schedule
            data={d}
            division={division}
            team={teamName ? team : undefined}
            onReset={() => update({ division: undefined, team: undefined })}
          />
        )}
      </Query>
    </>
  );
}
