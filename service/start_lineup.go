package service

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/swimresults/service-core/misc"
	"github.com/swimresults/start-service/dto"
	"github.com/swimresults/start-service/model"
)

// ErrLineupInvalid: the request itself is wrong (400).
var ErrLineupInvalid = errors.New("invalid lineup")

// ErrLineupConflict: the request is valid, but applying it would lose data (409).
var ErrLineupConflict = errors.New("lineup conflict")

var styleKeyPattern = regexp.MustCompile(`^[A-Z_]{1,32}$`)

// lineupPlan is what SetHeatLineup writes: changed existing starts, new starts and starts to delete.
type lineupPlan struct {
	Update []model.Start
	Create []model.Start
	Delete []model.Start
}

func normalizedName(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), " "))
}

func sameNameAndYear(start model.Start, entry dto.HeatLineupEntry) bool {
	if entry.AthleteName == "" || normalizedName(start.AthleteName) != normalizedName(entry.AthleteName) {
		return false
	}
	return entry.AthleteYear == 0 || start.AthleteYear == 0 || start.AthleteYear == entry.AthleteYear
}

// hasResults is true if the start has any result besides the registration time.
func hasResults(start model.Start) bool {
	for _, r := range start.Results {
		if r.ResultType != "registration" {
			return true
		}
	}
	return false
}

func validateLineup(entries []dto.HeatLineupEntry) error {
	lanes := map[int]bool{}
	athletes := map[string]bool{}
	for i, e := range entries {
		if e.Lane < 0 {
			return fmt.Errorf("%w: entry %d: lane must not be negative", ErrLineupInvalid, i)
		}
		if e.Style != "" && !styleKeyPattern.MatchString(e.Style) {
			return fmt.Errorf("%w: entry %d: invalid style '%s'", ErrLineupInvalid, i, e.Style)
		}
		if e.Athlete.IsZero() && strings.TrimSpace(e.AthleteName) == "" {
			return fmt.Errorf("%w: entry %d: athlete or athlete_name is required", ErrLineupInvalid, i)
		}
		if lanes[e.Lane] {
			return fmt.Errorf("%w: lane %d is used twice", ErrLineupInvalid, e.Lane)
		}
		lanes[e.Lane] = true

		key := "id:" + e.Athlete.Hex()
		if e.Athlete.IsZero() {
			key = fmt.Sprintf("name:%s/%d", normalizedName(e.AthleteName), e.AthleteYear)
		}
		if athletes[key] {
			return fmt.Errorf("%w: athlete in lane %d is listed twice", ErrLineupInvalid, e.Lane)
		}
		athletes[key] = true
	}
	return nil
}

// planHeatLineup compares the heat's existing starts with the desired line-up. Pure, so it can be tested without a
// database. Existing starts are matched by athlete id first, then by name and year.
func planHeatLineup(meeting string, event, heat int, existing []model.Start, entries []dto.HeatLineupEntry) (lineupPlan, error) {
	if err := validateLineup(entries); err != nil {
		return lineupPlan{}, err
	}

	matched := make([]int, len(entries)) // index into existing, -1 = new
	used := make([]bool, len(existing))
	for i := range matched {
		matched[i] = -1
	}
	match := func(by func(model.Start, dto.HeatLineupEntry) bool) {
		for i, e := range entries {
			if matched[i] >= 0 {
				continue
			}
			for j, s := range existing {
				if !used[j] && by(s, e) {
					matched[i], used[j] = j, true
					break
				}
			}
		}
	}
	match(func(s model.Start, e dto.HeatLineupEntry) bool {
		return !e.Athlete.IsZero() && s.Athlete == e.Athlete
	})
	match(sameNameAndYear)

	var plan lineupPlan
	var blocked []string
	for j, s := range existing {
		if used[j] {
			continue
		}
		if hasResults(s) {
			blocked = append(blocked, fmt.Sprintf("%s (lane %d)", s.AthleteName, s.Lane))
			continue
		}
		plan.Delete = append(plan.Delete, s)
	}
	if len(blocked) > 0 {
		return lineupPlan{}, fmt.Errorf("%w: starts with results can't be removed: %s", ErrLineupConflict, strings.Join(blocked, ", "))
	}

	for i, e := range entries {
		if matched[i] < 0 {
			plan.Create = append(plan.Create, model.Start{
				Meeting:         meeting,
				Event:           event,
				HeatNumber:      heat,
				Lane:            e.Lane,
				Athlete:         e.Athlete,
				AthleteName:     strings.TrimSpace(e.AthleteName),
				AthleteYear:     e.AthleteYear,
				AthleteTeam:     e.AthleteTeam,
				AthleteTeamName: e.AthleteTeamName,
				Style:           e.Style,
			})
			continue
		}

		s := existing[matched[i]]
		changed := s.Lane != e.Lane || s.Style != e.Style
		s.Lane, s.Style = e.Lane, e.Style
		fill := func(empty bool, set func()) {
			if empty {
				set()
				changed = true
			}
		}
		fill(s.Athlete.IsZero() && !e.Athlete.IsZero(), func() { s.Athlete = e.Athlete })
		fill(s.AthleteName == "" && e.AthleteName != "", func() { s.AthleteName = strings.TrimSpace(e.AthleteName) })
		fill(s.AthleteYear == 0 && e.AthleteYear != 0, func() { s.AthleteYear = e.AthleteYear })
		fill(s.AthleteTeam.IsZero() && !e.AthleteTeam.IsZero(), func() { s.AthleteTeam = e.AthleteTeam })
		fill(s.AthleteTeamName == "" && e.AthleteTeamName != "", func() { s.AthleteTeamName = e.AthleteTeamName })
		if changed {
			plan.Update = append(plan.Update, s)
		}
	}
	return plan, nil
}

// SetHeatLineup makes the heat's starts match the given line-up: matched starts get the new lane and style, missing
// ones are created, the rest are deleted. Refuses (ErrLineupConflict) to delete starts that have results. Creates the
// heat document if it doesn't exist. Returns the heat's starts afterwards.
func SetHeatLineup(meeting string, event, heat int, entries []dto.HeatLineupEntry) ([]model.Start, error) {
	if meeting == "" || event <= 0 || heat <= 0 {
		return nil, fmt.Errorf("%w: meeting, event and heat are required", ErrLineupInvalid)
	}

	existing, err := GetStartsByMeetingAndEventAndHeat(meeting, event, heat)
	if err != nil {
		return nil, err
	}
	plan, err := planHeatLineup(meeting, event, heat, existing, entries)
	if err != nil {
		return nil, err
	}

	if _, _, err := ImportHeat(model.Heat{Meeting: meeting, Event: event, Number: heat}); err != nil {
		return nil, fmt.Errorf("could not create heat: %w", err)
	}
	for _, s := range plan.Delete {
		if err := RemoveStartById(s.Identifier); err != nil {
			return nil, fmt.Errorf("could not delete start of %s: %w", s.AthleteName, err)
		}
	}
	for _, s := range plan.Update {
		if _, err := UpdateStart(s); err != nil {
			return nil, fmt.Errorf("could not update start of %s: %w", s.AthleteName, err)
		}
	}
	for _, s := range plan.Create {
		s.AthleteAlias = misc.Aliasify(s.AthleteName)
		if _, err := AddStart(s); err != nil {
			return nil, fmt.Errorf("could not create start of %s: %w", s.AthleteName, err)
		}
	}

	if len(plan.Delete)+len(plan.Update)+len(plan.Create) > 0 {
		fmt.Printf("lineup %s/%d/%d: %d created, %d updated, %d deleted\n", meeting, event, heat,
			len(plan.Create), len(plan.Update), len(plan.Delete))
	}
	return GetStartsByMeetingAndEventAndHeat(meeting, event, heat)
}
