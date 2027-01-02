# Inkwell design guide: "Sternstunde"

*Ink, starlight and a touch of magic.*

The design language and UX direction for the whole site, public pages and dashboards.

The mockups live on the design canvas: https://claude.ai/artifact/RkxNvW5opaF8VDyaxUzEmk (boards: design language, navigation, Home, Tabelle, Match live, team page, admin results, phone home). It is private; share it from its Share menu if others need it.

## Principles

1. **Magic in moderation.** Glow and sparkle only where something happens: a live match, a win, a promotion. Everything else stays calm and readable.
2. **Data in the spotlight.** Tables, results and decks are the stage. Numbers are always `tabular-nums` and never dimmed.
3. **Every ink shines.** The six inks carry colour *and* shape *and* name, so a deck reads at a glance without colour vision.
4. **One path, three clicks.** Next match, your own team, the table: reachable from anywhere in at most three steps. ⌘K finds everything.

The magic is our own vocabulary (night sky, gilded card edges, sparkles, ink gems). No Disney or Lorcana logos, characters, card frames or official ink symbols; the footer says the site is a fan project, not affiliated with Disney or Ravensburger.

## Colour

Dark mode comes first and is the default for every visitor, whatever their device is set to; "Farbschema" in the header (on phones too) switches to light or to the device's setting. Light mode is "Morgenpapier" (morning paper): ink on warm paper, not the night sky inverted. Its accent is ink blue, and gold is only trim. Every value goes through `contrast.test.ts`.

| Role | Dark | Light | Notes |
|---|---|---|---|
| `--bg` | `#0B0F2A` Mitternacht | `#F6EFE1` Papier | page; dark gets the starfield, light a gold wash and ink specks |
| `--surface` | `#121842` Tiefblau | `#FFFDF8` | cards, panels |
| `--surface-2` | `#1A2154` Dämmerung | `#EFE6D3` | raised, hover, selected |
| `--border` | `#3A3F7A` Silberfaden | `#D9CDB3` | hairlines; quieter dividers `#22285C` |
| `--text` | `#EEF0FF` Sternweiß | `#1B1838` | |
| `--muted` | `#A7ADD6` Mondgrau | `#4A4566` | secondary text; `#C9CDF0` for body copy on dark |
| `--accent` | `#E9C46A` Sternenlicht | `#2D2A80` Tintenblau | hover `#F3D58A`; text on gold `#1A1440`, on ink blue `#FDF6E3` |
| `--gold` | `#E9C46A` | `#B8891F` | trim only, never text: the brand's sparkle, the frame's inner line, the glow |
| `--glow` | `#2A2470` Polarlicht | `#F6E5B6` Morgenlicht | only as a radial glow behind hero and live |
| live | `#FF6B8B` dot, `#FF9DB1` on `#3A1730` | | the LIVE pill and banner |
| win | `#6FE3B7` on `#12382F` | | |
| draw | `#C9CDF0` on `#2E2A55` | | |
| loss | `#FF9DB1` on `#3B1B26` | | |
| overtime / warning | `#F3D58A` on `#3A3016` | | also the point-deduction marker |

Gold is the single accent in dark mode; in light mode ink blue takes that role (buttons, links, markers) and gold stays as trim. It is not the original's black-and-gold look: the ground is indigo, and gold appears in small doses (primary button, active marker, the frame's inner line, playoff zone).

### The six inks

| Ink | Dark | Soft (dark) | Light |
|---|---|---|---|
| Bernstein (amber) | `#F4A640` | `#3A2A12` | `#9A5700` |
| Amethyst | `#B98CF5` | `#2C2140` | `#7A3FB8` |
| Smaragd (emerald) | `#4FD1A0` | `#12302A` | `#11704F` |
| Rubin (ruby) | `#F2708A` | `#3A1820` | `#B0213C` |
| Saphir (sapphire) | `#6FA8FF` | `#142A45` | `#1D5AA6` |
| Stahl (steel) | `#B4C0D0` | `#232A36` | `#4C596A` |

An ink is shown as a faceted gem (a kite: `M24 3 41 20 24 45 7 20Z` in a 48 box, the top facet in the full colour, a white highlight at 35 %). A pair overlaps the second gem by about half, outlined in the surface colour, followed by the names ("Amethyst · Rubin"). Never colour alone.

Team monograms without a logo use an ink's soft colour as the tile and its dark colour as the letters.

## Type

- **Display:** *Fraunces*, `SOFT` 100, weight 500–600. Italic, often in gold, for names and moments ("Glimmer *Gang*", "wird *Geschichte* geschrieben").
- **UI and body:** *Plus Jakarta Sans* 400–700 (replaces Inter).
- **Labels:** 12 px, 600, uppercase, letter-spacing 0.14em.
- **Numbers:** `tabular-nums` everywhere; scores in Fraunces 600.
- Scale: display 56–84, page title 56, section 28–32, card title 20–24, body 15–18, small 13.

## Motifs (use sparingly)

- **Funke (sparkle):** a four-point star. Marks a win, a promotion, something new. At most one per view.
- **Goldrahmen (gold frame):** a double hairline like a card's edge: `border: 1px solid var(--border)` plus `box-shadow: inset 0 0 0 4px <surface>, inset 0 0 0 5px <gold at 18 %>`. Gold at about 33–55 % for the featured card (live match, focus). For cards and panels, not for every row.
- **Sternenfeld (starfield):** a few tiny radial-gradient dots tiled at about 520 px on the page background. In light mode the same dots are faint ink specks, under a gold wash at the top left of the page; the hero cards glow in the same warm tone.
- **Glimmen (glow):** a soft light for focus, the primary button and live (`0 0 24px <gold at 27 %>`), 150–200 ms.

Not used: gradient washes across cards, coloured left-border cards, emoji.

## Components

- **Radius** 12 px on cards and inputs, 16 px on framed panels, pills at 999 px. Touch targets at least 44 px.
- **Buttons:** primary is a gold pill with dark text and a glow; secondary is a surface-2 pill with a border; tertiary is gold text ("Alle Spiele →").
- **Status pills:** LIVE (with a glowing dot), Sieg, Remis, Niederlage, Overtime.
- **Form:** five 26 px rounded squares with S / R / N letters, so the form doesn't depend on colour.
- **Standings row:** position in Fraunces (gold in the playoff zone), a 3 px inset bar on the left for the zone (gold for playoffs, `#FF6B8B` for relegation), the deduction as a small "−1" warning pill.
- **Match card:** division and time on top, both teams with monograms, the score in the middle in Fraunces.
- **Live scoreboard (Match):** large crests and score under a glow, a step indicator (Decks eingereicht → Aufgedeckt → Geprüft → Spiele laufen → Beendet), and one framed card per table with both inks and each game's play/draw and result. The running table gets the stronger gold frame.
- **Seating (Season 4 room):** a grid with a row per table and a column per team, so a pairing reads across. Every seated player shows their inks, the seat to fill has the accent border, and each team's players without a seat are listed below with their inks. The panel comes first during that step, below the result of the die roll: who won in words, the winner's die larger with an accent border and a "Gewonnen" badge. Once the tables play, one line above them keeps the result.
- **Inputs:** surface-dark field; on focus a gold border plus a 4 px gold ring at 15 %.
- **Admin:** the same palette without the starfield or glow, a grouped sidebar (Spielbetrieb, Liga, Inhalte, System) with a count badge, segmented controls for game winners, an unpublished banner, and a sticky save bar ("Ergebnis veröffentlichen", Verwerfen, Speichern).

## Motion

- Hover: glow in 150 ms, nothing jumps.
- Page change: fade plus 8 px, 220 ms.
- Result entered or win: one sparkle, 600 ms, once.
- `prefers-reduced-motion`: everything static.

## Navigation

**Four sections in the header**, each with a mega-menu (Radix Navigation Menu: Tab, arrows, Esc, `aria-current` on the active section):

| Section | Contents |
|---|---|
| Liga | Tabelle, Spieltage & Ergebnisse, Kalender, Playoffs, Teams, Spieler, Streamer-Team, Rückblick; also Regelwerk and Mitmachen |
| Decks & Statistik | Decklisten, Tinten-Meta, Overtime, ELO-Ranking |
| Turniere | Qualifikation, Quali-Turnier, Set Champs |
| News | direct link (matchday recaps and posts) |

Über uns, Partner, Sponsoren, Mediakit, Impressum and Datenschutz stay in the footer. New phases go into a section; the bar doesn't grow. The Liga mega-menu has three columns (Wettbewerb, Planen, Menschen) with a one-line description per link, plus a "Als Nächstes für dich" card for the next match.

**Wayfinding rules:**

1. **⌘K finds everything:** teams, players, matches, decks, pages, grouped. With a role it also lists actions ("Ergebnis eintragen", "Spieler einladen", `>` filters to actions). On phones it's the search button at the top right.
2. **"Mein Team":** one click on a team page marks it as yours (stored in `localStorage`, no account). Then the header shows a "Mein Team" shortcut, Home shows that team's next match first, and the phone gets a tab for it.
3. **Live is always one click away:** while a match runs, a banner sits above every public page. With several live matches it offers a choice, not a carousel.
4. **Breadcrumbs, tabs and neighbours:** detail pages have a breadcrumb, sub-tabs with their own URL (team: Übersicht, Spielplan, Decks, Historie), and previous/next links (matchday, match). Every team, player and ink combo is a link.
5. **The season sticks:** the chosen season is in the URL (`?saison=1`) and carries over when clicking on; a notice shows when it isn't the current one.
6. **One place for "Mein Bereich":** visitors see a quiet "Anmelden" pill at the header's right end (only the icon on phones; the footer links it too). Logged in, the account menu lists every dashboard the roles allow (Manager, Judge, Streamer, Admin). Dashboards use the grouped sidebar.
7. **Phones:** a bottom tab bar (Start, Tabelle, Kalender, Mein Team, Mehr). "Mehr" opens all sections as a sheet, with the info pages at its end.
8. **Keyboard and screen readers:** "Zum Inhalt springen" as the first link; menus fully keyboard-operable.

## Pages

- **Home:** hero for the current matchday with the featured live match (pairings and running score), today's matches, the table excerpt with a division switch, player of the matchday, the season's ink meta, news.
- **Tabelle:** title, the division with "Nach Spieltag N von M" (or how many of the matchday's matches are played), season select and division tabs, the full table (S/R/N, games, difference, form, points, zones, deductions) with a legend that states the tie-breaks; a side column with the next matchday and the ICS link.
- **Match:** see the live scoreboard above; side column with the stream (click to load), head-to-head and the revealed decklists.
- **Team:** banner with a large crest, division, founding year and Discord; tabs; stat tiles (position, record, games, favourite ink); roster cards (games, win rate, ELO); fixtures; the position-by-matchday chart.

## Matchday dates

Where a match's date is agreed, its matchday stands with its first and last day and their weekdays ("Spieltag 7 Mo., 30.11. – So., 13.12.2026"), marked "läuft" while it runs: in a team's list of dates, on the match's own page and in the reminder on the team's start page. A postponed match that still needs a date shows the makeup week too. The forms for availability (teams, judges, streamers) list the running and the coming matchdays, and the hint of the date field says which days it takes. Lists of matches on the dashboards name the days only for a match without a date. The selects and the preview of the admin's match schedule show them without weekdays.

## Layout and accessibility

A 16 px gutter and no horizontal page scroll at 375 px, tables drop columns rather than becoming cards, every text/background pair passes WCAG AA, no dimming with `opacity`.
