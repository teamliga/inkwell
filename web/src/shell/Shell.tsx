import { CircleUser, LayoutDashboard, LogIn, LogOut, Star, UserRound } from "lucide-react";
import type { ReactNode } from "react";
import { Link, NavLink, useLocation, useNavigate } from "react-router";
import { dashboards, isDashboard, useLogout, useMe } from "../api/auth";
import { useTeams } from "../api/teams";
import { de } from "../i18n/de";
import { cn } from "../lib/cn";
import { useMyTeam } from "../lib/myTeam";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  useToast,
} from "../ui";
import { BottomTabs } from "./BottomTabs";
import { CommandPalette } from "./CommandPalette";
import { DemoBar } from "./DemoBar";
import { LiveBanner } from "./LiveBanner";
import { MegaMenu } from "./MegaMenu";
import { type PageSlug } from "./nav";
import { useNav } from "./useNav";
import { ThemeMenu } from "./ThemeMenu";

const container = "mx-auto w-full px-4";

function Brand() {
  return (
    <NavLink to="/" className="flex items-center gap-2 text-text no-underline">
      <svg viewBox="0 0 24 24" aria-hidden className="size-6">
        <path d="M12 2C9 8 4.5 11.5 4.5 15.5a7.5 7.5 0 0 0 15 0C19.5 11.5 15 8 12 2Z" fill="var(--accent)" />
        <path d="M9 15.5a3 3 0 0 0 3 3" fill="none" stroke="var(--accent-fg)" strokeWidth="1.6" strokeLinecap="round" />
        <path d="M19.5 1 20.3 3.2 22.5 4 20.3 4.8 19.5 7 18.7 4.8 16.5 4 18.7 3.2Z" fill="var(--gold)" />
      </svg>
      <span className="font-display text-xl font-semibold [font-variation-settings:'SOFT'_100]">{de.site.name}</span>
    </NavLink>
  );
}

function MyTeamChip() {
  const [slug] = useMyTeam();
  if (!slug) return null;
  return <KnownTeamChip slug={slug} />;
}

function KnownTeamChip({ slug }: { slug: string }) {
  const { data } = useTeams();
  const team = data?.find((t) => t.slug === slug);
  if (!team) return null;
  return (
    <Link
      to={`/team/${slug}`}
      className="hidden h-9 max-w-44 items-center gap-2 rounded-full border border-border bg-surface px-3.5 text-sm text-text no-underline transition-colors duration-150 hover:border-accent lg:inline-flex xl:max-w-64"
    >
      <Star aria-hidden className="size-4 shrink-0 fill-current text-accent" />
      <span className="label-caps sr-only shrink-0 text-muted xl:not-sr-only">{de.myTeam.label}</span>
      <span className="truncate font-semibold">{team.short ?? team.name}</span>
    </Link>
  );
}

// HeaderLogin is where managers, judges and streamers find the login: the
// place the account menu takes once they are in. It stays an outlined pill
// (only the icon on phones), since most visitors have no account.
function HeaderLogin() {
  const { pathname } = useLocation();
  if (pathname === "/login") return null;
  return (
    <Button asChild variant="secondary" size="sm" className="px-0 max-md:w-11 max-md:justify-center md:px-3.5">
      <Link to="/login">
        <LogIn aria-hidden />
        <span className="sr-only md:not-sr-only">{de.auth.login}</span>
      </Link>
    </Button>
  );
}

// AccountMenu shows in the header once someone is logged in; until then the
// same spot holds the login link (the footer has one too).
function AccountMenu() {
  const { account, isPending } = useMe();
  const logout = useLogout();
  const navigate = useNavigate();
  const toast = useToast();
  if (isPending) return null;
  if (!account) return <HeaderLogin />;
  const mine = dashboards.filter((d) => account.roles.includes(d.role) || account.roles.includes("admin"));
  const doLogout = () =>
    logout.mutate(
      {},
      {
        onSuccess: () => {
          toast({ title: de.auth.loggedOut });
          navigate("/", { replace: true });
        },
      },
    );
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon" aria-label={de.auth.accountMenu(account.name)}>
          <CircleUser />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent className="max-h-(--radix-dropdown-menu-content-available-height) max-w-72 overflow-y-auto">
        <DropdownMenuLabel className="font-normal">
          {de.auth.signedInAs} <span className="block truncate font-semibold text-text">{account.name}</span>
        </DropdownMenuLabel>
        <DropdownMenuItem asChild>
          <Link to="/konto" className="text-text no-underline">
            <UserRound /> {de.auth.myAccount}
          </Link>
        </DropdownMenuItem>
        {mine.length > 0 && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuLabel>{de.auth.dashboards}</DropdownMenuLabel>
            {mine.map((d) => (
              <DropdownMenuItem key={d.to} asChild>
                <Link to={d.to} className="text-text no-underline">
                  <LayoutDashboard /> {de[d.role].title}
                </Link>
              </DropdownMenuItem>
            ))}
          </>
        )}
        <DropdownMenuSeparator />
        <DropdownMenuItem disabled={logout.isPending} onSelect={doLogout}>
          <LogOut /> {de.auth.logout}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

const footerLink = "inline-flex min-h-11 items-center text-muted no-underline hover:text-text md:min-h-0";

function FooterLogin() {
  const { account, isPending } = useMe();
  if (account || isPending) return null;
  return (
    <li>
      <NavLink to="/login" className={footerLink}>
        {de.auth.login}
      </NavLink>
    </li>
  );
}

function PageLink({ slug }: { slug: PageSlug }) {
  if (!useNav().pageShown(slug)) return null;
  return (
    <li>
      <NavLink to={`/${slug}`} className={footerLink}>
        {de.pages.titles[slug]}
      </NavLink>
    </li>
  );
}

// A column whose links all wait for content is left out (Children.toArray
// can't see that a PageLink renders nothing, so the caller says it).
function FooterColumn({ title, children, empty }: { title: string; children: ReactNode; empty?: boolean }) {
  if (empty) return null;
  return (
    <div className="flex flex-col gap-2">
      <p className="label-caps text-text">{title}</p>
      <ul className="flex flex-col md:gap-2">{children}</ul>
    </div>
  );
}

// The AGPL (section 13) wants the running version's source offered to its
// users: a fork links its own repository here.
const sourceURL = "https://github.com/teamliga/inkwell";

function FooterLegal() {
  return (
    <FooterColumn title={de.footer.columns.legal}>
      <PageLink slug="impressum" />
      <PageLink slug="datenschutz" />
      <li>
        <a href={sourceURL} className={footerLink}>
          {de.footer.source}
        </a>
      </li>
      <FooterLogin />
    </FooterColumn>
  );
}

function Footer({ width }: { width: string }) {
  const f = de.footer;
  const nav = useNav();
  const aboutEmpty = !nav.site?.areas?.sponsors && !(["ueber-uns", "partner", "mediakit"] as const).some(nav.pageShown);
  return (
    <footer className="border-t border-border">
      <div className={cn(container, width, "grid gap-8 py-10 text-sm text-muted md:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]")}>
        <div className="flex flex-col gap-3">
          <Brand />
          <p className="font-display text-lg text-text italic">{de.site.tagline}</p>
          <p className="max-w-md">{f.disclaimer}</p>
        </div>
        <nav aria-label={f.pagesLabel} className="grid grid-cols-2 gap-6 sm:grid-cols-3">
          <FooterColumn title={f.columns.league}>
            <PageLink slug="regelwerk" />
            <PageLink slug="mitmachen" />
            <li>
              <a href="/calendar.ics" className={footerLink}>
                {f.calendarFeed}
              </a>
            </li>
          </FooterColumn>
          <FooterColumn title={f.columns.about} empty={aboutEmpty}>
            <PageLink slug="ueber-uns" />
            <PageLink slug="partner" />
            {nav.site?.areas?.sponsors && (
              <li>
                <NavLink to="/sponsoren" className={footerLink}>
                  {de.sponsors.title}
                </NavLink>
              </li>
            )}
            <PageLink slug="mediakit" />
          </FooterColumn>
          <FooterLegal />
        </nav>
      </div>
    </footer>
  );
}

export function Shell({ children }: { children: ReactNode }) {
  const { pathname } = useLocation();
  const nav = useNav();
  const dashboard = isDashboard(pathname);
  const width = dashboard ? "max-w-7xl" : "max-w-6xl";
  return (
    // Dashboards are calmer: a solid ground hides the starfield.
    <div className={cn("flex min-h-dvh flex-col pb-[calc(4.5rem+env(safe-area-inset-bottom))] md:pb-0", dashboard && "bg-bg")}>
      <a
        href="#main"
        className="sr-only z-50 rounded-md bg-surface px-3 py-2 focus:not-sr-only focus:fixed focus:top-2 focus:left-2"
      >
        {de.site.skipToContent}
      </a>
      {!!nav.site?.demoLogins?.length && <DemoBar className={cn(container, width)} testPlan={!!nav.site.areas?.demo} />}
      {!dashboard && <LiveBanner className={width} />}
      <header className="sticky top-0 z-30 border-b border-border bg-bg/85 backdrop-blur-md">
        <div className={cn(container, width, "relative flex h-16 items-center gap-2 md:gap-4")}>
          <Brand />
          <MegaMenu />
          <div className="ml-auto flex items-center gap-1 md:gap-2">
            <MyTeamChip />
            <CommandPalette />
            <ThemeMenu />
            <AccountMenu />
          </div>
        </div>
      </header>
      <main id="main" className={cn(container, width, "flex-1 py-8")}>
        {children}
      </main>
      <Footer width={width} />
      <BottomTabs />
    </div>
  );
}
