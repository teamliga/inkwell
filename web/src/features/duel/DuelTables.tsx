import { Flag, Hourglass, Play, Timer, Trophy, Undo2 } from "lucide-react";
import { useDuelCommand, type DuelSide, type DuelTable, type DuelView } from "../../api/duel";
import { de } from "../../i18n/de";
import { cn } from "../../lib/cn";
import { Badge, Button, FormError } from "../../ui";
import { DialogSwitch, useDialog, type DialogControl } from "../admin/useDialog";
import { duration } from "../draft/DraftRoom";
import { RoomPanel } from "../draft/parts";
import { InkPair } from "../InkPair";
import { CommandDialog } from "./CommandDialog";
import { actingSides, can, DeckText, other, sides, teamField, useServerNow } from "./parts";

const t = de.duel.tables;

type Dialogs = {
  undo: { table: number; game: number };
  time: { table: number };
  concede: { table: number; side: DuelSide; revision: number };
  undoConcede: { table: number; side: DuelSide; revision: number };
};

const playerName = (view: DuelView, table: DuelTable, side: DuelSide) => table[side].player?.name ?? view.teams[side].name;

export function DuelTables({ view }: { view: DuelView }) {
  const dialog = useDialog<Dialogs>();
  const now = useServerNow(view.serverNow);
  const rounds = [1, 2, 3].map((round) => ({ round, tables: view.tables.filter((tb) => tb.round === round) })).filter((r) => r.tables.length > 0);
  return (
    <RoomPanel
      title={t.title}
      strong={view.phase === "playing" || view.phase === "decider"}
      aside={
        view.result && (
          <p className="flex items-baseline gap-2">
            <span className="text-sm text-muted">{de.duel.result.matches}</span>
            <span className="font-display text-2xl font-semibold tabular-nums">
              {view.result.matchesA}:{view.result.matchesB}
            </span>
          </p>
        )
      }
    >
      {rounds.map(({ round, tables }) => (
        <section key={round} aria-label={t.round(round)} className="flex flex-col gap-2">
          <h4 className="label-caps text-muted">{t.round(round)}</h4>
          <ol className="grid gap-3 lg:grid-cols-2">
            {tables.map((table) => (
              <TableCard key={table.no} view={view} table={table} now={now} dialog={dialog} />
            ))}
          </ol>
        </section>
      ))}
      <DialogSwitch
        dialog={dialog}
        views={{
          undo: ({ table, game }) => (
            <CommandDialog
              matchId={view.matchId}
              command={{ type: "void", table, game }}
              title={game === 0 ? t.undoTimeTitle(t.table(table)) : t.undoTitle(t.game(game), t.table(table))}
              description={t.undoHint}
              action={game === 0 ? t.undoTime : t.undo}
              tone="danger"
              onDone={dialog.close}
            />
          ),
          time: ({ table }) => (
            <CommandDialog
              matchId={view.matchId}
              command={{ type: "time", table }}
              title={t.callTimeTitle(t.table(table))}
              description={t.callTimeHint}
              action={t.callTime}
              onDone={dialog.close}
            />
          ),
          concede: ({ table, side, revision }) => {
            const tb = view.tables.find((x) => x.no === table);
            const name = tb ? playerName(view, tb, side) : view.teams[side].name;
            return (
              <CommandDialog
                matchId={view.matchId}
                command={{ type: "concede", table, revision, ...teamField(view, side) }}
                title={t.concedeTitle(name, t.table(table))}
                description={t.concedeHint}
                action={t.concede(name)}
                tone="danger"
                note={{ label: de.duel.result.note, optional: true }}
                onDone={dialog.close}
              />
            );
          },
          undoConcede: ({ table, side, revision }) => (
            <CommandDialog
              matchId={view.matchId}
              command={{ type: "void_concession", table, revision, ...teamField(view, side) }}
              title={t.undoConcedeTitle(t.table(table))}
              description={t.undoConcedeHint}
              action={t.undoConcede}
              note={{ label: t.concedeReason }}
              onDone={dialog.close}
            />
          ),
        }}
      />
    </RoomPanel>
  );
}

function SideInfo({ view, table, side }: { view: DuelView; table: DuelTable; side: DuelSide }) {
  const right = side === "b";
  const s = table[side];
  return (
    <div className={cn("flex min-w-0 flex-col gap-1", right ? "items-end text-right" : "items-start")}>
      <span className={cn("max-w-full font-medium break-words", !s.player && "text-muted italic")}>
        {s.player?.name ?? t.open}
        {table.blind === side && <Badge className="mx-1 align-middle">{t.blind}</Badge>}
      </span>
      <span className="max-w-full truncate text-xs text-muted">{view.teams[side].name}</span>
      {s.ink && <InkPair combo={s.ink.toLowerCase()} reverse={right} wrap />}
      {s.observer !== undefined && (
        <span className="max-w-full text-xs break-words text-muted">
          {t.observer}: {s.observer?.name ?? t.noObserver}
          {s.observer?.lapsed && ` (${t.observerLapsed})`}
        </span>
      )}
      {s.list && <DeckText list={s.list} className="bg-surface-2" />}
    </div>
  );
}

function Status({ view, table, now }: { view: DuelView; table: DuelTable; now: number }) {
  if (table.conceded && table.outcome && table.outcome !== "draw") {
    return <Badge tone="win">{t.concededOutcome(playerName(view, table, table.outcome))}</Badge>;
  }
  if (table.done && table.outcome) {
    const text = table.outcome === "draw" ? t.outcome.draw : t.outcome[table.outcome](playerName(view, table, table.outcome));
    return <Badge tone={table.outcome === "draw" ? "draw" : "win"}>{text}</Badge>;
  }
  if (!table.startedAt) return <Badge>{t.notStarted}</Badge>;
  if (!table.timeAt) return null;
  const left = Date.parse(table.timeAt) - now;
  if (table.overtime || left <= 0)
    return <Badge tone="overtime">{table.extraTurnsTotal > 0 ? t.extraTurns(table.extraTurns, table.extraTurnsTotal) : t.timeUp}</Badge>;
  return (
    <span role="timer" aria-live="off" className="flex items-baseline gap-1 text-sm">
      <span className="text-muted">{t.remaining}</span>
      <span className="font-display text-lg font-semibold tabular-nums">{duration(left)}</span>
    </span>
  );
}

function TableCard({ view, table, now, dialog }: { view: DuelView; table: DuelTable; now: number; dialog: DialogControl<Dialogs> }) {
  const send = useDuelCommand(view.matchId);
  const label = t.table(table.no);
  const running = table.startedAt !== null && !table.done;
  const overtime = running && (table.overtime || (table.timeAt !== null && Date.parse(table.timeAt) <= now));
  const next = table.games.length + 1;
  const admin = view.viewer.role === "admin";
  const participant = view.viewer.role !== "spectator";
  const earlierRoundOpen = table.round === 2 && view.tables.some((tb) => tb.round === 1 && !tb.done);
  const missingObserver = participant && table.no <= 4 && sides.some((s) => !table[s].observer);
  const lapsedObserver = participant && !table.startedAt && sides.some((s) => table[s].observer?.lapsed);
  const chooserActs = table.chooser !== null && can(view, "choose") && (admin || view.viewer.side === table.chooser);
  const deciderChoice = running && table.nextOnPlay === null && table.chooser === null;
  const timed = running && table.extraTurnsTotal > 0;
  const extraTurnsDone = timed && table.extraTurns >= table.extraTurnsTotal;
  const extraTurnControls = timed && can(view, "extra_turn") && (overtime || admin);
  const revision = view.result?.revision;
  const conceders =
    revision !== undefined && can(view, "concede") && table.no <= 4 && !table.done && table.a.player && table.b.player ? actingSides(view) : [];
  const unconceder =
    revision !== undefined && table.conceded && can(view, "void_concession") && actingSides(view).includes(table.conceded) ? table.conceded : null;
  return (
    <li>
      <div role="group" aria-label={label} className={cn("flex h-full flex-col gap-3 bg-surface px-4 py-4 sm:px-5", running ? "frame-strong" : "frame")}>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className={cn("label-caps", table.no > 4 ? "text-ink-amethyst" : "text-muted")}>{label}</span>
          <Status view={view} table={table} now={now} />
        </div>
        <div className="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] gap-3">
          <SideInfo view={view} table={table} side="a" />
          {table.startedAt || table.conceded ? (
            <p className="font-display text-2xl leading-none font-semibold tabular-nums">
              <span className="sr-only">{t.gameScore} </span>
              {table.score.a}:{table.score.b}
            </p>
          ) : (
            <span className="text-sm text-muted">{t.versus}</span>
          )}
          <SideInfo view={view} table={table} side="b" />
        </div>
        {table.games.length > 0 && (
          <ul className="flex flex-col gap-2">
            {table.games.map((g) => (
              <li key={g.no} className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
                <span className="label-caps text-muted">{t.game(g.no)}</span>
                <span className="text-muted">{t.onPlay(playerName(view, table, g.onPlay))}</span>
                <Badge tone="win">{t.won(playerName(view, table, g.winner))}</Badge>
              </li>
            ))}
          </ul>
        )}
        {table.timeCalled && <p className="text-sm font-medium">{t.timeCalled}</p>}
        {table.conceded && (
          <p className="text-sm font-medium">
            {t.conceded(playerName(view, table, table.conceded))} · {t.score(table.score.a, table.score.b)}
          </p>
        )}
        {overtime && (
          <p role="note" className="rounded-xl border border-warning bg-surface-2 px-3 py-2 text-sm">
            {table.extraTurnsTotal > 0 ? t.overtime : t.deciderOvertime}
          </p>
        )}
        {timed && (overtime || table.extraTurns > 0 || extraTurnControls) && (
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-sm font-medium tabular-nums">{t.extraTurns(table.extraTurns, table.extraTurnsTotal)}</span>
            {extraTurnControls && table.extraTurns < table.extraTurnsTotal && (
              <Button
                size="sm"
                variant="secondary"
                disabled={send.isPending}
                aria-label={t.extraTurnFor(label, table.extraTurns + 1)}
                onClick={() => send.mutate({ type: "extra_turn", table: table.no, value: table.extraTurns + 1 })}
              >
                <Hourglass />
                {t.extraTurn}
              </Button>
            )}
            {extraTurnControls && table.extraTurns > 0 && (
              <Button
                size="sm"
                variant="ghost"
                disabled={send.isPending}
                aria-label={t.undoExtraTurnFor(label, table.extraTurns)}
                onClick={() => send.mutate({ type: "extra_turn", table: table.no, value: table.extraTurns - 1 })}
              >
                <Undo2 />
                {t.undoExtraTurn}
              </Button>
            )}
          </div>
        )}
        {extraTurnControls && !extraTurnsDone && can(view, "time") && <p className="text-sm text-muted">{t.timeAfterExtraTurns}</p>}
        {running && table.nextOnPlay === null && table.chooser !== null && (
          <div className="flex flex-col gap-2">
            <p className="text-sm">{chooserActs && !admin ? t.yourChoice : t.choose(playerName(view, table, table.chooser))}</p>
            {chooserActs && (
              <div className="flex flex-wrap gap-2">
                <Button size="sm" disabled={send.isPending} onClick={() => send.mutate({ type: "choose", table: table.no, game: next, onPlay: table.chooser! })}>
                  {t.play}
                </Button>
                <Button size="sm" variant="secondary" disabled={send.isPending} onClick={() => send.mutate({ type: "choose", table: table.no, game: next, onPlay: other(table.chooser!) })}>
                  {t.draw}
                </Button>
              </div>
            )}
          </div>
        )}
        {deciderChoice && (
          <div className="flex flex-col gap-2">
            <p className="text-sm text-muted">{t.deciderChoice}</p>
            {admin && can(view, "choose") && (
              <div className="flex flex-wrap gap-2">
                {sides.map((side) => (
                  <Button key={side} size="sm" variant="secondary" disabled={send.isPending} onClick={() => send.mutate({ type: "choose", table: table.no, game: next, onPlay: side })}>
                    {t.starts(playerName(view, table, side))}
                  </Button>
                ))}
              </div>
            )}
          </div>
        )}
        {running && table.nextOnPlay !== null && (
          <div className="flex flex-col gap-2 rounded-xl border border-border bg-surface-2 p-3">
            <p className="text-sm text-muted">
              {t.game(next)} · {t.onPlay(playerName(view, table, table.nextOnPlay))}
            </p>
            {can(view, "game") && (
              <div className="flex flex-wrap gap-2">
                {sides.map((side) => (
                  <Button
                    key={side}
                    size="sm"
                    variant="secondary"
                    disabled={send.isPending}
                    aria-label={t.reportFor(t.game(next), playerName(view, table, side))}
                    onClick={() => send.mutate({ type: "game", table: table.no, game: next, winner: side })}
                  >
                    <Trophy />
                    {t.won(playerName(view, table, side))}
                  </Button>
                ))}
              </div>
            )}
          </div>
        )}
        {!table.startedAt && can(view, "start") && table.a.player && table.b.player && (
          <div className="flex flex-col gap-2">
            {missingObserver && <p className="text-sm text-muted">{t.needsObservers}</p>}
            {lapsedObserver && <p className="text-sm text-muted">{t.lapsedObserver}</p>}
            {earlierRoundOpen && <p className="text-sm text-muted">{t.waitsForRound}</p>}
            <Button size="sm" className="self-start" disabled={send.isPending || earlierRoundOpen} onClick={() => send.mutate({ type: "start", table: table.no })}>
              <Play />
              {t.startFor(label)}
            </Button>
          </div>
        )}
        <div className="flex flex-wrap justify-end gap-2">
          {extraTurnsDone && can(view, "time") && (
            <Button size="sm" variant="secondary" onClick={() => dialog.open("time", { table: table.no })}>
              <Timer />
              {t.callTime}
            </Button>
          )}
          {can(view, "void") && table.timeCalled && (
            <Button size="sm" variant="ghost" onClick={() => dialog.open("undo", { table: table.no, game: 0 })}>
              <Undo2 />
              {t.undoTime}
            </Button>
          )}
          {conceders.map((side) => (
            <Button key={side} size="sm" variant="ghost" onClick={() => dialog.open("concede", { table: table.no, side, revision: revision! })}>
              <Flag />
              {t.concede(playerName(view, table, side))}
            </Button>
          ))}
          {unconceder && (
            <Button size="sm" variant="ghost" onClick={() => dialog.open("undoConcede", { table: table.no, side: unconceder, revision: revision! })}>
              <Undo2 />
              {t.undoConcede}
            </Button>
          )}
          {can(view, "void") && !table.timeCalled && !table.conceded && table.games.length > 0 && (
            <Button size="sm" variant="ghost" onClick={() => dialog.open("undo", { table: table.no, game: table.games.length })}>
              <Undo2 />
              {t.undo}
            </Button>
          )}
        </div>
        <FormError>{send.error?.message}</FormError>
      </div>
    </li>
  );
}
