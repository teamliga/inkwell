import { Copy, ImageUp, Plus } from "lucide-react";
import { useId, useMemo, useState, type ReactNode } from "react";
import { Link, useSearchParams } from "react-router";
import {
  useAdminPlayers,
  useCopyRosters,
  useCreatePlayer,
  useDeletePhoto,
  usePhotoConsent,
  useDeletePlayer,
  useErasePlayer,
  useRemoveRoster,
  useSetRoster,
  useUpdatePlayer,
  useUploadPhoto,
  type AdminPlayer,
  type AdminPlayers,
  type PlayerSettings,
  type RosterCopy,
  type RosterRole,
} from "../../api/admin";
import { fieldError, formError } from "../../api/client";
import { AdminTable, DangerItem, RowMenu } from "../../features/admin/AdminTable";
import { ConfirmDialog } from "../../features/admin/ConfirmDialog";
import { ImportedBadge, ImportedNotice } from "../../features/admin/Imported";
import { inSeason, SeasonPicker, useSeasonParam } from "../../features/admin/SeasonPicker";
import { DialogSwitch, useDialog, type DialogControl } from "../../features/admin/useDialog";
import { ImageField, useImagePick } from "../../features/admin/ImageField";
import { onSubmit } from "../../features/AuthCard";
import { PhotoConsent } from "../../features/PhotoConsent";
import { PlayerAvatar } from "../../features/PlayerAvatar";
import { de } from "../../i18n/de";
import { slugify } from "../../lib/slug";
import { PlayerAccountDialog } from "./PlayerAccountDialog";
import {
  Badge,
  Button,
  Card,
  CardBody,
  Combobox,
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
  SearchField,
  Select,
  Skeleton,
  TD,
  TGroup,
  TH,
  TR,
  useToast,
} from "../../ui";
import { fold } from "../../lib/fold";

const t = de.admin.players;
const common = de.admin;

type Season = NonNullable<AdminPlayers["season"]>;

type Dialogs = {
  create: void;
  edit: AdminPlayer;
  photo: AdminPlayer;
  roster: AdminPlayer;
  delete: AdminPlayer;
  erase: AdminPlayer;
  account: AdminPlayer;
  copy: void;
};

// The team filter's value for players on no roster; team slugs never have an underscore.
const noTeam = "_ohne";

const roles: RosterRole[] = ["captain", "player", "sub"];

type PhotoFilter = "" | "mit" | "ohne";

const photoFilters: { value: PhotoFilter; label: string }[] = [
  { value: "", label: t.photoAll },
  { value: "mit", label: t.photoWith },
  { value: "ohne", label: t.photoWithout },
];

const asPhotoFilter = (v: string | null): PhotoFilter => photoFilters.find((f) => f.value === v)?.value ?? "";

// Select can't have "" as an item's value.
const all = "_alle";

type Filters = { team: string; photo: PhotoFilter; search: string };

// Players is /admin/spieler: everyone who plays or played, with their details,
// photo, and their team in the season shown. ?team= filters by a
// team's slug, so the teams page can link to a team's roster; ?foto=, ?q= and
// ?gruppe=team filter and group the list.
export default function Players() {
  const [params, setParams] = useSearchParams();
  const query = useAdminPlayers(useSeasonParam());
  const dialog = useDialog<Dialogs>();
  const season = query.data?.season ?? null;
  const team = params.get("team") ?? "";
  const filters: Filters = { team, photo: asPhotoFilter(params.get("foto")), search: params.get("q") ?? "" };
  const grouped = params.get("gruppe") === "team" && !team && season !== null;
  const rosterTeam = query.data?.teams.find((tm) => tm.slug === team);
  const setParam = (key: string, value: string) => {
    const next = new URLSearchParams(params);
    if (value) next.set(key, value);
    else next.delete(key);
    setParams(next, { replace: true });
  };
  const resetFilters = () => {
    const next = new URLSearchParams(params);
    for (const key of ["foto", "q"]) next.delete(key);
    setParams(next, { replace: true });
  };
  // The list's entry for the player whose dialog is open, so the dialog shows what a save returned.
  const current = (p: AdminPlayer) => query.data?.players.find((x) => x.id === p.id) ?? p;
  return (
    <div className="flex flex-col gap-4">
      <p className="max-w-prose text-sm text-muted">{t.intro}</p>
      <Query query={query} loading={<Skeleton className="h-64" />}>
        {(data) => (
          <>
            <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-end">
              {data.season && <SeasonPicker seasons={data.seasons} value={data.season.id} resets={["team"]} />}
              <div className="flex flex-wrap gap-2 sm:ml-auto">
                {data.season && !data.dach2027 && !data.seasonImported && !team && data.teams.length > 0 && (
                  <Button variant="secondary" onClick={() => dialog.open("copy")}>
                    <Copy />
                    {t.copyAll}
                  </Button>
                )}
                <Button onClick={() => dialog.open("create")}>
                  <Plus />
                  {t.add}
                </Button>
              </div>
            </div>
            {data.season && data.seasonImported && <ImportedNotice>{t.seasonImported}</ImportedNotice>}
            {data.season && data.dach2027 && (
              <p className="max-w-prose text-sm">
                {t.rosterDach} <Link to={inSeason("/admin/kader", data.season)}>{t.toDachRosters}</Link>
              </p>
            )}
            {data.season && rosterTeam && !data.dach2027 && <RosterPanel data={data} season={data.season} team={rosterTeam} />}
            {data.players.length === 0 ? (
              <EmptyState title={t.empty} />
            ) : (
              <PlayerList
                data={data}
                filters={filters}
                grouped={grouped}
                filterBar={
                  <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-end">
                    <SearchField
                      label={t.search}
                      placeholder={t.searchPlaceholder}
                      value={filters.search}
                      onValueChange={(v) => setParam("q", v)}
                      className="sm:w-64"
                    />
                    <div className="grid grid-cols-2 gap-3 sm:flex sm:flex-wrap">
                      {data.season && (
                        <Select
                          label={t.teamFilter}
                          value={team || all}
                          onValueChange={(v) => setParam("team", v === all ? "" : v)}
                          options={[
                            { value: all, label: t.allTeams },
                            ...data.teams.map((tm) => ({ value: tm.slug, label: tm.name })),
                            { value: noTeam, label: t.noTeam },
                          ]}
                        />
                      )}
                      <Select
                        label={t.photoFilter}
                        value={filters.photo || all}
                        onValueChange={(v) => setParam("foto", v === all ? "" : v)}
                        options={photoFilters.map((f) => ({ value: f.value || all, label: f.label }))}
                      />
                      {data.season && !team && (
                        <Select
                          label={t.groupBy}
                          value={grouped ? "team" : all}
                          onValueChange={(v) => setParam("gruppe", v === all ? "" : v)}
                          options={[
                            { value: all, label: t.groupNone },
                            { value: "team", label: t.groupTeam },
                          ]}
                        />
                      )}
                    </div>
                  </div>
                }
                onReset={resetFilters}
                dialog={dialog}
              />
            )}
          </>
        )}
      </Query>
      <DialogSwitch
        dialog={dialog}
        views={{
          create: () => <PlayerDialog onDone={dialog.close} />,
          edit: (player) => <PlayerDialog player={player} onDone={dialog.close} />,
          photo: (player) => <PhotoDialog player={current(player)} />,
          delete: (player) => <DeleteDialog player={player} onDone={dialog.close} />,
          roster: (player) => season && query.data && <RosterDialog player={player} season={season} teams={query.data.teams} onDone={dialog.close} />,
          erase: (player) => <EraseDialog player={player} onDone={dialog.close} />,
          account: (player) => <PlayerAccountDialog player={player} onDone={dialog.close} />,
          copy: () => season && <CopyDialog season={season} onDone={dialog.close} />,
        }}
      />
    </div>
  );
}

function matches(p: AdminPlayer, f: Filters, teamID: number | undefined) {
  if (f.team === noTeam && p.roster) return false;
  if (f.team && f.team !== noTeam && p.roster?.teamId !== teamID) return false;
  if (f.photo === "mit" && !p.photo) return false;
  if (f.photo === "ohne" && p.photo) return false;
  const q = fold(f.search.trim());
  return !q || [p.name, p.nickname ?? "", p.slug, ...p.aliases].some((s) => fold(s).includes(q));
}

type Group = { key: string; label: string | null; players: AdminPlayer[] };

function PlayerList({
  data,
  filters,
  grouped,
  filterBar,
  onReset,
  dialog,
}: {
  data: AdminPlayers;
  filters: Filters;
  grouped: boolean;
  filterBar: ReactNode;
  onReset: () => void;
  dialog: DialogControl<Dialogs>;
}) {
  const { team, photo, search } = filters;
  const teamID = data.teams.find((tm) => tm.slug === team)?.id;
  const shown = useMemo(() => data.players.filter((p) => matches(p, { team, photo, search }, teamID)), [data.players, team, photo, search, teamID]);
  const groups = useMemo((): Group[] => {
    if (!grouped) return [{ key: "all", label: null, players: shown }];
    const out: Group[] = data.teams.map((tm) => ({ key: tm.slug, label: `${tm.name} · ${de.levels(data.season?.dach2027).name(tm.division)}`, players: shown.filter((p) => p.roster?.teamId === tm.id) }));
    out.push({ key: noTeam, label: t.noTeam, players: shown.filter((p) => !p.roster) });
    return out.filter((g) => g.players.length > 0);
  }, [grouped, shown, data.teams, data.season]);
  const season = data.season;
  const cols = season ? 4 : 3;
  return (
    <>
      {/* Sticky from sm up only: on a phone the stacked controls would cover half the screen. */}
      <div className="z-20 -mx-1 bg-bg/90 px-1 py-2 backdrop-blur-md sm:sticky sm:top-14">
        {filterBar}
        <p className="pt-2 text-sm text-muted" aria-live="polite">
          {t.count(shown.length, data.players.length)}
        </p>
      </div>
      {shown.length === 0 ? (
        <EmptyState title={photo || search ? t.noFilterMatch : t.noOneHere}>
          {(photo || search) && (
            <Button variant="secondary" onClick={onReset}>
              {t.resetFilters}
            </Button>
          )}
        </EmptyState>
      ) : (
        <AdminTable
          head={
            <>
              <TH align="left">{t.playerCol}</TH>
              {season && <TH align="left">{t.rosterCol}</TH>}
              <TH className="max-sm:hidden">{season ? t.seasonGamesCol(season.name) : t.gamesCol}</TH>
            </>
          }
        >
          {groups.map((g) => (
            <tbody key={g.key}>
              {g.label && (
                <TGroup cols={cols}>
                  {g.label} · {t.groupCount(g.players.length)}
                </TGroup>
              )}
              {g.players.map((p) => (
                <PlayerRow key={p.id} player={p} season={season} inline={teamID !== undefined} dialog={dialog} />
              ))}
            </tbody>
          ))}
        </AdminTable>
      )}
    </>
  );
}

const adminPhoto = (p: AdminPlayer) => `/api/admin/players/${p.id}/photo?v=${encodeURIComponent(p.photo ?? "")}`;

function PlayerRow({ player: p, season, inline, dialog }: { player: AdminPlayer; season: Season | null; inline: boolean; dialog: DialogControl<Dialogs> }) {
  return (
    <TR>
      <TD align="left" wrap>
        <div className="flex items-center gap-3">
          <PlayerAvatar slug={p.slug} name={p.name} className="size-8" />
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2 font-medium">
              {p.name}
              {p.erased && <Badge>{t.erased}</Badge>}
              {p.imported && <ImportedBadge hint={t.importedHint} />}
            </div>
            <div className="text-xs text-muted">
              <span className="max-sm:hidden">/player/{p.slug}</span>
              {p.nickname && <span className="max-sm:hidden"> · </span>}
              {p.nickname}
              {p.aliases.length > 0 && <span className="max-sm:hidden"> · {t.aliases(p.aliases.join(", "))}</span>}
            </div>
          </div>
        </div>
      </TD>
      {season && (
        <TD align="left" wrap className="text-sm">
          {inline && p.roster ? (
            <RoleSelect player={p} season={season} />
          ) : p.roster ? (
            <>
              {p.roster.team}
              {p.roster.role !== "player" && <span className="text-muted"> · {de.roles[p.roster.role]}</span>}
            </>
          ) : (
            <span className="text-muted">{t.notOnRoster}</span>
          )}
        </TD>
      )}
      <TD className="text-sm text-muted max-sm:hidden">{season ? p.seasonGames : p.games}</TD>
      <TD>
        <PlayerMenu player={p} season={season} dialog={dialog} />
      </TD>
    </TR>
  );
}

// useUndo reports how undoing went. It awaits the request instead of using
// mutate's callbacks, which don't fire once the row has gone from the list.
function useUndo() {
  const toast = useToast();
  return (request: Promise<unknown>) =>
    request.then(
      () => toast({ title: t.undone }),
      (e: Error) => toast({ title: t.undoFailed, description: e.message, tone: "danger" }),
    );
}

function PlayerMenu({ player, season, dialog }: { player: AdminPlayer; season: Season | null; dialog: DialogControl<Dialogs> }) {
  const removeRoster = useRemoveRoster();
  const setRoster = useSetRoster();
  const toast = useToast();
  const undo = useUndo();
  const hasResults = player.seasons > 0 || player.games > 0 || player.decks > 0;
  // Nothing is lost by taking someone off a roster, so it happens at once and can be undone.
  const remove = async (season: Season, roster: NonNullable<AdminPlayer["roster"]>) => {
    try {
      await removeRoster.mutateAsync({ id: player.id, season: season.id });
    } catch (e) {
      return toast({ title: t.removeFailed(player.name), description: (e as Error).message, tone: "danger" });
    }
    toast({
      title: t.removed(player.name, roster.team),
      tone: "success",
      action: {
        label: de.common.undo,
        onClick: () => undo(setRoster.mutateAsync({ id: player.id, season: season.id, team: roster.teamId, role: roster.role })),
      },
    });
  };
  return (
    <RowMenu label={common.actionsFor(player.name)}>
      {player.erased ? (
        <DropdownMenuItem disabled hint={t.erasedBlocked}>
          {common.edit}
        </DropdownMenuItem>
      ) : (
        <>
          <DropdownMenuItem onSelect={() => dialog.open("edit", player)}>{common.edit}</DropdownMenuItem>
          <DropdownMenuItem onSelect={() => dialog.open("photo", player)}>{t.editPhoto}</DropdownMenuItem>
          <DropdownMenuItem onSelect={() => dialog.open("account", player)}>{de.admin.playerAccount.menu}</DropdownMenuItem>
        </>
      )}
      {season && (
        <>
          <DropdownMenuSeparator />
          <DropdownMenuItem onSelect={() => dialog.open("roster", player)}>{t.setRoster(season.name)}</DropdownMenuItem>
          {player.roster &&
            (player.seasonPlayed > 0 ? (
              <DropdownMenuItem disabled hint={t.removeBlocked}>
                {t.removeRoster(season.name)}
              </DropdownMenuItem>
            ) : (
              <DropdownMenuItem disabled={removeRoster.isPending} onSelect={() => remove(season, player.roster!)}>
                {t.removeRoster(season.name)}
              </DropdownMenuItem>
            ))}
        </>
      )}
      <DropdownMenuSeparator />
      <DangerItem blocked={hasResults ? t.deleteBlocked : undefined} onSelect={() => dialog.open("delete", player)}>
        {common.delete}
      </DangerItem>
      {hasResults && !player.erased && <DangerItem onSelect={() => dialog.open("erase", player)}>{t.erase}</DangerItem>}
    </RowMenu>
  );
}

type Form = { [K in keyof PlayerSettings]: string };

const orNull = (s: string) => (s.trim() === "" ? null : s.trim());

function PlayerDialog({ player, onDone }: { player?: AdminPlayer; onDone: () => void }) {
  const createPlayer = useCreatePlayer();
  const updatePlayer = useUpdatePlayer();
  const toast = useToast();
  const [form, setForm] = useState<Form>(() => ({
    slug: player?.slug ?? "",
    name: player?.name ?? "",
    nickname: player?.nickname ?? "",
    discord: player?.discord ?? "",
  }));
  // A new player's address follows their name until it is edited by hand.
  const [slugTouched, setSlugTouched] = useState(Boolean(player));
  const set = (k: keyof Form, v: string) => setForm((f) => ({ ...f, [k]: v }));
  const pending = createPlayer.isPending || updatePlayer.isPending;
  const err = player ? updatePlayer.error : createPlayer.error;
  const dirty = form.slug !== (player?.slug ?? "") || form.name !== (player?.name ?? "") ||
    form.nickname !== (player?.nickname ?? "") || form.discord !== (player?.discord ?? "");

  const save = () => {
    const settings: PlayerSettings = { slug: form.slug.trim(), name: form.name.trim(), nickname: orNull(form.nickname), discord: orNull(form.discord) };
    const done = (title: string) => () => {
      toast({ title, tone: "success" });
      onDone();
    };
    if (player) updatePlayer.mutate({ id: player.id, ...settings }, { onSuccess: done(t.saved) });
    else createPlayer.mutate(settings, { onSuccess: done(t.created) });
  };

  return (
    <DialogContent
      title={player ? t.editTitle(player.name) : t.createTitle}
      description={player ? t.editIntro : t.createIntro}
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
          hint={player && form.slug !== player.slug ? t.slugChanged(player.slug) : t.slugHint(form.slug)}
        />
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
        <FormError>{formError(err, ["name", "slug", "nickname", "discord"])}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{common.cancel}</DialogCancel>
          <Button type="submit" disabled={pending}>
            {player ? common.save : common.create}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}

// PhotoDialog shows the stored photo and replaces or removes it. It stays open
// after an upload.
function PhotoDialog({ player }: { player: AdminPlayer }) {
  const upload = useUploadPhoto();
  const remove = useDeletePhoto();
  const consent = usePhotoConsent();
  const toast = useToast();
  const image = useImagePick();
  // A new input after each upload, so it doesn't still show the uploaded file.
  const [picker, setPicker] = useState(0);
  const [confirming, setConfirming] = useState(false);
  const pending = upload.isPending || remove.isPending;
  const told = (title: string) => () => toast({ title, tone: "success" });

  return (
    <DialogContent title={t.photoTitle(player.name)} description={t.photoIntro} className="max-h-[calc(100dvh-2rem)] overflow-y-auto" dirty={image.file !== null}>
      <form
        className="flex flex-col gap-4"
        onSubmit={onSubmit(
          () =>
            image.file &&
            upload.mutate(
              { id: player.id, file: image.file },
              {
                onSuccess: () => {
                  image.clear();
                  setPicker((n) => n + 1);
                  told(t.photoSaved)();
                },
              },
            ),
        )}
      >
        <div className="flex items-center gap-4">
          {image.preview ? (
            <img src={image.preview} alt={t.photoPreview} className="size-24 rounded-lg border border-border object-cover" />
          ) : player.photo ? (
            <img src={adminPhoto(player)} alt={t.photoAlt(player.name)} className="size-24 rounded-lg border border-border object-cover" />
          ) : (
            <PlayerAvatar slug={player.slug} name={player.name} className="size-24 text-xl" />
          )}
          {!player.photo && <p className="text-sm text-muted">{t.photoNone}</p>}
        </div>
        <ImageField key={picker} label={t.photoFile} error={image.error} onPick={image.pick} />
        <FormError>{upload.error?.message}</FormError>
        <div className="flex flex-wrap justify-end gap-2">
          {player.photo && (
            <Button variant="danger" className="sm:mr-auto" disabled={pending} onClick={() => setConfirming(true)}>
              {t.photoRemove}
            </Button>
          )}
          <DialogCancel>{common.done}</DialogCancel>
          <Button type="submit" disabled={!image.file || pending}>
            <ImageUp />
            {t.photoUpload}
          </Button>
        </div>
      </form>
      {!player.erased && (
        <PhotoConsent
          name={player.name}
          consent={player.photoConsent}
          pending={consent.isPending}
          error={consent.error?.message}
          onChange={(value, onSuccess) => consent.mutate({ id: player.id, consent: value }, { onSuccess })}
        />
      )}
      <Dialog open={confirming} onOpenChange={setConfirming}>
        {confirming && (
          <ConfirmDialog
            title={t.photoRemoveConfirm(player.name)}
            description={t.photoRemoveHint}
            action={t.photoRemove}
            pending={remove.isPending}
            error={remove.error?.message}
            onConfirm={() =>
              remove.mutate(player.id, {
                onSuccess: () => {
                  setConfirming(false);
                  told(t.photoRemoved)();
                },
              })
            }
          />
        )}
      </Dialog>
    </DialogContent>
  );
}

// RosterDialog starts with no team picked for a player on no roster, so a
// single click on Save can't put them on a team nobody chose.
function RosterDialog({ player, season, teams, onDone }: { player: AdminPlayer; season: Season; teams: AdminPlayers["teams"]; onDone: () => void }) {
  const setRoster = useSetRoster();
  const toast = useToast();
  const [team, setTeam] = useState(String(player.roster?.teamId ?? ""));
  const [role, setRole] = useState<RosterRole>(player.roster?.role ?? "player");
  const locked = player.roster !== null && player.seasonPlayed > 0;
  const dirty = team !== String(player.roster?.teamId ?? "") || role !== (player.roster?.role ?? "player");
  const save = () =>
    setRoster.mutate(
      { id: player.id, season: season.id, team: Number(team), role },
      {
        onSuccess: () => {
          toast({ title: t.rosterSaved, tone: "success" });
          onDone();
        },
      },
    );
  return (
    <DialogContent title={t.rosterTitle(player.name, season.name)} description={locked ? t.rosterLocked : t.rosterIntro} dirty={dirty}>
      {teams.length === 0 ? (
        <>
          <p className="text-sm text-muted">{t.rosterNoTeams}</p>
          <div className="flex justify-end">
            <DialogClose asChild>
              <Button variant="secondary">{common.cancel}</Button>
            </DialogClose>
          </div>
        </>
      ) : (
        <form className="flex flex-col gap-4" onSubmit={onSubmit(save)}>
          {locked ? (
            <p className="text-sm">
              {t.teamLabel}: {player.roster?.team}
            </p>
          ) : (
            <Select
              label={t.teamLabel}
              value={team}
              placeholder={t.pickTeam}
              onValueChange={setTeam}
              options={teams.map((tm) => ({ value: String(tm.id), label: `${tm.name} (${de.levels(season.dach2027).name(tm.division)})` }))}
            />
          )}
          <Select
            label={t.roleLabel}
            value={role}
            onValueChange={(v) => setRole(v as RosterRole)}
            options={roles.map((r) => ({ value: r, label: de.roles[r] }))}
          />
          <FormError>{setRoster.error?.message}</FormError>
          <div className="flex justify-end gap-2">
            <DialogCancel>{common.cancel}</DialogCancel>
            <Button type="submit" disabled={setRoster.isPending || team === ""}>
              {common.save}
            </Button>
          </div>
        </form>
      )}
    </DialogContent>
  );
}

// EraseDialog anonymises a player who has results, at their request. Typing
// the name guards against erasing the wrong one.
function EraseDialog({ player, onDone }: { player: AdminPlayer; onDone: () => void }) {
  const erase = useErasePlayer();
  const toast = useToast();
  return (
    <ConfirmDialog
      title={t.eraseConfirm(player.name)}
      description={t.eraseHint}
      action={t.eraseButton}
      pending={erase.isPending}
      error={erase.error?.message}
      typed={{ label: t.eraseNameLabel(player.name), value: player.name }}
      onConfirm={() =>
        erase.mutate(player.id, {
          onSuccess: () => {
            toast({ title: t.erasedDone, tone: "success" });
            onDone();
          },
        })
      }
    >
      <p className="text-sm">{t.eraseByHand}</p>
    </ConfirmDialog>
  );
}

function DeleteDialog({ player, onDone }: { player: AdminPlayer; onDone: () => void }) {
  const deletePlayer = useDeletePlayer();
  const toast = useToast();
  return (
    <ConfirmDialog
      title={t.deleteConfirm(player.name)}
      description={t.deleteHint}
      action={common.delete}
      pending={deletePlayer.isPending}
      error={deletePlayer.error?.message}
      onConfirm={() =>
        deletePlayer.mutate(player.id, {
          onSuccess: () => {
            toast({ title: t.deleted, tone: "success" });
            onDone();
          },
        })
      }
    />
  );
}

function RosterPanel({ data, season, team }: { data: AdminPlayers; season: Season; team: AdminPlayers["teams"][number] }) {
  const setRoster = useSetRoster();
  const copy = useCopyRosters();
  const toast = useToast();
  const size = data.players.filter((p) => p.roster?.teamId === team.id).length;
  const options = useMemo(
    () =>
      data.players
        .filter((p) => p.roster?.teamId !== team.id)
        .map((p) => ({
          value: String(p.id),
          label: p.name,
          hint: p.roster ? (p.seasonPlayed > 0 ? t.playsFor(p.roster.team) : p.roster.team) : undefined,
          keywords: [p.nickname ?? "", p.slug, ...p.aliases],
          disabled: p.roster !== null && p.seasonPlayed > 0,
        })),
    [data.players, team.id],
  );
  // mutateAsync, since mutate's own callbacks fire only for the latest of several quick picks.
  const add = async (value: string) => {
    const p = data.players.find((x) => String(x.id) === value);
    if (!p) return;
    try {
      await setRoster.mutateAsync({ id: p.id, season: season.id, team: team.id, role: "player" });
      toast({ title: p.roster ? t.moved(p.name, p.roster.team) : t.added(p.name), tone: "success" });
    } catch (e) {
      toast({ title: t.addFailed(p.name), description: (e as Error).message, tone: "danger" });
    }
  };
  const takeOver = () =>
    copy.mutate(
      { season: season.id, team: team.id },
      {
        onSuccess: (r) => toast(copied(r)),
        onError: (e) => toast({ title: t.copyFailed, description: e.message, tone: "danger" }),
      },
    );
  const tone = size < data.minRoster ? "warning" : size > data.maxRoster ? "danger" : "success";
  const headingId = useId();
  return (
    <Card role="region" aria-labelledby={headingId}>
      <CardBody className="flex flex-col gap-4">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <h2 id={headingId} className="font-display text-lg font-semibold">{t.rosterOf(team.name, season.name)}</h2>
          <Badge tone={tone}>{t.rosterSize(size)}</Badge>
          <p className="w-full text-sm text-muted">
            {size < data.minRoster ? t.rosterShort(data.minRoster) : size > data.maxRoster ? t.rosterLong(data.maxRoster) : t.rosterLimits(data.minRoster, data.maxRoster)}
          </p>
        </div>
        <div className="flex flex-col gap-3 sm:flex-row sm:items-end">
          <Combobox
            label={t.addLabel}
            placeholder={t.addPlaceholder}
            empty={t.noMatch}
            options={options}
            onSelect={add}
            className="sm:w-80"
          />
          {!data.seasonImported && (
            <Button variant="secondary" onClick={takeOver} disabled={copy.isPending}>
              <Copy />
              {t.copyTeam}
            </Button>
          )}
        </div>
      </CardBody>
    </Card>
  );
}

const copied = (r: RosterCopy) =>
  r.copied === 0 && r.skipped === 0
    ? { title: t.copiedNothing }
    : { title: t.copied(r.copied), description: r.skipped > 0 ? t.copiedSkipped(r.skipped) : undefined, tone: "success" as const };

function RoleSelect({ player, season }: { player: AdminPlayer; season: Season }) {
  const setRoster = useSetRoster();
  const toast = useToast();
  const undo = useUndo();
  const roster = player.roster!;
  // Show the picked role while it saves, not the old one until the refetch.
  const role = (setRoster.isPending && setRoster.variables?.role) || roster.role;
  return (
    <Select
      label={t.roleFor(player.name)}
      hideLabel
      value={role}
      disabled={setRoster.isPending}
      onValueChange={(v) =>
        setRoster.mutate(
          { id: player.id, season: season.id, team: roster.teamId, role: v as RosterRole },
          {
            onSuccess: () =>
              toast({
                title: t.roleSaved(player.name, de.roles[v as RosterRole]),
                tone: "success",
                action: {
                  label: de.common.undo,
                  onClick: () => undo(setRoster.mutateAsync({ id: player.id, season: season.id, team: roster.teamId, role: roster.role })),
                },
              }),
            onError: (e) => toast({ title: t.roleFailed, description: e.message, tone: "danger" }),
          },
        )
      }
      options={roles.map((r) => ({ value: r, label: de.roles[r] }))}
      size="sm"
    />
  );
}

function CopyDialog({ season, onDone }: { season: Season; onDone: () => void }) {
  const copy = useCopyRosters();
  const toast = useToast();
  return (
    <ConfirmDialog
      title={t.copyAllTitle(season.name)}
      description={t.copyAllHint}
      action={t.copyAllButton}
      tone="primary"
      pending={copy.isPending}
      error={copy.error?.message}
      onConfirm={() =>
        copy.mutate(
          { season: season.id },
          {
            onSuccess: (r) => {
              toast(copied(r));
              onDone();
            },
          },
        )
      }
    />
  );
}
