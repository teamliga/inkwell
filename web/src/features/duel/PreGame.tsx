import { Armchair, Dices, Video } from "lucide-react";
import {
  useDuelCommand,
  useDuelObserverOptions,
  useDuelOptions,
  type DuelLineupPlayer,
  type DuelObserverOption,
  type DuelSide,
  type DuelView,
} from "../../api/duel";
import { de } from "../../i18n/de";
import { cn } from "../../lib/cn";
import { Badge, Button, FormError, Select } from "../../ui";
import { DialogSwitch, useDialog } from "../admin/useDialog";
import { RoomPanel } from "../draft/parts";
import { InkPair } from "../InkPair";
import { CommandDialog } from "./CommandDialog";
import { actingSides, can, DeckText, rosterPlayer, sides, teamField } from "./parts";

const t = de.duel;

export function CheckIn({ view }: { view: DuelView }) {
  const send = useDuelCommand(view.matchId);
  const pending = can(view, "check_in") ? actingSides(view).filter((s) => !view.checkedIn[s]) : [];
  return (
    <RoomPanel title={t.checkIn.title} strong={view.phase === "check_in"}>
      <p className="text-sm text-muted">{t.checkIn.hint}</p>
      <ul className="grid gap-3 sm:grid-cols-2">
        {sides.map((side) => (
          <li key={side} className="flex items-center justify-between gap-2 rounded-xl border border-border bg-surface-2 px-3 py-2">
            <span className="min-w-0 text-sm break-words">{view.teams[side].name}</span>
            <Badge tone={view.checkedIn[side] ? "success" : "neutral"}>{view.checkedIn[side] ? t.checkIn.done : t.checkIn.open}</Badge>
          </li>
        ))}
      </ul>
      {view.blockers.length > 0 && view.phase === "roll" && (
        <div className="text-sm">
          <p>{t.checkIn.blockers}</p>
          <ul className="list-disc pl-5">
            {view.blockers.map((b) => {
              const side = b.slice(-1) as DuelSide;
              return <li key={b}>{t.checkIn.blocker[b.slice(0, -2) as keyof typeof t.checkIn.blocker](view.teams[side].name)}</li>;
            })}
          </ul>
        </div>
      )}
      {pending.length > 0 && (
        <div className="flex flex-wrap gap-2">
          {pending.map((side) => (
            <Button key={side} disabled={send.isPending} aria-busy={send.isPending || undefined} onClick={() => send.mutate({ type: "check_in", ...teamField(view, side) })}>
              <Video />
              {view.viewer.side ? t.checkIn.action : t.checkIn.actionFor(view.teams[side].name)}
            </Button>
          ))}
        </div>
      )}
      <FormError>{send.error?.message}</FormError>
    </RoomPanel>
  );
}

const tableLabel = (no: number) => t.tables.table(no);

// Observers watch one table per round and never one of a round they play
// in; the server checks every conflict, this only leaves those out.
export function Observers({ view }: { view: DuelView }) {
  const editors = actingSides(view);
  const options = useDuelObserverOptions(view.matchId, editors.length > 0);
  const send = useDuelCommand(view.matchId);
  return (
    <RoomPanel title={t.tables.observer}>
      <p className="text-sm text-muted">{t.tables.observerHint}</p>
      <ul className="grid gap-3 sm:grid-cols-2">
        {[1, 2, 3, 4].map((no) => {
          const table = view.tables.find((tb) => tb.no === no);
          const round = no <= 2 ? 1 : 2;
          const started = table?.startedAt != null;
          return (
            <li key={no} className="flex flex-col gap-2 rounded-xl border border-border bg-surface-2 p-3">
              <span className="label-caps text-muted">{tableLabel(no)}</span>
              {editors.map((side) => {
                const current = table?.[side].observer;
                const sameRound = view.tables.filter((tb) => tb.round === round);
                const playing = new Set(sameRound.flatMap((tb) => sides.map((s) => tb[s].player?.slug)).filter(Boolean));
                const watching = new Set(sameRound.filter((tb) => tb.no !== no).map((tb) => tb[side].observer?.key));
                const choices = (options.data?.[side] ?? []).filter((o) => !(o.slug && playing.has(o.slug)) && !watching.has(o.key));
                const placeholder = current ? (current.lapsed ? `${current.name} (${t.tables.observerLapsed})` : current.name) : t.tables.pickObserver;
                return (
                  <Select
                    key={side}
                    label={t.tables.setObserver(view.teams[side].name, tableLabel(no))}
                    placeholder={placeholder}
                    value={current && !current.lapsed && current.key ? current.key : ""}
                    disabled={started || send.isPending || !options.data}
                    onValueChange={(v) => send.mutate({ type: "observer", ...teamField(view, side), table: no, observer: v })}
                    options={choices.map((o) => ({ value: o.key, label: observerLabel(o) }))}
                  />
                );
              })}
            </li>
          );
        })}
      </ul>
      <FormError>{send.error?.message}</FormError>
    </RoomPanel>
  );
}

// Off-roster people are named with why they may watch.
function observerLabel(o: DuelObserverOption) {
  if (o.slug) return o.name;
  return `${o.name} · ${o.kinds.map((k) => t.tables.observerKind[k]).join(", ")}`;
}

function needsRoll(view: DuelView, side: DuelSide) {
  if (view.roll.winner) return false;
  const last = view.roll.rounds.at(-1);
  if (!last || last[side] === undefined) return true;
  return last.a !== undefined && last.b !== undefined && last.a === last.b;
}

export function Roll({ view }: { view: DuelView }) {
  const send = useDuelCommand(view.matchId);
  const { rounds } = view.roll;
  const rollers = can(view, "roll") ? actingSides(view).filter((s) => needsRoll(view, s)) : [];
  return (
    <RoomPanel title={t.roll.title} strong={view.phase === "roll"}>
      {rounds.length > 0 && (
        <ol className="flex flex-col gap-3">
          {rounds.map((r, i) => (
            <li key={i} className="flex flex-col gap-2">
              <span className="label-caps text-muted">{t.roll.round(i + 1)}</span>
              <div className="grid grid-cols-2 gap-3">
                {sides.map((side) => {
                  const value = r[side];
                  return (
                    <div key={side} className="flex min-w-0 flex-col items-center gap-1 rounded-xl border border-border bg-surface-2 p-3 text-center">
                      <span className="max-w-full text-sm break-words">{view.teams[side].name}</span>
                      {value === undefined ? (
                        <span className="text-sm text-muted">{t.roll.waiting}</span>
                      ) : (
                        <span className="font-display text-3xl leading-none font-semibold tabular-nums">{value}</span>
                      )}
                    </div>
                  );
                })}
              </div>
              {r.a !== undefined && r.a === r.b && <p className="text-sm">{t.roll.tie}</p>}
            </li>
          ))}
        </ol>
      )}
      {rollers.length > 0 && (
        <div className="flex flex-wrap gap-2">
          {rollers.map((side) => (
            <Button key={side} disabled={send.isPending} aria-busy={send.isPending || undefined} onClick={() => send.mutate({ type: "roll", ...teamField(view, side) })}>
              <Dices />
              {view.viewer.side ? t.roll.roll : t.roll.rollFor(view.teams[side].name)}
            </Button>
          ))}
        </div>
      )}
      <FormError>{send.error?.message}</FormError>
    </RoomPanel>
  );
}

type SeatDialog = { seat: { player: number; name: string; table: number; side: DuelSide } };

const seatNos = [1, 2, 3, 4];

export function Seating({ view }: { view: DuelView }) {
  const next = view.nextSeat;
  const mine = next !== null && can(view, "seat") && actingSides(view).includes(next.side);
  const options = useDuelOptions(view.matchId, mine);
  const dialog = useDialog<SeatDialog>();
  const free = (side: DuelSide) => {
    const seated = new Set(view.tables.filter((tb) => tb.no <= 4).map((tb) => tb[side].player?.slug));
    return view.lineups[side].players?.filter((p) => !seated.has(p.player.slug));
  };
  return (
    <RoomPanel title={t.seating.title} strong>
      {next && (
        <p role="status" className={cn("rounded-xl border bg-surface-2 px-3 py-2 font-medium", mine ? "border-accent" : "border-border")}>
          {mine && view.viewer.side ? t.seating.yourTurn(next.table, next.blind) : t.seating.turn(view.teams[next.side].name, next.table, next.blind)}
        </p>
      )}
      <SeatingTable view={view} />
      <div className="grid gap-3 empty:hidden sm:grid-cols-2">
        {sides.map((side) => {
          const players = free(side);
          if (!players?.length) return null;
          const picking = mine && next.side === side;
          return (
            <section
              key={side}
              aria-label={t.seating.freeOf(view.teams[side].name)}
              className={cn("flex min-w-0 flex-col gap-2 rounded-xl border bg-surface-2 p-3 [--gem-gap:var(--surface-2)]", picking ? "border-accent" : "border-border")}
            >
              <h4 className="text-sm">
                <span className="font-medium break-words">{view.teams[side].name}</span> <span className="text-muted">· {t.seating.free}</span>
              </h4>
              <ul className="flex flex-col divide-y divide-border">
                {players.map((p) => (
                  <FreePlayer
                    key={p.player.slug}
                    player={p}
                    table={next?.table}
                    id={picking ? rosterPlayer(options.data, side, p.player.slug)?.id : undefined}
                    onSeat={(player, table) => dialog.open("seat", { player, name: p.player.name, table, side })}
                  />
                ))}
              </ul>
              {picking && players.length === 2 && <p className="text-sm text-muted">{t.seating.lastAuto}</p>}
              {picking && options.isError && <FormError>{t.lineup.noOptions}</FormError>}
            </section>
          );
        })}
      </div>
      <p className="text-sm text-muted">
        {view.roll.winner && `${t.roll.winner(view.teams[view.roll.winner].name)} `}
        {t.seating.order}
      </p>
      <DialogSwitch
        dialog={dialog}
        views={{
          seat: (s) => (
            <CommandDialog
              matchId={view.matchId}
              command={{ type: "seat", ...teamField(view, s.side), player: s.player }}
              title={t.seating.seatTitle(s.name, s.table)}
              description={t.seating.seatHint}
              action={t.seating.seat}
              onDone={dialog.close}
            />
          ),
        }}
      />
    </RoomPanel>
  );
}

function FreePlayer({ player, table, id, onSeat }: { player: DuelLineupPlayer; table?: number; id?: number; onSeat: (id: number, table: number) => void }) {
  const { name } = player.player;
  return (
    <li className="flex flex-col gap-1 py-2 first:pt-0 last:pb-0">
      <div className="flex items-center justify-between gap-3">
        <span className="flex min-w-0 flex-col gap-0.5">
          <span className="font-medium break-words">{name}</span>
          <InkPair combo={player.ink.toLowerCase()} />
        </span>
        {id !== undefined && table !== undefined && (
          <Button size="sm" aria-label={t.seating.seatFor(name, table)} onClick={() => onSeat(id, table)}>
            <Armchair />
            {t.seating.seat}
          </Button>
        )}
      </div>
      {player.list && <DeckText list={player.list} />}
    </li>
  );
}

function SeatingTable({ view }: { view: DuelView }) {
  const roll = view.roll.rounds.at(-1);
  return (
    <div className="-mx-1 sm:-mx-2">
      <table aria-label={t.seating.title} className="w-full table-fixed border-separate border-spacing-x-1 border-spacing-y-1.5 sm:border-spacing-x-2">
        <thead>
          <tr className="text-left align-bottom text-xs sm:text-sm">
            <th scope="col" className="w-12 sm:w-20">
              <span className="sr-only">{t.seating.table}</span>
            </th>
            {sides.map((side) => (
              <th key={side} scope="col" className="px-2 font-medium break-words sm:px-3">
                {view.teams[side].name}
                {view.teamA && (
                  <span className="block text-xs font-normal text-muted">
                    {view.teamA === side ? t.seating.teamA : t.seating.teamB}
                    {roll?.[side] !== undefined && ` · ${t.seating.rolled(roll[side])}`}
                  </span>
                )}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {seatNos.map((no) => (
            <tr key={no} className="h-18 align-top">
              <th scope="row" className="pt-2 text-left font-normal">
                <span className="block text-sm font-medium">{tableLabel(no)}</span>
                <span className="block text-xs text-muted">{t.seating.round(no <= 2 ? 1 : 2)}</span>
              </th>
              {sides.map((side) => (
                <SeatCell key={side} view={view} no={no} side={side} />
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function SeatCell({ view, no, side }: { view: DuelView; no: number; side: DuelSide }) {
  const table = view.tables.find((tb) => tb.no === no);
  const seat = table?.[side];
  const next = view.nextSeat?.table === no && view.nextSeat.side === side;
  return (
    <td
      className={cn(
        "rounded-xl border px-2 py-2 [--gem-gap:var(--surface-2)] sm:px-3",
        seat?.player || next ? "bg-surface-2" : "border-dashed",
        next ? "border-accent" : "border-border",
      )}
    >
      <div className="flex flex-wrap items-start justify-between gap-x-3 gap-y-1">
        {seat?.player ? (
          <span className="flex max-w-full min-w-0 flex-col items-start gap-1">
            <span className="max-w-full text-sm font-medium break-words sm:text-base">{seat.player.name}</span>
            {seat.ink && <InkPair combo={seat.ink.toLowerCase()} wrap />}
            {seat.list && <DeckText list={seat.list} />}
          </span>
        ) : (
          <span className={cn("text-sm", next ? "font-medium" : "text-muted")}>{next ? t.seating.onTurn : t.seating.open}</span>
        )}
        {table?.blind === side && <Badge className="border border-border">{t.seating.starts}</Badge>}
      </div>
    </td>
  );
}
