package ufo_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dector/ufo/pkg/harness"
)

type eventRunnerFunc func(func(ufo.TurnStep) error, ufo.ProgressReporter) (ufo.AssistantStep, error)

func (eventRunnerFunc) Run(context.Context, string, string, []ufo.HistoryTurn) (ufo.RunResult, error) {
	return ufo.RunResult{}, errors.New("test runner: expected RunWithEvents")
}

func (eventRunnerFunc) RunStreaming(context.Context, string, string, []ufo.HistoryTurn, func(ufo.TurnStep) error) (ufo.AssistantStep, error) {
	return ufo.AssistantStep{}, errors.New("test runner: expected RunWithEvents")
}

func (f eventRunnerFunc) RunWithEvents(_ context.Context, _, _ string, _ []ufo.HistoryTurn, save func(ufo.TurnStep) error, progress ufo.ProgressReporter) (ufo.AssistantStep, error) {
	return f(save, progress)
}

func submitEventTurn(t *testing.T, runner eventRunnerFunc, store ufo.Store) ufo.EventTurn {
	t.Helper()
	turn := submitLiveTurn(t, newConversation(t, buildHarness(t, runner, store)))
	events, ok := turn.(ufo.EventTurn)
	if !ok {
		t.Fatal("live turn does not implement EventTurn")
	}
	return events
}

func TestEventsIterReplaysOnlyUnfinishedStarts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		finish := newGate(t)
		defer finish.Release()
		a := ufo.ToolCall{ID: "a", Name: "first"}
		b := ufo.ToolCall{ID: "b", Name: "second"}
		result := ufo.ToolResultStep{CallID: b.ID, Status: ufo.ToolCallSucceeded}
		reply := ufo.AssistantStep{Text: "done"}
		runner := eventRunnerFunc(func(save func(ufo.TurnStep) error, progress ufo.ProgressReporter) (ufo.AssistantStep, error) {
			progress.AssistantStarted()
			if err := save(ufo.AssistantStep{ToolCalls: []ufo.ToolCall{a, b}}); err != nil {
				return ufo.AssistantStep{}, err
			}
			progress.ToolStarted(a)
			if err := save(ufo.ToolResultStep{CallID: a.ID, Status: ufo.ToolCallSucceeded}); err != nil {
				return ufo.AssistantStep{}, err
			}
			progress.ToolStarted(b)
			finish.Wait()
			if err := save(result); err != nil {
				return ufo.AssistantStep{}, err
			}
			progress.AssistantStarted()
			return reply, nil
		})
		turn := submitEventTurn(t, runner, newMemoryStore(t))
		synctest.Wait() // Attach after A has finished and B has started.

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		var got []ufo.TurnEvent
		for event, err := range turn.EventsIter(ctx, ufo.EventOptions{ReplayUnfinished: true}) {
			if err != nil {
				t.Fatalf("EventsIter() error = %v", err)
			}
			got = append(got, event)
			if len(got) == 1 {
				finish.Release()
			}
		}
		want := []ufo.TurnEvent{
			ufo.ToolStarted{Call: b},
			ufo.ToolFinished{Tool: ufo.FinishedTool{Call: b, Result: result}},
			ufo.AssistantStarted{},
			ufo.AssistantFinished{Step: reply},
			ufo.TurnCompleted{},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("events = %#v, want %#v", got, want)
		}
	})
}

func TestEventsIterToolFinishFollowsSavedResult(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newMemoryStore(t)
		begin, finish := newGate(t), newGate(t)
		defer begin.Release()
		defer finish.Release()
		call := *wantToolPart().Tool
		runner := eventRunnerFunc(func(save func(ufo.TurnStep) error, progress ufo.ProgressReporter) (ufo.AssistantStep, error) {
			begin.Wait()
			progress.AssistantStarted()
			if err := save(ufo.AssistantStep{ToolCalls: []ufo.ToolCall{call.Call}}); err != nil {
				return ufo.AssistantStep{}, err
			}
			progress.ToolStarted(call.Call)
			finish.Wait()
			if err := save(call.Result); err != nil {
				return ufo.AssistantStep{}, err
			}
			return ufo.AssistantStep{Text: "done"}, nil
		})
		turn := submitEventTurn(t, runner, store)
		go func() {
			synctest.Wait() // Wait for the live-only iterator to subscribe.
			begin.Release()
		}()

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		parts := store.(ufo.PartsStore)
		started, finished := false, false
		for event, err := range turn.EventsIter(ctx, ufo.EventOptions{}) {
			if err != nil {
				t.Fatalf("EventsIter() error = %v", err)
			}
			switch event := event.(type) {
			case ufo.ToolStarted:
				saved, err := parts.ReadTurnParts(ctx, turn.UID(), -1)
				if err != nil || len(saved) != 0 {
					t.Fatalf("saved parts at ToolStarted = (%#v, %v), want none", saved, err)
				}
				started = true
				finish.Release()
			case ufo.ToolFinished:
				saved, err := parts.ReadTurnParts(ctx, turn.UID(), -1)
				if err != nil || len(saved) == 0 || !reflect.DeepEqual(saved[0].Tool, &event.Tool) {
					t.Fatalf("saved parts at ToolFinished = (%#v, %v), want tool result first", saved, err)
				}
				finished = true
			}
		}
		if !started || !finished {
			t.Fatalf("observed tool start = %t, finish = %t, want both", started, finished)
		}
	})
}
