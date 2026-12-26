package dto

import (
	"time"

	"github.com/swimresults/start-service/model"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

// SetResultRequest is the corrected final time of a start (PUT …/start/:start_id/result).
type SetResultRequest struct {
	Time time.Duration `json:"time"`
}

// MoveResultRequest names the start that really swam the result (POST …/start/:start_id/result/move).
type MoveResultRequest struct {
	To primitive.ObjectID `json:"to"`
	// Swap allows that the other start already has a result; both are exchanged then.
	Swap bool `json:"swap,omitempty"`
}

// What a correction did with the places of the event.
const (
	PlacesNone         = "none"         // the start has no places
	PlacesRecalculated = "recalculated" // the places match the times again
	PlacesKept         = "kept"         // unchanged and maybe wrong: they already didn't follow the times before
)

type ResultCorrectionResponse struct {
	Starts []model.Start `json:"starts"` // the corrected starts
	Places string        `json:"places"`
}
