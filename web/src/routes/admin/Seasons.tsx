import { CalendarPlus } from "lucide-react";
import { useState } from "react";
import {
  useAdminSeasons,
  useCreateSeason,
  useDeleteSeason,
  useMakeCurrent,
  useSetCompetitionFormat,
  useUpdateSeason,
  type AdminSeason,
  type CompetitionFormat,
  type SeasonSettings,
} from "../../api/admin";
import { useSetSeasonFormat, type CardSet, type SeasonFormat } from "../../api/adminSeasonFormat";
import { fieldError, formError } from "../../api/client";
import { AdminTable, DangerItem, RowMenu } from "../../features/admin/AdminTable";
import { ConfirmDialog } from "../../features/admin/ConfirmDialog";
import { ImportedBadge } from "../../features/admin/Imported";
import { DialogSwitch, useDialog, type DialogControl } from "../../features/admin/useDialog";
import { onSubmit } from "../../features/AuthCard";
import { TextArea } from "../../features/TextArea";
import { de } from "../../i18n/de";
import { formatDay } from "../../lib/format";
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

const t = de.admin.seasons;
const f = de.admin.seasonFormat;
const common = de.admin;

// The settings a new season starts from when there is none to copy: the
// rulebook's current model (two direct moves) and the original's ELO.
const defaults: SeasonSettings = {
  name: "",
  startsOn: "",
  playoffDivisions: 2,
  directMoves: 2,
  startElo: 1200,
  kFactor: 32,
  eloIncludesPlayoffs: true,
  matchesPerDay: 0,
};

type Dialogs = { create: SeasonSettings; edit: AdminSeason; format: AdminSeason; competition: AdminSeason; delete: AdminSeason };

const competitionFormats: CompetitionFormat[] = ["legacy", "dach2027"];

const inUse = (s: AdminSeason) => s.counts.teams + s.counts.matchdays + s.counts.matches + s.counts.news > 0;

// Seasons is /admin/saisons: every season with its rules and ELO settings,
// new seasons, the current one, and deleting a season that is still empty.
export default function Seasons() {
  const query = useAdminSeasons();
  const dialog = useDialog<Dialogs>();
  const create = () => {
    const newest = query.data?.seasons[0];
    dialog.open("create", newest ? { ...newest, name: "", startsOn: "" } : defaults);
  };
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <p className="max-w-prose text-sm text-muted">{t.intro}</p>
        <Button onClick={create} disabled={query.isPending} className="self-start">
          <CalendarPlus />
          {t.add}
        </Button>
      </div>
      <Query query={query} loading={<Skeleton className="h-64" />}>
        {(data) => (
          <>
            <SeasonTable seasons={data.seasons} dialog={dialog} />
            <DialogSwitch
              dialog={dialog}
              views={{
                create: (from) => <SeasonDialog initial={from} onDone={dialog.close} />,
                edit: (season) => <SeasonDialog season={season} initial={season} onDone={dialog.close} />,
                format: (season) => <FormatDialog season={season} sets={data.sets} onDone={dialog.close} />,
                competition: (season) => <CompetitionDialog season={season} onDone={dialog.close} />,
                delete: (season) => <DeleteDialog season={season} onDone={dialog.close} />,
              }}
            />
          </>
        )}
      </Query>
    </div>
  );
}

function SeasonTable({ seasons, dialog }: { seasons: AdminSeason[]; dialog: DialogControl<Dialogs> }) {
  const makeCurrent = useMakeCurrent();
  const toast = useToast();
  if (seasons.length === 0) return <EmptyState title={t.empty} />;
  const current = (s: AdminSeason) =>
    makeCurrent.mutate(s.id, {
      onSuccess: () => toast({ title: t.madeCurrent(s.name), tone: "success" }),
      onError: (err) => toast({ title: err.message, tone: "danger" }),
    });
  return (
    <AdminTable
      head={
        <>
          <TH align="left">{t.seasonCol}</TH>
          <TH align="left" className="max-md:hidden">
            {t.rulesCol}
          </TH>
          <TH align="left" className="max-sm:hidden">
            {t.contentCol}
          </TH>
        </>
      }
    >
      <tbody>
        {seasons.map((s) => (
          <TR key={s.id}>
            <TD align="left" wrap>
              <div className="flex flex-wrap items-center gap-2 font-medium">
                {s.name}
                {s.current && <Badge tone="accent">{common.current}</Badge>}
                {s.imported && <ImportedBadge hint={t.importedHint} />}
              </div>
              <div className="text-xs text-muted">{s.startsOn ? t.startsOn(formatDay(s.startsOn) ?? s.startsOn) : t.noStart}</div>
              {s.competitionFormat === "legacy" && (
                <div className="mt-1 text-xs text-muted md:hidden">{t.rulesSummary(s.playoffDivisions, s.directMoves)}</div>
              )}
              {s.competitionFormat !== "legacy" && (
                <Badge tone="amethyst" className="mt-1 md:hidden">
                  {t.competitionNames[s.competitionFormat]}
                </Badge>
              )}
            </TD>
            <TD align="left" wrap className="text-sm max-md:hidden">
              {s.competitionFormat === "legacy" && <div>{t.rulesSummary(s.playoffDivisions, s.directMoves)}</div>}
              <div className="text-xs text-muted">{t.eloSummary(s.startElo, s.kFactor, s.competitionFormat === "dach2027" || s.eloIncludesPlayoffs)}</div>
              <div className="text-xs text-muted">{formatSummary(s.format)}</div>
              <div className="text-xs text-muted">{t.competitionNames[s.competitionFormat]}</div>
            </TD>
            <TD align="left" wrap className="text-sm text-muted max-sm:hidden">
              {t.counts(s.counts)}
            </TD>
            <TD>
              <RowMenu label={common.actionsFor(s.name)}>
                <DropdownMenuItem onSelect={() => dialog.open("edit", s)}>{common.edit}</DropdownMenuItem>
                <DropdownMenuItem onSelect={() => dialog.open("format", s)}>{f.menu}</DropdownMenuItem>
                <DropdownMenuItem onSelect={() => dialog.open("competition", s)}>{t.competitionMenu}</DropdownMenuItem>
                {!s.current && <DropdownMenuItem onSelect={() => current(s)}>{t.makeCurrent}</DropdownMenuItem>}
                <DropdownMenuSeparator />
                <DangerItem blocked={inUse(s) ? t.inUse : undefined} onSelect={() => dialog.open("delete", s)}>
                  {common.delete}
                </DangerItem>
              </RowMenu>
            </TD>
          </TR>
        ))}
      </tbody>
    </AdminTable>
  );
}

// The form keeps numbers as typed; they are checked on submit (and again by the API).
type Form = Record<"name" | "startsOn" | "playoffDivisions" | "startElo" | "kFactor" | "matchesPerDay", string> & {
  directMoves: 1 | 2;
  eloIncludesPlayoffs: boolean;
  current: boolean;
  competitionFormat: CompetitionFormat;
};

const toForm = (s: SeasonSettings): Form => ({
  name: s.name,
  startsOn: s.startsOn,
  playoffDivisions: String(s.playoffDivisions),
  directMoves: s.directMoves,
  startElo: String(s.startElo),
  kFactor: String(s.kFactor),
  eloIncludesPlayoffs: s.eloIncludesPlayoffs,
  matchesPerDay: String(s.matchesPerDay),
  current: false,
  competitionFormat: "competitionFormat" in s ? (s as AdminSeason).competitionFormat : "legacy",
});

const seasonFields = ["name", "startsOn", "playoffDivisions", "startElo", "kFactor", "matchesPerDay", "competitionFormat"];

function SeasonDialog({ season, initial, onDone }: { season?: AdminSeason; initial: SeasonSettings; onDone: () => void }) {
  const createSeason = useCreateSeason();
  const updateSeason = useUpdateSeason();
  const toast = useToast();
  const [form, setForm] = useState<Form>(() => toForm(initial));
  const set = <K extends keyof Form>(key: K, value: Form[K]) => setForm((f) => ({ ...f, [key]: value }));
  const pending = createSeason.isPending || updateSeason.isPending;
  const err = season ? updateSeason.error : createSeason.error;
  const dirty = JSON.stringify(form) !== JSON.stringify(toForm(initial));

  const dach = form.competitionFormat === "dach2027";

  const save = () => {
    const settings: SeasonSettings = {
      name: form.name,
      startsOn: form.startsOn,
      playoffDivisions: dach ? initial.playoffDivisions : Number(form.playoffDivisions),
      directMoves: form.directMoves,
      startElo: Number(form.startElo),
      kFactor: Number(form.kFactor),
      eloIncludesPlayoffs: form.eloIncludesPlayoffs,
      matchesPerDay: Number(form.matchesPerDay),
    };
    const done = (title: string) => () => {
      toast({ title, tone: "success" });
      onDone();
    };
    if (season) updateSeason.mutate({ id: season.id, ...settings }, { onSuccess: done(t.saved) });
    else createSeason.mutate({ ...settings, current: form.current, competitionFormat: form.competitionFormat }, { onSuccess: done(t.created) });
  };

  return (
    <DialogContent
      title={season ? t.editTitle(season.name) : t.createTitle}
      description={season ? t.editIntro : t.createIntro}
      className="max-h-[calc(100dvh-2rem)] overflow-y-auto"
      dirty={dirty}
    >
      <form className="flex flex-col gap-4" onSubmit={onSubmit(save)}>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t.nameLabel} required maxLength={60} placeholder={t.namePlaceholder} value={form.name} error={fieldError(err, "name")} onChange={(e) => set("name", e.target.value)} />
          <Field label={t.startLabel} type="date" required value={form.startsOn} error={fieldError(err, "startsOn")} onChange={(e) => set("startsOn", e.target.value)} />
        </div>
        {!season && (
          <>
            <Select
              label={t.competitionLabel}
              value={form.competitionFormat}
              onValueChange={(v) => set("competitionFormat", v as CompetitionFormat)}
              options={competitionFormats.map((c) => ({ value: c, label: t.competitionNames[c] }))}
              className="w-full"
            />
            <p className="-mt-3 text-xs text-muted">{t.competitionHints[form.competitionFormat]}</p>
          </>
        )}
        {!dach && (
          <fieldset className="flex flex-col gap-4">
            <legend className="mb-1 text-sm font-semibold">{t.rulesLegend}</legend>
            <Field
              label={t.playoffDivisionsLabel}
              type="number"
              inputMode="numeric"
              min={0}
              max={10}
              required
              value={form.playoffDivisions}
              error={fieldError(err, "playoffDivisions")}
              onChange={(e) => set("playoffDivisions", e.target.value)}
              hint={t.playoffDivisionsHint}
            />
            <Select
              label={t.directMovesLabel}
              value={String(form.directMoves)}
              onValueChange={(v) => set("directMoves", v === "1" ? 1 : 2)}
              options={([1, 2] as const).map((n) => ({ value: String(n), label: t.directMovesOptions[n] }))}
              className="w-full"
            />
            <p className="-mt-3 text-xs text-muted">{t.directMovesHint}</p>
          </fieldset>
        )}
        <fieldset className="flex flex-col gap-4">
          <legend className="mb-1 text-sm font-semibold">{t.eloLegend}</legend>
          <div className="grid grid-cols-2 gap-4">
            <Field
              label={t.startEloLabel}
              type="number"
              inputMode="numeric"
              min={1}
              max={5000}
              required
              value={form.startElo}
              error={fieldError(err, "startElo")}
              onChange={(e) => set("startElo", e.target.value)}
            />
            <Field
              label={t.kFactorLabel}
              type="number"
              inputMode="numeric"
              min={1}
              max={200}
              required
              value={form.kFactor}
              error={fieldError(err, "kFactor")}
              onChange={(e) => set("kFactor", e.target.value)}
            />
          </div>
          {!dach && (
            <label className="flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                className="size-4 accent-[var(--accent)]"
                checked={form.eloIncludesPlayoffs}
                onChange={(e) => set("eloIncludesPlayoffs", e.target.checked)}
              />
              {t.eloPlayoffsLabel}
            </label>
          )}
        </fieldset>
        <Field
          label={t.matchesPerDayLabel}
          type="number"
          inputMode="numeric"
          min={0}
          max={20}
          required
          value={form.matchesPerDay}
          error={fieldError(err, "matchesPerDay")}
          onChange={(e) => set("matchesPerDay", e.target.value)}
          hint={t.matchesPerDayHint}
        />
        {!season && (
          <label className="flex items-center gap-2 text-sm">
            <input type="checkbox" className="size-4 accent-[var(--accent)]" checked={form.current} onChange={(e) => set("current", e.target.checked)} />
            {t.currentLabel}
          </label>
        )}
        <FormError>{formError(err, seasonFields)}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{common.cancel}</DialogCancel>
          <Button type="submit" disabled={pending}>
            {season ? common.save : common.create}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}

function formatSummary(format: SeasonFormat) {
  const parts = [format.legalSets === null ? f.summaryCore : f.summarySets(format.legalSets.length)];
  if (format.bannedCards.length > 0) parts.push(f.summaryBanned(format.bannedCards.length));
  return parts.join(" · ");
}

const formatFields = ["legalSets", "bannedCards"];

function FormatDialog({ season, sets, onDone }: { season: AdminSeason; sets: CardSet[]; onDone: () => void }) {
  const save = useSetSeasonFormat();
  const toast = useToast();
  const initial = { core: season.format.legalSets === null, sets: season.format.legalSets ?? [], banned: season.format.bannedCards.join("\n") };
  const [form, setForm] = useState(initial);
  const [invalid, setInvalid] = useState<string>();
  const dirty = JSON.stringify(form) !== JSON.stringify(initial);
  const toggle = (code: string, on: boolean) =>
    setForm((x) => ({ ...x, sets: on ? [...x.sets, code] : x.sets.filter((c) => c !== code) }));
  const submit = () => {
    if (!form.core && form.sets.length === 0) return setInvalid(f.pickSets);
    setInvalid(undefined);
    save.mutate(
      {
        id: season.id,
        legalSets: form.core ? null : form.sets,
        bannedCards: form.banned.split("\n").map((line) => line.trim()).filter(Boolean),
      },
      {
        onSuccess: () => {
          toast({ title: f.saved, tone: "success" });
          onDone();
        },
      },
    );
  };
  const radio = (core: boolean, label: string, hint: string) => (
    <label className="flex items-start gap-2 text-sm">
      <input type="radio" name="format-mode" className="mt-0.5 size-4 accent-[var(--accent)]" checked={form.core === core} onChange={() => setForm((x) => ({ ...x, core }))} />
      <span>
        <span className="font-medium">{label}</span>
        <span className="block text-xs text-muted">{hint}</span>
      </span>
    </label>
  );
  return (
    <DialogContent title={f.title(season.name)} description={season.competitionFormat === "dach2027" ? f.introDach : f.intro} className="max-h-[calc(100dvh-2rem)] overflow-y-auto" dirty={dirty}>
      <form className="flex flex-col gap-4" onSubmit={onSubmit(submit)}>
        <fieldset className="flex flex-col gap-3">
          <legend className="mb-1 text-sm font-semibold">{f.mode}</legend>
          {radio(true, f.core, f.coreHint)}
          {radio(false, f.sets, f.setsHint)}
        </fieldset>
        {!form.core && (
          <fieldset className="flex flex-col gap-2">
            <legend className="mb-1 text-sm font-semibold">{f.setsLegend}</legend>
            {sets.length === 0 ? (
              <p className="text-sm text-muted">{f.noSets}</p>
            ) : (
              <div className="grid max-h-60 gap-x-4 gap-y-2 overflow-y-auto sm:grid-cols-2">
                {sets.map((set) => (
                  <label key={set.code} className="flex items-center gap-2 text-sm">
                    <input type="checkbox" className="size-4 shrink-0 accent-[var(--accent)]" checked={form.sets.includes(set.code)} onChange={(e) => toggle(set.code, e.target.checked)} />
                    <span className="min-w-0 break-words">{f.setLabel(set.code, set.name)}</span>
                  </label>
                ))}
              </div>
            )}
            {(invalid ?? fieldError(save.error, "legalSets")) && (
              <p role="alert" className="text-xs text-danger">
                {invalid ?? fieldError(save.error, "legalSets")}
              </p>
            )}
          </fieldset>
        )}
        <TextArea
          label={f.banned}
          hint={f.bannedHint}
          rows={4}
          value={form.banned}
          error={fieldError(save.error, "bannedCards")}
          onChange={(e) => setForm((x) => ({ ...x, banned: e.target.value }))}
        />
        <FormError>{formError(save.error, formatFields)}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{common.cancel}</DialogCancel>
          <Button type="submit" disabled={save.isPending}>
            {common.save}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}

function CompetitionDialog({ season, onDone }: { season: AdminSeason; onDone: () => void }) {
  const save = useSetCompetitionFormat();
  const toast = useToast();
  const [value, setValue] = useState<CompetitionFormat>(season.competitionFormat);
  const submit = () =>
    save.mutate(
      { id: season.id, competitionFormat: value },
      {
        onSuccess: () => {
          toast({ title: t.competitionSaved, tone: "success" });
          onDone();
        },
      },
    );
  return (
    <DialogContent title={t.competitionTitle(season.name)} description={t.competitionIntro} dirty={value !== season.competitionFormat}>
      <form className="flex flex-col gap-4" onSubmit={onSubmit(submit)}>
        <fieldset className="flex flex-col gap-3">
          <legend className="sr-only">{t.competitionLabel}</legend>
          {competitionFormats.map((c) => (
            <label key={c} className="flex items-start gap-2 text-sm">
              <input
                type="radio"
                name="competition-format"
                className="mt-0.5 size-4 accent-[var(--accent)]"
                checked={value === c}
                onChange={() => setValue(c)}
              />
              <span>
                <span className="font-medium">{t.competitionNames[c]}</span>
                <span className="block text-xs text-muted">{t.competitionHints[c]}</span>
              </span>
            </label>
          ))}
        </fieldset>
        <FormError>{save.error?.message}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{common.cancel}</DialogCancel>
          <Button type="submit" disabled={save.isPending || value === season.competitionFormat}>
            {common.save}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}

function DeleteDialog({ season, onDone }: { season: AdminSeason; onDone: () => void }) {
  const deleteSeason = useDeleteSeason();
  const toast = useToast();
  return (
    <ConfirmDialog
      title={t.deleteConfirm(season.name)}
      description={t.deleteHint}
      action={common.delete}
      pending={deleteSeason.isPending}
      error={deleteSeason.error?.message}
      onConfirm={() =>
        deleteSeason.mutate(season.id, {
          onSuccess: () => {
            toast({ title: t.deleted, tone: "success" });
            onDone();
          },
        })
      }
    />
  );
}
