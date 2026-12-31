import { Link } from "react-router";
import { useCalendarEvents, type CalendarEvent } from "../api/calendar";
import { de } from "../i18n/de";
import { dayInBerlin, formatDayRange } from "../lib/format";
import { Badge } from "../ui";

const t = de.calendar.entries;

function EntryLink({ url }: { url: string }) {
  if (url.startsWith("/") && !url.startsWith("//")) return <Link to={url}>{t.more}</Link>;
  if (!/^https:\/\//i.test(url)) return null;
  return (
    <a href={url} target="_blank" rel="noopener noreferrer">
      {t.more}
    </a>
  );
}

export function CalendarEntries() {
  const query = useCalendarEvents();
  const today = dayInBerlin(new Date());
  const entries = (query.data?.events ?? []).filter((e): e is CalendarEvent => e.type !== "matchday" && (e.endDate ?? e.date) >= today);
  if (entries.length === 0) return null;
  return (
    <section aria-labelledby="calendar-entries" className="mb-8">
      <h2 id="calendar-entries" className="mb-3 text-xl">
        {t.title}
      </h2>
      <ul className="frame divide-y divide-divider bg-surface px-5">
        {entries.map((e) => (
          <li key={e.id ?? `${e.date}-${e.title}`} className="flex flex-wrap items-center gap-x-4 gap-y-1 py-3">
            <span className="w-44 shrink-0 text-sm text-muted tabular-nums">{formatDayRange(e.date, e.endDate)}</span>
            <span className="min-w-0 flex-1 basis-48">
              <span className="font-medium break-words">{e.title}</span>
              {e.location && <span className="block text-xs text-muted">{e.location}</span>}
            </span>
            <Badge>{t.kinds[e.type] ?? e.type}</Badge>
            {e.url && <EntryLink url={e.url} />}
          </li>
        ))}
      </ul>
    </section>
  );
}
