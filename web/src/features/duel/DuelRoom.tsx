import { useQueryClient } from "@tanstack/react-query";
import { DoorOpen, RotateCcw, UserCheck, UserX } from "lucide-react";
import { useEffect, useId, useRef, type ReactNode } from "react";
import { useDuel, type DuelConnection, type DuelGates, type DuelPhase, type DuelSide, type DuelView } from "../../api/duel";
import { de } from "../../i18n/de";
import { Badge, Button } from "../../ui";
import { DialogSwitch, useDialog } from "../admin/useDialog";
import { duration } from "../draft/DraftRoom";
import { Steps } from "../draft/StepIndicator";
import { CommandDialog } from "./CommandDialog";
import { DuelTables } from "./DuelTables";
import { Escalations } from "./Escalations";
import { Lineups } from "./Lineups";
import { can, isOfficial, sides, useServerNow } from "./parts";
import { CheckIn, Observers, Roll, Seating } from "./PreGame";
import { Captains, Result } from "./Result";

const t = de.duel;

const stepLabels = [t.steps.lineup, t.steps.reveal, t.steps.checkIn, t.steps.roll, t.steps.seating, t.steps.playing, t.steps.review];

const stepOf: Record<DuelPhase, number> = {
  lineup: 0,
  locked: 0,
  revealed: 1,
  check_in: 2,
  roll: 3,
  seating: 4,
  playing: 5,
  decider: 5,
  review: 6,
  published: 7,
};

const spectatorPhases: Partial<Record<DuelPhase, string>> = t.spectatorPhases;

const gateOrder: (keyof DuelGates)[] = ["lineups", "reveal", "checkIn", "roll", "start"];

const gatesFrom: Partial<Record<DuelPhase, keyof DuelGates>> = {
  lineup: "lineups",
  locked: "reveal",
  revealed: "checkIn",
  check_in: "roll",
  roll: "start",
  seating: "start",
};

function Countdown({ view }: { view: DuelView }) {
  const now = useServerNow(view.serverNow);
  const from = gatesFrom[view.phase];
  if (!from || view.opened) return null;
  const next = gateOrder
    .slice(gateOrder.indexOf(from))
    .map((g) => ({ gate: g, at: view.gates[g] ? Date.parse(view.gates[g]!) : NaN }))
    .find((g) => g.at > now);
  if (!next) return null;
  return (
    <p role="timer" aria-live="off" className="flex items-baseline gap-2 text-sm">
      <span className="text-muted">{t.countdown[next.gate]}</span>
      <span className="font-display text-xl font-semibold tabular-nums">{duration(next.at - now)}</span>
    </p>
  );
}

// DuelRoom is the room of a match in the 2027 format; fallback shows while
// the room can't be loaded, e.g. for a match without one.
export function DuelRoom({ matchId, fallback = null }: { matchId: number; fallback?: ReactNode }) {
  const { query, connection } = useDuel(matchId);
  if (!query.data) return <>{fallback}</>;
  return <Room view={query.data} connection={connection} />;
}

const preGame: DuelPhase[] = ["lineup", "locked", "revealed", "check_in", "roll"];
const observerPhases: DuelPhase[] = ["check_in", "roll", "seating", "playing"];

type Dialogs = { open: void; reset: void; noShow: { side: DuelSide; revision: number }; voidNoShow: { side: DuelSide; revision: number } };

function Room({ view, connection }: { view: DuelView; connection: DuelConnection }) {
  const titleId = useId();
  const client = useQueryClient();
  const dialog = useDialog<Dialogs>();
  const official = isOfficial(view);
  const marker = `${view.phase}:${view.result?.publishedRevision ?? 0}`;
  const last = useRef(marker);
  useEffect(() => {
    if (last.current === marker) return;
    last.current = marker;
    void client.invalidateQueries({ queryKey: ["match", view.matchId] });
  }, [client, marker, view.matchId]);
  const started = view.tables.some((tb) => tb.startedAt !== null);
  // Keyed, so that a dropdown stays open when the first table starts and the
  // two change places.
  const observers = observerPhases.includes(view.phase) && can(view, "observer") && <Observers key="observers" view={view} />;
  const tables = view.tables.length > 0 && view.phase !== "seating" && <DuelTables key="tables" view={view} />;
  const reopenedNoShow = view.result?.noShow !== undefined && view.phase !== "published";
  const showResult =
    view.result !== null &&
    (started || view.result.noShow !== undefined || view.phase === "review" || view.phase === "published") &&
    !(reopenedNoShow && view.viewer.role === "spectator");
  const revision = view.result?.revision ?? 0;
  const noShow = view.result?.noShow;
  // The server refuses a reset while a result is current: the room's
  // published one or an admin's correction.
  const resetLocked = view.phase === "published";
  const adminActions = can(view, "open") || can(view, "no_show") || can(view, "void_no_show") || can(view, "reset");
  return (
    <section aria-labelledby={titleId} className="flex flex-col gap-6">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div className="flex min-w-0 flex-col gap-1">
          <h2 id={titleId} className="flex flex-wrap items-center gap-2 text-2xl">
            {t.title}
            {view.viewer.role !== "spectator" && (
              <Badge tone={official ? "amethyst" : "accent"}>
                {t.roles[view.viewer.role]}
                {view.viewer.side && ` · ${view.teams[view.viewer.side].name}`}
              </Badge>
            )}
          </h2>
          <p className="text-sm text-muted">{(view.viewer.role === "spectator" && spectatorPhases[view.phase]) || t.phases[view.phase]}</p>
        </div>
        <Countdown view={view} />
      </header>
      {connection === "reconnecting" && (
        <p role="status" className="rounded-xl border border-warning bg-surface-2 px-3 py-2 text-sm">
          {t.reconnecting}
        </p>
      )}
      <Steps labels={stepLabels} current={stepOf[view.phase]} />
      {view.opened && <p className="rounded-xl border border-border bg-surface-2 px-3 py-2 text-sm">{t.opened}</p>}
      {view.phase === "seating" && <Seating view={view} />}
      {(preGame.includes(view.phase) || view.phase === "published") && <Lineups view={view} />}
      {(view.phase === "check_in" || view.phase === "roll") && <CheckIn view={view} />}
      {(view.phase === "roll" || view.roll.rounds.length > 0) && preGame.includes(view.phase) && <Roll view={view} />}
      {view.phase === "decider" && view.captainsNamed && <Captains view={view} />}
      {started ? [tables, observers] : [observers, tables]}
      {showResult && <Result view={view} result={view.result!} />}
      {view.escalations && <Escalations view={view} list={view.escalations} />}
      {adminActions && (
        <div className="flex flex-wrap justify-end gap-2">
          {can(view, "open") && (
            <Button variant="secondary" size="sm" onClick={() => dialog.open("open")}>
              <DoorOpen />
              {t.open}
            </Button>
          )}
          {can(view, "no_show") &&
            sides.map((side) => (
              <Button key={side} variant="ghost" size="sm" onClick={() => dialog.open("noShow", { side, revision })}>
                <UserX />
                {t.result.noShowAction(view.teams[side].name)}
              </Button>
            ))}
          {can(view, "void_no_show") && noShow && (
            <Button variant="secondary" size="sm" onClick={() => dialog.open("voidNoShow", { side: noShow, revision })}>
              <UserCheck />
              {t.result.voidNoShow}
            </Button>
          )}
          {can(view, "reset") && !resetLocked && (
            <Button variant="ghost" size="sm" onClick={() => dialog.open("reset")}>
              <RotateCcw />
              {t.reset}
            </Button>
          )}
          {can(view, "reset") && resetLocked && <p className="w-full text-right text-sm text-muted">{t.resetLocked}</p>}
        </div>
      )}
      <DialogSwitch
        dialog={dialog}
        views={{
          open: () => <CommandDialog matchId={view.matchId} command={{ type: "open" }} title={t.openTitle} description={t.openHint} action={t.open} onDone={dialog.close} />,
          reset: () => (
            <CommandDialog matchId={view.matchId} command={{ type: "reset" }} title={t.resetTitle} description={t.resetHint} action={t.reset} tone="danger" onDone={dialog.close} />
          ),
          voidNoShow: ({ side, revision }) => (
            <CommandDialog
              matchId={view.matchId}
              command={{ type: "void_no_show", revision }}
              title={t.result.voidNoShowTitle(view.teams[side].name)}
              description={t.result.voidNoShowHint}
              action={t.result.voidNoShow}
              note={{ label: t.result.reason }}
              onDone={dialog.close}
            />
          ),
          noShow: ({ side, revision }) => (
            <CommandDialog
              matchId={view.matchId}
              command={{ type: "no_show", team: side, revision }}
              title={t.result.noShowTitle(view.teams[side].name)}
              description={t.result.noShowHint}
              action={t.result.noShowAction(view.teams[side].name)}
              tone="danger"
              onDone={dialog.close}
            />
          ),
        }}
      />
    </section>
  );
}
