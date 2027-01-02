import { useState } from "react";
import { Link } from "react-router";
import { useLinkToken } from "../api/auth";
import { ApiError, fieldError, formError } from "../api/client";
import { useApply, useRecruitLink, type RecruitKind } from "../api/recruit";
import { onSubmit } from "../features/AuthCard";
import { TextArea } from "../features/TextArea";
import { de } from "../i18n/de";
import { useTitle } from "../lib/useTitle";
import { Button, Card, CardBody, EmptyState, Field, FormError, Query, Skeleton } from "../ui";

const t = de.recruit;

// Recruit is /r#<token>: an admin's recruit link, where someone applies to
// judge or stream for the league. A judge candidate goes on to the judge test.
export default function Recruit() {
  const token = useLinkToken();
  const query = useRecruitLink(token);
  useTitle(query.data ? t.titles[query.data.kind] : t.invalidTitle);
  if (token === "" || (query.error instanceof ApiError && query.error.status === 404)) {
    return (
      <EmptyState title={t.invalidTitle} titleAs="h1">
        <p>{t.invalidHint}</p>
      </EmptyState>
    );
  }
  return (
    <div className="mx-auto flex w-full max-w-2xl flex-col gap-6">
      <Query query={query} loading={<Skeleton className="h-64" />}>
        {(link) => (
          <>
            <header className="flex flex-col gap-2">
              <h1 className="text-3xl">{t.titles[link.kind]}</h1>
              <p className="text-muted">{t.intros[link.kind]}</p>
            </header>
            <ApplyForm token={token} kind={link.kind} />
          </>
        )}
      </Query>
    </div>
  );
}

const fields = ["name", "email", "discordUsername", "streamUrl", "message"];

function ApplyForm({ token, kind }: { token: string; kind: RecruitKind }) {
  const apply = useApply(kind);
  const [form, setForm] = useState({ name: "", email: "", discordUsername: "", streamUrl: "", message: "", website: "" });
  const set = (key: keyof typeof form) => (e: { target: { value: string } }) => setForm((f) => ({ ...f, [key]: e.target.value }));
  const err = apply.error;
  if (apply.data) {
    const test = apply.data.testToken;
    return (
      <Card role="status">
        <CardBody className="flex flex-col items-start gap-3">
          <h2 className="text-xl">{t.sentTitle}</h2>
          <p>{t.sentBody}</p>
          {test && (
            <>
              <h3 className="text-lg">{t.testTitle}</h3>
              <p className="text-sm text-muted">{t.testBody}</p>
              <Button asChild>
                <Link to={`/judge-test#${test}`}>{t.toTest}</Link>
              </Button>
            </>
          )}
        </CardBody>
      </Card>
    );
  }
  return (
    <Card>
      <CardBody>
        <form className="relative flex flex-col gap-4" noValidate onSubmit={onSubmit(() => apply.mutate({ token, ...form }))}>
          <Field label={t.nameLabel} autoComplete="nickname" required maxLength={80} value={form.name} error={fieldError(err, "name")} onChange={set("name")} />
          <Field label={t.emailLabel} type="email" autoComplete="email" required hint={t.emailHint} value={form.email} error={fieldError(err, "email")} onChange={set("email")} />
          <Field
            label={t.discordLabel}
            required
            maxLength={40}
            autoComplete="off"
            hint={t.discordHint}
            value={form.discordUsername}
            error={fieldError(err, "discordUsername")}
            onChange={set("discordUsername")}
          />
          {kind === "streamer" && (
            <Field label={t.streamLabel} type="url" inputMode="url" maxLength={300} placeholder="https://" value={form.streamUrl} error={fieldError(err, "streamUrl")} onChange={set("streamUrl")} />
          )}
          <TextArea label={t.messageLabel} rows={4} maxLength={2000} value={form.message} error={fieldError(err, "message")} onChange={set("message")} />
          <div aria-hidden className="absolute -left-[9999px] size-px overflow-hidden">
            <label>
              {t.honeypot}
              <input type="text" name="website" tabIndex={-1} autoComplete="off" value={form.website} onChange={set("website")} />
            </label>
          </div>
          <p className="text-sm text-muted">
            {t.privacy[kind]} <Link to="/datenschutz" className="underline">{t.privacyLink}</Link>.
          </p>
          <FormError>{formError(err, fields)}</FormError>
          <div>
            <Button type="submit" disabled={apply.isPending} aria-busy={apply.isPending || undefined}>
              {apply.isPending ? t.sending : t.send}
            </Button>
          </div>
        </form>
      </CardBody>
    </Card>
  );
}
