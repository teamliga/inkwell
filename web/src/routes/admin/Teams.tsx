import { Copy, ImageUp, Plus, UserMinus } from "lucide-react";
import { useState } from "react";
import { useNavigate } from "react-router";
import {
  useAddManager,
  useAdminTeams,
  useCreateTeam,
  useDeleteLogo,
  useDeleteTeam,
  useRemoveEntry,
  useRemoveManager,
  useSetEntry,
  useTeamManagers,
  useUpdateTeam,
  useUploadLogo,
  type AdminTeam,
  type AdminTeams,
  type ManagerAdded,
  type TeamManager,
  type TeamSettings,
} from "../../api/admin";
import { fieldError, formError } from "../../api/client";
import { teamLinkKeys } from "../../api/manager";
import { AdminTable, DangerItem, RowMenu } from "../../features/admin/AdminTable";
import { ConfirmDialog } from "../../features/admin/ConfirmDialog";
import { ImportedBadge } from "../../features/admin/Imported";
import { inSeason, SeasonPicker, useSeasonParam } from "../../features/admin/SeasonPicker";
import { DialogSwitch, useDialog, type DialogControl } from "../../features/admin/useDialog";
import { ImageField, useImagePick } from "../../features/admin/ImageField";
import { onSubmit } from "../../features/AuthCard";
import { LinkFields } from "../../features/LinkFields";
import { TeamCrest } from "../../features/TeamCrest";
import { de } from "../../i18n/de";
import { cn } from "../../lib/cn";
import { formatDay } from "../../lib/format";
import { slugify } from "../../lib/slug";
import {
  Badge,
  Button,
  Dialog,
  DialogCancel,
  DialogClose,
  DialogContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  EmptyState,
  Field,
  FormError,
  Query,
  Skeleton,
  TD,
  TGroup,
  TH,
  TR,
  useToast,
} from "../../ui";

const t = de.admin.teams;
const tm = de.admin.teamManagers;
const common = de.admin;

type Season = NonNullable<AdminTeams["season"]>;

type Dialogs = { create: void; edit: AdminTeam; logo: AdminTeam; managers: AdminTeam; entry: AdminTeam; leave: AdminTeam; delete: AdminTeam };

// Teams is /admin/teams: every team with its details and logo, and its
// division in the season shown.
export default function Teams() {
  const query = useAdminTeams(useSeasonParam());
  const dialog = useDialog<Dialogs>();
  const season = query.data?.season ?? null;
  return (
    <div className="flex flex-col gap-4">
      <p className="max-w-prose text-sm text-muted">{t.intro}</p>
      <Query query={query} loading={<Skeleton className="h-64" />}>
        {(data) => (
          <>
            <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
              {data.season ? (
                <SeasonPicker seasons={data.seasons} value={data.season.id} />
              ) : (
                <span />
              )}
              <Button onClick={() => dialog.open("create")} className="self-start sm:self-auto">
                <Plus />
                {t.add}
              </Button>
            </div>
            <TeamTable data={data} dialog={dialog} />
          </>
        )}
      </Query>
      <DialogSwitch
        dialog={dialog}
        views={{
          create: () => <TeamDialog onDone={dialog.close} />,
          edit: (team) => <TeamDialog team={team} onDone={dialog.close} />,
          logo: (team) => <LogoDialog team={team} onDone={dialog.close} />,
          managers: (team) => <ManagersDialog team={team} />,
          delete: (team) => <DeleteDialog team={team} onDone={dialog.close} />,
          entry: (team) => season && <EntryDialog team={team} season={season} onDone={dialog.close} />,
          leave: (team) => season && <LeaveDialog team={team} season={season} onDone={dialog.close} />,
        }}
      />
    </div>
  );
}

function entryLabel(team: AdminTeam, dach: boolean | undefined) {
  if (!team.entry) return t.notEntered;
  const level = de.levels(dach).name(team.entry.division);
  return team.entry.qualifier ? `${level} · ${t.qualifier}` : level;
}

type Group = { key: string; label: string | null; teams: AdminTeam[] };

// The API lists a season's teams by division, the teams not entered last.
function byDivision(data: AdminTeams): Group[] {
  if (!data.season) return [{ key: "all", label: null, teams: data.teams }];
  const groups: Group[] = [];
  for (const team of data.teams) {
    const key = team.entry ? String(team.entry.division) : "none";
    if (groups.at(-1)?.key !== key) groups.push({ key, label: team.entry ? de.levels(data.season.dach2027).name(team.entry.division) : t.notEnteredGroup, teams: [] });
    groups.at(-1)!.teams.push(team);
  }
  return groups;
}

function TeamTable({ data, dialog }: { data: AdminTeams; dialog: DialogControl<Dialogs> }) {
  if (data.teams.length === 0) return <EmptyState title={t.empty} />;
  const season = data.season;
  return (
    <AdminTable
      head={
        <>
          <TH align="left">{t.teamCol}</TH>
          {season && <TH align="left">{de.levels(season.dach2027).one}</TH>}
          {season && <TH className="max-sm:hidden">{t.rosterCol}</TH>}
          {season && <TH className="max-sm:hidden">{t.matchesCol}</TH>}
          <TH className="max-sm:hidden">{tm.col}</TH>
        </>
      }
    >
      {byDivision(data).map((g) => (
        <tbody key={g.key}>
          {g.label && (
            <TGroup cols={6}>
              {g.label} · {t.groupCount(g.teams.length)}
            </TGroup>
          )}
          {g.teams.map((team) => (
            <TR key={team.id}>
              <TD align="left" wrap>
                <div className="flex items-center gap-3">
                  <TeamCrest slug={team.slug} name={team.name} className="size-8" />
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2 font-medium">
                      {team.name}
                      {team.imported && <ImportedBadge hint={t.importedHint} />}
                      {!team.active && <Badge tone="warning">{t.inactive}</Badge>}
                      {!team.consent && (
                        <Badge tone="neutral" title={t.notPublishedHint}>
                          {t.notPublished}
                        </Badge>
                      )}
                    </div>
                    <div className="text-xs text-muted">
                      <span className="max-sm:hidden">
                        /team/{team.slug}
                        {team.short && " · "}
                      </span>
                      {team.short}
                    </div>
                  </div>
                </div>
              </TD>
              {season && (
                <TD align="left" wrap className={cn("text-sm", !team.entry && "text-muted")}>
                  {entryLabel(team, season.dach2027)}
                  {team.entry && (
                    <div className="text-xs text-muted sm:hidden">
                      {t.players(team.players)} · {t.matches(team.matches)}
                    </div>
                  )}
                </TD>
              )}
              {season && <TD className="text-sm text-muted max-sm:hidden">{team.entry ? team.players : "–"}</TD>}
              {season && <TD className="text-sm text-muted max-sm:hidden">{team.entry ? team.matches : "–"}</TD>}
              <TD className="text-sm text-muted max-sm:hidden">{team.managers}</TD>
              <TD>
                <TeamMenu team={team} season={season} dach={!!data.dach2027} dialog={dialog} />
              </TD>
            </TR>
          ))}
        </tbody>
      ))}
    </AdminTable>
  );
}

function TeamMenu({ team, season, dach, dialog }: { team: AdminTeam; season: Season | null; dach: boolean; dialog: DialogControl<Dialogs> }) {
  const navigate = useNavigate();
  return (
    <RowMenu label={common.actionsFor(team.name)}>
      <DropdownMenuItem onSelect={() => dialog.open("edit", team)}>{common.edit}</DropdownMenuItem>
      <DropdownMenuItem onSelect={() => dialog.open("logo", team)}>{t.editLogo}</DropdownMenuItem>
      <DropdownMenuItem onSelect={() => dialog.open("managers", team)}>{tm.menu}</DropdownMenuItem>
      {season && (
        <>
          <DropdownMenuSeparator />
          <DropdownMenuItem onSelect={() => dialog.open("entry", team)}>{team.entry ? t.changeDivision(de.levels(season.dach2027).one) : t.enter(season.name)}</DropdownMenuItem>
          {team.entry && <DropdownMenuItem onSelect={() => navigate(dach ? inSeason("/admin/kader", season) : inSeason("/admin/spieler", season, { team: team.slug }))}>{t.roster}</DropdownMenuItem>}
          {team.entry &&
            (team.players > 0 || team.matches > 0 ? (
              <DropdownMenuItem disabled hint={t.leaveBlocked}>
                {t.leave(season.name)}
              </DropdownMenuItem>
            ) : (
              <DropdownMenuItem onSelect={() => dialog.open("leave", team)}>{t.leave(season.name)}</DropdownMenuItem>
            ))}
        </>
      )}
      <DropdownMenuSeparator />
      <DangerItem blocked={team.seasons > 0 ? t.deleteBlocked : undefined} onSelect={() => dialog.open("delete", team)}>
        {common.delete}
      </DangerItem>
    </RowMenu>
  );
}

type Form = { [K in keyof TeamSettings]: K extends "active" ? boolean : string };

const toForm = (team?: AdminTeam): Form => ({
  slug: team?.slug ?? "",
  name: team?.name ?? "",
  short: team?.short ?? "",
  founded: team?.founded ?? "",
  discord: team?.discord ?? "",
  logoScale: String(team?.logoScale ?? 1),
  active: team?.active ?? true,
  sortOrder: String(team?.sortOrder ?? 0),
  homepage: team?.homepage ?? "",
  instagram: team?.instagram ?? "",
  twitch: team?.twitch ?? "",
  youtube: team?.youtube ?? "",
  twitterX: team?.twitterX ?? "",
});

const teamFields = ["name", "slug", "short", "founded", "discord", "logoScale", "sortOrder", ...teamLinkKeys];

const orNull = (s: string) => (s.trim() === "" ? null : s.trim());

function TeamDialog({ team, onDone }: { team?: AdminTeam; onDone: () => void }) {
  const createTeam = useCreateTeam();
  const updateTeam = useUpdateTeam();
  const toast = useToast();
  const [form, setForm] = useState(() => toForm(team));
  // A new team's address follows its name until it is edited by hand.
  const [slugTouched, setSlugTouched] = useState(Boolean(team));
  const set = <K extends keyof Form>(k: K, v: Form[K]) => setForm((f) => ({ ...f, [k]: v }));
  const pending = createTeam.isPending || updateTeam.isPending;
  const err = team ? updateTeam.error : createTeam.error;
  const dirty = JSON.stringify(form) !== JSON.stringify(toForm(team));

  const save = () => {
    const settings: TeamSettings = {
      slug: form.slug.trim(),
      name: form.name.trim(),
      short: orNull(form.short),
      founded: orNull(form.founded),
      discord: orNull(form.discord),
      logoScale: Number(form.logoScale.replace(",", ".")),
      active: form.active,
      sortOrder: Number(form.sortOrder),
      homepage: orNull(form.homepage),
      instagram: orNull(form.instagram),
      twitch: orNull(form.twitch),
      youtube: orNull(form.youtube),
      twitterX: orNull(form.twitterX),
    };
    const done = (title: string) => () => {
      toast({ title, tone: "success" });
      onDone();
    };
    if (team) updateTeam.mutate({ id: team.id, ...settings }, { onSuccess: done(t.saved) });
    else createTeam.mutate(settings, { onSuccess: done(t.created) });
  };

  return (
    <DialogContent
      title={team ? t.editTitle(team.name) : t.createTitle}
      description={team ? t.editIntro : t.createIntro}
      className="max-h-[calc(100dvh-2rem)] overflow-y-auto"
      dirty={dirty}
    >
      <form className="flex flex-col gap-4" onSubmit={onSubmit(save)}>
        <Field
          label={t.nameLabel}
          required
          maxLength={60}
          value={form.name}
          error={fieldError(err, "name")}
          onChange={(e) => {
            const name = e.target.value;
            setForm((f) => ({ ...f, name, slug: slugTouched ? f.slug : slugify(name) }));
          }}
        />
        <Field
          label={t.slugLabel}
          required
          maxLength={60}
          pattern="[a-z0-9]+(-[a-z0-9]+)*"
          value={form.slug}
          error={fieldError(err, "slug")}
          onChange={(e) => {
            setSlugTouched(true);
            set("slug", e.target.value);
          }}
          hint={team && form.slug !== team.slug ? t.slugChanged(team.slug) : t.slugHint(form.slug)}
        />
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t.shortLabel} maxLength={8} value={form.short} error={fieldError(err, "short")} onChange={(e) => set("short", e.target.value)} hint={t.shortHint} />
          <Field label={t.foundedLabel} maxLength={20} value={form.founded} error={fieldError(err, "founded")} onChange={(e) => set("founded", e.target.value)} hint={t.foundedHint} />
        </div>
        <Field
          label={t.discordLabel}
          type="url"
          maxLength={200}
          placeholder="https://"
          value={form.discord}
          error={fieldError(err, "discord")}
          onChange={(e) => set("discord", e.target.value)}
          hint={t.discordHint}
        />
        <LinkFields title={t.linksTitle} keys={teamLinkKeys} labels={t.links} values={form} onChange={set} error={err} />
        {team && (
          <p className="text-sm text-muted">{team.consent ? t.consentGiven(formatDay(team.consent.at) ?? team.consent.at, team.consent.by) : t.consentMissing}</p>
        )}
        <div className="grid gap-4 sm:grid-cols-2">
          <Field
            label={t.logoScaleLabel}
            type="number"
            inputMode="decimal"
            step={0.05}
            min={0.25}
            max={4}
            required
            value={form.logoScale}
            error={fieldError(err, "logoScale")}
            onChange={(e) => set("logoScale", e.target.value)}
            hint={t.logoScaleHint}
          />
          <Field
            label={t.sortOrderLabel}
            type="number"
            inputMode="numeric"
            min={-999}
            max={999}
            required
            value={form.sortOrder}
            error={fieldError(err, "sortOrder")}
            onChange={(e) => set("sortOrder", e.target.value)}
            hint={t.sortOrderHint}
          />
        </div>
        <label className="flex items-center gap-2 text-sm">
          <input type="checkbox" className="size-4 accent-[var(--accent)]" checked={form.active} onChange={(e) => set("active", e.target.checked)} />
          {t.activeLabel}
        </label>
        <FormError>{formError(err, teamFields)}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{common.cancel}</DialogCancel>
          <Button type="submit" disabled={pending}>
            {team ? common.save : common.create}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}

function LogoDialog({ team, onDone }: { team: AdminTeam; onDone: () => void }) {
  const upload = useUploadLogo();
  const remove = useDeleteLogo();
  const toast = useToast();
  const image = useImagePick();
  const [confirming, setConfirming] = useState(false);
  const done = (title: string) => () => {
    toast({ title, tone: "success" });
    onDone();
  };

  return (
    <DialogContent title={t.logoTitle(team.name)} description={t.logoIntro} dirty={image.file !== null}>
      <form className="flex flex-col gap-4" onSubmit={onSubmit(() => image.file && upload.mutate({ id: team.id, file: image.file }, { onSuccess: done(t.logoSaved) }))}>
        <div className="flex items-center gap-4">
          {image.preview ? (
            <img src={image.preview} alt={t.logoPreview} className="size-20 rounded-lg border border-border object-contain" />
          ) : (
            <TeamCrest slug={team.slug} name={team.name} className="size-20" />
          )}
          {!team.logo && !image.preview && <p className="text-sm text-muted">{t.logoNone}</p>}
        </div>
        <ImageField label={t.logoFile} error={image.error} onPick={image.pick} />
        <FormError>{upload.error?.message}</FormError>
        <div className="flex flex-wrap justify-end gap-2">
          {team.logo && (
            <Button variant="danger" className="sm:mr-auto" disabled={upload.isPending} onClick={() => setConfirming(true)}>
              {t.logoRemove}
            </Button>
          )}
          <DialogCancel>{common.cancel}</DialogCancel>
          <Button type="submit" disabled={!image.file || upload.isPending}>
            <ImageUp />
            {t.logoUpload}
          </Button>
        </div>
      </form>
      <Dialog open={confirming} onOpenChange={setConfirming}>
        {confirming && (
          <ConfirmDialog
            title={t.logoRemoveConfirm(team.name)}
            description={t.logoRemoveHint}
            action={t.logoRemove}
            pending={remove.isPending}
            error={remove.error?.message}
            onConfirm={() => remove.mutate(team.id, { onSuccess: done(t.logoRemoved) })}
          />
        )}
      </Dialog>
    </DialogContent>
  );
}

const managerName = (m: TeamManager) => m.name || m.email;

function ManagersDialog({ team }: { team: AdminTeam }) {
  const query = useTeamManagers(team.id);
  const add = useAddManager();
  const remove = useRemoveManager();
  const toast = useToast();
  const [email, setEmail] = useState("");
  const [added, setAdded] = useState<ManagerAdded | null>(null);
  const [removing, setRemoving] = useState<TeamManager | null>(null);
  const submit = () =>
    add.mutate(
      { team: team.id, email: email.trim() },
      {
        onSuccess: (result) => {
          setEmail("");
          setAdded(result);
          toast({ title: tm.added, tone: "success" });
        },
      },
    );
  return (
    <DialogContent title={tm.title(team.name)} description={tm.intro} dirty={email !== ""} className="max-h-[calc(100dvh-2rem)] overflow-y-auto">
      <div className="flex flex-col gap-5">
        <Query query={query} loading={<Skeleton className="h-16" />}>
          {(managers) =>
            managers.length === 0 ? (
              <p className="text-sm text-muted">{tm.empty}</p>
            ) : (
              <ul className="flex flex-col divide-y divide-border">
                {managers.map((m) => (
                  <li key={m.accountId} className="flex items-center gap-3 py-2">
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-2 font-medium break-all">
                        {managerName(m)}
                        {!m.active && <Badge tone="warning">{tm.inviteOpen}</Badge>}
                      </div>
                      <div className="text-xs break-all text-muted">
                        {m.name && `${m.email} · `}
                        {tm.since(formatDay(m.addedAt) ?? "")}
                      </div>
                    </div>
                    <Button variant="ghost" size="icon" aria-label={tm.remove(managerName(m))} onClick={() => setRemoving(m)}>
                      <UserMinus />
                    </Button>
                  </li>
                ))}
              </ul>
            )
          }
        </Query>
        <form className="flex flex-col gap-3 sm:flex-row sm:items-start" onSubmit={onSubmit(submit)}>
          <Field
            label={tm.emailLabel}
            type="email"
            autoComplete="off"
            required
            className="flex-1"
            value={email}
            error={fieldError(add.error, "email")}
            onChange={(e) => setEmail(e.target.value)}
            hint={tm.emailHint}
          />
          <Button type="submit" disabled={add.isPending} className="self-start sm:mt-6">
            <Plus />
            {tm.add}
          </Button>
        </form>
        <FormError>{formError(add.error, ["email"])}</FormError>
        {added && added.link !== "" && !added.mailed && <InviteLink result={added} />}
        <DialogClose asChild>
          <Button variant="secondary" className="self-end">
            {common.done}
          </Button>
        </DialogClose>
      </div>
      <Dialog open={removing !== null} onOpenChange={(open) => !open && setRemoving(null)}>
        {removing && (
          <ConfirmDialog
            title={tm.removeConfirm(managerName(removing), team.name)}
            description={tm.removeHint}
            action={tm.removeButton}
            pending={remove.isPending}
            error={remove.error?.message}
            onConfirm={() =>
              remove.mutate(
                { team: team.id, account: removing.accountId },
                {
                  onSuccess: () => {
                    setRemoving(null);
                    toast({ title: tm.removed, tone: "success" });
                  },
                },
              )
            }
          />
        )}
      </Dialog>
    </DialogContent>
  );
}

function InviteLink({ result }: { result: ManagerAdded }) {
  const toast = useToast();
  const a = de.admin.accounts;
  const copy = () =>
    void navigator.clipboard
      ?.writeText(result.link)
      .then(() => toast({ title: a.linkCopied, tone: "success" }))
      .catch(() => undefined);
  return (
    <div className="flex flex-col gap-2">
      <p className="text-sm text-muted">{tm.linkNotMailed(result.manager.email)}</p>
      <div className="flex items-end gap-2">
        <Field label={a.linkLabel} readOnly value={result.link} className="flex-1" onFocus={(e) => e.currentTarget.select()} hint={a.linkOnce} />
        <Button variant="secondary" size="icon" aria-label={a.copy} onClick={copy} className="mb-5">
          <Copy />
        </Button>
      </div>
    </div>
  );
}

function EntryDialog({ team, season, onDone }: { team: AdminTeam; season: Season; onDone: () => void }) {
  const setEntry = useSetEntry();
  const level = de.levels(season.dach2027);
  const toast = useToast();
  const [division, setDivision] = useState(String(team.entry?.division ?? 1));
  const [qualifier, setQualifier] = useState(team.entry?.qualifier ?? false);
  const locked = team.entry !== null && team.matches > 0;
  const dirty = division !== String(team.entry?.division ?? 1) || qualifier !== (team.entry?.qualifier ?? false);
  const save = () =>
    setEntry.mutate(
      { id: team.id, season: season.id, division: Number(division), qualifier },
      {
        onSuccess: () => {
          toast({ title: team.entry ? t.entrySaved(level.one) : t.entered, tone: "success" });
          onDone();
        },
      },
    );
  return (
    <DialogContent title={t.entryTitle(team.name, season.name)} description={locked ? t.entryLocked(level.one) : t.entryIntro(level.one)} dirty={dirty}>
      <form className="flex flex-col gap-4" onSubmit={onSubmit(save)}>
        <Field
          label={level.one}
          type="number"
          inputMode="numeric"
          min={1}
          max={10}
          required
          disabled={locked}
          value={division}
          error={fieldError(setEntry.error, "division")}
          onChange={(e) => setDivision(e.target.value)}
        />
        <div className="flex flex-col gap-1">
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              className="size-4 accent-[var(--accent)]"
              disabled={locked}
              checked={qualifier}
              onChange={(e) => setQualifier(e.target.checked)}
            />
            {t.qualifierLabel}
          </label>
          <p className="text-xs text-muted">{t.qualifierHint(level.name(2))}</p>
        </div>
        <FormError>{formError(setEntry.error, ["division"])}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{common.cancel}</DialogCancel>
          <Button type="submit" disabled={locked || setEntry.isPending}>
            {team.entry ? common.save : t.enter(season.name)}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}

function LeaveDialog({ team, season, onDone }: { team: AdminTeam; season: Season; onDone: () => void }) {
  const removeEntry = useRemoveEntry();
  const toast = useToast();
  return (
    <ConfirmDialog
      title={t.leaveConfirm(team.name, season.name)}
      description={t.leaveHint}
      action={t.leaveButton}
      pending={removeEntry.isPending}
      error={removeEntry.error?.message}
      onConfirm={() =>
        removeEntry.mutate(
          { id: team.id, season: season.id },
          {
            onSuccess: () => {
              toast({ title: t.left, tone: "success" });
              onDone();
            },
          },
        )
      }
    />
  );
}

function DeleteDialog({ team, onDone }: { team: AdminTeam; onDone: () => void }) {
  const deleteTeam = useDeleteTeam();
  const toast = useToast();
  return (
    <ConfirmDialog
      title={t.deleteConfirm(team.name)}
      description={t.deleteHint}
      action={common.delete}
      pending={deleteTeam.isPending}
      error={deleteTeam.error?.message}
      onConfirm={() =>
        deleteTeam.mutate(team.id, {
          onSuccess: () => {
            toast({ title: t.deleted, tone: "success" });
            onDone();
          },
        })
      }
    />
  );
}
