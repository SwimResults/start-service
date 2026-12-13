package model

import (
	"encoding/json"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/bson/primitive"
)

// clients before swimresults-api v0.11.0 require ranks[].ranking (with _id, added_at, updated_at)
func TestRankJSONAlwaysHasRanking(t *testing.T) {
	id, _ := primitive.ObjectIDFromHex("6ae46f13dd18eaad6ad4ae43")
	b, err := json.Marshal(Start{Ranks: []Rank{{Rank: 2, RankingId: id}}})
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Ranks []map[string]json.RawMessage `json:"ranks"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	r := out.Ranks[0]
	if string(r["ranking_id"]) != `"6ae46f13dd18eaad6ad4ae43"` || string(r["rank"]) != "2" {
		t.Fatalf("rank: %s", b)
	}
	var ranking map[string]json.RawMessage
	if err := json.Unmarshal(r["ranking"], &ranking); err != nil {
		t.Fatalf("no ranking: %s", b)
	}
	for _, k := range []string{"_id", "added_at", "updated_at"} {
		if _, ok := ranking[k]; !ok {
			t.Errorf("ranking without %s: %s", k, r["ranking"])
		}
	}
	if string(ranking["_id"]) != `"6ae46f13dd18eaad6ad4ae43"` {
		t.Errorf("ranking._id = %s", ranking["_id"])
	}
}

func TestRankJSONKeepsGivenRanking(t *testing.T) {
	b, _ := json.Marshal(Rank{Rank: 1, Ranking: &Ranking{LenexId: "3"}})
	if !strings.Contains(string(b), `"lenex_id":"3"`) {
		t.Fatalf("ranking replaced: %s", b)
	}
}
