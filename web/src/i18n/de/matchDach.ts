export const matchDach = {
  matchDach: {
    captainDecider: "Kapitäns-Bo1",
    timedDraw: "Remis (Zeit)",
    timedWin: "Sieg nach Zeit",
    forfeit: (name: string) => `${name} hat aufgegeben`,
    noShow: (team: string) => `${team} ist nicht angetreten.`,
    noShowScore: (tables: number, games: number) => `Gewertet ${tables}:0 Matches und ${games}:0 Spiele, ohne Tische.`,
    noShowOpen: "Wie das Nichtantreten gewertet wird, entscheidet die Ligaleitung noch.",
    games: (a: number, b: number) => `Spiele ${a}:${b}`,
    points: (a: number, b: number) => `Punkte ${a}:${b}`,
    drawn: (n: number) => (n === 1 ? "1 Remis" : `${n} Remis`),
    byGames: "Entschieden nach Spielen",
    byCaptain: (team: string) => `${team} gewinnt das Kapitäns-Bo1`,
    byRuling: "Entschieden durch die Ligaleitung",
    pendingRuling: "Gleichstand im Relegationsduell: Die Entscheidung der Ligaleitung steht noch aus.",
    // Next to a score that doesn't say who won, or why.
    short: {
      games: "nach Spielen",
      captain: "Kapitäns-Bo1",
      ruling: "Ligaentscheid",
      pending_ruling: "Entscheidung offen",
      no_show: "nicht angetreten",
    },
    showRoom: "Spielraum anzeigen",
    hideRoom: "Spielraum ausblenden",
  },
} as const;
