import { Download, Plus } from "lucide-react";
import { useState } from "react";
import { Link, useSearchParams } from "react-router";
import {
  useAdminStreamers,
  useAdminStreams,
  useAdminTwitch,
  useAssignStream,
  useCreateStreamer,
  useDeletePayout,
  useDeleteStreamer,
  useDeleteStreamerPhotoAdmin,
  useDisconnectTwitch,
  useLinkStreamer,
  useRecordPayout,
  useSetCallDone,
  useSetStreamRate,
  useUnlinkStreamer,
  useUpdateStreamer,
  useUploadStreamerPhotoAdmin,
  type AccountStatus,
  type AdminStream,
  type AdminStreamer,
  type AdminStreamers,
  type TwitchChannel,
} from "../../api/adminStreamers";
import { fieldError, formError } from "../../api/client";
import { useTwitchResult } from "../../lib/useTwitchResult";
import { useStreamerMe, type Channel, type StreamerProfile } from "../../api/streamer";
import { AdminTable, DangerItem, RowMenu } from "../../features/admin/AdminTable";
import { ConfirmDialog } from "../../features/admin/ConfirmDialog";
import { DialogSwitch, useDialog } from "../../features/admin/useDialog";
import { onSubmit } from "../../features/AuthCard";
import { de } from "../../i18n/de";
import { formatDateTime } from "../../lib/format";
import { euroInput, formatEuro, parseEuro } from "../../lib/money";
import {
  Badge,
  Button,
  Card,
  CardBody,
  CardHeader,
  CardTitle,
  Dialog,
  DialogCancel,
  DialogContent,
  DialogTrigger,
  DropdownMenuItem,
  DropdownMenuSeparator,
  EmptyState,
  Field,
  FormError,
  Query,
  Select,
  Skeleton,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
  TD,
  TH,
  TR,
  useToast,
  type BadgeTone,
} from "../../ui";
import { matchMeta, pairing } from "../judge/parts";
import { PhotoForm, ProfileFields, profileFields, profileOf, sameProfile, trimmed, type ProfileForm } from "../streamer/profileParts";
import { channels } from "../streamer/streamParts";

const t = de.admin.streamers;
const tw = de.admin.twitch;
const ts = de.admin.streams;
const common = de.admin;

const statusTone: Record<AccountStatus, BadgeTone> = { active: "success", pending: "warning", disabled: "danger" };

type Dialogs = {
  create: void;
  edit: AdminStreamer;
  link: AdminStreamer;
  unlink: AdminStreamer;
  photo: AdminStreamer;
  payout: AdminStreamer;
  payoutDelete: AdminStreamer;
  remove: AdminStreamer;
};

type View = "profiles" | "streams";

// Streamers is /admin/streamer: the streamer profiles with their account,
// onboarding, streams and pay; the season's rate; the league's Twitch
// channels; and, in ?ansicht=streams, the season's streams.
export default function Streamers() {
  const [params, setParams] = useSearchParams();
  const view: View = params.get("ansicht") === "streams" ? "streams" : "profiles";
  useTwitchResult(tw);
  const setView = (v: string) => {
    const next = new URLSearchParams(params);
    if (v === "streams") next.set("ansicht", v);
    else next.delete("ansicht");
    setParams(next, { replace: true });
  };
  return (
    <div className="flex flex-col gap-4">
      <p className="max-w-prose text-sm text-muted">{t.intro}</p>
      <Tabs value={view} onValueChange={setView}>
        <TabsList aria-label={t.tabsLabel} className="w-full sm:w-auto">
          <TabsTrigger value="profiles" className="flex-1">
            {t.tabs.profiles}
          </TabsTrigger>
          <TabsTrigger value="streams" className="flex-1">
            {t.tabs.streams}
          </TabsTrigger>
        </TabsList>
        <TabsContent value="profiles">
          <Profiles />
        </TabsContent>
        <TabsContent value="streams">
          <Streams />
        </TabsContent>
      </Tabs>
    </div>
  );
}

function Profiles() {
  const query = useAdminStreamers();
  const dialog = useDialog<Dialogs>();
  const call = useSetCallDone();
  const toast = useToast();
  const toggleCall = (s: AdminStreamer) =>
    call.mutate(
      { id: s.id, done: !s.callDone },
      {
        onSuccess: () => toast({ title: s.callDone ? t.callUnmarked : t.callMarked, tone: "success" }),
        onError: (err) => toast({ title: err.message, tone: "danger" }),
      },
    );
  return (
    <div className="flex flex-col gap-4">
      <Query query={query} loading={<Skeleton className="h-64" />}>
        {(data) => (
          <>
            <div className="grid grid-cols-[minmax(0,1fr)] gap-4 lg:grid-cols-2 lg:items-start">
              {data.paid && <RateCard key={data.season?.rateCents ?? "none"} season={data.season} />}
              <TwitchCard />
            </div>
            <div className="flex justify-end">
              <Button onClick={() => dialog.open("create")}>
                <Plus />
                {t.add}
              </Button>
            </div>
            {data.streamers.length === 0 ? (
              <EmptyState title={t.empty} />
            ) : (
              <StreamerTable data={data} onOpen={(kind, s) => dialog.open(kind, s)} onCall={toggleCall} />
            )}
          </>
        )}
      </Query>
      <DialogSwitch
        dialog={dialog}
        views={{
          create: () => <CreateDialog onDone={dialog.close} />,
          edit: (s) => <EditDialog streamer={s} onDone={dialog.close} />,
          link: (s) => <LinkDialog streamer={s} onDone={dialog.close} />,
          unlink: (s) => <UnlinkDialog streamer={s} onDone={dialog.close} />,
          photo: (s) => <PhotoDialog streamer={s} />,
          payout: (s) => <PayoutDialog streamer={s} season={query.data?.season?.name ?? ""} onDone={dialog.close} />,
          payoutDelete: (s) => <PayoutDeleteDialog streamer={s} onDone={dialog.close} />,
          remove: (s) => <DeleteDialog streamer={s} onDone={dialog.close} />,
        }}
      />
    </div>
  );
}

type RowDialog = Exclude<keyof Dialogs, "create">;

function StreamerTable({ data, onOpen, onCall }: { data: AdminStreamers; onOpen: (kind: RowDialog, s: AdminStreamer) => void; onCall: (s: AdminStreamer) => void }) {
  return (
    <AdminTable
      head={
        <>
          <TH align="left">{t.streamerCol}</TH>
          <TH align="left" className="max-md:hidden">
            {t.onboardingCol}
          </TH>
          <TH align="left" className="max-sm:hidden">
            {t.streamsCol}
          </TH>
          {data.paid && (
            <TH align="left" className="max-lg:hidden">
              {t.moneyCol}
            </TH>
          )}
        </>
      }
    >
      <tbody>
        {data.streamers.map((s) => (
          <TR key={s.id}>
            <TD align="left" wrap>
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-medium break-words">{s.name}</span>
                <Badge tone={s.public ? "success" : "neutral"}>{s.public ? t.public : t.hidden}</Badge>
              </div>
              {s.account ? (
                <div className="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-muted">
                  <span className="break-all">{s.account.email}</span>
                  <Badge tone={statusTone[s.account.status]}>{t.status[s.account.status]}</Badge>
                </div>
              ) : (
                <div className="mt-0.5 text-xs text-muted">{t.noAccount}</div>
              )}
            </TD>
            <TD align="left" wrap className="text-sm max-md:hidden">
              <div className="tabular-nums">{t.onboarding(s.onboarding.done, s.onboarding.total)}</div>
              <div className="text-xs text-muted">{s.callDone ? t.callDone : t.callOpen}</div>
            </TD>
            <TD align="left" wrap className="text-sm max-sm:hidden">
              <div className="tabular-nums">{t.upcoming(s.upcoming)}</div>
              <div className="text-xs text-muted tabular-nums">{t.streams(s.streams)}</div>
              {data.paid && s.statsMissing > 0 && (
                <Badge tone="warning" className="mt-1">
                  {t.statsMissing(s.statsMissing)}
                </Badge>
              )}
            </TD>
            {data.paid && (
              <TD align="left" wrap className="text-sm max-lg:hidden">
                <div className="tabular-nums">{t.due(formatEuro(s.dueCents))}</div>
                <div className="text-xs text-muted tabular-nums">{t.paid(formatEuro(s.paidCents))}</div>
              </TD>
            )}
            <TD>
              <RowMenu label={common.actionsFor(s.name)}>
                <DropdownMenuItem asChild>
                  <Link to={`/streamer?streamer=${encodeURIComponent(s.slug)}`}>{t.toDashboard}</Link>
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={() => onOpen("edit", s)}>{t.edit}</DropdownMenuItem>
                <DropdownMenuItem onSelect={() => onOpen("photo", s)}>{t.photo}</DropdownMenuItem>
                {s.account ? (
                  <DropdownMenuItem onSelect={() => onOpen("unlink", s)}>{t.unlink}</DropdownMenuItem>
                ) : (
                  <DropdownMenuItem onSelect={() => onOpen("link", s)}>{t.link}</DropdownMenuItem>
                )}
                <DropdownMenuItem onSelect={() => onCall(s)}>{s.callDone ? t.unmarkCall : t.markCall}</DropdownMenuItem>
                <DropdownMenuSeparator />
                {data.paid && (
                  <DropdownMenuItem disabled={data.season === null} onSelect={() => onOpen("payout", s)}>
                    {t.payout}
                  </DropdownMenuItem>
                )}
                {s.paidAt && <DropdownMenuItem onSelect={() => onOpen("payoutDelete", s)}>{t.payoutDelete}</DropdownMenuItem>}
                {(data.paid || s.paidAt) && <DropdownMenuSeparator />}
                <DangerItem blocked={s.upcoming + s.streams > 0 ? t.deleteBlocked : undefined} onSelect={() => onOpen("remove", s)}>
                  {t.delete}
                </DangerItem>
              </RowMenu>
            </TD>
          </TR>
        ))}
      </tbody>
    </AdminTable>
  );
}

function RateCard({ season }: { season: AdminStreamers["season"] }) {
  const save = useSetStreamRate();
  const toast = useToast();
  const [text, setText] = useState(season ? euroInput(season.rateCents) : "");
  const [invalid, setInvalid] = useState(false);
  const submit = () => {
    const cents = parseEuro(text);
    setInvalid(cents === null);
    if (cents !== null) save.mutate(cents, { onSuccess: () => toast({ title: t.rateSaved, tone: "success" }) });
  };
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t.rateTitle}</CardTitle>
      </CardHeader>
      <CardBody>
        {!season ? (
          <p className="text-sm text-muted">{t.noSeason}</p>
        ) : (
          <form className="flex flex-col gap-3" onSubmit={onSubmit(submit)}>
            <p className="text-sm text-muted">{t.rateIntro(season.name)}</p>
            <div className="flex flex-wrap items-end gap-3">
              <Field
                label={t.rateLabel}
                inputMode="decimal"
                required
                className="w-full sm:w-40"
                value={text}
                error={invalid ? t.rateInvalid : fieldError(save.error, "rateCents")}
                onChange={(e) => setText(e.target.value)}
              />
              <Button type="submit" variant="secondary" disabled={save.isPending} className={invalid || save.error ? "sm:mb-5" : undefined}>
                {t.rateSave}
              </Button>
            </div>
            <FormError>{formError(save.error, ["rateCents"])}</FormError>
          </form>
        )}
      </CardBody>
    </Card>
  );
}

function TwitchCard() {
  const query = useAdminTwitch();
  return (
    <Card>
      <CardHeader>
        <CardTitle>{tw.title}</CardTitle>
      </CardHeader>
      <CardBody>
        <Query query={query} loading={<Skeleton className="h-24" />}>
          {(data) =>
            !data.enabled ? (
              <p className="text-sm text-muted">{tw.off}</p>
            ) : (
              <div className="flex flex-col gap-3">
                <p className="text-sm text-muted">{tw.intro}</p>
                <ul className="flex flex-col divide-y divide-border">
                  {data.channels.map((c) => {
                    const name = tw.channel[c.channel];
                    return (
                      <li key={c.channel} className="flex flex-wrap items-center gap-3 py-2">
                        <div className="min-w-0 flex-1 basis-40">
                          <p className="font-medium">{name}</p>
                          <p className="text-xs break-words text-muted">
                            {c.login ? tw.connectedAs(c.login, formatDateTime(c.connectedAt ?? "") ?? "") : tw.notConnected}
                          </p>
                        </div>
                        <div className="flex flex-wrap gap-2">
                          <Button size="sm" variant={c.login ? "secondary" : "primary"} asChild>
                            <a href={`/api/admin/twitch/connect/${c.channel}`} aria-label={tw.connectLabel(name)}>
                              {c.login ? tw.reconnect : tw.connect}
                            </a>
                          </Button>
                          {c.login && <Disconnect channel={c.channel} name={name} />}
                        </div>
                      </li>
                    );
                  })}
                </ul>
              </div>
            )
          }
        </Query>
      </CardBody>
    </Card>
  );
}

function Disconnect({ channel, name }: { channel: TwitchChannel["channel"]; name: string }) {
  const disconnect = useDisconnectTwitch();
  const toast = useToast();
  const [open, setOpen] = useState(false);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button size="sm" variant="ghost" aria-label={tw.disconnectLabel(name)}>
          {tw.disconnect}
        </Button>
      </DialogTrigger>
      {open && (
        <ConfirmDialog
          title={tw.disconnectConfirm(name)}
          description={tw.disconnectHint}
          action={tw.disconnect}
          pending={disconnect.isPending}
          error={disconnect.error?.message}
          onConfirm={() =>
            disconnect.mutate(channel, {
              onSuccess: () => {
                toast({ title: tw.disconnected, tone: "success" });
                setOpen(false);
              },
            })
          }
        />
      )}
    </Dialog>
  );
}

const createFields = ["name", "email"];

function CreateDialog({ onDone }: { onDone: () => void }) {
  const create = useCreateStreamer();
  const toast = useToast();
  const [form, setForm] = useState({ name: "", email: "" });
  const dirty = form.name !== "" || form.email !== "";
  const err = create.error;
  const submit = () => {
    const email = form.email.trim();
    create.mutate(
      { name: form.name.trim(), ...(email ? { email } : {}) },
      {
        onSuccess: () => {
          toast({ title: t.created, tone: "success" });
          onDone();
        },
      },
    );
  };
  return (
    <DialogContent title={t.createTitle} description={t.createIntro} dirty={dirty}>
      <form className="flex flex-col gap-4" onSubmit={onSubmit(submit)}>
        <Field label={t.nameLabel} required maxLength={100} autoComplete="off" value={form.name} error={fieldError(err, "name")} onChange={(e) => setForm((f) => ({ ...f, name: e.target.value }))} />
        <Field
          label={t.emailLabel}
          type="email"
          autoComplete="off"
          hint={t.emailHint}
          value={form.email}
          error={fieldError(err, "email")}
          onChange={(e) => setForm((f) => ({ ...f, email: e.target.value }))}
        />
        <FormError>{formError(err, createFields)}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{common.cancel}</DialogCancel>
          <Button type="submit" disabled={create.isPending} aria-busy={create.isPending || undefined}>
            {common.create}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}

function EditDialog({ streamer, onDone }: { streamer: AdminStreamer; onDone: () => void }) {
  const profile = useStreamerMe(streamer.slug);
  const [dirty, setDirty] = useState(false);
  return (
    <DialogContent title={t.editTitle(streamer.name)} dirty={dirty} className="max-h-[calc(100dvh-2rem)] max-w-2xl overflow-y-auto">
      <Query query={profile} loading={<Skeleton className="h-64" />}>
        {(p) => <EditForm streamer={streamer} profile={p} onDirty={setDirty} onDone={onDone} />}
      </Query>
    </DialogContent>
  );
}

function EditForm({ streamer, profile, onDirty, onDone }: { streamer: AdminStreamer; profile: StreamerProfile; onDirty: (d: boolean) => void; onDone: () => void }) {
  const update = useUpdateStreamer();
  const toast = useToast();
  const [initial] = useState(() => profileOf(profile));
  const [form, setForm] = useState<ProfileForm>(initial);
  const change = (next: ProfileForm) => {
    setForm(next);
    onDirty(!sameProfile(next, initial));
  };
  const submit = () =>
    update.mutate(
      { id: streamer.id, ...trimmed(form) },
      {
        onSuccess: () => {
          toast({ title: t.saved, tone: "success" });
          onDone();
        },
      },
    );
  return (
    <form className="flex flex-col gap-4" onSubmit={onSubmit(submit)}>
      <ProfileFields form={form} onChange={change} error={update.error} />
      <FormError>{formError(update.error, profileFields)}</FormError>
      <div className="flex justify-end gap-2">
        <DialogCancel>{common.cancel}</DialogCancel>
        <Button type="submit" disabled={update.isPending} aria-busy={update.isPending || undefined}>
          {common.save}
        </Button>
      </div>
    </form>
  );
}

function LinkDialog({ streamer, onDone }: { streamer: AdminStreamer; onDone: () => void }) {
  const link = useLinkStreamer();
  const toast = useToast();
  const [email, setEmail] = useState("");
  const submit = () =>
    link.mutate(
      { id: streamer.id, email: email.trim() },
      {
        onSuccess: () => {
          toast({ title: t.linked, tone: "success" });
          onDone();
        },
      },
    );
  return (
    <DialogContent title={t.linkTitle(streamer.name)} description={t.linkIntro} dirty={email !== ""}>
      <form className="flex flex-col gap-4" onSubmit={onSubmit(submit)}>
        <Field label={de.auth.email} type="email" required autoComplete="off" value={email} error={fieldError(link.error, "email")} onChange={(e) => setEmail(e.target.value)} />
        <FormError>{formError(link.error, ["email"])}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{common.cancel}</DialogCancel>
          <Button type="submit" disabled={link.isPending} aria-busy={link.isPending || undefined}>
            {t.link}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}

function UnlinkDialog({ streamer, onDone }: { streamer: AdminStreamer; onDone: () => void }) {
  const unlink = useUnlinkStreamer();
  const toast = useToast();
  return (
    <ConfirmDialog
      title={t.unlinkConfirm(streamer.name)}
      description={t.unlinkHint}
      action={t.unlink}
      pending={unlink.isPending}
      error={unlink.error?.message}
      onConfirm={() =>
        unlink.mutate(streamer.id, {
          onSuccess: () => {
            toast({ title: t.unlinked, tone: "success" });
            onDone();
          },
        })
      }
    />
  );
}

function PhotoDialog({ streamer }: { streamer: AdminStreamer }) {
  const profile = useStreamerMe(streamer.slug);
  const upload = useUploadStreamerPhotoAdmin();
  const remove = useDeleteStreamerPhotoAdmin();
  const [picked, setPicked] = useState(false);
  return (
    <DialogContent title={t.photoTitle(streamer.name)} dirty={picked}>
      <Query query={profile} loading={<Skeleton className="h-40" />}>
        {(p) => (
          <PhotoForm
            slug={streamer.slug}
            name={streamer.name}
            photoUrl={p.photoUrl}
            upload={(file, onSuccess) => upload.mutate({ id: streamer.id, file }, { onSuccess })}
            remove={(onSuccess) => remove.mutate(streamer.id, { onSuccess })}
            uploading={upload.isPending}
            removing={remove.isPending}
            uploadError={upload.error?.message}
            removeError={remove.error?.message}
            onPending={setPicked}
          />
        )}
      </Query>
    </DialogContent>
  );
}

function PayoutDialog({ streamer, season, onDone }: { streamer: AdminStreamer; season: string; onDone: () => void }) {
  const record = useRecordPayout();
  const toast = useToast();
  const initial = { amount: euroInput(streamer.paidAt ? streamer.paidCents : streamer.dueCents), note: "" };
  const [form, setForm] = useState(initial);
  const [invalid, setInvalid] = useState(false);
  const dirty = form.amount !== initial.amount || form.note !== initial.note;
  const submit = () => {
    const cents = parseEuro(form.amount);
    setInvalid(cents === null);
    if (cents === null) return;
    const note = form.note.trim();
    record.mutate(
      { id: streamer.id, paidCents: cents, ...(note ? { note } : {}) },
      {
        onSuccess: () => {
          toast({ title: t.payoutSaved, tone: "success" });
          onDone();
        },
      },
    );
  };
  return (
    <DialogContent title={t.payoutTitle(streamer.name)} description={t.payoutIntro(season, formatEuro(streamer.dueCents), formatEuro(streamer.paidCents))} dirty={dirty}>
      <form className="flex flex-col gap-4" onSubmit={onSubmit(submit)}>
        <Field
          label={t.payoutLabel}
          inputMode="decimal"
          required
          value={form.amount}
          error={invalid ? t.rateInvalid : fieldError(record.error, "paidCents")}
          onChange={(e) => setForm((f) => ({ ...f, amount: e.target.value }))}
        />
        <Field label={t.payoutNote} maxLength={200} hint={t.payoutNoteHint} value={form.note} error={fieldError(record.error, "note")} onChange={(e) => setForm((f) => ({ ...f, note: e.target.value }))} />
        <FormError>{formError(record.error, ["paidCents", "note"])}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{common.cancel}</DialogCancel>
          <Button type="submit" disabled={record.isPending} aria-busy={record.isPending || undefined}>
            {t.payout}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}

function PayoutDeleteDialog({ streamer, onDone }: { streamer: AdminStreamer; onDone: () => void }) {
  const remove = useDeletePayout();
  const toast = useToast();
  return (
    <ConfirmDialog
      title={t.payoutDeleteConfirm(streamer.name)}
      description={t.payoutDeleteHint}
      action={t.payoutDelete}
      pending={remove.isPending}
      error={remove.error?.message}
      onConfirm={() =>
        remove.mutate(streamer.id, {
          onSuccess: () => {
            toast({ title: t.payoutDeleted, tone: "success" });
            onDone();
          },
        })
      }
    />
  );
}

function DeleteDialog({ streamer, onDone }: { streamer: AdminStreamer; onDone: () => void }) {
  const remove = useDeleteStreamer();
  const toast = useToast();
  return (
    <ConfirmDialog
      title={t.deleteConfirm(streamer.name)}
      description={streamer.account ? t.deleteLinkedHint : t.deleteHint}
      action={t.delete}
      typed={streamer.account ? { label: t.deleteTyped, value: streamer.name } : undefined}
      pending={remove.isPending}
      error={remove.error?.message}
      onConfirm={() =>
        remove.mutate(streamer.id, {
          onSuccess: () => {
            toast({ title: t.deleted, tone: "success" });
            onDone();
          },
        })
      }
    />
  );
}

function Streams() {
  const query = useAdminStreams();
  const dialog = useDialog<{ assign: { stream: AdminStream; streamers: { id: number; name: string }[] } }>();
  const withStats = !query.data?.streams.some((s) => s.format === "dach2027");
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="max-w-prose text-sm text-muted">{ts.intro}</p>
        {withStats && (
          <Button variant="secondary" asChild>
            <a href="/api/admin/streams.csv" download>
              <Download />
              {ts.csv}
            </a>
          </Button>
        )}
      </div>
      <Query query={query} loading={<Skeleton className="h-64" />}>
        {(data) =>
          data.streams.length === 0 ? (
            <EmptyState title={ts.empty} />
          ) : (
            <AdminTable
              head={
                <>
                  <TH align="left">{ts.matchCol}</TH>
                  <TH align="left">{ts.streamerCol}</TH>
                  <TH align="left" className="max-sm:hidden">
                    {ts.channelCol}
                  </TH>
                  {withStats && (
                    <TH align="left" className="max-md:hidden">
                      {ts.statsCol}
                    </TH>
                  )}
                </>
              }
            >
              <tbody>
                {data.streams.map((s) => (
                  <TR key={s.matchId}>
                    <TD align="left" wrap>
                      <div className="font-medium break-words">{pairing(s)}</div>
                      <div className="text-xs text-muted tabular-nums">{matchMeta(s)}</div>
                    </TD>
                    <TD align="left" wrap className="text-sm">
                      <div>{s.streamer.name}</div>
                      {s.coStreamer && <div className="text-xs break-words text-muted">{de.streamer.overview.coStreamer(s.coStreamer)}</div>}
                    </TD>
                    <TD align="left" className="text-sm max-sm:hidden">
                      {s.channel ? de.streamer.channels[s.channel] : ts.noChannel}
                    </TD>
                    {withStats && (
                      <TD align="left" wrap className="text-sm max-md:hidden">
                        {s.stats ? (
                          <>
                            <div className="tabular-nums">{ts.peak(s.stats.peakViewers)}</div>
                            <div className="text-xs text-muted tabular-nums">{ts.viewers(s.stats.uniqueViewers)}</div>
                          </>
                        ) : (
                          s.format !== "dach2027" && <Badge tone="warning">{ts.statsMissing}</Badge>
                        )}
                      </TD>
                    )}
                    <TD>
                      <Button size="sm" variant="secondary" aria-label={ts.assignLabel(pairing(s))} onClick={() => dialog.open("assign", { stream: s, streamers: data.streamers })}>
                        {ts.assign}
                      </Button>
                    </TD>
                  </TR>
                ))}
              </tbody>
            </AdminTable>
          )
        }
      </Query>
      <DialogSwitch dialog={dialog} views={{ assign: ({ stream, streamers }) => <AssignDialog stream={stream} streamers={streamers} onDone={dialog.close} /> }} />
    </div>
  );
}

const NOBODY = "none";

function AssignDialog({ stream, streamers, onDone }: { stream: AdminStream; streamers: { id: number; name: string }[]; onDone: () => void }) {
  const assign = useAssignStream();
  const toast = useToast();
  const ownOnly = stream.format === "dach2027";
  const initial = { streamer: String(stream.streamer.id), channel: ownOnly ? "own" : (stream.channel ?? NOBODY), coStreamer: stream.coStreamer ?? "" };
  const [form, setForm] = useState(initial);
  const dirty = form.streamer !== initial.streamer || form.channel !== initial.channel || form.coStreamer !== initial.coStreamer;
  const err = assign.error;
  const removing = form.streamer === NOBODY;
  const submit = () =>
    assign.mutate(
      {
        matchId: stream.matchId,
        streamerId: removing ? null : Number(form.streamer),
        channel: form.channel === NOBODY ? null : (form.channel as Channel),
        coStreamer: form.coStreamer.trim(),
      },
      {
        onSuccess: () => {
          toast({ title: removing ? ts.unassigned : ts.assigned, tone: "success" });
          onDone();
        },
      },
    );
  const list = streamers.some((s) => s.id === stream.streamer.id) ? streamers : [...streamers, stream.streamer];
  return (
    <DialogContent title={ts.assignTitle} description={pairing(stream)} dirty={dirty}>
      <form className="flex flex-col gap-4" onSubmit={onSubmit(submit)}>
        <div className="grid grid-cols-[minmax(0,1fr)] gap-4 sm:grid-cols-2">
          <div className="flex flex-col gap-1">
            <Select
              label={ts.streamerLabel}
              value={form.streamer}
              onValueChange={(v) => setForm((f) => ({ ...f, streamer: v }))}
              className="w-full"
              options={[{ value: NOBODY, label: ts.nobody }, ...list.map((s) => ({ value: String(s.id), label: s.name }))]}
            />
            <FieldMessage message={fieldError(err, "streamerId")} />
          </div>
          {!ownOnly && (
            <div className="flex flex-col gap-1">
              <Select
                label={ts.channelLabel}
                value={form.channel}
                disabled={removing}
                onValueChange={(v) => setForm((f) => ({ ...f, channel: v }))}
                className="w-full"
                options={[{ value: NOBODY, label: ts.noChannel }, ...channels.map((c) => ({ value: c, label: de.streamer.channels[c] }))]}
              />
              <FieldMessage message={fieldError(err, "channel")} />
            </div>
          )}
        </div>
        <Field
          label={ts.coStreamerLabel}
          maxLength={100}
          disabled={removing}
          value={form.coStreamer}
          error={fieldError(err, "coStreamer")}
          onChange={(e) => setForm((f) => ({ ...f, coStreamer: e.target.value }))}
        />
        {removing && <p className="text-sm text-muted">{ts.unassignHint}</p>}
        <FormError>{formError(err, ownOnly ? ["streamerId", "coStreamer"] : ["streamerId", "channel", "coStreamer"])}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{common.cancel}</DialogCancel>
          <Button type="submit" variant={removing ? "danger" : "primary"} disabled={assign.isPending} aria-busy={assign.isPending || undefined}>
            {common.save}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}

function FieldMessage({ message }: { message?: string }) {
  if (!message) return null;
  return (
    <p role="alert" className="text-xs text-danger">
      {message}
    </p>
  );
}
