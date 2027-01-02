import { CheckCheck, Crown, Flag, ShieldAlert } from "lucide-react";
import { useState } from "react";
import { useDuelOptions, type DuelResult, type DuelSide, type DuelView } from "../../api/duel";
import { de } from "../../i18n/de";
import { formatDateTime } from "../../lib/format";
import { Badge, Button, FormError, Select, type BadgeTone } from "../../ui";
import { DialogSwitch, useDialog } from "../admin/useDialog";
import { RoomPanel } from "../draft/parts";
import { CommandDialog } from "./CommandDialog";
import { inkLabel } from "../InkPair";
import { actingSides, can, rosterPlayer, sides, teamField } from "./parts";

const t = de.duel;

type ResultDialogs = { confirm: { side: DuelSide; revision: number }; dispute: DuelSide; closeDispute: void };

function confirmation(result: DuelResult, side: DuelSide): { tone: BadgeTone; text: string } {
  const c = result.confirmed[side];
  if (c === result.revision) return { tone: "success", text: t.result.confirmed };
  if (c !== null) return { tone: "warning", text: t.result.stale };
  return { tone: "neutral", text: t.result.unconfirmed };
}

function verdict(view: DuelView, r: DuelResult) {
  if (r.noShow) return t.result.noShow(view.teams[r.noShow].name);
  if (r.decider) return t.result.decider(view.teams[r.decider].name);
  if (r.rulingNeeded) return t.result.ruling;
  if (r.winner) return t.result.winner(view.teams[r.winner].name);
  return view.phase === "review" || view.phase === "published" ? t.result.draw : null;
}

export function Result({ view, result }: { view: DuelView; result: DuelResult }) {
  const dialog = useDialog<ResultDialogs>();
  const participant = view.viewer.role !== "spectator";
  const review = view.phase === "review";
  const confirmers = can(view, "confirm") && !result.disputed ? actingSides(view).filter((s) => result.confirmed[s] !== result.revision) : [];
  const disputers = can(view, "dispute") ? actingSides(view) : [];
  const text = verdict(view, result);
  return (
    <RoomPanel
      title={t.result.title}
      strong={review}
      aside={
        <span className="flex items-center gap-2">
          {result.final && <Badge tone="success">{t.result.published}</Badge>}
          {participant && !result.final && <Badge>{t.result.revision(result.revision)}</Badge>}
        </span>
      }
    >
      <dl className="grid grid-cols-3 gap-3 text-center">
        {[
          { label: t.result.matches, a: result.matchesA, b: result.matchesB },
          { label: t.result.games, a: result.gamesA, b: result.gamesB },
          { label: t.result.points, a: result.pointsA, b: result.pointsB },
        ].map((row) => (
          <div key={row.label} className="flex flex-col gap-1 rounded-xl border border-border bg-surface-2 p-3">
            <dt className="label-caps text-muted">{row.label}</dt>
            <dd className="font-display text-2xl font-semibold tabular-nums">
              {row.a}:{row.b}
            </dd>
          </div>
        ))}
      </dl>
      {result.matchesDrawn > 0 && <p className="text-sm text-muted">{t.result.drawn(result.matchesDrawn)}</p>}
      {text && <p className="font-medium">{text}</p>}
      {result.disputed && (
        <div role="note" className="flex flex-col gap-1 rounded-xl border border-warning bg-surface-2 px-3 py-2 text-sm">
          <p>{t.result.disputed}</p>
          {result.dispute && (
            <>
              <p className="text-muted">
                {t.result.disputedBy(result.dispute.team && view.teams[result.dispute.team].name, formatDateTime(result.dispute.at) ?? result.dispute.at)}
              </p>
              <p className="break-words whitespace-pre-wrap">{result.dispute.note}</p>
            </>
          )}
        </div>
      )}
      {participant && (review || result.final) && (
        <ul className="grid gap-2 sm:grid-cols-2">
          {sides.map((side) => {
            const c = confirmation(result, side);
            return (
              <li key={side} className="flex items-center justify-between gap-2 rounded-xl border border-border bg-surface-2 px-3 py-2">
                <span className="min-w-0 text-sm break-words">{view.teams[side].name}</span>
                <Badge tone={c.tone}>{c.text}</Badge>
              </li>
            );
          })}
        </ul>
      )}
      {(confirmers.length > 0 || disputers.length > 0 || can(view, "close_dispute")) && (
        <div className="flex flex-wrap gap-2">
          {confirmers.map((side) => (
            <Button key={`c${side}`} onClick={() => dialog.open("confirm", { side, revision: result.revision })}>
              <CheckCheck />
              {view.viewer.side ? t.result.confirm : t.result.confirmFor(view.teams[side].name)}
            </Button>
          ))}
          {disputers.map((side) => (
            <Button key={`d${side}`} variant="secondary" onClick={() => dialog.open("dispute", side)}>
              <Flag />
              {view.viewer.side ? t.result.dispute : t.result.disputeFor(view.teams[side].name)}
            </Button>
          ))}
          {can(view, "close_dispute") && (
            <Button variant="secondary" onClick={() => dialog.open("closeDispute")}>
              <ShieldAlert />
              {t.result.closeDispute}
            </Button>
          )}
        </div>
      )}
      <DialogSwitch
        dialog={dialog}
        views={{
          confirm: ({ side, revision }) => (
            <CommandDialog
              matchId={view.matchId}
              command={{ type: "confirm", ...teamField(view, side), revision }}
              title={t.result.confirmTitle}
              description={
                <>
                  {t.result.revision(revision)}: {result.matchesA}:{result.matchesB} ({t.result.games} {result.gamesA}:{result.gamesB}). {t.result.confirmHint}
                  {view.viewer.role === "admin" && <> {t.result.adminConfirmHint(view.teams[side].name)}</>}
                </>
              }
              action={t.result.confirm}
              note={view.viewer.role === "admin" ? { label: t.result.adminReason } : undefined}
              onDone={dialog.close}
            />
          ),
          dispute: (side) => (
            <CommandDialog
              matchId={view.matchId}
              command={{ type: "dispute", ...teamField(view, side) }}
              title={t.result.disputeTitle}
              description={t.result.disputeHint}
              action={t.result.dispute}
              tone="danger"
              note={{ label: t.result.reason }}
              onDone={dialog.close}
            />
          ),
          closeDispute: () => (
            <CommandDialog
              matchId={view.matchId}
              command={{ type: "close_dispute" }}
              title={t.result.closeDisputeTitle}
              description={t.result.closeDisputeHint}
              action={t.result.closeDispute}
              note={{ label: t.result.note, optional: true }}
              onDone={dialog.close}
            />
          ),
        }}
      />
    </RoomPanel>
  );
}

type CaptainDialogs = { captain: { side: DuelSide; player: number; name: string } };

export function Captains({ view }: { view: DuelView }) {
  const named = view.captainsNamed ?? { a: false, b: false };
  const editors = can(view, "captain") ? actingSides(view) : [];
  const options = useDuelOptions(view.matchId, editors.length > 0);
  const dialog = useDialog<CaptainDialogs>();
  return (
    <RoomPanel title={t.captain.title} strong>
      <p className="text-sm text-muted">{t.captain.hint}</p>
      <ul className="grid gap-2 sm:grid-cols-2">
        {sides.map((side) => (
          <li key={side} className="flex items-center justify-between gap-2 rounded-xl border border-border bg-surface-2 px-3 py-2">
            <span className="min-w-0 text-sm break-words">{view.teams[side].name}</span>
            <Badge tone={named[side] ? "success" : "neutral"}>{named[side] ? t.captain.named : t.captain.pending}</Badge>
          </li>
        ))}
      </ul>
      {editors.map((side) => (
        <CaptainPicker
          key={side}
          label={view.viewer.side ? t.captain.name : t.captain.nameFor(view.teams[side].name)}
          players={(view.lineups[side].players ?? []).flatMap((p) => {
            const id = rosterPlayer(options.data, side, p.player.slug)?.id;
            return id === undefined ? [] : [{ id, name: p.player.name, deck: inkLabel(p.ink.toLowerCase()) }];
          })}
          onPick={(player, name) => dialog.open("captain", { side, player, name })}
        />
      ))}
      {editors.length > 0 && options.isError && <FormError>{t.lineup.noOptions}</FormError>}
      <DialogSwitch
        dialog={dialog}
        views={{
          captain: (c) => (
            <CommandDialog
              matchId={view.matchId}
              command={{ type: "captain", ...teamField(view, c.side), player: c.player }}
              title={`${t.captain.name}: ${c.name}`}
              description={t.captain.locked}
              action={t.captain.name}
              onDone={dialog.close}
            />
          ),
        }}
      />
    </RoomPanel>
  );
}

function CaptainPicker({ label, players, onPick }: { label: string; players: { id: number; name: string; deck: string }[]; onPick: (id: number, name: string) => void }) {
  const [pick, setPick] = useState("");
  const picked = players.find((p) => String(p.id) === pick);
  return (
    <div className="flex flex-wrap items-end gap-3">
      <Select label={t.captain.pick} placeholder={t.lineup.pickPlayer} value={pick} onValueChange={setPick} options={players.map((p) => ({ value: String(p.id), label: `${p.name} (${p.deck})` }))} />
      <Button disabled={!picked} onClick={() => picked && onPick(picked.id, picked.name)}>
        <Crown />
        {label}
      </Button>
    </div>
  );
}
