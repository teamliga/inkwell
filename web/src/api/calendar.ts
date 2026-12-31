import { useQuery } from "@tanstack/react-query";
import { getJSON } from "./client";

export type CalendarEvent = {
  date: string;
  endDate: string | null;
  type: "matchday" | "league" | "external" | "community";
  season: number | null;
  spieltag: number | null;
  title: string;
  id: number | null;
  location: string | null;
  url: string | null;
};

export function useCalendarEvents() {
  return useQuery({
    queryKey: ["calendar-events"],
    queryFn: ({ signal }) => getJSON<{ events: CalendarEvent[]; generatedAt: number }>("/api/public/calendar-events", signal),
  });
}
