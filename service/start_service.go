package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/swimresults/service-core/misc"
	"github.com/swimresults/start-service/dto"
	"github.com/swimresults/start-service/model"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

var collection *mongo.Collection

func startService(database *mongo.Database) {
	collection = database.Collection("start")
}

// startOrder: event, heat, lane; "_id" keeps the order of starts without heat and lane the same in every request
var startOrder = bson.D{{"event", 1}, {"heat", 1}, {"lane", 1}, {"_id", 1}}

var startNotFoundError = "no start found"

// ErrStartNotFound is returned if a result belongs to no start of the meeting, e.g. because the lane is empty
var ErrStartNotFound = errors.New("start with given information not found")

func getStartsByBsonDocument(d interface{}, fetchDelay bool) ([]model.Start, error) {

	queryOptions := options.FindOptions{}
	queryOptions.SetSort(startOrder)

	return getStartsByBsonDocumentWithOptions(d, &queryOptions, fetchDelay)
}

func getStartsByBsonDocumentWithOptions(d interface{}, queryOptions *options.FindOptions, fetchDelay bool) ([]model.Start, error) {
	var starts []model.Start

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cursor, err := collection.Find(ctx, d, queryOptions)
	if err != nil {
		return []model.Start{}, err
	}
	defer cursor.Close(ctx)

	for cursor.Next(ctx) {
		var start model.Start
		cursor.Decode(&start)
		starts = append(starts, start)
	}

	if err := cursor.Err(); err != nil {
		return []model.Start{}, err
	}

	if err := addHeatsAndDisqualifications(starts, fetchDelay); err != nil {
		return []model.Start{}, err
	}
	return starts, nil
}

func getStartByBsonDocument(d interface{}) (model.Start, error) {

	queryOptions := options.FindOptions{}
	queryOptions.SetSort(startOrder)

	return getStartByBsonDocumentWithOptions(d, &queryOptions)
}

func getStartByBsonDocumentWithOptions(d interface{}, queryOptions *options.FindOptions) (model.Start, error) {
	starts, err := getStartsByBsonDocumentWithOptions(d, queryOptions, true)

	if err != nil {
		return model.Start{}, err
	}

	if len(starts) > 0 {
		return starts[0], nil
	}

	return model.Start{}, errors.New(startNotFoundError)
}

func GetStartById(id primitive.ObjectID) (model.Start, error) {
	return getStartByBsonDocument(bson.D{{"_id", id}})
}

func GetStarts() ([]model.Start, error) {
	return getStartsByBsonDocument(bson.D{}, false)
}

func GetStartsAmount() (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	count, err := collection.CountDocuments(ctx, bson.D{})
	if err != nil {
		return 0, err
	}
	return int(count), nil
}

func GetStartsAmountByMeeting(meeting string) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	count, err := collection.CountDocuments(ctx, bson.D{{"meeting", meeting}})
	if err != nil {
		return 0, err
	}
	return int(count), nil
}

func GetStartsByMeeting(meeting string) ([]model.Start, error) {
	return getStartsByBsonDocument(bson.D{{"meeting", meeting}}, false)
}

func GetStartsByMeetingAndAthlete(meeting string, athlete primitive.ObjectID) ([]model.Start, error) {
	starts, err := getStartsByBsonDocument(bson.D{{"meeting", meeting}, {"athlete", athlete}}, true)
	if err != nil {
		return []model.Start{}, err
	}

	sort.SliceStable(starts, func(i, j int) bool {
		return starts[i].Heat.StartEstimation.Before(starts[j].Heat.StartEstimation)
	})
	return starts, nil
}

func GetStartsByMeetingAndEvent(meeting string, event int) ([]model.Start, error) {
	return getStartsByBsonDocument(bson.D{{"meeting", meeting}, {"event", event}}, true)
}

func GetStartsByMeetingAndEventAndHeat(meeting string, event int, heat int) ([]model.Start, error) {
	return getStartsByBsonDocument(bson.D{{"meeting", meeting}, {"event", event}, {"heat", heat}}, true)
}

func GetStartByMeetingAndEventAndHeatAndLane(meeting string, event int, heat int, lane int) (model.Start, error) {
	return getStartByBsonDocument(
		bson.D{
			{"meeting", meeting},
			{"event", event},
			{"heat", heat},
			{"lane", lane},
		},
	)
}

func GetStartByMeetingAndEventAndAthleteMeetingId(meeting string, event int, athleteMeetingId int) (model.Start, error) {
	return getStartByBsonDocument(bson.D{
		{"meeting", meeting},
		{"event", event},
		{"athlete_meeting_id", athleteMeetingId},
	})
}

// findStartByAthleteName finds the start of an athlete in an event by the whole name and the year of birth. If several athletes
// have the same name and year, the one of the same team is preferred. If one of the years is missing, the team has to match.
func findStartByAthleteName(start model.Start) (model.Start, bool, error) {
	name := start.AthleteName
	if hasComma, first, last := misc.ExtractNames(name); hasComma {
		name = first + " " + last
	}

	or := bson.A{bson.M{"athlete_name": bson.M{"$regex": "^" + regexp.QuoteMeta(name) + "$", "$options": "i"}}}
	if alias := misc.Aliasify(name); alias != "" {
		or = append(or, bson.M{"athlete_alias": alias})
	}
	candidates, err := getStartsByBsonDocument(bson.M{
		"meeting":  start.Meeting,
		"event":    start.Event,
		"is_relay": bson.M{"$ne": true},
		"$or":      or,
	}, true)
	if err != nil {
		return model.Start{}, false, err
	}

	var best model.Start
	highest := 0
	var withoutYear []model.Start
	for _, candidate := range candidates {
		sameTeam := !start.AthleteTeam.IsZero() && candidate.AthleteTeam == start.AthleteTeam ||
			start.AthleteTeamName != "" && strings.EqualFold(candidate.AthleteTeamName, start.AthleteTeamName)

		if candidate.AthleteYear != start.AthleteYear {
			if sameTeam && (candidate.AthleteYear == 0 || start.AthleteYear == 0) {
				withoutYear = append(withoutYear, candidate)
			}
			continue
		}

		rating := 1
		if sameTeam {
			rating += 2
		}
		if strings.EqualFold(candidate.AthleteName, name) {
			rating++
		}
		if rating > highest {
			best, highest = candidate, rating
		}
	}
	if highest > 0 {
		return best, true, nil
	}
	if len(withoutYear) == 1 {
		return withoutYear[0], true, nil
	}
	return model.Start{}, false, nil
}

func GetStartByMeetingAndEventAndAthleteId(meeting string, event int, athleteId primitive.ObjectID) (model.Start, error) {
	return getStartByBsonDocument(bson.D{
		{"meeting", meeting},
		{"event", event},
		{"athlete", athleteId},
	})
}

func GetStartsByAthlete(athlete primitive.ObjectID) ([]model.Start, error) {
	starts, err := getStartsByBsonDocument(bson.D{{"athlete", athlete}}, true)
	if err != nil {
		return []model.Start{}, err
	}

	sort.SliceStable(starts, func(i, j int) bool {
		return starts[i].Heat.StartEstimation.Before(starts[j].Heat.StartEstimation)
	})
	return starts, nil
}

// GetStartsByMeetingAndEventAsResults returns the starts of an event grouped by its rankings, see groupStartsByRankings
func GetStartsByMeetingAndEventAsResults(meeting string, event int) ([]dto.EventStartResultRequestDto, error) {
	rankings, err := GetRankingsByMeetingAndEvent(meeting, event)
	if err != nil {
		return nil, err
	}

	starts, err := GetStartsByMeetingAndEvent(meeting, event)
	if err != nil {
		return nil, err
	}

	return groupStartsByRankings(rankings, starts), nil
}

// groupStartsByRankings builds one group per ranking (in the given order):
//   - ranked: some start has a rank in this ranking (Lenex, DSV) → exactly those starts, sorted by that place,
//     with rank set to it; starts without a place follow, disqualified ones last.
//   - otherwise (PDF imports, older data): year rankings get all starts of their birth years, sorted by rank;
//     rankings that aren't by year are left out.
func groupStartsByRankings(rankings []model.Ranking, starts []model.Start) []dto.EventStartResultRequestDto {
	var results []dto.EventStartResultRequestDto

	for _, ranking := range rankings {
		var members []model.Start
		ranked := false

		for _, start := range starts {
			for _, r := range start.Ranks {
				if r.RankingId == ranking.Identifier {
					start.Rank = r.Rank
					members = append(members, start)
					ranked = true
					break
				}
			}
		}

		if !ranked {
			if !ranking.IsYear {
				continue
			}
			for _, start := range starts {
				if slices.Contains(ranking.Ages, start.AthleteYear) {
					members = append(members, start)
				}
			}
		}

		sort.SliceStable(members, func(i, j int) bool {
			return resultOrderKey(members[i]) < resultOrderKey(members[j])
		})

		results = append(results, dto.EventStartResultRequestDto{
			Ranking: ranking,
			Ranked:  ranked,
			Starts:  members,
		})
	}

	return results
}

// resultOrderKey sorts placed starts by place, then starts without place, then disqualified ones
func resultOrderKey(start model.Start) int {
	switch {
	case !start.DisqualificationId.IsZero():
		return 1 << 30
	case start.Rank <= 0:
		return 1<<30 - 1
	default:
		return start.Rank
	}
}

func GetCurrentStarts(meeting string) ([]model.Start, error) {
	heat, err := GetCurrentHeat(meeting)
	if err != nil {
		return []model.Start{}, err
	}

	return GetStartsByMeetingAndEventAndHeat(meeting, heat.Event, heat.Number)
}

func GetStartsByMeetingStats(meeting string) ([]dto.StartsByYearAndGenderStatsDto, error) {
	if eventClient == nil {
		return nil, errors.New("event client not configured")
	}

	events, err := eventClient.GetEventsByMeetId(meeting)
	if err != nil {
		return nil, err
	}

	allowedEvents := make(map[int]string)
	for _, event := range *events {
		if event.Final.IsFinal {
			continue
		}

		if strings.TrimSpace(event.RelayDistance) != "" {
			continue
		}

		gender := strings.ToUpper(strings.TrimSpace(event.Gender))
		if gender != "MALE" && gender != "FEMALE" {
			continue
		}

		allowedEvents[event.Number] = gender
	}

	starts, err := GetStartsByMeeting(meeting)
	if err != nil {
		return nil, err
	}

	stats := make(map[int]map[string]int)
	for _, start := range starts {
		gender, ok := allowedEvents[start.Event]
		if !ok {
			continue
		}

		if start.AthleteYear <= 0 {
			continue
		}

		// Skip withdrawn starts
		if !start.DisqualificationId.IsZero() && start.Disqualification.Type == "withdrawn" {
			continue
		}

		if _, ok = stats[start.AthleteYear]; !ok {
			stats[start.AthleteYear] = map[string]int{}
		}

		stats[start.AthleteYear][gender]++
	}

	years := make([]int, 0, len(stats))
	for year := range stats {
		years = append(years, year)
	}
	sort.Ints(years)

	response := make([]dto.StartsByYearAndGenderStatsDto, 0, len(years))
	for _, year := range years {
		response = append(response, dto.StartsByYearAndGenderStatsDto{
			Year: year,
			Genders: []dto.StartsByGenderStatsDto{
				{Gender: "FEMALE", Amount: stats[year]["FEMALE"]},
				{Gender: "MALE", Amount: stats[year]["MALE"]},
			},
		})
	}

	return response, nil
}

func RemoveStartById(id primitive.ObjectID) error {

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var start, err = GetStartById(id)
	if err != nil {
		return err
	}

	if !start.DisqualificationId.IsZero() {
		var err = RemoveDisqualificationById(start.DisqualificationId)
		if err != nil {
			return err
		}
	}

	_, err = collection.DeleteOne(ctx, bson.D{{"_id", id}})
	if err != nil {
		return err
	}
	return nil
}

// RemoveStartsByMeetingAndEventAndHeat removes all starts for the given meeting, event and heat.
// This is used when a heat is removed, so that no orphaned starts remain.
// It also removes the disqualifications of the starts, if they exist.
func RemoveStartsByMeetingAndEventAndHeat(meeting string, event int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var starts, err = GetStartsByMeetingAndEvent(meeting, event)
	if err != nil {
		return err
	}

	for _, start := range starts {
		if !start.DisqualificationId.IsZero() {
			var err = RemoveDisqualificationById(start.DisqualificationId)
			if err != nil {
				return err
			}
		}
	}

	_, err = collection.DeleteMany(ctx, bson.D{{"meeting", meeting}, {"event", event}})
	if err != nil {
		return err
	}
	return nil
}

func AddStart(start model.Start) (model.Start, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if !start.Disqualification.Identifier.IsZero() {
		start.DisqualificationId = start.Disqualification.Identifier
	}

	start.AddedAt = time.Now()
	start.UpdatedAt = time.Now()

	r, err := collection.InsertOne(ctx, start)
	if err != nil {
		return model.Start{}, err
	}

	return GetStartById(r.InsertedID.(primitive.ObjectID))
}

func GetStartFromImport(start model.Start) (model.Start, bool, error) {

	var existing model.Start
	var err error

	if !start.Identifier.IsZero() {
		existing, err = GetStartById(start.Identifier)
		if err != nil {
			debugImportStartFailure("lookup by identifier", start, err)
			return model.Start{}, false, errors.New("could not find start by identifier '" + start.Identifier.String() + "', even though it was given")
		}
		return existing, true, nil
	}

	if start.Meeting == "" ||
		start.Event == 0 {
		debugImportStartFailure("validation missing meeting or event", start, fmt.Errorf("missing arguments"))
		return model.Start{}, false, fmt.Errorf("missing arguments"+
			"(expected: meeting; event; ..."+
			"got: '%s', '%d')",
			start.Meeting,
			start.Event)
	}

	if start.HeatNumber != 0 && start.Lane >= 0 {
		existing, err = GetStartByMeetingAndEventAndHeatAndLane(start.Meeting, start.Event, start.HeatNumber, start.Lane)
		if err != nil {
			if err.Error() != startNotFoundError {
				debugImportStartFailure("lookup by heat and lane", start, err)
				return model.Start{}, false, err
			}
		} else {
			return existing, true, nil
		}
	}

	// relays have no year and no athlete; they are identified by name within their team
	if start.IsRelay {
		return getRelayStartFromImport(start)
	}

	if start.AthleteName == "" {
		debugImportStartFailure("validation missing athlete name", start, fmt.Errorf("missing arguments"))
		return model.Start{}, false, fmt.Errorf("%w: missing arguments (expected: athlete_name)", ErrStartNotFound)
	}

	if start.AthleteMeetingId != 0 {
		existing, err = GetStartByMeetingAndEventAndAthleteMeetingId(start.Meeting, start.Event, start.AthleteMeetingId)
		if err != nil {
			if err.Error() != startNotFoundError {
				debugImportStartFailure("lookup by athlete meeting id", start, err)
				return model.Start{}, false, err
			}
		} else {
			return existing, true, nil
		}
	}

	existing, found, err := findStartByAthleteName(start)
	if err != nil {
		debugImportStartFailure("lookup by athlete name", start, err)
		return model.Start{}, false, err
	}
	if found {
		return existing, true, nil
	}

	// the name may be written differently in the start. A given athlete id isn't used for this: files with wrong DSV ids can
	// lead to the same athlete for several persons.
	if athleteClient != nil {
		athlete, found2, err2 := athleteClient.GetAthleteByNameAndYear(start.AthleteName, start.AthleteYear)
		if err2 != nil {
			debugImportStartFailure("athlete client lookup by name and year", start, err2)
			return model.Start{}, false, err2
		}
		if found2 {
			existing, err = GetStartByMeetingAndEventAndAthleteId(start.Meeting, start.Event, athlete.Identifier)
			if err == nil {
				return existing, true, nil
			}
			if err.Error() != startNotFoundError {
				debugImportStartFailure("lookup by athlete id", start, err)
				return model.Start{}, false, err
			}
		}
	}

	return model.Start{}, false, nil
}

// getRelayStartFromImport finds a relay start by (meeting, event, relay name, team). The name is compared
// exactly ("1. Mannschaft" exists once per team), the team by id or by name, so a start list and a result list
// that spell the club differently still meet if athlete-service resolves both to the same team.
func getRelayStartFromImport(start model.Start) (model.Start, bool, error) {
	if start.AthleteName == "" {
		debugImportStartFailure("validation missing relay name", start, fmt.Errorf("missing arguments"))
		return model.Start{}, false, fmt.Errorf("missing arguments (expected: athlete_name for relay)")
	}

	teamIds := []primitive.ObjectID{}
	if !start.AthleteTeam.IsZero() {
		teamIds = append(teamIds, start.AthleteTeam)
	} else if start.AthleteTeamName != "" && teamClient != nil {
		team, found, err := teamClient.GetTeamByName(start.AthleteTeamName)
		if err != nil {
			debugImportStartFailure("team client lookup for relay", start, err)
			return model.Start{}, false, err
		}
		if found {
			teamIds = append(teamIds, team.Identifier)
		}
	}

	teamFilter := []interface{}{}
	if len(teamIds) > 0 {
		teamFilter = append(teamFilter, bson.M{"athlete_team": bson.M{"$in": teamIds}})
	}
	if start.AthleteTeamName != "" {
		teamFilter = append(teamFilter, bson.M{"athlete_team_name": start.AthleteTeamName})
	}
	if len(teamFilter) == 0 {
		debugImportStartFailure("validation missing relay team", start, fmt.Errorf("missing arguments"))
		return model.Start{}, false, fmt.Errorf("missing arguments (expected: athlete_team or athlete_team_name for relay)")
	}

	existing, err := getStartByBsonDocument(bson.M{
		"meeting":      start.Meeting,
		"event":        start.Event,
		"is_relay":     true,
		"athlete_name": start.AthleteName,
		"$or":          teamFilter,
	})
	if err != nil {
		if err.Error() == startNotFoundError {
			return model.Start{}, false, nil
		}
		debugImportStartFailure("lookup relay by name and team", start, err)
		return model.Start{}, false, err
	}
	return existing, true, nil
}

func ImportStart(start model.Start) (*model.Start, bool, error) {
	// looks for existing:
	// 		DSV 			(event, athleteMeetingId)
	//		PDF 			(event, athlete name, year)
	//		start list PDF 	(event, heat, lane)
	// 		special:	look for athlete with given name
	//						(only as last option because of synchronous request and reliability on external service)
	// if !existing:
	// 		save athlete name and alias
	//		look up athlete
	//		look up team
	//		save
	//
	// else:
	//		update fields

	var err error
	existing, found, err := GetStartFromImport(start)

	if err != nil {
		debugImportStartFailure("resolve existing start", start, err)
		return nil, false, err
	}

	if !found {
		if start.AthleteTeamName == "" {
			debugImportStartFailure("missing athlete team name", start, fmt.Errorf("missing athlete_team_name"))
			return nil, false, fmt.Errorf("missing argument"+
				"(expected: athlete_team_name; since start isn't existing ..."+
				"got: '%s')",
				start.AthleteTeamName)
		}
		// create start
		// get athleteID
		if !start.IsRelay {

			if start.Athlete.IsZero() {
				athlete, f, err3 := athleteClient.GetAthleteByNameAndYear(start.AthleteName, start.AthleteYear)
				if err3 != nil {
					debugImportStartFailure("athlete lookup while creating start", start, err3)
					return nil, false, err3
				}
				if !f {
					debugImportStartFailure("athlete not found while creating start", start, fmt.Errorf("athlete with given AthleteName '%s' was not found", start.AthleteName))
					return nil, false, fmt.Errorf("athlete with given AthleteName '%s' was not found", start.AthleteName)
				}
				start.Athlete = athlete.Identifier
			}

			// set name values
			if hasComma, first, last := misc.ExtractNames(start.AthleteName); hasComma {
				start.AthleteName = first + " " + last
			}
			start.AthleteAlias = misc.Aliasify(start.AthleteName)

		} else {
			start.Athlete = primitive.ObjectID{}
		}

		if start.AthleteTeam.IsZero() {
			// get teamID
			team, f2, err4 := teamClient.GetTeamByName(start.AthleteTeamName)
			if err4 != nil {
				debugImportStartFailure("team lookup while creating start", start, err4)
				return nil, false, err4
			}
			if !f2 {
				debugImportStartFailure("team not found while creating start", start, fmt.Errorf("team with given AthleteTeamName '%s' was not found", start.AthleteTeamName))
				return nil, false, fmt.Errorf("team with given AthleteTeamName '%s' was not found", start.AthleteTeamName)
			}

			start.AthleteTeam = team.Identifier
		}

		// resolve the rankings of the given ranks and set ranking_id
		if len(start.Ranks) > 0 {
			ranks := start.Ranks
			start.Ranks = nil
			if _, err5 := addOrUpdateRanksInStart(&start, start.Meeting, start.Event, ranks); err5 != nil {
				debugImportStartFailure("set ranks while creating start", start, err5)
				return nil, false, err5
			}
		}

		// save new start
		newStart, err2 := AddStart(start)
		if err2 != nil {
			debugImportStartFailure("persist new start", start, err2)
			return nil, false, err2
		}
		fmt.Printf("import of start '%s/%d/%d/%d', was created\n", start.Meeting, start.Event, start.HeatNumber, start.Lane)

		return &newStart, true, nil
	}

	fmt.Printf("import of start '%s/%d/%d/%d', already present\n", start.Meeting, start.Event, start.HeatNumber, start.Lane)

	// Normalize and enrich import values before applying updates.
	if !start.IsRelay {
		if hasComma, first, last := misc.ExtractNames(start.AthleteName); hasComma {
			start.AthleteName = first + " " + last
		}
		if start.AthleteName != "" {
			start.AthleteAlias = misc.Aliasify(start.AthleteName)
		}

		needsAthleteLookup := start.Athlete.IsZero() &&
			start.AthleteName != "" &&
			start.AthleteYear != 0 &&
			(existing.AthleteName != start.AthleteName ||
				existing.AthleteYear != start.AthleteYear ||
				existing.Athlete.IsZero())

		if needsAthleteLookup {
			if athleteClient == nil {
				debugImportStartFailure("athlete client missing during update import", start, fmt.Errorf("athlete client is not configured"))
				return nil, false, fmt.Errorf("athlete client is not configured")
			}
			athlete, f, err3 := athleteClient.GetAthleteByNameAndYear(start.AthleteName, start.AthleteYear)
			if err3 != nil {
				debugImportStartFailure("athlete lookup during update import", start, err3)
				return nil, false, err3
			}
			if !f {
				debugImportStartFailure("athlete not found during update import", start, fmt.Errorf("athlete with given AthleteName '%s' was not found", start.AthleteName))
				return nil, false, fmt.Errorf("athlete with given AthleteName '%s' was not found", start.AthleteName)
			}
			start.Athlete = athlete.Identifier
		}
	}

	needsTeamLookup := start.AthleteTeam.IsZero() &&
		start.AthleteTeamName != "" &&
		(existing.AthleteTeamName != start.AthleteTeamName || existing.AthleteTeam.IsZero())

	if needsTeamLookup {
		if teamClient == nil {
			debugImportStartFailure("team client missing during update import", start, fmt.Errorf("team client is not configured"))
			return nil, false, fmt.Errorf("team client is not configured")
		}
		team, f2, err4 := teamClient.GetTeamByName(start.AthleteTeamName)
		if err4 != nil {
			debugImportStartFailure("team lookup during update import", start, err4)
			return nil, false, err4
		}
		if !f2 {
			debugImportStartFailure("team not found during update import", start, fmt.Errorf("team with given AthleteTeamName '%s' was not found", start.AthleteTeamName))
			return nil, false, fmt.Errorf("team with given AthleteTeamName '%s' was not found", start.AthleteTeamName)
		}

		start.AthleteTeam = team.Identifier
	}

	changed := false
	if start.Certified == true && existing.Certified != start.Certified {
		existing.Certified = start.Certified
		changed = true
	}
	if start.Rank != 0 && existing.Rank != start.Rank {
		existing.Rank = start.Rank
		changed = true
	}
	if start.AthleteMeetingId != 0 && existing.AthleteMeetingId != start.AthleteMeetingId {
		existing.AthleteMeetingId = start.AthleteMeetingId
		changed = true
	}
	if start.AthleteName != "" && existing.AthleteName != start.AthleteName {
		existing.AthleteName = start.AthleteName
		changed = true
	}
	if start.AthleteAlias != "" && existing.AthleteAlias != start.AthleteAlias {
		existing.AthleteAlias = start.AthleteAlias
		changed = true
	}
	if !start.Athlete.IsZero() && existing.Athlete != start.Athlete {
		existing.Athlete = start.Athlete
		changed = true
	}
	if start.AthleteTeamName != "" && existing.AthleteTeamName != start.AthleteTeamName {
		existing.AthleteTeamName = start.AthleteTeamName
		changed = true
	}
	if !start.AthleteTeam.IsZero() && existing.AthleteTeam != start.AthleteTeam {
		existing.AthleteTeam = start.AthleteTeam
		changed = true
	}
	if start.AthleteYear != 0 && existing.AthleteYear != start.AthleteYear {
		existing.AthleteYear = start.AthleteYear
		changed = true
	}
	if start.Lane != 0 && existing.Lane != start.Lane {
		existing.Lane = start.Lane
		changed = true
	}
	if start.HeatNumber != 0 && existing.HeatNumber != start.HeatNumber {
		existing.HeatNumber = start.HeatNumber
		changed = true
	}
	if start.Style != "" && existing.Style != start.Style {
		existing.Style = start.Style
		changed = true
	}
	if start.Points != 0 && existing.Points != start.Points {
		existing.Points = start.Points
		changed = true
	}
	// merge the given ranks into the existing ones (by ranking); rank becomes the best place
	if len(start.Ranks) > 0 {
		ranksChanged, err3 := addOrUpdateRanksInStart(&existing, existing.Meeting, existing.Event, start.Ranks)
		if err3 != nil {
			debugImportStartFailure("update ranks during import", start, err3)
			return nil, false, err3
		}
		if ranksChanged {
			changed = true
		}
	}

	if changed {
		fmt.Printf("updating some values...\n")
		existing, err = UpdateStart(existing)
		if err != nil {
			debugImportStartFailure("persist updated start", start, err)
			return nil, false, err
		}
	}
	return &existing, false, nil
}

func debugImportStartFailure(stage string, start model.Start, err error) {
	fmt.Printf(
		"import start failed at %s: meeting=%q event=%d heat=%d lane=%d athlete_name=%q athlete_year=%d athlete_meeting_id=%d athlete_team_name=%q athlete=%s athlete_team=%s relay=%t start_id=%s reason=%v\n",
		stage,
		start.Meeting,
		start.Event,
		start.HeatNumber,
		start.Lane,
		start.AthleteName,
		start.AthleteYear,
		start.AthleteMeetingId,
		start.AthleteTeamName,
		start.Athlete.Hex(),
		start.AthleteTeam.Hex(),
		start.IsRelay,
		start.Identifier.Hex(),
		err,
	)
}

func ImportResult(start model.Start, result model.Result) (*model.Result, bool, error) {
	existing, found, err := GetStartFromImport(start)
	if err != nil {
		return nil, false, err
	}
	if !found {
		return nil, false, ErrStartNotFound
	}
	res, c, err2 := UpdateStartAddOrUpdateResult(existing.Identifier, result)
	if err2 != nil {
		return nil, false, err2
	}
	return &res, c, nil
}

func UpdateStart(start model.Start) (model.Start, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if !start.Disqualification.Identifier.IsZero() {
		start.DisqualificationId = start.Disqualification.Identifier
	}
	// clients before swimresults-api v0.11.0 send ranks back without ranking_id, but with ranking._id
	for i := range start.Ranks {
		if start.Ranks[i].RankingId.IsZero() && start.Ranks[i].Ranking != nil {
			start.Ranks[i].RankingId = start.Ranks[i].Ranking.Identifier
		}
		start.Ranks[i].Ranking = nil
	}
	start.UpdatedAt = time.Now()

	_, err := collection.ReplaceOne(ctx, bson.D{{"_id", start.Identifier}}, start)
	if err != nil {
		return model.Start{}, err
	}

	return GetStartById(start.Identifier)
}

func UpdateStartSetDisqualification(startId primitive.ObjectID, disqualificationId primitive.ObjectID) error {
	start, err := GetStartById(startId)
	if err != nil {
		return err
	}
	start.DisqualificationId = disqualificationId
	_, err2 := UpdateStart(start)
	if err2 != nil {
		return err2
	}
	return nil
}

// UpdateStartAddOrUpdateResult bool is true if the result was added, false if it was updated
func UpdateStartAddOrUpdateResult(startId primitive.ObjectID, result model.Result) (model.Result, bool, error) {
	start, err := GetStartById(startId)
	if err != nil {
		return model.Result{}, false, err
	}
	before := start
	before.Results = slices.Clone(start.Results)
	result.AddedAt = time.Now()
	found := false
	for i, r := range start.Results {
		if r.ResultType == result.ResultType && r.LapMeters == result.LapMeters {
			start.Results[i] = result
			found = true
			break
		}
	}
	if !found {
		start.Results = append(start.Results, result)
	}
	_, err2 := UpdateStart(start)
	if err2 != nil {
		return model.Result{}, false, err2
	}
	resultNotifications.resultStored(before, result, time.Now())
	return result, !found, nil
}

// addOrUpdateRanksInStart merges ranks into a start by ranking, without saving it. The ranking of each rank is given
// by ranking_id, ranking._id or ranking.{lenex_id, dsv_id, name} within meeting and event. Afterwards start.Rank is
// the best place of all ranks (if any has a place). Returns whether the start changed.
func addOrUpdateRanksInStart(start *model.Start, meeting string, event int, ranks []model.Rank) (bool, error) {
	var candidates []model.Ranking
	candidatesLoaded := false

	changed := false
	for _, rank := range ranks {
		if rank.RankingId.IsZero() {
			if rank.Ranking == nil {
				return false, fmt.Errorf("rank %d has neither ranking_id nor ranking", rank.Rank)
			}
			if !rank.Ranking.Identifier.IsZero() {
				rank.RankingId = rank.Ranking.Identifier
			} else {
				if !candidatesLoaded {
					var err error
					candidates, err = GetRankingsByMeetingAndEvent(meeting, event)
					if err != nil {
						return false, err
					}
					candidatesLoaded = true
				}
				ranking, found := matchRanking(candidates, *rank.Ranking, false)
				if !found {
					return false, fmt.Errorf("ranking of rank %d not found in event %s/%d (lenex_id: '%s', dsv_id: '%s', name: '%s')",
						rank.Rank, meeting, event, rank.Ranking.LenexId, rank.Ranking.DsvId, rank.Ranking.Name)
				}
				rank.RankingId = ranking.Identifier
			}
		}
		rank.Ranking = nil
		if rank.Rank < 0 {
			rank.Rank = 0
		}

		if mergeRank(start, rank, time.Now()) {
			changed = true
		}
	}

	if best := bestPlace(start.Ranks); best > 0 && start.Rank != best {
		start.Rank = best
		changed = true
	}

	return changed, nil
}

// mergeRank adds the rank to the start or replaces the rank of the same ranking; true if something changed
func mergeRank(start *model.Start, rank model.Rank, now time.Time) bool {
	for i, r := range start.Ranks {
		if r.RankingId != rank.RankingId {
			continue
		}
		if r.Rank == rank.Rank {
			return false
		}
		start.Ranks[i].Rank = rank.Rank
		start.Ranks[i].UpdatedAt = now
		return true
	}

	rank.AddedAt = now
	rank.UpdatedAt = now
	start.Ranks = append(start.Ranks, rank)
	return true
}

// bestPlace is the lowest place above 0 of the ranks, 0 if none has a place
func bestPlace(ranks []model.Rank) int {
	best := 0
	for _, r := range ranks {
		if r.Rank > 0 && (best == 0 || r.Rank < best) {
			best = r.Rank
		}
	}
	return best
}
