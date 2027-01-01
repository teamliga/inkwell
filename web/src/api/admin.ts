import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { SeasonOption } from "./table";
import type { CardSet, SeasonFormat } from "./adminSeasonFormat";
import type { Role } from "./auth";
import type { Consent, teamLinkKeys } from "./manager";
import type { Stage } from "./matches";
import { getJSON, postFile, postJSON } from "./client";

export type AccountState = "invited" | "active" | "disabled";

export type AdminAccount = {
  id: number;
  email: string;
  name: string;
  roles: Role[];
  state: AccountState;
  createdAt: string;
};

export type AdminAccounts = { accounts: AdminAccount[]; roles: Role[]; mail: boolean };

// An invite or reset link the admin may have to pass on by hand.
export type AdminLink = { account: AdminAccount; link: string; mailed: boolean };

export type AuditEntry = {
  id: number;
  at: string;
  actor: { id: number; email: string; name: string } | null;
  action: string;
  target: string | null;
  detail: Record<string, unknown> | null;
};

export type AuditPage = { entries: AuditEntry[]; next: number | null };

const accountsKey = ["admin", "accounts"] as const;

export function useAdminAccounts() {
  return useQuery({
    queryKey: accountsKey,
    queryFn: ({ signal }) => getJSON<AdminAccounts>("/api/admin/accounts", signal),
  });
}

// Every account change refetches the list and the activity log it wrote to.
function useAccountMutation<V, R>(fn: (vars: V) => Promise<R>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: () => void client.invalidateQueries({ queryKey: ["admin"] }),
  });
}

export const useInvite = () =>
  useAccountMutation((v: { email: string; roles: Role[] }) => postJSON<AdminLink>("/api/admin/accounts/invite", v));

export const useSetRoles = () =>
  useAccountMutation((v: { id: number; roles: Role[] }) =>
    postJSON<AdminAccount>(`/api/admin/accounts/${v.id}/roles`, { roles: v.roles }),
  );

export const useSetDisabled = () =>
  useAccountMutation((v: { id: number; disabled: boolean }) =>
    postJSON<AdminAccount>(`/api/admin/accounts/${v.id}/disabled`, { disabled: v.disabled }),
  );

export const useEraseAccount = () =>
  useAccountMutation((id: number) => postJSON<null>(`/api/admin/accounts/${id}/erase`, {}));

export const useNewLink = () =>
  useAccountMutation((id: number) => postJSON<AdminLink>(`/api/admin/accounts/${id}/reset`, {}));

export function useAudit(hideLogins: boolean) {
  return useInfiniteQuery({
    queryKey: ["admin", "audit", { hideLogins }],
    queryFn: ({ pageParam, signal }) => {
      const q = new URLSearchParams();
      if (pageParam) q.set("before", String(pageParam));
      if (hideLogins) q.set("logins", "0");
      const qs = q.toString();
      return getJSON<AuditPage>(`/api/admin/audit${qs ? `?${qs}` : ""}`, signal);
    },
    initialPageParam: 0,
    getNextPageParam: (last) => last.next ?? undefined,
  });
}

// Seasons (/admin/saisons).

export type SeasonSettings = {
  name: string;
  startsOn: string;
  playoffDivisions: number;
  directMoves: 1 | 2;
  startElo: number;
  kFactor: number;
  eloIncludesPlayoffs: boolean;
  eloPrizes: number[];
  // How many matches managers may put on one day, over all divisions; 0 is no limit.
  matchesPerDay: number;
};

// The competition format: Regelwerk S2/S3 or Ligakonzept 2027.
export type CompetitionFormat = "legacy" | "dach2027";

export type AdminSeason = SeasonSettings & {
  id: number;
  current: boolean;
  imported: boolean;
  format: SeasonFormat;
  // New matches and tournaments are pinned to it; it can change only before play.
  competitionFormat: CompetitionFormat;
  counts: { teams: number; matchdays: number; matches: number; news: number };
};

export function useAdminSeasons() {
  return useQuery({
    queryKey: ["admin", "seasons"],
    queryFn: ({ signal }) => getJSON<{ seasons: AdminSeason[]; sets: CardSet[] }>("/api/admin/seasons", signal),
  });
}

// Season changes alter what the public pages show, so everything is refetched.
function useSeasonMutation<V, R>(fn: (vars: V) => Promise<R>) {
  const client = useQueryClient();
  return useMutation({ mutationFn: fn, onSuccess: () => void client.invalidateQueries() });
}

export const useCreateSeason = () =>
  useSeasonMutation((v: SeasonSettings & { current: boolean; competitionFormat?: CompetitionFormat }) =>
    postJSON<AdminSeason>("/api/admin/seasons", v),
  );

export const useSetCompetitionFormat = () =>
  useSeasonMutation((v: { id: number; competitionFormat: CompetitionFormat }) =>
    postJSON<AdminSeason>(`/api/admin/seasons/${v.id}/competition`, { competitionFormat: v.competitionFormat }),
  );

export const useUpdateSeason = () =>
  useSeasonMutation((v: SeasonSettings & { id: number }) => {
    const { id, ...settings } = v;
    return postJSON<AdminSeason>(`/api/admin/seasons/${id}`, settings);
  });

export const useMakeCurrent = () =>
  useSeasonMutation((id: number) => postJSON<AdminSeason>(`/api/admin/seasons/${id}/current`, {}));

export const useDeleteSeason = () => useSeasonMutation((id: number) => postJSON<null>(`/api/admin/seasons/${id}/delete`, {}));

// Matchdays (/admin/spieltage).

export type MatchdaySettings = { no: number; dateFrom: string; dateTo: string; setNo: number | null };

export type CalendarExtension = { name: string; from: string; to: string };

export type AdminMatchday = MatchdaySettings & {
  id: number;
  imported: boolean;
  matches: number;
  // From a laid-out calendar: the reporting deadline ("" if none) and why the window is longer.
  reportBy: string;
  extensions: CalendarExtension[];
};

export type AdminMatchdays = {
  // The season shown; null only while there is no season.
  season: SeasonOption | null;
  seasons: SeasonOption[];
  matchdays: AdminMatchday[];
  sets: { no: number; name: string }[];
};

export type MatchdayChange = {
  no: number;
  action: "create" | "update" | "same";
  from: Omit<MatchdaySettings, "no"> | null;
  to: Omit<MatchdaySettings, "no">;
};

// What importing the original's calendar for one of its seasons does. When
// original isn't among originals, the original has no calendar for it and
// changes is empty.
export type MatchdayImport = { original: number; originals: number[]; changes: MatchdayChange[]; applied: boolean };

export function useAdminMatchdays(season: number | undefined) {
  return useQuery({
    queryKey: ["admin", "matchdays", season ?? null],
    queryFn: ({ signal }) => getJSON<AdminMatchdays>(`/api/admin/matchdays${season ? `?season=${season}` : ""}`, signal),
  });
}

// Matchdays show on the public calendar, news and stats, so everything is refetched.
export const useCreateMatchday = () =>
  useSeasonMutation((v: MatchdaySettings & { season: number }) => postJSON<AdminMatchday>("/api/admin/matchdays", v));

export const useUpdateMatchday = () =>
  useSeasonMutation((v: MatchdaySettings & { id: number }) => {
    const { id, ...settings } = v;
    return postJSON<AdminMatchday>(`/api/admin/matchdays/${id}`, settings);
  });

export const useDeleteMatchday = () => useSeasonMutation((id: number) => postJSON<null>(`/api/admin/matchdays/${id}/delete`, {}));

// The preview (dryRun) changes nothing, so it is a query; original undefined
// lets the server pick the season this one belongs to.
export function useImportPreview(season: number, original: number | undefined) {
  return useQuery({
    queryKey: ["admin", "matchdays", "import", season, original ?? null],
    queryFn: () => postJSON<MatchdayImport>("/api/admin/matchdays/import", { season, original, dryRun: true }),
    retry: false,
    gcTime: 0,
    // The season select stays up while another season loads.
    placeholderData: (previous) => previous,
  });
}

export const useImportMatchdays = () =>
  useSeasonMutation((v: { season: number; original: number }) => postJSON<MatchdayImport>("/api/admin/matchdays/import", { ...v, dryRun: false }));

// A season's laid-out calendar (Ligakonzept 2027 §3), on /admin/spieltage.

export type SeasonEventKind = "extension" | "makeup" | "finals" | "qualifier" | "relegation";

export type SeasonEvent = { kind: SeasonEventKind; name: string; dateFrom: string; dateTo: string };

export type CalendarRequest = {
  start: string;
  matchdays: number;
  baseWeeks: number;
  events: SeasonEvent[];
  // Replace the sets of windows not started yet with the calendar's.
  overrideSets?: boolean;
};

export type StrandedMatch = { id: number; matchday: number; teamA: string; teamB: string; scheduledAt: string };

export type SeasonCalendar = {
  season: number;
  competitionFormat: CompetitionFormat;
  events: SeasonEvent[];
  matchdays: AdminMatchday[];
  presets: Record<string, CalendarRequest>;
};

export type WindowChange = {
  no: number;
  action: "create" | "update" | "same";
  from: Omit<MatchdaySettings, "no"> | null;
  to: Omit<MatchdaySettings, "no">;
  reportBy: string;
  weeks: number;
  extensions: CalendarExtension[];
  // The window has started: its start and set stay.
  started: boolean;
  matches: number;
  // The calendar's set when the window keeps (or, overridden, had) another.
  suggestedSetNo: number | null;
  // Agreed dates the layout would leave outside the window; applying is refused.
  stranded: StrandedMatch[];
};

export type CalendarPlan = {
  windows: WindowChange[];
  events: SeasonEvent[];
  // The events differ from the stored ones even if no window does.
  eventsChanged: boolean;
  kept: AdminMatchday[];
  applied: boolean;
};

export function useSeasonCalendar(season: number) {
  return useQuery({
    queryKey: ["admin", "calendar", season],
    queryFn: ({ signal }) => getJSON<SeasonCalendar>(`/api/admin/seasons/${season}/calendar`, signal),
  });
}

export function useCalendarPreview(season: number, req: CalendarRequest | null) {
  return useQuery({
    queryKey: ["admin", "calendar", season, "preview", req],
    queryFn: () => postJSON<CalendarPlan>(`/api/admin/seasons/${season}/calendar`, { ...req, dryRun: true }),
    enabled: req !== null,
    retry: false,
    gcTime: 0,
  });
}

export const useApplyCalendar = () =>
  useSeasonMutation((v: { season: number; req: CalendarRequest }) =>
    postJSON<CalendarPlan>(`/api/admin/seasons/${v.season}/calendar`, { ...v.req, dryRun: false }),
  );

// Teams (/admin/teams).

export type TeamSettings = {
  slug: string;
  name: string;
  short: string | null;
  founded: string | null;
  discord: string | null;
  logoScale: number;
  active: boolean;
  sortOrder: number;
} & Record<(typeof teamLinkKeys)[number], string | null>;

export type TeamEntry = { division: number; qualifier: boolean };

export type AdminTeam = TeamSettings & {
  id: number;
  // The logo's file name, which changes with the file; null without a logo.
  logo: string | null;
  imported: boolean;
  // Seasons the team plays; one that plays none can be deleted.
  seasons: number;
  // The team's place in the season shown; null if it doesn't play it.
  entry: TeamEntry | null;
  // In the season shown.
  players: number;
  matches: number;
  // Accounts managing the team, invites not yet taken up included.
  managers: number;
  // Null until one of its managers agreed to publish the links and Discord.
  consent: Consent | null;
};

export type AdminTeams = {
  season: SeasonOption | null;
  seasons: SeasonOption[];
  teams: AdminTeam[];
  // The season keeps its rosters in /admin/kader, not /admin/spieler.
  dach2027?: boolean;
};

export function useAdminTeams(season: number | undefined) {
  return useQuery({
    queryKey: ["admin", "teams", season ?? null],
    queryFn: ({ signal }) => getJSON<AdminTeams>(`/api/admin/teams${season ? `?season=${season}` : ""}`, signal),
  });
}

// Teams show on every public page, so everything is refetched.
export const useCreateTeam = () => useSeasonMutation((v: TeamSettings) => postJSON<AdminTeam>("/api/admin/teams", v));

export const useUpdateTeam = () =>
  useSeasonMutation((v: TeamSettings & { id: number }) => {
    const { id, ...settings } = v;
    return postJSON<AdminTeam>(`/api/admin/teams/${id}`, settings);
  });

export const useDeleteTeam = () => useSeasonMutation((id: number) => postJSON<null>(`/api/admin/teams/${id}/delete`, {}));

export const useUploadLogo = () => useSeasonMutation((v: { id: number; file: File }) => postFile<AdminTeam>(`/api/admin/teams/${v.id}/logo`, v.file));

export const useDeleteLogo = () => useSeasonMutation((id: number) => postJSON<AdminTeam>(`/api/admin/teams/${id}/logo/delete`, {}));

export const useSetEntry = () =>
  useSeasonMutation((v: TeamEntry & { id: number; season: number }) =>
    postJSON<AdminTeam>(`/api/admin/teams/${v.id}/seasons/${v.season}`, { division: v.division, qualifier: v.qualifier }),
  );

export const useRemoveEntry = () =>
  useSeasonMutation((v: { id: number; season: number }) => postJSON<AdminTeam>(`/api/admin/teams/${v.id}/seasons/${v.season}/delete`, {}));

// A team's managers; active is false while the invite is open.
export type TeamManager = { accountId: number; email: string; name: string; active: boolean; addedAt: string };

// link is "" when the account already existed, so no invite was needed.
export type ManagerAdded = { manager: TeamManager; link: string; mailed: boolean };

const managersKey = (team: number) => ["admin", "teams", team, "managers"] as const;

export function useTeamManagers(team: number) {
  return useQuery({
    queryKey: managersKey(team),
    queryFn: ({ signal }) => getJSON<TeamManager[]>(`/api/admin/teams/${team}/managers`, signal),
  });
}

export const useAddManager = () =>
  useAccountMutation((v: { team: number; email: string }) => postJSON<ManagerAdded>(`/api/admin/teams/${v.team}/managers`, { email: v.email }));

export const useRemoveManager = () =>
  useAccountMutation((v: { team: number; account: number }) => postJSON<null>(`/api/admin/teams/${v.team}/managers/${v.account}/delete`, {}));

// Players and rosters (/admin/spieler).

export type PlayerSettings = { slug: string; name: string; nickname: string | null; discord: string | null };

export type RosterRole = "captain" | "player" | "sub";

export type AdminPlayer = PlayerSettings & {
  id: number;
  // The photo's file name, which changes with the file; null without a photo.
  photo: string | null;
  photoConsent: boolean;
  imported: boolean;
  // Old addresses that lead to this player.
  aliases: string[];
  erased: boolean;
  // Rosters in any season, tables played, decks submitted: with none, the player can be deleted.
  seasons: number;
  games: number;
  decks: number;
  // The player's place in the season shown; null if not on a roster.
  roster: { teamId: number; team: string; role: RosterRole } | null;
  // Tables played in the season shown.
  seasonGames: number;
  // Tables played and decks submitted in the season shown; with any, the team stays.
  seasonPlayed: number;
};

export type AdminPlayers = {
  season: SeasonOption | null;
  // Another import run replaces this season's rosters.
  seasonImported: boolean;
  seasons: SeasonOption[];
  // The teams playing the season shown, by division.
  teams: { id: number; slug: string; name: string; division: number }[];
  players: AdminPlayer[];
  // Regelwerk §1.0's bounds on a roster's size.
  minRoster: number;
  maxRoster: number;
  // The season keeps its rosters in /admin/kader, not here.
  dach2027?: boolean;
};

export function useAdminPlayers(season: number | undefined) {
  return useQuery({
    queryKey: ["admin", "players", season ?? null],
    queryFn: ({ signal }) => getJSON<AdminPlayers>(`/api/admin/players${season ? `?season=${season}` : ""}`, signal),
  });
}

// Players and rosters show on the public team and player pages, so everything is refetched.
export const useCreatePlayer = () => useSeasonMutation((v: PlayerSettings) => postJSON<AdminPlayer>("/api/admin/players", v));

export const useUpdatePlayer = () =>
  useSeasonMutation((v: PlayerSettings & { id: number }) => {
    const { id, ...settings } = v;
    return postJSON<AdminPlayer>(`/api/admin/players/${id}`, settings);
  });

export const useDeletePlayer = () => useSeasonMutation((id: number) => postJSON<null>(`/api/admin/players/${id}/delete`, {}));

// Anonymises a player who has results (DSGVO erasure); can't be undone.
export const useErasePlayer = () => useSeasonMutation((id: number) => postJSON<AdminPlayer>(`/api/admin/players/${id}/erase`, {}));

export const useUploadPhoto = () =>
  useSeasonMutation((v: { id: number; file: File }) => postFile<AdminPlayer>(`/api/admin/players/${v.id}/photo`, v.file));

export const usePhotoConsent = () =>
  useSeasonMutation((v: { id: number; consent: boolean }) =>
    postJSON<AdminPlayer>(`/api/admin/players/${v.id}/photo-consent`, { consent: v.consent, over16: v.consent }),
  );

export const useDeletePhoto = () => useSeasonMutation((id: number) => postJSON<AdminPlayer>(`/api/admin/players/${id}/photo/delete`, {}));

export const useSetRoster = () =>
  useSeasonMutation((v: { id: number; season: number; team: number; role: RosterRole }) =>
    postJSON<AdminPlayer>(`/api/admin/players/${v.id}/seasons/${v.season}`, { team: v.team, role: v.role }),
  );

export const useRemoveRoster = () =>
  useSeasonMutation((v: { id: number; season: number }) => postJSON<AdminPlayer>(`/api/admin/players/${v.id}/seasons/${v.season}/delete`, {}));

export type RosterCopy = { copied: number; skipped: number };

// Fills the season's rosters from each team's previous one; without a team, every team's.
export const useCopyRosters = () =>
  useSeasonMutation((v: { season: number; team?: number }) =>
    postJSON<RosterCopy>(`/api/admin/seasons/${v.season}/rosters/copy`, v.team ? { team: v.team } : {}),
  );

// The overview (/admin): what still needs doing.

type Named = { id: number; slug: string; name: string };

export type AdminOverview = {
  // The season the team, roster and matchday lists are for; null while there is none.
  season: SeasonOption | null;
  teamsWithoutLogo: Named[];
  shortRosters: (Named & { players: number })[];
  minRoster: number;
  // The season keeps its rosters in /admin/kader, not /admin/spieler.
  dach2027?: boolean;
  matchdaysWithoutDates: number[];
  resultsMissing: OpenMatch[];
  unpublished: OpenMatch[];
  // Season 4 duels with an open dispute, and the team that disputed.
  disputedResults: (OpenMatch & { team: string })[];
  // Contact messages not handled yet (all seasons).
  openMessages: { id: number; name: string; topic: string }[];
  // Teams whose fee is still open or invoiced, and when it is due (the first matchday).
  unpaidFees: (Named & { status: "open" | "invoiced"; overdue: boolean })[];
  feeDueOn: string | null;
  // Qualifier registrations waiting for a decision.
  pendingRegistrations: { id: number; teamName: string; tournament: string }[];
  // What the site needs to run and go public: an empty imprint or privacy
  // page, no mail server, no backup (or copy of it off the host, if
  // that is set up) in the last 26 hours, a failed job.
  system: SystemIssue[];
};

export type SystemIssue = { kind: "imprint" | "privacy" | "mail" | "backup" | "offsite" | "job"; job?: string; at?: string };

// matchday is 0 for a knockout or relegation match.
export type OpenMatch = { id: number; teamA: string; teamB: string; matchday: number; stage: Stage };

export function useAdminOverview() {
  return useQuery({
    queryKey: ["admin", "overview"],
    queryFn: ({ signal }) => getJSON<AdminOverview>("/api/admin/overview", signal),
  });
}
