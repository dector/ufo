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

type streamingRunnerFunc func(save func(ufo.TurnStep) error) (ufo.AssistantStep, error)

func (streamingRunnerFunc) Run(context.Context, string, string, []ufo.HistoryTurn) (ufo.RunResult, error) {
	return ufo.RunResult{}, errors.New("test runner: expected RunStreaming")
}

func (f streamingRunnerFunc) RunStreaming(_ context.Context, _, _ string, _ []ufo.HistoryTurn, save func(ufo.TurnStep) error) (ufo.AssistantStep, error) {
	return f(save)
}

func toolThen(afterResult func() error) streamingRunnerFunc {
	return func(save func(ufo.TurnStep) error) (ufo.AssistantStep, error) {
		if err := save(ufo.AssistantStep{ToolCalls: []ufo.ToolCall{{ID: "call-1", Name: "read_report"}}}); err != nil {
			return ufo.AssistantStep{}, err
		}
		if err := save(ufo.ToolResultStep{CallID: "call-1", Status: ufo.ToolCallSucceeded, Summary: "Report loaded"}); err != nil {
			return ufo.AssistantStep{}, err
		}
		return ufo.AssistantStep{Text: "Here is the summary"}, afterResult()
	}
}

func submitLiveTurn(t *testing.T, conversation ufo.Conversation) ufo.LiveTurn {
	t.Helper()
	turn, err := conversation.DefaultThread().TrySubmit(t.Context(), "Summarize the report").LiveTurn()
	if err != nil {
		t.Fatalf("LiveTurn() error = %v", err)
	}
	return turn
}

func wantToolPart() ufo.SavedPart {
	return ufo.SavedPart{Position: 1, Tool: &ufo.FinishedTool{
		Call:   ufo.ToolCall{ID: "call-1", Name: "read_report"},
		Result: ufo.ToolResultStep{CallID: "call-1", Status: ufo.ToolCallSucceeded, Summary: "Report loaded"},
	}}
}

func TestPartsIterYieldsSavedToolBeforeTurnFinishes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newMemoryStore(t)
		finish := newGate(t)
		defer finish.Release()
		runner := toolThen(func() error {
			finish.Wait()
			return nil
		})
		turn := submitLiveTurn(t, newConversation(t, buildHarness(t, runner, store)))

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		found := false
		for part, err := range turn.PartsIter(ctx) {
			if err != nil {
				t.Fatalf("PartsIter() error before turn finished = %v", err)
			}
			if !reflect.DeepEqual(part, wantToolPart()) {
				t.Fatalf("first part = %#v, want the finished tool", part)
			}
			saved, err := store.(ufo.PartsStore).ReadTurnParts(ctx, turn.UID(), -1)
			if err != nil || !reflect.DeepEqual(saved, []ufo.SavedPart{part}) {
				t.Fatalf("ReadTurnParts() = (%#v, %v), want just the yielded tool part", saved, err)
			}
			found = true
			break
		}
		if !found {
			t.Fatal("iterator ended without yielding the saved tool")
		}
		finish.Release()
		expectReply(t, turn, "Here is the summary")
	})
}

func TestPartsIterIncludesPartsSavedBeforeReading(t *testing.T) {
	runner := toolThen(func() error { return nil })
	turn := submitLiveTurn(t, newConversation(t, buildHarness(t, runner, newMemoryStore(t))))
	expectReply(t, turn, "Here is the summary")

	var got []ufo.SavedPart
	for part, err := range turn.PartsIter(t.Context()) {
		if err != nil {
			t.Fatalf("PartsIter() error = %v", err)
		}
		got = append(got, part)
	}
	want := []ufo.SavedPart{
		wantToolPart(),
		{Position: 2, Assistant: &ufo.AssistantStep{Text: "Here is the summary"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("saved parts = %#v, want one finished tool and one reply in order", got)
	}
}

func TestPartsIterYieldsSavedProgressBeforeTurnError(t *testing.T) {
	failure := errors.New("runner failed after tool finished")
	store := newMemoryStore(t)
	conversation := newConversation(t, buildHarness(t, toolThen(func() error { return failure }), store))
	turn := submitLiveTurn(t, conversation)

	var parts []ufo.SavedPart
	var errs []error
	for part, err := range turn.PartsIter(t.Context()) {
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if len(errs) != 0 {
			t.Fatal("iterator yielded a part after reporting the turn error")
		}
		parts = append(parts, part)
	}
	if !reflect.DeepEqual(parts, []ufo.SavedPart{wantToolPart()}) {
		t.Fatalf("saved parts = %#v, want just the finished tool", parts)
	}
	if len(errs) != 1 || !errors.Is(errs[0], failure) {
		t.Fatalf("iterator errors = %v, want just %v", errs, failure)
	}
	history, err := conversation.DefaultThread().History(t.Context())
	if err != nil || len(history) != 0 {
		t.Fatalf("History() = (%#v, %v), want an empty history", history, err)
	}
}
