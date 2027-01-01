import { useAdminJudges, type JudgeStatus } from "../../api/adminJudges";
import { AdminTable } from "../../features/admin/AdminTable";
import { de } from "../../i18n/de";
import { formatDateTime } from "../../lib/format";
import { Badge, EmptyState, Query, Skeleton, TD, TH, TR, type BadgeTone } from "../../ui";

const t = de.admin.judges;

const statusTone: Record<JudgeStatus, BadgeTone> = { active: "success", pending: "warning", disabled: "danger" };

// Judges is /admin/judges: every judge account, what they've claimed and offered.
export default function Judges() {
  const query = useAdminJudges();
  return (
    <div className="flex flex-col gap-4">
      <p className="max-w-prose text-sm text-muted">{t.intro}</p>
      <Query query={query} loading={<Skeleton className="h-64" />}>
        {(data) =>
          data.judges.length === 0 ? (
            <EmptyState title={t.empty} />
          ) : (
            <AdminTable
              actions={false}
              head={
                <>
                  <TH align="left">{t.judgeCol}</TH>
                  <TH align="left" className="max-sm:hidden">
                    {t.matchesCol}
                  </TH>
                  <TH align="left" className="max-md:hidden">
                    {t.slotsCol}
                  </TH>
                </>
              }
            >
              <tbody>
                {data.judges.map((j) => (
                  <TR key={j.id}>
                    <TD align="left" wrap>
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-medium">{j.name || j.email}</span>
                        <Badge tone={statusTone[j.status]}>{t.status[j.status]}</Badge>
                      </div>
                      <div className="text-xs break-all text-muted">{j.email}</div>
                    </TD>
                    <TD align="left" wrap className="text-sm max-sm:hidden">
                      <div className="tabular-nums">{t.upcoming(j.upcoming)}</div>
                      <div className="text-xs text-muted tabular-nums">{t.judged(j.judged)}</div>
                      <div className="text-xs text-muted tabular-nums">{j.lastMatchAt ? t.lastMatch(formatDateTime(j.lastMatchAt) ?? "") : t.noMatch}</div>
                    </TD>
                    <TD align="left" className="text-sm tabular-nums max-md:hidden">
                      {t.slots(j.slots)}
                    </TD>
                  </TR>
                ))}
              </tbody>
            </AdminTable>
          )
        }
      </Query>
    </div>
  );
}
