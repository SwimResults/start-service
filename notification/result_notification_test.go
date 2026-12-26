package notification

import (
	"testing"
	"time"

	"github.com/swimresults/start-service/model"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

func TestSendResultNotification(t *testing.T) {
	body, path := stubUserService(t, 200, `{}`)
	id := primitive.NewObjectID()
	start := model.Start{Meeting: "T", Event: 5, Athlete: id, AthleteName: "Max Muster"}
	if err := SendResultNotification(start, 62340*time.Millisecond, 59900*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if *path != "POST /notification/meet/T/athlete/"+id.Hex()+" key=k" {
		t.Errorf("request = %s", *path)
	}
	for k, v := range map[string]string{"subtitle": "Wettkampf 5", "message": "Max Muster: 1:02,34 (Meldezeit 0:59,90)", "message_type": "result", "interruption_level": "active"} {
		if (*body)[k] != v {
			t.Errorf("%s = %v, want %s", k, (*body)[k], v)
		}
	}
	if text := resultText("A", time.Minute, 0); text != "A: 1:00,00" {
		t.Error(text)
	}
}
