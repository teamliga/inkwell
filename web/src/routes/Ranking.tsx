import { Link, useSearchParams } from "react-router";
import { useElo, type EloDivision, type EloPlayer, type EloResponse } from "../api/elo";
import { PlayerAvatar } from "../features/PlayerAvatar";
import { TeamCrest } from "../features/TeamCrest";
import { de } from "../i18n/de";
import { useTitle } from "../lib/useTitle";
import {
  Button,
  Card,
  CardBody,
  CardHeader,
  CardTitle,
  EmptyState,
  Query,
  SearchField,
  Select,
  Skeleton,
  Table,
  Tabs,
  TabsList,
  TabsTrigger,
  TD,
  TH,
  TR,
} from "../ui";
import { fold } from "../lib/fold";

const t = de.ranking;

function positiveInt(value: string | null) {
  const n = Number(value);
  return Number.isInteger(n) && n > 0 ? n : undefined;
}

// Division 0 holds players whose team played only a rated qualifier.
function divisionParam(value: string | null) {
  if (value === null || value === "") return undefined;
  const n = Number(value);
  return Number.isInteger(n) && n >= 0 ? n : undefined;
}

const isBo3 = (data: EloResponse) => data.ratingMethod === "bo3";

function Abbr({ col }: { col: readonly [string, string] }) {
  return <abbr title={col[1]}>{col[0]}</abbr>;
}

function record(p: EloPlayer) {
  return p.draws > 0 ? `${p.wins}–${p.losses}–${p.draws}` : `${p.wins}–${p.losses}`;
}

function RankingTable({ division, words, bo3 }: { division: EloDivision; words: string[]; bo3: boolean }) {
  const rows = division.players.filter((p) => words.every((w) => fold(`${p.name} ${p.teamName}`).includes(w)));
  if (rows.length === 0) return <p className="p-4 text-sm text-muted">{t.noMatch}</p>;
  return (
    <Table aria-label={division.division}>
      <thead>
        <tr>
          <TH align="left" className="w-12">
            {t.cols.rank}
          </TH>
          <TH align="left">{t.cols.player}</TH>
          <TH>{t.cols.elo}</TH>
          <TH className="hidden sm:table-cell">
            <Abbr col={t.cols.peak} />
          </TH>
          <TH className="hidden sm:table-cell">
            <Abbr col={bo3 ? t.bo3.games : t.cols.games} />
          </TH>
          <TH>
            <Abbr col={t.cols.record} />
          </TH>
        </tr>
      </thead>
      <tbody>
        {rows.map((p) => (
          <TR key={p.slug}>
            <TD align="left">
              <span className="text-muted">{p.rank}</span>
            </TD>
            <TD align="left" wrap>
              <span className="flex min-w-0 items-center gap-2.5">
                <PlayerAvatar slug={p.slug} name={p.name} image={p.imageUrl} className="hidden size-8 sm:inline-flex" />
                <span className="min-w-0">
                  <Link to={`/player/${p.slug}`} className="block truncate font-medium">
                    {p.name}
                  </Link>
                  <Link to={`/team/${p.teamSlug}`} className="flex min-w-0 items-center gap-1 text-xs text-muted no-underline hover:underline">
                    <TeamCrest slug={p.teamSlug} name={p.teamName} className="size-4" />
                    <span className="truncate">{p.teamName}</span>
                  </Link>
                </span>
              </span>
            </TD>
            <TD className="font-display text-base font-semibold">{p.elo}</TD>
            <TD className="hidden text-muted sm:table-cell">{p.peak}</TD>
            <TD className="hidden sm:table-cell">{p.games}</TD>
            <TD>{record(p)}</TD>
          </TR>
        ))}
      </tbody>
    </Table>
  );
}

function QualifierNotice({ data }: { data: EloResponse }) {
  const q = data.qualifier;
  if (!q || q.status === "none") return null;
  if (q.status === "rated") return <p className="text-sm text-muted">{t.qualifier.rated(q.tournaments)}</p>;
  return (
    <p role="status" className="rounded-lg border border-warning bg-surface-2 p-3 text-sm">
      {q.status === "missing" ? t.qualifier.missing(q.missingPairings.length) : t.qualifier.invalid}
    </p>
  );
}

function Rules({ data }: { data: EloResponse }) {
  const bo3 = isBo3(data);
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t.how}</CardTitle>
      </CardHeader>
      <CardBody className="space-y-2 text-sm text-muted">
        <ul className="list-disc space-y-1.5 pl-5">
          {(bo3 ? t.bo3.rules : t.rules)(data.startElo, data.kFactor).map((r) => (
            <li key={r}>{r}</li>
          ))}
          <li>{bo3 ? t.bo3.events : t.playoffs(data.includesPlayoffs)}</li>
        </ul>
      </CardBody>
    </Card>
  );
}

function RankingSkeleton() {
  return (
    <Card aria-busy className="space-y-3 p-5">
      <span className="sr-only">{de.common.loading}</span>
      {Array.from({ length: 8 }, (_, i) => (
        <Skeleton key={i} className="h-10 w-full" />
      ))}
    </Card>
  );
}

function Ranking({ data, division, q, onDivision, onReset }: {
  data: EloResponse;
  division: number;
  q: string;
  onDivision: (d: number) => void;
  onReset: () => void;
}) {
  if (data.season === null) return <EmptyState title={t.noSeason} />;
  if (data.divisions.length === 0) return <EmptyState title={t.noPlayers} />;
  const current = data.divisions.find((d) => d.divisionNo === division) ?? data.divisions[0];
  const words = fold(q).split(/\s+/).filter(Boolean);
  return (
    <div className="grid grid-cols-1 items-start gap-6 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
      <div className="space-y-4">
        <QualifierNotice data={data} />
        <Tabs value={String(current.divisionNo)} onValueChange={(v) => onDivision(Number(v))}>
          <TabsList aria-label={de.levels(isBo3(data)).many} className="mb-4">
            {data.divisions.map((d) => (
              <TabsTrigger key={d.divisionNo} value={String(d.divisionNo)}>
                {d.division}
              </TabsTrigger>
            ))}
          </TabsList>
          <Card role="region" aria-label={current.division}>
            <div className="px-1 pt-2 sm:px-2">
              <RankingTable division={current} words={words} bo3={isBo3(data)} />
            </div>
            {words.length > 0 && (
              <div className="px-4 pb-4">
                <Button variant="ghost" size="sm" onClick={onReset}>
                  {t.resetSearch}
                </Button>
              </div>
            )}
          </Card>
        </Tabs>
      </div>
      <Rules data={data} />
    </div>
  );
}

export default function RankingPage() {
  useTitle(t.title);
  const [params, setParams] = useSearchParams();
  const season = positiveInt(params.get("saison"));
  const division = divisionParam(params.get("division")) ?? 1;
  const q = params.get("q") ?? "";
  const query = useElo(season);

  const update = (changes: Record<string, string | number | undefined>) =>
    setParams(
      (p) => {
        const next = new URLSearchParams(p);
        for (const [key, value] of Object.entries(changes)) {
          if (value === undefined || value === "") next.delete(key);
          else next.set(key, String(value));
        }
        return next;
      },
      { replace: true },
    );

  const data = query.data;
  const options = data?.seasonOptions ?? [];
  return (
    <>
      <div className="mb-6 flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-3xl">{t.title}</h1>
          <p className="mt-2 max-w-xl text-muted">{data && isBo3(data) ? t.bo3.intro : t.intro}</p>
        </div>
        <div className="flex flex-wrap items-end gap-4">
          {data && data.divisions.length > 0 && (
            <SearchField
              label={t.search}
              value={q}
              onValueChange={(v) => update({ q: v })}
              placeholder={t.searchPlaceholder}
              className="w-56"
            />
          )}
          {options.length > 1 && data?.season != null && (
            <Select
              label={t.season}
              value={String(data.season)}
              onValueChange={(v) => {
                const id = Number(v);
                update({ saison: options.find((o) => o.id === id)?.current ? undefined : id });
              }}
              options={options.map((o) => ({ value: String(o.id), label: o.name }))}
            />
          )}
        </div>
      </div>
      <Query query={query} loading={<RankingSkeleton />}>
        {(d) => (
          <Ranking
            data={d}
            division={division}
            q={q}
            onDivision={(n) => update({ division: n === 1 ? undefined : n })}
            onReset={() => update({ q: undefined })}
          />
        )}
      </Query>
    </>
  );
}
