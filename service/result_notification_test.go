package service

import (
	"testing"
	"time"

	"github.com/swimresults/start-service/model"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

func TestResultNotification(t *testing.T) {
	now := time.Now()
	final := model.Result{ResultType: "livetiming_result", Time: time.Minute, AddedAt: now}
	list := model.Result{ResultType: "result_list", Time: time.Minute, AddedAt: now}
	entry := model.Result{ResultType: "registration", Time: 61 * time.Second}
	recent := model.Heat{StartEstimation: now.Add(-time.Hour), StartDelayEstimation: now.Add(-2 * time.Minute)}

	for name, c := range map[string]struct {
		change func(*model.Start) // before the result
		result model.Result
		later  func(*model.Start) // while it waits
		want   bool
	}{
		"live time":        {result: final, want: true},
		"result list":      {result: list, want: true},
		"lap":              {result: model.Result{ResultType: "lap", LapMeters: 50, Time: time.Minute}},
		"registration":     {result: entry},
		"confirmed time":   {change: func(s *model.Start) { s.Results = append(s.Results, final) }, result: list},
		"relay":            {change: func(s *model.Start) { s.IsRelay = true }, result: final},
		"without athlete":  {change: func(s *model.Start) { s.Athlete = primitive.NilObjectID }, result: final},
		"old meeting":      {change: func(s *model.Start) { s.Heat = model.Heat{StartEstimation: now.AddDate(-1, 0, 0)} }, result: list},
		"next week":        {change: func(s *model.Start) { s.Heat = model.Heat{StartEstimation: now.AddDate(0, 0, 7)} }, result: final},
		"no heat time":     {change: func(s *model.Start) { s.Heat = model.Heat{} }, result: list},
		"only planned":     {change: func(s *model.Start) { s.Heat = model.Heat{StartEstimation: now.Add(-time.Hour)} }, result: list, want: true},
		"disqualified":     {result: final, later: func(s *model.Start) { s.DisqualificationId = primitive.NewObjectID() }},
		"moved to another": {result: final, later: func(s *model.Start) { s.Results = nil }},
	} {
		t.Run(name, func(t *testing.T) {
			start := model.Start{Identifier: primitive.NewObjectID(), Athlete: primitive.NewObjectID(), Heat: recent, Results: []model.Result{entry}}
			if c.change != nil {
				c.change(&start)
			}
			sent := 0
			n := newResultNotifier()
			n.load = func(primitive.ObjectID) (model.Start, error) { return start, nil }
			n.send = func(_ model.Start, f, registration time.Duration) error {
				sent++
				if f != time.Minute || registration != 61*time.Second {
					t.Errorf("times %v %v", f, registration)
				}
				return nil
			}
			n.resultStored(start, c.result, now)
			start.Results = append(start.Results, c.result)
			if c.later != nil {
				c.later(&start)
			}
			n.sendDue(now.Add(30 * time.Second))
			if sent != 0 {
				t.Error("sent without waiting")
			}
			n.sendDue(now.Add(resultNotificationDelay))
			if (sent == 1) != c.want {
				t.Errorf("sent %d, want %v", sent, c.want)
			}

			// removed and entered again: not a second time
			start.Results = nil
			n.resultStored(start, final, now)
			start.Results = []model.Result{entry, final}
			start.DisqualificationId = primitive.NilObjectID
			if c.want {
				n.sendDue(now.Add(time.Hour))
				if sent != 1 {
					t.Errorf("sent %d times", sent)
				}
			}
		})
	}
}

func TestResultNotificationIsQueued(t *testing.T) {
	startTestDatabase(t)
	old := resultNotifications
	resultNotifications = newResultNotifier()
	t.Cleanup(func() { resultNotifications = old })
	if _, err := AddHeat(model.Heat{Meeting: "T", Event: 1, Number: 1, StartEstimation: time.Now().Add(-5 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	start, err := AddStart(model.Start{Meeting: "T", Event: 1, HeatNumber: 1, Lane: 1, Athlete: primitive.NewObjectID(), AthleteName: "A"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []model.Result{{ResultType: "lap", LapMeters: 50, Time: time.Second}, {ResultType: "livetiming_result", Time: time.Minute}} {
		if _, _, err := ImportResult(model.Start{Meeting: "T", Event: 1, HeatNumber: 1, Lane: 1}, r); err != nil {
			t.Fatal(err)
		}
		if _, queued := resultNotifications.due[start.Identifier]; queued != (r.ResultType == "livetiming_result") {
			t.Errorf("%s: queued %v", r.ResultType, queued)
		}
	}
}

func TestMovedHeatRemindsAgain(t *testing.T) {
	planned := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	for move, want := range map[time.Duration]bool{0: true, 10 * time.Minute: true, -24 * time.Hour: false, 48 * time.Hour: false} {
		heat := model.Heat{StartEstimation: planned, StartSoonNotified: true}
		setPlannedStart(&heat, planned.Add(move))
		if heat.StartSoonNotified != want || !heat.StartEstimation.Equal(planned.Add(move)) {
			t.Errorf("%v: %+v", move, heat)
		}
	}
}
