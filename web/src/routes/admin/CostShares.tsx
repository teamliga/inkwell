import { useState } from "react";
import { fieldError, formError } from "../../api/client";
import { useAdminCostShares, useSetCostShare, useSetCostShareAmount, type CostShareStatus, type TeamCostShare } from "../../api/adminCostShares";
import { AdminTable, RowMenu } from "../../features/admin/AdminTable";
import { SeasonPicker, useSeasonParam } from "../../features/admin/SeasonPicker";
import { DialogSwitch, useDialog, type DialogControl } from "../../features/admin/useDialog";
import { onSubmit } from "../../features/AuthCard";
import { TextArea } from "../../features/TextArea";
import { de } from "../../i18n/de";
import { formatDay } from "../../lib/format";
import { euroInput, parseEuro } from "../../lib/money";
import { Badge, Button, Card, CardBody, CardHeader, CardTitle, DialogCancel, DialogContent, DropdownMenuItem, EmptyState, Field, FormError, Query, Select, Skeleton, TD, TH, TR, useToast } from "../../ui";

const t = de.admin.costShares;
const common = de.admin;

type Dialogs = { edit: TeamCostShare };

const statusTone = { open: "warning", paid: "success", waived: "neutral" } as const;

export default function CostShares() {
  const query = useAdminCostShares(useSeasonParam());
  const dialog = useDialog<Dialogs>();
  return (
    <div className="flex flex-col gap-4">
      <p className="max-w-prose text-sm text-muted">{t.intro}</p>
      <Query query={query} loading={<Skeleton className="h-64" />}>
        {(data) =>
          !data.season ? (
            <EmptyState title={t.noSeason} />
          ) : (
            <>
              <SeasonPicker seasons={data.seasons} value={data.season.id} />
              <AmountCard key={`${data.season.id}:${data.amountCents}`} season={data.season.id} cents={data.amountCents} />
              {data.amountCents === null && <p className="text-sm font-medium">{t.noAmount}</p>}
              <CostShareTable teams={data.teams} hasAmount={!!data.amountCents} dach={data.season.dach2027} dialog={dialog} />
              <DialogSwitch dialog={dialog} views={{ edit: (row) => <CostShareDialog season={data.season!} row={row} onDone={dialog.close} /> }} />
            </>
          )
        }
      </Query>
    </div>
  );
}

function AmountCard({ season, cents }: { season: number; cents: number | null }) {
  const set = useSetCostShareAmount();
  const toast = useToast();
  const initial = cents === null ? "" : euroInput(cents);
  const [amount, setAmount] = useState(initial);
  const [invalid, setInvalid] = useState<string>();

  const save = () => {
    const next = amount.trim() === "" ? null : parseEuro(amount);
    if (amount.trim() !== "" && next === null) {
      setInvalid(t.amountInvalid);
      return;
    }
    setInvalid(undefined);
    set.mutate({ season, amountCents: next }, { onSuccess: () => toast({ title: t.amountSaved, tone: "success" }) });
  };

  return (
    <Card className="max-w-xl">
      <CardHeader>
        <CardTitle>{t.amountTitle}</CardTitle>
      </CardHeader>
      <CardBody>
        <form className="flex flex-col gap-3" onSubmit={onSubmit(save)}>
          <div className="flex flex-wrap items-start gap-3">
            <Field
              className="min-w-40 flex-1"
              label={t.amountLabel}
              inputMode="decimal"
              value={amount}
              hint={t.amountHint}
              error={invalid ?? fieldError(set.error, "amountCents")}
              onChange={(e) => setAmount(e.target.value)}
            />
            <Button type="submit" className="mt-6" disabled={set.isPending || amount === initial}>
              {common.save}
            </Button>
          </div>
          <FormError>{formError(set.error, ["amountCents"])}</FormError>
        </form>
      </CardBody>
    </Card>
  );
}

function CostShareTable({ teams, hasAmount, dach, dialog }: { teams: TeamCostShare[]; hasAmount: boolean; dach: boolean | undefined; dialog: DialogControl<Dialogs> }) {
  if (teams.length === 0) return <EmptyState title={t.empty} />;
  return (
    <AdminTable
      head={
        <>
          <TH align="left">{t.teamCol}</TH>
          <TH align="left" className="max-sm:hidden">
            {de.levels(dach).one}
          </TH>
          <TH align="left">{t.statusCol}</TH>
        </>
      }
    >
      <tbody>
        {teams.map((row) => (
          <TR key={row.team.id}>
            <TD align="left" wrap>
              <div className="font-medium">{row.team.name}</div>
              {row.note && <div className="text-xs text-muted">{row.note}</div>}
            </TD>
            <TD align="left" className="max-sm:hidden">
              {de.levels(dach).name(row.division)}
            </TD>
            <TD align="left" wrap>
              {(hasAmount || row.status !== "open") && <Badge tone={statusTone[row.status]}>{t.statuses[row.status]}</Badge>}
              {row.paidOn && <div className="text-xs text-muted">{t.paidOn(formatDay(row.paidOn) ?? row.paidOn)}</div>}
            </TD>
            <TD>
              <RowMenu label={t.actionsFor(row.team.name)}>
                <DropdownMenuItem onSelect={() => dialog.open("edit", row)}>{t.edit}</DropdownMenuItem>
              </RowMenu>
            </TD>
          </TR>
        ))}
      </tbody>
    </AdminTable>
  );
}

function CostShareDialog({ season, row, onDone }: { season: { id: number; name: string }; row: TeamCostShare; onDone: () => void }) {
  const set = useSetCostShare();
  const toast = useToast();
  const initial = { status: row.status, paidOn: row.paidOn ?? "", note: row.note ?? "" };
  const [status, setStatus] = useState<CostShareStatus>(initial.status);
  const [paidOn, setPaidOn] = useState(initial.paidOn);
  const [note, setNote] = useState(initial.note);
  const dirty = status !== initial.status || paidOn !== initial.paidOn || note !== initial.note;

  const save = () =>
    set.mutate(
      { season: season.id, team: row.team.id, status, paidOn: status === "paid" && paidOn ? paidOn : null, note: note.trim() || null },
      {
        onSuccess: () => {
          toast({ title: t.saved, tone: "success" });
          onDone();
        },
      },
    );

  return (
    <DialogContent title={t.editTitle(row.team.name)} description={t.editIntro(season.name)} dirty={dirty}>
      <form className="flex flex-col gap-4" onSubmit={onSubmit(save)}>
        <Select
          label={t.statusLabel}
          value={status}
          onValueChange={(v) => setStatus(v as CostShareStatus)}
          className="w-full"
          options={Object.entries(t.statuses).map(([value, label]) => ({ value, label }))}
        />
        {status === "paid" && (
          <Field label={t.paidOnLabel} type="date" value={paidOn} error={fieldError(set.error, "paidOn")} onChange={(e) => setPaidOn(e.target.value)} />
        )}
        <TextArea label={t.noteLabel} hint={t.noteHint} maxLength={500} value={note} error={fieldError(set.error, "note")} onChange={(e) => setNote(e.target.value)} />
        <FormError>{formError(set.error, ["status", "paidOn", "note"])}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{common.cancel}</DialogCancel>
          <Button type="submit" disabled={set.isPending}>
            {common.save}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}
