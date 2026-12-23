import { useId, type ReactNode } from "react";
import type { DeckCheck, DeckEditable, DeckMatchRef, DeckProblem } from "../../api/managerDecks";
import { de } from "../../i18n/de";
import { Card, CardBody, CardHeader, CardTitle, type BadgeTone } from "../../ui";

const t = de.manager.decks;

export function DeckPanel({ title, aside, children }: { title: string; aside?: ReactNode; children: ReactNode }) {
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

export function stageText(m: DeckMatchRef) {
  if (m.stage !== "regular") return de.admin.overview.stage[m.stage] ?? m.stage;
  return m.matchdayNo !== null ? t.matchday(m.matchdayNo) : null;
}

export const editableTone: Record<DeckEditable, BadgeTone> = { full: "success", empty_only: "warning", none: "neutral" };

function problemText(p: DeckProblem) {
  const card = p.card ?? "";
  const n = p.count ?? 0;
  switch (p.code) {
    case "unknown_card":
      return t.problems.unknown_card(card);
    case "too_few":
      return t.problems.too_few(n);
    case "too_many_copies":
      return t.problems.too_many_copies(card, n, p.limit ?? 4);
    case "inks":
      return t.problems.inks(n);
    case "not_legal":
      return t.problems.not_legal(card);
    case "not_released":
      return t.problems.not_released(card);
    case "banned":
      return t.problems.banned(card);
    case "no_cutoff":
      return t.problems.no_cutoff;
  }
}

export function Problems({ problems }: { problems: DeckProblem[] }) {
  if (problems.length === 0) return null;
  return (
    <ul className="flex list-disc flex-col gap-0.5 pl-5 text-xs text-danger">
      {problems.map((p, i) => (
        <li key={i} className="break-words">
          {problemText(p)}
        </li>
      ))}
    </ul>
  );
}

export function IgnoredLines({ lines }: { lines: DeckCheck["ignored"] }) {
  if (lines.length === 0) return null;
  return (
    <div className="flex flex-col gap-1 rounded-lg border border-warning p-2 text-xs">
      <p className="font-medium">{t.ignored(lines.length)}</p>
      <ul className="flex list-disc flex-col gap-0.5 pl-5">
        {lines.map((l) => (
          <li key={l.line} className="break-words">
            {t.ignoredLine(l.line, l.text)}
          </li>
        ))}
      </ul>
      <p className="text-muted">{t.ignoredHint}</p>
    </div>
  );
}
