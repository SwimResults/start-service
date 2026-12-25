package service

import (
	"context"
	"testing"
	"time"

	"github.com/swimresults/start-service/model"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

// The heats of a list get the same delay as each heat on its own.
func TestDelaysOfManyHeats(t *testing.T) {
	startTestDatabase(t)
	day := time.Date(2025, 12, 13, 9, 0, 0, 0, time.UTC)
	at := func(minutes int) time.Time { return day.Add(time.Duration(minutes) * time.Minute) }

	add := func(meeting string, event, number int, change func(*model.Heat)) {
		h := model.Heat{Meeting: meeting, Event: event, Number: number}
		change(&h)
		if _, err := heatCollection.InsertOne(context.Background(), h); err != nil {
			t.Fatal(err)
		}
	}
	add("T", 1, 1, func(h *model.Heat) { h.StartEstimation = at(0) }) // before any timing
	add("T", 1, 2, func(h *model.Heat) { h.StartEstimation = at(5); h.StartAt = at(12) })
	add("T", 1, 3, func(h *model.Heat) { h.StartEstimation = at(5) }) // same time as the one before: isn't after it
	add("T", 2, 1, func(h *model.Heat) { h.StartEstimation = at(10) })
	add("T", 3, 1, func(h *model.Heat) { h.StartEstimation = at(20); h.StartDelayEstimation = at(23) })
	add("T", 4, 1, func(h *model.Heat) { h.StartEstimation = at(30) })
	add("T", 4, 2, func(*model.Heat) {})                                                       // no time at all
	add("OTHER", 1, 1, func(h *model.Heat) { h.StartEstimation = at(9); h.StartAt = at(500) }) // must not count

	list, err := GetHeatsByMeeting("T")
	if err != nil || len(list) != 7 {
		t.Fatalf("%d heats, %v", len(list), err)
	}
	want := map[[2]int]time.Time{{1, 2}: at(12), {2, 1}: at(17), {3, 1}: at(23), {4, 1}: at(33)}
	for _, heat := range list {
		single, err := GetHeatById(heat.Identifier)
		if err != nil {
			t.Fatal(err)
		}
		if !single.StartDelayEstimation.Equal(heat.StartDelayEstimation) {
			t.Errorf("heat %d/%d: list %v, single %v", heat.Event, heat.Number, heat.StartDelayEstimation, single.StartDelayEstimation)
		}
		if w := want[[2]int{heat.Event, heat.Number}]; !w.Equal(heat.StartDelayEstimation) {
			t.Errorf("heat %d/%d: %v, want %v", heat.Event, heat.Number, heat.StartDelayEstimation, w)
		}
	}

	events, err := GetHeatsByMeetingForEventList("T")
	if err != nil || len(events.Events) != 4 || events.Events[0].Amount != 3 || !events.Events[1].FirstHeat.StartDelayEstimation.Equal(at(17)) {
		t.Errorf("event list %+v, %v", events, err)
	}
	if amount, err := GetHeatsAmountByMeeting("T"); err != nil || amount != 7 {
		t.Errorf("amount %d, %v", amount, err)
	}
}

func TestStartsWithHeatAndDisqualification(t *testing.T) {
	startTestDatabase(t)
	ensureIndexes(collection.Database())
	ensureIndexes(collection.Database()) // a second start of the service

	disq, err := AddDisqualification(model.Disqualification{Reason: "Frühstart"})
	if err != nil {
		t.Fatal(err)
	}
	athlete := primitive.NewObjectID()
	for _, s := range []model.Start{
		{Meeting: "T", Event: 1, HeatNumber: 2, Lane: 1, Athlete: athlete},
		{Meeting: "T", Event: 1, HeatNumber: 1, Lane: 2, DisqualificationId: disq.Identifier},
		{Meeting: "T", Event: 1, HeatNumber: 1, Lane: 1},
		{Meeting: "T", Event: 1, Lane: 1},                          // without heat
		{Meeting: "T2", Event: 1, HeatNumber: 1, Athlete: athlete}, // the same numbers in another meeting
	} {
		if _, err := collection.InsertOne(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	for _, h := range []bson.M{{"meeting": "T", "event": 1, "number": 1}, {"meeting": "T", "event": 1, "number": 2}, {"meeting": "T2", "event": 1, "number": 1}} {
		if _, err := heatCollection.InsertOne(context.Background(), h); err != nil {
			t.Fatal(err)
		}
	}

	starts, err := GetStartsByMeetingAndEvent("T", 1)
	if err != nil || len(starts) != 4 {
		t.Fatalf("%d starts, %v", len(starts), err)
	}
	for i, want := range [][2]int{{0, 1}, {1, 1}, {1, 2}, {2, 1}} {
		s := starts[i]
		if s.HeatNumber != want[0] || s.Lane != want[1] || s.Heat.Number != want[0] {
			t.Errorf("%d: heat %d lane %d with heat %d, want %v", i, s.HeatNumber, s.Lane, s.Heat.Number, want)
		}
	}
	if starts[2].Disqualification.Reason != "Frühstart" || starts[1].Disqualification.Reason != "" {
		t.Errorf("disqualifications: %+v", starts)
	}

	own, err := GetStartsByAthlete(athlete)
	if err != nil || len(own) != 2 {
		t.Fatalf("%d starts, %v", len(own), err)
	}
	for _, s := range own {
		if s.Heat.Meeting != s.Meeting {
			t.Errorf("start of %s with a heat of %s", s.Meeting, s.Heat.Meeting)
		}
	}
}
