import type { UseMutationResult, UseQueryResult } from "@tanstack/react-query";
import { CalendarPlus, Trash2 } from "lucide-react";
import { useState } from "react";
import { fieldError, formError } from "../api/client";
import type { JudgeSlot, NewJudgeSlot } from "../api/judge";
import type { de } from "../i18n/de";
import { Panel, slotText } from "../routes/manager/scheduleParts";
import { Button, Field, FormError, Query, Skeleton, useToast } from "../ui";
import { onSubmit } from "./AuthCard";
import { MatchdayDates } from "./MatchdayDates";

export type SlotTexts = typeof de.judge.slots;

type Props = {
  query: UseQueryResult<JudgeSlot[]>;
  create: UseMutationResult<JudgeSlot[], Error, NewJudgeSlot>;
  remove: UseMutationResult<JudgeSlot[], Error, number>;
  t: SlotTexts;
};

const fields = ["startsAt", "endsAt", "note"];

// AvailabilitySlots is a dashboard's availability page: the windows in which
// a judge or a streamer can take a match.
export function AvailabilitySlots({ query, create, remove, t }: Props) {
  const toast = useToast();
  const empty = { startsAt: "", endsAt: "", note: "" };
  const [form, setForm] = useState(empty);
  const submit = () => {
    const note = form.note.trim();
    create.mutate(
      { startsAt: form.startsAt, endsAt: form.endsAt, ...(note ? { note } : {}) },
      {
        onSuccess: () => {
          setForm(empty);
          toast({ title: t.added, tone: "success" });
        },
      },
    );
  };
  return (
    <div className="flex flex-col gap-6">
      <p className="max-w-prose text-sm text-muted">{t.intro}</p>
      <Query query={query} loading={<Skeleton className="h-64" />}>
        {(slots) => (
          <div className="max-w-2xl">
            <Panel title={t.title}>
              <div className="flex flex-col gap-4">
                {slots.length === 0 ? (
                  <p className="text-sm text-muted">{t.none}</p>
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
                          aria-label={t.deleteLabel(slotText(s))}
                          disabled={remove.isPending}
                          onClick={() =>
                            remove.mutate(s.id, {
                              onSuccess: () => toast({ title: t.deleted, tone: "success" }),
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
                <MatchdayDates />
                <form className="flex flex-col gap-3" onSubmit={onSubmit(submit)}>
                  <div className="grid grid-cols-[minmax(0,1fr)] gap-3 sm:grid-cols-2">
                    <Field
                      label={t.start}
                      type="datetime-local"
                      required
                      value={form.startsAt}
                      hint={t.timeHint}
                      error={fieldError(create.error, "startsAt")}
                      onChange={(e) => setForm((f) => ({ ...f, startsAt: e.target.value, endsAt: f.endsAt || e.target.value }))}
                    />
                    <Field
                      label={t.end}
                      type="datetime-local"
                      required
                      min={form.startsAt || undefined}
                      value={form.endsAt}
                      error={fieldError(create.error, "endsAt")}
                      onChange={(e) => setForm((f) => ({ ...f, endsAt: e.target.value }))}
                    />
                  </div>
                  <Field
                    label={t.note}
                    maxLength={200}
                    value={form.note}
                    hint={t.noteHint}
                    error={fieldError(create.error, "note")}
                    onChange={(e) => setForm((f) => ({ ...f, note: e.target.value }))}
                  />
                  <FormError>{formError(create.error, fields)}</FormError>
                  <div className="flex justify-end">
                    <Button type="submit" disabled={create.isPending} aria-busy={create.isPending || undefined}>
                      <CalendarPlus />
                      {t.add}
                    </Button>
                  </div>
                </form>
              </div>
            </Panel>
          </div>
        )}
      </Query>
    </div>
  );
}
