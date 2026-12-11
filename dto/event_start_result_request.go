package dto

import "github.com/swimresults/start-service/model"

type EventStartResultRequestDto struct {
	Ranking model.Ranking `json:"age_group"`
	Ranked  bool          `json:"ranked"` // true: starts and their rank come from the imported ranking; false: grouped by birth year
	Starts  []model.Start `json:"starts"`
}
