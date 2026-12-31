import { de } from "../i18n/de";
import { cn } from "../lib/cn";
import { inks } from "../lib/seed";

export type Ink = (typeof inks)[number];

function isInk(s: string): s is Ink {
  return (inks as readonly string[]).includes(s);
}

const names = de.inks.names;

export function inkLabel(combo: string | null) {
  return (combo ?? "").split("_").filter(isInk).map((ink) => names[ink]).join(" · ");
}

const gem: Record<Ink, { fill: string; facet: string; stroke: string }> = {
  amber: { fill: "fill-ink-amber-soft", facet: "fill-ink-amber", stroke: "stroke-ink-amber" },
  amethyst: { fill: "fill-ink-amethyst-soft", facet: "fill-ink-amethyst", stroke: "stroke-ink-amethyst" },
  emerald: { fill: "fill-ink-emerald-soft", facet: "fill-ink-emerald", stroke: "stroke-ink-emerald" },
  ruby: { fill: "fill-ink-ruby-soft", facet: "fill-ink-ruby", stroke: "stroke-ink-ruby" },
  sapphire: { fill: "fill-ink-sapphire-soft", facet: "fill-ink-sapphire", stroke: "stroke-ink-sapphire" },
  steel: { fill: "fill-ink-steel-soft", facet: "fill-ink-steel", stroke: "stroke-ink-steel" },
};

export function InkIcon({ ink, outlined, className }: { ink: Ink; outlined?: boolean; className?: string }) {
  const c = gem[ink];
  return (
    <svg viewBox="0 0 48 48" aria-hidden className={cn("size-6 shrink-0 overflow-visible", className)}>
      {outlined && <path d="M24 3 41 20 24 45 7 20Z" className="fill-none stroke-(--gem-gap,var(--frame-bg,var(--surface)))" strokeWidth="8" strokeLinejoin="round" />}
      <path d="M24 3 41 20 24 45 7 20Z" className={cn(c.fill, c.stroke)} strokeWidth="2.5" strokeLinejoin="round" />
      <path d="M24 3 41 20H7Z" className={c.facet} />
      <path d="M24 9 32 20H16Z" className="fill-white" fillOpacity="0.35" />
    </svg>
  );
}

// InkPair shows a deck's inks, e.g. for the combo id "amber_steel", as gems
// with their names. Where space is short (compact), the names are left to
// screen readers and the tooltip; in a narrow column (wrap), they go below.
export function InkPair({
  combo,
  reverse,
  compact,
  wrap,
  className,
}: {
  combo: string | null;
  reverse?: boolean;
  compact?: boolean;
  wrap?: boolean;
  className?: string;
}) {
  const list = (combo ?? "").split("_").filter(isInk);
  if (list.length === 0) return null;
  const text = inkLabel(combo);
  return (
    <span
      title={text}
      className={cn("inline-flex max-w-full min-w-0 items-center gap-1.5 text-xs text-muted", reverse && "flex-row-reverse", wrap && "flex-wrap gap-y-0.5", className)}
    >
      <span className="inline-flex shrink-0">
        {list.map((ink, i) => (
          <InkIcon key={ink} ink={ink} outlined={i > 0} className={cn(i > 0 && "-ml-3")} />
        ))}
      </span>
      <span className={cn(!wrap && "truncate", compact && "sr-only")}>{text}</span>
    </span>
  );
}
