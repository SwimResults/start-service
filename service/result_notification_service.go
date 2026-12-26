package service

// Push message for a new result: once per start, when its first final time is stored. It waits a moment, so that a
// swapped lane or a disqualification right after the heat is known. Only heats of the last hours count: importing
// the results of an old meeting must not notify anybody.
// Who gets it is decided by user-service (own athlete and favourites, setting "results").

import (
	"fmt"
	"sync"
	"time"

	"github.com/swimresults/start-service/model"
	"github.com/swimresults/start-service/notification"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

const (
	resultNotificationDelay  = time.Minute
	resultNotificationTick   = 10 * time.Second
	resultNotificationMaxAge = 3 * time.Hour
	// heats can be earlier than planned, if the real start isn't known
	resultNotificationEarly = 30 * time.Minute
)

// resultNotifier is kept in memory only: after a restart, messages that were still waiting are lost.
type resultNotifier struct {
	mu   sync.Mutex
	due  map[primitive.ObjectID]time.Time
	sent map[primitive.ObjectID]time.Time
	load func(primitive.ObjectID) (model.Start, error)
	send func(start model.Start, final, registration time.Duration) error
}

func newResultNotifier() *resultNotifier {
	return &resultNotifier{due: map[primitive.ObjectID]time.Time{}, sent: map[primitive.ObjectID]time.Time{},
		load: GetStartById, send: notification.SendResultNotification}
}

var resultNotifications = newResultNotifier()

// resultStored is called with the start as it was before the result was added.
func (n *resultNotifier) resultStored(before model.Start, result model.Result, now time.Time) {
	if !isFinalResult(result) || result.Time <= 0 || finalTime(before) > 0 ||
		before.IsRelay || before.Athlete.IsZero() || !swumRecently(before.Heat, now) {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if _, done := n.sent[before.Identifier]; !done {
		n.due[before.Identifier] = now.Add(resultNotificationDelay)
	}
}

func swumRecently(heat model.Heat, now time.Time) bool {
	start := heat.StartDelayEstimation // the real start, if it's known
	if start.IsZero() {
		start = heat.StartEstimation
	}
	return !start.IsZero() && start.After(now.Add(-resultNotificationMaxAge)) && start.Before(now.Add(resultNotificationEarly))
}

func (n *resultNotifier) sendDue(now time.Time) {
	var ids []primitive.ObjectID
	n.mu.Lock()
	for id, at := range n.due {
		if !at.After(now) {
			ids = append(ids, id)
			delete(n.due, id)
		}
	}
	for id, at := range n.sent {
		if now.Sub(at) > 24*time.Hour {
			delete(n.sent, id)
		}
	}
	n.mu.Unlock()

	for _, id := range ids {
		start, err := n.load(id)
		if err != nil {
			fmt.Printf("result notification: %v\n", err)
			continue
		}
		final := finalTime(start)
		if final <= 0 || !start.DisqualificationId.IsZero() {
			continue // removed or disqualified in the meantime
		}
		n.mu.Lock()
		n.sent[id] = now
		n.mu.Unlock()
		if err := n.send(start, final, registrationTime(start)); err != nil {
			fmt.Printf("result notification for event %d failed: %v\n", start.Event, err)
		}
	}
}

func registrationTime(start model.Start) time.Duration {
	for _, r := range start.Results {
		if r.ResultType == resultTypeRegistration {
			return r.Time
		}
	}
	return 0
}

// StartResultNotificationLoop needs user-service.
func StartResultNotificationLoop() {
	if !notification.Enabled() {
		return
	}
	go func() {
		for now := range time.Tick(resultNotificationTick) {
			resultNotifications.sendDue(now)
		}
	}()
}
