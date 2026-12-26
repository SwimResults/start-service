package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/swimresults/service-core/misc"
	"github.com/swimresults/start-service/dto"
	"github.com/swimresults/start-service/model"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

var heatCollection *mongo.Collection

func heatService(database *mongo.Database) {
	heatCollection = database.Collection("heat")
}

func getHeatsByBsonDocument(d interface{}) ([]model.Heat, error) {
	return getHeatsByBsonDocumentWithOptions(d, options.FindOptions{}, true)
}

func getHeatsByBsonDocumentWithOptions(d interface{}, fOps options.FindOptions, fetchDelay bool) ([]model.Heat, error) {
	var heats []model.Heat

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if fOps.Sort == nil {
		fOps.SetSort(bson.D{{"_id", 1}}) // the order in which they were added, whichever index is used
	}

	cursor, err := heatCollection.Find(ctx, d, &fOps)
	if err != nil {
		return []model.Heat{}, err
	}
	defer cursor.Close(ctx)

	for cursor.Next(ctx) {
		var heat model.Heat
		cursor.Decode(&heat)
		heats = append(heats, heat)
	}

	if err := cursor.Err(); err != nil {
		return []model.Heat{}, err
	}

	setDelays(heats, fetchDelay)
	return heats, nil
}

func getHeatByBsonDocument(d interface{}, fetchDelay bool) (model.Heat, error) {
	return getHeatByBsonDocumentWithOptions(d, options.FindOptions{}, fetchDelay)
}

func getHeatByBsonDocumentWithOptions(d interface{}, fOps options.FindOptions, fetchDelay bool) (model.Heat, error) {
	heats, err := getHeatsByBsonDocumentWithOptions(d, fOps, fetchDelay)
	if err != nil {
		return model.Heat{}, err
	}
	if len(heats) <= 0 {
		return model.Heat{}, errors.New("no entry found")
	}

	return heats[0], nil
}

func GetCurrentHeat(meeting string) (model.Heat, error) {

	// TODO current heat sorting by start_at AND finished_at (UNION)

	return getHeatByBsonDocumentWithOptions(
		bson.M{
			"$and": []interface{}{
				bson.M{"meeting": meeting},
				bson.M{
					"$or": []interface{}{
						bson.M{"start_at": bson.M{"$exists": true}},
						bson.M{"finished_at": bson.M{"$exists": true}},
					},
				},
			},
		},
		*options.Find().SetLimit(1).SetSort(bson.D{{"start_at", -1}, {"finished_at", -1}}),
		true,
	)
}

func GetCurrentAndNextHeat(meeting string) (*dto.CurrentNextHeatDto, error) {
	var heatDto dto.CurrentNextHeatDto
	current, err := GetCurrentHeat(meeting)
	if err != nil {
		if err.Error() == "no entry found" {
			heatDto.Current = nil
		} else {
			return nil, err
		}
	} else {
		heatDto.Current = &current
	}

	next, err := getHeatByBsonDocumentWithOptions(
		bson.M{
			"$and": []interface{}{
				bson.M{"meeting": meeting},
				bson.M{
					"start_estimation": bson.M{"$gt": current.StartEstimation},
				},
			},
		},
		*options.Find().SetLimit(1).SetSort(bson.D{{"start_estimation", 1}}),
		true,
	)
	if err != nil {
		if err.Error() == "no entry found" {
			heatDto.Next = nil
		} else {
			return nil, err
		}
	} else {
		heatDto.Next = &next
	}

	return &heatDto, nil
}

func GetHeats() ([]model.Heat, error) {
	return getHeatsByBsonDocument(bson.D{})
}

func GetHeatsByMeeting(id string) ([]model.Heat, error) {
	return getHeatsByBsonDocument(bson.D{{"meeting", id}})
}

func GetHeatsByMeetingAndEvent(id string, event int) ([]model.Heat, error) {
	return getHeatsByBsonDocument(bson.D{{"meeting", id}, {"event", event}})
}

func GetHeatsByMeetingAndEvents(id string, events []int) ([]model.Heat, error) {
	return getHeatsByBsonDocument(
		bson.M{
			"$and": []interface{}{
				bson.M{"meeting": id},
				bson.M{"event": bson.M{"$in": events}},
			},
		})
}

func GetHeatById(id primitive.ObjectID) (model.Heat, error) {
	return getHeatByBsonDocument(bson.D{{"_id", id}}, true)
}

// GetHeatByIdWithoutDelay returns the heat with its saved times only, so that it can be changed and saved again.
func GetHeatByIdWithoutDelay(id primitive.ObjectID) (model.Heat, error) {
	heat, err := getHeatByBsonDocument(bson.D{{"_id", id}}, false)
	return withoutCalculatedDelay(heat), err
}

func GetHeatByNumber(meeting string, event int, number int) (model.Heat, error) {
	return getHeatByBsonDocument(bson.D{{"meeting", meeting}, {"event", event}, {"number", number}}, true)
}

func GetHeatByNumberWithoutDelay(meeting string, event int, number int) (model.Heat, error) {
	heat, err := getHeatByBsonDocument(bson.D{{"meeting", meeting}, {"event", event}, {"number", number}}, false)
	return withoutCalculatedDelay(heat), err
}

func GetHeatsAmount() (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	count, err := heatCollection.CountDocuments(ctx, bson.D{})
	if err != nil {
		return 0, err
	}
	return int(count), nil
}

func GetHeatsAmountByMeeting(meeting string) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	count, err := heatCollection.CountDocuments(ctx, bson.D{{"meeting", meeting}})
	if err != nil {
		return 0, err
	}
	return int(count), nil
}

// getEventsWithHeats returns the numbers of the events that have heats
func getEventsWithHeats(meeting string) (map[int]bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	values, err := heatCollection.Distinct(ctx, "event", bson.M{"meeting": meeting})
	if err != nil {
		return nil, err
	}
	events := map[int]bool{}
	for _, value := range values {
		switch number := value.(type) {
		case int32:
			events[int(number)] = true
		case int64:
			events[int(number)] = true
		}
	}
	return events, nil
}

func GetHeatInfoByMeetingAndEvent(meeting string, event int) (dto.EventHeatInfoDto, error) {
	var info dto.EventHeatInfoDto
	count, err := GetHeatsAmountByMeetingAndEvent(meeting, event)
	if err != nil {
		return dto.EventHeatInfoDto{}, err
	}
	info.Amount = count
	return info, nil
}

func GetHeatsAmountByMeetingAndEvent(meeting string, event int) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	count, err := heatCollection.CountDocuments(ctx, bson.D{{"meeting", meeting}, {"event", event}})
	if err != nil {
		return 0, err
	}
	return int(count), nil
}

func GetHeatsByMeetingForEventList(meeting string) (dto.MeetingHeatsEventListDto, error) {
	return getHeatsForEventList(bson.M{"meeting": meeting})
}

func GetHeatsByMeetingForEventListEvents(meeting string, events []int) (dto.MeetingHeatsEventListDto, error) {
	return getHeatsForEventList(bson.M{"meeting": meeting, "event": bson.M{"$in": events}})
}

// getHeatsForEventList returns the first heat and the number of heats of every event
func getHeatsForEventList(filter bson.M) (dto.MeetingHeatsEventListDto, error) {
	heats, err := getHeatsByBsonDocumentWithOptions(filter, options.FindOptions{}, false)
	if err != nil {
		return dto.MeetingHeatsEventListDto{}, err
	}

	amounts := map[int]int{}
	var first []model.Heat
	for _, heat := range heats {
		amounts[heat.Event]++
		if heat.Number == 1 {
			first = append(first, heat)
		}
	}
	setDelays(first, true)

	var info dto.MeetingHeatsEventListDto
	for _, heat := range first {
		info.Events = append(info.Events, dto.MeetingHeatEventListDto{EventNumber: heat.Event, FirstHeat: heat, Amount: amounts[heat.Event]})
	}
	return info, nil
}

func GetHeatsWithStartTodayAndNoNotification() ([]model.Heat, error) {
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	tomorrow := today.Add(time.Hour * 24)
	return getHeatsByBsonDocument(
		bson.M{
			"$and": []interface{}{
				bson.M{"start_estimation": bson.M{"$gt": today, "$lt": tomorrow}},
				bson.M{"start_soon_notified": false},
			},
		})
}

// GetHeatsWithStartWithinDurationAndNoNotification doesn't make sense cause delay estimation is not set
func GetHeatsWithStartWithinDurationAndNoNotification(distance time.Duration) ([]model.Heat, error) {
	now := time.Now()
	then := now.Add(distance)
	return getHeatsByBsonDocument(
		bson.M{
			"$and": []interface{}{
				bson.M{"start_delay_estimation": bson.M{"$gt": now, "$lt": then}},
				bson.M{"start_soon_notified": false},
			},
		})
}

func GetHeatInfoByMeeting(meeting string) (dto.MeetingHeatInfoDto, error) {
	amount, err := GetHeatsAmountByMeeting(meeting)
	if err != nil {
		return dto.MeetingHeatInfoDto{}, err
	}
	return dto.MeetingHeatInfoDto{Amount: amount}, nil
}

func RemoveHeatById(id primitive.ObjectID) error {

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err := heatCollection.DeleteOne(ctx, bson.D{{"_id", id}})
	if err != nil {
		return err
	}
	return nil
}

func RemoveHeatsByMeetingAndEvent(meeting string, event int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err := heatCollection.DeleteMany(ctx, bson.D{{"meeting", meeting}, {"event", event}})
	if err != nil {
		return err
	}
	return nil
}

func AddHeat(heat model.Heat) (model.Heat, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	r, err := heatCollection.InsertOne(ctx, heat)
	if err != nil {
		return model.Heat{}, err
	}

	return GetHeatById(r.InsertedID.(primitive.ObjectID))
}

// ImportHeat imports a heat; returns the created or existing heat and a boolean if it was created or already present
func ImportHeat(heat model.Heat) (model.Heat, bool, error) {
	if heat.Meeting == "" || heat.Event == 0 || heat.Number == 0 {
		return model.Heat{}, false, errors.New("missing arguments (meeting/event/heat is needed)")
	}

	existing, err := GetHeatByNumberWithoutDelay(heat.Meeting, heat.Event, heat.Number)
	if err != nil {
		if err.Error() == "no entry found" {
			newHeat, err2 := AddHeat(heat)
			if err2 != nil {
				return model.Heat{}, false, err2
			}
			return newHeat, true, nil
		}
		return model.Heat{}, false, err
	}

	changed := false
	if !heat.StartEstimation.IsZero() && !(heat.StartEstimation.Hour() == 0 && heat.StartEstimation.Minute() == 0) {
		setPlannedStart(&existing, heat.StartEstimation)
		changed = true
	}
	if !heat.StartAt.IsZero() {
		existing.StartAt = heat.StartAt
		changed = true
	}
	if !heat.FinishedAt.IsZero() {
		fmt.Printf("update heat time for e: %d, h: %d -> %v\n", heat.Event, heat.Number, heat.FinishedAt)
		existing.FinishedAt = heat.FinishedAt
		changed = true
	}
	if changed {
		defer liveHeatsChanged(existing.Meeting)
		existing, err = UpdateHeat(existing)
		if err != nil {
			return model.Heat{}, false, err
		}
	}

	return existing, false, nil
}

// setPlannedStart changes the planned start. If it moves by an hour or more, for example to the real day after a
// rehearsal, the swimmers are reminded again.
func setPlannedStart(heat *model.Heat, t time.Time) {
	if t.Sub(heat.StartEstimation).Abs() >= time.Hour {
		heat.StartSoonNotified = false
	}
	heat.StartEstimation = t
}

func UpdateHeat(heat model.Heat) (model.Heat, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err := heatCollection.ReplaceOne(ctx, bson.D{{"_id", heat.Identifier}}, heat)
	if err != nil {
		return model.Heat{}, err
	}

	return GetHeatById(heat.Identifier)
}

// ErrInvalidHeatTime is returned if a heat time can't be changed as requested.
var ErrInvalidHeatTime = errors.New("invalid heat time")

// UpdateHeatTimes changes one time of a heat. The zero time clears it, except for the planned start.
func UpdateHeatTimes(id primitive.ObjectID, time time.Time, timeType string) (model.Heat, error) {
	heat, err := GetHeatByIdWithoutDelay(id)
	if err != nil {
		return model.Heat{}, err
	}

	switch timeType {
	case "start_estimation":
		if time.IsZero() {
			return model.Heat{}, fmt.Errorf("%w: the planned start can't be removed", ErrInvalidHeatTime)
		}
		setPlannedStart(&heat, time)
	case "start_delay_estimation":
		heat.StartDelayEstimation = time
	case "start_at":
		heat.StartAt = time
	case "finished_at":
		heat.FinishedAt = time
	default:
		return model.Heat{}, fmt.Errorf("%w: unknown type %q", ErrInvalidHeatTime, timeType)
	}

	if timeType == "start_at" || timeType == "finished_at" {
		RecordLiveData(heat.Meeting, "heat-time")
	}
	defer liveHeatsChanged(heat.Meeting)
	return UpdateHeat(heat)
}

func UpdateHeatNotifiedState(id primitive.ObjectID, state bool) (model.Heat, error) {
	heat, err := GetHeatByIdWithoutDelay(id)
	if err != nil {
		return model.Heat{}, err
	}

	heat.StartSoonNotified = state

	return UpdateHeat(heat)
}

func SetHeatStartToNowByNumber(meeting string, event int, number int) (model.Heat, error) {
	heat, err := GetHeatByNumber(meeting, event, number)
	if err != nil {
		return model.Heat{}, err
	}

	heat.StartAt = misc.TimeNow()

	RecordLiveData(meeting, "heat-start")
	defer liveHeatsChanged(meeting)
	return UpdateHeat(heat)
}

// UpdateHeatsEstimationDateByMeetingAndEvent moves the planned starts to the day of t and keeps the time of day.
// No events means all events of the meeting.
func UpdateHeatsEstimationDateByMeetingAndEvent(meeting string, events []int, t time.Time, updateTimeZone bool) ([]model.Heat, error) {
	filter := bson.M{"meeting": meeting}
	if len(events) > 0 {
		filter["event"] = bson.M{"$in": events}
	}
	// without the calculated delays: they would be saved and never change again
	heats, err := getHeatsByBsonDocumentWithOptions(filter, options.FindOptions{}, false)
	if err != nil {
		return []model.Heat{}, err
	}
	defer liveHeatsChanged(meeting)

	var savedHeats []model.Heat

	for _, heat := range heats {
		heat = withoutCalculatedDelay(heat)
		planned := heat.StartEstimation

		timezone := planned.Location()
		if updateTimeZone {
			timezone = t.Location()
		}

		setPlannedStart(&heat, time.Date(t.Year(), t.Month(), t.Day(), planned.Hour(), planned.Minute(), planned.Second(), planned.Nanosecond(), timezone))
		if !heat.StartDelayEstimation.IsZero() {
			// entered by hand: moves along with the planned start
			heat.StartDelayEstimation = heat.StartDelayEstimation.Add(heat.StartEstimation.Sub(planned))
		}

		saved, err := UpdateHeat(heat)
		if err != nil {
			return []model.Heat{}, err
		}

		savedHeats = append(savedHeats, saved)
	}

	return savedHeats, nil
}
