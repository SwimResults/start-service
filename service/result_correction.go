package service

// Corrections of stored results by the managers of a meeting: change or remove a final time, move a result to
// another start. A corrected time takes the place of the stored one, so a later import of the result list replaces it.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/swimresults/start-service/dto"
	"github.com/swimresults/start-service/model"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

// ErrCorrectionInvalid: the request itself is wrong (400).
var ErrCorrectionInvalid = errors.New("invalid correction")

// ErrCorrectionConflict: the start has changed or already has a result (409).
var ErrCorrectionConflict = errors.New("correction conflict")

const (
	resultTypeRegistration = "registration"
	resultTypeLivetiming   = "livetiming_result"
	resultTypeResultList   = "result_list"

	maxResultTime = 24 * time.Hour
)

func isFinalResult(r model.Result) bool {
	return r.ResultType == resultTypeLivetiming || r.ResultType == resultTypeResultList
}

// finalTime is the final time the apps show: the one stored last. 0 = none.
func finalTime(start model.Start) time.Duration {
	var latest model.Result
	for _, r := range start.Results {
		if isFinalResult(r) && (latest.Time == 0 || r.AddedAt.After(latest.AddedAt)) {
			latest = r
		}
	}
	return latest.Time
}

// withFinalTime returns the results with the corrected final time. It replaces the time of the result list if there
// is one, else the one of the live timing: this is what all apps show, and what the next import replaces.
func withFinalTime(results []model.Result, t time.Duration, now time.Time) []model.Result {
	results = slices.Clone(results)
	index := -1
	for i, r := range results {
		if !isFinalResult(r) {
			continue
		}
		if index < 0 || r.ResultType == results[index].ResultType && r.AddedAt.After(results[index].AddedAt) ||
			r.ResultType == resultTypeResultList && results[index].ResultType != resultTypeResultList {
			index = i
		}
	}
	if index < 0 {
		return append(results, model.Result{ResultType: resultTypeLivetiming, Time: t, AddedAt: now})
	}
	results[index].Time = t
	results[index].AddedAt = now
	return results
}

func withoutFinalTimes(results []model.Result) []model.Result {
	return slices.DeleteFunc(slices.Clone(results), isFinalResult)
}

// swapResults exchanges everything that was measured in the water; the registration times stay.
func swapResults(a, b []model.Result) ([]model.Result, []model.Result) {
	split := func(results []model.Result) (registration, measured []model.Result) {
		for _, r := range results {
			if r.ResultType == resultTypeRegistration {
				registration = append(registration, r)
			} else {
				measured = append(measured, r)
			}
		}
		return
	}
	registrationA, measuredA := split(a)
	registrationB, measuredB := split(b)
	return append(registrationA, measuredB...), append(registrationB, measuredA...)
}

// placeGroup is one list of places: the starts (index) in it, and how to read and write their place.
type placeGroup struct {
	members []int
	get     func(model.Start) int
	set     func(*model.Start, int)
}

// placeGroups returns the lists of places that contain one of the corrected starts.
func placeGroups(rankings []model.Ranking, starts []model.Start, corrected []primitive.ObjectID) []placeGroup {
	var groups []placeGroup
	add := func(g placeGroup) {
		for _, i := range g.members {
			if slices.Contains(corrected, starts[i].Identifier) {
				groups = append(groups, g)
				return
			}
		}
	}

	for _, ranking := range rankings {
		id := ranking.Identifier
		inRanking := func(r model.Rank) bool { return r.RankingId == id }
		g := placeGroup{
			get: func(s model.Start) int { return s.Ranks[slices.IndexFunc(s.Ranks, inRanking)].Rank },
			set: func(s *model.Start, place int) { s.Ranks[slices.IndexFunc(s.Ranks, inRanking)].Rank = place },
		}
		for i, s := range starts {
			if slices.ContainsFunc(s.Ranks, inRanking) {
				g.members = append(g.members, i)
			}
		}
		if len(g.members) > 0 {
			add(g)
			continue
		}
		// PDF imports and older data: only one place per start, in its birth years
		g.get = func(s model.Start) int { return s.Rank }
		g.set = func(s *model.Start, place int) { s.Rank = place }
		for i, s := range starts {
			if ranking.IsYear && len(s.Ranks) == 0 && slices.Contains(ranking.Ages, s.AthleteYear) {
				g.members = append(g.members, i)
			}
		}
		add(g)
	}
	return groups
}

// placesByTime gives the place of each start in ids by its final time; equal hundredths share a place.
func placesByTime(starts []model.Start, ids []int) map[int]int {
	hundredths := func(i int) time.Duration { return finalTime(starts[i]) / (10 * time.Millisecond) }
	ids = slices.Clone(ids)
	sort.SliceStable(ids, func(a, b int) bool { return hundredths(ids[a]) < hundredths(ids[b]) })
	places := map[int]int{}
	for n, i := range ids {
		places[i] = n + 1
		if n > 0 && hundredths(i) == hundredths(ids[n-1]) {
			places[i] = places[ids[n-1]]
		}
	}
	return places
}

// recalculatePlaces returns the starts of after with places that follow the corrected times. A list is only touched if
// its places followed the times before: places can also come from finals, a jury decision or another scoring.
// Starts that had a time but no place (out of competition) stay without one. before and after have the same order.
func recalculatePlaces(rankings []model.Ranking, before, after []model.Start, corrected []primitive.ObjectID) ([]model.Start, string) {
	result := slices.Clone(after)
	for i := range result {
		result[i].Ranks = slices.Clone(result[i].Ranks)
	}

	places := dto.PlacesNone
	kept := false
	for _, group := range placeGroups(rankings, before, corrected) {
		var placed []int
		for _, i := range group.members {
			if group.get(before[i]) > 0 {
				placed = append(placed, i)
			}
		}
		if len(placed) == 0 {
			continue
		}
		followsTimes := true
		for i, place := range placesByTime(before, placed) {
			if finalTime(before[i]) == 0 || group.get(before[i]) != place {
				followsTimes = false
			}
		}
		if !followsTimes {
			kept = true
			continue
		}

		var candidates []int
		for _, i := range group.members {
			hadPlace := group.get(before[i]) > 0
			newlyTimed := finalTime(before[i]) == 0 && before[i].DisqualificationId.IsZero()
			if finalTime(after[i]) > 0 && (hadPlace || newlyTimed) {
				candidates = append(candidates, i)
			}
		}
		newPlaces := placesByTime(after, candidates)
		for _, i := range group.members {
			if group.get(result[i]) != newPlaces[i] {
				group.set(&result[i], newPlaces[i])
			}
		}
		places = dto.PlacesRecalculated
	}

	for i := range result {
		if len(result[i].Ranks) > 0 && !slices.EqualFunc(result[i].Ranks, after[i].Ranks,
			func(a, b model.Rank) bool { return a.Rank == b.Rank }) {
			result[i].Rank = bestPlace(result[i].Ranks)
		}
	}
	if kept {
		places = dto.PlacesKept
	}
	return result, places
}

// saveCorrectedStart writes only results, points and places, and only if nobody changed the start since it was read.
func saveCorrectedStart(before, after model.Start) error {
	set, unset := bson.M{"updated_at": time.Now()}, bson.M{}
	put := func(field string, empty bool, value any) {
		if empty {
			unset[field] = ""
		} else {
			set[field] = value
		}
	}
	put("results", len(after.Results) == 0, after.Results)
	put("ranks", len(after.Ranks) == 0, after.Ranks)
	put("rank", after.Rank == 0, after.Rank)
	put("points", after.Points == 0, after.Points)
	update := bson.M{"$set": set}
	if len(unset) > 0 {
		update["$unset"] = unset
	}

	filter := bson.M{"_id": before.Identifier}
	if !before.UpdatedAt.IsZero() {
		filter["updated_at"] = before.UpdatedAt
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r, err := collection.UpdateOne(ctx, filter, update)
	if err != nil {
		return err
	}
	if r.MatchedCount == 0 {
		return fmt.Errorf("%w: the start was changed in the meantime", ErrCorrectionConflict)
	}
	return nil
}

// correctResults applies change to the named starts of one event, then brings the places of the event in line.
func correctResults(meeting string, ids []primitive.ObjectID, change func(starts []*model.Start) error) (dto.ResultCorrectionResponse, error) {
	first, err := GetStartById(ids[0])
	if err != nil {
		if err.Error() == startNotFoundError {
			return dto.ResultCorrectionResponse{}, ErrStartNotFound
		}
		return dto.ResultCorrectionResponse{}, err
	}
	if first.Meeting != meeting {
		return dto.ResultCorrectionResponse{}, ErrStartNotFound
	}
	before, err := GetStartsByMeetingAndEvent(meeting, first.Event)
	if err != nil {
		return dto.ResultCorrectionResponse{}, err
	}
	rankings, err := GetRankingsByMeetingAndEvent(meeting, first.Event)
	if err != nil {
		return dto.ResultCorrectionResponse{}, err
	}

	after := slices.Clone(before)
	var indexes []int
	var changed []*model.Start
	for _, id := range ids {
		i := slices.IndexFunc(before, func(s model.Start) bool { return s.Identifier == id })
		if i < 0 {
			return dto.ResultCorrectionResponse{}, fmt.Errorf("%w in this event", ErrStartNotFound)
		}
		indexes = append(indexes, i)
		changed = append(changed, &after[i])
	}
	if err := change(changed); err != nil {
		return dto.ResultCorrectionResponse{}, err
	}
	after, places := recalculatePlaces(rankings, before, after, ids)

	// the corrected starts first; if the second one fails, the first one gets its old result back
	for n, i := range indexes {
		if err := saveCorrectedStart(before[i], after[i]); err != nil {
			for _, j := range indexes[:n] {
				restored := before[j]
				restored.UpdatedAt = time.Time{}
				if err2 := saveCorrectedStart(restored, restored); err2 != nil {
					fmt.Printf("correction of %s/%d: could not restore start %s: %v\n", meeting, first.Event, before[j].Identifier.Hex(), err2)
				}
			}
			return dto.ResultCorrectionResponse{}, err
		}
	}
	for i := range after {
		samePlaces := after[i].Rank == before[i].Rank && slices.EqualFunc(after[i].Ranks, before[i].Ranks,
			func(a, b model.Rank) bool { return a.Rank == b.Rank })
		if samePlaces || slices.Contains(indexes, i) {
			continue
		}
		if err := saveCorrectedStart(before[i], after[i]); err != nil {
			fmt.Printf("correction of %s/%d: place of start %s not updated: %v\n", meeting, first.Event, before[i].Identifier.Hex(), err)
			places = dto.PlacesKept
		}
	}

	response := dto.ResultCorrectionResponse{Places: places}
	for _, id := range ids {
		start, err := GetStartById(id)
		if err != nil {
			return dto.ResultCorrectionResponse{}, err
		}
		response.Starts = append(response.Starts, start)
	}
	return response, nil
}

// SetFinalTime corrects (or adds) the final time of a start. The points belong to the old time and are removed.
func SetFinalTime(meeting string, id primitive.ObjectID, t time.Duration) (dto.ResultCorrectionResponse, error) {
	if t <= 0 || t >= maxResultTime {
		return dto.ResultCorrectionResponse{}, fmt.Errorf("%w: time must be above 0 and below 24 hours", ErrCorrectionInvalid)
	}
	return correctResults(meeting, []primitive.ObjectID{id}, func(starts []*model.Start) error {
		if finalTime(*starts[0]) != t {
			starts[0].Points = 0
		}
		starts[0].Results = withFinalTime(starts[0].Results, t, time.Now())
		return nil
	})
}

// RemoveFinalTime removes the final times of a start; laps and reaction time stay.
func RemoveFinalTime(meeting string, id primitive.ObjectID) (dto.ResultCorrectionResponse, error) {
	return correctResults(meeting, []primitive.ObjectID{id}, func(starts []*model.Start) error {
		starts[0].Results = withoutFinalTimes(starts[0].Results)
		starts[0].Points = 0
		return nil
	})
}

// MoveResult gives final time, laps and reaction time of a start to another start of the same event. If that one has
// a result too, both are exchanged, but only if swap is set. Disqualifications stay where they are.
func MoveResult(meeting string, from, to primitive.ObjectID, swap bool) (dto.ResultCorrectionResponse, error) {
	if to.IsZero() || from == to {
		return dto.ResultCorrectionResponse{}, fmt.Errorf("%w: another start is required", ErrCorrectionInvalid)
	}
	return correctResults(meeting, []primitive.ObjectID{from, to}, func(starts []*model.Start) error {
		a, b := starts[0], starts[1]
		if !hasResults(*a) {
			return fmt.Errorf("%w: the start has no result to move", ErrCorrectionInvalid)
		}
		if hasResults(*b) && !swap {
			return fmt.Errorf("%w: the other start already has a result", ErrCorrectionConflict)
		}
		a.Results, b.Results = swapResults(a.Results, b.Results)
		// points depend on the time and on who swam it
		a.Points, b.Points = 0, 0
		return nil
	})
}
