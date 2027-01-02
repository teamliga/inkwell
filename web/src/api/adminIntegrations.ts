import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { getJSON, postJSON } from "./client";

// The integrations an admin sets up (/admin/integrationen): mail server
// and Discord webhooks. Secrets are write-only: the answer
// only says whether one is stored.

// settings: stored here; env: from the server's env file; log: mails go to
// the server log (staging); off: nothing set up.
export type IntegrationSource = "settings" | "env" | "log" | "off";

export type MailSettings = {
  source: IntegrationSource;
  host: string;
  port: string;
  user: string;
  from: string;
  hasPassword: boolean;
  updatedAt: string | null;
  error: string | null;
};

export const discordPurposes = ["default", "results", "news", "streams", "judges"] as const;
export type DiscordPurpose = (typeof discordPurposes)[number];

export type DiscordSettings = {
  source: IntegrationSource;
  hooks: Record<DiscordPurpose, boolean>;
  env: boolean;
  updatedAt: string | null;
  error: string | null;
};

export type Integrations = { secretKey: boolean; mail: MailSettings; discord: DiscordSettings };

// A secret: undefined keeps the stored one, "" removes it.
export type MailInput = { host: string; port: string; user: string; from: string; password?: string };
export type DiscordInput = { hooks: Partial<Record<DiscordPurpose, string>> };

const key = ["admin", "integrations"] as const;
const base = "/api/admin/integrations";

export function useIntegrations() {
  return useQuery({ queryKey: key, queryFn: ({ signal }) => getJSON<Integrations>(base, signal) });
}

function useSave<T>(path: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (body: T) => postJSON<Integrations>(base + path, body),
    onSuccess: (data) => client.setQueryData(key, data),
  });
}

export const useSaveMail = () => useSave<MailInput>("/mail");
export const useSaveDiscord = () => useSave<DiscordInput>("/discord");

export function useResetSetting() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (name: "mail" | "discord") => postJSON<Integrations>(`${base}/${name}/reset`, {}),
    onSuccess: (data) => client.setQueryData(key, data),
  });
}

export function useTestMail() {
  return useMutation({ mutationFn: () => postJSON<{ to: string }>(`${base}/mail/test`, {}) });
}

export function useTestDiscord() {
  return useMutation({ mutationFn: (purpose: DiscordPurpose) => postJSON<Record<string, never>>(`${base}/discord/test`, { purpose }) });
}
