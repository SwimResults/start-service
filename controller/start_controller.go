package controller

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/swimresults/service-core/security"
	"github.com/swimresults/start-service/dto"
	"github.com/swimresults/start-service/model"
	"github.com/swimresults/start-service/service"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

func startController() {
	security.Route(router, http.MethodGet, "/start", security.PermissionAdmin, getStarts) // all starts of all meetings
	router.GET("/start/:id", getStart)

	router.GET("/start/amount", getStartsAmount)
	router.GET("/start/meet/:meet_id/amount", getStartsAmountByMeeting)

	router.GET("/start/meet/:meet_id", getStartsByMeeting)
	router.GET("/start/meet/:meet_id/event/:event_id/heat/:heat_id", getStartsByMeetingAndEventAndHeat)
	router.GET("/start/meet/:meet_id/event/:event_id/heat/:heat_id/lane/:lane_number", getStartByMeetingAndEventAndHeatAndLane)
	router.GET("/start/meet/:meet_id/event/:event_id", getStartsByMeetingAndEvent)
	router.GET("/start/meet/:meet_id/event/:event_id/results", getStartsByMeetingAndEventAsResult)
	router.GET("/start/meet/:meet_id/athlete/:ath_id", getStartsByMeetingAndAthlete)
	router.GET("/start/meet/:meet_id/current", getCurrentStarts)
	router.GET("/start/meet/:meet_id/stats", getStartStatsByMeeting)
	router.GET("/start/meet/:meet_id/livestream", getLivestreamData)
	router.GET("/start/meet/:meet_id/livestream/state", getLivestreamHeatState)
	router.GET("/start/athlete/:ath_id", getStartsByAthlete)

	security.Route(router, http.MethodPost, "/start", security.PermissionAdmin, addStart)
	security.Route(router, http.MethodPost, "/start/import", security.PermissionAdmin, importStart)

	security.Route(router, http.MethodDelete, "/start/:id", security.PermissionAdmin, removeStart)
	security.Route(router, http.MethodDelete, "/start/meet/:meet_id/event/:event_id", security.PermissionAdmin, deleteStartsByMeetingAndEvent)

	security.Route(router, http.MethodPut, "/start", security.PermissionAdmin, updateStart)
	security.Route(router, http.MethodPut, "/start/meet/:meet_id/event/:event_id/heat/:heat_id/lineup", security.PermissionMeeting, setHeatLineup)

	// corrections by the managers of the meeting
	security.Route(router, http.MethodPut, "/start/meet/:meet_id/start/:start_id/result", security.PermissionMeeting, setStartResult)
	security.Route(router, http.MethodDelete, "/start/meet/:meet_id/start/:start_id/result", security.PermissionMeeting, removeStartResult)
	security.Route(router, http.MethodPost, "/start/meet/:meet_id/start/:start_id/result/move", security.PermissionMeeting, moveStartResult)
}

func getStarts(c *gin.Context) {
	starts, err := service.GetStarts()
	if err != nil {
		c.IndentedJSON(http.StatusInternalServerError, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, starts)
}

func getStartsAmount(c *gin.Context) {
	starts, err := service.GetStartsAmount()
	if err != nil {
		c.IndentedJSON(http.StatusInternalServerError, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, starts)
}

func getStartsAmountByMeeting(c *gin.Context) {
	meeting := c.Param("meet_id")

	if meeting == "" {
		c.String(http.StatusBadRequest, "no meeting id given")
		return
	}

	starts, err := service.GetStartsAmountByMeeting(meeting)
	if err != nil {
		c.IndentedJSON(http.StatusInternalServerError, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, starts)
}

func getStart(c *gin.Context) {
	id, convErr := primitive.ObjectIDFromHex(c.Param("id"))
	if convErr != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given id was not of type ObjectID"})
		return
	}

	start, err := service.GetStartById(id)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, start)
}

func getStartsByMeeting(c *gin.Context) {
	meeting := c.Param("meet_id")

	if meeting == "" {
		c.String(http.StatusBadRequest, "no meeting id given")
		return
	}

	start, err := service.GetStartsByMeeting(meeting)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, start)
}

func getStartsByMeetingAndEventAndHeat(c *gin.Context) {
	meeting := c.Param("meet_id")

	if meeting == "" {
		c.String(http.StatusBadRequest, "no meeting id given")
		return
	}

	event, err := strconv.Atoi(c.Param("event_id"))
	if err != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given event_id is not of type number"})
		return
	}

	heat, convErr := strconv.Atoi(c.Param("heat_id"))
	if convErr != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given heat_id was not an int"})
		return
	}
	start, err := service.GetStartsByMeetingAndEventAndHeat(meeting, event, heat)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, start)
}

func getStartByMeetingAndEventAndHeatAndLane(c *gin.Context) {
	meeting := c.Param("meet_id")

	if meeting == "" {
		c.String(http.StatusBadRequest, "no meeting id given")
		return
	}

	event, err := strconv.Atoi(c.Param("event_id"))
	if err != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given event_id is not of type number"})
		return
	}

	heat, convErr := strconv.Atoi(c.Param("heat_id"))
	if convErr != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given heat_id was not an int"})
		return
	}

	lane, convErr2 := strconv.Atoi(c.Param("lane_number"))
	if convErr2 != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given lane_number was not an int"})
		return
	}
	start, err := service.GetStartByMeetingAndEventAndHeatAndLane(meeting, event, heat, lane)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, start)
}

func getStartsByMeetingAndEvent(c *gin.Context) {
	meeting := c.Param("meet_id")

	if meeting == "" {
		c.String(http.StatusBadRequest, "no meeting id given")
		return
	}

	event, err := strconv.Atoi(c.Param("event_id"))
	if err != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given event_id is not of type number"})
		return
	}

	start, err := service.GetStartsByMeetingAndEvent(meeting, event)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, start)
}

func getStartsByMeetingAndEventAsResult(c *gin.Context) {
	meeting := c.Param("meet_id")

	if meeting == "" {
		c.String(http.StatusBadRequest, "no meeting id given")
		return
	}

	event, err := strconv.Atoi(c.Param("event_id"))
	if err != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given event_id is not of type number"})
		return
	}

	start, err := service.GetStartsByMeetingAndEventAsResults(meeting, event)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, start)
}

func getStartsByMeetingAndAthlete(c *gin.Context) {
	meeting := c.Param("meet_id")

	if meeting == "" {
		c.String(http.StatusBadRequest, "no meeting id given")
		return
	}

	athlete, convErr := primitive.ObjectIDFromHex(c.Param("ath_id"))
	if convErr != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given ath_id was not of type ObjectID"})
		return
	}

	start, err := service.GetStartsByMeetingAndAthlete(meeting, athlete)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, start)
}

func getStartsByAthlete(c *gin.Context) {
	athlete, convErr := primitive.ObjectIDFromHex(c.Param("ath_id"))
	if convErr != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given ath_id was not of type ObjectID"})
		return
	}

	start, err := service.GetStartsByAthlete(athlete)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, start)
}

func getCurrentStarts(c *gin.Context) {
	meeting := c.Param("meet_id")

	if meeting == "" {
		c.String(http.StatusBadRequest, "no meeting id given")
		return
	}

	start, err := service.GetCurrentStarts(meeting)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, start)
}

func getStartStatsByMeeting(c *gin.Context) {
	meeting := c.Param("meet_id")

	if meeting == "" {
		c.String(http.StatusBadRequest, "no meeting id given")
		return
	}

	stats, err := service.GetStartsByMeetingStats(meeting)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, stats)
}

func getLivestreamData(c *gin.Context) {
	meeting := c.Param("meet_id")

	if meeting == "" {
		c.String(http.StatusBadRequest, "no meeting id given")
		return
	}

	data, err := service.GetLivestreamData(meeting)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, data)
}

func getLivestreamHeatState(c *gin.Context) {
	meeting := c.Param("meet_id")

	if meeting == "" {
		c.String(http.StatusBadRequest, "no meeting id given")
		return
	}

	data, err := service.GetLivestreamHeatState(meeting)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, data)
}

func removeStart(c *gin.Context) {
	id, convErr := primitive.ObjectIDFromHex(c.Param("id"))
	if convErr != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given id was not of type ObjectID"})
		return
	}

	err := service.RemoveStartById(id)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusNoContent, "")
}

func addStart(c *gin.Context) {
	var start model.Start
	if err := c.BindJSON(&start); err != nil {
		c.IndentedJSON(http.StatusInternalServerError, gin.H{"message": err.Error()})
		return
	}

	r, err := service.AddStart(start)
	if err != nil {
		c.IndentedJSON(http.StatusInternalServerError, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, r)
}

func importStart(c *gin.Context) {
	var request dto.ImportStartRequestDto
	if err := c.BindJSON(&request); err != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}

	start, r, err := service.ImportStart(request.Start)
	if err != nil {
		fmt.Println(err)
		c.IndentedJSON(http.StatusInternalServerError, gin.H{"message": err.Error()})
		return
	}

	if r {
		c.IndentedJSON(http.StatusCreated, start)
	} else {
		c.IndentedJSON(http.StatusOK, start)
	}

}

func updateStart(c *gin.Context) {
	var start model.Start
	if err := c.BindJSON(&start); err != nil {
		c.IndentedJSON(http.StatusInternalServerError, gin.H{"message": err.Error()})
		return
	}

	r, err := service.UpdateStart(start)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, r)
}

func deleteStartsByMeetingAndEvent(c *gin.Context) {
	meeting := c.Param("meet_id")

	if meeting == "" {
		c.String(http.StatusBadRequest, "no meeting id given")
		return
	}

	event, err := strconv.Atoi(c.Param("event_id"))
	if err != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given event_id is not of type number"})
		return
	}

	err = service.RemoveStartsByMeetingAndEventAndHeat(meeting, event)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusNoContent, "")
}

func setHeatLineup(c *gin.Context) {
	meeting := c.Param("meet_id")
	event, err1 := strconv.Atoi(c.Param("event_id"))
	heat, err2 := strconv.Atoi(c.Param("heat_id"))
	if meeting == "" || err1 != nil || err2 != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "meet_id, event_id and heat_id (numbers) are required"})
		return
	}

	var request dto.HeatLineupRequest
	if err := c.BindJSON(&request); err != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}

	starts, err := service.SetHeatLineup(meeting, event, heat, request.Starts)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, service.ErrLineupInvalid) {
			status = http.StatusBadRequest
		} else if errors.Is(err, service.ErrLineupConflict) {
			status = http.StatusConflict
		}
		c.IndentedJSON(status, gin.H{"message": err.Error()})
		return
	}
	if starts == nil {
		starts = []model.Start{}
	}

	c.IndentedJSON(http.StatusOK, starts)
}

func setStartResult(c *gin.Context) {
	id, err := primitive.ObjectIDFromHex(c.Param("start_id"))
	if err != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given start_id was not of type ObjectID"})
		return
	}
	var request dto.SetResultRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	response, err := service.SetFinalTime(c.Param("meet_id"), id, request.Time)
	respondCorrection(c, response, err)
}

func removeStartResult(c *gin.Context) {
	id, err := primitive.ObjectIDFromHex(c.Param("start_id"))
	if err != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given start_id was not of type ObjectID"})
		return
	}
	response, err := service.RemoveFinalTime(c.Param("meet_id"), id)
	respondCorrection(c, response, err)
}

func moveStartResult(c *gin.Context) {
	id, err := primitive.ObjectIDFromHex(c.Param("start_id"))
	if err != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given start_id was not of type ObjectID"})
		return
	}
	var request dto.MoveResultRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	response, err := service.MoveResult(c.Param("meet_id"), id, request.To, request.Swap)
	respondCorrection(c, response, err)
}

func respondCorrection(c *gin.Context, response dto.ResultCorrectionResponse, err error) {
	switch {
	case err == nil:
		c.IndentedJSON(http.StatusOK, response)
	case errors.Is(err, service.ErrCorrectionInvalid):
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": err.Error()})
	case errors.Is(err, service.ErrStartNotFound):
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
	case errors.Is(err, service.ErrCorrectionConflict):
		c.IndentedJSON(http.StatusConflict, gin.H{"message": err.Error()})
	default:
		c.IndentedJSON(http.StatusInternalServerError, gin.H{"message": err.Error()})
	}
}
