import { DoorOpen } from "lucide-react";
import { Link } from "react-router";
import { useJudgeMatches, useReleaseMatch, type JudgeMatch } from "../../api/judge";
import { ConfirmDialog } from "../../features/admin/ConfirmDialog";
import { JudgeCalls } from "../../features/JudgeCalls";
import { DialogSwitch, useDialog } from "../../features/admin/useDialog";
import { de } from "../../i18n/de";
import { formatMatchDate } from "../../lib/format";
import { Badge, Button, Query, Skeleton, useToast } from "../../ui";
import { Panel } from "../manager/scheduleParts";
import { MatchRow, pairing } from "./parts";

const t = de.judge.overview;

type Dialogs = { release: JudgeMatch };

// Overview is /judge: the matches the judge has claimed, and how many of the
// season count for the compensation.
export default function Overview() {
  const query = useJudgeMatches();
  const dialog = useDialog<Dialogs>();
  return (
    <div className="flex flex-col gap-6">
      <p className="max-w-prose text-sm text-muted">{t.intro}</p>
      <JudgeCalls />
      <Query query={query} loading={<Skeleton className="h-64" />}>
        {(data) => (
          <>
            <Panel title={t.mineTitle}>
              {data.mine.length === 0 ? (
                <div className="flex flex-col items-start gap-3">
                  <p className="text-sm text-muted">{t.none}</p>
                  <Link to="/judge/matches" className="text-sm font-semibold">
                    {t.toOpen}
                  </Link>
                </div>
              ) : (
                <ul className="flex flex-col divide-y divide-border">
                  {data.mine.map((m) => (
                    <li key={m.id} className="py-3 first:pt-0 last:pb-0">
                      <MatchRow
                        match={m}
                        badge={m.hasResult && <Badge tone="steel">{t.played}</Badge>}
                        actions={
                          <>
                            <Button variant="secondary" size="sm" asChild>
                              <Link to={`/match/${m.id}`}>
                                <DoorOpen />
                                {t.toRoom}
                              </Link>
                            </Button>
                            {m.canRelease && (
                              <Button variant="ghost" size="sm" onClick={() => dialog.open("release", m)}>
                                {t.release}
                              </Button>
                            )}
                          </>
                        }
                      >
                        {!m.canRelease && !m.hasResult && <p className="mt-1 text-xs text-muted">{t.locked}</p>}
                      </MatchRow>
                    </li>
                  ))}
                </ul>
              )}
            </Panel>
            <Panel title={t.compensationTitle}>
              <p className="text-sm">{t.compensation(data.judged)}</p>
            </Panel>
          </>
        )}
      </Query>
      <DialogSwitch dialog={dialog} views={{ release: (m) => <ReleaseDialog match={m} onDone={dialog.close} /> }} />
    </div>
  );
}

function ReleaseDialog({ match, onDone }: { match: JudgeMatch; onDone: () => void }) {
  const release = useReleaseMatch();
  const toast = useToast();
  return (
    <ConfirmDialog
      title={t.releaseConfirm}
      description={t.releaseHint(pairing(match), match.scheduledAt ? formatMatchDate(match.scheduledAt) : null)}
      action={t.release}
      pending={release.isPending}
      error={release.error?.message}
      onConfirm={() =>
        release.mutate(match.id, {
          onSuccess: () => {
            toast({ title: t.released, tone: "success" });
            onDone();
          },
        })
      }
    />
  );
}
