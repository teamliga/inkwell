import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { getJSON, postJSON } from "./client";

// Page views (/admin/analyse).

export const analyticsRanges = [7, 30, 90, 365] as const;
export type AnalyticsRange = (typeof analyticsRanges)[number];

export type Analytics = {
  days: number;
  from: string;
  to: string;
  total: number;
  // Every day of the range, oldest first.
  perDay: { day: string; count: number }[];
  top: { path: string; count: number; share: number }[];
  // The most viewed first, together the total.
  areas: { area: ViewArea; pages: number; count: number; share: number }[];
};

// viewAreas in internal/api/admin_analytics.go; "capped" are the views beyond
// a day's maximum of distinct paths.
export type ViewArea =
  | "home"
  | "table"
  | "matches"
  | "teams"
  | "players"
  | "decks"
  | "stats"
  | "news"
  | "quali"
  | "streams"
  | "setChamps"
  | "contests"
  | "partners"
  | "info"
  | "other"
  | "capped";

// Where a day's views beyond its maximum of distinct paths are counted.
export const otherPaths = "(andere)";

export function useAnalytics(days: AnalyticsRange) {
  return useQuery({
    queryKey: ["admin", "analytics", days],
    queryFn: ({ signal }) => getJSON<Analytics>(`/api/admin/analytics?days=${days}`, signal),
    placeholderData: keepPreviousData,
  });
}

// Contact messages (/admin/postfach).

export const inboxStatuses = ["offen", "erledigt", "alle"] as const;
export type InboxStatus = (typeof inboxStatuses)[number];

export type ContactTopic = "team" | "question" | "press" | "other";

export type ContactMessage = {
  id: number;
  createdAt: string;
  topic: ContactTopic;
  name: string;
  email: string;
  team: string | null;
  message: string;
  handledAt: string | null;
  handledBy: string | null;
};

// unread counts the open messages whatever the status shown.
export type Inbox = { messages: ContactMessage[]; unread: number };

export const inboxKey = ["admin", "inbox"] as const;

export function useInbox(status: InboxStatus) {
  return useQuery({
    queryKey: [...inboxKey, status],
    queryFn: ({ signal }) => getJSON<Inbox>(`/api/admin/inbox?status=${status}`, signal),
    placeholderData: keepPreviousData,
  });
}

function useInboxMutation<V>(fn: (vars: V) => Promise<unknown>) {
  const client = useQueryClient();
  return useMutation({ mutationFn: fn, onSuccess: () => void client.invalidateQueries({ queryKey: ["admin"] }) });
}

export const useSetHandled = () =>
  useInboxMutation((v: { id: number; handled: boolean }) => postJSON<null>(`/api/admin/inbox/${v.id}/handled`, { handled: v.handled }));

export const useDeleteMessage = () => useInboxMutation((id: number) => postJSON<null>(`/api/admin/inbox/${id}/delete`, {}));
