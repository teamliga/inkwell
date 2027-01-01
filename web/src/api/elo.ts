import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { getJSON } from "./client";
import type { SeasonOption } from "./table";
import { seasonQuery } from "./table";

export type EloPlayer = {
  playerId: number;
  name: string;
  teamName: string;
  slug: string;
  division: string;
  imageUrl: string | null;
  elo: number;
  games: number;
  wins: number;
  losses: number;
  peak: number;
  logoSlug: string | null;
  rank: number;
  draws: number;
  teamSlug: string;
  divisionNo: number;
};

export type EloDivision = { division: string; divisionNo: number; players: EloPlayer[] };

export type EloQualifier = {
  status: "none" | "rated" | "missing" | "invalid";
  provisional: boolean;
  tournaments: number;
  missingPairings: number[];
};

export type EloResponse = {
  season: number | null;
  currentSeason: number | null;
  isCurrent: boolean;
  availableSeasons: number[];
  startElo: number;
  kFactor: number;
  includesPlayoffs: boolean;
  divisions: EloDivision[];
  seasonOptions: SeasonOption[];
  generatedAt: number;
  // Set for a dach2027 season only.
  format?: "dach2027";
  ratingMethod?: "bo3";
  qualifier?: EloQualifier;
};

export function useElo(season?: number) {
  return useQuery({
    queryKey: ["elo", season ?? null],
    queryFn: ({ signal }) => getJSON<EloResponse>(`/api/public/elo${seasonQuery(season)}`, signal),
    placeholderData: keepPreviousData,
  });
}
