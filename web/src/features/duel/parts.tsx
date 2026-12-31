import { useEffect, useMemo, useState } from "react";
import type { DuelAction, DuelOptions, DuelRosterPlayer, DuelSide, DuelView } from "../../api/duel";
import { de } from "../../i18n/de";
import { cn } from "../../lib/cn";

export const sides: DuelSide[] = ["a", "b"];

export const other = (side: DuelSide): DuelSide => (side === "a" ? "b" : "a");

export const can = (view: DuelView, action: DuelAction) => view.viewer.can.includes(action);

// The sides the viewer acts for: a team member their own, an admin either
// (the server takes it as `team`).
export function actingSides(view: DuelView): DuelSide[] {
  if (view.viewer.side) return [view.viewer.side];
  return view.viewer.role === "admin" ? sides : [];
}

export const teamField = (view: DuelView, side: DuelSide) => (view.viewer.side ? {} : { team: side });

export const isOfficial = (view: DuelView) => view.viewer.role === "admin" || view.viewer.role === "judge";

export function rosterPlayer(options: DuelOptions | undefined, side: DuelSide, slug: string | undefined): DuelRosterPlayer | undefined {
  return slug === undefined ? undefined : options?.[side].find((p) => p.slug === slug);
}

// The server decides the phase; the client clock only counts, shifted by how
// far it is off the server's.
export function useServerNow(serverNow: string) {
  const offset = useMemo(() => Date.parse(serverNow) - Date.now(), [serverNow]);
  const [now, setNow] = useState(() => Date.now() + offset);
  useEffect(() => {
    setNow(Date.now() + offset);
    const timer = setInterval(() => setNow(Date.now() + offset), 1000);
    return () => clearInterval(timer);
  }, [offset]);
  return now;
}

export function DeckText({ list, className }: { list: string; className?: string }) {
  return (
    <details className="max-w-full text-xs">
      <summary className="cursor-pointer text-link">{de.duel.lineup.showList}</summary>
      <pre className={cn("mt-1 max-h-60 overflow-auto rounded-lg p-2 text-left whitespace-pre-wrap", className ?? "bg-surface")}>{list}</pre>
    </details>
  );
}
