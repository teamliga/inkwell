import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { getJSON, postJSON } from "./client";
import type { Stage } from "./matches";

export type DeckEditable = "full" | "empty_only" | "none";

export type DeckMatchRef = {
  id: number;
  label: string;
  stage: Stage;
  matchdayNo: number | null;
  scheduledAt: string | null;
  hasResult: boolean;
  published: boolean;
  isLive: boolean;
  isA: boolean;
  opponent: { slug: string; name: string };
};

export type DeckMatchStatus = DeckMatchRef & {
  slots: number;
  submitted: number;
  opponentSubmitted: number;
  deadline: string | null;
  editable: DeckEditable;
};

export type ManagerDeckMatches = {
  season: { id: number; name: string } | null;
  slots: number;
  matches: DeckMatchStatus[];
};

export type DeckProblemCode = "unknown_card" | "too_few" | "too_many_copies" | "inks" | "not_legal" | "not_released" | "banned" | "no_cutoff";

export type DeckProblem = { code: DeckProblemCode; card?: string; count?: number; limit?: number };

export type DeckPlayer = { id: number; slug: string; name: string };

export type OwnDeck = {
  slot: number;
  id: number;
  player: DeckPlayer;
  name: string | null;
  ink: string;
  inks: string[];
  cardCount: number;
  submittedAt: string | null;
  late: boolean;
  valid: boolean;
  problems: DeckProblem[];
  list: string;
  pdfUrl: string;
  approved?: boolean;
  rejected?: boolean;
  reason?: string | null;
  // Still on the roster and, in a 2027 season, eligible for the match's matchday.
  eligible: boolean;
};

export type DeckCutoff = "matchday" | "relegation" | "finals";

// setNo: the set a 2027 match plays with; later sets aren't legal for it yet. cutoff: where
// it comes from, cutoffDay the event's opening day. noCutoff: no set is known, no deck is valid.
export type DeckFormat = {
  legalSets: string[] | null;
  bannedCards: string[];
  setNo?: number;
  cutoff?: DeckCutoff;
  cutoffDay?: string;
  noCutoff?: boolean;
};

export type ManagerDecks = {
  match: DeckMatchRef;
  format: DeckFormat;
  deadline: string | null;
  inkRevealAt: string | null;
  editable: DeckEditable;
  revealed: boolean;
  canForce: boolean;
  // False when the account lacks the team's lineup right (2027 seasons).
  canEdit: boolean;
  slots: number;
  roster: DeckPlayer[];
  own: OwnDeck[];
  opponent: {
    submitted: number;
    decks: { slot: number; ink: string; inks: string[] }[] | null;
    lists: { slot: number; deckId: number; player: { slug: string; name: string }; name: string | null; ink: string; url: string; pdfUrl: string }[] | null;
  };
};

export type DeckCheck = {
  valid: boolean;
  total: number;
  ink: string;
  inks: string[];
  problems: DeckProblem[];
  cards: { name: string; count: number; known: boolean; legal: boolean }[];
  ignored: { line: number; text: string }[];
};

export type DeckSubmission = { slot: number; player: number; name: string; list: string; force?: boolean };

const teamPath = (slug: string) => `/api/manager/team/${encodeURIComponent(slug)}`;
const matchPath = (slug: string, id: number) => `${teamPath(slug)}/matches/${id}/decks`;
const listKey = (slug: string) => ["manager", "decks", slug] as const;
const matchKey = (slug: string, id: number) => ["manager", "decks", slug, id] as const;

export function useManagerDeckMatches(slug: string) {
  return useQuery({
    queryKey: listKey(slug),
    queryFn: ({ signal }) => getJSON<ManagerDeckMatches>(`${teamPath(slug)}/decks`, signal),
  });
}

export function useManagerDecks(slug: string, id: number) {
  return useQuery({
    queryKey: matchKey(slug, id),
    queryFn: ({ signal }) => getJSON<ManagerDecks>(matchPath(slug, id), signal),
  });
}

export function useDeckCheck(slug: string, id: number, list: string) {
  return useQuery({
    queryKey: ["manager", "deckCheck", slug, id, list],
    queryFn: () => postJSON<DeckCheck>(`${matchPath(slug, id)}/check`, { list }),
    enabled: list.trim() !== "",
    placeholderData: keepPreviousData,
    staleTime: Infinity,
  });
}

// Every change answers with the match's decks; the list of matches counts them.
function useDecksMutation<V>(slug: string, id: number, fn: (path: string, vars: V) => Promise<ManagerDecks>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (vars: V) => fn(matchPath(slug, id), vars),
    onSuccess: (body) => {
      client.setQueryData(matchKey(slug, id), body);
      void client.invalidateQueries({ queryKey: listKey(slug), exact: true });
    },
  });
}

export const useSaveDeck = (slug: string, id: number) =>
  useDecksMutation(slug, id, (path, { slot, ...body }: DeckSubmission) => postJSON<ManagerDecks>(`${path}/${slot}`, body));

export const useDeleteDeck = (slug: string, id: number) =>
  useDecksMutation(slug, id, (path, slot: number) => postJSON<ManagerDecks>(`${path}/${slot}/delete`, {}));
