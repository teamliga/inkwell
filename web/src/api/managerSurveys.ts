import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { CostShareStatus } from "./adminCostShares";
import type { Answers, Question, SurveyState } from "./adminSurveys";
import { getJSON, postJSON } from "./client";

export type ManagerSurvey = {
  id: number;
  title: string;
  intro: string;
  questions: Question[];
  state: Exclude<SurveyState, "draft">;
  closesAt: string | null;
  answers: Answers | null;
  submittedAt: string | null;
};

export type ManagerCostShare = {
  season: { id: number; name: string } | null;
  // Null until an admin sets the season's share per team.
  amountCents: number | null;
  // Null while the team isn't entered in the season.
  status: CostShareStatus | null;
  paidOn: string | null;
  note: string | null;
};

const base = (slug: string) => `/api/manager/team/${encodeURIComponent(slug)}`;

const surveysKey = (slug: string) => ["manager", "team", slug, "surveys"] as const;

export function useManagerSurveys(slug: string) {
  return useQuery({
    queryKey: surveysKey(slug),
    queryFn: ({ signal }) => getJSON<{ surveys: ManagerSurvey[] }>(`${base(slug)}/surveys`, signal),
  });
}

export function useAnswerSurvey(slug: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ id, answers }: { id: number; answers: Answers }) => postJSON<ManagerSurvey>(`${base(slug)}/surveys/${id}`, { answers }),
    onSuccess: () => void client.invalidateQueries({ queryKey: surveysKey(slug) }),
  });
}

export function useManagerCostShare(slug: string) {
  return useQuery({
    queryKey: ["manager", "team", slug, "cost-share"],
    queryFn: ({ signal }) => getJSON<ManagerCostShare>(`${base(slug)}/cost-share`, signal),
  });
}
