import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { getJSON, postJSON } from "./client";

// The Season 4 demo (/demo): what is prepared for testers, and starting over.

export type DemoStep = { title: string; text: string; logins: string[]; path: string };
export type DemoGroup = { name: string; steps: DemoStep[] };

export type Demo = {
  // "" while the first league is being built.
  scenario: string;
  builtAt: string;
  resetting: boolean;
  scenarios: { id: string; name: string; description: string }[];
  groups: DemoGroup[];
};

const demoKey = ["demo"] as const;

export function useDemo(enabled = true) {
  return useQuery({
    queryKey: demoKey,
    queryFn: ({ signal }) => getJSON<Demo>("/api/public/demo", signal),
    enabled,
    refetchInterval: (query) => (query.state.data?.resetting ? 1500 : 15_000),
  });
}

export function useResetDemo() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (scenario: string) => postJSON<Demo>("/api/admin/demo/reset", { scenario }),
    onSuccess: (data) => client.setQueryData(demoKey, data),
  });
}

// useDemoReload loads the page anew once a reset is through: nothing read
// before it holds, down to the event numbers of an open match room.
export function useDemoReload(enabled: boolean) {
  const builtAt = useDemo(enabled).data?.builtAt;
  const first = useRef<string>(undefined);
  useEffect(() => {
    if (builtAt === undefined) return;
    first.current ??= builtAt;
    if (first.current !== builtAt) window.location.reload();
  }, [builtAt]);
}

// useResetFailed says when a reset ended without a new league.
export function useResetFailed(demo: Demo | undefined) {
  const [failed, setFailed] = useState(false);
  const last = useRef<Demo>(undefined);
  useEffect(() => {
    const before = last.current;
    last.current = demo;
    if (before && demo && before.resetting !== demo.resetting) setFailed(before.resetting && before.builtAt === demo.builtAt);
  }, [demo]);
  return failed;
}
