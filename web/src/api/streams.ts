import { useQuery } from "@tanstack/react-query";
import { getJSON } from "./client";
import { seasonQuery } from "./table";

export type TeamRef = { slug: string; name: string };

export type StreamChannel = "ltd1" | "ltd2" | "own";

export type PublicStream = {
  id: number;
  matchId: number;
  streamDate: string | null;
  division: string | null;
  dach2027?: boolean;
  spieltag: string | null;
  teamAName: string;
  teamBName: string;
  pairing: string;
  // null while the streamer's profile is hidden.
  mainStreamer: string | null;
  coStreamer: string | null;
  channelType: StreamChannel | null;
  streamUrl: string | null;
  vodUrl: string | null;
  scheduledAt: string | null;
  isLive: boolean;
  inReview?: boolean;
  hasResult: boolean;
  streamer: TeamRef | null;
  teamA: TeamRef;
  teamB: TeamRef;
};

export type StreamerLinks = {
  twitch: string | null;
  youtube: string | null;
  instagram: string | null;
  twitterX: string | null;
  facebook: string | null;
  streamUrl: string | null;
};

export type PublicStreamer = StreamerLinks & {
  id: number;
  name: string;
  slug: string;
  photoUrl: string | null;
  bio: string | null;
  streams: number;
  ltdStreams: number;
};

export type StreamedMatch = {
  matchId: number;
  date: string | null;
  teamA: string;
  teamB: string;
  teamASlug: string | null;
  teamBSlug: string | null;
  division: string | number | null;
  dach2027?: boolean;
  spieltag: string | number | null;
  channel: StreamChannel | null;
  vodUrl: string | null;
};

export type StreamerProfile = Omit<PublicStreamer, "streams" | "ltdStreams"> & {
  stats: { streams: number; ltdStreams: number; matches: StreamedMatch[] };
};

export function useStreams(season?: number) {
  return useQuery({
    queryKey: ["streams", season ?? null],
    queryFn: ({ signal }) => getJSON<{ streams: PublicStream[] }>(`/api/public/streams${seasonQuery(season)}`, signal),
  });
}

export function useStreamers() {
  return useQuery({
    queryKey: ["streamers"],
    queryFn: ({ signal }) => getJSON<{ streamers: PublicStreamer[] }>("/api/public/streamers", signal),
  });
}

export function useStreamerProfile(slug: string | undefined) {
  return useQuery({
    queryKey: ["streamers", slug],
    queryFn: ({ signal }) => getJSON<StreamerProfile>(`/api/public/streamers/${encodeURIComponent(slug!)}`, signal),
    enabled: !!slug,
  });
}

const weekMs = 7 * 86_400_000;

export const upcoming = (s: PublicStream, now = Date.now()) => s.isLive || s.inReview || (!s.hasResult && s.scheduledAt !== null && Date.parse(s.scheduledAt) > now);

// featuredStream is the stream Home points to: a live one, else the next one
// starting within a week.
export function featuredStream(streams: PublicStream[], now = Date.now()) {
  const live = streams.find((s) => s.isLive);
  if (live) return live;
  return streams
    .filter((s) => !s.inReview && upcoming(s, now) && Date.parse(s.scheduledAt!) - now <= weekMs)
    .sort((a, b) => a.scheduledAt!.localeCompare(b.scheduledAt!))[0];
}
