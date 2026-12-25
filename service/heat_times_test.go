package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/swimresults/start-service/dto"
	"github.com/swimresults/start-service/model"
	"github.com/swimresults/swimresults-api/go/meetingapi"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

func addTestHeat(t *testing.T, heat model.Heat) primitive.ObjectID {
	t.Helper()
	heat.Identifier = primitive.NewObjectID()
	heat.Meeting = "T"
	if _, err := heatCollection.InsertOne(context.Background(), heat); err != nil {
		t.Fatal(err)
	}
	return heat.Identifier
}

func savedHeat(t *testing.T, id primitive.ObjectID) model.Heat {
	t.Helper()
	var heat model.Heat
	if err := heatCollection.FindOne(context.Background(), bson.M{"_id": id}).Decode(&heat); err != nil {
		t.Fatal(err)
	}
	return heat
}

func TestUpdateHeatTimes(t *testing.T) {
	startTestDatabase(t)
	at := func(minutes int) time.Time {
		return time.Date(2025, 12, 13, 9, 0, 0, 0, time.UTC).Add(time.Duration(minutes) * time.Minute)
	}
	first := addTestHeat(t, model.Heat{Event: 1, Number: 1, StartEstimation: at(0)})
	second := addTestHeat(t, model.Heat{Event: 1, Number: 2, StartEstimation: at(5)})

	if heat, err := UpdateHeatTimes(second, at(8), "start_estimation"); err != nil || !heat.StartEstimation.Equal(at(8)) {
		t.Errorf("planned start %v, %v", heat.StartEstimation, err)
	}
	for _, request := range []struct {
		time     time.Time
		timeType string
	}{{at(1), "something"}, {at(1), ""}, {time.Time{}, "start_estimation"}} {
		if _, err := UpdateHeatTimes(second, request.time, request.timeType); !errors.Is(err, ErrInvalidHeatTime) {
			t.Errorf("%v %q: %v", request.time, request.timeType, err)
		}
	}
	if heat := savedHeat(t, second); !heat.StartEstimation.Equal(at(8)) {
		t.Errorf("refused requests changed the heat: %+v", heat)
	}

	// a start that is removed again leaves no delay behind, neither for the heat nor for the next ones
	if heat, err := UpdateHeatTimes(first, at(3), "start_at"); err != nil || !heat.StartDelayEstimation.Equal(at(3)) {
		t.Errorf("start %+v, %v", heat, err)
	}
	if _, err := UpdateHeatTimes(first, at(4), "finished_at"); err != nil {
		t.Error(err)
	}
	if heat, _ := GetHeatById(second); !heat.StartDelayEstimation.Equal(at(11)) {
		t.Errorf("next heat %v", heat.StartDelayEstimation)
	}
	if heat, err := UpdateHeatTimes(first, time.Time{}, "start_at"); err != nil || !heat.StartDelayEstimation.IsZero() {
		t.Errorf("start removed %+v, %v", heat, err)
	}
	if heat, _ := GetHeatById(second); !heat.StartDelayEstimation.IsZero() {
		t.Errorf("next heat after removing the start %v", heat.StartDelayEstimation)
	}
}

// Changing the date must not save calculated delays.
func TestDateChangeKeepsDelaysUpToDate(t *testing.T) {
	startTestDatabase(t)
	at := func(day, minutes int) time.Time {
		return time.Date(2025, 12, day, 9, 0, 0, 0, time.UTC).Add(time.Duration(minutes) * time.Minute)
	}
	started := addTestHeat(t, model.Heat{Event: 1, Number: 1, StartEstimation: at(13, 0), StartAt: at(13, 7)})
	open := addTestHeat(t, model.Heat{Event: 2, Number: 1, StartEstimation: at(13, 10)})
	manual := addTestHeat(t, model.Heat{Event: 2, Number: 2, StartEstimation: at(13, 20), StartDelayEstimation: at(13, 25)})
	other := addTestHeat(t, model.Heat{Event: 3, Number: 1, StartEstimation: at(13, 30)})

	heats, err := UpdateHeatsEstimationDateByMeetingAndEvent("T", []int{1, 2}, at(14, 300), true)
	if err != nil || len(heats) != 3 {
		t.Fatalf("%d heats, %v", len(heats), err)
	}
	if heat := savedHeat(t, open); !heat.StartEstimation.Equal(at(14, 10)) || !heat.StartDelayEstimation.IsZero() {
		t.Errorf("open heat %+v", heat)
	}
	if heat := savedHeat(t, manual); !heat.StartEstimation.Equal(at(14, 20)) || !heat.StartDelayEstimation.Equal(at(14, 25)) {
		t.Errorf("heat with an estimation entered by hand %+v", heat)
	}
	if heat := savedHeat(t, started); !heat.StartAt.Equal(at(13, 7)) || !heat.StartDelayEstimation.IsZero() {
		t.Errorf("started heat %+v", heat)
	}
	if heat := savedHeat(t, other); !heat.StartEstimation.Equal(at(13, 30)) {
		t.Errorf("heat of another event %+v", heat)
	}

	if _, err := UpdateHeatTimes(started, at(14, 2), "start_at"); err != nil {
		t.Fatal(err)
	}
	if heat, _ := GetHeatById(open); !heat.StartDelayEstimation.Equal(at(14, 12)) {
		t.Errorf("delay isn't updated any more: %v", heat.StartDelayEstimation)
	}

	withHeats, err := getEventsWithHeats("T")
	if err != nil || len(withHeats) != 3 || !withHeats[1] || !withHeats[2] || !withHeats[3] {
		t.Errorf("events with heats %v, %v", withHeats, err)
	}
}

func TestHasPendingPart(t *testing.T) {
	event := func(number, part int, finished bool) meetingapi.Event {
		return meetingapi.Event{Number: number, Part: meetingapi.MeetingPart{Number: part}, Finished: finished}
	}
	events := []meetingapi.Event{event(1, 1, false), event(2, 1, false), event(3, 2, false), event(4, 2, false), event(5, 3, false)}
	heat := func(event int) *model.Heat { return &model.Heat{Event: event, Number: 1} }

	tests := []struct {
		name          string
		events        []meetingapi.Event
		withHeats     map[int]bool
		current, next *model.Heat
		want          bool
	}{
		{"part between has no heats", events, map[int]bool{1: true, 5: true}, heat(1), heat(5), true},
		{"all parts have heats", events, map[int]bool{1: true, 3: true, 5: true}, heat(1), heat(3), false},
		{"next part has heats, a later one doesn't", events, map[int]bool{1: true, 3: true}, heat(1), heat(3), false},
		{"event without heats in the same part", events, map[int]bool{1: true, 3: true, 5: true}, heat(1), heat(3), false},
		{"no next heat, later parts to come", events, map[int]bool{1: true}, heat(1), nil, true},
		{"last part", events, map[int]bool{1: true, 3: true, 5: true}, heat(5), nil, false},
		{"before the first start", events, map[int]bool{3: true}, nil, heat(3), true},
		{"before the first start, first part", events, map[int]bool{1: true}, nil, heat(1), false},
		{"part is finished", []meetingapi.Event{event(1, 1, false), event(3, 2, true)}, map[int]bool{1: true}, heat(1), nil, false},
		{"no parts", []meetingapi.Event{event(1, 0, false), event(2, 0, false)}, map[int]bool{1: true}, heat(1), nil, false},
		{"unknown event", events, map[int]bool{9: true}, heat(9), nil, false},
	}
	for _, tt := range tests {
		if got := hasPendingPart(tt.events, tt.withHeats, tt.current, tt.next); got != tt.want {
			t.Errorf("%s: %v", tt.name, got)
		}
	}
}

func TestStatusWithPendingPart(t *testing.T) {
	zero := time.Time{}
	morning := heat(5, 3, berlin(2026, 11, 28, 11, 0), zero, berlin(2026, 11, 28, 11, 0), berlin(2026, 11, 28, 11, 5))
	running := heat(5, 3, berlin(2026, 11, 28, 11, 0), zero, berlin(2026, 11, 28, 11, 0), zero)
	soon := heat(9, 1, berlin(2026, 11, 28, 11, 20), zero, zero, zero)
	evening := heat(9, 1, berlin(2026, 11, 28, 18, 0), zero, zero, zero)
	sunday := heat(9, 1, berlin(2026, 11, 29, 9, 0), zero, zero, zero)
	weekend := &meetingapi.Meeting{DateStart: berlin(2026, 11, 28, 0, 0), DateEnd: berlin(2026, 11, 29, 0, 0)}

	tests := []struct {
		name          string
		now           time.Time
		meeting       *meetingapi.Meeting
		current, next *model.Heat
		want          dto.LiveStatusType
	}{
		{"heat is running", berlin(2026, 11, 28, 11, 3), weekend, running, evening, dto.LiveStatusHeat},
		{"next heat follows at once", berlin(2026, 11, 28, 11, 10), weekend, morning, soon, dto.LiveStatusHeat},
		{"afternoon has no heats, evening has", berlin(2026, 11, 28, 12, 0), weekend, morning, evening, dto.LiveStatusBreak},
		{"afternoon has no heats, next day has", berlin(2026, 11, 28, 12, 0), weekend, morning, sunday, dto.LiveStatusBreak},
		{"no other heats yet", berlin(2026, 11, 28, 12, 0), weekend, morning, nil, dto.LiveStatusBreak},
		{"no other heats yet, meeting unknown", berlin(2026, 11, 28, 12, 0), nil, morning, nil, dto.LiveStatusBreak},
		{"last day, still no heats", berlin(2026, 11, 29, 8, 0), weekend, morning, nil, dto.LiveStatusBeforeStart},
		{"the part was never swum", berlin(2026, 11, 30, 8, 0), weekend, morning, nil, dto.LiveStatusEnd},
		{"next day, meeting unknown", berlin(2026, 11, 29, 8, 0), nil, morning, nil, dto.LiveStatusEnd},
		{"before the first start", berlin(2026, 11, 28, 8, 0), weekend, nil, evening, dto.LiveStatusBeforeStart},
	}
	past := ComputeLiveStatus(berlin(2026, 12, 5, 8, 0), "M", weekend, nil, evening, model.Live{})
	if s := withPendingPart(past, weekend); s.StartsAt == nil {
		t.Error("the status of a past meeting must not change")
	}
	for _, tt := range tests {
		s := withPendingPart(ComputeLiveStatus(tt.now, "M", tt.meeting, tt.current, tt.next, model.Live{}), tt.meeting)
		if s.Type != tt.want || s.StartsAt != nil {
			t.Errorf("%s: %s, starts at %v", tt.name, s.Type, s.StartsAt)
		}
	}
}
