import { CalendarPlus, Download, Trash2 } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router";
import { fieldError, formError } from "../../api/client";
import { useCreateSlot, useDeleteSlot, useTeamSchedule, type ScheduleStatus, type TeamSchedule } from "../../api/managerSchedule";
import { onSubmit } from "../../features/AuthCard";
import { MatchdayDates, Period } from "../../features/MatchdayDates";
import { TeamCrest } from "../../features/TeamCrest";
import { de } from "../../i18n/de";
import { cn } from "../../lib/cn";
import { formatDateTime, formatMatchDate } from "../../lib/format";
import { Badge, Button, Field, FormError, Query, Skeleton, useToast, type BadgeTone } from "../../ui";
import { Panel, ProvisionalNote, slotText, windowDays } from "./scheduleParts";
import { useManagerContext } from "./context";

const t = de.manager.schedule;

const statusTone: Record<ScheduleStatus, BadgeTone> = {
  open: "neutral",
  proposed: "accent",
  awaiting_us: "warning",
  fixed: "success",
  played: "steel",
  ruling: "danger",
  postponed: "warning",
};


export default function Schedule() {
  const { slug, search } = useManagerContext();
  const query = useTeamSchedule(slug);
  return (
    <Query query={query} loading={<Skeleton className="h-64" />}>
      {(data) => (
        <div className="flex flex-col gap-6">
          <Intro data={data} />
          <div className="grid grid-cols-[minmax(0,1fr)] gap-6 xl:grid-cols-2 xl:items-start">
            <Matches data={data} search={search} />
            <div className="flex flex-col gap-6">
              <Slots slug={slug} data={data} />
              <Calendar url={data.calendarUrl} />
            </div>
          </div>
        </div>
      )}
    </Query>
  );
}

function Intro({ data }: { data: TeamSchedule }) {
  if (!data.agreementOnly) return <p className="max-w-prose text-sm text-muted">{t.intro}</p>;
  return (
    <div className="flex max-w-prose flex-col gap-2">
      <p className="text-sm text-muted">{t.dachIntro}</p>
      {data.provisional && <ProvisionalNote />}
    </div>
  );
}

const rowClass = "flex items-center gap-3 rounded-xl border border-border bg-surface px-3 py-2.5 text-sm text-text no-underline";

function Matches({ data, search }: { data: TeamSchedule; search: string }) {
  const aside = data.season && <span className="text-sm text-muted">{data.season.name}</span>;
  return (
    <Panel title={t.matchesTitle} aside={aside}>
      {!data.season ? (
        <p className="text-sm text-muted">{t.noSeason}</p>
      ) : data.matches.length === 0 ? (
        <p className="text-sm text-muted">{t.noMatches}</p>
      ) : (
        <ul className="flex flex-col gap-2">
          {data.matches.map((m) => {
            const stage = m.stage === "regular" ? (m.matchdayNo !== null ? t.matchday(m.matchdayNo) : null) : de.admin.overview.stage[m.stage];
            const date = m.scheduledAt ? formatMatchDate(m.scheduledAt) : t.noDate;
            const deadline = !m.hasResult && !m.scheduledAt && m.respondBy && m.status !== "ruling" ? t.respondBy(formatDateTime(m.respondBy) ?? "") : null;
            return (
              <li key={m.id}>
                <Link to={`/manager/termine/${m.id}${search}`} className={cn(rowClass, "transition-colors duration-150 hover:bg-surface-2")}>
                  <TeamCrest slug={m.opponent.slug} name={m.opponent.name} className="size-8" />
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
                      <p className="min-w-0 font-medium break-words">{t.against(m.opponent.name)}</p>
                      <Badge tone={statusTone[m.status]} className="shrink-0">
                        {t.status[m.status]}
                      </Badge>
                    </div>
                    {stage && m.window && <Period label={stage} range={windowDays(m.window)} />}
                    {m.makeup && <Period label={de.matchdayDates.makeup} range={windowDays(m.makeup)} />}
                    <p className="text-xs text-muted tabular-nums">{[m.window ? null : stage, date].filter(Boolean).join(" · ")}</p>
                    {deadline && <p className="text-xs text-muted tabular-nums">{deadline}</p>}
                  </div>
                </Link>
              </li>
            );
          })}
        </ul>
      )}
    </Panel>
  );
}

const slotFields = ["startsAt", "endsAt", "note"];

function Slots({ slug, data }: { slug: string; data: TeamSchedule }) {
  const slots = data.slots;
  const makeup = data.matches.find((m) => m.makeup)?.makeup;
  const create = useCreateSlot(slug);
  const remove = useDeleteSlot(slug);
  const toast = useToast();
  const empty = { startsAt: "", endsAt: "", note: "" };
  const [form, setForm] = useState(empty);
  const submit = () =>
    create.mutate(
      { ...form, note: form.note.trim() },
      {
        onSuccess: () => {
          setForm(empty);
          toast({ title: t.slotAdded, tone: "success" });
        },
      },
    );
  return (
    <Panel title={t.slotsTitle}>
      <div className="flex flex-col gap-4">
        <p className="text-sm text-muted">{t.slotsIntro}</p>
        {slots.length === 0 ? (
          <p className="text-sm text-muted">{t.noSlots}</p>
        ) : (
          <ul className="flex flex-col divide-y divide-border">
            {slots.map((s) => (
              <li key={s.id} className="flex items-center gap-3 py-2">
                <div className="min-w-0 flex-1">
                  <p className="text-sm font-medium tabular-nums">{slotText(s)}</p>
                  {s.note && <p className="text-xs break-words text-muted">{s.note}</p>}
                </div>
                <Button
                  variant="ghost"
                  size="icon"
                  aria-label={t.slotDeleteLabel(slotText(s))}
                  disabled={remove.isPending}
                  onClick={() =>
                    remove.mutate(s.id, {
                      onSuccess: () => toast({ title: t.slotDeleted, tone: "success" }),
                      onError: (err) => toast({ title: err.message, tone: "danger" }),
                    })
                  }
                >
                  <Trash2 />
                </Button>
              </li>
            ))}
          </ul>
        )}
        <MatchdayDates makeup={makeup ? windowDays(makeup) : undefined} />
        <form className="flex flex-col gap-3" onSubmit={onSubmit(submit)}>
          <div className="grid grid-cols-[minmax(0,1fr)] gap-3 sm:grid-cols-2">
            <Field
              label={t.slotStart}
              type="datetime-local"
              required
              value={form.startsAt}
              error={fieldError(create.error, "startsAt")}
              onChange={(e) => setForm((f) => ({ ...f, startsAt: e.target.value, endsAt: f.endsAt || e.target.value }))}
            />
            <Field
              label={t.slotEnd}
              type="datetime-local"
              required
              min={form.startsAt || undefined}
              value={form.endsAt}
              error={fieldError(create.error, "endsAt")}
              onChange={(e) => setForm((f) => ({ ...f, endsAt: e.target.value }))}
            />
          </div>
          <Field
            label={t.slotNote}
            maxLength={200}
            value={form.note}
            hint={t.slotNoteHint}
            error={fieldError(create.error, "note")}
            onChange={(e) => setForm((f) => ({ ...f, note: e.target.value }))}
          />
          <FormError>{formError(create.error, slotFields)}</FormError>
          <div className="flex justify-end">
            <Button type="submit" disabled={create.isPending} aria-busy={create.isPending || undefined}>
              <CalendarPlus />
              {t.slotAdd}
            </Button>
          </div>
        </form>
      </div>
    </Panel>
  );
}

function Calendar({ url }: { url: string }) {
  const webcal = url.replace(/^https?:\/\//, "webcal://");
  return (
    <Panel title={t.calendarTitle}>
      <div className="flex flex-col gap-3">
        <p className="text-sm text-muted">{t.calendarIntro}</p>
        <div className="flex flex-wrap gap-2">
          <Button asChild>
            <a href={webcal}>
              <CalendarPlus />
              {t.calendarSubscribe}
            </a>
          </Button>
          <Button variant="secondary" asChild>
            <a href={url} download>
              <Download />
              {t.calendarDownload}
            </a>
          </Button>
        </div>
      </div>
    </Panel>
  );
}
