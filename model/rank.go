package model

import (
	"encoding/json"
	"time"

	"go.mongodb.org/mongo-driver/bson/primitive"
)

// Rank is the place of a start in one ranking (age group, open ranking, …) of its event.
type Rank struct {
	Identifier primitive.ObjectID `json:"_id,omitempty" bson:"_id,omitempty"`               // unused
	Rank       int                `json:"rank" bson:"rank"`                                 // place; 0 = in this ranking without a place (DSQ, DNS, withdrawn)
	RankingId  primitive.ObjectID `json:"ranking_id,omitempty" bson:"ranking_id,omitempty"` // the ranking this place belongs to
	Ranking    *Ranking           `json:"ranking,omitempty" bson:"-"`                       // import: identifies the ranking by _id, lenex_id, dsv_id or name; always sent, see MarshalJSON
	AddedAt    time.Time          `json:"added_at,omitempty" bson:"added_at,omitempty"`     // automatically
	UpdatedAt  time.Time          `json:"updated_at,omitempty" bson:"updated_at,omitempty"` // automatically
}

// MarshalJSON always sends ranking, at least with the ranking's _id: clients generated from swimresults-api before
// v0.11.0 (iOS, Android) require the field and fail to decode the whole start list without it.
func (r Rank) MarshalJSON() ([]byte, error) {
	type plain Rank // without methods, so json.Marshal does not recurse
	out := plain(r)
	if out.Ranking == nil {
		out.Ranking = &Ranking{Identifier: r.RankingId}
	}
	return json.Marshal(out)
}
