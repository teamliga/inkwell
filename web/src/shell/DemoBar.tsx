import { ArrowRightLeft, ChevronDown, CircleUser, LogIn } from "lucide-react";
import { useId, useState } from "react";
import { Link, useLocation } from "react-router";
import { useMe } from "../api/auth";
import { useDemo, useDemoReload, type DemoGroup } from "../api/demo";
import { demoAccountName, demoGroup, demoPrevious, useDemoLogins } from "../features/demoLogins";
import { de } from "../i18n/de";
import { cn } from "../lib/cn";
import { Button, DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger, useToast } from "../ui";
import type { DemoLogin } from "./nav";

const t = de.demo;

export function DemoBar({ className, testPlan }: { className: string; testPlan: boolean }) {
  useDemoReload(testPlan);
  const title = useId();
  return (
    <aside aria-labelledby={title} className="border-b border-border bg-surface-2 text-sm">
      <div className={cn(className, "flex flex-wrap items-center gap-x-3 gap-y-1 py-1.5 md:py-1")}>
        <p className="flex flex-wrap items-center gap-x-3">
          <span id={title} className="text-muted">
            {t.bar}
          </span>
          {testPlan && (
            <Link to="/demo" className="font-semibold">
              {t.title}
            </Link>
          )}
        </p>
        <Accounts testPlan={testPlan} />
      </div>
    </aside>
  );
}

// The accounts the steps on this page are taken with: those of the viewer's
// test group, or of whichever group has a step here.
function stepAccounts(groups: DemoGroup[], own: string | undefined, pathname: string) {
  const at = (g: DemoGroup) => g.steps.filter((s) => s.path.split(/[?#]/)[0] === pathname).flatMap((s) => s.logins);
  const mine = groups.filter((g) => g.name === own).flatMap(at);
  return mine.length > 0 ? mine : groups.flatMap(at);
}

// On a phone the team goes below the name, so that two accounts fit a row.
// The buttons are named by their text: a label of its own would have to
// repeat that text word for word.
function AccountLabel({ login, own }: { login: DemoLogin; own: string | undefined }) {
  return (
    <span className="flex min-w-0 flex-col text-left leading-tight md:flex-row md:gap-1">
      <span className="truncate">{login.group && login.group !== own ? login.name : demoAccountName(login)}</span>
      {login.team && (
        <span className="truncate text-xs text-muted md:text-sm">
          <span className="max-md:sr-only"> · </span>
          {login.team}
        </span>
      )}
    </span>
  );
}

function Accounts({ testPlan }: { testPlan: boolean }) {
  const { account, isPending } = useMe();
  const { pathname, search } = useLocation();
  const demo = useDemoLogins();
  const toast = useToast();
  const steps = useDemo(testPlan).data?.groups ?? [];
  const [picked, setPicked] = useState<string>();
  if (isPending) return null;

  const current = demo.logins.find((l) => l.email === account?.email);
  const groups = [...new Set(demo.logins.flatMap((l) => (l.group ? [l.group] : [])))];
  const own = groups.find((g) => g === (current?.group ?? demoGroup.get())) ?? groups[0];
  const group = picked ?? own;
  const here = stepAccounts(steps, own, pathname);
  const near = [...new Set([...here, demoPrevious.get()])]
    .flatMap((email) => demo.logins.filter((l) => l.email === email))
    .filter((l) => l.email !== account?.email);
  const login = (l: DemoLogin, to?: string) =>
    demo.login(l, { to, onError: (e) => toast({ title: de.auth.demoFailed(l.name), description: e.message, tone: "danger" }) });
  const action = account ? t.account.switchTo : t.account.loginAs;

  return (
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1 sm:ml-auto">
      {account && (
        <span aria-hidden className="text-muted max-sm:hidden">
          {t.account.signedIn}
        </span>
      )}
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="secondary" size="sm" className="max-w-full">
            {account ? <CircleUser aria-hidden /> : <LogIn aria-hidden />}
            {account && <span className="sr-only">{t.account.change} </span>}
            {current ? <AccountLabel login={current} own={own} /> : <span className="truncate">{account?.name ?? t.account.loggedOut}</span>}
            {!account && <span className="sr-only"> – {t.account.pick}</span>}
            <ChevronDown aria-hidden />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent className="max-h-(--radix-dropdown-menu-content-available-height) overflow-y-auto">
          <DropdownMenuLabel>
            {de.auth.demoLogins}
            {group && ` · ${group}`}
          </DropdownMenuLabel>
          {demo.logins
            .filter((l) => !l.group || l.group === group)
            .map((l) => (
              <DropdownMenuItem key={l.email} hint={l.team} disabled={demo.isPending || l.email === account?.email} onSelect={() => login(l)}>
                {demoAccountName(l)}
              </DropdownMenuItem>
            ))}
          {groups.length > 1 && (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuLabel>{t.account.otherGroups}</DropdownMenuLabel>
              {groups
                .filter((g) => g !== group)
                .map((g) => (
                  <DropdownMenuItem
                    key={g}
                    onSelect={(e) => {
                      e.preventDefault();
                      setPicked(g);
                    }}
                  >
                    {g}
                  </DropdownMenuItem>
                ))}
            </>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      {near.length > 0 && (
        <span aria-hidden className="text-muted max-sm:hidden">
          {action}
        </span>
      )}
      {near.map((l) => (
        <Button
          key={l.email}
          variant="secondary"
          size="sm"
          className="max-w-full"
          disabled={demo.isPending}
          onClick={() => login(l, here.includes(l.email) ? pathname + search : undefined)}
        >
          <ArrowRightLeft aria-hidden />
          <span className="sr-only">{action} </span>
          <AccountLabel login={l} own={own} />
        </Button>
      ))}
    </div>
  );
}
