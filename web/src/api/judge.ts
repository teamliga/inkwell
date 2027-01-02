import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { getJSON, postJSON } from "./client";
import { storeDuel, type DuelView } from "./duel";
import type { DayRange } from "../lib/format";
import type { Stage } from "./matches";

// The judge dashboard (/judge) and the public judge test (/judge-test#<token>).

export type TeamRef = { slug: string; name: string };

export type JudgeMatch = {
  id: number;
  stage: Stage;
  matchday: string | null;
  matchdayDates: DayRange | null;
  division: number | null;
  // Set for a match in Liga 1 or Liga 2 only (Season 4).
  format?: "dach2027";
  scheduledAt: string | null;
  teamA: TeamRef;
  teamB: TeamRef;
  hasResult: boolean;
  fits: boolean;
  canRelease: boolean;
  published: boolean;
  // Whether the judge asking could claim it now.
  claimable: boolean;
  // Who claimed it; the name is null for an account without one.
  judge: { name: string | null; mine: boolean } | null;
  streamer: string | null;
  streamUrl: string | null;
  vodUrl: string | null;
};

// mine and open feed the overview and the claim list; all is the current
// season's whole calendar.
export type JudgeMatches = { mine: JudgeMatch[]; open: JudgeMatch[]; all: JudgeMatch[] };

export type JudgeSlot = { id: number; startsAt: string; endsAt: string; note: string | null };

export type NewJudgeSlot = { startsAt: string; endsAt: string; note?: string };

// The server sends at most this many warnings, the newest.
export const maxJudgeWarnings = 500;

export type JudgeWarning = {
  id: number;
  issuedAt: string;
  matchId: number | null;
  team: TeamRef;
  player: { slug: string; name: string } | null;
  category: { code: string; name: string; level: string };
  note: string;
  revokedAt: string | null;
  // Who issued it; null when the account is gone or has no name.
  issuedBy: string | null;
  mine: boolean;
};

// An open call for a judge from a Season 4 duel room.
export type JudgeCall = {
  matchId: number;
  seq: number;
  at: string;
  table: number | null;
  // The name of the team that called; null when an admin did.
  team: string | null;
  teamA: TeamRef;
  teamB: TeamRef;
  stage: Stage;
  matchday: number | null;
  // null for a judge of one of the two teams, who can't take the call either.
  note: string | null;
  conflict: boolean;
  takenBy: { name: string | null; mine: boolean } | null;
};

const matchesKey = ["judge", "matches"] as const;
const callsKey = ["judge", "calls"] as const;
const slotsKey = ["judge", "slots"] as const;

export function useJudgeMatches() {
  return useQuery({ queryKey: matchesKey, queryFn: ({ signal }) => getJSON<JudgeMatches>("/api/judge/matches", signal) });
}

const callsPollMs = 20_000;

export function useJudgeCalls() {
  return useQuery({
    queryKey: callsKey,
    queryFn: ({ signal }) => getJSON<JudgeCall[]>("/api/judge/calls", signal),
    staleTime: 0,
    refetchInterval: callsPollMs,
  });
}

export function useTakeCall() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ matchId, seq }: Pick<JudgeCall, "matchId" | "seq">) =>
      postJSON<DuelView>(`/api/duel/${matchId}`, { type: "take_escalation", escalation: seq }),
    onSuccess: (view) => storeDuel(client, view),
    onSettled: () => client.invalidateQueries({ queryKey: callsKey }),
  });
}

// A claim changes who judges the match, which its draft room shows.
function useMatchMutation(action: "claim" | "release") {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => postJSON<JudgeMatches>(`/api/judge/matches/${id}/${action}`, {}),
    onSuccess: (body) => {
      client.setQueryData(matchesKey, body);
      void client.invalidateQueries({ predicate: (q) => q.queryKey[0] !== "judge" && q.queryKey[0] !== "auth" });
    },
  });
}

export const useClaimMatch = () => useMatchMutation("claim");

export const useReleaseMatch = () => useMatchMutation("release");

export function useJudgeSlots() {
  return useQuery({ queryKey: slotsKey, queryFn: ({ signal }) => getJSON<JudgeSlot[]>("/api/judge/slots", signal) });
}

// Windows decide which open matches fit, so the match list is refetched too.
function useSlotMutation<V>(fn: (vars: V) => Promise<JudgeSlot[]>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: (body) => {
      client.setQueryData(slotsKey, body);
      void client.invalidateQueries({ queryKey: matchesKey });
    },
  });
}

export const useCreateJudgeSlot = () => useSlotMutation((v: NewJudgeSlot) => postJSON<JudgeSlot[]>("/api/judge/slots", v));

export const useDeleteJudgeSlot = () => useSlotMutation((id: number) => postJSON<JudgeSlot[]>(`/api/judge/slots/${id}/delete`, {}));

export function useJudgeWarnings() {
  return useQuery({ queryKey: ["judge", "warnings"], queryFn: ({ signal }) => getJSON<JudgeWarning[]>("/api/judge/warnings", signal) });
}

export type JudgeTestQuestion = { id: number; prompt: string; options: string[]; multiple: boolean; points: number };

export type JudgeTestResult = { score: number; maxScore: number; passed: boolean };

export type JudgeTest = {
  name: string;
  expiresAt: string;
  submitted: boolean;
  questions: JudgeTestQuestion[];
  result: JudgeTestResult | null;
};

export type JudgeTestAnswers = Record<string, number[]>;

const testKey = (token: string) => ["judge-test", token] as const;

// The token travels in the body, never in a URL, so it stays out of proxy logs.
export function useJudgeTest(token: string) {
  return useQuery({
    queryKey: testKey(token),
    queryFn: () => postJSON<JudgeTest>("/api/judge-test", { token }),
    enabled: token !== "",
    retry: false,
    staleTime: Infinity,
  });
}

export function useSubmitJudgeTest(token: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (answers: JudgeTestAnswers) => postJSON<JudgeTestResult>("/api/judge-test/submit", { token, answers }),
    onSuccess: (result) => client.setQueryData<JudgeTest>(testKey(token), (old) => old && { ...old, submitted: true, result }),
  });
}
