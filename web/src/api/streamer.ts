import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { getJSON, postFile, postJSON } from "./client";
import type { JudgeSlot, NewJudgeSlot, TeamRef } from "./judge";
import type { Consent } from "./manager";
import type { Stage } from "./matches";

// The streamer dashboard (/streamer). Every call names the profile in
// ?streamer=<slug> when an admin picked one; "" is the account's own profile.

export type OnboardingStepName = "profile" | "photo" | "twitch" | "discord" | "obs" | "rules" | "call";

export type OnboardingStep = { step: OnboardingStepName; done: boolean; manual: boolean; doneAt: string | null };

export type StreamerLinks = { twitch: string; youtube: string; instagram: string; twitterX: string; facebook: string; streamUrl: string };

export type StreamerProfile = StreamerLinks & {
  id: number;
  slug: string;
  name: string;
  bio: string;
  photoUrl: string | null;
  discord: string;
  public: boolean;
  // Null until the streamer agreed to publish their photo, bio and links.
  consent: Consent | null;
  // Only the streamer may agree; an admin may only withdraw.
  canConsent: boolean;
  onboarding: OnboardingStep[];
  overlay: { hasSecret: boolean };
  // The streamer's own Twitch channel for the stream buttons; enabled while
  // the league has a Twitch app.
  twitchConnection: { enabled: boolean; login: string | null; connectedAt: string | null };
  // False once streams earn nothing (dach2027) and nothing from before is on record.
  paid: boolean;
};

export type ProfileSettings = StreamerLinks & { name: string; bio: string; discord: string; public: boolean };

export type Channel = "ltd1" | "ltd2" | "own";

export type StreamStats = {
  startedAt: string;
  endedAt: string;
  peakViewers: number;
  uniqueViewers: number;
  uniqueChatters: number;
  liveViews: number;
  followers: number;
  subs: number;
};

export type StreamMatch = {
  id: number;
  // Set for a dach2027 match only: streamed on the own channel, without stats or pay.
  format?: "dach2027";
  stage: Stage;
  matchday: string | null;
  division: number | null;
  scheduledAt: string | null;
  teamA: TeamRef;
  teamB: TeamRef;
  hasResult: boolean;
  isLive: boolean;
  inReview?: boolean;
  fits: boolean;
  channel: Channel | null;
  coStreamer: string | null;
  active: boolean;
  canRelease: boolean;
  stats: StreamStats | null;
  twitch: { connected: boolean };
};

export type StreamMatches = { mine: StreamMatch[]; open: StreamMatch[] };

export type Compensation = {
  season: { id: number; name: string } | null;
  rateCents: number;
  streams: number;
  dueCents: number;
  paidCents: number;
  paidAt: string | null;
};

export type OverlaySecret = { secret: string; urls: { scoreboard: string; decks: string; lore: string; timer: string; timerNumber: string } };

export type LoreTable = { table: number; a: number; b: number };

export type CasterLink = { id: number; label: string; createdAt: string; expiresAt: string };

export type CreatedCasterLink = { link: CasterLink; url: string };

export type CommercialLength = 30 | 60 | 90 | 120 | 150 | 180;

const query = (sel: string) => (sel ? `?streamer=${encodeURIComponent(sel)}` : "");

const meKey = (sel: string) => ["streamer", sel, "me"] as const;
const matchesKey = (sel: string) => ["streamer", sel, "matches"] as const;
const slotsKey = (sel: string) => ["streamer", sel, "slots"] as const;

export function useStreamerMe(sel: string) {
  return useQuery({ queryKey: meKey(sel), queryFn: ({ signal }) => getJSON<StreamerProfile>(`/api/streamer/me${query(sel)}`, signal), retry: false });
}

// The profile and photo show on /streamer-team, so public data is refetched.
function useProfileMutation<V>(sel: string, fn: (vars: V, q: string) => Promise<StreamerProfile>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (vars: V) => fn(vars, query(sel)),
    onSuccess: (body) => {
      client.setQueryData(meKey(sel), body);
      void client.invalidateQueries({ predicate: (q) => q.queryKey[0] !== "streamer" && q.queryKey[0] !== "auth" });
    },
  });
}

// The connect is a redirect to Twitch and back to /streamer/profil.
export const streamerTwitchConnectURL = (sel: string) => `/api/streamer/twitch/connect${query(sel)}`;

export const useDisconnectStreamerTwitch = (sel: string) => useProfileMutation(sel, (_: void, q) => postJSON<StreamerProfile>(`/api/streamer/twitch/disconnect${q}`, {}));

export const useSaveStreamerProfile = (sel: string) => useProfileMutation(sel, (v: ProfileSettings, q) => postJSON<StreamerProfile>(`/api/streamer/profile${q}`, v));

export const useSetStreamerConsent = (sel: string) =>
  useProfileMutation(sel, (consent: boolean, q) => postJSON<StreamerProfile>(`/api/streamer/consent${q}`, { consent }));

export const useUploadStreamerPhoto = (sel: string) => useProfileMutation(sel, (file: File, q) => postFile<StreamerProfile>(`/api/streamer/photo${q}`, file));

export const useDeleteStreamerPhoto = (sel: string) => useProfileMutation<void>(sel, (_, q) => postJSON<StreamerProfile>(`/api/streamer/photo/delete${q}`, {}));

export const useSetStreamerOnboarding = (sel: string) =>
  useProfileMutation(sel, (v: { step: OnboardingStepName; done: boolean }, q) => postJSON<StreamerProfile>(`/api/streamer/onboarding/${v.step}${q}`, { done: v.done }));

export function useStreamMatches(sel: string) {
  return useQuery({ queryKey: matchesKey(sel), queryFn: ({ signal }) => getJSON<StreamMatches>(`/api/streamer/matches${query(sel)}`, signal) });
}

// A stream shows on the public stream list and the match, and its stats count
// for the compensation, so the rest refetches.
function useMatchMutation<V extends { id: number }>(sel: string, action: string, body: (v: V) => unknown = () => ({})) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (v: V) => postJSON<StreamMatches>(`/api/streamer/matches/${v.id}/${action}${query(sel)}`, body(v)),
    onSuccess: (data) => {
      client.setQueryData(matchesKey(sel), data);
      void client.invalidateQueries({ predicate: (q) => q.queryKey[0] !== "auth" && !(q.queryKey[0] === "streamer" && q.queryKey[2] === "matches") });
    },
  });
}

export const useClaimStream = (sel: string) => useMatchMutation(sel, "claim", (v: { id: number; channel: Channel }) => ({ channel: v.channel }));

export const useReleaseStream = (sel: string) => useMatchMutation<{ id: number }>(sel, "release");

export const useUpdateStream = (sel: string) =>
  useMatchMutation(sel, "update", (v: { id: number; channel: Channel; coStreamer: string }) => ({ channel: v.channel, coStreamer: v.coStreamer }));

export const useActivateStream = (sel: string) => useMatchMutation(sel, "activate", (v: { id: number; active: boolean }) => ({ active: v.active }));

export const useReportStats = (sel: string) => useMatchMutation(sel, "stats", (v: { id: number; stats: StreamStats }) => v.stats);

export function useStreamerSlots(sel: string) {
  return useQuery({ queryKey: slotsKey(sel), queryFn: ({ signal }) => getJSON<JudgeSlot[]>(`/api/streamer/slots${query(sel)}`, signal) });
}

function useSlotMutation<V>(sel: string, fn: (vars: V, q: string) => Promise<JudgeSlot[]>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (vars: V) => fn(vars, query(sel)),
    onSuccess: (body) => {
      client.setQueryData(slotsKey(sel), body);
      void client.invalidateQueries({ queryKey: matchesKey(sel) });
    },
  });
}

export const useCreateStreamerSlot = (sel: string) => useSlotMutation(sel, (v: NewJudgeSlot, q) => postJSON<JudgeSlot[]>(`/api/streamer/slots${q}`, v));

export const useDeleteStreamerSlot = (sel: string) => useSlotMutation(sel, (id: number, q) => postJSON<JudgeSlot[]>(`/api/streamer/slots/${id}/delete${q}`, {}));

export function useCompensation(sel: string) {
  return useQuery({ queryKey: ["streamer", sel, "compensation"], queryFn: ({ signal }) => getJSON<Compensation>(`/api/streamer/compensation${query(sel)}`, signal) });
}

// The secret only comes back from this call; the profile then says one exists.
export function useRotateOverlaySecret(sel: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: () => postJSON<OverlaySecret>(`/api/streamer/overlay/secret${query(sel)}`, {}),
    onSuccess: () => client.setQueryData<StreamerProfile>(meKey(sel), (old) => old && { ...old, overlay: { hasSecret: true } }),
  });
}

const loreKey = (sel: string, id: number) => ["streamer", sel, "lore", id] as const;

export function useLore(sel: string, id: number) {
  return useQuery({
    queryKey: loreKey(sel, id),
    queryFn: ({ signal }) => getJSON<{ tables: LoreTable[] }>(`/api/streamer/matches/${id}/lore${query(sel)}`, signal),
  });
}

export function useSetLore(sel: string, id: number) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (v: LoreTable) => postJSON<{ tables: LoreTable[] }>(`/api/streamer/matches/${id}/lore${query(sel)}`, v),
    onSuccess: (body) => client.setQueryData(loreKey(sel, id), body),
  });
}

const castersKey = (sel: string, id: number) => ["streamer", sel, "caster-links", id] as const;

export function useCasterLinks(sel: string, id: number) {
  return useQuery({
    queryKey: castersKey(sel, id),
    queryFn: ({ signal }) => getJSON<CasterLink[]>(`/api/streamer/matches/${id}/caster-links${query(sel)}`, signal),
  });
}

export function useCreateCasterLink(sel: string, id: number) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (v: { label?: string }) => postJSON<CreatedCasterLink>(`/api/streamer/matches/${id}/caster-links${query(sel)}`, v),
    onSuccess: () => void client.invalidateQueries({ queryKey: castersKey(sel, id) }),
  });
}

export function useDeleteCasterLink(sel: string, id: number) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (linkId: number) => postJSON<CasterLink[]>(`/api/streamer/matches/${id}/caster-links/${linkId}/delete${query(sel)}`, {}),
    onSuccess: (body) => client.setQueryData(castersKey(sel, id), body),
  });
}

export function useTwitchTitle(sel: string, id: number) {
  return useMutation({ mutationFn: (v: { title?: string }) => postJSON<{ title: string }>(`/api/streamer/matches/${id}/twitch/title${query(sel)}`, v) });
}

export function useTwitchCommercial(sel: string, id: number) {
  return useMutation({
    mutationFn: (length: CommercialLength) => postJSON<{ retryAfter: number }>(`/api/streamer/matches/${id}/twitch/commercial${query(sel)}`, { length }),
  });
}

export function useTwitchRaid(sel: string, id: number) {
  return useMutation({ mutationFn: (to: string) => postJSON<Record<string, never>>(`/api/streamer/matches/${id}/twitch/raid${query(sel)}`, { to }) });
}
