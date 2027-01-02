import { RotateCcw, Send } from "lucide-react";
import { useState, type ReactNode } from "react";
import {
  discordPurposes,
  useIntegrations,
  useResetSetting,
  useSaveDiscord,
  useSaveMail,
  useTestDiscord,
  useTestMail,
  type DiscordPurpose,
  type DiscordSettings,
  type IntegrationSource,
  type MailSettings,
} from "../../api/adminIntegrations";
import { fieldError, formError } from "../../api/client";
import { ConfirmDialog } from "../../features/admin/ConfirmDialog";
import { onSubmit } from "../../features/AuthCard";
import { de } from "../../i18n/de";
import { formatDateTime } from "../../lib/format";
import { Badge, Button, Dialog, DialogTrigger, Field, FormError, Query, Skeleton, useToast, type BadgeTone } from "../../ui";
import { Panel } from "../manager/scheduleParts";

const t = de.admin.integrations;

const sourceTone: Record<IntegrationSource, BadgeTone> = { settings: "success", env: "accent", log: "neutral", off: "neutral" };

type Key = "mail" | "discord";

// Integrations is /admin/integrationen: the mail server and the
// Discord webhooks, stored by the league instead of in the server's env file.
export default function Integrations() {
  const query = useIntegrations();
  return (
    <div className="flex flex-col gap-6">
      <p className="max-w-prose text-sm text-muted">{t.intro}</p>
      <Query query={query} loading={<Skeleton className="h-96" />}>
        {(data) => (
          <>
            {!data.secretKey && (
              <p role="note" className="max-w-3xl rounded-xl border border-warning bg-surface-2 px-3 py-2 text-sm">
                {t.noKey}
              </p>
            )}
            <MailPanel key={`mail-${data.mail.updatedAt ?? data.mail.source}`} mail={data.mail} />
            <DiscordPanel key={`discord-${data.discord.updatedAt ?? data.discord.source}`} discord={data.discord} canStore={data.secretKey} />
          </>
        )}
      </Query>
    </div>
  );
}

function Status({ source, updatedAt, error }: { source: IntegrationSource; updatedAt: string | null; error: string | null }) {
  return (
    <div className="flex flex-col gap-1">
      <p className="flex flex-wrap items-center gap-2 text-sm">
        <Badge tone={sourceTone[source]}>{t.source[source]}</Badge>
        {updatedAt && <span className="text-muted">{t.updated(formatDateTime(updatedAt) ?? "")}</span>}
      </p>
      {error && (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      )}
    </div>
  );
}

function Section({ title, aside, children }: { title: string; aside?: ReactNode; children: ReactNode }) {
  return (
    <div className="max-w-3xl">
      <Panel title={title} aside={aside}>
        <div className="flex flex-col gap-4">{children}</div>
      </Panel>
    </div>
  );
}

function Reset({ name, label }: { name: Key; label: string }) {
  const reset = useResetSetting();
  const toast = useToast();
  const [open, setOpen] = useState(false);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button variant="secondary">
          <RotateCcw />
          {t.reset}
        </Button>
      </DialogTrigger>
      <ConfirmDialog
        title={t.resetConfirm(label)}
        description={t.resetHint}
        action={t.reset}
        pending={reset.isPending}
        error={reset.error?.message}
        onConfirm={() =>
          reset.mutate(name, {
            onSuccess: () => {
              toast({ title: t.resetDone(label), tone: "success" });
              setOpen(false);
            },
          })
        }
      />
    </Dialog>
  );
}

// A secret field shows whether one is stored; left empty it keeps that one.
function secretHint(stored: boolean) {
  return stored ? `${t.stored}. ${t.keepHint}` : undefined;
}

const mailFields = ["host", "port", "user", "password", "from"];

function MailPanel({ mail }: { mail: MailSettings }) {
  const save = useSaveMail();
  const test = useTestMail();
  const toast = useToast();
  const stored = mail.source === "settings";
  const [form, setForm] = useState({ host: stored ? mail.host : "", port: stored ? mail.port : "587", user: stored ? mail.user : "", from: stored ? mail.from : "" });
  const [password, setPassword] = useState("");
  const set = (k: keyof typeof form) => (e: { target: { value: string } }) => setForm((f) => ({ ...f, [k]: e.target.value }));
  const err = save.error;
  const submit = () =>
    save.mutate({ ...form, ...(password !== "" ? { password } : {}) }, { onSuccess: () => toast({ title: t.saved, tone: "success" }) });
  const sendTest = () => test.mutate(undefined, { onSuccess: (r) => toast({ title: t.mail.testSent(r.to), tone: "success" }) });
  return (
    <Section title={t.mail.title}>
      <Status source={mail.source} updatedAt={mail.updatedAt} error={mail.error} />
      <p className="text-sm text-muted">{t.mail.intro}</p>
      {mail.source === "env" && (
        <p className="text-sm text-muted">
          {mail.host}:{mail.port} · {mail.from}
        </p>
      )}
      <form className="flex flex-col gap-3" onSubmit={onSubmit(submit)}>
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3 sm:grid-cols-[1fr_8rem]">
          <Field label={t.mail.host} required maxLength={253} autoComplete="off" value={form.host} error={fieldError(err, "host")} onChange={set("host")} />
          <Field label={t.mail.port} required inputMode="numeric" maxLength={5} value={form.port} error={fieldError(err, "port")} onChange={set("port")} />
        </div>
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3 sm:grid-cols-2">
          <Field label={t.mail.user} maxLength={200} autoComplete="off" value={form.user} error={fieldError(err, "user")} onChange={set("user")} />
          <Field
            label={t.mail.password}
            type="password"
            autoComplete="new-password"
            maxLength={500}
            value={password}
            hint={secretHint(stored && mail.hasPassword)}
            error={fieldError(err, "password")}
            onChange={(e) => setPassword(e.target.value)}
          />
        </div>
        <Field label={t.mail.from} required maxLength={200} value={form.from} hint={t.mail.fromHint} error={fieldError(err, "from")} onChange={set("from")} />
        <FormError>{formError(err, mailFields)}</FormError>
        <FormError>{test.error?.message}</FormError>
        <div className="flex flex-wrap justify-end gap-2">
          {stored && <Reset name="mail" label={t.mail.title} />}
          <Button type="button" variant="secondary" disabled={test.isPending} aria-busy={test.isPending || undefined} onClick={sendTest}>
            <Send />
            {t.mail.test}
          </Button>
          <Button type="submit" disabled={save.isPending} aria-busy={save.isPending || undefined}>
            {t.save}
          </Button>
        </div>
      </form>
    </Section>
  );
}

function DiscordPanel({ discord, canStore }: { discord: DiscordSettings; canStore: boolean }) {
  const save = useSaveDiscord();
  const toast = useToast();
  const [hooks, setHooks] = useState<Partial<Record<DiscordPurpose, string>>>({});
  const err = save.error;
  const submit = () =>
    save.mutate(
      { hooks: Object.fromEntries(Object.entries(hooks).filter(([, v]) => v !== "")) },
      { onSuccess: () => toast({ title: t.saved, tone: "success" }) },
    );
  const stored = discord.source === "settings";
  return (
    <Section title={t.discord.title}>
      <Status source={discord.source} updatedAt={discord.updatedAt} error={discord.error} />
      <p className="text-sm text-muted">{t.discord.intro}</p>
      {discord.env && <p className="text-sm text-muted">{t.discord.env}</p>}
      <form className="flex flex-col gap-3" onSubmit={onSubmit(submit)}>
        {discordPurposes.map((p) => (
          <HookRow
            key={p}
            purpose={p}
            stored={discord.hooks[p]}
            value={hooks[p] ?? ""}
            disabled={!canStore}
            error={fieldError(err, `hooks.${p}`)}
            onChange={(v) => setHooks((h) => ({ ...h, [p]: v }))}
          />
        ))}
        <FormError>{formError(err, discordPurposes.map((p) => `hooks.${p}`))}</FormError>
        <div className="flex flex-wrap justify-end gap-2">
          {stored && <Reset name="discord" label={t.discord.title} />}
          <Button type="submit" disabled={!canStore || save.isPending} aria-busy={save.isPending || undefined}>
            {t.save}
          </Button>
        </div>
      </form>
    </Section>
  );
}

function HookRow(props: {
  purpose: DiscordPurpose;
  stored: boolean;
  value: string;
  disabled: boolean;
  error?: string;
  onChange: (v: string) => void;
}) {
  const { purpose, stored, value, disabled, error, onChange } = props;
  const save = useSaveDiscord();
  const test = useTestDiscord();
  const toast = useToast();
  const label = t.discord.purposes[purpose];
  return (
    <div className="flex flex-col gap-2">
      <Field
        label={label}
        type="url"
        inputMode="url"
        autoComplete="off"
        maxLength={300}
        placeholder={t.discord.placeholder}
        disabled={disabled}
        value={value}
        hint={[purpose === "judges" && t.discord.judgesHint, secretHint(stored)].filter(Boolean).join(" ") || undefined}
        error={error}
        onChange={(e) => onChange(e.target.value)}
      />
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          size="sm"
          variant="secondary"
          disabled={test.isPending}
          aria-busy={test.isPending || undefined}
          aria-label={t.discord.test(label)}
          onClick={() => test.mutate(purpose, { onSuccess: () => toast({ title: t.discord.testSent, tone: "success" }) })}
        >
          <Send />
          {t.discord.testShort}
        </Button>
        {stored && (
          <Button
            type="button"
            size="sm"
            variant="secondary"
            disabled={save.isPending}
            aria-label={`${t.remove}: ${label}`}
            onClick={() => save.mutate({ hooks: { [purpose]: "" } }, { onSuccess: () => toast({ title: t.saved, tone: "success" }) })}
          >
            {t.remove}
          </Button>
        )}
      </div>
      {test.error && (
        <p role="alert" className="text-xs text-danger">
          {test.error.message}
        </p>
      )}
    </div>
  );
}
