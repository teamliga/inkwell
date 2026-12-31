import { CalendarPlus } from "lucide-react";
import { useState } from "react";
import {
  useAdminCalendar,
  useCreateCalendarEntry,
  useDeleteCalendarEntry,
  useUpdateCalendarEntry,
  type CalendarEntry,
  type CalendarKind,
} from "../../api/adminCalendarEntries";
import { fieldError, formError } from "../../api/client";
import { AdminTable, DangerItem, RowMenu } from "../../features/admin/AdminTable";
import { ConfirmDialog } from "../../features/admin/ConfirmDialog";
import { DialogSwitch, useDialog } from "../../features/admin/useDialog";
import { onSubmit } from "../../features/AuthCard";
import { de } from "../../i18n/de";
import { formatDayRange } from "../../lib/format";
import {
  Badge,
  Button,
  DialogCancel,
  DialogContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  EmptyState,
  Field,
  FormError,
  Query,
  Select,
  Skeleton,
  TD,
  TH,
  TR,
  useToast,
} from "../../ui";

const t = de.admin.calendarEntries;
const common = de.admin;

type Dialogs = {
  createEntry: void;
  editEntry: CalendarEntry;
  deleteEntry: CalendarEntry;
};

export default function CalendarEntries() {
  const query = useAdminCalendar();
  const dialog = useDialog<Dialogs>();
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <p className="max-w-prose text-sm text-muted">{t.intro}</p>
        <Button onClick={() => dialog.open("createEntry")}>
          <CalendarPlus />
          {t.add}
        </Button>
      </div>
      <Query query={query} loading={<Skeleton className="h-40" />}>
        {(d) =>
          d.entries.length === 0 ? (
            <EmptyState title={t.empty} />
          ) : (
            <AdminTable
              head={
                <>
                  <TH align="left">{t.dateCol}</TH>
                  <TH align="left">{t.titleCol}</TH>
                  <TH align="left" className="max-sm:hidden">
                    {t.kindCol}
                  </TH>
                </>
              }
            >
              <tbody>
                {d.entries.map((e) => (
                  <TR key={e.id}>
                    <TD align="left" className="text-sm">
                      {formatDayRange(e.startsOn, e.endsOn)}
                    </TD>
                    <TD align="left" wrap>
                      <div className="font-medium">{e.title}</div>
                      {e.location && <div className="text-xs text-muted">{e.location}</div>}
                    </TD>
                    <TD align="left" className="max-sm:hidden">
                      <Badge>{t.kinds[e.kind]}</Badge>
                    </TD>
                    <TD>
                      <RowMenu label={t.actions(e.title)}>
                        <DropdownMenuItem onSelect={() => dialog.open("editEntry", e)}>{common.edit}</DropdownMenuItem>
                        <DropdownMenuSeparator />
                        <DangerItem onSelect={() => dialog.open("deleteEntry", e)}>{common.delete}</DangerItem>
                      </RowMenu>
                    </TD>
                  </TR>
                ))}
              </tbody>
            </AdminTable>
          )
        }
      </Query>
      <DialogSwitch
        dialog={dialog}
        views={{
          createEntry: () => <EntryDialog onDone={dialog.close} />,
          editEntry: (e) => <EntryDialog entry={e} onDone={dialog.close} />,
          deleteEntry: (e) => <DeleteEntryDialog entry={e} onDone={dialog.close} />,
        }}
      />
    </div>
  );
}

const optional = (s: string) => (s.trim() === "" ? null : s.trim());

function useForm<F extends Record<string, string>>(initial: F) {
  const [form, setForm] = useState(initial);
  const set = (key: keyof F) => (e: { target: { value: string } }) => setForm((f) => ({ ...f, [key]: e.target.value }));
  const dirty = (Object.keys(initial) as (keyof F)[]).some((k) => form[k] !== initial[k]);
  return { form, setForm, set, dirty };
}

function done(toast: ReturnType<typeof useToast>, title: string, onDone: () => void) {
  return () => {
    toast({ title, tone: "success" });
    onDone();
  };
}

const entryFields = ["title", "startsOn", "endsOn", "kind", "location", "url"];

function EntryDialog({ entry, onDone }: { entry?: CalendarEntry; onDone: () => void }) {
  const create = useCreateCalendarEntry();
  const update = useUpdateCalendarEntry();
  const toast = useToast();
  const { form, setForm, set, dirty } = useForm({
    title: entry?.title ?? "",
    startsOn: entry?.startsOn ?? "",
    endsOn: entry?.endsOn ?? "",
    kind: entry?.kind ?? "league",
    location: entry?.location ?? "",
    url: entry?.url ?? "",
  });
  const err = entry ? update.error : create.error;
  const save = () => {
    const settings = {
      title: form.title.trim(),
      startsOn: form.startsOn,
      endsOn: optional(form.endsOn),
      kind: form.kind as CalendarKind,
      location: optional(form.location),
      url: optional(form.url),
    };
    if (entry) update.mutate({ id: entry.id, ...settings }, { onSuccess: done(toast, t.saved, onDone) });
    else create.mutate(settings, { onSuccess: done(toast, t.created, onDone) });
  };
  return (
    <DialogContent title={entry ? t.editTitle : t.createTitle} dirty={dirty}>
      <form className="flex flex-col gap-4" onSubmit={onSubmit(save)}>
        <Field label={t.title} required maxLength={120} value={form.title} error={fieldError(err, "title")} onChange={set("title")} />
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t.startsOn} type="date" required value={form.startsOn} error={fieldError(err, "startsOn")} onChange={set("startsOn")} />
          <Field label={t.endsOn} type="date" hint={t.endsOnHint} min={form.startsOn || undefined} value={form.endsOn} error={fieldError(err, "endsOn")} onChange={set("endsOn")} />
        </div>
        <Select
          label={t.kind}
          value={form.kind}
          onValueChange={(v) => setForm((f) => ({ ...f, kind: v as CalendarKind }))}
          options={(Object.keys(t.kinds) as CalendarKind[]).map((k) => ({ value: k, label: t.kinds[k] }))}
        />
        <Field label={t.location} maxLength={120} value={form.location} error={fieldError(err, "location")} onChange={set("location")} />
        <Field label={t.url} hint={t.urlHint} value={form.url} error={fieldError(err, "url")} onChange={set("url")} />
        <FormError>{formError(err, entryFields)}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{common.cancel}</DialogCancel>
          <Button type="submit" disabled={create.isPending || update.isPending}>
            {entry ? common.save : common.create}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}

function DeleteEntryDialog({ entry, onDone }: { entry: CalendarEntry; onDone: () => void }) {
  const remove = useDeleteCalendarEntry();
  const toast = useToast();
  return (
    <ConfirmDialog
      title={t.deleteConfirm(entry.title)}
      description={t.deleteHint}
      action={common.delete}
      pending={remove.isPending}
      error={remove.error?.message}
      onConfirm={() => remove.mutate(entry.id, { onSuccess: done(toast, t.deleted, onDone) })}
    />
  );
}
