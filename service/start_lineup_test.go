package service

import (
	"errors"
	"testing"

	"github.com/swimresults/start-service/dto"
	"github.com/swimresults/start-service/model"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

func lineupStart(lane int, athlete primitive.ObjectID, name string, year int) model.Start {
	return model.Start{Identifier: primitive.NewObjectID(), Meeting: "M", Event: 40, HeatNumber: 2, Lane: lane,
		Athlete: athlete, AthleteName: name, AthleteYear: year}
}

func withResult(s model.Start, resultType string) model.Start {
	s.Results = append(s.Results, model.Result{ResultType: resultType, Time: 1})
	return s
}

func TestPlanHeatLineupEliminatesAndKeepsLanes(t *testing.T) {
	ids := make([]primitive.ObjectID, 8)
	var existing []model.Start
	for i := range ids {
		ids[i] = primitive.NewObjectID()
		existing = append(existing, withResult(lineupStart(i+1, ids[i], "Athlete", 2010), "registration"))
	}
	// lanes 2 and 7 are eliminated, everyone else stays in their lane; lane 4 gets a style
	var entries []dto.HeatLineupEntry
	for i, id := range ids {
		if i == 1 || i == 6 {
			continue
		}
		e := dto.HeatLineupEntry{Lane: i + 1, Athlete: id}
		if i == 3 {
			e.Style = "BACKSTROKE"
		}
		entries = append(entries, e)
	}

	plan, err := planHeatLineup("M", 40, 2, existing, entries)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Create) != 0 {
		t.Errorf("create = %d, want 0", len(plan.Create))
	}
	if len(plan.Delete) != 2 || plan.Delete[0].Lane != 2 || plan.Delete[1].Lane != 7 {
		t.Errorf("delete = %+v, want lanes 2 and 7", plan.Delete)
	}
	if len(plan.Update) != 1 || plan.Update[0].Lane != 4 || plan.Update[0].Style != "BACKSTROKE" {
		t.Errorf("update = %+v, want only lane 4 with BACKSTROKE", plan.Update)
	}
}

func TestPlanHeatLineupCreatesInEmptyHeat(t *testing.T) {
	team := primitive.NewObjectID()
	athlete := primitive.NewObjectID()
	plan, err := planHeatLineup("M", 40, 1, nil, []dto.HeatLineupEntry{
		{Lane: 4, Athlete: athlete, AthleteName: " Anna  Muster ", AthleteYear: 2011, AthleteTeam: team,
			AthleteTeamName: "SV Test", Style: "BUTTERFLY"},
		{Lane: 5, AthleteName: "Berta Beispiel", AthleteYear: 2010},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Create) != 2 || len(plan.Update)+len(plan.Delete) != 0 {
		t.Fatalf("plan = %+v, want 2 creates only", plan)
	}
	c := plan.Create[0]
	if c.Meeting != "M" || c.Event != 40 || c.HeatNumber != 1 || c.Lane != 4 || c.Athlete != athlete ||
		c.AthleteName != "Anna  Muster" || c.AthleteTeam != team || c.Style != "BUTTERFLY" {
		t.Errorf("created start = %+v", c)
	}
}

func TestPlanHeatLineupMatching(t *testing.T) {
	id := primitive.NewObjectID()
	existing := []model.Start{
		lineupStart(1, primitive.ObjectID{}, "Muster, Anna", 2011), // imported without athlete id
		lineupStart(2, id, "Other Name", 2010),
		lineupStart(3, primitive.ObjectID{}, "Carl Clever", 2009),
	}
	plan, err := planHeatLineup("M", 40, 2, existing, []dto.HeatLineupEntry{
		{Lane: 2, Athlete: id, AthleteName: "Ignored For Matching"},                                  // by id, unchanged
		{Lane: 6, Athlete: primitive.NewObjectID(), AthleteName: "muster,  anna", AthleteYear: 2011}, // by name, moved
		{Lane: 3, AthleteName: "Carl Clever", AthleteYear: 2008},                                     // year differs: new
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Update) != 1 || plan.Update[0].Identifier != existing[0].Identifier || plan.Update[0].Lane != 6 {
		t.Errorf("update = %+v, want Anna moved to lane 6", plan.Update)
	}
	if plan.Update[0].Athlete.IsZero() {
		t.Error("empty athlete id should be filled from the entry")
	}
	if len(plan.Create) != 1 || plan.Create[0].AthleteYear != 2008 {
		t.Errorf("create = %+v, want Carl 2008", plan.Create)
	}
	if len(plan.Delete) != 1 || plan.Delete[0].Identifier != existing[2].Identifier {
		t.Errorf("delete = %+v, want Carl 2009", plan.Delete)
	}
}

func TestPlanHeatLineupClearsStyle(t *testing.T) {
	id := primitive.NewObjectID()
	s := lineupStart(1, id, "A", 2010)
	s.Style = "MEDLEY"
	plan, err := planHeatLineup("M", 40, 2, []model.Start{s}, []dto.HeatLineupEntry{{Lane: 1, Athlete: id}})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Update) != 1 || plan.Update[0].Style != "" {
		t.Errorf("update = %+v, want style cleared", plan.Update)
	}
}

func TestPlanHeatLineupRefusesToDeleteResults(t *testing.T) {
	s := withResult(lineupStart(3, primitive.NewObjectID(), "Has Time", 2010), "result_list")
	_, err := planHeatLineup("M", 40, 2, []model.Start{s}, nil)
	if !errors.Is(err, ErrLineupConflict) {
		t.Errorf("err = %v, want ErrLineupConflict", err)
	}
}

func TestPlanHeatLineupInvalid(t *testing.T) {
	id := primitive.NewObjectID()
	tests := map[string][]dto.HeatLineupEntry{
		"negative lane":   {{Lane: -1, Athlete: id}},
		"invalid style":   {{Lane: 1, Athlete: id, Style: "backstroke"}},
		"no athlete":      {{Lane: 1}},
		"lane twice":      {{Lane: 1, Athlete: id}, {Lane: 1, AthleteName: "B"}},
		"athlete twice":   {{Lane: 1, Athlete: id}, {Lane: 2, Athlete: id}},
		"name+year twice": {{Lane: 1, AthleteName: "B", AthleteYear: 2010}, {Lane: 2, AthleteName: " b ", AthleteYear: 2010}},
	}
	for name, entries := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := planHeatLineup("M", 40, 2, nil, entries); !errors.Is(err, ErrLineupInvalid) {
				t.Errorf("err = %v, want ErrLineupInvalid", err)
			}
		})
	}
}
