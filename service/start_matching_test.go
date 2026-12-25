package service

import (
	"context"
	"os"
	"testing"

	"github.com/swimresults/start-service/model"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// startTestDatabase needs a real MongoDB: SR_TEST_MONGO_URI, e.g. mongodb://localhost:27017. It uses and drops the
// database start_matching_test.
func startTestDatabase(t *testing.T) {
	t.Helper()
	uri := os.Getenv("SR_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("SR_TEST_MONGO_URI not set")
	}
	ctx := context.Background()
	c, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := c.Database("start_matching_test")
	_ = db.Drop(ctx)
	oldStart, oldHeat, oldDisq, oldRanking := collection, heatCollection, disqualificationCollection, rankingCollection
	oldAthletes, oldTeams := athleteClient, teamClient
	t.Cleanup(func() {
		_ = db.Drop(ctx)
		_ = c.Disconnect(ctx)
		collection, heatCollection, disqualificationCollection, rankingCollection = oldStart, oldHeat, oldDisq, oldRanking
		athleteClient, teamClient = oldAthletes, oldTeams
	})
	collection, heatCollection = db.Collection("start"), db.Collection("heat")
	disqualificationCollection, rankingCollection = db.Collection("disqualification"), db.Collection("ranking")
	athleteClient, teamClient = nil, nil
}

func TestImportStartMatching(t *testing.T) {
	clubA, clubB := primitive.NewObjectID(), primitive.NewObjectID()
	start := func(name string, year int, club primitive.ObjectID) model.Start {
		return model.Start{Meeting: "T", Event: 1, AthleteName: name, AthleteYear: year, Athlete: primitive.NewObjectID(), AthleteTeam: club, AthleteTeamName: club.Hex()}
	}
	sameAthlete := start("Alexandra Muster", 2010, clubA)
	otherPerson := sameAthlete
	otherPerson.AthleteName = "Tom Beispiel"

	for _, c := range []struct {
		what               string
		existing, imported model.Start
		same               bool
	}{
		{"part of another name", start("Max Mustermann", 2010, clubA), start("Max Muster", 2010, clubA), false},
		{"same name", start("Max Muster", 2010, clubA), start("max muster", 2010, clubA), true},
		{"last name first", start("Max Muster", 2010, clubA), start("Muster, Max", 2010, clubA), true},
		{"other spelling", start("Max Müller", 2010, clubA), start("Max Mueller", 2010, clubA), true},
		{"club written differently", start("Max Muster", 2010, clubA), start("Max Muster", 2010, clubB), true},
		{"other year", start("Max Muster", 2010, clubA), start("Max Muster", 2011, clubA), false},
		{"year missing in the file", start("Max Muster", 2010, clubA), start("Max Muster", 0, clubA), true},
		{"year missing in the database", start("Max Muster", 0, clubA), start("Max Muster", 2010, clubA), true},
		{"year always missing", start("Max Muster", 0, clubA), start("Max Muster", 0, clubA), true},
		{"year missing, other club", start("Max Muster", 2010, clubA), start("Max Muster", 0, clubB), false},
		{"special characters", start("Max (Maxi", 2010, clubA), start("Max (Maxi", 2010, clubA), true},
		{"no latin letters", start("Олена Коваль", 2010, clubA), start("Анна Шевченко", 2010, clubA), false},
		{"several persons with the same athlete by mistake", sameAthlete, otherPerson, false},
	} {
		t.Run(c.what, func(t *testing.T) {
			startTestDatabase(t)
			first, _, err := ImportStart(c.existing)
			if err != nil {
				t.Fatal(err)
			}
			second, created, err := ImportStart(c.imported)
			if err != nil {
				t.Fatal(err)
			}
			if same := first.Identifier == second.Identifier; same != c.same || created == c.same {
				t.Errorf("same start: %v (created %v), want %v", same, created, c.same)
			}
		})
	}
}

func TestImportStartSameNameInTwoClubs(t *testing.T) {
	startTestDatabase(t)
	clubs := []primitive.ObjectID{primitive.NewObjectID(), primitive.NewObjectID()}
	var ids []primitive.ObjectID
	for lane, club := range clubs {
		s, err := AddStart(model.Start{Meeting: "T", Event: 1, HeatNumber: 1, Lane: lane + 1, AthleteName: "Max Muster", AthleteYear: 2010,
			Athlete: primitive.NewObjectID(), AthleteTeam: club, AthleteTeamName: club.Hex()})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, s.Identifier)
	}
	for i, club := range clubs { // the result list has neither heat nor lane
		s, found, err := GetStartFromImport(model.Start{Meeting: "T", Event: 1, AthleteName: "Max Muster", AthleteYear: 2010, AthleteTeam: club})
		if err != nil || !found || s.Identifier != ids[i] {
			t.Errorf("club %d: found %v, %v", i, found, err)
		}
	}
}
