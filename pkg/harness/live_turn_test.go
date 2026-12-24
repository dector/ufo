package ufo_test

import (
	"context"
	"errors"
	"path/filepath"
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
		if err := save(ufo.ToolResultStep{CallID: "call-1", Status: ufo.ToolCallSucceeded, Summary: "Report loaded", Output: []byte("report body")}); err != nil {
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
		Result: ufo.ToolResultStep{CallID: "call-1", Status: ufo.ToolCallSucceeded, Summary: "Report loaded", Output: []byte("report body")},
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

func TestFailedTurnKeepsSavedProgressInLiveAndReopenedHistory(t *testing.T) {
	ctx := t.Context()
	failure := errors.New("runner failed after tool finished")
	path := filepath.Join(t.TempDir(), "chat.db")
	writer := ufo.NewBuilder().WithSQLiteStore(path).WithRunner(toolThen(func() error { return failure })).MustBuild()
	t.Cleanup(func() { _ = writer.Close(context.Background()) })
	conversation := newConversation(t, writer)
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
	if err := writer.Close(ctx); err != nil {
		t.Fatal(err)
	}
	want := []ufo.HistoryTurn{{
		UID: turn.UID(), Input: "Summarize the report", Status: ufo.HistoryTurnFailed, Failure: failure.Error(),
		Steps: []ufo.TurnStep{ufo.AssistantStep{ToolCalls: []ufo.ToolCall{wantToolPart().Tool.Call}}, wantToolPart().Tool.Result},
	}}
	findThread := func(h ufo.Harness) ufo.Thread {
		t.Helper()
		found, err := h.Session(ufo.SessionOptions{}).FindConversation(ctx, conversation.UID())
		if err != nil {
			t.Fatal(err)
		}
		return found.DefaultThread()
	}
	assertHistory := func(thread ufo.Thread) {
		t.Helper()
		if got, err := thread.History(ctx); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("History() = (%#v, %v), want %#v", got, err, want)
		}
	}
	reader := ufo.NewBuilder().WithSQLiteStore(path).ReadOnly().MustBuild()
	t.Cleanup(func() { _ = reader.Close(context.Background()) })
	assertHistory(findThread(reader))

	followUp := historyRunnerFunc(func(_ context.Context, _, _ string, prior []ufo.HistoryTurn) (ufo.RunResult, error) {
		if len(prior) != 0 {
			t.Errorf("runner context = %#v, want no failed turns", prior)
		}
		return ufo.RunResult{Steps: assistantSteps("done")}, nil
	})
	reopened := ufo.NewBuilder().WithSQLiteStore(path).WithRunner(followUp).MustBuild()
	t.Cleanup(func() { _ = reopened.Close(context.Background()) })
	thread := findThread(reopened)
	next := acceptedTurn(t, thread.TrySubmit(ctx, "Follow up"))
	expectReply(t, next, "done")
	want = append(want, ufo.HistoryTurn{UID: next.UID(), Input: "Follow up", Status: ufo.HistoryTurnCompleted, Steps: assistantSteps("done")})
	assertHistory(thread)
}
