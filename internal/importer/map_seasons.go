package importer

import (
	"fmt"
	"slices"
	"time"
)

func (m *mapper) mapSeasons() {
	for _, s := range m.snap.Seasons {
		row := SeasonRow{ID: int64(s), SourceID: fmt.Sprintf("season:%d", s), Name: fmt.Sprintf("Saison %d", s),
			IsCurrent: s == m.snap.CurrentSeason, PlayoffDivisions: 2, DirectMoves: 2,
			StartElo: 1200, KFactor: 32, EloIncludesPlayoffs: true}
		if s <= m.opt.OldRulesThrough {
			row.PlayoffDivisions, row.DirectMoves = 1, 1
		}
		if elo := m.snap.Elo[s]; elo != nil {
			if elo.StartElo > 0 {
				row.StartElo = elo.StartElo
			}
			if elo.KFactor > 0 {
				row.KFactor = elo.KFactor
			}
			row.EloIncludesPlayoffs = elo.IncludesPlayoffs
		} else {
			m.warn("%s has no ELO list, default ELO settings used", row.SourceID)
		}
		for _, md := range m.matchdays {
			if md.SeasonID == row.ID && md.DateFrom != nil && (row.StartsOn == nil || *md.DateFrom < *row.StartsOn) {
				row.StartsOn = md.DateFrom
			}
		}
		m.plan.Seasons = append(m.plan.Seasons, row)
	}
}

func (m *mapper) regularMatchday(l MatchListing) (string, bool) {
	if l.StageLabel != nil && *l.StageLabel != "" {
		return "", false
	}
	no, ok := l.Spieltag.Int()
	if !ok {
		return "", false
	}
	return fmt.Sprintf("matchday:%d:%d", l.Season, no), true
}

func (m *mapper) mapMatchdays() {
	seasons := map[int]bool{}
	for _, s := range m.snap.Seasons {
		seasons[s] = true
	}
	add := func(season, no int) *MatchdayRow {
		id := fmt.Sprintf("matchday:%d:%d", season, no)
		if m.matchdays[id] == nil {
			m.matchdays[id] = &MatchdayRow{SourceID: id, SeasonID: int64(season), No: no}
		}
		return m.matchdays[id]
	}

	matchDates := map[string][]string{}
	for _, l := range m.snap.Matches {
		id, ok := m.regularMatchday(l)
		if !ok || !seasons[l.Season] {
			continue
		}
		no, _ := l.Spieltag.Int()
		if no <= 0 {
			continue
		}
		add(l.Season, no)
		if l.MatchDate != nil {
			if t, err := parseOriginalTime(*l.MatchDate); err == nil {
				matchDates[id] = append(matchDates[id], t.In(originalZone).Format(time.DateOnly))
			}
		}
	}

	entries := map[string]int{}
	for _, e := range m.snap.Calendar {
		no, ok := e.Spieltag.Int()
		if e.Type != "matchday" || e.Season == nil || !seasons[*e.Season] || !ok || no <= 0 {
			continue
		}
		md := add(*e.Season, no)
		entries[md.SourceID]++
		from := dateOnly(e.Date)
		to := from
		if e.EndDate != nil && *e.EndDate != "" {
			to = dateOnly(*e.EndDate)
		}
		if md.DateFrom == nil || from < *md.DateFrom {
			md.DateFrom = &from
		}
		if md.DateTo == nil || to > *md.DateTo {
			md.DateTo = &to
		}
	}

	for _, s := range m.snap.Seasons {
		st := m.snap.Stats[s]
		if st == nil {
			continue
		}
		sets := slices.SortedFunc(slices.Values(st.AvailableSets), func(a, b SetSpieltage) int { return a.SetNumber - b.SetNumber })
		for _, set := range sets {
			for _, no := range set.Spieltage {
				if no <= 0 {
					continue
				}
				md := add(s, no)
				if md.SetNo != nil {
					if *md.SetNo != set.SetNumber {
						m.warn("%s is in sets %d and %d; set %d used", md.SourceID, *md.SetNo, set.SetNumber, *md.SetNo)
					}
					continue
				}
				n := set.SetNumber
				md.SetNo = &n
			}
		}
	}

	for id, md := range m.matchdays {
		switch n := entries[id]; {
		case n > 1:
			m.warn("%s has %d calendar entries, merged", id, n)
		case n == 0:
			dates := matchDates[id]
			if len(dates) == 0 {
				m.warn("%s is not in the calendar and its matches have no dates", id)
				continue
			}
			from, to := slices.Min(dates), slices.Max(dates)
			md.DateFrom, md.DateTo = &from, &to
			m.warn("%s is not in the calendar, dated by its matches", id)
		}
	}
}

func (m *mapper) mapStandings() {
	for _, s := range m.snap.Seasons {
		for _, div := range []int{1, 2} {
			st := m.snap.Standings[s][div]
			if st == nil {
				continue
			}
			for _, r := range st.Rows {
				if m.demoTeams[r.Team] {
					continue
				}
				team := m.team(r.Team)
				if prev := m.seasonTeams[seasonTeamKey{int64(s), team}]; prev != nil && prev.Division != div {
					m.warn("%s is in the tables of divisions %d and %d in season %d", team, prev.Division, div, s)
				}
				m.seasonTeam(int64(s), team, div, false, "")
			}
		}
	}
}
