import { Link } from "react-router";
import { upcoming, useStreamers, useStreams, type PublicStream, type PublicStreamer } from "../api/streams";
import { ExternalLink } from "../features/ExternalLink";
import { LiveBadge } from "../features/MatchCard";
import { StreamerLinks, StreamerPhoto } from "../features/Streamers";
import { TeamCrest } from "../features/TeamCrest";
import { de } from "../i18n/de";
import { formatMatchDate, formatShortDay } from "../lib/format";
import { useTitle } from "../lib/useTitle";
import { Badge, EmptyState, Query, Skeleton } from "../ui";

const t = de.streams;

export default function StreamerTeam() {
  useTitle(t.team.title);
  const streamers = useStreamers();
  return (
    <div className="flex flex-col gap-10">
      <header className="flex flex-col gap-2">
        <h1 className="text-4xl">{t.team.title}</h1>
        <p className="max-w-prose text-muted">{t.team.intro}</p>
      </header>
      <Query query={streamers} loading={<Skeleton className="h-64" />}>
        {(data) =>
          data.streamers.length === 0 ? (
            <EmptyState title={t.team.empty} />
          ) : (
            <ul className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
              {data.streamers.map((s) => (
                <li key={s.id} className="flex">
                  <StreamerCard streamer={s} />
                </li>
              ))}
            </ul>
          )
        }
      </Query>
      <StreamsList />
    </div>
  );
}

function StreamerCard({ streamer: s }: { streamer: PublicStreamer }) {
  return (
    <article aria-labelledby={`streamer-${s.slug}`} className="frame flex w-full flex-col gap-4 bg-surface p-5">
      <div className="flex items-center gap-4">
        <StreamerPhoto slug={s.slug} name={s.name} photoUrl={s.photoUrl} />
        <div className="min-w-0">
          <h2 id={`streamer-${s.slug}`} className="text-xl break-words">
            <Link to={`/streamer-team/${s.slug}`} aria-label={t.team.profile(s.name)}>
              {s.name}
            </Link>
          </h2>
          <p className="text-sm text-muted tabular-nums">{t.team.counts(s.streams, s.ltdStreams)}</p>
        </div>
      </div>
      {s.bio && <p className="line-clamp-3 text-sm break-words whitespace-pre-line">{s.bio}</p>}
      <div className="mt-auto">
        <StreamerLinks streamer={s} />
      </div>
    </article>
  );
}

function streamWhen(s: PublicStream) {
  if (s.scheduledAt) return formatMatchDate(s.scheduledAt);
  return s.streamDate ? formatShortDay(s.streamDate) : t.noDate;
}

function streamWhere(s: PublicStream) {
  return [s.division ? de.levels(s.dach2027).name(s.division) : null, s.spieltag ? t.matchday(s.spieltag) : null].filter(Boolean).join(" · ");
}

function StreamRow({ stream: s, next }: { stream: PublicStream; next: boolean }) {
  const where = streamWhere(s);
  const host = s.mainStreamer && (s.coStreamer ? t.list.withCo(s.mainStreamer, s.coStreamer) : t.list.by(s.mainStreamer));
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3">
      <div className="flex shrink-0 -space-x-2" aria-hidden>
        <TeamCrest slug={s.teamA.slug} name={s.teamA.name} className="size-8" />
        <TeamCrest slug={s.teamB.slug} name={s.teamB.name} className="size-8" />
      </div>
      <div className="min-w-0 flex-1 basis-56">
        <p className="flex flex-wrap items-center gap-2 font-medium">
          <Link to={`/match/${s.matchId}`} className="break-words">
            {s.pairing}
          </Link>
          {s.isLive && <LiveBadge />}
          {s.inReview && <Badge tone="warning">{de.status.review}</Badge>}
        </p>
        <p className="text-xs text-muted tabular-nums">
          {[streamWhen(s), where, s.channelType ? t.channels[s.channelType] : null].filter(Boolean).join(" · ")}
        </p>
        {host && (
          <p className="text-xs text-muted">
            {s.streamer ? (
              <Link to={`/streamer-team/${s.streamer.slug}`}>
                {host}
              </Link>
            ) : (
              host
            )}
          </p>
        )}
      </div>
      <div className="flex flex-wrap gap-2">
        {next && s.streamUrl && <ExternalLink href={s.streamUrl} label={s.isLive ? t.list.watchLive : t.list.watch} primary={s.isLive} />}
        {!next && s.vodUrl && <ExternalLink href={s.vodUrl} label={t.list.vod} />}
      </div>
    </li>
  );
}

function StreamsList() {
  const query = useStreams();
  return (
    <section aria-labelledby="streams" className="flex flex-col gap-4">
      <h2 id="streams" className="text-3xl">
        {t.list.title}
      </h2>
      <Query query={query} loading={<Skeleton className="h-40" />}>
        {(data) => {
          const now = Date.now();
          const next = data.streams.filter((s) => upcoming(s, now)).sort((a, b) => (a.scheduledAt ?? "~").localeCompare(b.scheduledAt ?? "~"));
          const recent = data.streams.filter((s) => !upcoming(s, now));
          return (
            <div className="grid items-start gap-6 lg:grid-cols-2">
              <StreamGroup id="streams-next" title={t.list.upcoming} empty={t.list.noUpcoming} streams={next} next />
              <StreamGroup id="streams-recent" title={t.list.recent} empty={t.list.noRecent} streams={recent} next={false} />
            </div>
          );
        }}
      </Query>
    </section>
  );
}

function StreamGroup({ id, title, empty, streams, next }: { id: string; title: string; empty: string; streams: PublicStream[]; next: boolean }) {
  return (
    <div role="region" aria-labelledby={id} className="frame bg-surface px-5 py-4">
      <h3 id={id} className="text-xl">
        {title}
      </h3>
      {streams.length === 0 ? (
        <p className="mt-2 text-sm text-muted">{empty}</p>
      ) : (
        <ul className="divide-y divide-divider">
          {streams.map((s) => (
            <StreamRow key={s.id} stream={s} next={next} />
          ))}
        </ul>
      )}
    </div>
  );
}
