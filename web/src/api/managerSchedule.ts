import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { getJSON, postJSON } from "./client";
import type { Stage } from "./matches";

// Match dates for managers (/manager/termine): proposals, slots and the chat.

export type TeamRef = { slug: string; name: string };

export type ScheduleWindow = { from: string; to: string };

export type ScheduleSlot = { id: number; startsAt: string; endsAt: string; note: string | null };

// ruling and postponed only for Season 4 (dach2027) matches.
export type ScheduleStatus = "open" | "proposed" | "awaiting_us" | "fixed" | "played" | "ruling" | "postponed";

export type ScheduleMatch = {
  id: number;
  label: string;
  stage: Stage;
  matchdayNo: number | null;
  opponent: TeamRef;
  isA: boolean;
  hasResult: boolean;
  scheduledAt: string | null;
  window: ScheduleWindow | null;
  // When the other team must have answered; null for knockout matches,
  // whose proposals each have their own. In Season 4 the reporting deadline.
  respondBy: string | null;
  // Season 4 (dach2027): no proposal binds by default, a date needs both
  // teams or the league. provisional while the league council hasn't decided.
  agreementOnly: boolean;
  provisional: boolean;
};

export type TeamSchedule = {
  season: { id: number; name: string } | null;
  calendarUrl: string;
  slots: ScheduleSlot[];
  // makeup: Season 4, the week left for a postponed match that needs a date.
  matches: (ScheduleMatch & { status: ScheduleStatus; makeup: ScheduleWindow | null })[];
  // As on the matches; here too, since a season starts without any.
  agreementOnly?: boolean;
  provisional?: boolean;
};

export type ProposalStatus = "pending" | "accepted" | "declined" | "withdrawn" | "superseded";

export type Proposal = {
  id: number;
  startsAt: string;
  status: ProposalStatus;
  mine: boolean;
  byDefault: boolean;
  respondBy: string;
  createdAt: string;
  createdBy: string | null;
  decidedAt: string | null;
};

export type MatchSchedule = {
  match: ScheduleMatch;
  window: ScheduleWindow | null;
  respondBy: string | null;
  scheduledAt: string | null;
  canPropose: boolean;
  proposals: Proposal[];
  ownSlots: ScheduleSlot[];
  opponentSlots: ScheduleSlot[];
  busy: { matchId: number; label: string; scheduledAt: string }[];
  league: LeagueSlots;
  // Season 4: the window can't take a date any more; makeup is the week left.
  postponed: boolean;
  makeup: ScheduleWindow | null;
  // Season 4: the reporting deadline passed undated, the league sets the date.
  awaitingRuling: boolean;
};

// The league's calendar in the match's period: the season's other dated
// matches (every division), dates other matches are still discussing, and
// when streamers can. A day with perDay matches takes no more.
export type LeagueSlots = {
  perDay: number;
  matches: { matchId: number; label: string; scheduledAt: string }[];
  proposals: { matchId: number; label: string; startsAt: string }[];
  // streamer is null for one without a public profile, who isn't named.
  streamers: { streamer: string | null; startsAt: string; endsAt: string }[];
};

export type ChatMessage = {
  id: number;
  body: string;
  createdAt: string;
  mine: boolean;
  author: { name: string | null; team: TeamRef | null };
};

export type MatchChat = { canWrite: boolean; messages: ChatMessage[] };

export type NewSlot = { startsAt: string; endsAt: string; note: string };

const teamPath = (slug: string) => `/api/manager/team/${encodeURIComponent(slug)}`;
const scheduleKey = (slug: string) => ["manager", "schedule", slug] as const;
const matchKey = (slug: string, id: number) => ["manager", "schedule", slug, id] as const;
const chatKey = (slug: string, id: number) => ["manager", "chat", slug, id] as const;

export function useTeamSchedule(slug: string) {
  return useQuery({
    queryKey: scheduleKey(slug),
    queryFn: ({ signal }) => getJSON<TeamSchedule>(`${teamPath(slug)}/schedule`, signal),
  });
}

export function useMatchSchedule(slug: string, id: number) {
  return useQuery({
    queryKey: matchKey(slug, id),
    queryFn: ({ signal }) => getJSON<MatchSchedule>(`${teamPath(slug)}/matches/${id}/schedule`, signal),
  });
}

// A change answers with the match's schedule; the team's list and every
// public page showing the date are refetched.
function useMatchMutation<V>(slug: string, id: number, fn: (path: string, vars: V) => Promise<MatchSchedule>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (vars: V) => fn(`${teamPath(slug)}/matches/${id}/schedule`, vars),
    onSuccess: (body) => {
      client.setQueryData(matchKey(slug, id), body);
      void client.invalidateQueries({ queryKey: scheduleKey(slug), exact: true });
      void client.invalidateQueries({ predicate: (q) => q.queryKey[0] !== "manager" && q.queryKey[0] !== "auth" });
    },
  });
}

export const usePropose = (slug: string, id: number) =>
  useMatchMutation(slug, id, (path, startsAt: string) => postJSON<MatchSchedule>(`${path}/propose`, { startsAt }));

export const useAnswerProposal = (slug: string, id: number) =>
  useMatchMutation(slug, id, (path, v: { proposal: number; action: "accept" | "decline" | "withdraw" }) =>
    postJSON<MatchSchedule>(`${path}/${v.proposal}/${v.action}`, {}),
  );

function useSlotMutation<V>(slug: string, fn: (path: string, vars: V) => Promise<TeamSchedule>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (vars: V) => fn(`${teamPath(slug)}/schedule/slots`, vars),
    onSuccess: (body) => {
      client.setQueryData(scheduleKey(slug), body);
      void client.invalidateQueries({ queryKey: scheduleKey(slug), predicate: (q) => q.queryKey.length > 3 });
    },
  });
}

export const useCreateSlot = (slug: string) => useSlotMutation(slug, (path, v: NewSlot) => postJSON<TeamSchedule>(path, v));

export const useDeleteSlot = (slug: string) => useSlotMutation(slug, (path, id: number) => postJSON<TeamSchedule>(`${path}/${id}/delete`, {}));

export const chatPollMs = 15_000;

// useMatchChat polls every 15 s while the page is visible; TanStack Query
// pauses the interval in a hidden tab and refetches when it shows again.
export function useMatchChat(slug: string, id: number) {
  return useQuery({
    queryKey: chatKey(slug, id),
    queryFn: ({ signal }) => getJSON<MatchChat>(`${teamPath(slug)}/matches/${id}/chat`, signal),
    refetchInterval: chatPollMs,
    refetchIntervalInBackground: false,
    refetchOnWindowFocus: true,
  });
}

export function usePostChat(slug: string, id: number) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (body: string) => postJSON<ChatMessage>(`${teamPath(slug)}/matches/${id}/chat`, { body }),
    onSuccess: (msg) => {
      client.setQueryData<MatchChat>(chatKey(slug, id), (old) =>
        old && !old.messages.some((m) => m.id === msg.id) ? { ...old, messages: [...old.messages, msg] } : old,
      );
    },
  });
}

export function useDeleteChat(slug: string, id: number) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (message: number) => postJSON<null>(`${teamPath(slug)}/matches/${id}/chat/${message}/delete`, {}),
    onSuccess: (_, message) => {
      client.setQueryData<MatchChat>(chatKey(slug, id), (old) => old && { ...old, messages: old.messages.filter((m) => m.id !== message) });
    },
  });
}

const berlinParts = new Intl.DateTimeFormat("sv-SE", {
  timeZone: "Europe/Berlin",
  year: "numeric",
  month: "2-digit",
  day: "2-digit",
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
});

// berlinLocal is a moment as a datetime-local field holds it: German time, "2026-12-03T19:30".
export function berlinLocal(value: string) {
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? "" : berlinParts.format(d).replace(" ", "T");
}
