package notification

import (
	"fmt"
	"time"

	"github.com/swimresults/start-service/model"
)

// SendResultNotification tells the swimmer and everybody who follows them about the final time.
func SendResultNotification(start model.Start, final, registration time.Duration) error {
	if notificationClient == nil {
		return nil
	}
	_, err := notificationClient.SendNotificationForMeetingAndAthlete(start.Meeting, start.Athlete,
		fmt.Sprintf("Wettkampf %d", start.Event), resultText(start.AthleteName, final, registration), "result", "active")
	return err
}

func resultText(name string, final, registration time.Duration) string {
	text := fmt.Sprintf("%s: %s", name, formatTime(final))
	if registration > 0 {
		text += fmt.Sprintf(" (Meldezeit %s)", formatTime(registration))
	}
	return text
}

// formatTime: 1:02,34 or 0:59,90
func formatTime(d time.Duration) string {
	hundredths := int(d / (10 * time.Millisecond))
	return fmt.Sprintf("%d:%02d,%02d", hundredths/6000, hundredths/100%60, hundredths%100)
}
