import { useEffect, useState } from "react";
import { fieldError, formError } from "../../api/client";
import {
  useDeleteStreamerPhoto,
  useSaveStreamerProfile,
  useSetStreamerConsent,
  useStreamerMe,
  useUploadStreamerPhoto,
  type StreamerProfile,
} from "../../api/streamer";
import { onSubmit } from "../../features/AuthCard";
import { ConsentCard } from "../../features/ConsentCard";
import { de } from "../../i18n/de";
import { Badge, Button, Card, CardBody, CardHeader, CardTitle, Field, FormError, Query, Skeleton, useToast } from "../../ui";
import { useStreamerContext } from "./context";
import { PhotoForm, ProfileFields, profileFields, profileOf, sameProfile, trimmed, type ProfileForm as Form } from "./profileParts";

const t = de.streamer.profile;

// Profile is /streamer/profil: the public profile on /streamer-team, the
// Discord name for the league, the photo and the consent to publish them.
export default function Profile() {
  const { sel } = useStreamerContext();
  const query = useStreamerMe(sel);
  return (
    <Query query={query} loading={<Skeleton className="h-64" />}>
      {(profile) => (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-6 xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)] xl:items-start">
          <ProfileCard key={profile.slug} profile={profile} sel={sel} />
          <div className="flex flex-col gap-6">
            <StreamerConsentCard profile={profile} sel={sel} />
            <PhotoCard key={`${profile.slug}-photo`} profile={profile} sel={sel} />
          </div>
        </div>
      )}
    </Query>
  );
}

// The router here can't block navigation, so only leaving the site asks first;
// within the app the badge shows what isn't saved.
function useLeaveWarning(dirty: boolean) {
  useEffect(() => {
    if (!dirty) return;
    const warn = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty]);
}

function ProfileCard({ profile, sel }: { profile: StreamerProfile; sel: string }) {
  const save = useSaveStreamerProfile(sel);
  const toast = useToast();
  const [saved, setSaved] = useState({ form: profileOf(profile), discord: profile.discord });
  const [form, setForm] = useState<Form>(saved.form);
  const [discord, setDiscord] = useState(saved.discord);
  const dirty = !sameProfile(form, saved.form) || discord !== saved.discord;
  useLeaveWarning(dirty);
  const submit = () =>
    save.mutate(
      { ...trimmed(form), discord: discord.trim() },
      {
        onSuccess: (body) => {
          const next = { form: profileOf(body), discord: body.discord };
          setSaved(next);
          setForm(next.form);
          setDiscord(next.discord);
          toast({ title: t.saved, tone: "success" });
        },
      },
    );
  return (
    <Card>
      <CardHeader>
        <CardTitle>{profile.name}</CardTitle>
      </CardHeader>
      <CardBody>
        <form className="flex flex-col gap-4" onSubmit={onSubmit(submit)}>
          <p className="text-sm text-muted">{t.intro}</p>
          <ProfileFields form={form} onChange={setForm} error={save.error} hidden={profile.consent ? undefined : t.hidden} />
          <Field label={t.discord} maxLength={100} autoComplete="off" hint={t.discordHint} value={discord} error={fieldError(save.error, "discord")} onChange={(e) => setDiscord(e.target.value)} />
          <FormError>{formError(save.error, [...profileFields, "discord"])}</FormError>
          <div className="flex flex-wrap items-center justify-end gap-3">
            {dirty && <Badge tone="warning">{t.unsaved}</Badge>}
            <Button type="submit" disabled={save.isPending} aria-busy={save.isPending || undefined}>
              {t.save}
            </Button>
          </div>
        </form>
      </CardBody>
    </Card>
  );
}

function StreamerConsentCard({ profile, sel }: { profile: StreamerProfile; sel: string }) {
  const set = useSetStreamerConsent(sel);
  return (
    <ConsentCard
      intro={t.consentIntro}
      consent={profile.consent}
      missing={t.consentMissing}
      withdrawHint={t.consentWithdrawHint}
      canConsent={profile.canConsent}
      notOwner={t.consentNotOwner}
      onChange={(consent, onSuccess) => set.mutate(consent, { onSuccess })}
      pending={set.isPending}
      error={set.error?.message}
    />
  );
}

function PhotoCard({ profile, sel }: { profile: StreamerProfile; sel: string }) {
  const upload = useUploadStreamerPhoto(sel);
  const remove = useDeleteStreamerPhoto(sel);
  const [picked, setPicked] = useState(false);
  useLeaveWarning(picked);
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t.photoTitle}</CardTitle>
      </CardHeader>
      <CardBody>
        <PhotoForm
          slug={profile.slug}
          name={profile.name}
          photoUrl={profile.photoUrl}
          upload={(file, onSuccess) => upload.mutate(file, { onSuccess })}
          remove={(onSuccess) => remove.mutate(undefined, { onSuccess })}
          uploading={upload.isPending}
          removing={remove.isPending}
          uploadError={upload.error?.message}
          removeError={remove.error?.message}
          onPending={setPicked}
          hidden={profile.consent ? undefined : t.hidden}
        />
      </CardBody>
    </Card>
  );
}
