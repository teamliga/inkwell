import { Info, Plus, UserPlus } from "lucide-react";
import { useMemo, useState } from "react";
import { fieldError, formError } from "../../api/client";
import {
  useDachCandidates,
  useDachCountry,
  useDachCreatePlayer,
  useDachDeletePhoto,
  useDachJoin,
  useDachLeave,
  useDachPhotoConsent,
  useDachRoster,
  useDachUploadPhoto,
  type DachCandidate,
  type DachCountry,
  type DachMember,
  type DachRoster as Roster,
} from "../../api/managerDachRoster";
import { minCandidateQuery } from "../../api/managerRoster";
import { AdminTable, DangerItem, RowMenu } from "../../features/admin/AdminTable";
import { ConfirmDialog } from "../../features/admin/ConfirmDialog";
import { DialogSwitch, useDialog, type DialogControl } from "../../features/admin/useDialog";
import { onSubmit } from "../../features/AuthCard";
import { PlayerLink } from "../../features/NameLink";
import { PlayerPhotoDialog } from "../../features/PlayerPhotoDialog";
import { de } from "../../i18n/de";
import { formatDay } from "../../lib/format";
import { Badge, Button, Card, CardBody, Combobox, DialogCancel, DialogContent, DropdownMenuItem, DropdownMenuSeparator, EmptyState, Field, FormError, Query, Select, Skeleton, TD, TH, TR, useToast, type BadgeTone } from "../../ui";
import { DachDeputies } from "./DachDeputies";

const t = de.manager.dachRoster;

const countries: DachCountry[] = ["DE", "AT", "CH"];

type Dialogs = { join: void; create: void; leave: number; photo: number };

// DachRoster is /manager/kader in a season played under the 2027 concept
// (§§2, 9): dated memberships, the 13+ attestation and two additions.
export function DachRoster({ slug }: { slug: string }) {
  const query = useDachRoster(slug);
  const dialog = useDialog<Dialogs>();
  return (
    <Query query={query} loading={<Skeleton className="h-64" />}>
      {(data) => (
        <div className="flex flex-col gap-4">
          <Head data={data} />
          <Issues data={data} />
          <Provisional />
          <CountryPicker slug={slug} data={data} />
          {data.canEdit ? (
            <div className="flex flex-wrap gap-2">
              <Button onClick={() => dialog.open("join")}>
                <UserPlus />
                {t.add}
              </Button>
              <Button variant="secondary" onClick={() => dialog.open("create")}>
                <Plus />
                {t.create}
              </Button>
            </div>
          ) : (
            <p className="text-sm text-muted">{t.readOnly}</p>
          )}
          {data.active.length === 0 ? <EmptyState title={t.empty} /> : <Members data={data} dialog={dialog} />}
          {data.former.length > 0 && <Former data={data} />}
          <DachDeputies slug={slug} />
          <DialogSwitch
            dialog={dialog}
            views={{
              join: () => <JoinDialog slug={slug} data={data} onDone={dialog.close} />,
              create: () => <CreateDialog slug={slug} data={data} onDone={dialog.close} />,
              leave: (id) => {
                const m = data.active.find((x) => x.id === id);
                return m && <LeaveDialog slug={slug} member={m} onDone={dialog.close} />;
              },
              photo: (id) => {
                const m = data.active.find((x) => x.id === id);
                return m && <PhotoDialog slug={slug} member={m} />;
              },
            }}
          />
        </div>
      )}
    </Query>
  );
}

function Head({ data }: { data: Roster }) {
  const n = data.active.length;
  const tone: BadgeTone = n < data.min ? "warning" : n > data.max ? "danger" : "success";
  return (
    <div className="flex flex-col gap-1">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <p className="text-sm font-medium">{t.intro(data.season.name, data.division)}</p>
        <Badge tone={tone}>{t.size(n, data.max)}</Badge>
      </div>
      <p className="max-w-prose text-sm text-muted">
        {t.limits(data.min, data.max)} {t.additions(data.additionsUsed, data.maxAdditions)}
      </p>
    </div>
  );
}

function Issues({ data }: { data: Roster }) {
  if (data.issues.length === 0) return null;
  return (
    <Card role="note" aria-label={t.issuesTitle}>
      <CardBody className="flex flex-col gap-1 text-sm">
        <p className="font-medium">{t.issuesTitle}</p>
        <ul className="list-disc pl-5">
          {data.issues.map((i) => (
            <li key={i}>{i === "below_minimum" ? t.issues[i](data.min) : i === "above_maximum" ? t.issues[i](data.max) : t.issues[i]()}</li>
          ))}
        </ul>
      </CardBody>
    </Card>
  );
}

function Provisional() {
  return (
    <Card role="note" aria-label={t.provisionalTitle}>
      <CardBody className="flex gap-3 text-sm">
        <Info className="mt-0.5 size-4 shrink-0 text-muted" aria-hidden />
        <div className="flex flex-col gap-1">
          <p className="font-medium">{t.provisionalTitle}</p>
          <p className="max-w-prose">{t.provisional}</p>
        </div>
      </CardBody>
    </Card>
  );
}

function CountryPicker({ slug, data }: { slug: string; data: Roster }) {
  const save = useDachCountry(slug);
  const toast = useToast();
  if (!data.canSetCountry) return data.country && <p className="text-sm">{`${t.countryLabel}: ${t.countries[data.country]}`}</p>;
  return (
    <div className="flex flex-col gap-1">
      <Select
        label={t.countryLabel}
        value={data.country ?? ""}
        placeholder={t.countryPlaceholder}
        disabled={save.isPending}
        className="w-full sm:w-64"
        onValueChange={(v) =>
          save.mutate(v as DachCountry, {
            onSuccess: () => toast({ title: t.countrySaved, tone: "success" }),
          })
        }
        options={countries.map((c) => ({ value: c, label: t.countries[c] }))}
      />
      <FormError>{save.error?.message}</FormError>
    </div>
  );
}

function Members({ data, dialog }: { data: Roster; dialog: DialogControl<Dialogs> }) {
  return (
    <AdminTable
      head={
        <>
          <TH align="left">{t.nameCol}</TH>
          <TH align="left">{t.kindCol}</TH>
          <TH align="left">{t.effectiveCol}</TH>
        </>
      }
    >
      <tbody>
        {data.active.map((m) => (
          <TR key={m.membershipId}>
            <TD align="left" wrap>
              <PlayerLink slug={m.slug}>{m.name}</PlayerLink>
              {m.photoUrl && <div className="text-xs text-muted">{m.photoConsent ? de.photoConsent.public : de.photoConsent.hidden}</div>}
            </TD>
            <TD align="left">
              <Badge tone={m.kind === "initial" ? "neutral" : "accent"}>{t.kinds[m.kind]}</Badge>
            </TD>
            <TD align="left" className="text-sm" wrap>
              {t.effective(m.effective, data.lastMatchday)}
              {m.attested === false && (
                <div className="flex flex-col items-start gap-1">
                  <Badge tone="danger">{t.notAttested}</Badge>
                  <span className="text-xs text-muted">{t.notAttestedHint}</span>
                </div>
              )}
            </TD>
            <TD>
              {data.canEdit && (
                <RowMenu label={t.actionsFor(m.name)}>
                  <DropdownMenuItem onSelect={() => dialog.open("photo", m.id)}>{t.photo}</DropdownMenuItem>
                  <DropdownMenuSeparator />
                  <DangerItem onSelect={() => dialog.open("leave", m.id)}>{t.leave}</DangerItem>
                </RowMenu>
              )}
            </TD>
          </TR>
        ))}
      </tbody>
    </AdminTable>
  );
}

function PhotoDialog({ slug, member }: { slug: string; member: DachMember }) {
  return <PlayerPhotoDialog player={member} upload={useDachUploadPhoto(slug)} remove={useDachDeletePhoto(slug)} consent={useDachPhotoConsent(slug)} />;
}

function Former({ data }: { data: Roster }) {
  return (
    <section className="flex flex-col gap-2">
      <h2 className="text-sm font-medium">{t.former}</h2>
      <ul className="flex flex-col gap-1 text-sm">
        {data.former.map((m) => (
          <li key={m.membershipId}>
            <PlayerLink slug={m.slug}>{m.name}</PlayerLink> <span className="text-muted">· {t.kinds[m.kind]} · {m.voided ? t.voided : m.leftAt && t.leftOn(formatDay(m.leftAt) ?? m.leftAt)}</span>
          </li>
        ))}
      </ul>
    </section>
  );
}

// Registration asks for the age attestation unless the player already has
// one, and for who leaves when the roster is full.
function JoinFields({
  data,
  name,
  needsAttestation,
  attest,
  setAttest,
  departing,
  setDeparting,
  err,
}: {
  data: Roster;
  name: string;
  needsAttestation: boolean;
  attest: boolean;
  setAttest: (v: boolean) => void;
  departing: string;
  setDeparting: (v: string) => void;
  err: Error | null;
}) {
  const full = data.active.length >= data.max;
  return (
    <>
      {needsAttestation ? (
        <div className="flex flex-col gap-1">
          <label className="flex items-start gap-2 text-sm">
            <input type="checkbox" className="mt-0.5 size-4 accent-[var(--accent)]" checked={attest} onChange={(e) => setAttest(e.target.checked)} />
            {t.attest(name)}
          </label>
          <p className="text-xs text-muted">{t.attestHint}</p>
          {fieldError(err, "attestMinAge") && <p className="text-xs text-danger">{fieldError(err, "attestMinAge")}</p>}
        </div>
      ) : (
        <p className="text-sm text-muted">{t.alreadyAttested}</p>
      )}
      {full && (
        <div className="flex flex-col gap-1">
          <Select
            label={t.departingLabel}
            value={departing}
            placeholder={t.departingPlaceholder}
            onValueChange={setDeparting}
            options={data.active.map((m) => ({ value: String(m.id), label: m.name }))}
          />
          <p className="text-xs text-muted">{t.departingHint(data.max)}</p>
          {fieldError(err, "departing") && <p className="text-xs text-danger">{fieldError(err, "departing")}</p>}
        </div>
      )}
    </>
  );
}

function useJoinState(data: Roster) {
  const [attest, setAttest] = useState(false);
  const [departing, setDeparting] = useState("");
  const full = data.active.length >= data.max;
  return {
    attest,
    setAttest,
    departing,
    setDeparting,
    ready: (needsAttestation: boolean) => (!needsAttestation || attest) && (!full || departing !== ""),
    input: (needsAttestation: boolean) => ({ attestMinAge: needsAttestation && attest, departing: full && departing ? Number(departing) : null }),
  };
}

function JoinDialog({ slug, data, onDone }: { slug: string; data: Roster; onDone: () => void }) {
  const [text, setText] = useState("");
  const [chosen, setChosen] = useState<DachCandidate | null>(null);
  const candidates = useDachCandidates(slug, text, minCandidateQuery);
  const join = useDachJoin(slug);
  const state = useJoinState(data);
  const toast = useToast();
  const short = text.trim().length < minCandidateQuery;
  const options = useMemo(
    () =>
      short
        ? []
        : (candidates.data ?? []).map((c) => ({
            value: String(c.id),
            label: c.name,
            hint: c.lastTeam ? t.lastTeam(c.lastTeam.name) : undefined,
            keywords: [c.nickname ?? "", c.slug],
          })),
    [candidates.data, short],
  );
  const needsAttestation = !!chosen && !chosen.attested;
  const save = () => {
    if (!chosen) return;
    join.mutate(
      { player: chosen.id, ...state.input(needsAttestation) },
      {
        onSuccess: () => {
          toast({ title: t.joined(chosen.name), tone: "success" });
          onDone();
        },
      },
    );
  };
  return (
    <DialogContent title={t.joinTitle} description={t.joinIntro} className="max-h-[calc(100dvh-2rem)] overflow-y-auto" dirty={!!chosen}>
      <form className="flex flex-col gap-4" onSubmit={onSubmit(save)}>
        <Combobox
          label={t.searchLabel}
          placeholder={t.searchPlaceholder}
          empty={short ? t.searchTooShort : t.searchNoMatch}
          options={options}
          onTextChange={setText}
          onSelect={(v) => {
            setChosen(candidates.data?.find((c) => String(c.id) === v) ?? null);
            state.setAttest(false);
          }}
        />
        {fieldError(join.error, "player") && <p className="text-xs text-danger">{fieldError(join.error, "player")}</p>}
        {chosen && (
          <>
            <p className="text-sm font-medium">{t.chosen(chosen.name)}</p>
            <JoinFields data={data} name={chosen.name} needsAttestation={needsAttestation} err={join.error} {...state} />
          </>
        )}
        <FormError>{formError(join.error, ["player", "attestMinAge", "departing"])}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{de.admin.cancel}</DialogCancel>
          <Button type="submit" disabled={!chosen || !state.ready(needsAttestation) || join.isPending} aria-busy={join.isPending || undefined}>
            {t.submitJoin}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}

const orNull = (s: string) => (s.trim() === "" ? null : s.trim());

function CreateDialog({ slug, data, onDone }: { slug: string; data: Roster; onDone: () => void }) {
  const [form, setForm] = useState({ name: "", nickname: "", discord: "" });
  const create = useDachCreatePlayer(slug);
  const state = useJoinState(data);
  const toast = useToast();
  const set = (k: keyof typeof form, v: string) => setForm((f) => ({ ...f, [k]: v }));
  const err = create.error;
  const save = () =>
    create.mutate(
      { name: form.name.trim(), nickname: orNull(form.nickname), discord: orNull(form.discord), ...state.input(true) },
      {
        onSuccess: () => {
          toast({ title: t.created, tone: "success" });
          onDone();
        },
      },
    );
  return (
    <DialogContent title={t.createTitle} description={t.createIntro} className="max-h-[calc(100dvh-2rem)] overflow-y-auto" dirty={form.name !== ""}>
      <form className="flex flex-col gap-4" onSubmit={onSubmit(save)}>
        <Field label={t.nameLabel} required maxLength={60} value={form.name} error={fieldError(err, "name")} onChange={(e) => set("name", e.target.value)} />
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t.nicknameLabel} maxLength={40} value={form.nickname} error={fieldError(err, "nickname")} onChange={(e) => set("nickname", e.target.value)} />
          <Field
            label={t.discordLabel}
            maxLength={40}
            pattern="[^\s/:<>@]+"
            value={form.discord}
            error={fieldError(err, "discord")}
            onChange={(e) => set("discord", e.target.value)}
            hint={t.discordHint}
          />
        </div>
        <JoinFields data={data} name={form.name.trim()} needsAttestation err={err} {...state} />
        <FormError>{formError(err, ["name", "nickname", "discord", "attestMinAge", "departing"])}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{de.admin.cancel}</DialogCancel>
          <Button type="submit" disabled={!state.ready(true) || create.isPending} aria-busy={create.isPending || undefined}>
            {de.admin.create}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}

function LeaveDialog({ slug, member, onDone }: { slug: string; member: DachMember; onDone: () => void }) {
  const leave = useDachLeave(slug);
  const toast = useToast();
  return (
    <ConfirmDialog
      title={t.leaveConfirm(member.name)}
      description={t.leaveHint}
      action={t.leave}
      pending={leave.isPending}
      error={leave.error?.message}
      onConfirm={() =>
        leave.mutate(member.id, {
          onSuccess: () => {
            toast({ title: t.left(member.name), tone: "success" });
            onDone();
          },
        })
      }
    />
  );
}
