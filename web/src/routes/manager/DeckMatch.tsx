import { ArrowLeft, DoorOpen, FileDown, Pencil, Plus, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, useParams } from "react-router";
import { fieldError, formError } from "../../api/client";
import {
  useDeckCheck,
  useDeleteDeck,
  useManagerDecks,
  useSaveDeck,
  type ManagerDecks,
  type OwnDeck,
} from "../../api/managerDecks";
import { ConfirmDialog } from "../../features/admin/ConfirmDialog";
import { DialogSwitch, useDialog, type DialogControl } from "../../features/admin/useDialog";
import { onSubmit } from "../../features/AuthCard";
import { InkPair } from "../../features/InkPair";
import { TextArea } from "../../features/TextArea";
import { de } from "../../i18n/de";
import { formatDateTime, formatDay, formatLongMatchDate } from "../../lib/format";
import { Badge, Button, DialogCancel, DialogContent, Field, FormError, Query, Select, Skeleton, useToast } from "../../ui";
import { useManagerContext } from "./context";
import { DeckPanel, IgnoredLines, Problems, editableTone, stageText } from "./deckParts";

const t = de.manager.decks;
const slotNumbers = (n: number) => Array.from({ length: n }, (_, i) => i + 1);

type Dialogs = { edit: { slot: number; deck?: OwnDeck }; remove: OwnDeck };

export default function DeckMatch() {
  const { slug, search, base = "/manager" } = useManagerContext();
  const id = Number(useParams().id);
  const query = useManagerDecks(slug, id);
  return (
    <div className="flex flex-col gap-6">
      <Link to={base === "/manager" ? `/manager/decks${search}` : `${base}${search}`} className="inline-flex items-center gap-1.5 self-start text-sm">
        <ArrowLeft aria-hidden className="size-4" />
        {t.back}
      </Link>
      <Query query={query} loading={<Skeleton className="h-64" />}>
        {(data) => <MatchDecks key={`${slug}-${id}`} slug={slug} data={data} />}
      </Query>
    </div>
  );
}

function MatchDecks({ slug, data }: { slug: string; data: ManagerDecks }) {
  const dialog = useDialog<Dialogs>();
  const m = data.match;
  return (
    <>
      <div className="flex flex-col gap-1">
        <h2 className="text-2xl break-words">{m.label}</h2>
        <p className="text-sm text-muted">{[stageText(m), m.scheduledAt ? formatLongMatchDate(m.scheduledAt) : t.noDate].filter(Boolean).join(" · ")}</p>
        {!m.hasResult && (
          <Link to={`/match/${m.id}`} className="inline-flex items-center gap-1.5 self-start text-sm">
            <DoorOpen aria-hidden className="size-4" />
            {t.room}
          </Link>
        )}
      </div>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-6 xl:grid-cols-[3fr_2fr] xl:items-start">
        <OwnDecks data={data} dialog={dialog} />
        <div className="flex flex-col gap-6">
          <Times data={data} />
          <Opponent data={data} />
        </div>
      </div>
      <DialogSwitch
        dialog={dialog}
        views={{
          edit: ({ slot, deck }) => <DeckDialog slug={slug} data={data} slot={slot} deck={deck} onDone={dialog.close} />,
          remove: (deck) => <RemoveDialog slug={slug} matchId={m.id} deck={deck} onDone={dialog.close} />,
        }}
      />
    </>
  );
}

function Times({ data }: { data: ManagerDecks }) {
  const { format } = data;
  const row = (label: string, at: string | null) =>
    at && (
      <div className="flex flex-wrap justify-between gap-x-4">
        <dt className="text-muted">{label}</dt>
        <dd className="font-medium tabular-nums">{formatDateTime(at)}</dd>
      </div>
    );
  return (
    <DeckPanel title={t.timesTitle} aside={<Badge tone={editableTone[data.editable]}>{t.editable[data.editable]}</Badge>}>
      <div className="flex flex-col gap-3 text-sm">
        {data.match.scheduledAt ? (
          <dl className="flex flex-col gap-1.5">
            {row(t.deadlineLabel, data.deadline)}
            {row(t.inkRevealLabel, data.inkRevealAt)}
            {row(t.start, data.match.scheduledAt)}
          </dl>
        ) : (
          <p>{t.noDateHint}</p>
        )}
        <p className="text-muted">{data.canForce ? t.adminHint : data.canEdit ? t.editableHint[data.editable] : t.readOnly}</p>
        <p className="text-muted">{format.legalSets === null ? t.formatCore : t.formatSets(format.legalSets.join(", "))}</p>
        {format.setNo !== undefined && (
          <p className="text-muted">
            {format.cutoff && format.cutoff !== "matchday" && format.cutoffDay
              ? t.formatSetNoEvent(format.setNo, format.cutoff, formatDay(format.cutoffDay) ?? format.cutoffDay)
              : t.formatSetNo(format.setNo)}{" "}
            {t.formatPromos}
          </p>
        )}
        {format.noCutoff && <p className="text-danger">{t.formatNoCutoff}</p>}
        {format.bannedCards.length > 0 && <p className="break-words text-muted">{t.formatBanned(format.bannedCards.join("; "))}</p>}
      </div>
    </DeckPanel>
  );
}

function OwnDecks({ data, dialog }: { data: ManagerDecks; dialog: DialogControl<Dialogs> }) {
  const changeable = data.canEdit && data.editable === "full";
  return (
    <DeckPanel title={t.ownTitle}>
      <ul className="flex flex-col divide-y divide-border">
        {slotNumbers(data.slots).map((slot) => {
          const deck = data.own.find((d) => d.slot === slot);
          return (
            <li key={slot} className="flex flex-col gap-2 py-4 first:pt-0 last:pb-0">
              <div className="flex flex-wrap items-center gap-2">
                <h3 className="label-caps text-muted">{t.slot(slot)}</h3>
                {deck && <Badge tone={deck.valid ? "success" : "danger"}>{deck.valid ? t.valid : t.invalid}</Badge>}
                {deck?.late && <Badge tone="warning">{t.late}</Badge>}
                {deck?.approved && <Badge tone="success">{t.approved}</Badge>}
                {deck?.rejected && <Badge tone="danger">{t.rejected}</Badge>}
                {deck && !deck.eligible && <Badge tone="danger">{t.ineligible}</Badge>}
              </div>
              {deck ? (
                <>
                  <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                    <p className="font-medium break-words">{deck.player.name}</p>
                    {deck.name && <p className="text-sm break-words text-muted">{deck.name}</p>}
                  </div>
                  <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
                    <InkPair combo={deck.ink} />
                    <span className="text-muted tabular-nums">{t.cards(deck.cardCount)}</span>
                    {deck.submittedAt && <span className="text-xs text-muted tabular-nums">{t.submittedAt(formatDateTime(deck.submittedAt) ?? "")}</span>}
                  </div>
                  <Problems problems={deck.problems} />
                  {!deck.eligible && <p className="text-xs text-danger">{t.ineligibleHint}</p>}
                  {deck.rejected && (
                    <div className="flex flex-col gap-1 rounded-lg border border-danger bg-surface-2 p-3 text-sm">
                      {deck.reason && <p className="break-words">{t.rejectedReason(deck.reason)}</p>}
                      {data.editable === "empty_only" && <p className="text-muted">{t.resubmitHint}</p>}
                    </div>
                  )}
                  <div className="flex flex-wrap gap-2">
                    <Button asChild variant="secondary" size="sm">
                      <a href={deck.pdfUrl} target="_blank" rel="noreferrer" aria-label={t.pdfFor(slot)}>
                        <FileDown />
                        {t.pdf}
                      </a>
                    </Button>
                    {changeable && (
                      <>
                        <Button variant="secondary" size="sm" onClick={() => dialog.open("edit", { slot, deck })}>
                          <Pencil />
                          {t.edit}
                        </Button>
                        <Button variant="ghost" size="sm" onClick={() => dialog.open("remove", deck)}>
                          <Trash2 />
                          {t.remove}
                        </Button>
                      </>
                    )}
                    {!changeable && data.canEdit && deck.rejected && data.editable === "empty_only" && (
                      <Button size="sm" onClick={() => dialog.open("edit", { slot, deck })}>
                        <Pencil />
                        {t.resubmit}
                      </Button>
                    )}
                  </div>
                </>
              ) : (
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <p className="text-sm text-muted">{t.empty}</p>
                  {data.canEdit && data.editable !== "none" && (
                    <Button size="sm" onClick={() => dialog.open("edit", { slot })}>
                      <Plus />
                      {t.submit}
                    </Button>
                  )}
                </div>
              )}
            </li>
          );
        })}
      </ul>
    </DeckPanel>
  );
}

function Opponent({ data }: { data: ManagerDecks }) {
  const { opponent } = data;
  return (
    <DeckPanel title={t.opponentTitle(data.match.opponent.name)}>
      <div className="flex flex-col gap-3 text-sm">
        <p>{t.opponentSubmitted(opponent.submitted, data.slots)}</p>
        {opponent.lists ? (
          <ul className="flex flex-col divide-y divide-border">
            {opponent.lists.map((d) => (
              <li key={d.deckId} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2">
                <span className="label-caps text-muted">{t.slot(d.slot)}</span>
                <span className="min-w-0 font-medium break-words">{d.player.name}</span>
                <InkPair combo={d.ink} compact />
                <span className="ml-auto flex gap-3">
                  <Link to={d.url}>{t.openList}</Link>
                  <a href={d.pdfUrl} target="_blank" rel="noreferrer" aria-label={t.pdfFor(d.slot)}>
                    {t.pdf}
                  </a>
                </span>
              </li>
            ))}
          </ul>
        ) : opponent.decks ? (
          <>
            <ul className="flex flex-col divide-y divide-border">
              {opponent.decks.map((d) => (
                <li key={d.slot} className="flex items-center gap-3 py-2">
                  <span className="label-caps text-muted">{t.slot(d.slot)}</span>
                  <InkPair combo={d.ink} />
                </li>
              ))}
            </ul>
            <p className="text-muted">{t.opponentListsLater}</p>
          </>
        ) : (
          <p className="text-muted">{data.inkRevealAt ? t.opponentHidden(formatDateTime(data.inkRevealAt) ?? "") : t.opponentHiddenNoDate}</p>
        )}
      </div>
    </DeckPanel>
  );
}

function useDebounced<T>(value: T, ms: number) {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const timer = setTimeout(() => setDebounced(value), ms);
    return () => clearTimeout(timer);
  }, [value, ms]);
  return debounced;
}

function CheckResult({ slug, matchId, list }: { slug: string; matchId: number; list: string }) {
  const debounced = useDebounced(list, 400);
  const check = useDeckCheck(slug, matchId, debounced);
  if (list.trim() === "") return null;
  const c = check.data;
  return (
    <div role="status" className="flex flex-col gap-2 rounded-xl border border-border bg-surface-2 p-3 text-sm">
      {!c ? (
        <p className="text-muted">{check.error?.message ?? t.checking}</p>
      ) : (
        <>
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <Badge tone={c.valid ? "success" : "danger"}>{c.valid ? t.valid : t.invalid}</Badge>
            <span className="tabular-nums">{t.checkCards(c.total)}</span>
            <InkPair combo={c.ink} />
          </div>
          <Problems problems={c.problems} />
          <IgnoredLines lines={c.ignored} />
        </>
      )}
    </div>
  );
}

const deckFields = ["player", "name", "list"];

function DeckDialog({ slug, data, slot, deck, onDone }: { slug: string; data: ManagerDecks; slot: number; deck?: OwnDeck; onDone: () => void }) {
  const save = useSaveDeck(slug, data.match.id);
  const toast = useToast();
  const initial = { player: deck ? String(deck.player.id) : "", name: deck?.name ?? "", list: deck?.list ?? "", force: false };
  const [form, setForm] = useState(initial);
  const set = <K extends keyof typeof form>(key: K, value: (typeof form)[K]) => setForm((f) => ({ ...f, [key]: value }));
  const dirty = JSON.stringify(form) !== JSON.stringify(initial);
  const taken = new Set(data.own.filter((d) => d.slot !== slot).map((d) => d.player.id));
  const players = data.roster.filter((p) => !taken.has(p.id));
  const [openedAt] = useState(() => Date.now());
  const late = data.deadline !== null && openedAt > Date.parse(data.deadline);
  const submit = () =>
    save.mutate(
      { slot, player: Number(form.player), name: form.name.trim(), list: form.list, ...(form.force ? { force: true } : {}) },
      {
        onSuccess: () => {
          toast({ title: t.saved, tone: "success" });
          onDone();
        },
      },
    );
  return (
    <DialogContent title={t.dialogTitle(slot)} description={t.dialogIntro} className="max-h-[calc(100dvh-2rem)] max-w-2xl overflow-y-auto" dirty={dirty}>
      <form className="flex flex-col gap-4" onSubmit={onSubmit(submit)}>
        {late && <p className="rounded-lg border border-warning bg-surface-2 p-3 text-sm">{data.slots === 4 ? t.lateWarningDach : t.lateWarning}</p>}
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="flex flex-col gap-1">
            {players.length === 0 ? (
              <p className="text-sm text-muted">{data.slots === 4 ? t.noEligible : t.noRoster}</p>
            ) : (
              <Select
                label={t.player}
                placeholder={t.pickPlayer}
                value={form.player}
                onValueChange={(v) => set("player", v)}
                options={players.map((p) => ({ value: String(p.id), label: p.name }))}
                className="w-full"
              />
            )}
            {fieldError(save.error, "player") && (
              <p role="alert" className="text-xs text-danger">
                {fieldError(save.error, "player")}
              </p>
            )}
          </div>
          <Field label={t.name} maxLength={60} value={form.name} error={fieldError(save.error, "name")} onChange={(e) => set("name", e.target.value)} />
        </div>
        <TextArea
          label={t.list}
          rows={12}
          spellCheck={false}
          autoCapitalize="off"
          autoCorrect="off"
          className="[&_textarea]:font-mono [&_textarea]:text-sm"
          value={form.list}
          error={fieldError(save.error, "list")}
          onChange={(e) => set("list", e.target.value)}
        />
        <CheckResult slug={slug} matchId={data.match.id} list={form.list} />
        {data.canForce && (
          <label className="flex items-start gap-2 text-sm">
            <input type="checkbox" className="mt-0.5 size-4 accent-[var(--accent)]" checked={form.force} onChange={(e) => set("force", e.target.checked)} />
            <span>
              {t.force}
              <span className="block text-xs text-muted">{t.forceHint}</span>
            </span>
          </label>
        )}
        <FormError>{formError(save.error, deckFields)}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{de.admin.cancel}</DialogCancel>
          <Button type="submit" disabled={save.isPending || form.player === "" || form.list.trim() === ""}>
            {t.save}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}

function RemoveDialog({ slug, matchId, deck, onDone }: { slug: string; matchId: number; deck: OwnDeck; onDone: () => void }) {
  const remove = useDeleteDeck(slug, matchId);
  const toast = useToast();
  return (
    <ConfirmDialog
      title={t.removeConfirm(deck.slot)}
      description={t.removeHint}
      action={t.remove}
      pending={remove.isPending}
      error={remove.error?.message}
      onConfirm={() =>
        remove.mutate(deck.slot, {
          onSuccess: () => {
            toast({ title: t.removed, tone: "success" });
            onDone();
          },
        })
      }
    />
  );
}
