package service

import (
	"errors"
	"sort"
	"time"

	"github.com/swimresults/start-service/model"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo/options"
)

var hasTiming = bson.A{
	bson.M{"start_delay_estimation": bson.M{"$exists": true}},
	bson.M{"start_at": bson.M{"$exists": true}},
}

// setDelays fills StartDelayEstimation: the real start, the saved estimation, or the estimation of the start list plus the
// delay of the last heat before it with timing data.
func setDelays(heats []model.Heat, fetchDelay bool) {
	missing := map[string][]int{} // by meeting
	for i := range heats {
		if !heats[i].StartAt.IsZero() {
			heats[i].StartDelayEstimation = heats[i].StartAt
		} else if heats[i].StartDelayEstimation.IsZero() && fetchDelay {
			missing[heats[i].Meeting] = append(missing[heats[i].Meeting], i)
		}
	}

	for meeting, indexes := range missing {
		if len(indexes) == 1 {
			heat := &heats[indexes[0]]
			if delay, err := getDelayForHeat(*heat); err == nil {
				heat.StartDelayEstimation = heat.StartEstimation.Add(*delay)
			}
			continue
		}

		// several heats: load the timed heats of the meeting once
		timed, err := getHeatsByBsonDocumentWithOptions(
			bson.M{"meeting": meeting, "start_estimation": bson.M{"$exists": true}, "$or": hasTiming},
			*options.Find().SetSort(bson.D{{"start_estimation", 1}, {"_id", 1}}), false)
		if err != nil {
			continue
		}
		for _, i := range indexes {
			heat := &heats[i]
			next := sort.Search(len(timed), func(j int) bool { return !timed[j].StartEstimation.Before(heat.StartEstimation) })
			if next == 0 {
				continue
			}
			if delay, err := delayOf(timed[next-1]); err == nil {
				heat.StartDelayEstimation = heat.StartEstimation.Add(delay)
			}
		}
	}
}

// withoutCalculatedDelay removes the estimation that setDelays took from the real start. It must not be saved: it would
// stay when the real start is changed or removed.
func withoutCalculatedDelay(heat model.Heat) model.Heat {
	if !heat.StartAt.IsZero() && heat.StartDelayEstimation.Equal(heat.StartAt) {
		heat.StartDelayEstimation = time.Time{}
	}
	return heat
}

// getDelayForHeat returns the delay of the last heat with timing data that is planned before this one
func getDelayForHeat(heat model.Heat) (*time.Duration, error) {
	previous, err := getHeatByBsonDocumentWithOptions(
		bson.M{
			"meeting":          heat.Meeting,
			"start_estimation": bson.M{"$lt": heat.StartEstimation},
			"$or":              hasTiming,
		},
		*options.Find().SetLimit(1).SetSort(bson.D{{"start_estimation", -1}, {"_id", -1}}),
		false)
	if err != nil {
		return nil, err
	}
	delay, err := delayOf(previous)
	if err != nil {
		return nil, err
	}
	return &delay, nil
}

// delayOf returns how much later than planned a heat started, by the time of day; positive if it is delayed
func delayOf(heat model.Heat) (time.Duration, error) {
	if heat.Event == 0 && heat.Number == 0 || heat.StartEstimation.IsZero() {
		return 0, errors.New("invalid heat found")
	}

	actual := heat.StartAt
	if actual.IsZero() {
		actual = heat.StartDelayEstimation
	}
	if actual.IsZero() {
		return 0, errors.New("no delay found")
	}

	const layout = "15:04:05"
	planned, _ := time.Parse(layout, heat.StartEstimation.Format(layout))
	started, _ := time.Parse(layout, actual.Format(layout))
	return started.Sub(planned), nil
}

// addHeatsAndDisqualifications completes starts with their heat and disqualification, with one query for each kind
func addHeatsAndDisqualifications(starts []model.Start, fetchDelay bool) error {
	type heatKey struct {
		meeting       string
		event, number int
	}
	events := map[string]map[int]bool{} // by meeting
	needed := map[heatKey]bool{}
	var disqualificationIds bson.A
	for _, start := range starts {
		if !start.DisqualificationId.IsZero() {
			disqualificationIds = append(disqualificationIds, start.DisqualificationId)
		}
		if start.HeatNumber == 0 {
			continue
		}
		if events[start.Meeting] == nil {
			events[start.Meeting] = map[int]bool{}
		}
		events[start.Meeting][start.Event] = true
		needed[heatKey{start.Meeting, start.Event, start.HeatNumber}] = true
	}

	heats := map[heatKey]model.Heat{}
	for meeting, numbers := range events {
		in := make(bson.A, 0, len(numbers))
		for event := range numbers {
			in = append(in, event)
		}
		found, err := getHeatsByBsonDocumentWithOptions(bson.M{"meeting": meeting, "event": bson.M{"$in": in}}, options.FindOptions{}, false)
		if err != nil {
			return err
		}
		used := found[:0]
		for _, heat := range found {
			key := heatKey{heat.Meeting, heat.Event, heat.Number}
			if needed[key] {
				delete(needed, key) // the first one counts, if a heat is saved twice
				used = append(used, heat)
			}
		}
		setDelays(used, fetchDelay)
		for _, heat := range used {
			heats[heatKey{heat.Meeting, heat.Event, heat.Number}] = heat
		}
	}

	disqualifications := map[primitive.ObjectID]model.Disqualification{}
	if len(disqualificationIds) > 0 {
		found, err := getDisqualificationsByBsonDocument(bson.M{"_id": bson.M{"$in": disqualificationIds}})
		if err != nil {
			return err
		}
		for _, d := range found {
			disqualifications[d.Identifier] = d
		}
	}

	for i := range starts {
		starts[i].Heat = heats[heatKey{starts[i].Meeting, starts[i].Event, starts[i].HeatNumber}]
		starts[i].Disqualification = disqualifications[starts[i].DisqualificationId]
	}
	return nil
}
