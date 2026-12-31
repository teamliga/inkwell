import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { getJSON, postJSON } from "./client";

export type CalendarKind = "league" | "external" | "community";

export type CalendarSettings = {
  title: string;
  startsOn: string;
  endsOn: string | null;
  kind: CalendarKind;
  location: string | null;
  url: string | null;
};

export type CalendarEntry = CalendarSettings & { id: number };

const calendarKey = ["admin", "calendar-events"] as const;

export function useAdminCalendar() {
  return useQuery({ queryKey: calendarKey, queryFn: ({ signal }) => getJSON<{ entries: CalendarEntry[] }>("/api/admin/calendar-events", signal) });
}

function useCalendarMutation<V>(fn: (vars: V) => Promise<{ entries: CalendarEntry[] }>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: (body) => {
      client.setQueryData(calendarKey, body);
      void client.invalidateQueries({ queryKey: ["admin", "audit"] });
      void client.invalidateQueries({ queryKey: ["calendar-events"] });
    },
  });
}

export const useCreateCalendarEntry = () => useCalendarMutation((c: CalendarSettings) => postJSON<{ entries: CalendarEntry[] }>("/api/admin/calendar-events", c));
export const useUpdateCalendarEntry = () =>
  useCalendarMutation(({ id, ...c }: CalendarEntry) => postJSON<{ entries: CalendarEntry[] }>(`/api/admin/calendar-events/${id}`, c));
export const useDeleteCalendarEntry = () => useCalendarMutation((id: number) => postJSON<{ entries: CalendarEntry[] }>(`/api/admin/calendar-events/${id}/delete`, {}));
