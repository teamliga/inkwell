import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { dayInBerlin } from "../lib/format";
import { getJSON } from "./client";
import type { SeasonOption } from "./table";

// "review": played, waiting for both teams to confirm the result.
export type MatchStatus = "scheduled" | "live" | "review" | "pending" | "finished";
export type Stage = "regular" | "semi1" | "semi2" | "final" | "third" | "div1_relegation" | "qualifier_relegation";

export type DuelDecision = "tables" | "games" | "draw" | "no_show" | "captain" | "ruling" | "pending_ruling";

export type MatchListItem = {
  id: number;
  teamA: string;
  teamB: string;
  division: string;
  logoA: string | null;
  logoB: string | null;
  matchDate: string | null;
  published: boolean;
  spieltag: string;
  isPlayoff: boolean;
  stageLabel: string | null;
  streamUrl: string | null;
  isLive: boolean;
  featured: boolean;
  winsA: number;
  winsB: number;
  hasResult: boolean;
  season: number;
  slugA: string;
  slugB: string;
  divisionNo: number;
  dach2027?: boolean;
  stage: Stage;
  matchdayId: number | null;
  status: MatchStatus;
  scheduledAt: string | null;
  vodUrl: string | null;
  deciders: number;
  overtime: number;
  // Not to be derived from winsA and winsB: a Season 4 duel level on tables can have a winner.
  winner: "A" | "B" | "D" | null;
  // Only on Season 4 duels with a result.
  decidedBy?: DuelDecision;
};

export type Matchday = {
  id: number;
  season: number;
  no: number;
  dateFrom: string | null;
  dateTo: string | null;
  setNo: number | null;
};

export type MatchesResponse = {
  matches: MatchListItem[];
  generatedAt: number;
  season: number | null;
  currentSeason: number | null;
  seasonOptions: SeasonOption[];
  matchdays: Matchday[];
};

// On a match day the list polls, so a visitor who opened the page before
// kick-off sees the match go live, and a running score stays current.
export function matchesPollInterval(data: MatchesResponse | undefined, now = new Date()) {
  const today = dayInBerlin(now);
  const active = data?.matches?.some(
    (m) => m.isLive || m.status === "review" || ((m.status === "scheduled" || m.status === "pending") && m.scheduledAt && dayInBerlin(new Date(m.scheduledAt)) === today),
  );
  return active ? 60_000 : false;
}

export function useMatches(season?: number) {
  return useQuery({
    queryKey: ["matches", season ?? "current"],
    queryFn: ({ signal }) => getJSON<MatchesResponse>(`/api/public/matches?season=${season ?? "current"}`, signal),
    placeholderData: keepPreviousData,
    refetchInterval: (q) => matchesPollInterval(q.state.data),
  });
}

export type Side = "A" | "B";

export type TableSide = {
  player: string | null;
  playerSlug: string | null;
  imageUrl: string | null;
  ink: string | null;
  inkLabel: string | null;
  wins: number;
  nickname: string | null;
  inks: string[];
};

export type TableGame = {
  gameNumber: number;
  winner: Side | "D";
  overtime: boolean;
  onPlay: Side | null;
  awarded: boolean;
};

export type MatchTable = {
  tisch: number;
  isDecider: boolean;
  a: TableSide;
  b: TableSide;
  games: TableGame[];
  hasResult: boolean;
  // A duel's table: "D" for a Bo3 level when its time ran out, and the side
  // that conceded or forfeited it.
  outcome?: Side | "D";
  forfeit?: Side;
};

export type MatchDeck = {
  // The order the team submitted its decks in, not the table.
  slotIndex: number;
  playerName: string | null;
  deckName: string | null;
  inks: string[];
  cardCount: number;
  deckId: number;
  playerSlug: string;
  // The public PDF of the list.
  pdfUrl?: string;
};

export type MatchTeam = { name: string; slug: string; logoSlug: string | null };

export type MatchDetail = {
  mode: "recap" | "live" | "preview";
  // The competition format pinned to the match: "dach2027" plays in the duel room.
  format?: string;
  id: number;
  teamA: MatchTeam;
  teamB: MatchTeam;
  division: string;
  divisionLabel: string;
  spieltag: string;
  matchDate: string | null;
  isPlayoff: boolean;
  scoreA: number | null;
  scoreB: number | null;
  tables: MatchTable[];
  streamUrl: string | null;
  isLive: boolean;
  decks: { a: MatchDeck[]; b: MatchDeck[] };
  generatedAt: number;
  status: MatchStatus;
  stage: Stage;
  stageLabel: string | null;
  season: number;
  seasonName: string;
  divisionNo: number;
  matchday: Matchday | null;
  scheduledAt: string | null;
  vodUrl: string | null;
  featured: boolean;
  winner: Side | "D" | null;
  awarded: boolean;
  deciders: number;
  // A duel's current published result; null before publication and while reopened.
  dach?: DachResult | null;
};

export type DachResult = {
  revision: number;
  decidedBy: DuelDecision;
  // For a no-show, tables and games are the league's no-show score.
  noShow: Side | null;
  tablesA: number;
  tablesB: number;
  tablesDrawn: number;
  gamesA: number;
  gamesB: number;
  points: boolean;
  pointsA: number;
  pointsB: number;
};

export function useMatch(id: number | undefined) {
  return useQuery({
    queryKey: ["match", id],
    queryFn: ({ signal }) => getJSON<MatchDetail>(`/api/public/match/${id}`, signal),
    enabled: id !== undefined,
    refetchInterval: (q) => (q.state.data?.isLive || q.state.data?.status === "review" ? 30_000 : false),
  });
}
