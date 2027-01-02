import { useId, type ReactNode } from "react";
import type { ScheduleSlot, ScheduleWindow } from "../../api/managerSchedule";
import { de } from "../../i18n/de";
import { dayInBerlin, formatMatchDate, type DayRange } from "../../lib/format";
import { Badge, Card, CardBody, CardHeader, CardTitle } from "../../ui";

export function Panel({ title, aside, children }: { title: string; aside?: ReactNode; children: ReactNode }) {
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

const endTime = new Intl.DateTimeFormat("de-DE", { hour: "2-digit", minute: "2-digit", timeZone: "Europe/Berlin" });

export function slotText(s: ScheduleSlot) {
  const end = new Date(s.endsAt);
  return `${formatMatchDate(s.startsAt) ?? ""}–${Number.isNaN(end.getTime()) ? "" : endTime.format(end)}`;
}

// windowDays is a window's first and last German calendar day; to is exclusive.
export function windowDays(w: ScheduleWindow): DayRange {
  return { from: dayInBerlin(new Date(w.from)), to: dayInBerlin(new Date(Date.parse(w.to) - 1)) };
}

export function ProvisionalNote() {
  const t = de.manager.schedule;
  return (
    <p className="flex flex-wrap items-center gap-2 text-xs text-muted">
      <Badge tone="warning">{t.provisional}</Badge>
      <span>{t.provisionalHint}</span>
    </p>
  );
}
