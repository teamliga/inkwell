import { ApiError } from "../../api/client";
import { useMatchTimer, type TableTimer } from "../../api/timer";
import { timerClock } from "../../features/draft/MatchTimer";
import { de } from "../../i18n/de";
import { cn } from "../../lib/cn";
import { useNow } from "../../lib/countdown";
import { duelTableLabel } from "./DuelOverlay";

const t = de.overlay;

const pollMs = 2000;

const tableName = (no: number) => (no > 3 ? de.room.tables.decider(no) : de.room.tables.table(no));

type Clock = ReturnType<typeof timerClock>;

function duelTitle(table: TableTimer, clock: Clock) {
  return clock.overtime ? `${duelTableLabel(table.table)} · ${de.duel.tables.timeUp}` : duelTableLabel(table.table);
}

// TimerOverlay is the judge's match timer, or the clocks of a duel's open
// tables, as an OBS browser source: as panels with their table, or (numberOnly)
// just the digits on a clear page, to set into a streamer's own layout. OBS
// keeps hidden sources running, so it polls in the background too.
export function TimerOverlay({ matchId, numberOnly, only }: { matchId: number; numberOnly: boolean; only: number | null }) {
  const query = useMatchTimer(matchId, pollMs, true);
  const timer = query.data;
  const now = Math.max(useNow(timer?.running === true || timer?.tables?.some((x) => x.running) === true), query.dataUpdatedAt);
  if (query.error instanceof ApiError && query.error.status === 404) {
    return <p className="fixed bottom-4 left-4 rounded-lg bg-surface px-3 py-1.5 text-sm text-muted">{t.invalid}</p>;
  }
  if (!timer) return null;
  if (timer.tables) {
    return (
      <div className={cn("flex flex-wrap", numberOnly ? "gap-16" : "gap-4")}>
        {timer.tables
          .filter((x) => only === null || x.table === only)
          .map((x) => {
            const clock = timerClock(x, query.dataUpdatedAt, now);
            return <Face key={x.table} clock={clock} title={duelTitle(x, clock)} numberOnly={numberOnly} />;
          })}
      </div>
    );
  }
  const clock = timerClock(timer, query.dataUpdatedAt, now);
  const title = clock.overtime ? de.room.timer.overtime : timer.table !== null ? tableName(timer.table) : de.room.timer.title;
  return <Face clock={clock} title={title} numberOnly={numberOnly} />;
}

function Face({ clock, title, numberOnly }: { clock: Clock; title: string; numberOnly: boolean }) {
  const digits = (
    <span
      role="timer"
      aria-live="off"
      aria-label={clock.overtime ? de.room.timer.overtimeLabel(clock.text) : de.room.timer.leftLabel(clock.text)}
      className={cn("font-display leading-none font-semibold tabular-nums", numberOnly ? "text-[10rem]" : "text-8xl", clock.overtime && "text-danger")}
    >
      {clock.overtime ? "+" : ""}
      {clock.text}
    </span>
  );
  if (numberOnly) return digits;
  return (
    <div className="frame inline-flex flex-col items-center gap-2 bg-surface px-10 py-6 shadow-card">
      <span className="text-base font-semibold tracking-[0.14em] text-accent uppercase">{title}</span>
      {digits}
    </div>
  );
}
