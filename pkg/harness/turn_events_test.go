package harness

import (
	"errors"
	"testing"
)

func TestEventsIterReportsLagWithoutBlockingPublish(t *testing.T) {
	turn := &runningTurn{}
	turn.events.publish(AssistantStarted{})

	var got int
	var streamErr error
	for _, err := range turn.EventsIter(t.Context(), EventOptions{ReplayUnfinished: true}) {
		if err != nil {
			streamErr = err
			break
		}
		got++
		if got == 1 {
			// The subscriber cannot drain its queue until these publishes return.
			for range turnEventQueueSize + 1 {
				turn.events.publish(AssistantFinished{})
			}
			turn.events.publish(TurnCompleted{})
		}
	}
	if got != 1+turnEventQueueSize || !errors.Is(streamErr, ErrTurnEventsLagged) {
		t.Fatalf("got %d events and %v, want %d events and lag error", got, streamErr, 1+turnEventQueueSize)
	}
}
