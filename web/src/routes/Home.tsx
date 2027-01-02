import { ArrowRight, Users } from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router";
import { useNews } from "../api/content";
import { useElo } from "../api/elo";
import { useMatches, type MatchesResponse, type MatchListItem } from "../api/matches";
import { featuredStream, useStreams, type PublicStream } from "../api/streams";
import { useTable } from "../api/table";
import { ExternalLink } from "../features/ExternalLink";
import { LiveBadge, MatchCard } from "../features/MatchCard";
import { TeamLink } from "../features/NameLink";
import { PlayerAvatar } from "../features/PlayerAvatar";
import { TeamCrest } from "../features/TeamCrest";
import { de } from "../i18n/de";
import { cn } from "../lib/cn";
import { dayInBerlin, formatDay, formatDayRange, formatMatchDate } from "../lib/format";
import { currentMatchday } from "../lib/matchdays";
import { useTitle } from "../lib/useTitle";
import { Button, Card, CardBody, CardHeader, CardTitle, Skeleton } from "../ui";

const t = de.home;
const shown = 4;

function SectionSkeleton({ rows = 3 }: { rows?: number }) {
  return (
    <div aria-busy className="space-y-2">
      <span className="sr-only">{de.common.loading}</span>
      {Array.from({ length: rows }, (_, i) => (
        <Skeleton key={i} className="h-10 w-full" />
      ))}
    </div>
  );
}

function MoreLink({ to, children }: { to: string; children: ReactNode }) {
  return (
    <Link to={to} className="inline-flex items-center gap-1 text-sm font-medium">
      {children} <ArrowRight aria-hidden className="size-4" />
    </Link>
  );
}

function byDate(a: MatchListItem, b: MatchListItem) {
  return (a.scheduledAt ?? "~").localeCompare(b.scheduledAt ?? "~");
}

// The matches the front page leads with: live ones, else the next ones, else
// the latest results.
export function headlineMatches(matches: MatchListItem[]) {
  const live = matches.filter((m) => m.status === "live");
  if (live.length) return { kind: "live" as const, matches: live };
  const next = matches.filter((m) => m.status === "scheduled" && m.scheduledAt).sort(byDate);
  if (next.length) return { kind: "next" as const, matches: next.slice(0, shown) };
  const done = matches.filter((m) => m.status === "finished").sort(byDate);
  return { kind: "latest" as const, matches: done.slice(-shown).reverse() };
}

function FeaturedMatch({ match }: { match: MatchListItem }) {
  const live = match.status === "live";
  const date = match.scheduledAt ? formatMatchDate(match.scheduledAt) : null;
  const side = (name: string, slug: string) => (
    <span className="flex min-w-0 flex-col items-center gap-2 text-center">
      <TeamCrest slug={slug} name={name} className="size-14 sm:size-16" />
      <span className="line-clamp-2 max-w-full font-display text-base leading-tight break-words hyphens-auto sm:text-lg">{name}</span>
    </span>
  );
  return (
    <Link
      to={`/match/${match.id}`}
      aria-label={`${live ? de.status.live : t.featuredNext}: ${match.teamA} ${de.calendar.versus} ${match.teamB}${live ? `, ${match.winsA}:${match.winsB}` : ""}`}
      className={cn("block bg-surface px-4 py-5 text-text no-underline transition duration-150 hover:glimmer sm:px-6", live ? "frame-strong" : "frame")}
    >
      <span className="mb-4 flex flex-wrap items-center justify-center gap-2 text-xs text-muted">
        {live ? <LiveBadge /> : <span className="label-caps text-accent">{t.featuredNext}</span>}
        <span>{de.levels(match.dach2027).name(match.divisionNo)}</span>
        {match.stageLabel && <span>· {match.stageLabel}</span>}
        {!live && <span className="tabular-nums">· {date ?? de.status.noDate}</span>}
      </span>
      <span className="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-center gap-3">
        {side(match.teamA, match.slugA)}
        <span className="font-display text-4xl leading-none font-semibold tabular-nums sm:text-5xl">
          {live ? `${match.winsA}:${match.winsB}` : <span className="text-muted">–</span>}
        </span>
        {side(match.teamB, match.slugB)}
      </span>
    </Link>
  );
}

function Hero({ data }: { data: MatchesResponse | undefined }) {
  const md = data ? currentMatchday(data.matchdays, dayInBerlin(new Date())) : null;
  const season = data?.seasonOptions.find((o) => o.id === data.season)?.name ?? null;
  const kicker = t.kicker(season, md?.no ?? null);
  const lead = data ? headlineMatches(data.matches) : null;
  const featured = lead && lead.kind !== "latest" ? lead.matches[0] : undefined;
  const live = lead?.kind === "live" ? featured : undefined;
  return (
    <section className="frame hero-glow grid items-center gap-8 bg-surface px-5 py-8 sm:px-10 sm:py-12 lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
      <div>
        {kicker && <p className="label-caps text-accent">{kicker}</p>}
        <h1 className="mt-2 text-4xl sm:text-[4rem] sm:leading-none">{de.site.name}</h1>
        <p className="mt-3 font-display text-xl text-muted italic">{de.site.tagline}</p>
        <p className="mt-4 max-w-xl text-lg">{t.intro}</p>
        <div className="mt-6 flex flex-wrap gap-3">
          {live ? (
            <Button asChild>
              <Link to={`/match/${live.id}`}>
                {t.toLive} <ArrowRight />
              </Link>
            </Button>
          ) : (
            <Button asChild>
              <Link to="/tabelle">
                {t.toTable} <ArrowRight />
              </Link>
            </Button>
          )}
          <Button asChild variant="secondary">
            <Link to="/kalender">{t.toCalendar}</Link>
          </Button>
          {live && (
            <Button asChild variant="ghost">
              <Link to="/tabelle">{t.toTable}</Link>
            </Button>
          )}
        </div>
      </div>
      {featured && <FeaturedMatch match={featured} />}
    </section>
  );
}

function FeaturedStream() {
  const streams = useStreams().data?.streams;
  const stream = streams && featuredStream(streams);
  if (!stream) return null;
  return <StreamCard stream={stream} />;
}

function StreamCard({ stream: s }: { stream: PublicStream }) {
  const f = de.streams.featured;
  const date = s.scheduledAt ? formatMatchDate(s.scheduledAt) : null;
  return (
    <section aria-labelledby="featured-stream" className={cn("flex flex-wrap items-center gap-x-6 gap-y-4 bg-surface px-5 py-4 sm:px-6", s.isLive ? "frame-strong" : "frame")}>
      <div className="flex shrink-0 -space-x-2" aria-hidden>
        <TeamCrest slug={s.teamA.slug} name={s.teamA.name} className="size-10" />
        <TeamCrest slug={s.teamB.slug} name={s.teamB.name} className="size-10" />
      </div>
      <div className="min-w-0 flex-1 basis-56">
        <h2 id="featured-stream" className="flex flex-wrap items-center gap-2 font-sans text-xs">
          {s.isLive ? <LiveBadge /> : <span className="label-caps text-accent">{f.next}</span>}
          {s.isLive && <span className="sr-only">{f.live}</span>}
          {!s.isLive && date && <span className="text-muted tabular-nums">{date}</span>}
        </h2>
        <p className="mt-1 font-display text-xl break-words">{s.pairing}</p>
        {s.mainStreamer && <p className="text-sm text-muted">{f.by(s.mainStreamer)}</p>}
      </div>
      <div className="flex flex-wrap gap-2">
        {s.streamUrl && <ExternalLink href={s.streamUrl} label={f.watch} primary={s.isLive} />}
        <Button asChild variant="ghost" size="sm">
          <Link to={`/match/${s.matchId}`}>{f.match}</Link>
        </Button>
      </div>
    </section>
  );
}

function Matchday({ data }: { data: MatchesResponse }) {
  const md = currentMatchday(data.matchdays, dayInBerlin(new Date()));
  const lead = headlineMatches(data.matches);
  const stream = lead.kind === "live" ? lead.matches.find((m) => m.streamUrl) : undefined;
  const range = md ? formatDayRange(md.dateFrom, md.dateTo) : null;
  return (
    <section aria-labelledby="matchday" className="space-y-4">
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
        <h2 id="matchday" className="text-3xl">
          {md ? t.matchday(md.no) : t[lead.kind]}
          {range && <span className="ml-3 font-sans text-base font-normal text-muted tabular-nums">{range}</span>}
        </h2>
        <MoreLink to="/kalender">{t.toCalendar}</MoreLink>
      </div>
      {lead.matches.length === 0 ? (
        <p className="text-muted">{t.noMatches}</p>
      ) : (
        <>
          {md && <p className="label-caps text-muted">{t[lead.kind]}</p>}
          <div className="grid gap-3 md:grid-cols-2 lg:grid-cols-3">
            {lead.matches.map((m) => (
              <MatchCard key={m.id} match={m} />
            ))}
          </div>
          {stream?.streamUrl && <ExternalLink href={stream.streamUrl} label={t.stream} primary />}
        </>
      )}
    </section>
  );
}

function StandingsSnippet({ division, name }: { division: number; name: string }) {
  const query = useTable(division);
  const rows = query.data?.rows.slice(0, 5);
  return (
    <div role="region" aria-label={name}>
      <h3 className="mb-2 label-caps font-sans text-muted">{name}</h3>
      {!rows ? (
        <SectionSkeleton rows={5} />
      ) : (
        <ol className="divide-y divide-divider">
          {rows.map((r) => (
            <li key={r.slug} className="flex items-center gap-2.5 py-1.5 text-sm">
              <span className={cn("w-5 text-right font-display font-semibold tabular-nums", r.playoffs ? "text-accent" : "text-muted")}>
                {r.playoffs && <span className="sr-only">{de.table.zones.playoffs}: </span>}
                {r.rank}
              </span>
              <TeamCrest slug={r.slug} name={r.team} className="size-7" />
              <TeamLink slug={r.slug} className="min-w-0 flex-1 truncate">
                {r.team}
              </TeamLink>
              <span className="font-display font-semibold tabular-nums">{r.points}</span>
            </li>
          ))}
        </ol>
      )}
    </div>
  );
}

function Standings() {
  const first = useTable(1);
  const divisions = first.data?.divisions ?? [];
  if (first.data && divisions.length === 0) return null;
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t.standings}</CardTitle>
        <MoreLink to="/tabelle">{t.fullTable}</MoreLink>
      </CardHeader>
      <CardBody className="grid gap-6 sm:grid-cols-2">
        {first.data ? divisions.map((d) => <StandingsSnippet key={d} division={d} name={de.levels(first.data.format === "dach2027").name(d)} />) : <SectionSkeleton rows={5} />}
      </CardBody>
    </Card>
  );
}

function LatestNews() {
  const query = useNews();
  const data = query.data;
  const posts = data?.posts.slice(0, 2) ?? [];
  const recaps = data?.items.slice(0, posts.length ? 2 : 3) ?? [];
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t.news}</CardTitle>
        <MoreLink to="/news">{t.allNews}</MoreLink>
      </CardHeader>
      <CardBody>
        {!data ? (
          <SectionSkeleton />
        ) : posts.length + recaps.length === 0 ? (
          <p className="text-sm text-muted">{t.noNews}</p>
        ) : (
          <ul className="space-y-3">
            {posts.map((p) => (
              <li key={`p${p.id}`}>
                <Link to="/news" className="font-medium">
                  {p.title}
                </Link>
                <p className="text-xs text-muted">{formatDay(p.publishedAt)}</p>
              </li>
            ))}
            {recaps.map((r) => (
              <li key={`r${r.matchdayId}`}>
                <Link to="/news" className="font-medium">
                  {r.headline}
                </Link>
                <p className="text-xs text-muted tabular-nums">{formatDayRange(r.dateFrom, r.dateTo)}</p>
              </li>
            ))}
          </ul>
        )}
      </CardBody>
    </Card>
  );
}

function TopElo() {
  const query = useElo();
  const divisions = query.data?.divisions ?? [];
  if (query.data && divisions.every((d) => d.players.every((p) => p.games === 0))) return null;
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t.topElo}</CardTitle>
        <MoreLink to="/ranking">{t.fullRanking}</MoreLink>
      </CardHeader>
      <CardBody className="space-y-4">
        {!query.data ? (
          <SectionSkeleton />
        ) : (
          divisions.map((d) => (
            <div key={d.divisionNo} role="region" aria-label={`${t.topElo} ${d.division}`}>
              <h3 className="mb-2 label-caps font-sans text-muted">{d.division}</h3>
              <ol className="space-y-1.5">
                {d.players.slice(0, 3).map((p) => (
                  <li key={p.slug} className="flex items-center gap-2.5 text-sm">
                    <span className="w-4 text-right text-muted tabular-nums">{p.rank}</span>
                    <PlayerAvatar slug={p.slug} name={p.name} image={p.imageUrl} className="size-7" />
                    <Link to={`/player/${p.slug}`} className="min-w-0 flex-1 truncate">
                      {p.name}
                    </Link>
                    <span className="font-semibold tabular-nums">{p.elo}</span>
                  </li>
                ))}
              </ol>
            </div>
          ))
        )}
      </CardBody>
    </Card>
  );
}

export default function Home() {
  useTitle();
  const matches = useMatches();
  return (
    <div className="space-y-10">
      <Hero data={matches.data} />

      <FeaturedStream />

      {matches.data ? <Matchday data={matches.data} /> : !matches.isError && <SectionSkeleton rows={2} />}

      <div className="grid grid-cols-1 items-start gap-6 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
        <div className="space-y-6">
          <Standings />
          <LatestNews />
        </div>
        <div className="space-y-6">
          <TopElo />
          <Card className="hero-glow">
            <CardBody className="space-y-3">
              <Users aria-hidden className="size-6 text-accent" />
              <h2 className="text-xl">{t.joinTitle}</h2>
              <p className="text-sm text-muted">{t.joinBody}</p>
              <Button asChild variant="secondary" size="sm">
                <Link to="/mitmachen">
                  {t.join} <ArrowRight />
                </Link>
              </Button>
            </CardBody>
          </Card>
        </div>
      </div>
    </div>
  );
}
