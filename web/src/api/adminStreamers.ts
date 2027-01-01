import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { getJSON, postFile, postJSON } from "./client";
import type { TeamRef } from "./judge";
import type { Stage } from "./matches";
import type { Channel, StreamerLinks, StreamStats } from "./streamer";

export type AccountStatus = "active" | "pending" | "disabled";

export type AdminStreamer = {
  id: number;
  slug: string;
  name: string;
  public: boolean;
  account: { id: number; email: string; status: AccountStatus } | null;
  upcoming: number;
  streams: number;
  statsMissing: number;
  dueCents: number;
  paidCents: number;
  paidAt: string | null;
  onboarding: { done: number; total: number };
  callDone: boolean;
};

export type AdminStreamers = {
  // The season with the rate and pay: during a dach2027 season the one before
  // it. paid is false once there is nothing left to show from that one.
  season: { id: number; name: string; rateCents: number } | null;
  paid: boolean;
  streamers: AdminStreamer[];
};

export type AdminStreamerSettings = StreamerLinks & { name: string; bio: string; public: boolean };

export type AdminStream = {
  matchId: number;
  format?: "dach2027";
  scheduledAt: string | null;
  stage: Stage;
  matchday: string | null;
  division: number | null;
  teamA: TeamRef;
  teamB: TeamRef;
  streamer: { id: number; slug: string; name: string };
  channel: Channel | null;
  coStreamer: string | null;
  stats: StreamStats | null;
};

export type AdminStreams = { streams: AdminStream[]; streamers: { id: number; slug: string; name: string }[] };

export type StreamAssignment = { streamerId: number | null; channel: Channel | null; coStreamer: string };

export type TwitchChannel = { channel: "ltd1" | "ltd2"; login: string | null; connectedAt: string | null };

export type AdminTwitch = { enabled: boolean; channels: TwitchChannel[] };

const listKey = ["admin", "streamers"] as const;
const streamsKey = ["admin", "streams"] as const;
const twitchKey = ["admin", "twitch"] as const;

export function useAdminStreamers(enabled = true) {
  return useQuery({ queryKey: listKey, queryFn: ({ signal }) => getJSON<AdminStreamers>("/api/admin/streamers", signal), enabled });
}

// Profiles and streams show on public pages, so everything but the session refetches.
function useListMutation<V>(fn: (vars: V) => Promise<AdminStreamers>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: (body) => {
      client.setQueryData(listKey, body);
      void client.invalidateQueries({ predicate: (q) => q.queryKey[1] !== "streamers" && q.queryKey[0] !== "auth" });
    },
  });
}

const path = (id: number) => `/api/admin/streamers/${id}`;

export const useCreateStreamer = () => useListMutation((v: { name: string; email?: string }) => postJSON<AdminStreamers>("/api/admin/streamers", v));

export const useUpdateStreamer = () =>
  useListMutation(({ id, ...v }: AdminStreamerSettings & { id: number }) => postJSON<AdminStreamers>(path(id), v));

export const useDeleteStreamer = () => useListMutation((id: number) => postJSON<AdminStreamers>(`${path(id)}/delete`, {}));

export const useLinkStreamer = () => useListMutation((v: { id: number; email: string }) => postJSON<AdminStreamers>(`${path(v.id)}/link`, { email: v.email }));

export const useUnlinkStreamer = () => useListMutation((id: number) => postJSON<AdminStreamers>(`${path(id)}/unlink`, {}));

export const useUploadStreamerPhotoAdmin = () => useListMutation((v: { id: number; file: File }) => postFile<AdminStreamers>(`${path(v.id)}/photo`, v.file));

export const useDeleteStreamerPhotoAdmin = () => useListMutation((id: number) => postJSON<AdminStreamers>(`${path(id)}/photo/delete`, {}));

export const useSetCallDone = () => useListMutation((v: { id: number; done: boolean }) => postJSON<AdminStreamers>(`${path(v.id)}/call`, { done: v.done }));

export const useRecordPayout = () =>
  useListMutation((v: { id: number; paidCents: number; note?: string }) => postJSON<AdminStreamers>(`${path(v.id)}/payout`, { paidCents: v.paidCents, note: v.note }));

export const useDeletePayout = () => useListMutation((id: number) => postJSON<AdminStreamers>(`${path(id)}/payout/delete`, {}));

export const useSetStreamRate = () => useListMutation((rateCents: number) => postJSON<AdminStreamers>("/api/admin/streamers/rate", { rateCents }));

export function useAdminStreams() {
  return useQuery({ queryKey: streamsKey, queryFn: ({ signal }) => getJSON<AdminStreams>("/api/admin/streams", signal) });
}

export function useAssignStream() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ matchId, ...v }: StreamAssignment & { matchId: number }) => postJSON<AdminStreams>(`/api/admin/streams/${matchId}`, v),
    onSuccess: (body) => {
      client.setQueryData(streamsKey, body);
      void client.invalidateQueries({ predicate: (q) => q.queryKey[1] !== "streams" && q.queryKey[0] !== "auth" });
    },
  });
}

export function useAdminTwitch() {
  return useQuery({ queryKey: twitchKey, queryFn: ({ signal }) => getJSON<AdminTwitch>("/api/admin/twitch", signal) });
}

export function useDisconnectTwitch() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (channel: string) => postJSON<AdminTwitch>(`/api/admin/twitch/${channel}/disconnect`, {}),
    onSuccess: (body) => {
      client.setQueryData(twitchKey, body);
      void client.invalidateQueries({ queryKey: ["streamer"] });
    },
  });
}
