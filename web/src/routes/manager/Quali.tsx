import { Plus } from "lucide-react";
import { useEffect, useState } from "react";
import { Link } from "react-router";
import { fieldError, formError } from "../../api/client";
import {
  useManagerQuali,
  useQualiAddKnownPlayer,
  useQualiAddPlayer,
  useQualiCandidates,
  useQualiCheckIn,
  useQualiDeckCheck,
  useQualiDeleteDeck,
  useQualiDeletePhoto,
  useQualiPhotoConsent,
  useQualiRemovePlayer,
  useQualiReport,
  useQualiSaveDeck,
  useQualiUpdatePlayer,
  useQualiUploadPhoto,
  type ManagerQuali,
  type QualiDeck,
  type QualiMatch,
  type QualiPlayer,
  type SideReport,
} from "../../api/managerQuali";
import { DangerItem, RowMenu } from "../../features/admin/AdminTable";
import { ConfirmDialog } from "../../features/admin/ConfirmDialog";
import { DialogSwitch, useDialog, type DialogControl } from "../../features/admin/useDialog";
import { onSubmit } from "../../features/AuthCard";
import { InkPair } from "../../features/InkPair";
import { PlayerAvatar } from "../../features/PlayerAvatar";
import { PlayerPhotoDialog } from "../../features/PlayerPhotoDialog";
import { PlayerPicker } from "../../features/PlayerPicker";
import { TextArea } from "../../features/TextArea";
import { de } from "../../i18n/de";
import { formatDateTime } from "../../lib/format";
import { Badge, Button, Card, CardBody, DialogCancel, DialogContent, DropdownMenuItem, DropdownMenuSeparator, EmptyState, Field, FormError, Query, Select, Skeleton, useToast } from "../../ui";
import { useManagerContext } from "./context";
import { IgnoredLines, Problems } from "./deckParts";

const t = de.manager.quali;

type Dialogs = { player: QualiPlayer | null; photo: number; remove: QualiPlayer; deck: { slot: number; deck?: QualiDeck }; deleteDeck: QualiDeck };

const statusTone = { pending: undefined, reported: "warning", conflict: "danger", confirmed: "success" } as const;

// Quali is /manager/quali: the team's part in the qualifier, from check-in and
// decks to reporting each round's result.
export default function Quali() {
  const { slug } = useManagerContext();
  const query = useManagerQuali(slug);
  const dialog = useDialog<Dialogs>();
  return (
    <div className="flex flex-col gap-6">
      <Query query={query} loading={<Skeleton className="h-64" />}>
        {(data) =>
          !data.tournament || !data.participant ? (
            <EmptyState title={t.none} />
          ) : (
            <>
              <Head data={data} />
              <CheckIn slug={slug} data={data} />
              <Matches slug={slug} data={data} />
              <Roster slug={slug} data={data} dialog={dialog} />
              <Decks data={data} dialog={dialog} />
              <DialogSwitch
                dialog={dialog}
                views={{
                  player: (p) => <PlayerDialog slug={slug} player={p ?? undefined} onDone={dialog.close} />,
                  photo: (id) => {
                    const p = data.players.find((x) => x.id === id);
                    return p && <PhotoDialog slug={slug} player={p} />;
                  },
                  remove: (p) => <RemovePlayerDialog slug={slug} player={p} onDone={dialog.close} />,
                  deck: ({ slot, deck }) => <DeckDialog slug={slug} data={data} slot={slot} deck={deck} onDone={dialog.close} />,
                  deleteDeck: (d) => <DeleteDeckDialog slug={slug} deck={d} onDone={dialog.close} />,
                }}
              />
            </>
          )
        }
      </Query>
    </div>
  );
}

function Head({ data }: { data: ManagerQuali }) {
  const x = data.tournament!;
  return (
    <div className="flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between">
      <div className="min-w-0">
        <p className="max-w-prose text-sm text-muted">{t.intro(x.name)}</p>
        {data.standing && data.standing.played > 0 && <p className="mt-1 font-medium">{t.standing(data.standing.rank, data.standing.matchPoints)}</p>}
        {data.participant?.droppedAt && <p className="mt-1 text-sm text-danger">{t.dropped}</p>}
      </div>
      <Button asChild variant="secondary">
        <Link to="/quali-turnier">{t.toLive}</Link>
      </Button>
    </div>
  );
}

function CheckIn({ slug, data }: { slug: string; data: ManagerQuali }) {
  const checkIn = useQualiCheckIn(slug);
  const toast = useToast();
  const at = data.participant?.checkedInAt;
  if (data.tournament!.status !== "setup") return null;
  return (
    <Card aria-label={t.checkInTitle} role="region">
      <CardBody className="flex flex-col gap-3">
        <h2 className="text-xl">{t.checkInTitle}</h2>
        <p className="text-sm text-muted">{t.checkInHint}</p>
        <p className="text-sm">{at ? t.checkedIn(formatDateTime(at) ?? "") : t.notCheckedIn}</p>
        <FormError>{checkIn.error?.message}</FormError>
        {data.canCheckIn && (
          <div>
            <Button
              variant={at ? "secondary" : "primary"}
              disabled={checkIn.isPending}
              onClick={() => checkIn.mutate(!at, { onSuccess: () => !at && toast({ title: t.checkInDone, tone: "success" }) })}
            >
              {at ? t.checkOut : t.checkIn}
            </Button>
          </div>
        )}
      </CardBody>
    </Card>
  );
}

const sideText = (r: SideReport, own: boolean) =>
  r.intentionalDraw ? (own ? t.ownReportId : t.theirReportId) : own ? t.ownReport(r.gamesFor, r.gamesAgainst) : t.theirReport(r.gamesFor, r.gamesAgainst);

function Matches({ slug, data }: { slug: string; data: ManagerQuali }) {
  return (
    <Card aria-label={t.matchesTitle} role="region">
      <CardBody className="flex flex-col gap-3">
        <h2 className="text-xl">{t.matchesTitle}</h2>
        {data.matches.length === 0 ? (
          <p className="text-sm text-muted">{t.noMatches}</p>
        ) : (
          <ul className="flex flex-col divide-y divide-border">
            {[...data.matches].reverse().map((m) => (
              <MatchRow key={m.pairingId} slug={slug} match={m} games={data.tournament!.gamesPerMatch} />
            ))}
          </ul>
        )}
      </CardBody>
    </Card>
  );
}

function MatchRow({ slug, match: m, games }: { slug: string; match: QualiMatch; games: number }) {
  const canReport = m.current && m.opponent !== null && m.status !== "confirmed";
  return (
    <li className="flex flex-col gap-2 py-3">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <span className="font-semibold">{t.round(m.round)}</span>
        {m.table !== null && <span className="text-xs text-muted">{t.table(m.table)}</span>}
        <span className="min-w-0">{m.opponent ? t.against(m.opponent.name) : t.bye}</span>
        {m.opponent && <Badge tone={statusTone[m.status]}>{t.status[m.status]}</Badge>}
        {m.result && m.status === "confirmed" && m.opponent && (
          <span className="font-semibold tabular-nums">{m.result.intentionalDraw ? t.intentionalDraw : t.result(m.result.gamesFor, m.result.gamesAgainst)}</span>
        )}
      </div>
      {m.opponent && m.status !== "confirmed" && (
        <div className="flex flex-col gap-1 text-sm text-muted">
          {m.own && <span>{sideText(m.own, true)}</span>}
          {m.theirs ? <span>{sideText(m.theirs, false)}</span> : <span>{m.theirsIn ? t.theirsIn : t.theirsMissing}</span>}
          {m.status === "conflict" && <span className="text-text">{t.conflictHint}</span>}
        </div>
      )}
      {canReport && <ReportForm slug={slug} match={m} games={games} />}
    </li>
  );
}

function ReportForm({ slug, match, games }: { slug: string; match: QualiMatch; games: number }) {
  const report = useQualiReport(slug);
  const toast = useToast();
  const [gamesFor, setFor] = useState(match.own && !match.own.intentionalDraw ? String(match.own.gamesFor) : "");
  const [gamesAgainst, setAgainst] = useState(match.own && !match.own.intentionalDraw ? String(match.own.gamesAgainst) : "");
  const [id, setId] = useState(match.own?.intentionalDraw ?? false);
  const err = report.error;
  const submit = () =>
    report.mutate(
      { pairing: match.pairingId, gamesFor: id ? 0 : Number(gamesFor), gamesAgainst: id ? 0 : Number(gamesAgainst), intentionalDraw: id },
      { onSuccess: () => toast({ title: t.reported, tone: "success" }) },
    );
  return (
    <form className="flex flex-col gap-3 rounded-xl border border-border bg-surface-2 p-3" onSubmit={onSubmit(submit)}>
      <h3 className="text-sm font-semibold">{t.reportTitle}</h3>
      <p className="text-xs text-muted">{t.reportHint(games)}</p>
      <label className="flex items-center gap-2 text-sm">
        <input type="checkbox" className="size-4 accent-[var(--accent)]" checked={id} onChange={(e) => setId(e.target.checked)} />
        {t.reportId}
      </label>
      {!id && (
        <div className="grid grid-cols-2 gap-3 sm:max-w-sm">
          <Field
            label={t.gamesFor}
            type="number"
            inputMode="numeric"
            min={0}
            max={games}
            required
            value={gamesFor}
            error={fieldError(err, "gamesFor")}
            onChange={(e) => setFor(e.target.value)}
          />
          <Field
            label={t.gamesAgainst}
            type="number"
            inputMode="numeric"
            min={0}
            max={games}
            required
            value={gamesAgainst}
            error={fieldError(err, "gamesAgainst")}
            onChange={(e) => setAgainst(e.target.value)}
          />
        </div>
      )}
      <FormError>{formError(err, ["gamesFor", "gamesAgainst"])}</FormError>
      <div>
        <Button type="submit" disabled={report.isPending || (!id && (gamesFor === "" || gamesAgainst === ""))}>
          {match.own ? t.reportAgain : t.report}
        </Button>
      </div>
    </form>
  );
}

function Roster({ slug, data, dialog }: { slug: string; data: ManagerQuali; dialog: DialogControl<Dialogs> }) {
  const finished = data.tournament!.status === "complete";
  return (
    <Card aria-label={t.rosterTitle} role="region">
      <CardBody className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <h2 className="text-xl">{t.rosterTitle}</h2>
        </div>
        <p className="text-sm text-muted">{data.rosterEditable ? t.rosterHint(data.minPlayers, data.maxPlayers) : t.rosterLocked}</p>
        {data.players.length < data.minPlayers && <p className="text-sm text-danger">{t.rosterShort(data.minPlayers)}</p>}
        {data.rosterEditable && data.players.length < data.maxPlayers && <AddBar slug={slug} dialog={dialog} />}
        <ul className="flex flex-col divide-y divide-border">
          {data.players.map((p) => (
            <li key={p.id} className="flex items-center gap-3 py-2.5">
              <PlayerAvatar slug={p.slug} name={p.name} image={p.photoUrl} className="size-10 shrink-0" />
              <span className="min-w-0 flex-1">
                <span className="block truncate font-medium">{p.name}</span>
                {p.nickname && <span className="block truncate text-sm text-muted">{p.nickname}</span>}
                {p.photoUrl && <span className="block text-xs text-muted">{p.photoConsent ? de.photoConsent.public : de.photoConsent.hidden}</span>}
                {!finished && !p.editable && <span className="block text-xs text-muted">{t.keptElsewhere}</span>}
              </span>
              {!finished && (p.editable || data.rosterEditable) && (
                <RowMenu label={t.playerActions(p.name)}>
                  {p.editable && (
                    <>
                      <DropdownMenuItem onSelect={() => dialog.open("player", p)}>{t.editPlayer}</DropdownMenuItem>
                      <DropdownMenuItem onSelect={() => dialog.open("photo", p.id)}>{t.photo}</DropdownMenuItem>
                    </>
                  )}
                  {data.rosterEditable && (
                    <>
                      {p.editable && <DropdownMenuSeparator />}
                      <DangerItem blocked={p.hasDeck ? t.removeBlocked : undefined} onSelect={() => dialog.open("remove", p)}>
                        {t.removePlayer}
                      </DangerItem>
                    </>
                  )}
                </RowMenu>
              )}
            </li>
          ))}
        </ul>
      </CardBody>
    </Card>
  );
}

function AddBar({ slug, dialog }: { slug: string; dialog: DialogControl<Dialogs> }) {
  const [text, setText] = useState("");
  const candidates = useQualiCandidates(slug, text);
  const add = useQualiAddKnownPlayer(slug);
  return (
    <div className="flex flex-col gap-3 sm:flex-row sm:items-end">
      <PlayerPicker text={text} onTextChange={setText} search={candidates} add={add.mutateAsync} />
      <Button variant="secondary" onClick={() => dialog.open("player", null)}>
        <Plus />
        {t.addPlayer}
      </Button>
    </div>
  );
}

function freeSlot(data: ManagerQuali) {
  const used = new Set(data.decks.map((d) => d.slot));
  for (let s = 1; s <= data.maxPlayers; s++) if (!used.has(s)) return s;
  return null;
}

function Decks({ data, dialog }: { data: ManagerQuali; dialog: DialogControl<Dialogs> }) {
  const slot = freeSlot(data);
  const free = data.players.some((p) => !p.hasDeck);
  return (
    <Card aria-label={t.decksTitle} role="region">
      <CardBody className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <h2 className="text-xl">{t.decksTitle}</h2>
          {data.decksEditable && slot !== null && free && (
            <Button variant="secondary" onClick={() => dialog.open("deck", { slot })}>
              <Plus />
              {t.addDeck}
            </Button>
          )}
        </div>
        <p className="text-sm text-muted">{data.decksEditable ? t.decksHint : t.decksLocked}</p>
        {data.decks.length === 0 ? (
          <p className="text-sm text-muted">{t.noDecks}</p>
        ) : (
          <ul className="flex flex-col divide-y divide-border">
            {data.decks.map((d) => (
              <li key={d.slot} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2.5">
                <span className="font-medium">{d.player.name}</span>
                {d.name && <span className="text-sm text-muted">{d.name}</span>}
                <InkPair combo={d.ink} />
                <span className="text-xs text-muted tabular-nums">{t.cards(d.cardCount)}</span>
                <Badge tone={d.valid ? "success" : "danger"}>{d.valid ? t.valid : t.invalid}</Badge>
                {data.decksEditable && (
                  <span className="ml-auto">
                    <RowMenu label={t.deckActions(d.player.name)}>
                      <DropdownMenuItem onSelect={() => dialog.open("deck", { slot: d.slot, deck: d })}>{t.editDeck}</DropdownMenuItem>
                      <DropdownMenuSeparator />
                      <DangerItem onSelect={() => dialog.open("deleteDeck", d)}>{t.deleteDeck}</DangerItem>
                    </RowMenu>
                  </span>
                )}
              </li>
            ))}
          </ul>
        )}
      </CardBody>
    </Card>
  );
}

const orNull = (s: string) => (s.trim() === "" ? null : s.trim());

function PlayerDialog({ slug, player, onDone }: { slug: string; player?: QualiPlayer; onDone: () => void }) {
  const add = useQualiAddPlayer(slug);
  const update = useQualiUpdatePlayer(slug);
  const toast = useToast();
  const [name, setName] = useState(player?.name ?? "");
  const [nickname, setNickname] = useState(player?.nickname ?? "");
  const save = player ? update : add;
  const err = save.error;
  const dirty = name !== (player?.name ?? "") || nickname !== (player?.nickname ?? "");
  const done = {
    onSuccess: () => {
      toast({ title: t.playerSaved, tone: "success" });
      onDone();
    },
  };
  const submit = () =>
    player ? update.mutate({ id: player.id, name: name.trim(), nickname: orNull(nickname) }, done) : add.mutate({ name: name.trim(), nickname: orNull(nickname) }, done);
  return (
    <DialogContent title={player ? t.playerTitleEdit(player.name) : t.playerTitleNew} description={player ? undefined : t.playerNewHint} dirty={dirty}>
      <form className="flex flex-col gap-4" onSubmit={onSubmit(submit)}>
        <Field label={t.name} required maxLength={60} value={name} error={fieldError(err, "name")} onChange={(e) => setName(e.target.value)} />
        <Field label={t.nickname} maxLength={40} value={nickname} error={fieldError(err, "nickname")} onChange={(e) => setNickname(e.target.value)} />
        <FormError>{formError(err, ["name", "nickname"])}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{de.admin.cancel}</DialogCancel>
          <Button type="submit" disabled={save.isPending}>
            {player ? de.admin.save : de.admin.create}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}

function PhotoDialog({ slug, player }: { slug: string; player: QualiPlayer }) {
  return <PlayerPhotoDialog player={player} upload={useQualiUploadPhoto(slug)} remove={useQualiDeletePhoto(slug)} consent={useQualiPhotoConsent(slug)} />;
}

function RemovePlayerDialog({ slug, player, onDone }: { slug: string; player: QualiPlayer; onDone: () => void }) {
  const remove = useQualiRemovePlayer(slug);
  const toast = useToast();
  return (
    <ConfirmDialog
      title={t.removeTitle(player.name)}
      description={t.removeHint}
      action={t.removePlayer}
      pending={remove.isPending}
      error={remove.error?.message}
      onConfirm={() =>
        remove.mutate(player.id, {
          onSuccess: () => {
            toast({ title: t.removed, tone: "success" });
            onDone();
          },
        })
      }
    />
  );
}

function useDebounced<T>(value: T, ms: number) {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const timer = setTimeout(() => setDebounced(value), ms);
    return () => clearTimeout(timer);
  }, [value, ms]);
  return debounced;
}

function CheckResult({ slug, list }: { slug: string; list: string }) {
  const check = useQualiDeckCheck(slug, useDebounced(list, 400));
  if (list.trim() === "") return null;
  const c = check.data;
  return (
    <div role="status" className="flex flex-col gap-2 rounded-xl border border-border bg-surface-2 p-3 text-sm">
      {!c ? (
        <p className="text-muted">{check.error?.message ?? de.manager.decks.checking}</p>
      ) : (
        <>
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <Badge tone={c.valid ? "success" : "danger"}>{c.valid ? t.valid : t.invalid}</Badge>
            <span className="tabular-nums">{t.cards(c.total)}</span>
            <InkPair combo={c.ink} />
          </div>
          <Problems problems={c.problems} />
          <IgnoredLines lines={c.ignored} />
        </>
      )}
    </div>
  );
}

const deckFields = ["player", "name", "list"];

function DeckDialog({ slug, data, slot, deck, onDone }: { slug: string; data: ManagerQuali; slot: number; deck?: QualiDeck; onDone: () => void }) {
  const save = useQualiSaveDeck(slug);
  const toast = useToast();
  const initial = { player: deck ? String(deck.player.id) : "", name: deck?.name ?? "", list: deck?.list ?? "", force: false };
  const [form, setForm] = useState(initial);
  const set = <K extends keyof typeof form>(key: K, value: (typeof form)[K]) => setForm((f) => ({ ...f, [key]: value }));
  const dirty = JSON.stringify(form) !== JSON.stringify(initial);
  const taken = new Set(data.decks.filter((d) => d.slot !== slot).map((d) => d.player.id));
  const players = data.players.filter((p) => !taken.has(p.id));
  const err = save.error;
  const submit = () =>
    save.mutate(
      { slot, player: Number(form.player), name: form.name.trim(), list: form.list, ...(form.force ? { force: true } : {}) },
      {
        onSuccess: () => {
          toast({ title: de.manager.decks.saved, tone: "success" });
          onDone();
        },
      },
    );
  return (
    <DialogContent title={t.deckTitle} description={t.decksHint} className="max-h-[calc(100dvh-2rem)] max-w-2xl overflow-y-auto" dirty={dirty}>
      <form className="flex flex-col gap-4" onSubmit={onSubmit(submit)}>
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="flex flex-col gap-1">
            {players.length === 0 ? (
              <p className="text-sm text-muted">{t.noFreePlayer}</p>
            ) : (
              <Select
                label={de.manager.decks.player}
                placeholder={de.manager.decks.pickPlayer}
                value={form.player}
                onValueChange={(v) => set("player", v)}
                options={players.map((p) => ({ value: String(p.id), label: p.name }))}
                className="w-full"
              />
            )}
            {fieldError(err, "player") && (
              <p role="alert" className="text-xs text-danger">
                {fieldError(err, "player")}
              </p>
            )}
          </div>
          <Field label={de.manager.decks.name} maxLength={60} value={form.name} error={fieldError(err, "name")} onChange={(e) => set("name", e.target.value)} />
        </div>
        <TextArea
          label={de.manager.decks.list}
          rows={12}
          spellCheck={false}
          autoCapitalize="off"
          autoCorrect="off"
          className="[&_textarea]:font-mono [&_textarea]:text-sm"
          value={form.list}
          error={fieldError(err, "list")}
          onChange={(e) => set("list", e.target.value)}
        />
        <CheckResult slug={slug} list={form.list} />
        {data.canForce && (
          <label className="flex items-start gap-2 text-sm">
            <input type="checkbox" className="mt-0.5 size-4 accent-[var(--accent)]" checked={form.force} onChange={(e) => set("force", e.target.checked)} />
            <span>
              {de.manager.decks.force}
              <span className="block text-xs text-muted">{de.manager.decks.forceHint}</span>
            </span>
          </label>
        )}
        <FormError>{formError(err, deckFields)}</FormError>
        <div className="flex justify-end gap-2">
          <DialogCancel>{de.admin.cancel}</DialogCancel>
          <Button type="submit" disabled={save.isPending || form.player === "" || form.list.trim() === ""}>
            {de.manager.decks.save}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}

function DeleteDeckDialog({ slug, deck, onDone }: { slug: string; deck: QualiDeck; onDone: () => void }) {
  const remove = useQualiDeleteDeck(slug);
  const toast = useToast();
  return (
    <ConfirmDialog
      title={t.deleteDeckTitle(deck.player.name)}
      description={t.deleteDeckHint}
      action={t.deleteDeck}
      pending={remove.isPending}
      error={remove.error?.message}
      onConfirm={() =>
        remove.mutate(deck.slot, {
          onSuccess: () => {
            toast({ title: t.deckDeleted, tone: "success" });
            onDone();
          },
        })
      }
    />
  );
}
