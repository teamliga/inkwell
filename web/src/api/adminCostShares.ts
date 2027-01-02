import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { SeasonOption } from "./table";
import { getJSON, postJSON } from "./client";

export type CostShareStatus = "open" | "paid" | "waived";

export type TeamCostShare = {
  team: { id: number; slug: string; name: string };
  division: number;
  status: CostShareStatus;
  paidOn: string | null;
  note: string | null;
  updatedAt: string | null;
};

export type AdminCostShares = {
  season: SeasonOption | null;
  seasons: SeasonOption[];
  // The season's share per team, the same for every team; null until an admin sets it.
  amountCents: number | null;
  teams: TeamCostShare[];
};

export type CostShareSettings = { status: CostShareStatus; paidOn: string | null; note: string | null };

export function useAdminCostShares(season: number | undefined) {
  return useQuery({
    queryKey: ["admin", "cost-shares", season ?? null],
    queryFn: ({ signal }) => getJSON<AdminCostShares>(`/api/admin/cost-shares${season ? `?season=${season}` : ""}`, signal),
  });
}

function useInvalidate() {
  const client = useQueryClient();
  return () => {
    void client.invalidateQueries({ queryKey: ["admin", "cost-shares"] });
    void client.invalidateQueries({ queryKey: ["admin", "overview"] });
  };
}

export function useSetCostShareAmount() {
  return useMutation({
    mutationFn: ({ season, amountCents }: { season: number; amountCents: number | null }) =>
      postJSON<{ amountCents: number | null }>(`/api/admin/cost-shares/${season}`, { amountCents }),
    onSuccess: useInvalidate(),
  });
}

export function useSetCostShare() {
  return useMutation({
    mutationFn: ({ season, team, ...settings }: CostShareSettings & { season: number; team: number }) =>
      postJSON<TeamCostShare>(`/api/admin/cost-shares/${season}/${team}`, settings),
    onSuccess: useInvalidate(),
  });
}
