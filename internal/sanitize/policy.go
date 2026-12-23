// Package sanitize turns a database with real league data into one that staging
// can hold: an allowlist of tables and columns, synthetic team and player
// identities, remapped references and fixture logos, with the results, dates and
// decks left as they were played. See docs/staging-export.md.
package sanitize

import (
	"fmt"
	"sort"
	"strings"
)

type rule int

const (
	keep rule = iota + 1
	null
	empty
	teamRef
	playerRef
	teamName
	teamSlug
	teamShort
	teamLogo
	playerName
	playerSlug
	tournamentReport
	tournamentName
	tournamentSlug
	legacyFormat
	mustBeNull
	seasonName
	categoryName
	decklist
)

// copied lists every table the export carries over, with a rule for each
// column. A column missing here fails the export, so a migration that adds one
// has to decide about it before staging sees it.
var copied = map[string]map[string]rule{
	"seasons": {
		"id": keep, "name": seasonName, "starts_on": keep, "is_current": keep, "playoff_divisions": keep,
		"direct_moves": keep, "start_elo": keep, "k_factor": keep, "elo_includes_playoffs": keep,
		"elo_prizes": keep, "source_id": null, "edited_at": keep, "legal_sets": keep, "banned_cards": keep,
		"stream_rate_cents": keep, "max_matches_per_day": keep, "competition_format": legacyFormat,
	},
	"matchdays": {
		"id": keep, "season_id": keep, "no": keep, "date_from": keep, "date_to": keep, "set_no": keep,
		"source_id": null, "edited_at": keep, "report_by": mustBeNull, "extended_by": mustBeNull,
	},
	"teams": {
		"id": teamRef, "slug": teamSlug, "name": teamName, "short": teamShort, "logo_path": teamLogo,
		"logo_scale": keep, "active": keep, "sort_order": keep, "discord": null, "founded": null,
		"source_id": null, "edited_at": keep, "homepage": null, "instagram": null, "twitch": null,
		"youtube": null, "twitter_x": null, "publish_consent_at": null, "publish_consent_by": null,
		"country": keep,
	},
	"season_teams": {
		"season_id": keep, "team_id": teamRef, "division": keep, "is_qualifier": keep, "edited_at": keep,
		"roster_edited_at": keep, "captain_changed_at": keep, "country": keep,
	},
	"players": {
		"id": playerRef, "slug": playerSlug, "name": playerName, "nickname": null, "discord": null,
		"image_path": null, "role": null, "source_id": null, "image_set_at": null, "erased_at": keep,
		"edited_at": keep,
	},
	"rosters": {"season_id": keep, "player_id": playerRef, "team_id": teamRef, "role": keep},
	"matches": {
		"id": keep, "season_id": keep, "matchday_id": keep, "stage": keep, "team_a": teamRef, "team_b": teamRef,
		"scheduled_at": keep, "published": keep, "has_result": keep, "score_a": keep, "score_b": keep,
		"stream_url": null, "vod_url": null, "is_live": keep, "in_review": keep, "featured": keep, "blind_mode": keep,
		"judge_id": null, "source_id": null, "edited_at": keep, "competition_format": legacyFormat,
	},
	"pairings": {
		"match_id": keep, "table_no": keep, "player_a": playerRef, "player_b": playerRef, "deck_a": keep,
		"deck_b": keep, "ink_a": keep, "ink_b": keep,
	},
	"games": {
		"match_id": keep, "table_no": keep, "game_no": keep, "a_on_play": keep, "winner": keep, "awarded": keep,
		"overtime": keep, "recorded_by": null, "recorded_at": keep,
	},
	"deck_submissions": {
		"id": keep, "match_id": keep, "team_id": teamRef, "slot": keep, "player_id": playerRef, "name": null,
		"inks": keep, "list": decklist, "submitted_at": keep, "source_id": null, "submitted_by": null,
		"approved_by": null, "approved_at": keep, "rejected_by": null, "rejected_at": keep, "rejected_reason": null,
	},
	"warning_categories": {
		"id": keep, "name": categoryName, "description": empty, "penalty": keep, "points": keep, "sort_order": keep,
		"active": keep,
	},
	"warnings": {
		"id": keep, "season_id": keep, "team_id": teamRef, "player_id": playerRef, "match_id": keep,
		"category_id": keep, "note": empty, "issued_by": null, "issued_at": keep, "revoked_at": keep,
	},
	"point_deductions": {
		"id": keep, "season_id": keep, "team_id": teamRef, "points": keep, "reason": empty, "warning_id": keep,
		"created_by": null, "created_at": keep,
	},
	"tournaments": {
		"id": keep, "season_id": keep, "slug": tournamentSlug, "name": tournamentName, "starts_at": keep,
		"registration_until": keep,
		"registration_open":  keep, "public": keep, "rounds_total": keep, "round_minutes": keep, "status": keep,
		"info": null, "created_at": keep, "finished_at": keep, "source_id": null,
		"competition_format": legacyFormat, "rating_season_id": mustBeNull,
	},
	"participants": {
		"id": keep, "tournament_id": keep, "team_id": teamRef, "seed": keep, "checked_in_at": keep,
		"dropped_at": keep, "dropped_after": keep, "created_at": keep,
	},
	"rounds": {"tournament_id": keep, "no": keep, "started_at": keep, "timer_ends_at": keep},
	"t_pairings": {
		"id": keep, "tournament_id": keep, "round_no": keep, "table_no": keep, "a_participant": keep,
		"b_participant": keep, "games_a": keep, "games_b": keep, "intentional_draw": keep, "status": keep,
		"report_a": tournamentReport, "report_b": tournamentReport, "confirmed_at": keep, "confirmed_by": null,
	},
	"t_roster": {"participant_id": keep, "player_id": playerRef, "added_at": keep, "new_player": keep},
	"t_decks": {
		"id": keep, "participant_id": keep, "slot": keep, "player_id": playerRef, "name": null, "inks": keep,
		"list": decklist, "submitted_at": keep, "submitted_by": null,
	},
	"sets": {"code": keep, "lorcast_id": keep, "name": keep, "released_at": keep},
	"cards": {
		"id": keep, "set_code": keep, "collector_number": keep, "name": keep, "version": keep, "match_key": keep,
		"cost": keep, "ink": keep, "inkable": keep, "types": keep, "rarity": keep, "core_legality": keep,
		"image_url": keep, "released_at": keep, "max_copies": keep,
	},
}

// excluded tables never leave the source. The export's own database keeps
// whatever the migrations put into them (default pages and warning categories,
// set champs points), which comes from the code, not from the league.
var excluded = map[string]string{
	"meta":                     "the export writes its own",
	"accounts":                 "credentials",
	"account_roles":            "credentials",
	"sessions":                 "sessions",
	"tokens":                   "credentials",
	"audit_log":                "logs",
	"job_runs":                 "logs",
	"notifications_sent":       "logs",
	"page_views":               "logs",
	"settings":                 "integration settings",
	"twitch_channels":          "integration settings",
	"twitch_oauth_states":      "integration settings",
	"streamer_twitch":          "integration settings",
	"player_aliases":           "handles",
	"streamers":                "personal data",
	"streamer_onboarding":      "personal data",
	"streamer_payouts":         "personal data",
	"streamer_slots":           "personal data",
	"streams":                  "streaming history",
	"stream_lore":              "streaming history",
	"caster_links":             "credentials",
	"contact_messages":         "free text",
	"contests":                 "free text",
	"contest_entries":          "personal data and addresses",
	"kit_addresses":            "addresses",
	"team_addresses":           "addresses",
	"team_billing":             "free text",
	"team_managers":            "accounts",
	"onboarding_steps":         "accounts",
	"news":                     "free text",
	"pages":                    "free text",
	"calendar_events":          "free text",
	"community_events":         "free text",
	"community_players":        "personal data",
	"community_results":        "personal data",
	"stores":                   "addresses",
	"set_champs_events":        "free text",
	"set_champs_points":        "the export keeps the migration's defaults",
	"set_champs_top8":          "personal data",
	"sponsors":                 "free text",
	"surveys":                  "free text",
	"survey_responses":         "free text",
	"recruit_links":            "credentials",
	"recruit_applications":     "personal data",
	"judge_questions":          "free text",
	"judge_slots":              "accounts",
	"judge_tests":              "personal data",
	"quali_registrations":      "personal data",
	"match_chat":               "free text",
	"match_timers":             "accounts",
	"room_events":              "source payloads",
	"schedule_proposals":       "accounts",
	"schedule_slots":           "free text",
	"team_staff":               "accounts and personal data",
	"team_deputies":            "accounts",
	"player_accounts":          "accounts",
	"player_attestations":      "attestations",
	"player_photo_consents":    "accounts; photos are dropped",
	"duel_admin_confirmations": "accounts and free text",
}

// unsupported tables hold season 4 (dach2027) results, rosters and calendars
// that the export can't carry over and check yet. They are never copied, and
// a source with rows in any of them is refused, so no result goes missing
// unnoticed.
var unsupported = map[string]string{
	"season_events":               "season 4 calendar",
	"league_transitions":          "season transitions",
	"transition_qualifier_places": "season transitions",
	"transition_ties":             "season transitions",
	"transition_fixtures":         "season transitions",
	"transition_fixture_entries":  "season transitions",
	"dach_results":                "season 4 duel results",
	"dach_result_tables":          "season 4 duel results",
	"dach_result_games":           "season 4 duel results",
	"roster_memberships":          "season 4 rosters",
	"qualifier_bo3_submissions":   "season 4 qualifier results",
	"qualifier_bo3_tables":        "season 4 qualifier results",
	"dach_championships":          "season 4 championship",
}

// copyOrder puts referenced tables first. Foreign keys are off while the
// export writes and checked once it is done, so the order only matters for
// reading the code.
var copyOrder = []string{
	"sets", "cards", "seasons", "matchdays", "teams", "season_teams", "players", "rosters",
	"matches", "deck_submissions", "pairings", "games", "warning_categories", "warnings",
	"point_deductions", "tournaments", "participants", "rounds", "t_pairings", "t_roster", "t_decks",
}

// checkPolicy compares the policy with a schema (table → columns) and
// returns every table or column it doesn't cover.
func checkPolicy(schema map[string][]string) []string {
	var problems []string
	for table, cols := range schema {
		rules, ok := copied[table]
		if !ok {
			_, isExcluded := excluded[table]
			if _, isUnsupported := unsupported[table]; !isExcluded && !isUnsupported {
				problems = append(problems, fmt.Sprintf("table %s is neither copied nor excluded", table))
			}
			continue
		}
		for _, c := range cols {
			if rules[c] == 0 {
				problems = append(problems, fmt.Sprintf("column %s.%s has no rule", table, c))
			}
		}
		for c := range rules {
			if !contains(cols, c) {
				problems = append(problems, fmt.Sprintf("rule for %s.%s, which the schema doesn't have", table, c))
			}
		}
	}
	for _, t := range copyOrder {
		if _, ok := schema[t]; !ok {
			problems = append(problems, fmt.Sprintf("copied table %s is missing from the schema", t))
		}
	}
	sort.Strings(problems)
	return problems
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}
