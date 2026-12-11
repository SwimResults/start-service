package service

import (
	"testing"
	"time"

	"github.com/go-playground/assert/v2"
	"github.com/swimresults/start-service/model"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

func yearRanking(name string, youngest string, oldest string, gender string) model.Ranking {
	r := model.Ranking{Identifier: primitive.NewObjectID(), Meeting: "M", Event: 1, Name: name,
		MinAge: youngest, MaxAge: oldest, Gender: gender, IsYear: true}
	SetAgesForRanking(&r)
	return r
}

func TestDeriveRankingName(t *testing.T) {
	assert.Equal(t, "Jahrgänge 2011–2015", DeriveRankingName(yearRanking("", "2015", "2011", "")))
	assert.Equal(t, "Jahrgang 2015 und älter", DeriveRankingName(yearRanking("", "2015", "0", "")))
	assert.Equal(t, "Jahrgang 2011 und jünger", DeriveRankingName(yearRanking("", "0", "2011", "")))
	assert.Equal(t, "Jahrgang 2012", DeriveRankingName(yearRanking("", "2012", "2012", "")))
	assert.Equal(t, "Offene Wertung", DeriveRankingName(yearRanking("", "0", "-1", "")))
	assert.Equal(t, "", DeriveRankingName(model.Ranking{Name: "", IsYear: false}))
}

func TestMatchRankingByIds(t *testing.T) {
	a := yearRanking("A", "2015", "2011", "FEMALE")
	a.LenexId = "1"
	b := yearRanking("B", "2015", "2011", "FEMALE")
	b.DsvId = "56001"

	m, found := matchRanking([]model.Ranking{a, b}, model.Ranking{LenexId: "1"}, false)
	assert.Equal(t, true, found)
	assert.Equal(t, a.Identifier, m.Identifier)

	m, found = matchRanking([]model.Ranking{a, b}, model.Ranking{DsvId: "56001"}, false)
	assert.Equal(t, true, found)
	assert.Equal(t, b.Identifier, m.Identifier)

	_, found = matchRanking([]model.Ranking{a, b}, model.Ranking{DsvId: "99"}, false)
	assert.Equal(t, false, found)
}

// DSV Marienbe event 223: "Juniorenwertung" and the year ranking of the same years must not be merged
func TestMatchRankingDoesNotMergeNamedRankingsWithSameYears(t *testing.T) {
	existing := yearRanking("Jahrgänge 2006 - 2009", "2009", "2006", "FEMALE")
	existing.DsvId = "56003"

	_, found := matchRanking([]model.Ranking{existing},
		model.Ranking{Name: "Juniorenwertung", MinAge: "2009", MaxAge: "2006", Gender: "FEMALE", IsYear: true}, true)
	assert.Equal(t, false, found)

	// an unnamed Lenex ranking of the same years but another agegroupid stays separate, too
	unnamed := yearRanking("", "2009", "2006", "UNSET")
	unnamed.Name = DeriveRankingName(unnamed)
	unnamed.LenexId = "1"
	_, found = matchRanking([]model.Ranking{unnamed},
		model.Ranking{Name: "Juniorenwertung", LenexId: "2", MinAge: "2009", MaxAge: "2006", IsYear: true}, true)
	assert.Equal(t, false, found)
}

// an unnamed import (Lenex AGEGROUP without name) still finds the ranking of its years
func TestMatchRankingUnnamedByYears(t *testing.T) {
	existing := yearRanking("Jahrgang 2015 und älter", "2015", "0", "UNSET")
	other := yearRanking("Jahrgänge 2011–2015", "2015", "2011", "UNSET")

	m, found := matchRanking([]model.Ranking{other, existing},
		model.Ranking{MinAge: "2015", MaxAge: "0", Gender: "UNSET", IsYear: true}, true)
	assert.Equal(t, true, found)
	assert.Equal(t, existing.Identifier, m.Identifier)

	// a named import matches an existing ranking with a derived name by years and renames it
	m, found = matchRanking([]model.Ranking{other, existing},
		model.Ranking{Name: "Offene Wertung ab 11", MinAge: "2015", MaxAge: "0", IsYear: true}, true)
	assert.Equal(t, true, found)
	assert.Equal(t, existing.Identifier, m.Identifier)

	// years are not used to resolve a rank's ranking
	_, found = matchRanking([]model.Ranking{other, existing}, model.Ranking{MinAge: "2015", MaxAge: "0"}, false)
	assert.Equal(t, false, found)
}

func TestMatchRankingRespectsGenderAndIds(t *testing.T) {
	female := yearRanking("Jahrgang 2012", "2012", "2012", "FEMALE")
	female.LenexId = "3"
	male := yearRanking("Jahrgang 2012", "2012", "2012", "MALE")
	male.LenexId = "4"

	m, found := matchRanking([]model.Ranking{female, male},
		model.Ranking{Name: "Jahrgang 2012", MinAge: "2012", MaxAge: "2012", Gender: "MALE", IsYear: true}, true)
	assert.Equal(t, true, found)
	assert.Equal(t, male.Identifier, m.Identifier)

	// a different lenex id is a different ranking, even with the same name
	_, found = matchRanking([]model.Ranking{female},
		model.Ranking{Name: "Jahrgang 2012", LenexId: "7", MinAge: "2012", MaxAge: "2012", IsYear: true}, true)
	assert.Equal(t, false, found)
}

func TestAddOrUpdateRanksInStart(t *testing.T) {
	open := primitive.NewObjectID()
	youth := primitive.NewObjectID()

	start := model.Start{Rank: 9}
	changed, err := addOrUpdateRanksInStart(&start, "M", 223, []model.Rank{
		{Rank: 4, RankingId: open},
		{Rank: 1, Ranking: &model.Ranking{Identifier: youth}},
	})
	assert.Equal(t, nil, err)
	assert.Equal(t, true, changed)
	assert.Equal(t, 2, len(start.Ranks))
	assert.Equal(t, 1, start.Rank)
	for _, r := range start.Ranks {
		assert.Equal(t, (*model.Ranking)(nil), r.Ranking)
	}

	// same ranks again: nothing changes
	changed, err = addOrUpdateRanksInStart(&start, "M", 223, []model.Rank{{Rank: 4, RankingId: open}})
	assert.Equal(t, nil, err)
	assert.Equal(t, false, changed)

	// corrected place and a withdrawn rank (Lenex place -1) without place
	changed, err = addOrUpdateRanksInStart(&start, "M", 223, []model.Rank{
		{Rank: 2, RankingId: youth},
		{Rank: -1, RankingId: primitive.NewObjectID()},
	})
	assert.Equal(t, nil, err)
	assert.Equal(t, true, changed)
	assert.Equal(t, 3, len(start.Ranks))
	assert.Equal(t, 0, start.Ranks[2].Rank)
	assert.Equal(t, 2, start.Rank)

	_, err = addOrUpdateRanksInStart(&start, "M", 223, []model.Rank{{Rank: 1}})
	assert.NotEqual(t, nil, err)
}

func TestMergeRankKeepsAddedAt(t *testing.T) {
	id := primitive.NewObjectID()
	first := time.Date(2026, 4, 18, 10, 0, 0, 0, time.UTC)
	start := model.Start{}
	mergeRank(&start, model.Rank{Rank: 3, RankingId: id}, first)
	mergeRank(&start, model.Rank{Rank: 2, RankingId: id}, first.Add(time.Hour))

	assert.Equal(t, 1, len(start.Ranks))
	assert.Equal(t, 2, start.Ranks[0].Rank)
	assert.Equal(t, first, start.Ranks[0].AddedAt)
	assert.Equal(t, first.Add(time.Hour), start.Ranks[0].UpdatedAt)
}

func rankedStart(name string, year int, rank int, ranks ...model.Rank) model.Start {
	return model.Start{Identifier: primitive.NewObjectID(), AthleteName: name, AthleteYear: year, Rank: rank, Ranks: ranks}
}

func TestGroupStartsByImportedRanks(t *testing.T) {
	// BGF26 event 121: open "11 and older" and "11–15"; Lenex places differ once an older swimmer is in front
	open := yearRanking("Jahrgang 2015 und älter", "2015", "0", "UNSET")
	youth := yearRanking("Jahrgänge 2011–2015", "2015", "2011", "UNSET")

	older := rankedStart("Older", 2009, 1, model.Rank{Rank: 1, RankingId: open.Identifier})
	young := rankedStart("Young", 2011, 1,
		model.Rank{Rank: 2, RankingId: open.Identifier}, model.Rank{Rank: 1, RankingId: youth.Identifier})
	withdrawn := rankedStart("Withdrawn", 2012, 0,
		model.Rank{Rank: 0, RankingId: open.Identifier}, model.Rank{Rank: 0, RankingId: youth.Identifier})
	disqualified := rankedStart("Disqualified", 2012, 0, model.Rank{Rank: 0, RankingId: youth.Identifier})
	disqualified.DisqualificationId = primitive.NewObjectID()
	notRanked := rankedStart("NotRanked", 2012, 0)

	groups := groupStartsByRankings([]model.Ranking{open, youth},
		[]model.Start{disqualified, withdrawn, young, notRanked, older})

	assert.Equal(t, 2, len(groups))

	assert.Equal(t, true, groups[0].Ranked)
	assert.Equal(t, []string{"Older", "Young", "Withdrawn"}, names(groups[0].Starts))
	assert.Equal(t, []int{1, 2, 0}, ranks(groups[0].Starts))

	assert.Equal(t, true, groups[1].Ranked)
	assert.Equal(t, []string{"Young", "Withdrawn", "Disqualified"}, names(groups[1].Starts))
	assert.Equal(t, []int{1, 0, 0}, ranks(groups[1].Starts))
}

func TestGroupStartsByYearsWithoutImportedRanks(t *testing.T) {
	y2012 := yearRanking("Jahrgang 2012", "2012", "2012", "")
	y2011 := yearRanking("Jahrgang 2011", "2011", "2011", "")
	other := model.Ranking{Identifier: primitive.NewObjectID(), Name: "Mehrkampf", IsYear: false}

	dq := rankedStart("DQ", 2012, 0)
	dq.DisqualificationId = primitive.NewObjectID()
	groups := groupStartsByRankings([]model.Ranking{y2012, y2011, other}, []model.Start{
		dq, rankedStart("Second", 2012, 2), rankedStart("NoRank", 2012, 0), rankedStart("First", 2012, 1),
		rankedStart("Other", 2011, 1),
	})

	assert.Equal(t, 2, len(groups))
	assert.Equal(t, false, groups[0].Ranked)
	assert.Equal(t, []string{"First", "Second", "NoRank", "DQ"}, names(groups[0].Starts))
	assert.Equal(t, []string{"Other"}, names(groups[1].Starts))
}

func names(starts []model.Start) []string {
	var n []string
	for _, s := range starts {
		n = append(n, s.AthleteName)
	}
	return n
}

func ranks(starts []model.Start) []int {
	var r []int
	for _, s := range starts {
		r = append(r, s.Rank)
	}
	return r
}
