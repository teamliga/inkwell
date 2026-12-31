import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { getJSON, postJSON } from "./client";

export type DuelSide = "a" | "b";

export type DuelRole = "spectator" | "team" | "judge" | "admin";

export type DuelPhase = "lineup" | "locked" | "revealed" | "check_in" | "roll" | "seating" | "playing" | "decider" | "review" | "published";

export type DuelAction =
  | "open"
  | "lineup"
  | "check_in"
  | "roll"
  | "seat"
  | "start"
  | "choose"
  | "game"
  | "void"
  | "extra_turn"
  | "time"
  | "escalate"
  | "take_escalation"
  | "close_escalation"
  | "captain"
  | "confirm"
  | "dispute"
  | "close_dispute"
  | "no_show"
  | "void_no_show"
  | "concede"
  | "void_concession"
  | "reset";

export type DuelPlayer = { slug: string; name: string };

export type DuelLineupPlayer = { player: DuelPlayer; deck?: number; ink: string; inks: string[]; list?: string; notAttested?: boolean };

// players is null while the viewer may not see who plays.
export type DuelLineup = { submitted: boolean; players: DuelLineupPlayer[] | null };

export type DuelTableSide = { player: DuelPlayer | null; ink?: string; inks?: string[]; list?: string };

export type DuelGame = { no: number; onPlay: DuelSide; winner: DuelSide };

export type DuelTable = {
  no: number;
  round: number;
  blind: DuelSide | null;
  a: DuelTableSide;
  b: DuelTableSide;
  startedAt: string | null;
  timeAt: string | null;
  overtime: boolean;
  // Extra turns begun after the 60 minutes; total is 0 at the captains' Bo1,
  // which has none.
  extraTurns: number;
  extraTurnsTotal: number;
  timeCalled: boolean;
  // The side whose player conceded; games stay as played, score counts the
  // concession (the other side two games in total).
  conceded: DuelSide | null;
  games: DuelGame[];
  score: { a: number; b: number };
  done: boolean;
  outcome: DuelSide | "draw" | null;
  nextOnPlay: DuelSide | null;
  chooser: DuelSide | null;
};

export type DuelResult = {
  matchesA: number;
  matchesB: number;
  matchesDrawn: number;
  gamesA: number;
  gamesB: number;
  winner: DuelSide | "";
  pointsA: number;
  pointsB: number;
  decider?: DuelSide;
  rulingNeeded?: boolean;
  noShow?: DuelSide;
  revision: number;
  final: boolean;
  publishedRevision: number | null;
  confirmed: { a: number | null; b: number | null };
  disputed: boolean;
  // An admin's correction that is the official result in place of the room's.
  correction?: number;
};

export type DuelEscalation = {
  seq: number;
  at: string;
  team: DuelSide | null;
  table: number | null;
  note: string;
  // A judge is on it; mine when that is the viewer.
  taken: boolean;
  mine: boolean;
  closed: boolean;
};

export type DuelEvent = { seq: number; type: string; at: string; team: DuelSide | null; data: Record<string, unknown> };

export type DuelGates = { lineups: string | null; reveal: string | null; checkIn: string | null; roll: string | null; start: string | null };

export type DuelView = {
  matchId: number;
  format: "dach2027";
  seq: number;
  serverNow: string;
  phase: DuelPhase;
  gates: DuelGates;
  opened: boolean;
  viewer: { role: DuelRole; side: DuelSide | null; can: DuelAction[] };
  teams: { a: DuelPlayer; b: DuelPlayer };
  lineups: { a: DuelLineup; b: DuelLineup };
  checkedIn: { a: boolean; b: boolean };
  blockers: string[];
  roll: { rounds: { a?: number; b?: number }[]; winner: DuelSide | null };
  teamA: DuelSide | null;
  nextSeat: { table: number; side: DuelSide; blind: boolean } | null;
  tables: DuelTable[];
  captainsNamed?: { a: boolean; b: boolean };
  result: DuelResult | null;
  escalations?: DuelEscalation[];
  log: DuelEvent[];
};

// The JSON form of draft.DuelCommand; the server reads only the fields of its type.
export type DuelCommand = {
  type: DuelAction;
  team?: DuelSide;
  lineup?: { player: number; deck: number }[];
  player?: number;
  table?: number;
  game?: number;
  winner?: DuelSide;
  onPlay?: DuelSide;
  value?: number;
  revision?: number;
  note?: string;
  escalation?: number;
};

export type DuelRosterDeck = { id: number; inks: string; legal: boolean };

export type DuelRosterPlayer = { id: number; slug: string; name: string; eligible: boolean; decks: DuelRosterDeck[] };

// What the viewer may put into lineups, seats and captains: the
// numeric ids the view leaves out.
export type DuelOptions = { a: DuelRosterPlayer[]; b: DuelRosterPlayer[] };

export const duelPath = (id: number) => `/api/duel/${id}`;
export const duelKey = (id: number) => ["duel", id] as const;
const optionsKey = (id: number) => ["duel", id, "options"] as const;

// Views from the stream and from commands can arrive out of order; a time
// gate changes the phase without a new event, so serverNow breaks seq ties.
function newer(next: DuelView, old: DuelView | undefined) {
  if (!old || next.seq > old.seq) return true;
  return next.seq === old.seq && Date.parse(next.serverNow) >= Date.parse(old.serverNow);
}

export function storeDuel(client: QueryClient, view: DuelView) {
  client.setQueryData<DuelView>(duelKey(view.matchId), (old) => (newer(view, old) ? view : old));
}

// Before the reveal a spectator sees nothing that changes by event, so it polls.
export const isQuietSpectator = (view: DuelView) => view.viewer.role === "spectator" && (view.phase === "lineup" || view.phase === "locked");

export type DuelConnection = "live" | "reconnecting";

const quietPollMs = 60_000;
const firstRetryMs = 1000;
const maxRetryMs = 30_000;

// EventSource retries a dropped connection by itself but gives up for good on
// any non-200 answer, so then the hook reconnects with backoff and refetches
// what it missed.
export function useDuel(id: number) {
  const client = useQueryClient();
  const query = useQuery({
    queryKey: duelKey(id),
    queryFn: ({ signal }) => getJSON<DuelView>(duelPath(id), signal),
    staleTime: Infinity,
    refetchOnWindowFocus: false,
    refetchInterval: (q) => (q.state.data && isQuietSpectator(q.state.data) ? quietPollMs : false),
  });
  const [connection, setConnection] = useState<DuelConnection>("live");
  const live = query.data !== undefined && !isQuietSpectator(query.data);
  useEffect(() => {
    if (!live || typeof EventSource === "undefined") return;
    let source: EventSource | null = null;
    let retry: ReturnType<typeof setTimeout> | undefined;
    let delay = firstRetryMs;
    const onState = (e: MessageEvent<string>) => {
      setConnection("live");
      try {
        storeDuel(client, JSON.parse(e.data) as DuelView);
      } catch {
        void client.invalidateQueries({ queryKey: duelKey(id), exact: true });
      }
    };
    const connect = () => {
      const es = new EventSource(`${duelPath(id)}/events`);
      source = es;
      es.addEventListener("open", () => {
        delay = firstRetryMs;
        setConnection("live");
      });
      es.addEventListener("state", onState);
      es.addEventListener("error", () => {
        setConnection("reconnecting");
        if (es.readyState !== EventSource.CLOSED) return;
        es.close();
        void client.invalidateQueries({ queryKey: duelKey(id), exact: true });
        retry = setTimeout(connect, delay);
        delay = Math.min(delay * 2, maxRetryMs);
      });
    };
    connect();
    return () => {
      clearTimeout(retry);
      source?.close();
      setConnection("live");
    };
  }, [id, live, client]);
  return { query, connection };
}

export function useDuelCommand(id: number) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (cmd: DuelCommand) => postJSON<DuelView>(duelPath(id), cmd),
    onSuccess: (view) => storeDuel(client, view),
  });
}

export function useDuelOptions(id: number, enabled: boolean) {
  return useQuery({
    queryKey: optionsKey(id),
    queryFn: ({ signal }) => getJSON<DuelOptions>(`${duelPath(id)}/options`, signal),
    enabled,
    staleTime: 60_000,
  });
}
