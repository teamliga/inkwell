import { Plus } from "lucide-react";
import { useState } from "react";
import type { AdminPairing, AdminTournamentDetail } from "../../api/adminQuali";
import {
  useQualiBo3s,
  useQualiBo3sMany,
  useSubmitQualiBo3s,
  type QualiBo3Revision,
  type QualiBo3s,
  type QualiBo3Status,
  type QualiBo3Table,
  type QualiSide,
} from "../../api/adminQualiBo3s";
import { ApiError, fieldError, formError } from "../../api/client";
import { onSubmit } from "../../features/AuthCard";
import { TextArea } from "../../features/TextArea";
import { de } from "../../i18n/de";
import { formatDateTime } from "../../lib/format";
import { Badge, Button, Card, CardBody, DialogCancel, DialogClose, DialogContent, Field, FormError, Select, Skeleton, useToast } from "../../ui";

const t = de.admin.qualiBo3s;
const common = de.admin;

const isDach = (d: QualiBo3s | undefined) => d?.format === "dach2027";

// Played pairings: the only ones the API takes Bo3s for.
const playedPairings = (data: AdminTournamentDetail) =>
  data.rounds.flatMap((r) => r.pairings).filter((p) => p.teamB !== null && p.resultStatus !== "pending");

export type Bo3Capture = {
  dach: boolean;
  played: AdminPairing[];
  // The pairing's current revision, 0 if none yet, undefined while unknown.
  revisionOf: (pairing: number) => number | undefined;
  loading: boolean;
  failed: boolean;
};

// useBo3Capture asks one played pairing for the tournament's format first, so
// a legacy qualifier costs one request and shows nothing new.
export function useBo3Capture(data: AdminTournamentDetail): Bo3Capture {
  const played = playedPairings(data);
  const probe = useQualiBo3s(played[0]?.id ?? null);
  const dach = isDach(probe.data);
  const all = useQualiBo3sMany(dach ? played.map((p) => p.id) : []);
  const revisions = new Map<number, number>();
  all.forEach((q, i) => q.data && revisions.set(played[i].id, q.data.currentRevision));
  return {
    dach,
    played,
    revisionOf: (pairing) => revisions.get(pairing),
    loading: probe.isLoading || all.some((q) => q.isLoading),
    failed: probe.isError || all.some((q) => q.isError),
  };
}

export function Bo3CaptureSummary({ capture, onOpen }: { capture: Bo3Capture; onOpen: (p: AdminPairing) => void }) {
  if (!capture.dach) return null;
  const missing = capture.played.filter((p) => capture.revisionOf(p.id) === 0);
  const done = capture.played.filter((p) => (capture.revisionOf(p.id) ?? 0) > 0).length;
  return (
    <Card>
      <CardBody className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="text-xl">{t.overview.title}</h2>
          <Badge tone="warning">{t.provisionalBadge}</Badge>
        </div>
        <p className="max-w-prose text-sm text-muted">{t.provisional}</p>
        {capture.failed ? (
          <p className="text-sm text-danger">{t.overview.failed}</p>
        ) : capture.loading ? (
          <p className="text-sm text-muted">{t.overview.loading}</p>
        ) : (
          <>
            <p className="text-sm">{missing.length === 0 ? t.overview.allDone : t.overview.progress(done, capture.played.length)}</p>
            {missing.length > 0 && (
              <div className="flex flex-col gap-2 rounded-lg border border-warning bg-surface-2 p-3 text-sm">
                <span>{t.overview.missingList}</span>
                <ul className="flex flex-col gap-1">
                  {missing.map((p) => (
                    <li key={p.id} className="flex flex-wrap items-center justify-between gap-2">
                      <span>
                        {p.teamA} – {p.teamB}
                      </span>
                      <Button variant="secondary" size="sm" onClick={() => onOpen(p)} aria-label={`${t.menu}: ${p.teamA} – ${p.teamB}`}>
                        {t.saveFirst}
                      </Button>
                    </li>
                  ))}
                </ul>
              </div>
            )}
          </>
        )}
      </CardBody>
    </Card>
  );
}

export function Bo3CaptureBadge({ revision }: { revision: number | undefined }) {
  if (revision === undefined) return <span className="text-muted">…</span>;
  return revision > 0 ? <Badge tone="success">{t.captured(revision)}</Badge> : <Badge tone="warning">{t.missingBadge}</Badge>;
}

type Row = { playerA: string; playerB: string; status: QualiBo3Status | ""; gamesA: string; gamesB: string; winner: string; forfeitBy: string };

const blankRow: Row = { playerA: "", playerB: "", status: "", gamesA: "", gamesB: "", winner: "", forfeitBy: "" };
const none = "none";

const toRow = (x: QualiBo3Table): Row => ({
  playerA: x.playerA === null ? none : String(x.playerA),
  playerB: x.playerB === null ? none : String(x.playerB),
  status: x.status,
  gamesA: String(x.gamesA),
  gamesB: String(x.gamesB),
  winner: x.winner ?? "",
  forfeitBy: x.forfeitBy ?? "",
});

const playerID = (v: string) => (v === "" || v === none ? null : Number(v));

const games = (v: string) => (/^\d+$/.test(v.trim()) ? Number(v) : NaN);

// check mirrors the API's checks so the admin reads them in German; the API
// still has the last word.
function check(rows: Row[]): string | null {
  if (rows.length === 0) return t.check.tables;
  for (const [i, r] of rows.entries()) {
    const n = i + 1;
    const a = playerID(r.playerA);
    const b = playerID(r.playerB);
    const ga = games(r.gamesA);
    const gb = games(r.gamesB);
    if (!(ga >= 0 && ga <= 2 && gb >= 0 && gb <= 2)) return t.check.games(n);
    if (a !== null && a === b) return t.check.samePlayer(n);
    if (r.status === "completed") {
      if (a === null || b === null) return t.check.players(n);
      const ok = (r.winner === "a" && ga > gb) || (r.winner === "b" && gb > ga) || (r.winner === "draw" && ga === gb && ga < 2);
      if (!ok) return t.check.winner(n);
    } else if (r.status === "forfeit" || r.status === "conceded") {
      if (!r.forfeitBy) return t.check.forfeitBy(n);
      if (ga > 1 || gb > 1) return t.check.forfeitGames(n);
      if ((ga > 0 || gb > 0) && (a === null || b === null)) return t.check.forfeitPlayers(n);
    } else {
      return `${t.table(n)}: ${t.status} – ${t.pick}`;
    }
  }
  return null;
}

const toTables = (rows: Row[]): QualiBo3Table[] =>
  rows.map((r, i) => {
    const played = r.status === "completed";
    return {
      table: i + 1,
      kind: "table",
      status: r.status as QualiBo3Status,
      playerA: playerID(r.playerA),
      playerB: playerID(r.playerB),
      gamesA: games(r.gamesA),
      gamesB: games(r.gamesB),
      ...(played ? { winner: r.winner as QualiBo3Table["winner"] } : { forfeitBy: r.forfeitBy as QualiBo3Table["forfeitBy"] }),
    };
  });

// QualiBo3Dialog enters or corrects a dach2027 qualifier pairing's
// individual Bo3s. The form keeps the revision it was opened on, so a save
// over someone else's newer revision is refused, never silently merged.
export function QualiBo3Dialog({ tournament, pairing, onDone }: { tournament: number; pairing: AdminPairing; onDone: () => void }) {
  const query = useQualiBo3s(pairing.id);
  const [snapshot, setSnapshot] = useState<QualiBo3s | null>(null);
  if (snapshot === null && query.data) setSnapshot(query.data);
  const opened = snapshot ?? query.data ?? null;
  const title = t.title(pairing.teamA, pairing.teamB ?? "");
  if (!opened) {
    return (
      <DialogContent title={title}>
        {query.isError ? <FormError>{query.error.message}</FormError> : <Skeleton className="h-48" />}
        <CloseRow />
      </DialogContent>
    );
  }
  const blocked = opened.ratingSeasonId === null ? t.notRated : opened.b === null ? t.bye : opened.status === "pending" ? t.notPlayed : null;
  if (blocked) {
    return (
      <DialogContent title={title}>
        <p className="text-sm">{blocked}</p>
        {isDach(opened) && <History data={opened} />}
        <CloseRow />
      </DialogContent>
    );
  }
  const latest = query.data ?? opened;
  return (
    <Bo3Form
      title={title}
      tournament={tournament}
      opened={opened}
      newer={latest.currentRevision !== opened.currentRevision ? latest.currentRevision : null}
      onReload={() => void query.refetch().then((r) => r.data && setSnapshot(r.data))}
      onStale={() => void query.refetch()}
      onDone={onDone}
    />
  );
}

function CloseRow() {
  return (
    <div className="flex justify-end">
      <DialogClose asChild>
        <Button variant="secondary">{common.done}</Button>
      </DialogClose>
    </div>
  );
}

function Bo3Form({
  title,
  tournament,
  opened,
  newer,
  onReload,
  onStale,
  onDone,
}: {
  title: string;
  tournament: number;
  opened: QualiBo3s;
  newer: number | null;
  onReload: () => void;
  onStale: () => void;
  onDone: () => void;
}) {
  const b = opened.b!;
  const save = useSubmitQualiBo3s(opened.pairing);
  const toast = useToast();
  const base = opened.currentRevision;
  const initial = base > 0 ? opened.revisions[opened.revisions.length - 1].tables.map(toRow) : [blankRow];
  const [rows, setRows] = useState<Row[]>(initial);
  const [reason, setReason] = useState("");
  const [problem, setProblem] = useState<string | null>(null);
  // A reload starts the form over on the newer revision, in the same dialog.
  const [shown, setShown] = useState(base);
  if (shown !== base) {
    setShown(base);
    setRows(initial);
    setReason("");
    setProblem(null);
  }
  const dirty = reason.trim() !== "" || JSON.stringify(rows) !== JSON.stringify(initial);
  const correction = base > 0;
  const error = save.variables?.baseRevision === base ? save.error : null;
  const stale = error instanceof ApiError && error.code === "stale";
  const set = (i: number, patch: Partial<Row>) => setRows((rs) => rs.map((r, j) => (j === i ? { ...r, ...patch } : r)));
  const submit = () => {
    const issue = check(rows);
    setProblem(issue);
    if (issue) return;
    save.mutate(
      { tournamentId: tournament, baseRevision: base, reason: reason.trim(), tables: toTables(rows) },
      {
        onSuccess: (body) => {
          const rev = body.revision ?? body.currentRevision;
          toast({ title: body.created === false ? t.unchanged(rev) : t.saved(rev), tone: "success" });
          onDone();
        },
        onError: (err) => {
          if (err instanceof ApiError && err.code === "stale") onStale();
        },
      },
    );
  };
  const sideOptions = (side: QualiSide) => [{ value: none, label: t.noPlayer }, ...side.roster.map((p) => ({ value: String(p.id), label: p.name }))];
  return (
    <DialogContent title={title} description={t.provisional} dirty={dirty} className="max-h-[calc(100dvh-2rem)] max-w-3xl overflow-y-auto">
      <form className="flex flex-col gap-4" onSubmit={onSubmit(submit)}>
        <div className="flex flex-col gap-1 text-sm">
          {opened.gamesA !== null && opened.gamesB !== null && <p className="text-muted">{t.teamResult(opened.gamesA, opened.gamesB)}</p>}
          {correction ? (
            <p>{t.current(base, formatDateTime(opened.revisions[opened.revisions.length - 1].enteredAt) ?? "")}</p>
          ) : (
            <p className="rounded-lg border border-warning bg-surface-2 p-3">{t.missing}</p>
          )}
        </div>
        {(newer !== null || stale) && (
          <div role="alert" className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-danger bg-surface-2 p-3 text-sm">
            <span>{t.changedMeanwhile(newer ?? base + 1)}</span>
            <Button variant="secondary" size="sm" onClick={onReload}>
              {t.reload}
            </Button>
          </div>
        )}
        {rows.length === 0 && <p className="text-sm text-muted">{t.noTables}</p>}
        <ol className="flex flex-col gap-3">
          {rows.map((r, i) => {
            const n = i + 1;
            const played = r.status === "completed";
            return (
              <li key={i}>
                <fieldset className="flex flex-col gap-3 rounded-lg border border-border p-3">
                  <legend className="px-1 font-semibold">{t.table(n)}</legend>
                  <div className="grid gap-3 sm:grid-cols-2">
                    <Select label={`${t.table(n)}: ${t.playerOf(opened.a.teamName)}`} placeholder={t.pick} value={r.playerA} onValueChange={(v) => set(i, { playerA: v })} className="w-full" options={sideOptions(opened.a)} />
                    <Select label={`${t.table(n)}: ${t.playerOf(b.teamName)}`} placeholder={t.pick} value={r.playerB} onValueChange={(v) => set(i, { playerB: v })} className="w-full" options={sideOptions(b)} />
                  </div>
                  <div className="grid gap-3 sm:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)_minmax(0,1fr)_minmax(0,1.4fr)] sm:items-end">
                    <Select
                      label={`${t.table(n)}: ${t.status}`}
                      placeholder={t.pick}
                      value={r.status}
                      onValueChange={(v) => set(i, { status: v as QualiBo3Status, winner: "", forfeitBy: "" })}
                      className="w-full"
                      options={(["completed", "forfeit", "conceded"] as const).map((s) => ({ value: s, label: t.statuses[s] }))}
                    />
                    <Field label={`${t.table(n)}: ${t.gamesOf(opened.a.teamName)}`} type="number" inputMode="numeric" min={0} max={2} value={r.gamesA} onChange={(e) => set(i, { gamesA: e.target.value })} />
                    <Field label={`${t.table(n)}: ${t.gamesOf(b.teamName)}`} type="number" inputMode="numeric" min={0} max={2} value={r.gamesB} onChange={(e) => set(i, { gamesB: e.target.value })} />
                    {played ? (
                      <Select
                        label={`${t.table(n)}: ${t.winner}`}
                        placeholder={t.pick}
                        value={r.winner}
                        onValueChange={(v) => set(i, { winner: v })}
                        className="w-full"
                        options={[
                          { value: "a", label: t.winners.a(opened.a.teamName) },
                          { value: "b", label: t.winners.b(b.teamName) },
                          { value: "draw", label: t.winners.draw },
                        ]}
                      />
                    ) : r.status ? (
                      <Select
                        label={`${t.table(n)}: ${t.forfeitBy}`}
                        placeholder={t.pick}
                        value={r.forfeitBy}
                        onValueChange={(v) => set(i, { forfeitBy: v })}
                        className="w-full"
                        options={[
                          { value: "a", label: t.forfeitSides.a(opened.a.teamName) },
                          { value: "b", label: t.forfeitSides.b(b.teamName) },
                          { value: "both", label: t.forfeitSides.both },
                        ]}
                      />
                    ) : (
                      <span />
                    )}
                  </div>
                  <div>
                    <Button variant="ghost" size="sm" onClick={() => setRows((rs) => rs.filter((_, j) => j !== i))}>
                      {t.removeTable(n)}
                    </Button>
                  </div>
                </fieldset>
              </li>
            );
          })}
        </ol>
        <div>
          <Button variant="secondary" disabled={rows.length >= 64} onClick={() => setRows((rs) => [...rs, blankRow])}>
            <Plus />
            {t.addTable}
          </Button>
        </div>
        <TextArea
          label={correction ? t.reason : t.reasonFirst}
          hint={correction ? t.reasonHint : undefined}
          required={correction}
          maxLength={1000}
          value={reason}
          error={fieldError(error, "reason")}
          onChange={(e) => setReason(e.target.value)}
        />
        <FormError>{problem ?? (stale ? undefined : formError(error, ["reason"]))}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{common.cancel}</DialogCancel>
          <Button type="submit" disabled={save.isPending || newer !== null || stale || rows.length === 0 || (correction && reason.trim() === "")}>
            {correction ? t.saveCorrection : t.saveFirst}
          </Button>
        </div>
        <History data={opened} />
      </form>
    </DialogContent>
  );
}

function History({ data }: { data: QualiBo3s }) {
  const names = new Map([...data.a.roster, ...(data.b?.roster ?? [])].map((p) => [p.id, p.name]));
  const name = (id: number | null) => (id === null ? t.nobody : (names.get(id) ?? `#${id}`));
  const teamB = data.b?.teamName ?? "";
  const side = (s: string | undefined) => (s === "a" ? data.a.teamName : s === "b" ? teamB : s === "both" ? t.forfeitSides.both : s === "draw" ? t.winners.draw : "");
  const line = (x: QualiBo3Table) =>
    `${t.table(x.table)}: ${name(x.playerA)} ${x.gamesA}:${x.gamesB} ${name(x.playerB)} · ` +
    (x.status === "completed" ? `${t.winner} ${side(x.winner)}` : t.forfeitLine(t.statuses[x.status], side(x.forfeitBy)));
  return (
    <section className="flex flex-col gap-2 border-t border-border pt-3">
      <h3 className="font-semibold">{t.history}</h3>
      {data.revisions.length === 0 ? (
        <p className="text-sm text-muted">{t.noHistory}</p>
      ) : (
        <ol className="flex flex-col gap-3" aria-label={t.history}>
          {[...data.revisions].reverse().map((r: QualiBo3Revision) => (
            <li key={r.revision} className="flex flex-col gap-1 text-sm">
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-medium">{t.version(r.revision)}</span>
                {r.revision === data.currentRevision && <Badge tone="accent">{t.currentBadge}</Badge>}
                <span className="text-muted">
                  {[t.enteredAt(formatDateTime(r.enteredAt) ?? r.enteredAt), r.enteredBy !== null && t.enteredBy(r.enteredBy)].filter(Boolean).join(" ")}
                </span>
              </div>
              <p className="text-muted">{r.reason ?? (r.revision === 1 ? t.firstEntry : t.nobody)}</p>
              <ul className="flex flex-col text-xs">
                {r.tables.map((x) => (
                  <li key={x.table}>{line(x)}</li>
                ))}
              </ul>
            </li>
          ))}
        </ol>
      )}
    </section>
  );
}
