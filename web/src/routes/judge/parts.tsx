import type { ReactNode } from "react";
import type { JudgeMatch } from "../../api/judge";
import { TeamCrest } from "../../features/TeamCrest";
import { de } from "../../i18n/de";
import { formatMatchDate, formatWeekdayRange } from "../../lib/format";

const t = de.judge;

// A match as the judge and streamer dashboards list it.
export type ListedMatch = Pick<JudgeMatch, "stage" | "matchday" | "division" | "format" | "scheduledAt" | "teamA" | "teamB"> & Partial<Pick<JudgeMatch, "matchdayDates">>;

export const pairing = (m: Pick<JudgeMatch, "teamA" | "teamB">) => t.pairing(m.teamA.name, m.teamB.name);

const checkLeadMs = 60 * 60_000;

// startsSoon is whether the deck check (S−60) has begun; from then on a judge
// can't release the match.
export const startsSoon = (m: Pick<JudgeMatch, "scheduledAt">, now = Date.now()) => m.scheduledAt !== null && Date.parse(m.scheduledAt) - now <= checkLeadMs;

export function matchMeta(m: ListedMatch) {
  const stage = m.stage === "regular" ? m.matchday : (de.admin.overview.stage[m.stage] ?? m.stage);
  const period = m.matchdayDates && !m.scheduledAt ? formatWeekdayRange(m.matchdayDates) : null;
  return [stage, period, m.division !== null ? de.levels(m.format === "dach2027").name(m.division) : null, m.scheduledAt ? formatMatchDate(m.scheduledAt) : t.noDate].filter(Boolean).join(" · ");
}

// MatchRow is a match in a judge's list: both crests, the pairing and when,
// with whatever the list offers for it in actions.
export function MatchRow({ match: m, badge, actions, children }: { match: ListedMatch; badge?: ReactNode; actions?: ReactNode; children?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center gap-3">
      <div className="flex shrink-0 -space-x-2" aria-hidden>
        <TeamCrest slug={m.teamA.slug} name={m.teamA.name} className="size-8" />
        <TeamCrest slug={m.teamB.slug} name={m.teamB.name} className="size-8" />
      </div>
      <div className="min-w-0 flex-1 basis-48">
        <div className="flex flex-wrap items-center gap-2">
          <p className="font-medium break-words">{pairing(m)}</p>
          {badge}
        </div>
        <p className="text-xs text-muted tabular-nums">{matchMeta(m)}</p>
        {children}
      </div>
      {actions && <div className="flex flex-wrap gap-2">{actions}</div>}
    </div>
  );
}
