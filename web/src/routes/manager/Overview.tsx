import { Check, Circle } from "lucide-react";
import { useId, useState, type ReactNode } from "react";
import { Link } from "react-router";
import { useManagerCostShare, useManagerSurveys } from "../../api/managerSurveys";
import { useTeamSchedule, type TeamSchedule } from "../../api/managerSchedule";
import { useManagerTeam, useSetOnboarding, type ManagerMatch, type ManagerTeam, type OnboardingStep, type OnboardingStepName } from "../../api/manager";
import { DecisionHint } from "../../features/DecisionHint";
import { Period } from "../../features/MatchdayDates";
import { ResultBadge } from "../../features/ResultBadge";
import { TeamCrest } from "../../features/TeamCrest";
import { de } from "../../i18n/de";
import { cn } from "../../lib/cn";
import { useNow } from "../../lib/countdown";
import { formatDateTime, formatMatchDate, formatWeekdayRange } from "../../lib/format";
import { formatEuro } from "../../lib/money";
import { Badge, Card, CardBody, CardHeader, CardTitle, Query, Skeleton, useToast } from "../../ui";
import { useManagerContext } from "./context";
import { windowDays } from "./scheduleParts";

const t = de.manager;

// Overview is /manager: what's left to set up, and the team's matches.
export default function Overview() {
  const { slug, search } = useManagerContext();
  const query = useManagerTeam(slug);
  return (
    <Query query={query} loading={<Skeleton className="h-64" />}>
      {(data) => (
        <div className="flex flex-col gap-6">
          <Deadline slug={slug} search={search} />
          <div className="grid grid-cols-[minmax(0,1fr)] gap-6 xl:grid-cols-2 xl:items-start">
            <div className="flex flex-col gap-6">
              <Checklist data={data} search={search} />
              <Obligations slug={slug} search={search} />
            </div>
            <Matches data={data} />
          </div>
        </div>
      )}
    </Query>
  );
}

type Scheduling = TeamSchedule["matches"][number];
type Undated = Scheduling & { respondBy: string };

// timeLeft is a span in its two largest units: "8 Stunden und 23 Minuten".
export function timeLeft(ms: number) {
  const d = t.deadline;
  const minutes = Math.max(1, Math.ceil(ms / 60_000));
  const parts = [
    { n: Math.floor(minutes / 1440), text: d.days },
    { n: Math.floor((minutes % 1440) / 60), text: d.hours },
    { n: minutes % 60, text: d.minutes },
  ];
  const first = parts.findIndex((p) => p.n > 0);
  return parts
    .slice(first, first + 2)
    .filter((p) => p.n > 0)
    .map((p) => p.text(p.n))
    .join(d.and);
}

// Deadline is the loud reminder on the start page: the match without a date
// whose scheduling deadline comes first, and how long is left to fix it. A
// plain region, not an alert: its text changes every minute, and an alert
// would be read out each time.
function Deadline({ slug, search }: { slug: string; search: string }) {
  const schedule = useTeamSchedule(slug).data;
  const undated = (schedule?.matches ?? [])
    .filter((m): m is Undated => !m.hasResult && m.scheduledAt === null && m.respondBy !== null)
    .sort((a, b) => Date.parse(a.respondBy) - Date.parse(b.respondBy));
  const now = useNow(undated.length > 0);
  const next = undated[0];
  if (!next) return null;
  const left = Date.parse(next.respondBy) - now;
  const d = t.deadline;
  return (
    <section aria-label={d.title} className="flex flex-wrap items-center gap-4 rounded-2xl border-2 border-danger bg-surface p-5">
      <div className="min-w-0 flex-1 basis-72">
        <p className="label-caps text-danger">{d.title}</p>
        <p className="font-display text-2xl leading-snug font-semibold text-danger sm:text-3xl">
          {left > 0 ? d.left(timeLeft(left), next.opponent.name) : d.passed(next.opponent.name)}
        </p>
        {next.window && next.matchdayNo !== null && (
          <Period label={de.manager.schedule.matchday(next.matchdayNo)} range={windowDays(next.window)} className="mt-1" />
        )}
        <p className="mt-1 text-sm text-muted tabular-nums">
          {[
            de.manager.schedule.respondBy(formatDateTime(next.respondBy) ?? ""),
            next.status === "awaiting_us" ? d.awaitingUs : next.status === "proposed" ? d.proposed : d.open,
          ]
            .filter(Boolean)
            .join(" · ")}
        </p>
        {undated.length > 1 && <p className="mt-1 text-sm text-muted">{d.more(undated.length - 1)}</p>}
      </div>
      <Link
        to={`/manager/termine/${next.id}${search}`}
        className="inline-flex min-h-11 items-center rounded-full bg-danger px-5 text-sm font-semibold text-danger-fg no-underline"
      >
        {d.toSchedule}
      </Link>
    </section>
  );
}

function Panel({ title, aside, children }: { title: string; aside?: ReactNode; children: ReactNode }) {
  const id = useId();
  return (
    <section aria-labelledby={id}>
      <Card>
        <CardHeader className="flex-wrap">
          <CardTitle id={id}>{title}</CardTitle>
          {aside}
        </CardHeader>
        <CardBody>{children}</CardBody>
      </Card>
    </section>
  );
}

const fixPath: Partial<Record<OnboardingStepName, string>> = {
  profile: "/manager/profil",
  logo: "/manager/profil",
  roster: "/manager/kader",
  country: "/manager/kader",
  dach_roster: "/manager/kader",
};

function Checklist({ data, search }: { data: ManagerTeam; search: string }) {
  const set = useSetOnboarding(data.team.slug);
  const toast = useToast();
  // set.variables only reaches the render after the mutation's own update, so a controlled checkbox would snap back first.
  const [pending, setPending] = useState<{ step: OnboardingStepName; done: boolean }>();
  const isDone = (s: OnboardingStep) => (pending?.step === s.step ? pending.done : s.done);
  const steps = data.onboarding;
  const done = steps.filter(isDone).length;
  return (
    <Panel title={t.onboarding.title} aside={<span className="text-sm text-muted tabular-nums">{t.onboarding.progress(done, steps.length)}</span>}>
      <div aria-hidden className="mb-4 h-2 overflow-hidden rounded-full bg-surface-2">
        <div className="h-full rounded-full bg-accent transition-[width] duration-200" style={{ width: `${steps.length ? (done / steps.length) * 100 : 0}%` }} />
      </div>
      {done === steps.length && <p className="mb-2 text-sm">{t.onboarding.allDone}</p>}
      <ul className="flex flex-col divide-y divide-border">
        {steps.map((s) => (
          <li key={s.step} className="flex items-start gap-3 py-3">
            {s.manual ? (
              <ManualStep
                step={s}
                search={search}
                checked={isDone(s)}
                disabled={pending !== undefined}
                onChange={(checked) => {
                  setPending({ step: s.step, done: checked });
                  set.mutate(
                    { step: s.step, done: checked },
                    {
                      onError: (err) => toast({ title: t.onboarding.saveFailed, description: err.message, tone: "danger" }),
                      onSettled: () => setPending(undefined),
                    },
                  );
                }}
              />
            ) : (
              <ComputedStep step={s} search={search} fix={fixPath[s.step] && `${fixPath[s.step]}${search}`} />
            )}
          </li>
        ))}
      </ul>
    </Panel>
  );
}

function Obligations({ slug, search }: { slug: string; search: string }) {
  const costShare = useManagerCostShare(slug).data;
  const surveys = useManagerSurveys(slug);
  const waiting = surveys.data?.surveys.filter((s) => s.state === "open" && !s.submittedAt).length ?? 0;
  const openCents = costShare?.status === "open" && costShare.amountCents ? costShare.amountCents : null;
  if (openCents === null && waiting === 0) return null;
  return <ObligationsPanel openCents={openCents} waiting={waiting} search={search} />;
}

function ObligationsPanel({ openCents, waiting, search }: { openCents: number | null; waiting: number; search: string }) {
  return (
    <Panel title={t.costShare.overviewTitle}>
      <ul className="flex flex-col divide-y divide-border">
        {openCents !== null && (
          <li className="flex flex-wrap items-center gap-3 py-3 first:pt-0 last:pb-0">
            <p className="flex-1 font-medium">{t.costShare.overviewOpen(formatEuro(openCents))}</p>
            <Link to={`/manager/kostenbeteiligung${search}`} className="text-sm">
              {t.costShare.toCostShare}
            </Link>
          </li>
        )}
        <li className="flex flex-wrap items-center gap-3 py-3 first:pt-0 last:pb-0">
          <p className="flex-1">{waiting > 0 ? t.costShare.openSurvey(waiting) : t.costShare.noOpenSurvey}</p>
          <Link to={`/manager/umfragen${search}`} className="text-sm">
            {t.costShare.toSurveys}
          </Link>
        </li>
      </ul>
    </Panel>
  );
}

const readMore: Partial<Record<OnboardingStepName, { to: (search: string) => string; label: string }>> = {
  rules: { to: () => "/regelwerk", label: t.onboarding.toRules },
  dach_rules: { to: () => "/regelwerk", label: t.onboarding.toRules },
  helpers: { to: (search) => `/manager/kader${search}`, label: t.onboarding.toRoster },
};

function StepText({ step, search, labelFor }: { step: OnboardingStep; search: string; labelFor?: string }) {
  const label = t.onboarding.steps[step.step];
  const more = readMore[step.step];
  return (
    <div className="min-w-0 flex-1">
      {labelFor ? (
        <label htmlFor={labelFor} className="font-medium">
          {label}
        </label>
      ) : (
        <p className="font-medium">{label}</p>
      )}
      <p className="text-xs text-muted">
        {t.onboarding.hints[step.step]}
        {more && (
          <>
            {" "}
            <Link to={more.to(search)} className="underline underline-offset-2">{more.label}</Link>
          </>
        )}
      </p>
    </div>
  );
}

function ManualStep({ step, search, checked, disabled, onChange }: { step: OnboardingStep; search: string; checked: boolean; disabled: boolean; onChange: (checked: boolean) => void }) {
  const id = useId();
  return (
    <>
      <input
        id={id}
        type="checkbox"
        className="mt-1 size-5 shrink-0 accent-[var(--accent)]"
        checked={checked}
        disabled={disabled}
        onChange={(e) => onChange(e.target.checked)}
      />
      <StepText step={step} search={search} labelFor={id} />
    </>
  );
}

function ComputedStep({ step, search, fix }: { step: OnboardingStep; search: string; fix?: string }) {
  const Icon = step.done ? Check : Circle;
  return (
    <>
      <Icon aria-hidden className={cn("mt-1 size-5 shrink-0", step.done ? "text-ink-emerald" : "text-muted")} />
      <StepText step={step} search={search} />
      <div className="flex shrink-0 flex-col items-end gap-1">
        <Badge tone={step.done ? "success" : "warning"}>{step.done ? t.onboarding.done : t.onboarding.open}</Badge>
        {!step.done && fix && (
          <Link to={fix} className="text-sm">
            {t.onboarding.fix[step.step as keyof typeof t.onboarding.fix]}
          </Link>
        )}
      </div>
    </>
  );
}

const time = (m: ManagerMatch) => (m.scheduledAt ? Date.parse(m.scheduledAt) : Number.POSITIVE_INFINITY);

function Matches({ data }: { data: ManagerTeam }) {
  const scheduling = new Map(useTeamSchedule(data.team.slug).data?.matches.map((m) => [m.id, m]));
  const upcoming = data.matches.filter((m) => !m.hasResult).sort((a, b) => time(a) - time(b));
  const results = data.matches.filter((m) => m.hasResult).sort((a, b) => time(b) - time(a));
  const aside = data.season && <span className="text-sm text-muted">{t.matches.season(data.season.name, data.division ? de.levels(data.dach2027).name(data.division) : null)}</span>;
  return (
    <Panel title={t.matches.title} aside={aside}>
      {!data.season ? (
        <p className="text-sm text-muted">{t.matches.noSeason}</p>
      ) : data.matches.length === 0 ? (
        <p className="text-sm text-muted">{t.matches.none}</p>
      ) : (
        <div className="flex flex-col gap-5">
          {upcoming.length > 0 && <MatchList title={t.matches.upcoming} matches={upcoming} scheduling={scheduling} />}
          {results.length > 0 && <MatchList title={t.matches.results} matches={results} />}
        </div>
      )}
    </Panel>
  );
}

function MatchList({ title, matches, scheduling }: { title: string; matches: ManagerMatch[]; scheduling?: Map<number, Scheduling> }) {
  return (
    <div className="flex flex-col gap-2">
      <h3 className="label-caps text-muted">{title}</h3>
      <ul className="flex flex-col gap-2">
        {matches.map((m) => (
          <li key={m.id} className="flex flex-col gap-1">
            <MatchRow match={m} scheduling={scheduling?.get(m.id)} />
            <Crew match={m} />
          </li>
        ))}
      </ul>
    </div>
  );
}

// Crew names the judge and the streamer of a match and links where to watch
// it: the stream, or after the match its recording on Twitch.
function Crew({ match: m }: { match: ManagerMatch }) {
  const link = m.hasResult ? (m.vodUrl ?? m.streamUrl) : m.streamUrl;
  if (!m.judge && !m.streamer && !link) return null;
  const what = m.hasResult ? t.matches.toVod : t.matches.toStream;
  return (
    <p className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 text-xs text-muted">
      {m.streamer && <span>{t.matches.streamer(m.streamer)}</span>}
      {m.judge && <span>{t.matches.judge(m.judge)}</span>}
      {link && (
        <a href={link} target="_blank" rel="noreferrer" className="font-semibold" aria-label={t.matches.watchLabel(what, m.opponent.name)}>
          {what}
        </a>
      )}
    </p>
  );
}

const rowClass = "flex items-center gap-3 rounded-xl border border-border bg-surface px-3 py-2.5 text-sm text-text no-underline";

// datesLeft is when an undated match can still be played: its matchday, or the
// makeup week once it is postponed, which leaves it no deadline.
function datesLeft(s: Scheduling) {
  if (s.makeup) return `${de.matchdayDates.makeup} ${formatWeekdayRange(windowDays(s.makeup))}`;
  return s.window && s.respondBy ? formatWeekdayRange(windowDays(s.window)) : null;
}

function MatchRow({ match: m, scheduling }: { match: ManagerMatch; scheduling?: Scheduling }) {
  const stage = m.stage === "regular" ? (m.matchday ? m.matchday : null) : de.admin.overview.stage[m.stage];
  const date = m.scheduledAt ? formatMatchDate(m.scheduledAt) : null;
  const period = scheduling && !date ? datesLeft(scheduling) : null;
  const body = (
    <>
      <TeamCrest slug={m.opponent.slug} name={m.opponent.name} className="size-8" />
      <div className="min-w-0 flex-1">
        <p className="font-medium break-words">{t.matches.against(m.opponent.name)}</p>
        <p className="text-xs text-muted tabular-nums">{[stage, period, date ?? de.status.noDate].filter(Boolean).join(" · ")}</p>
        {m.hasResult && !m.published && (
          <Badge tone="warning" className="mt-1">
            {t.matches.unpublished}
          </Badge>
        )}
      </div>
      {m.scoreFor !== null && (
        <span className="flex shrink-0 items-center gap-2">
          <span className="flex flex-col items-center">
            <span className="font-display text-lg font-semibold tabular-nums">{`${m.scoreFor}:${m.scoreAgainst}`}</span>
            <DecisionHint by={m.decidedBy} />
          </span>
          {m.result && <ResultBadge result={m.result} />}
        </span>
      )}
    </>
  );
  if (!m.published) return <div className={rowClass}>{body}</div>;
  return (
    <Link to={`/match/${m.id}`} className={cn(rowClass, "transition-colors duration-150 hover:bg-surface-2")}>
      {body}
    </Link>
  );
}
