const dateTime = new Intl.DateTimeFormat("de-DE", {
  weekday: "short",
  day: "2-digit",
  month: "2-digit",
  hour: "2-digit",
  minute: "2-digit",
  timeZone: "Europe/Berlin",
});

export function formatMatchDate(value: string | number) {
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? null : dateTime.format(d);
}

const longDateTime = new Intl.DateTimeFormat("de-DE", {
  weekday: "long",
  day: "numeric",
  month: "long",
  year: "numeric",
  hour: "2-digit",
  minute: "2-digit",
  timeZone: "Europe/Berlin",
});

export function formatLongMatchDate(value: string) {
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? null : longDateTime.format(d);
}

// Matchday dates are calendar days ("2026-11-02"), so they're formatted in UTC,
// where Date parses them, not shifted into a time zone.
const dayMonth = new Intl.DateTimeFormat("de-DE", { day: "2-digit", month: "2-digit", timeZone: "UTC" });
const dayMonthYear = new Intl.DateTimeFormat("de-DE", { day: "2-digit", month: "2-digit", year: "numeric", timeZone: "UTC" });

export function formatDayRange(from: string | null, to: string | null) {
  const a = from ? new Date(from) : null;
  const b = to ? new Date(to) : null;
  if (a && b && !Number.isNaN(a.getTime()) && !Number.isNaN(b.getTime())) {
    return `${dayMonth.format(a)}–${dayMonthYear.format(b)}`;
  }
  const one = a ?? b;
  return one && !Number.isNaN(one.getTime()) ? dayMonthYear.format(one) : null;
}

// A period by its first and last calendar day ("2026-11-02").
export type DayRange = { from: string; to: string };

const weekdayMonth = new Intl.DateTimeFormat("de-DE", { weekday: "short", day: "2-digit", month: "2-digit", timeZone: "UTC" });
const weekdayMonthYear = new Intl.DateTimeFormat("de-DE", { weekday: "short", day: "2-digit", month: "2-digit", year: "numeric", timeZone: "UTC" });

// formatWeekdayRange is "Mo., 02.11. – So., 15.11.2026", with spaces that let
// it break only after the dash.
export function formatWeekdayRange({ from, to }: DayRange) {
  const day = (f: Intl.DateTimeFormat, d: string) => f.format(new Date(d)).replace(/ /g, "\u00a0");
  return `${day(weekdayMonth, from)}\u00a0– ${day(weekdayMonthYear, to)}`;
}

const berlinDay = new Intl.DateTimeFormat("en-CA", { year: "numeric", month: "2-digit", day: "2-digit", timeZone: "Europe/Berlin" });

// The German calendar day of a moment, as "YYYY-MM-DD".
export function dayInBerlin(at: Date) {
  return berlinDay.format(at);
}

const longDay = new Intl.DateTimeFormat("de-DE", { day: "numeric", month: "long", year: "numeric", timeZone: "Europe/Berlin" });

// formatDay is a moment's German calendar day, e.g. "1. September 2026".
export function formatDay(value: string) {
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? null : longDay.format(d);
}

const shortDateTime = new Intl.DateTimeFormat("de-DE", {
  day: "2-digit",
  month: "2-digit",
  year: "numeric",
  hour: "2-digit",
  minute: "2-digit",
  timeZone: "Europe/Berlin",
});

// formatDateTime is a moment in German time, e.g. "06.11.2026, 10:40".
export function formatDateTime(value: string) {
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? null : shortDateTime.format(d);
}

const berlinParts = new Intl.DateTimeFormat("en-CA", {
  year: "numeric",
  month: "2-digit",
  day: "2-digit",
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
  timeZone: "Europe/Berlin",
});

// localInBerlin is a moment as a datetime-local input holds it in German time,
// e.g. "2026-12-12T14:00"; "" for none.
export function localInBerlin(value: string | null) {
  const d = value ? new Date(value) : null;
  if (!d || Number.isNaN(d.getTime())) return "";
  const p = Object.fromEntries(berlinParts.formatToParts(d).map((x) => [x.type, x.value]));
  return `${p.year}-${p.month}-${p.day}T${p.hour}:${p.minute}`;
}

const shortDay = new Intl.DateTimeFormat("de-DE", { day: "2-digit", month: "2-digit", year: "numeric", timeZone: "Europe/Berlin" });

// formatShortDay is a calendar day ("2026-11-02") or a moment's German day, as "02.11.2026".
export function formatShortDay(value: string) {
  if (/^\d{4}-\d{2}-\d{2}$/.test(value)) return formatDayRange(value, null);
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? null : shortDay.format(d);
}
