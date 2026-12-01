package dto

import "go.mongodb.org/mongo-driver/bson/primitive"

// HeatLineupRequest is the complete desired line-up of one heat (PUT …/heat/:heat_id/lineup).
type HeatLineupRequest struct {
	Starts []HeatLineupEntry `json:"starts"`
}

// HeatLineupEntry is one athlete in a heat line-up. An existing start is matched by Athlete, else by
// AthleteName + AthleteYear.
type HeatLineupEntry struct {
	Lane            int                `json:"lane"`
	Athlete         primitive.ObjectID `json:"athlete,omitempty"`
	AthleteName     string             `json:"athlete_name,omitempty"`
	AthleteYear     int                `json:"athlete_year,omitempty"`
	AthleteTeam     primitive.ObjectID `json:"athlete_team,omitempty"`
	AthleteTeamName string             `json:"athlete_team_name,omitempty"`
	// Style is the start's own style key (BACKSTROKE, …); empty = the event's style.
	Style string `json:"style,omitempty"`
}
