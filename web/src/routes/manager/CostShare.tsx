import { useId } from "react";
import { useManagerCostShare, type ManagerCostShare } from "../../api/managerSurveys";
import type { CostShareStatus } from "../../api/adminCostShares";
import { de } from "../../i18n/de";
import { formatDay } from "../../lib/format";
import { formatEuro } from "../../lib/money";
import { Badge, Card, CardBody, CardHeader, CardTitle, EmptyState, Query, Skeleton } from "../../ui";
import { useManagerContext } from "./context";

const t = de.manager.costShare;

const statusTone = { open: "warning", paid: "success", waived: "neutral" } as const;

export default function CostShare() {
  const { slug } = useManagerContext();
  const query = useManagerCostShare(slug);
  return (
    <div className="flex flex-col gap-4">
      <p className="max-w-prose text-sm text-muted">{t.intro}</p>
      <Query query={query} loading={<Skeleton className="h-48" />}>
        {(data) =>
          !data.season ? (
            <EmptyState title={t.noSeason} />
          ) : data.status === null ? (
            <EmptyState title={t.notEntered(data.season.name)} />
          ) : (
            <ShareCard data={data} season={data.season.name} status={data.status} />
          )
        }
      </Query>
    </div>
  );
}

function ShareCard({ data, season, status }: { data: ManagerCostShare; season: string; status: CostShareStatus }) {
  const id = useId();
  const nothingToShare = !data.amountCents && status === "open";
  return (
    <section aria-labelledby={id} className="max-w-xl">
      <Card>
        <CardHeader className="flex-wrap">
          <CardTitle id={id}>{t.seasonTitle(season)}</CardTitle>
          {!nothingToShare && (
            <span>
              <span className="sr-only">{t.status}: </span>
              <Badge tone={statusTone[status]}>{t.statuses[status]}</Badge>
            </span>
          )}
        </CardHeader>
        <CardBody>
          <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-2 text-sm">
            <dt className="text-muted">{t.amount}</dt>
            {data.amountCents === null ? <dd>{t.noAmount}</dd> : <dd className="font-medium tabular-nums">{formatEuro(data.amountCents)}</dd>}
            {data.paidOn && (
              <>
                <dt className="text-muted">{t.paidOn}</dt>
                <dd>{formatDay(data.paidOn) ?? data.paidOn}</dd>
              </>
            )}
            {data.note && (
              <>
                <dt className="text-muted">{t.note}</dt>
                <dd className="whitespace-pre-wrap break-words">{data.note}</dd>
              </>
            )}
          </dl>
        </CardBody>
      </Card>
    </section>
  );
}
