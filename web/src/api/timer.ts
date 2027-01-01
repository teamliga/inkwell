import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { getJSON, isClientError, postJSON } from "./client";
import { roomPath } from "./room";

// The match timer: read by everyone (the draft room, the OBS timer overlay),
// run by the match's judge or an admin.

export type MatchTimer = {
  matchId: number;
  // The table it counts for; null for the match as a whole.
  table: number | null;
  durationMs: number;
  // How long it had run when the server answered; past durationMs is overtime.
  elapsedMs: number;
  running: boolean;
  overtime: boolean;
  serverNow: string;
  // Only for a Season 4 duel: the clocks of its round's open tables, in place of the above.
  tables?: TableTimer[];
};

export type TableTimer = { table: number; durationMs: number; elapsedMs: number; running: boolean };

export type TimerAction = "start" | "pause" | "resume" | "reset";

const timerKey = (id: number) => ["match-timer", id] as const;

export function useMatchTimer(id: number, pollMs: number, background = false) {
  return useQuery({
    queryKey: timerKey(id),
    queryFn: ({ signal }) => getJSON<MatchTimer>(`/api/public/match/${id}/timer`, signal),
    retry: false,
    refetchInterval: (q) => (isClientError(q.state.error) ? false : pollMs),
    refetchIntervalInBackground: background,
  });
}

export function useTimerCommand(id: number) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (body: { action: TimerAction; table?: number }) => postJSON<MatchTimer>(`${roomPath(id)}/timer`, body),
    onSuccess: (timer) => client.setQueryData(timerKey(id), timer),
  });
}
