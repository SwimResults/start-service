package service

import (
	"errors"
	"testing"
	"time"

	"github.com/swimresults/start-service/dto"
	"github.com/swimresults/start-service/model"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

type correctionEvent struct {
	t        *testing.T
	year     primitive.ObjectID
	open     primitive.ObjectID
	starts   map[string]primitive.ObjectID
	imported time.Time
}

// newCorrectionEvent: A 60 s, B 61 s, C 62 s (all with places in two rankings), D without a time, E disqualified,
// F out of competition (a time, but no place).
func newCorrectionEvent(t *testing.T) *correctionEvent {
	startTestDatabase(t)
	e := &correctionEvent{t: t, starts: map[string]primitive.ObjectID{}, imported: time.Now().Add(-time.Hour)}
	for _, r := range []struct {
		id   *primitive.ObjectID
		name string
	}{{&e.year, "Jahrgang 2010"}, {&e.open, "Offen"}} {
		ranking, err := AddRanking(model.Ranking{Meeting: "T", Event: 1, Name: r.name})
		if err != nil {
			t.Fatal(err)
		}
		*r.id = ranking.Identifier
	}
	e.add("A", 1, 60*time.Second, 1, 500)
	e.add("B", 2, 61*time.Second, 2, 480)
	e.add("C", 3, 62*time.Second, 3, 460)
	e.add("D", 4, 0, 0, 0)
	e.add("E", 5, 0, 0, 0)
	disq, err := AddDisqualification(model.Disqualification{Type: "disqualified", Reason: "Fehlstart"})
	if err != nil {
		t.Fatal(err)
	}
	if err := UpdateStartSetDisqualification(e.starts["E"], disq.Identifier); err != nil {
		t.Fatal(err)
	}
	e.add("F", 6, 59*time.Second, 0, 0)
	return e
}

func (e *correctionEvent) add(name string, lane int, t time.Duration, place, points int) {
	start := model.Start{Meeting: "T", Event: 1, HeatNumber: 1, Lane: lane, AthleteName: name, AthleteYear: 2010,
		Rank: place, Points: points, Ranks: []model.Rank{{RankingId: e.year, Rank: place}, {RankingId: e.open, Rank: place}},
		Results: []model.Result{{ResultType: "registration", Time: time.Duration(lane) * time.Minute}}}
	if t > 0 {
		start.Results = append(start.Results,
			model.Result{ResultType: "reaction", Time: time.Duration(lane) * 100 * time.Millisecond, AddedAt: e.imported},
			model.Result{ResultType: "lap", LapMeters: 50, Time: t / 2, AddedAt: e.imported},
			model.Result{ResultType: "livetiming_result", LapMeters: 100, Time: t + time.Second, AddedAt: e.imported},
			model.Result{ResultType: "result_list", Time: t, AddedAt: e.imported.Add(time.Minute)})
	}
	added, err := AddStart(start)
	if err != nil {
		e.t.Fatal(err)
	}
	e.starts[name] = added.Identifier
}

func (e *correctionEvent) get(name string) model.Start {
	e.t.Helper()
	start, err := GetStartById(e.starts[name])
	if err != nil {
		e.t.Fatal(err)
	}
	return start
}

func (e *correctionEvent) wantPlaces(want map[string]int) {
	e.t.Helper()
	for name, place := range want {
		start := e.get(name)
		if start.Rank != place || len(start.Ranks) != 2 || start.Ranks[0].Rank != place || start.Ranks[1].Rank != place {
			e.t.Errorf("%s: rank %d, ranks %+v, want place %d everywhere", name, start.Rank, start.Ranks, place)
		}
	}
}

func resultOf(start model.Start, resultType string) time.Duration {
	for _, r := range start.Results {
		if r.ResultType == resultType {
			return r.Time
		}
	}
	return 0
}

func TestSetFinalTime(t *testing.T) {
	e := newCorrectionEvent(t)
	r, err := SetFinalTime("T", e.starts["C"], 60500*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if r.Places != dto.PlacesRecalculated || len(r.Starts) != 1 {
		t.Errorf("response = %+v", r)
	}
	c := e.get("C")
	if finalTime(c) != 60500*time.Millisecond || resultOf(c, "result_list") != 60500*time.Millisecond ||
		resultOf(c, "livetiming_result") != 63*time.Second || len(c.Results) != 5 {
		t.Errorf("only the time of the result list must change: %+v", c.Results)
	}
	if c.Points != 0 || e.get("A").Points != 500 {
		t.Errorf("points: C %d (want none), A %d (want 500)", c.Points, e.get("A").Points)
	}
	e.wantPlaces(map[string]int{"A": 1, "C": 2, "B": 3, "D": 0, "E": 0, "F": 0})
	if e.get("E").DisqualificationId.IsZero() {
		t.Error("disqualification lost")
	}

	// a swimmer without a time gets one and a place; equal hundredths share a place
	if _, err := SetFinalTime("T", e.starts["D"], 60501*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if got := resultOf(e.get("D"), "livetiming_result"); got != 60501*time.Millisecond {
		t.Errorf("new time stored as %v", got)
	}
	e.wantPlaces(map[string]int{"A": 1, "C": 2, "D": 2, "B": 4})

	// disqualified or out of competition: time yes, place no
	for _, name := range []string{"E", "F"} {
		if _, err := SetFinalTime("T", e.starts[name], 50*time.Second); err != nil {
			t.Fatal(err)
		}
	}
	e.wantPlaces(map[string]int{"A": 1, "E": 0, "F": 0})

	// a later import of the result list still wins
	if _, _, err := ImportResult(model.Start{Identifier: e.starts["C"]}, model.Result{ResultType: "result_list", Time: 62 * time.Second}); err != nil {
		t.Fatal(err)
	}
	if got := finalTime(e.get("C")); got != 62*time.Second {
		t.Errorf("after the import: %v", got)
	}
}

func TestRemoveFinalTime(t *testing.T) {
	e := newCorrectionEvent(t)
	if _, err := RemoveFinalTime("T", e.starts["A"]); err != nil {
		t.Fatal(err)
	}
	a := e.get("A")
	if finalTime(a) != 0 || resultOf(a, "lap") != 30*time.Second || resultOf(a, "registration") != time.Minute || a.Points != 0 {
		t.Errorf("A = %+v", a)
	}
	e.wantPlaces(map[string]int{"A": 0, "B": 1, "C": 2})
}

func TestMoveResult(t *testing.T) {
	e := newCorrectionEvent(t)
	if _, err := MoveResult("T", e.starts["A"], e.starts["D"], false); err != nil {
		t.Fatal(err)
	}
	a, d := e.get("A"), e.get("D")
	if len(a.Results) != 1 || resultOf(a, "registration") != time.Minute {
		t.Errorf("A keeps only the registration time: %+v", a.Results)
	}
	if finalTime(d) != time.Minute || resultOf(d, "registration") != 4*time.Minute || resultOf(d, "lap") != 30*time.Second || resultOf(d, "reaction") != 100*time.Millisecond {
		t.Errorf("D = %+v", d.Results)
	}
	e.wantPlaces(map[string]int{"D": 1, "B": 2, "C": 3, "A": 0})

	_, err := MoveResult("T", e.starts["B"], e.starts["C"], false)
	if !errors.Is(err, ErrCorrectionConflict) {
		t.Errorf("without swap: %v", err)
	}
	if _, err := MoveResult("T", e.starts["B"], e.starts["C"], true); err != nil {
		t.Fatal(err)
	}
	if finalTime(e.get("B")) != 62*time.Second || finalTime(e.get("C")) != 61*time.Second {
		t.Error("B and C must be exchanged")
	}
	e.wantPlaces(map[string]int{"D": 1, "C": 2, "B": 3})
}

func TestCorrectionRefused(t *testing.T) {
	e := newCorrectionEvent(t)
	other, err := AddStart(model.Start{Meeting: "T", Event: 2, HeatNumber: 1, Lane: 1, AthleteName: "A"})
	if err != nil {
		t.Fatal(err)
	}
	for what, c := range map[string]struct {
		do   func() error
		want error
	}{
		"other meeting": {func() error { _, err := SetFinalTime("OTHER", e.starts["A"], time.Second); return err }, ErrStartNotFound},
		"unknown start": {func() error { _, err := RemoveFinalTime("T", primitive.NewObjectID()); return err }, ErrStartNotFound},
		"no time":       {func() error { _, err := SetFinalTime("T", e.starts["A"], 0); return err }, ErrCorrectionInvalid},
		"other event":   {func() error { _, err := MoveResult("T", e.starts["A"], other.Identifier, true); return err }, ErrStartNotFound},
		"same start":    {func() error { _, err := MoveResult("T", e.starts["A"], e.starts["A"], true); return err }, ErrCorrectionInvalid},
		"nothing there": {func() error { _, err := MoveResult("T", e.starts["D"], e.starts["A"], true); return err }, ErrCorrectionInvalid},
	} {
		if err := c.do(); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", what, err, c.want)
		}
	}
	if finalTime(e.get("A")) != time.Minute {
		t.Error("a refused correction must not change anything")
	}

	stale := e.get("A")
	if _, err := SetFinalTime("T", e.starts["A"], 59*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := saveCorrectedStart(stale, stale); !errors.Is(err, ErrCorrectionConflict) {
		t.Errorf("outdated start: %v", err)
	}
}

func TestPlacesThatDontFollowTheTimesAreKept(t *testing.T) {
	e := newCorrectionEvent(t)
	// B was placed before A by the jury
	for name, place := range map[string]int{"A": 2, "B": 1} {
		start := e.get(name)
		start.Rank, start.Ranks[0].Rank, start.Ranks[1].Rank = place, place, place
		if _, err := UpdateStart(start); err != nil {
			t.Fatal(err)
		}
	}
	r, err := SetFinalTime("T", e.starts["C"], 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if r.Places != dto.PlacesKept {
		t.Errorf("places = %s", r.Places)
	}
	e.wantPlaces(map[string]int{"B": 1, "A": 2, "C": 3})
}

func TestPlacesOfOlderData(t *testing.T) {
	startTestDatabase(t)
	if _, err := AddRanking(model.Ranking{Meeting: "T", Event: 1, IsYear: true, MinAge: "2010", MaxAge: "2010"}); err != nil {
		t.Fatal(err)
	}
	var ids []primitive.ObjectID
	for i, year := range []int{2010, 2010, 2011} {
		s, err := AddStart(model.Start{Meeting: "T", Event: 1, HeatNumber: 1, Lane: i + 1, AthleteYear: year, Rank: []int{1, 2, 1}[i],
			Results: []model.Result{{ResultType: "result_list", Time: time.Duration(60+i) * time.Second, AddedAt: time.Now()}}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, s.Identifier)
	}
	r, err := SetFinalTime("T", ids[1], 50*time.Second)
	if err != nil || r.Places != dto.PlacesRecalculated {
		t.Fatalf("%+v, %v", r.Places, err)
	}
	for i, want := range []int{2, 1, 1} {
		if s, _ := GetStartById(ids[i]); s.Rank != want {
			t.Errorf("start %d: rank %d, want %d", i, s.Rank, want)
		}
	}
	// live timing only: no places, none invented
	live, err := AddStart(model.Start{Meeting: "T", Event: 3, HeatNumber: 1, Lane: 1, AthleteYear: 2010})
	if err != nil {
		t.Fatal(err)
	}
	r, err = SetFinalTime("T", live.Identifier, 50*time.Second)
	if err != nil || r.Places != dto.PlacesNone || r.Starts[0].Rank != 0 {
		t.Errorf("%+v, %v", r, err)
	}
}
