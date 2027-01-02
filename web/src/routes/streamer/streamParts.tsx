import { useId, useState } from "react";
import { fieldError, formError } from "../../api/client";
import { useClaimStream, useReleaseStream, useReportStats, useUpdateStream, type Channel, type StreamMatch, type StreamStats } from "../../api/streamer";
import { ConfirmDialog } from "../../features/admin/ConfirmDialog";
import { onSubmit } from "../../features/AuthCard";
import { de } from "../../i18n/de";
import { formatMatchDate, localInBerlin } from "../../lib/format";
import { Button, DialogCancel, DialogContent, Field, FormError, useToast } from "../../ui";
import { pairing } from "../judge/parts";

const t = de.streamer;

export const channels: Channel[] = ["ltd1", "ltd2", "own"];

// hasStarted is whether the match's start has passed, from when stats can be reported.
export const hasStarted = (m: Pick<StreamMatch, "scheduledAt" | "isLive" | "hasResult">, now = Date.now()) =>
  m.isLive || m.hasResult || (m.scheduledAt !== null && Date.parse(m.scheduledAt) <= now);

const when = (m: StreamMatch) => (m.scheduledAt ? formatMatchDate(m.scheduledAt) : null);

export function ChannelChoice({ value, onChange, error, hints = false }: { value: Channel; onChange: (c: Channel) => void; error?: string; hints?: boolean }) {
  const name = useId();
  const errorId = `${name}-error`;
  return (
    <fieldset className="flex flex-col gap-2" aria-describedby={error ? errorId : undefined}>
      <legend className="mb-1 text-sm font-medium">{t.channelLabel}</legend>
      {channels.map((c) => (
        <label key={c} className="flex items-start gap-3 rounded-xl border border-border px-3 py-2.5 has-checked:border-accent has-checked:bg-surface-2">
          <input type="radio" name={name} value={c} checked={value === c} onChange={() => onChange(c)} className="mt-0.5 size-5 shrink-0 accent-[var(--accent)]" />
          <span className="flex flex-col">
            <span className="text-sm font-medium">{t.channels[c]}</span>
            {hints && <span className="text-xs text-muted">{t.open.channelHints[c]}</span>}
          </span>
        </label>
      ))}
      {error && (
        <p id={errorId} role="alert" className="text-xs text-danger">
          {error}
        </p>
      )}
    </fieldset>
  );
}

export function ClaimDialog({ sel, match, onDone }: { sel: string; match: StreamMatch; onDone: () => void }) {
  const claim = useClaimStream(sel);
  const toast = useToast();
  const ownOnly = match.format === "dach2027";
  const [channel, setChannel] = useState<Channel>("own");
  const submit = () =>
    claim.mutate(
      { id: match.id, channel },
      {
        onSuccess: () => {
          toast({ title: t.open.claimed, tone: "success" });
          onDone();
        },
      },
    );
  return (
    <DialogContent title={t.open.claimTitle} description={(ownOnly ? t.open.claimOwnHint : t.open.claimHint)(pairing(match), when(match))}>
      <form className="flex flex-col gap-4" onSubmit={onSubmit(submit)}>
        {!ownOnly && <ChannelChoice value={channel} onChange={setChannel} error={fieldError(claim.error, "channel")} hints />}
        <FormError>{formError(claim.error, ownOnly ? [] : ["channel"])}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{de.admin.cancel}</DialogCancel>
          <Button type="submit" disabled={claim.isPending} aria-busy={claim.isPending || undefined}>
            {t.open.claim}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}

export function EditStreamDialog({ sel, match, onDone }: { sel: string; match: StreamMatch; onDone: () => void }) {
  const update = useUpdateStream(sel);
  const toast = useToast();
  const ownOnly = match.format === "dach2027";
  const initial = { channel: ownOnly ? "own" : (match.channel ?? "ltd1"), coStreamer: match.coStreamer ?? "" };
  const [form, setForm] = useState(initial);
  const dirty = form.channel !== initial.channel || form.coStreamer !== initial.coStreamer;
  const submit = () =>
    update.mutate(
      { id: match.id, channel: form.channel, coStreamer: form.coStreamer.trim() },
      {
        onSuccess: () => {
          toast({ title: t.overview.saved, tone: "success" });
          onDone();
        },
      },
    );
  return (
    <DialogContent title={t.overview.editTitle} description={pairing(match)} dirty={dirty}>
      <form className="flex flex-col gap-4" onSubmit={onSubmit(submit)}>
        {!ownOnly && <ChannelChoice value={form.channel} onChange={(channel) => setForm((f) => ({ ...f, channel }))} error={fieldError(update.error, "channel")} />}
        <Field
          label={t.overview.coStreamerLabel}
          maxLength={100}
          hint={t.overview.coStreamerHint}
          value={form.coStreamer}
          error={fieldError(update.error, "coStreamer")}
          onChange={(e) => setForm((f) => ({ ...f, coStreamer: e.target.value }))}
        />
        <FormError>{formError(update.error, ownOnly ? ["coStreamer"] : ["channel", "coStreamer"])}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{de.admin.cancel}</DialogCancel>
          <Button type="submit" disabled={update.isPending} aria-busy={update.isPending || undefined}>
            {de.admin.save}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}

export function ReleaseDialog({ sel, match, onDone }: { sel: string; match: StreamMatch; onDone: () => void }) {
  const release = useReleaseStream(sel);
  const toast = useToast();
  return (
    <ConfirmDialog
      title={t.overview.releaseConfirm}
      description={t.overview.releaseHint(pairing(match), when(match))}
      action={t.overview.release}
      pending={release.isPending}
      error={release.error?.message}
      onConfirm={() =>
        release.mutate(
          { id: match.id },
          {
            onSuccess: () => {
              toast({ title: t.overview.released, tone: "success" });
              onDone();
            },
          },
        )
      }
    />
  );
}

const counts = ["peakViewers", "uniqueViewers", "uniqueChatters", "liveViews", "followers", "subs"] as const;
const statFields = ["startedAt", "endedAt", ...counts] as const;

type StatsForm = Record<(typeof statFields)[number], string>;

function statsForm(s: StreamStats | null, m: StreamMatch): StatsForm {
  const start = s ? localInBerlin(s.startedAt) : localInBerlin(m.scheduledAt);
  const form = { startedAt: start, endedAt: s ? localInBerlin(s.endedAt) : "" } as StatsForm;
  for (const k of counts) form[k] = s ? String(s[k]) : "";
  return form;
}

export function StatsDialog({ sel, match, onDone }: { sel: string; match: StreamMatch; onDone: () => void }) {
  const report = useReportStats(sel);
  const toast = useToast();
  const [initial] = useState(() => statsForm(match.stats, match));
  const [form, setForm] = useState(initial);
  const dirty = statFields.some((k) => form[k] !== initial[k]);
  const err = report.error;
  const submit = () => {
    const stats = { startedAt: form.startedAt, endedAt: form.endedAt } as StreamStats;
    for (const k of counts) stats[k] = Number(form[k]);
    report.mutate(
      { id: match.id, stats },
      {
        onSuccess: () => {
          toast({ title: t.stats.saved, tone: "success" });
          onDone();
        },
      },
    );
  };
  const set = (key: keyof StatsForm) => (e: { target: { value: string } }) => setForm((f) => ({ ...f, [key]: e.target.value }));
  return (
    <DialogContent title={t.stats.title} description={`${pairing(match)}. ${t.stats.intro}`} dirty={dirty} className="max-h-[calc(100dvh-2rem)] overflow-y-auto">
      <form className="flex flex-col gap-4" onSubmit={onSubmit(submit)}>
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3 sm:grid-cols-2">
          <Field label={t.stats.startedAt} type="datetime-local" required hint={t.stats.timeHint} value={form.startedAt} error={fieldError(err, "startedAt")} onChange={set("startedAt")} />
          <Field label={t.stats.endedAt} type="datetime-local" required min={form.startedAt || undefined} value={form.endedAt} error={fieldError(err, "endedAt")} onChange={set("endedAt")} />
          {counts.map((k) => (
            <Field key={k} label={t.stats[k]} type="number" inputMode="numeric" min={0} step={1} required value={form[k]} error={fieldError(err, k)} onChange={set(k)} />
          ))}
        </div>
        <FormError>{formError(err, statFields)}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{de.admin.cancel}</DialogCancel>
          <Button type="submit" disabled={report.isPending} aria-busy={report.isPending || undefined}>
            {t.stats.save}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}
