import { CalendarRange } from "lucide-react";
import { useId } from "react";
import { useMatches } from "../api/matches";
import { de } from "../i18n/de";
import { cn } from "../lib/cn";
import { dayInBerlin, formatWeekdayRange, type DayRange } from "../lib/format";
import { Badge } from "../ui";

const t = de.matchdayDates;

const isRunning = (r: DayRange, today: string) => r.from <= today && today <= r.to;

export function Period({ label, range, className }: { label: string; range: DayRange; className?: string }) {
  return (
    <p className={cn("flex flex-wrap items-center gap-x-2 gap-y-0.5 tabular-nums", className)}>
      <span className="font-semibold">{label}</span>
      <span>{formatWeekdayRange(range)}</span>
      {isRunning(range, dayInBerlin(new Date())) && <Badge tone="accent">{t.running}</Badge>}
    </p>
  );
}

// MatchdayDates lists the season's running and coming matchdays by the forms
// for availability, and the makeup week for a team that has to use it.
export function MatchdayDates({ makeup }: { makeup?: DayRange }) {
  const id = useId();
  const { data } = useMatches();
  const today = dayInBerlin(new Date());
  const periods = (data?.matchdays ?? []).flatMap((m) => (m.dateFrom && m.dateTo ? [{ label: t.matchday(m.no), from: m.dateFrom, to: m.dateTo }] : []));
  if (makeup) periods.push({ label: t.makeup, ...makeup });
  const coming = periods.filter((p) => p.to >= today).sort((a, b) => a.from.localeCompare(b.from));
  if (coming.length === 0) return null;
  return (
    <section aria-labelledby={id} className="flex flex-col gap-2 rounded-xl bg-surface-2 px-3 py-2.5">
      <h3 id={id} className="flex items-center gap-2 text-sm font-semibold">
        <CalendarRange aria-hidden className="size-4 text-accent" />
        {t.title}
      </h3>
      <ul className="flex flex-col gap-1">
        {coming.map((p) => (
          <li key={p.label}>
            <Period label={p.label} range={p} className="text-sm" />
          </li>
        ))}
      </ul>
    </section>
  );
}
