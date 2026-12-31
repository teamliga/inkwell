import { Send } from "lucide-react";
import { useState } from "react";
import { useDuelCommand, useDuelOptions, type DuelLineupPlayer, type DuelOptions, type DuelSide, type DuelView } from "../../api/duel";
import { de } from "../../i18n/de";
import { Badge, Button, FormError, Select } from "../../ui";
import { onSubmit } from "../AuthCard";
import { RoomPanel } from "../draft/parts";
import { InkPair, inkLabel } from "../InkPair";
import { actingSides, can, DeckText, rosterPlayer, sides, teamField } from "./parts";

const t = de.duel.lineup;

export function Lineups({ view }: { view: DuelView }) {
  const editors = can(view, "lineup") ? actingSides(view) : [];
  const options = useDuelOptions(view.matchId, editors.length > 0);
  return (
    <RoomPanel title={t.title} strong={view.phase === "lineup"}>
      <div className="grid gap-4 md:grid-cols-2">
        {sides.map((side) => (
          <TeamLineup key={side} view={view} side={side} />
        ))}
      </div>
      {editors.map((side) =>
        options.data ? (
          <LineupForm key={side} view={view} side={side} options={options.data} />
        ) : (
          options.isError && (
            <FormError key={side}>{t.noOptions}</FormError>
          )
        ),
      )}
    </RoomPanel>
  );
}

function TeamLineup({ view, side }: { view: DuelView; side: DuelSide }) {
  const lineup = view.lineups[side];
  return (
    <section aria-label={view.teams[side].name} className="flex min-w-0 flex-col gap-2 rounded-xl border border-border bg-surface-2 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="font-medium break-words">{view.teams[side].name}</span>
        <Badge tone={lineup.submitted ? "success" : "neutral"}>{lineup.submitted ? t.submitted : t.missing}</Badge>
      </div>
      {lineup.players ? (
        <ol className="flex flex-col gap-2">
          {lineup.players.map((p) => (
            <LineupRow key={p.player.slug} player={p} />
          ))}
        </ol>
      ) : (
        view.phase !== "published" && <p className="text-sm text-muted">{view.viewer.role === "spectator" ? t.hiddenSpectator : t.hidden}</p>
      )}
    </section>
  );
}

function LineupRow({ player }: { player: DuelLineupPlayer }) {
  return (
    <li className="flex flex-col gap-1">
      <div className="flex items-center justify-between gap-2">
        <span className="min-w-0 truncate text-sm">{player.player.name}</span>
        {player.ink && <InkPair combo={player.ink.toLowerCase()} compact />}
      </div>
      {player.notAttested && (
        <div className="flex flex-col items-start gap-1">
          <Badge tone="danger">{t.notAttested}</Badge>
          <span className="text-xs text-muted">{t.notAttestedHint}</span>
        </div>
      )}
      {player.list && <DeckText list={player.list} />}
    </li>
  );
}

type Row = { player: string; deck: string };

function initialRows(view: DuelView, side: DuelSide, options: DuelOptions): Row[] {
  const current = view.lineups[side].players ?? [];
  return [0, 1, 2, 3].map((i) => {
    const p = current[i];
    const roster = rosterPlayer(options, side, p?.player.slug);
    return roster?.eligible ? { player: String(roster.id), deck: p?.deck ? String(p.deck) : "" } : { player: "", deck: "" };
  });
}

function LineupForm({ view, side, options }: { view: DuelView; side: DuelSide; options: DuelOptions }) {
  const send = useDuelCommand(view.matchId);
  const [rows, setRows] = useState<Row[]>(() => initialRows(view, side, options));
  const roster = options[side].filter((p) => p.eligible);
  const complete = rows.every((r) => r.player && r.deck) && new Set(rows.map((r) => r.player)).size === rows.length;
  const set = (i: number, row: Row) => setRows((old) => old.map((r, j) => (j === i ? row : r)));
  const submit = () => {
    if (!complete) return;
    send.mutate({ type: "lineup", ...teamField(view, side), lineup: rows.map((r) => ({ player: Number(r.player), deck: Number(r.deck) })) });
  };
  return (
    <form onSubmit={onSubmit(submit)} className="flex flex-col gap-3">
      <fieldset className="flex flex-col gap-3 rounded-xl border border-border bg-surface-2 p-3">
        <legend className="px-1 text-sm font-medium">{view.viewer.side ? t.own : t.editFor(view.teams[side].name)}</legend>
        <p className="text-sm text-muted">{view.viewer.role === "admin" ? t.adminHint : t.hint}</p>
        <ol className="flex flex-col gap-3">
          {rows.map((row, i) => {
            const taken = new Set(rows.filter((_, j) => j !== i).map((r) => r.player));
            const player = roster.find((p) => String(p.id) === row.player);
            const decks = player?.decks.filter((d) => d.legal) ?? [];
            return (
              <li key={i} className="flex flex-wrap items-end gap-3">
                <Select
                  label={t.player(i + 1)}
                  placeholder={t.pickPlayer}
                  value={row.player}
                  onValueChange={(v) => {
                    const legal = roster.find((p) => String(p.id) === v)?.decks.filter((d) => d.legal) ?? [];
                    set(i, { player: v, deck: legal.length === 1 ? String(legal[0].id) : "" });
                  }}
                  options={roster.filter((p) => !taken.has(String(p.id))).map((p) => ({ value: String(p.id), label: p.name }))}
                />
                <Select
                  label={t.deck(i + 1)}
                  placeholder={player && decks.length === 0 ? t.noDeck : t.pickDeck}
                  value={row.deck}
                  disabled={decks.length === 0}
                  onValueChange={(v) => set(i, { ...row, deck: v })}
                  options={decks.map((d) => ({ value: String(d.id), label: `${inkLabel(d.inks.toLowerCase()) || d.inks} · #${d.id}` }))}
                />
              </li>
            );
          })}
        </ol>
        {!complete && <p className="text-sm text-muted">{t.incomplete}</p>}
        <div className="flex justify-end">
          <Button type="submit" disabled={!complete || send.isPending} aria-busy={send.isPending || undefined}>
            <Send />
            {view.lineups[side].submitted ? t.update : t.submit}
          </Button>
        </div>
        <FormError>{send.error?.message}</FormError>
      </fieldset>
    </form>
  );
}
