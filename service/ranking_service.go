package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/swimresults/start-service/model"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

var rankingCollection *mongo.Collection

func rankingService(database *mongo.Database) {
	rankingCollection = database.Collection("ranking")
}

var rankingNotFoundError = "ranking not found"

func getRankingsByBsonDocument(d primitive.D) ([]model.Ranking, error) {
	var rankings []model.Ranking

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	queryOptions := options.FindOptions{}
	queryOptions.SetSort(bson.D{{"ordering", 1}, {"min_age", -1}, {"_id", 1}})

	cursor, err := rankingCollection.Find(ctx, d, &queryOptions)
	if err != nil {
		return []model.Ranking{}, err
	}
	defer cursor.Close(ctx)

	for cursor.Next(ctx) {
		var ranking model.Ranking
		cursor.Decode(&ranking)
		rankings = append(rankings, ranking)
	}

	if err := cursor.Err(); err != nil {
		return []model.Ranking{}, err
	}

	return rankings, nil
}

func getRankingByBsonDocument(d primitive.D) (model.Ranking, error) {
	groups, err := getRankingsByBsonDocument(d)
	if err != nil {
		return model.Ranking{}, err
	}

	if len(groups) <= 0 {
		return model.Ranking{}, errors.New(rankingNotFoundError)
	}

	return groups[0], nil
}

func GetRankings() ([]model.Ranking, error) {
	return getRankingsByBsonDocument(bson.D{})
}

func GetRankingsByMeeting(meeting string) ([]model.Ranking, error) {
	return getRankingsByBsonDocument(bson.D{{"meeting", meeting}})
}

func GetRankingsByMeetingAndEvent(meeting string, event int) ([]model.Ranking, error) {
	return getRankingsByBsonDocument(bson.D{{"meeting", meeting}, {"event", event}})
}

func GetRankingById(id primitive.ObjectID) (model.Ranking, error) {
	rankings, err := getRankingsByBsonDocument(bson.D{{"_id", id}})
	if err != nil {
		return model.Ranking{}, err
	}

	if len(rankings) > 0 {
		return rankings[0], nil
	}

	return model.Ranking{}, errors.New("no entry with given id found")
}

// GetRankingByImport tries to find an existing ranking for the given ranking in the import, bool is true if ranking exists and false if it does not exist, error is set if an error occurs during the process
func GetRankingByImport(ranking model.Ranking) (model.Ranking, bool, error) {
	if !ranking.Identifier.IsZero() {
		existing, err := GetRankingById(ranking.Identifier)
		if err != nil {
			return model.Ranking{}, false, errors.New("could not find ranking by identifier '" + ranking.Identifier.Hex() + "', even though it was given")
		}
		return existing, true, nil
	}

	if ranking.Meeting == "" ||
		ranking.Event == 0 {
		return model.Ranking{}, false, fmt.Errorf("missing arguments"+
			"(expected: meeting; event; ..."+
			"got: '%s', '%d')",
			ranking.Meeting,
			ranking.Event)
	}

	candidates, err := GetRankingsByMeetingAndEvent(ranking.Meeting, ranking.Event)
	if err != nil {
		return model.Ranking{}, false, err
	}

	existing, found := matchRanking(candidates, ranking, true)
	return existing, found, nil
}

// matchRanking finds the ranking of one event that the imported ranking describes: by lenex id, dsv id, name and,
// if allowAges is set, by birth years. Name and years only match a candidate of a compatible gender whose ids don't
// contradict the import; years only match if one side has no real name, so "Juniorenwertung 2006–2009" and
// "Jahrgänge 2006–2009" stay two rankings.
func matchRanking(candidates []model.Ranking, ranking model.Ranking, allowAges bool) (model.Ranking, bool) {
	if ranking.LenexId != "" {
		for _, c := range candidates {
			if c.LenexId == ranking.LenexId {
				return c, true
			}
		}
	}

	if ranking.DsvId != "" {
		for _, c := range candidates {
			if c.DsvId == ranking.DsvId {
				return c, true
			}
		}
	}

	compatible := func(c model.Ranking) bool {
		return rankingGendersCompatible(c.Gender, ranking.Gender) &&
			(c.LenexId == "" || ranking.LenexId == "" || c.LenexId == ranking.LenexId) &&
			(c.DsvId == "" || ranking.DsvId == "" || c.DsvId == ranking.DsvId)
	}

	if ranking.Name != "" {
		for _, c := range candidates {
			if c.Name == ranking.Name && compatible(c) {
				return c, true
			}
		}
	}

	if !allowAges {
		return model.Ranking{}, false
	}

	for _, c := range candidates {
		if !compatible(c) ||
			rankingYear(c.MinAge) != rankingYear(ranking.MinAge) ||
			rankingYear(c.MaxAge) != rankingYear(ranking.MaxAge) {
			continue
		}
		if ranking.Name == "" || !hasOwnRankingName(c) {
			return c, true
		}
	}

	return model.Ranking{}, false
}

// rankingGendersCompatible: an unknown gender ("" or UNSET) is compatible with every gender
func rankingGendersCompatible(a string, b string) bool {
	if a == "" || a == "UNSET" || b == "" || b == "UNSET" {
		return true
	}
	return a == b
}

// rankingYear parses a birth year bound of a ranking; 0 means open
func rankingYear(s string) int {
	year, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || year < 0 {
		return 0
	}
	return year
}

// hasOwnRankingName is false for a ranking without a name or with the name DeriveRankingName gave it
func hasOwnRankingName(ranking model.Ranking) bool {
	return ranking.Name != "" && ranking.Name != DeriveRankingName(ranking)
}

// DeriveRankingName names a ranking that came without a name (e.g. a Lenex AGEGROUP without name) by its birth years
func DeriveRankingName(ranking model.Ranking) string {
	if !ranking.IsYear {
		return ""
	}

	youngest := rankingYear(ranking.MinAge) // highest birth year, 0 = open
	oldest := rankingYear(ranking.MaxAge)   // lowest birth year, 0 = open

	switch {
	case youngest == 0 && oldest == 0:
		return "Offene Wertung"
	case youngest == oldest:
		return fmt.Sprintf("Jahrgang %d", youngest)
	case oldest == 0:
		return fmt.Sprintf("Jahrgang %d und älter", youngest)
	case youngest == 0:
		return fmt.Sprintf("Jahrgang %d und jünger", oldest)
	default:
		return fmt.Sprintf("Jahrgänge %d–%d", oldest, youngest)
	}
}

func RemoveRankingById(id primitive.ObjectID) error {

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err := rankingCollection.DeleteOne(ctx, bson.D{{"_id", id}})
	if err != nil {
		return err
	}
	return nil
}

func ImportRanking(ranking model.Ranking) (*model.Ranking, bool, error) {
	existing, found, err := GetRankingByImport(ranking)
	if err != nil {
		return nil, false, err
	}
	if !found {
		newRanking, err2 := AddRanking(ranking)
		if err2 != nil {
			return nil, false, err2
		}
		return &newRanking, true, nil
	}

	if ranking.Name != "" {
		existing.Name = ranking.Name
	}

	if ranking.Gender != "UNSET" && ranking.Gender != "" {
		existing.Gender = ranking.Gender
	}

	if ranking.Ordering != 0 {
		existing.Ordering = ranking.Ordering
	}

	if ranking.LenexId != "" {
		existing.LenexId = ranking.LenexId
	}

	if ranking.DsvId != "" {
		existing.DsvId = ranking.DsvId
	}

	newRanking, err := UpdateRanking(existing)
	if err != nil {
		return nil, false, err
	}
	return &newRanking, false, nil
}

func AddRanking(ranking model.Ranking) (model.Ranking, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	ranking.AddedAt = time.Now()
	ranking.UpdatedAt = time.Now()

	SetAgesForRanking(&ranking)
	if ranking.Name == "" {
		ranking.Name = DeriveRankingName(ranking)
	}

	r, err := rankingCollection.InsertOne(ctx, ranking)
	if err != nil {
		return model.Ranking{}, err
	}

	return GetRankingById(r.InsertedID.(primitive.ObjectID))
}

func UpdateRanking(ranking model.Ranking) (model.Ranking, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	ranking.UpdatedAt = time.Now()

	SetAgesForRanking(&ranking)
	if ranking.Name == "" {
		ranking.Name = DeriveRankingName(ranking)
	}

	_, err := rankingCollection.ReplaceOne(ctx, bson.D{{"_id", ranking.Identifier}}, ranking)
	if err != nil {
		return model.Ranking{}, err
	}

	return GetRankingById(ranking.Identifier)
}

func SetAgesForRanking(group *model.Ranking) {
	if !group.IsYear {
		return
	}

	min, _ := strconv.Atoi(group.MinAge)
	max, _ := strconv.Atoi(group.MaxAge)

	if min <= 0 {
		min = 2100
	}

	if max <= 0 {
		max = 1900
	}

	group.Ages = []int{}
	for i := max; i <= min; i++ {
		group.Ages = append(group.Ages, i)
	}
}
