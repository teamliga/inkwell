import { ArrowLeft, Send, Trash2 } from "lucide-react";
import { useEffect, useId, useRef, useState } from "react";
import { Link, useParams } from "react-router";
import { useMe } from "../../api/auth";
import { fieldError, formError } from "../../api/client";
import {
  berlinLocal,
  useAnswerProposal,
  useDeleteChat,
  useMatchChat,
  useMatchSchedule,
  usePostChat,
  usePropose,
  type ChatMessage,
  type MatchSchedule,
  type Proposal,
  type ProposalStatus,
} from "../../api/managerSchedule";
import { ConfirmDialog } from "../../features/admin/ConfirmDialog";
import { onSubmit } from "../../features/AuthCard";
import { Period } from "../../features/MatchdayDates";
import { TeamCrest } from "../../features/TeamCrest";
import { de } from "../../i18n/de";
import { cn } from "../../lib/cn";
import { dayInBerlin, formatDateTime, formatLongMatchDate, formatMatchDate, formatWeekdayRange } from "../../lib/format";
import { Badge, Button, Dialog, Field, FormError, Query, Skeleton, useToast, type BadgeTone } from "../../ui";
import { useManagerContext } from "./context";
import { Panel, ProvisionalNote, slotText, windowDays } from "./scheduleParts";

const t = de.manager.schedule;

const proposalTone: Record<ProposalStatus, BadgeTone> = {
  pending: "warning",
  accepted: "success",
  declined: "danger",
  withdrawn: "neutral",
  superseded: "neutral",
};

export default function ScheduleMatch() {
  const { slug, search } = useManagerContext();
  const id = Number(useParams().id);
  const query = useMatchSchedule(slug, id);
  return (
    <div className="flex flex-col gap-6">
      <Link to={`/manager/termine${search}`} className="inline-flex items-center gap-1.5 self-start text-sm">
        <ArrowLeft aria-hidden className="size-4" />
        {t.back}
      </Link>
      <Query query={query} loading={<Skeleton className="h-64" />}>
        {(data) => (
          <>
            <Summary data={data} />
            <div className="grid grid-cols-[minmax(0,1fr)] gap-6 xl:grid-cols-2 xl:items-start">
              <div className="flex flex-col gap-6">
                <Proposals key={`${slug}-${id}`} slug={slug} data={data} />
                <Availability data={data} search={search} />
                <League data={data} />
              </div>
              <Chat slug={slug} id={id} />
            </div>
          </>
        )}
      </Query>
    </div>
  );
}

const periodName = (m: MatchSchedule["match"]) => (m.matchdayNo !== null ? t.matchday(m.matchdayNo) : t.window);

// A Season 4 proposal superseded at or after its deadline lapsed unanswered.
const lapsed = (data: MatchSchedule, p: Proposal) =>
  data.match.agreementOnly && p.status === "superseded" && p.decidedAt !== null && p.decidedAt >= p.respondBy;

function Summary({ data }: { data: MatchSchedule }) {
  const m = data.match;
  return (
    <div className="flex flex-wrap items-center gap-4 rounded-2xl border border-border bg-surface p-4">
      <TeamCrest slug={m.opponent.slug} name={m.opponent.name} className="size-12" />
      <div className="min-w-0 flex-1">
        <h2 className="text-xl break-words">{m.label}</h2>
        {data.window ? (
          <Period label={periodName(m)} range={windowDays(data.window)} className="mt-1 text-base" />
        ) : (
          <p className="text-sm text-muted">{t.noWindow}</p>
        )}
        {data.postponed && data.makeup && <Period label={de.matchdayDates.makeup} range={windowDays(data.makeup)} className="text-base" />}
        {data.respondBy && !data.scheduledAt && !data.awaitingRuling && (
          <p className="text-sm text-muted tabular-nums">
            {(m.agreementOnly ? t.reportDeadline : t.deadline)(formatDateTime(data.respondBy) ?? "")}
          </p>
        )}
      </div>
      <p className={cn("w-full text-sm font-medium tabular-nums sm:w-auto sm:shrink-0 sm:text-right", !data.scheduledAt && "text-muted")}>
        {data.scheduledAt ? t.fixedAt(formatMatchDate(data.scheduledAt) ?? "") : t.noDate}
      </p>
      {m.agreementOnly && !m.hasResult && (
        <div className="flex w-full flex-col gap-2 border-t border-border pt-3 text-sm">
          {data.postponed ? (
            <p className="text-warning">{data.makeup ? t.postponed : t.postponedNoMakeup}</p>
          ) : data.awaitingRuling ? (
            <p className="text-warning">{t.awaitingRuling}</p>
          ) : (
            <p className="text-muted">{t.agreementOnly}</p>
          )}
          {m.provisional && <ProvisionalNote />}
        </div>
      )}
    </div>
  );
}

type Answer = "accept" | "decline" | "withdraw";

const answered: Record<Answer, string> = { accept: t.accepted, decline: t.declined, withdraw: t.withdrawn };

function Proposals({ slug, data }: { slug: string; data: MatchSchedule }) {
  const propose = usePropose(slug, data.match.id);
  const answer = useAnswerProposal(slug, data.match.id);
  const toast = useToast();
  const [startsAt, setStartsAt] = useState("");
  const [accepting, setAccepting] = useState<Proposal | null>(null);
  const act = (p: Proposal, action: Answer, done?: () => void) =>
    answer.mutate(
      { proposal: p.id, action },
      {
        onSuccess: () => {
          done?.();
          toast({ title: answered[action], tone: "success" });
        },
        onError: (err) => action !== "accept" && toast({ title: err.message, tone: "danger" }),
      },
    );
  const range = data.postponed && data.makeup ? data.makeup : data.window;
  const period = range && `${range === data.makeup ? de.matchdayDates.makeup : periodName(data.match)}: ${formatWeekdayRange(windowDays(range))}`;
  const submit = () =>
    propose.mutate(startsAt, {
      onSuccess: () => {
        setStartsAt("");
        toast({ title: t.proposed, tone: "success" });
      },
    });
  return (
    <Panel title={t.proposalsTitle}>
      <div className="flex flex-col gap-4">
        {data.proposals.length === 0 ? (
          <p className="text-sm text-muted">{t.noProposals}</p>
        ) : (
          <ul className="flex flex-col divide-y divide-border">
            {data.proposals.map((p) => (
              <li key={p.id} className="flex flex-col gap-2 py-3 sm:flex-row sm:items-center">
                <div className="min-w-0 flex-1">
                  <p className="font-medium tabular-nums">{formatLongMatchDate(p.startsAt)}</p>
                  <p className="text-xs text-muted">
                    {[p.mine ? t.fromUs : t.fromThem(data.match.opponent.name), p.createdBy && t.by(p.createdBy)].filter(Boolean).join(" ")}
                  </p>
                  {p.status === "pending" && <p className="text-xs text-muted tabular-nums">{t.answerBy(formatDateTime(p.respondBy) ?? "")}</p>}
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <Badge tone={proposalTone[p.status]}>
                    {p.byDefault ? t.byDefault : lapsed(data, p) ? t.lapsed : t.proposalStatus[p.status]}
                  </Badge>
                  {p.status === "pending" && !p.mine && (
                    <>
                      <Button size="sm" disabled={answer.isPending} onClick={() => setAccepting(p)}>
                        {t.accept}
                      </Button>
                      <Button size="sm" variant="secondary" disabled={answer.isPending} onClick={() => act(p, "decline")}>
                        {t.decline}
                      </Button>
                    </>
                  )}
                  {p.status === "pending" && p.mine && (
                    <Button size="sm" variant="secondary" disabled={answer.isPending} onClick={() => act(p, "withdraw")}>
                      {t.withdraw}
                    </Button>
                  )}
                </div>
              </li>
            ))}
          </ul>
        )}
        {data.canPropose ? (
          <form className="flex flex-col gap-3 border-t border-border pt-4" onSubmit={onSubmit(submit)}>
            <h3 className="label-caps text-muted">{t.proposeTitle}</h3>
            <Field
              label={t.proposeLabel}
              type="datetime-local"
              required
              hint={period ? `${period}. ${t.proposeHint}` : t.proposeHint}
              min={range ? berlinLocal(range.from) : undefined}
              max={range ? berlinLocal(new Date(Date.parse(range.to) - 60_000).toISOString()) : undefined}
              value={startsAt}
              error={fieldError(propose.error, "startsAt")}
              onChange={(e) => setStartsAt(e.target.value)}
            />
            <FormError>{formError(propose.error, ["startsAt"])}</FormError>
            <div className="flex justify-end">
              <Button type="submit" disabled={propose.isPending || !startsAt} aria-busy={propose.isPending || undefined}>
                {t.propose}
              </Button>
            </div>
          </form>
        ) : (
          !data.scheduledAt && (
            <p className="border-t border-border pt-4 text-sm text-muted">{data.match.agreementOnly ? t.cantProposeDach : t.cantPropose}</p>
          )
        )}
      </div>
      <Dialog open={accepting !== null} onOpenChange={(open) => !open && setAccepting(null)}>
        {accepting && (
          <ConfirmDialog
            tone="primary"
            title={t.acceptConfirm}
            description={t.acceptHint(formatLongMatchDate(accepting.startsAt) ?? "")}
            action={t.accept}
            pending={answer.isPending}
            error={answer.error?.message}
            onConfirm={() => act(accepting, "accept", () => setAccepting(null))}
          />
        )}
      </Dialog>
    </Panel>
  );
}

function SlotList({ title, slots, empty }: { title: string; slots: MatchSchedule["ownSlots"]; empty: string }) {
  return (
    <div className="flex flex-col gap-1">
      <h3 className="label-caps text-muted">{title}</h3>
      {slots.length === 0 ? (
        <p className="text-sm text-muted">{empty}</p>
      ) : (
        <ul className="flex flex-col gap-1">
          {slots.map((s) => (
            <li key={s.id} className="text-sm">
              <span className="font-medium tabular-nums">{slotText(s)}</span>
              {s.note && <span className="break-words text-muted"> · {s.note}</span>}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function Availability({ data, search }: { data: MatchSchedule; search: string }) {
  return (
    <Panel title={t.availabilityTitle}>
      <div className="flex flex-col gap-4">
        <SlotList title={t.opponentSlots(data.match.opponent.name)} slots={data.opponentSlots} empty={t.noOpponentSlots} />
        <SlotList title={t.ownSlots} slots={data.ownSlots} empty={t.noOpponentSlots} />
        <Link to={`/manager/termine${search}`} className="self-start text-sm">
          {t.manageSlots}
        </Link>
        {data.busy.length > 0 && (
          <div className="flex flex-col gap-1">
            <h3 className="label-caps text-muted">{t.busyTitle}</h3>
            <ul className="flex flex-col gap-1">
              {data.busy.map((b) => (
                <li key={b.matchId} className="text-sm">
                  <span className="font-medium tabular-nums">{formatMatchDate(b.scheduledAt)}</span>
                  <span className="break-words text-muted"> · {b.label}</span>
                </li>
              ))}
            </ul>
          </div>
        )}
      </div>
    </Panel>
  );
}

const clockTime = new Intl.DateTimeFormat("de-DE", { hour: "2-digit", minute: "2-digit", timeZone: "Europe/Berlin" });
const weekDay = new Intl.DateTimeFormat("de-DE", { weekday: "long", day: "2-digit", month: "2-digit", timeZone: "Europe/Berlin" });

type LeagueEntry = { at: string; label: string; fixed: boolean };

// leagueDays groups the league's dated matches and the dates other matches
// are discussing by German calendar day, in order.
export function leagueDays(league: MatchSchedule["league"]) {
  const days = new Map<string, LeagueEntry[]>();
  const add = (at: string, label: string, fixed: boolean) => {
    const day = dayInBerlin(new Date(at));
    days.set(day, [...(days.get(day) ?? []), { at, label, fixed }]);
  };
  league.matches.forEach((m) => add(m.scheduledAt, m.label, true));
  league.proposals.forEach((p) => add(p.startsAt, p.label, false));
  return [...days.entries()]
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([day, entries]) => ({ day, entries: entries.sort((a, b) => a.at.localeCompare(b.at)), fixed: entries.filter((e) => e.fixed).length }));
}

// League is the league's slot overview below a match's own availability:
// which day is taken by which match, where others have proposals out, and
// when streamers can.
function League({ data }: { data: MatchSchedule }) {
  const { league } = data;
  const days = leagueDays(league);
  return (
    <Panel title={t.leagueTitle}>
      <div className="flex flex-col gap-4">
        <p className="text-sm text-muted">{t.leagueIntro(league.perDay)}</p>
        {days.length === 0 ? (
          <p className="text-sm text-muted">{t.leagueEmpty}</p>
        ) : (
          <ul className="flex flex-col divide-y divide-border">
            {days.map(({ day, entries, fixed }) => (
              <li key={day} className="flex flex-col gap-1 py-3 first:pt-0 last:pb-0">
                <div className="flex flex-wrap items-center gap-2">
                  <h3 className="text-sm font-semibold tabular-nums">{weekDay.format(new Date(entries[0].at))}</h3>
                  {league.perDay > 0 && fixed >= league.perDay ? (
                    <Badge tone="danger">{t.leagueFull(fixed, league.perDay)}</Badge>
                  ) : (
                    fixed > 0 && <Badge>{t.leagueCount(fixed, league.perDay)}</Badge>
                  )}
                </div>
                <ul className="flex flex-col gap-1">
                  {entries.map((e) => (
                    <li key={`${e.at}-${e.label}-${e.fixed}`} className="text-sm">
                      <span className="font-medium tabular-nums">{clockTime.format(new Date(e.at))}</span>
                      <span className="break-words text-muted"> · {e.label} · </span>
                      <span className={cn(!e.fixed && "text-warning")}>{e.fixed ? t.leagueFixed : t.leagueProposed}</span>
                    </li>
                  ))}
                </ul>
              </li>
            ))}
          </ul>
        )}
        {league.proposals.length > 0 && <p className="text-xs text-muted">{t.leagueProposedHint}</p>}
        <div className="flex flex-col gap-1">
          <h3 className="label-caps text-muted">{t.streamersTitle}</h3>
          {league.streamers.length === 0 ? (
            <p className="text-sm text-muted">{t.noStreamers}</p>
          ) : (
            <ul className="flex flex-col gap-1">
              {league.streamers.map((s) => (
                <li key={`${s.streamer}-${s.startsAt}-${s.endsAt}`} className="text-sm">
                  <span className="font-medium tabular-nums">{slotText({ id: 0, startsAt: s.startsAt, endsAt: s.endsAt, note: null })}</span>
                  <span className="break-words text-muted"> · {s.streamer ?? t.unnamedStreamer}</span>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </Panel>
  );
}

function author(m: ChatMessage) {
  if (m.mine) return t.chatYou;
  const name = m.author.name ?? t.chatUnknown;
  return m.author.team ? `${name} · ${m.author.team.name}` : `${name} · ${t.chatAdmin}`;
}

function Chat({ slug, id }: { slug: string; id: number }) {
  const query = useMatchChat(slug, id);
  const post = usePostChat(slug, id);
  const remove = useDeleteChat(slug, id);
  const { account } = useMe();
  const isAdmin = account?.roles.includes("admin") ?? false;
  const toast = useToast();
  const [body, setBody] = useState("");
  const [deleting, setDeleting] = useState<ChatMessage | null>(null);
  const inputId = useId();
  const end = useRef<HTMLLIElement>(null);
  const count = query.data?.messages.length ?? 0;
  useEffect(() => {
    end.current?.scrollIntoView?.({ block: "nearest" });
  }, [count]);
  const submit = () => post.mutate(body.trim(), { onSuccess: () => setBody("") });
  return (
    <Panel title={t.chatTitle}>
      <Query query={query} loading={<Skeleton className="h-40" />}>
        {(chat) => (
          <div className="flex flex-col gap-4">
            <p className="text-sm text-muted">{t.chatIntro}</p>
            {chat.messages.length === 0 ? (
              <p className="text-sm text-muted">{t.chatEmpty}</p>
            ) : (
              <ol aria-label={t.chatTitle} tabIndex={0} className="flex max-h-[28rem] flex-col gap-3 overflow-y-auto">
                {chat.messages.map((m) => (
                  <li key={m.id} className={cn("flex flex-col gap-1 rounded-xl border border-border px-3 py-2", m.mine ? "bg-surface-2" : "bg-surface")}>
                    <div className="flex items-center gap-2 text-xs text-muted">
                      <span className="min-w-0 flex-1 break-words">{author(m)}</span>
                      <time dateTime={m.createdAt} className="shrink-0 tabular-nums">
                        {formatDateTime(m.createdAt)}
                      </time>
                      {isAdmin && (
                        <Button variant="ghost" size="icon" className="-my-2 -mr-2" aria-label={t.chatDelete} onClick={() => setDeleting(m)}>
                          <Trash2 />
                        </Button>
                      )}
                    </div>
                    <p className="text-sm break-words whitespace-pre-wrap">{m.body}</p>
                  </li>
                ))}
                <li ref={end} aria-hidden className="h-0" />
              </ol>
            )}
            {chat.canWrite ? (
              <form className="flex flex-col gap-2" onSubmit={onSubmit(submit)}>
                <label htmlFor={inputId} className="text-sm font-medium">
                  {t.chatLabel}
                </label>
                <textarea
                  id={inputId}
                  rows={3}
                  maxLength={2000}
                  value={body}
                  aria-invalid={fieldError(post.error, "body") ? true : undefined}
                  onChange={(e) => setBody(e.target.value)}
                  className={cn(
                    "w-full rounded-xl border bg-surface px-3.5 py-2 placeholder:text-muted hover:bg-surface-2 focus-visible:border-accent focus-visible:outline-none focus-visible:ring-4 focus-visible:ring-accent/15",
                    post.error ? "border-danger" : "border-border",
                  )}
                />
                <FormError>{post.error?.message}</FormError>
                <div className="flex justify-end">
                  <Button type="submit" disabled={post.isPending || body.trim() === ""} aria-busy={post.isPending || undefined}>
                    <Send />
                    {t.chatSend}
                  </Button>
                </div>
              </form>
            ) : (
              <p className="text-sm text-muted">{t.chatClosed}</p>
            )}
          </div>
        )}
      </Query>
      <Dialog open={deleting !== null} onOpenChange={(open) => !open && setDeleting(null)}>
        {deleting && (
          <ConfirmDialog
            title={t.chatDeleteConfirm}
            description={t.chatDeleteHint}
            action={t.chatDelete}
            pending={remove.isPending}
            error={remove.error?.message}
            onConfirm={() =>
              remove.mutate(deleting.id, {
                onSuccess: () => {
                  setDeleting(null);
                  toast({ title: t.chatDeleted, tone: "success" });
                },
              })
            }
          />
        )}
      </Dialog>
    </Panel>
  );
}
