import { ArrowLeft, FileDown } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Link, useParams } from "react-router";
import { ApiError } from "../api/client";
import { useMatch, type MatchDeck, type DachResult, type MatchDetail, type MatchTable, type Side, type TableGame, type TableSide } from "../api/matches";
import { DraftRoom } from "../features/draft/DraftRoom";
import { DuelRoom } from "../features/duel/DuelRoom";
import { ExternalLink } from "../features/ExternalLink";
import { InkPair } from "../features/InkPair";
import { PlayerLink, TeamLink } from "../features/NameLink";
import { PlayerAvatar } from "../features/PlayerAvatar";
import { StatusBadge } from "../features/MatchCard";
import { TeamCrest } from "../features/TeamCrest";
import { de } from "../i18n/de";
import { cn } from "../lib/cn";
import { formatLongMatchDate } from "../lib/format";
import { useTitle } from "../lib/useTitle";
import { Badge, Button, Card, CardBody, EmptyState, ErrorState, Skeleton } from "../ui";

const t = de.match;
const s = de.status;
const td = de.matchDach;

function BackLink() {
  return (
    <Link to="/kalender" className="mb-4 inline-flex items-center gap-1 text-sm">
      <ArrowLeft className="size-4" /> {t.back}
    </Link>
  );
}

function where(m: MatchDetail) {
  const parts = [m.seasonName];
  if (m.stageLabel) parts.push(m.stageLabel);
  else if (m.matchday) parts.push(t.matchday(m.matchday.no));
  parts.push(m.divisionLabel);
  return parts.join(" · ");
}

function Scoreboard({ m }: { m: MatchDetail }) {
  const won = (side: Side) => m.winner === side;
  const team = (side: Side) => {
    const tm = side === "A" ? m.teamA : m.teamB;
    const lost = m.winner && !won(side) && m.winner !== "D";
    return (
      <div className={cn("min-w-0", lost ? "text-muted" : "text-text")}>
        <TeamLink slug={tm.slug} className="flex flex-col items-center gap-3 text-center">
          <TeamCrest slug={tm.slug} name={tm.name} className="size-16 sm:size-24" />
          <span className={cn("max-w-full font-display text-lg leading-tight break-words hyphens-auto sm:text-2xl", won(side) && "font-semibold")}>
            {tm.name}
          </span>
        </TeamLink>
      </div>
    );
  };
  const date = m.scheduledAt ? formatLongMatchDate(m.scheduledAt) : null;
  return (
    <section className={cn("hero-glow mb-8 bg-surface px-4 py-6 sm:px-8 sm:py-8", m.isLive ? "frame-strong" : "frame")}>
      <div className="mb-5 flex flex-wrap items-center justify-center gap-2 text-center text-sm text-muted">
        <span className="label-caps text-accent">{where(m)}</span>
        <StatusBadge status={m.status} />
      </div>
      <div className="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-start gap-3 sm:gap-8">
        {team("A")}
        <div className="self-center text-center">
          <div aria-label={t.result} className="font-display text-5xl leading-none font-semibold tabular-nums sm:text-7xl">
            {m.scoreA !== null && m.scoreB !== null ? `${m.scoreA}:${m.scoreB}` : "–"}
          </div>
        </div>
        {team("B")}
      </div>
      <div className="mt-5 flex flex-col items-center gap-2 text-center text-sm">
        {m.winner && <p className="font-medium">{m.winner === "D" ? t.drawResult : t.winner(m.winner === "A" ? m.teamA.name : m.teamB.name)}</p>}
        {m.dach ? <DachSummary m={m} d={m.dach} /> : m.awarded && <p className="text-muted">{t.awardedResult}</p>}
        {m.deciders > 0 && !m.dach && <Badge tone="amethyst">{s.decider(m.deciders)}</Badge>}
        <p className="text-muted tabular-nums">{date ?? s.noDate}</p>
        {(m.streamUrl || m.vodUrl) && (
          <div className="mt-1 flex flex-wrap justify-center gap-2">
            {m.streamUrl && m.status !== "finished" && <ExternalLink href={m.streamUrl} label={m.isLive ? t.watch : de.calendar.stream} primary={m.isLive} />}
            {m.vodUrl && <ExternalLink href={m.vodUrl} label={t.vod} />}
            {m.streamUrl && m.status === "finished" && !m.vodUrl && <ExternalLink href={m.streamUrl} label={de.calendar.stream} />}
          </div>
        )}
      </div>
    </section>
  );
}

function DachSummary({ m, d }: { m: MatchDetail; d: DachResult }) {
  const team = (side: Side) => (side === "A" ? m.teamA.name : m.teamB.name);
  const lines: string[] = [];
  if (d.noShow) {
    lines.push(td.noShow(team(d.noShow)));
    lines.push(m.scoreA === null ? td.noShowOpen : td.noShowScore(Math.max(d.tablesA, d.tablesB), Math.max(d.gamesA, d.gamesB)));
  } else {
    lines.push([td.games(d.gamesA, d.gamesB), d.tablesDrawn > 0 && td.drawn(d.tablesDrawn), d.points && td.points(d.pointsA, d.pointsB)].filter(Boolean).join(" · "));
  }
  if (d.decidedBy === "games") lines.push(td.byGames);
  if (d.decidedBy === "captain" && (m.winner === "A" || m.winner === "B")) lines.push(td.byCaptain(team(m.winner)));
  if (d.decidedBy === "ruling") lines.push(td.byRuling);
  if (d.decidedBy === "pending_ruling") lines.push(td.pendingRuling);
  return (
    <>
      {lines.map((l) => (
        <p key={l} className="text-muted tabular-nums">
          {l}
        </p>
      ))}
    </>
  );
}

// GamePill shows one game as two halves, A's on the left: the winner's half is
// filled (muted when awarded), a draw fills both, a dot marks who started (if
// recorded) and a ring marks overtime.
function GamePill({ game, names, n }: { game: TableGame | undefined; names: Record<Side, string>; n: number }) {
  if (!game) {
    return <span role="img" aria-label={`${t.game(n)}: ${t.notPlayed}`} className="h-5 w-11 rounded-full border border-dashed border-border" />;
  }
  const draw = game.winner === "D";
  const result = draw ? t.drawGame : game.awarded ? t.awardedFor(names[game.winner as Side]) : t.wonBy(names[game.winner as Side]);
  const label = [`${t.game(n)}: ${result}`, game.overtime && !draw ? s.overtimeLong(1) : null, game.onPlay && t.startedBy(names[game.onPlay])]
    .filter(Boolean)
    .join(", ");
  const half = (side: Side) => (
    <span
      className={cn(
        "relative flex flex-1 items-center justify-center",
        draw ? "bg-draw-soft" : game.winner === side && (game.awarded ? "bg-surface-2" : "bg-win"),
      )}
    >
      {game.onPlay === side && (
        <span className={cn("size-1.5 rounded-full", game.winner === side && !draw && !game.awarded ? "bg-win-soft" : "bg-muted")} />
      )}
    </span>
  );
  return (
    <span
      role="img"
      aria-label={label}
      title={label}
      className={cn("flex h-5 w-11 overflow-hidden rounded-full border border-border", game.overtime && "ring-2 ring-overtime ring-offset-1 ring-offset-surface")}
    >
      {half("A")}
      <span className="w-px bg-border" />
      {half("B")}
    </span>
  );
}

function PlayerSide({ ts, won, align }: { ts: TableSide; won: boolean; align: "left" | "right" }) {
  const right = align === "right";
  return (
    <div className={cn("flex min-w-0 items-center gap-2.5", right && "flex-row-reverse text-right")}>
      {ts.player && ts.playerSlug && <PlayerAvatar slug={ts.playerSlug} name={ts.player} image={ts.imageUrl} className="max-sm:hidden" />}
      <div className={cn("flex min-w-0 flex-col gap-1", right ? "items-end" : "items-start")}>
        <span className={cn("max-w-full break-words", !ts.player && "text-muted italic", won ? "font-semibold" : "font-medium")}>
          {ts.player && ts.playerSlug ? <PlayerLink slug={ts.playerSlug}>{ts.player}</PlayerLink> : (ts.player ?? t.noPlayer)}
        </span>
        {ts.nickname && <span className="-mt-1 text-xs text-muted">„{ts.nickname}“</span>}
        <InkPair combo={ts.ink} reverse={right} />
      </div>
    </div>
  );
}

function TableCard({ table, m }: { table: MatchTable; m: MatchDetail }) {
  const games = table.isDecider ? 1 : Math.max(2, table.games.length);
  const title = table.isDecider ? (m.dach ? td.captainDecider : t.decider(table.tisch)) : t.table(table.tisch);
  const names = { A: table.a.player ?? m.teamA.name, B: table.b.player ?? m.teamB.name };
  const won = (side: Side) =>
    table.outcome ? table.outcome === side : table.hasResult && table.a.wins !== table.b.wins && (side === "A") === table.a.wins > table.b.wins;
  const running = m.isLive && !table.hasResult;
  const wonOnTime =
    !table.isDecider && !table.forfeit && (table.outcome === "A" || table.outcome === "B") && Math.max(table.a.wins, table.b.wins) < 2;
  return (
    <li>
      <div role="group" aria-label={title} className={cn("bg-surface px-4 py-4 sm:px-5", running ? "frame-strong" : "frame")}>
        <div className="mb-3 flex items-center justify-between gap-2">
          <span className={cn("label-caps", table.isDecider ? "text-ink-amethyst" : "text-muted")}>{title}</span>
          {running && <span className="label-caps text-accent">{t.playing}</span>}
          {!table.hasResult && !m.isLive && <span className="text-xs text-muted">{t.notPlayed}</span>}
          {table.outcome === "D" && <Badge tone="neutral">{td.timedDraw}</Badge>}
          {wonOnTime && <Badge tone="neutral">{td.timedWin}</Badge>}
          {table.forfeit && <span className="text-xs text-muted">{td.forfeit(names[table.forfeit])}</span>}
        </div>
        <div className="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-center gap-3 sm:gap-5">
          <PlayerSide ts={table.a} won={won("A")} align="left" />
          <div className="flex flex-col items-center gap-2">
            <span className="font-display text-3xl leading-none font-semibold tabular-nums">
              {table.a.wins}:{table.b.wins}
            </span>
            <span className="flex gap-1.5">
              {Array.from({ length: games }, (_, i) => (
                <GamePill key={i} game={table.games[i]} names={names} n={i + 1} />
              ))}
            </span>
          </div>
          <PlayerSide ts={table.b} won={won("B")} align="right" />
        </div>
      </div>
    </li>
  );
}

function Legend({ duel }: { duel: boolean }) {
  const pill = (cls: string, dot?: boolean) => (
    <span aria-hidden className={cn("flex h-3 w-7 overflow-hidden rounded-full border border-border", cls)}>
      <span className="flex flex-1 items-center justify-center bg-win">{dot && <span className="size-1 rounded-full bg-win-soft" />}</span>
      <span className="w-px bg-border" />
      <span className="flex-1" />
    </span>
  );
  return (
    <p className="flex flex-wrap items-center justify-center gap-x-4 gap-y-1 pt-1 text-xs text-muted">
      <span className="inline-flex items-center gap-1.5">{pill("")} {t.legend.won}</span>
      <span className="inline-flex items-center gap-1.5">{pill("", true)} {t.legend.started}</span>
      {!duel && (
        <>
          <span className="inline-flex items-center gap-1.5">{pill("ring-2 ring-overtime ring-offset-1 ring-offset-bg")} {t.legend.overtime}</span>
          <span className="inline-flex items-center gap-1.5">
            <span aria-hidden className="h-3 w-7 rounded-full border border-border bg-draw-soft" /> {t.legend.draw}
          </span>
        </>
      )}
    </p>
  );
}

function Tables({ m }: { m: MatchDetail }) {
  return (
    <section role="region" aria-labelledby="tables-title" className="space-y-3">
      <div className="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-center gap-3 text-sm font-medium sm:gap-5">
        <span className="flex min-w-0 items-center gap-2">
          <TeamCrest slug={m.teamA.slug} name={m.teamA.name} className="size-6" />
          <TeamLink slug={m.teamA.slug} className="truncate">
            {m.teamA.name}
          </TeamLink>
        </span>
        <h2 id="tables-title" className="text-2xl">
          {t.tables}
        </h2>
        <span className="flex min-w-0 flex-row-reverse items-center gap-2 text-right">
          <TeamCrest slug={m.teamB.slug} name={m.teamB.name} className="size-6" />
          <TeamLink slug={m.teamB.slug} className="truncate">
            {m.teamB.name}
          </TeamLink>
        </span>
      </div>
      <ol className="space-y-3">
        {m.tables.map((table) => (
          <TableCard key={table.tisch} table={table} m={m} />
        ))}
      </ol>
      <Legend duel={!!m.dach} />
    </section>
  );
}

function DeckList({ team, decks }: { team: string; decks: MatchDeck[] }) {
  return (
    <section aria-label={t.deckOf(team)}>
      <h3 className="mb-2 text-lg">{team}</h3>
      <ul className="space-y-2">
        {decks.map((d) => (
          <li key={d.deckId} className="flex items-stretch gap-2">
            <Link
              to={`/deck/${d.deckId}`}
              className="flex min-h-11 min-w-0 flex-1 items-center justify-between gap-3 rounded-xl border border-border bg-surface-2 px-3 py-2 text-sm [--gem-gap:var(--surface-2)] text-text no-underline transition-colors duration-150 hover:border-accent"
            >
              <span className="min-w-0">
                <span className="block truncate font-medium">{d.deckName ?? d.playerName}</span>
                <span className="block truncate text-xs text-muted">
                  {d.deckName ? `${d.playerName} · ` : ""}
                  {de.decks.cards(d.cardCount)}
                </span>
              </span>
              <InkPair combo={d.inks.map((i) => i.toLowerCase()).join("_")} compact />
            </Link>
            {d.pdfUrl && (
              <a
                href={d.pdfUrl}
                target="_blank"
                rel="noreferrer"
                aria-label={t.deckPdf(d.deckName ?? d.playerName ?? "")}
                className="flex min-h-11 w-11 shrink-0 items-center justify-center rounded-xl border border-border bg-surface-2 text-muted transition-colors duration-150 hover:border-accent hover:text-text"
              >
                <FileDown className="size-4" aria-hidden />
              </a>
            )}
          </li>
        ))}
      </ul>
    </section>
  );
}

function MatchView({ m }: { m: MatchDetail }) {
  const body = <MatchBody m={m} />;
  return (
    <>
      <BackLink />
      <h1 className="sr-only">{t.title(m.teamA.name, m.teamB.name)}</h1>
      <Scoreboard m={m} />
      {m.format === "dach2027" ? <DuelPage m={m} body={body} /> : m.mode === "recap" ? body : <DraftRoom matchId={m.id} fallback={body} />}
    </>
  );
}

// A published duel shows its official result; the room, with its controls
// (corrections after publication withdraw the result), stays one click away.
function DuelPage({ m, body }: { m: MatchDetail; body: ReactNode }) {
  const [room, setRoom] = useState(false);
  if (m.mode !== "recap") return <DuelRoom matchId={m.id} fallback={body} />;
  return (
    <div className="flex flex-col gap-8">
      {body}
      <div className="flex justify-center">
        <Button variant="secondary" size="sm" aria-expanded={room} onClick={() => setRoom(!room)}>
          {room ? td.hideRoom : td.showRoom}
        </Button>
      </div>
      {room && <DuelRoom matchId={m.id} />}
    </div>
  );
}

function MatchBody({ m }: { m: MatchDetail }) {
  const hasDecks = m.decks.a.length + m.decks.b.length > 0;
  return (
    <div className={cn("grid items-start gap-8", hasDecks && "lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]")}>
      <div className="min-w-0">
        {m.tables.length > 0 ? (
          <Tables m={m} />
        ) : (
          !m.awarded && <p className="text-center text-muted">{m.status === "pending" ? t.pending : m.status === "review" ? t.review : t.preview}</p>
        )}
      </div>
      {hasDecks && (
        <Card role="region" aria-labelledby="decks-title">
          <CardBody className="space-y-5">
            <h2 id="decks-title" className="text-2xl">
              {t.decks}
            </h2>
            {m.decks.a.length > 0 && <DeckList team={m.teamA.name} decks={m.decks.a} />}
            {m.decks.b.length > 0 && <DeckList team={m.teamB.name} decks={m.decks.b} />}
          </CardBody>
        </Card>
      )}
    </div>
  );
}

function MatchSkeleton() {
  return (
    <div aria-busy className="space-y-4">
      <span className="sr-only">{de.common.loading}</span>
      <Skeleton className="h-56 w-full" />
      <div className="grid gap-3 md:grid-cols-2">
        {Array.from({ length: 3 }, (_, i) => (
          <Skeleton key={i} className="h-36 w-full" />
        ))}
      </div>
    </div>
  );
}

export default function Match() {
  const { id } = useParams();
  const n = Number(id);
  const valid = Number.isInteger(n) && n > 0 && String(n) === id;
  const query = useMatch(valid ? n : undefined);
  const missing = !valid || (query.error instanceof ApiError && query.error.status === 404);
  const m = query.data;
  useTitle(missing ? t.notFound : m ? t.title(m.teamA.name, m.teamB.name) : undefined);
  if (missing) {
    return (
      <>
        <BackLink />
        <EmptyState titleAs="h1" title={t.notFound} />
      </>
    );
  }
  if (m) return <MatchView m={m} />;
  if (query.isError && !query.isFetching) return <ErrorState message={query.error.message} onRetry={() => void query.refetch()} />;
  return <MatchSkeleton />;
}
