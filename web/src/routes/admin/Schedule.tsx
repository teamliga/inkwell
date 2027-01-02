import { CalendarPlus, Wand2 } from "lucide-react";
import { useState } from "react";
import { Link, useSearchParams } from "react-router";
import {
  useAdminSchedule,
  useCreateScheduledMatch,
  useDeleteScheduledMatch,
  useGenerateSchedule,
  useSchedulePreview,
  useUpdateScheduledMatch,
  type AdminSchedule,
  type MatchSettings,
  type PlannedMatch,
  type RoundRobinCheck,
  type ScheduleMatch,
} from "../../api/adminSchedule";
import { fieldError, formError } from "../../api/client";
import { AdminTable, DangerItem, RowMenu } from "../../features/admin/AdminTable";
import { ConfirmDialog } from "../../features/admin/ConfirmDialog";
import { ImportedBadge } from "../../features/admin/Imported";
import { inSeason, SeasonPicker, useSeasonParam } from "../../features/admin/SeasonPicker";
import { DialogSwitch, useDialog, type DialogControl } from "../../features/admin/useDialog";
import { onSubmit } from "../../features/AuthCard";
import { de } from "../../i18n/de";
import { formatDay, formatDayRange, formatMatchDate } from "../../lib/format";
import {
  Badge,
  Button,
  Card,
  DialogCancel,
  DialogClose,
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
  TGroup,
  TH,
  TR,
  useToast,
} from "../../ui";

const t = de.admin.schedule;
const common = de.admin;

type Data = AdminSchedule;
type Season = NonNullable<Data["season"]>;

type Dialogs = { create: void; edit: ScheduleMatch; delete: ScheduleMatch; generate: number };

const divisionsOf = (data: Data) => [...new Set(data.teams.map((team) => team.division))].sort((a, b) => a - b);

const positiveInt = (v: string | null) => (v && /^\d+$/.test(v) && Number(v) > 0 ? Number(v) : undefined);

export default function Schedule() {
  const query = useAdminSchedule(useSeasonParam());
  const dialog = useDialog<Dialogs>();
  const [params, setParams] = useSearchParams();
  const division = positiveInt(params.get("division"));
  const data = query.data;
  const season = data?.season;

  const pickDivision = (v: string) => {
    const next = new URLSearchParams(params);
    if (v === "all") next.delete("division");
    else next.set("division", v);
    setParams(next, { replace: true });
  };

  return (
    <div className="flex flex-col gap-4">
      <p className="max-w-prose text-sm text-muted">{t.intro}</p>
      <Query query={query} loading={<Skeleton className="h-64" />}>
        {(data) =>
          !data.season ? (
            <EmptyState title={t.noSeason} />
          ) : (
            <>
              <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
                <div className="flex flex-wrap gap-3">
                  <SeasonPicker seasons={data.seasons} value={data.season.id} resets={["division"]} />
                  <Select
                    label={de.levels(data.season.dach2027).one}
                    value={division ? String(division) : "all"}
                    onValueChange={pickDivision}
                    options={[{ value: "all", label: de.levels(data.season.dach2027).all }, ...divisionsOf(data).map((n) => ({ value: String(n), label: de.levels(data.season?.dach2027).name(n) }))]}
                  />
                </div>
                {data.matchdays.length > 0 && (
                  <div className="flex flex-wrap gap-2">
                    <Button variant="secondary" onClick={() => dialog.open("generate", division ?? divisionsOf(data)[0] ?? 1)}>
                      <Wand2 />
                      {t.generateButton}
                    </Button>
                    <Button onClick={() => dialog.open("create")}>
                      <CalendarPlus />
                      {t.add}
                    </Button>
                  </div>
                )}
              </div>
              {data.matchdays.length === 0 ? (
                <EmptyState title={t.noMatchdays}>
                  <Link to={inSeason("/admin/spieltage", data.season)}>{t.toMatchdays}</Link>
                </EmptyState>
              ) : (
                <MatchTable data={data} season={data.season} division={division} dialog={dialog} />
              )}
            </>
          )
        }
      </Query>
      {data && season && (
        <DialogSwitch
          dialog={dialog}
          views={{
            create: () => <MatchDialog data={data} season={season} division={division} onDone={dialog.close} />,
            edit: (m) => <MatchDialog data={data} season={season} match={m} onDone={dialog.close} />,
            delete: (m) => <DeleteDialog match={m} onDone={dialog.close} />,
            generate: (d) => <GenerateDialog data={data} season={season} initial={d} onDone={dialog.close} />,
          }}
        />
      )}
    </div>
  );
}

type Group = { key: string; label: string; matches: ScheduleMatch[] };

// One group per matchday, then per knockout stage, in the order the API lists them.
function groups(data: Data, matches: ScheduleMatch[]): Group[] {
  const byKey = new Map<string, Group>();
  for (const m of matches) {
    const key = m.matchdayId != null ? `md${m.matchdayId}` : m.stage;
    let g = byKey.get(key);
    if (!g) {
      const md = data.matchdays.find((x) => x.id === m.matchdayId);
      const label = md ? t.matchdayGroup(md.no, formatDayRange(md.dateFrom || null, md.dateTo || null)) : (m.stageLabel ?? m.stage);
      g = { key, label, matches: [] };
      byKey.set(key, g);
    }
    g.matches.push(m);
  }
  return [...byKey.values()];
}

const hasAnyResult = (m: ScheduleMatch) => m.hasResult || m.official || m.published;

const blockedDelete = (m: ScheduleMatch) =>
  hasAnyResult(m) ? t.hasResult : m.games > 0 ? t.hasGames : m.decks > 0 ? t.hasDecks : undefined;

function MatchTable({ data, season, division, dialog }: { data: Data; season: Season; division?: number; dialog: DialogControl<Dialogs> }) {
  const matches = division ? data.matches.filter((m) => m.teamA.division === division) : data.matches;
  if (matches.length === 0) return <EmptyState title={division ? t.emptyDivision(de.levels(season.dach2027).one) : t.empty} />;
  return (
    <AdminTable
      head={
        <>
          <TH align="left">{t.matchCol}</TH>
          <TH align="left" className="max-sm:hidden">
            {t.dateCol}
          </TH>
          <TH align="left" className="max-md:hidden">
            {t.crewCol}
          </TH>
        </>
      }
    >
      {groups(data, matches).map((g) => (
        <tbody key={g.key}>
          <TGroup cols={4}>{g.label}</TGroup>
          {g.matches.map((m) => {
            const date = (m.scheduledAt && formatMatchDate(m.scheduledAt)) || t.noDate;
            return (
              <TR key={m.id}>
                <TD align="left" wrap>
                  <div className="font-medium">{t.pairing(m.teamA.name, m.teamB.name)}</div>
                  <div className="text-xs text-muted sm:hidden">{date}</div>
                  <MatchBadges match={m} reportBy={data.matchdays.find((md) => md.id === m.matchdayId)?.reportBy} />
                </TD>
                <TD align="left" className="text-sm max-sm:hidden">
                  {m.scheduledAt ? date : <span className="text-muted">{date}</span>}
                </TD>
                <TD align="left" wrap className="text-sm text-muted max-md:hidden">
                  {m.judge && <div>{t.judge(m.judge.name)}</div>}
                  {m.streamer && <div>{t.streamer(m.streamer.name)}</div>}
                  {!m.judge && !m.streamer && "–"}
                </TD>
                <TD>
                  <RowMenu label={t.actionsFor(m.teamA.name, m.teamB.name)}>
                    {m.stage === "regular" ? (
                      <DropdownMenuItem onSelect={() => dialog.open("edit", m)}>{common.edit}</DropdownMenuItem>
                    ) : (
                      <DropdownMenuItem asChild>
                        <Link to={inSeason("/admin/playoffs", season)} className="text-inherit">
                          {t.toPlayoffs}
                        </Link>
                      </DropdownMenuItem>
                    )}
                    <DropdownMenuItem asChild>
                      <Link to={`/admin/ergebnisse/${m.id}`} className="text-inherit">
                        {t.enterResult}
                      </Link>
                    </DropdownMenuItem>
                    {m.stage === "regular" && (
                      <>
                        <DropdownMenuSeparator />
                        <DangerItem blocked={blockedDelete(m)} onSelect={() => dialog.open("delete", m)}>
                          {common.delete}
                        </DangerItem>
                      </>
                    )}
                  </RowMenu>
                </TD>
              </TR>
            );
          })}
        </tbody>
      ))}
    </AdminTable>
  );
}

function MatchBadges({ match: m, reportBy }: { match: ScheduleMatch; reportBy?: string }) {
  const badges = [
    m.dateOverdue && (
      <Badge key="overdue" tone="warning" title={reportBy ? t.dateOverdueHint(formatDay(reportBy) ?? reportBy) : undefined}>
        {t.dateOverdue}
      </Badge>
    ),
    m.published && <Badge key="published" tone="success">{t.published}</Badge>,
    m.hasResult && <Badge key="result" tone="accent">{t.result}</Badge>,
    m.isLive && !m.inReview && <Badge key="live" tone="danger">{t.live}</Badge>,
    m.inReview && <Badge key="review" tone="warning">{de.status.review}</Badge>,
    m.featured && <Badge key="featured" tone="amethyst">{t.featured}</Badge>,
    m.blindMode && <Badge key="blind" tone="steel">{t.blind}</Badge>,
    m.imported && <ImportedBadge key="imported" hint={t.importedHint} />,
  ].filter(Boolean);
  return badges.length > 0 && <div className="mt-1 flex flex-wrap gap-1">{badges}</div>;
}

type Form = {
  matchday: string;
  teamA: string;
  teamB: string;
  date: string;
  time: string;
  streamUrl: string;
  vodUrl: string;
  featured: boolean;
  blindMode: boolean;
  judge: string;
  streamer: string;
};

const NOBODY = "none";

function formOf(m: ScheduleMatch | undefined): Form {
  return {
    matchday: m?.matchdayId != null ? String(m.matchdayId) : "",
    teamA: m ? String(m.teamA.id) : "",
    teamB: m ? String(m.teamB.id) : "",
    date: m?.matchDate?.slice(0, 10) ?? "",
    time: m?.matchDate?.slice(11, 16) ?? "",
    streamUrl: m?.streamUrl ?? "",
    vodUrl: m?.vodUrl ?? "",
    featured: m?.featured ?? false,
    blindMode: m?.blindMode ?? false,
    judge: m?.judge ? String(m.judge.id) : NOBODY,
    streamer: m?.streamer ? String(m.streamer.id) : NOBODY,
  };
}

const idOrNull = (v: string) => (v === "" || v === NOBODY ? null : Number(v));

function bodyOf(f: Form): MatchSettings {
  return {
    matchday: idOrNull(f.matchday),
    teamA: idOrNull(f.teamA),
    teamB: idOrNull(f.teamB),
    scheduledAt: f.date ? `${f.date}T${f.time}` : null,
    streamUrl: f.streamUrl.trim() || null,
    vodUrl: f.vodUrl.trim() || null,
    featured: f.featured,
    blindMode: f.blindMode,
    judge: idOrNull(f.judge),
    streamer: idOrNull(f.streamer),
  };
}

// Someone assigned earlier stays choosable after losing the role.
function accountOptions(list: Data["judges"], current: ScheduleMatch["judge"]) {
  const all = current && !list.some((a) => a.id === current.id) ? [...list, current] : list;
  return [{ value: NOBODY, label: t.nobody }, ...all.map((a) => ({ value: String(a.id), label: a.name }))];
}

const fields = ["matchday", "teamA", "teamB", "scheduledAt", "streamUrl", "vodUrl", "judge", "streamer"];

function MatchDialog({ data, season, match, division, onDone }: { data: Data; season: Season; match?: ScheduleMatch; division?: number; onDone: () => void }) {
  const createMatch = useCreateScheduledMatch();
  const updateMatch = useUpdateScheduledMatch();
  const toast = useToast();
  const [initial] = useState(() => formOf(match));
  const [form, setForm] = useState(initial);
  const [timeMissing, setTimeMissing] = useState(false);
  const set = <K extends keyof Form>(key: K, value: Form[K]) => setForm((f) => ({ ...f, [key]: value }));
  const pending = createMatch.isPending || updateMatch.isPending;
  const err = match ? updateMatch.error : createMatch.error;
  const dirty = JSON.stringify(form) !== JSON.stringify(initial);
  const locked = !!match && (hasAnyResult(match) || match.games > 0 || match.decks > 0);

  const md = data.matchdays.find((x) => String(x.id) === form.matchday);
  const dates = md ? formatDayRange(md.dateFrom || null, md.dateTo || null) : null;
  const teamA = data.teams.find((x) => String(x.id) === form.teamA);
  const shown = division ? data.teams.filter((x) => x.division === division) : data.teams;
  const teamGroups = (teams: Data["teams"]) =>
    [...new Set(teams.map((x) => x.division))].map((d) => ({
      label: de.levels(season.dach2027).name(d),
      options: teams.filter((x) => x.division === d).map((x) => ({ value: String(x.id), label: x.name })),
    }));
  const optionsB = teamA ? data.teams.filter((x) => x.division === teamA.division && x.id !== teamA.id) : shown;

  const pickTeamA = (v: string) => {
    const a = data.teams.find((x) => String(x.id) === v);
    const b = data.teams.find((x) => String(x.id) === form.teamB);
    setForm((f) => ({ ...f, teamA: v, teamB: b && a && (b.division !== a.division || b.id === a.id) ? "" : f.teamB }));
  };

  const save = () => {
    if (form.date && !form.time) {
      setTimeMissing(true);
      return;
    }
    const body = bodyOf(form);
    const done = (title: string) => () => {
      toast({ title, tone: "success" });
      onDone();
    };
    if (match) updateMatch.mutate({ id: match.id, ...body }, { onSuccess: done(t.saved) });
    else createMatch.mutate({ season: season.id, ...body }, { onSuccess: done(t.created) });
  };

  return (
    <DialogContent
      title={match ? t.editTitle(match.teamA.name, match.teamB.name) : t.createTitle}
      description={match ? t.editIntro : t.createIntro(de.levels(season.dach2027).one)}
      dirty={dirty}
      className="max-h-[calc(100dvh-2rem)] overflow-y-auto"
    >
      <form className="flex flex-col gap-4" onSubmit={onSubmit(save)}>
        <div className="flex flex-col gap-1">
          <Select
            label={t.matchdayLabel}
            value={form.matchday}
            onValueChange={(v) => set("matchday", v)}
            placeholder={t.pickMatchday}
            options={data.matchdays.map((x) => ({ value: String(x.id), label: t.matchdayGroup(x.no, formatDayRange(x.dateFrom || null, x.dateTo || null)) }))}
            className="w-full"
          />
          <FieldError message={fieldError(err, "matchday")} />
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="flex flex-col gap-1">
            <Select
              label={t.teamALabel}
              value={form.teamA}
              onValueChange={pickTeamA}
              placeholder={t.pickTeam}
              disabled={locked}
              groups={teamGroups(shown.some((x) => String(x.id) === form.teamA) ? shown : data.teams)}
              className="w-full"
            />
            <FieldError message={fieldError(err, "teamA")} />
          </div>
          <div className="flex flex-col gap-1">
            <Select
              label={t.teamBLabel}
              value={form.teamB}
              onValueChange={(v) => set("teamB", v)}
              placeholder={t.pickTeam}
              disabled={locked}
              groups={teamGroups(optionsB.some((x) => String(x.id) === form.teamB) || !form.teamB ? optionsB : data.teams)}
              className="w-full"
            />
            <FieldError message={fieldError(err, "teamB")} />
          </div>
        </div>
        {locked && <p className="text-xs text-muted">{t.teamsLocked}</p>}
        <div className="grid gap-4 sm:grid-cols-2">
          <Field
            label={t.dateLabel}
            type="date"
            min={md?.dateFrom || undefined}
            max={md?.dateTo || undefined}
            value={form.date}
            hint={dates ? t.dateHint(dates) : undefined}
            error={fieldError(err, "scheduledAt")}
            onChange={(e) => set("date", e.target.value)}
          />
          <Field
            label={t.timeLabel}
            type="time"
            value={form.time}
            error={timeMissing && form.date && !form.time ? t.timeMissing : undefined}
            onChange={(e) => set("time", e.target.value)}
          />
        </div>
        <Field
          label={t.streamLabel}
          type="url"
          inputMode="url"
          placeholder="https://"
          value={form.streamUrl}
          error={fieldError(err, "streamUrl")}
          onChange={(e) => set("streamUrl", e.target.value)}
        />
        <Field
          label={t.vodLabel}
          type="url"
          inputMode="url"
          placeholder="https://"
          value={form.vodUrl}
          error={fieldError(err, "vodUrl")}
          onChange={(e) => set("vodUrl", e.target.value)}
        />
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="flex flex-col gap-1">
            <Select label={t.judgeLabel} value={form.judge} onValueChange={(v) => set("judge", v)} options={accountOptions(data.judges, match?.judge ?? null)} className="w-full" />
            <FieldError message={fieldError(err, "judge")} />
          </div>
          <div className="flex flex-col gap-1">
            <Select
              label={t.streamerLabel}
              value={form.streamer}
              onValueChange={(v) => set("streamer", v)}
              options={accountOptions(data.streamers, match?.streamer ?? null)}
              className="w-full"
            />
            <p className="text-xs text-muted">{t.streamerHint}</p>
            <FieldError message={fieldError(err, "streamer")} />
          </div>
        </div>
        <label className="flex items-center gap-2 text-sm">
          <input type="checkbox" className="size-4 accent-[var(--accent)]" checked={form.featured} onChange={(e) => set("featured", e.target.checked)} />
          {t.featuredLabel}
        </label>
        <label className="flex items-center gap-2 text-sm">
          <input type="checkbox" className="size-4 accent-[var(--accent)]" checked={form.blindMode} onChange={(e) => set("blindMode", e.target.checked)} />
          {t.blindLabel}
        </label>
        <FormError>{formError(err, fields)}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{common.cancel}</DialogCancel>
          <Button type="submit" disabled={pending}>
            {match ? common.save : common.create}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}

// FieldError is a Select's error; Field shows its own.
function FieldError({ message }: { message?: string }) {
  if (!message) return null;
  return (
    <p role="alert" className="text-xs text-danger">
      {message}
    </p>
  );
}

function DeleteDialog({ match, onDone }: { match: ScheduleMatch; onDone: () => void }) {
  const deleteMatch = useDeleteScheduledMatch();
  const toast = useToast();
  return (
    <ConfirmDialog
      title={t.deleteConfirm(match.teamA.name, match.teamB.name)}
      description={t.deleteHint}
      action={common.delete}
      pending={deleteMatch.isPending}
      error={deleteMatch.error?.message}
      onConfirm={() =>
        deleteMatch.mutate(match.id, {
          onSuccess: () => {
            toast({ title: t.deleted, tone: "success" });
            onDone();
          },
        })
      }
    />
  );
}

function PlannedList({ matches, matchdays }: { matches: PlannedMatch[]; matchdays: Data["matchdays"] }) {
  const dates = new Map(matchdays.map((md) => [md.no, formatDayRange(md.dateFrom || null, md.dateTo || null)]));
  return (
    <Card className="overflow-hidden">
      <ul className="max-h-72 divide-y divide-border overflow-y-auto">
        {matches.map((m) => (
          <li key={`${m.matchdayNo}-${m.teamA.id}-${m.teamB.id}`} className="flex gap-3 px-4 py-2 text-sm">
            <span className="w-32 shrink-0">
              {t.matchday(m.matchdayNo)}
              <span className="block text-xs text-muted tabular-nums">{dates.get(m.matchdayNo)}</span>
            </span>
            <span>{t.pairing(m.teamA.name, m.teamB.name)}</span>
          </li>
        ))}
      </ul>
    </Card>
  );
}

function GenerateDialog({ data, season, initial, onDone }: { data: Data; season: Season; initial: number; onDone: () => void }) {
  const [division, setDivision] = useState(initial);
  const preview = useSchedulePreview(season.id, division);
  const apply = useGenerateSchedule();
  const toast = useToast();
  const plan = preview.data;

  const save = () =>
    apply.mutate(
      { season: season.id, division },
      {
        onSuccess: (r) => {
          toast({ title: t.generated(r.matches.length), tone: "success" });
          onDone();
        },
      },
    );

  return (
    <DialogContent title={t.generateTitle} description={t.generateIntro(de.levels(season.dach2027).one)} className="max-h-[calc(100dvh-2rem)] overflow-y-auto">
      <div className="flex flex-col gap-4">
        <Select
          label={de.levels(season.dach2027).one}
          value={String(division)}
          onValueChange={(v) => setDivision(Number(v))}
          options={divisionsOf(data).map((n) => ({ value: String(n), label: de.levels(season.dach2027).name(n) }))}
        />
        {preview.isError ? (
          <p role="alert" className="text-sm text-danger">
            {preview.error.message}
          </p>
        ) : !plan ? (
          <Skeleton className="h-40" />
        ) : (
          <>
            <p className="text-sm">{t.previewSummary(plan.matches.length)}</p>
            {plan.matches.length > 0 && <PlannedList matches={plan.matches} matchdays={data.matchdays} />}
            {plan.skipped > 0 && <p className="text-sm text-muted">{t.skipped(plan.skipped)}</p>}
            {plan.unplaced.length > 0 && (
              <div className="flex flex-col gap-2">
                <p className="text-sm font-medium">{t.unplacedTitle(plan.unplaced.length)}</p>
                <p className="text-xs text-muted">{t.unplacedHint}</p>
                <PlannedList matches={plan.unplaced} matchdays={data.matchdays} />
              </div>
            )}
            {plan.check && <RoundRobinCheckCard check={plan.check} />}
          </>
        )}
        <FormError>{apply.error?.message}</FormError>
        <div className="flex justify-end gap-2">
          <DialogClose asChild>
            <Button variant="secondary">{common.cancel}</Button>
          </DialogClose>
          <Button
            onClick={save}
            disabled={
              !plan ||
              preview.isFetching ||
              apply.isPending ||
              plan.matches.length === 0 ||
              (plan.check !== null && (!plan.check.ok || plan.check.relegationPending))
            }
          >
            {t.apply}
          </Button>
        </div>
      </div>
    </DialogContent>
  );
}

function RoundRobinCheckCard({ check: c }: { check: RoundRobinCheck }) {
  return (
    <Card className="flex flex-col gap-1 p-3 text-sm">
      <p className="font-medium">{t.checkTitle}</p>
      <p className={c.ok ? "text-success" : "text-danger"}>{c.ok ? t.checkOk : t.checkFailed}</p>
      <ul className="text-xs text-muted">
        <li>{t.checkPairs(c.pairs, c.wantPairs)}</li>
        <li>{t.checkPerMatchday(c.perMatchday, c.wantPerMatchday)}</li>
        <li>{t.checkAppearances(c.minAppearances, c.maxAppearances)}</li>
        {c.repeats > 0 && <li>{t.checkRepeats(c.repeats)}</li>}
        {c.elsewhere > 0 && <li>{t.checkElsewhere(c.elsewhere)}</li>}
      </ul>
      {c.relegationPending && (
        <p role="alert" className="text-danger">
          {t.relegationPending}
        </p>
      )}
    </Card>
  );
}
