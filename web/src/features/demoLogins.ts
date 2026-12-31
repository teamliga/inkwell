import { useMutation } from "@tanstack/react-query";
import { dashboards, isDashboard, mayOpen, useMe, type MeResponse } from "../api/auth";
import { postJSON } from "../api/client";
import { useSite } from "../api/content";
import type { DemoLogin } from "../shell/nav";

function remembered(key: string) {
  return {
    get() {
      try {
        return localStorage.getItem(key);
      } catch {
        return null;
      }
    },
    set(value: string) {
      try {
        localStorage.setItem(key, value);
      } catch {
        // Without storage nothing is remembered.
      }
    },
  };
}

// The test group picked last, so the switcher offers its accounts.
export const demoGroup = remembered("inkwell-demo-group");

// The account switched away from last, offered for the way back.
export const demoPrevious = remembered("inkwell-demo-previous");

export const demoAccountName = (l: DemoLogin) => (l.group ? l.name.replace(`${l.group} · `, "") : l.name);

export function demoGroups(logins: DemoLogin[]) {
  const names = [...new Set(logins.map((l) => l.group ?? ""))].sort();
  return names.map((name) => ({ name, logins: logins.filter((l) => (l.group ?? "") === name) }));
}

type LoginOptions = { onError?: (e: Error) => void; to?: string };

// useDemoLogins are the accounts a demo site offers for switching; none on any
// other. to is where to go afterwards, if the new account may. Without it, a page
// that isn't an area of one role stays open, and an area makes way for the new
// account's own.
export function useDemoLogins(to?: string) {
  const logins = useSite().data?.demoLogins ?? [];
  const from = useMe().account?.email;
  const { mutate, isPending, error } = useMutation({
    mutationFn: ({ email, password }: DemoLogin & { to?: string; from?: string }) => postJSON<MeResponse>("/api/auth/login", { email, password }),
    // A real page load, so that nothing of the last account is left: cached
    // answers, open forms, the live connection of a draft room.
    onSuccess: ({ account }, login) => {
      if (login.group) demoGroup.set(login.group);
      const before = logins.find((l) => l.email === login.from);
      if (before && before.email !== login.email) demoPrevious.set(before.email);
      const to = login.to;
      const { pathname } = window.location;
      if (!to && pathname !== "/login" && !isDashboard(pathname)) return window.location.reload();
      const roles = account?.roles ?? [];
      const own = dashboards.find((d) => roles.includes(d.role))?.to ?? "/konto";
      window.location.assign(to && mayOpen(to, roles) ? to : own);
    },
  });
  return {
    logins,
    login: (l: DemoLogin, o: LoginOptions = {}) => mutate({ ...l, to: o.to ?? to, from }, { onError: o.onError }),
    isPending,
    error,
  };
}
