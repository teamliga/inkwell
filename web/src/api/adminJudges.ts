import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { getJSON, postJSON } from "./client";

export type JudgeStatus = "active" | "pending" | "disabled";

export type AdminJudge = {
  id: number;
  name: string;
  email: string;
  status: JudgeStatus;
  upcoming: number;
  lastMatchAt: string | null;
  // Matches of the current season judged to the end: a booster each.
  judged: number;
  slots: number;
};

export type AdminJudges = { judges: AdminJudge[] };

export type JudgeQuestionSettings = { prompt: string; options: string[]; correct: number[]; points: number; active: boolean };

export type JudgeQuestion = JudgeQuestionSettings & { id: number };

export type TestLink = {
  id: number;
  name: string;
  email: string | null;
  createdAt: string;
  expiresAt: string;
  submittedAt: string | null;
  score: number | null;
  maxScore: number;
  passPercent: number;
  passed: boolean | null;
  expired: boolean;
};

export type AdminJudgeTest = { questions: JudgeQuestion[]; links: TestLink[] };

export type NewTestLink = { name: string; email?: string; passPercent?: number; days?: number };

export type CreatedTestLink = { link: TestLink; url: string };

export type TestAnswer = { prompt: string; options: string[]; correct: number[]; chosen: number[] | null; points: number; earned: number };

export type TestLinkDetail = { link: TestLink; answers: TestAnswer[] };

const judgesKey = ["admin", "judges"] as const;
const testKey = ["admin", "judge-test"] as const;

export function useAdminJudges() {
  return useQuery({ queryKey: judgesKey, queryFn: ({ signal }) => getJSON<AdminJudges>("/api/admin/judges", signal) });
}

export function useAdminJudgeTest() {
  return useQuery({ queryKey: testKey, queryFn: ({ signal }) => getJSON<AdminJudgeTest>("/api/admin/judge-test", signal) });
}

function useTestMutation<V>(fn: (vars: V) => Promise<AdminJudgeTest>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: (body) => {
      client.setQueryData(testKey, body);
      void client.invalidateQueries({ queryKey: ["admin", "audit"] });
    },
  });
}

export const useCreateQuestion = () => useTestMutation((q: JudgeQuestionSettings) => postJSON<AdminJudgeTest>("/api/admin/judge-test/questions", q));

export const useUpdateQuestion = () =>
  useTestMutation(({ id, ...q }: JudgeQuestion) => postJSON<AdminJudgeTest>(`/api/admin/judge-test/questions/${id}`, q));

export const useDeleteQuestion = () => useTestMutation((id: number) => postJSON<AdminJudgeTest>(`/api/admin/judge-test/questions/${id}/delete`, {}));

export const useDeleteTestLink = () => useTestMutation((id: number) => postJSON<AdminJudgeTest>(`/api/admin/judge-test/links/${id}/delete`, {}));

export function useCreateTestLink() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (v: NewTestLink) => postJSON<CreatedTestLink>("/api/admin/judge-test/links", v),
    onSuccess: () => void client.invalidateQueries({ queryKey: ["admin"] }),
  });
}

export function useTestLinkDetail(id: number) {
  return useQuery({
    queryKey: [...testKey, "links", id],
    queryFn: ({ signal }) => getJSON<TestLinkDetail>(`/api/admin/judge-test/links/${id}`, signal),
  });
}
