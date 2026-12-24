package ufo_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/dector/ufo/pkg/harness"
)

type historyRunnerFunc func(context.Context, string, string, []ufo.HistoryTurn) (ufo.RunResult, error)

func (f historyRunnerFunc) Run(ctx context.Context, id, input string, history []ufo.HistoryTurn) (ufo.RunResult, error) {
	return f(ctx, id, input, history)
}

func TestRunnerReceivesPriorSavedTurns(t *testing.T) {
	ctx := context.Background()
	seen := make(chan []ufo.HistoryTurn, 1)
	runner := historyRunnerFunc(func(_ context.Context, _, input string, history []ufo.HistoryTurn) (ufo.RunResult, error) {
		seen <- history
		if input == "What's my name?" && len(history) > 0 && history[0].Input == "My name is Sam" {
			return ufo.RunResult{Steps: assistantSteps("Sam")}, nil
		}
		return ufo.RunResult{Steps: assistantSteps("OK")}, nil
	})
	h := buildHarness(t, runner, newMemoryStore(t))

	one, two := newConversation(t, h).UID(), newConversation(t, h).UID()
	for _, tc := range []struct {
		id, input, reply string
		prior            []ufo.HistoryTurn
	}{
		{id: one, input: "My name is Sam", reply: "OK"},
		{id: two, input: "My name is Alex", reply: "OK"},
		{id: one, input: "I'm back", reply: "OK", prior: []ufo.HistoryTurn{
			{Input: "My name is Sam", Steps: assistantSteps("OK")},
		}},
		{id: one, input: "What's my name?", reply: "Sam", prior: []ufo.HistoryTurn{
			{Input: "My name is Sam", Steps: assistantSteps("OK")},
			{Input: "I'm back", Steps: assistantSteps("OK")},
		}},
	} {
		turn := acceptedTurn(t, findConversation(t, h, tc.id).DefaultThread().TrySubmit(ctx, tc.input))
		expectReply(t, turn, tc.reply)
		got := <-seen
		if !slices.EqualFunc(got, tc.prior, func(a, b ufo.HistoryTurn) bool {
			return a.Input == b.Input && reflect.DeepEqual(a.Steps, b.Steps)
		}) {
			t.Errorf("runner history for %q in %q = %+v, want %+v", tc.input, tc.id, got, tc.prior)
		}
	}
}

type historyReadStore struct {
	ufo.Store
	read func(context.Context, string) ([]ufo.HistoryTurn, error)
}

func (s historyReadStore) History(ctx context.Context, id string) ([]ufo.HistoryTurn, error) {
	return s.read(ctx, id)
}

func TestHistoryReadFailureSkipsRunnerAndReleasesConversation(t *testing.T) {
	ctx := context.Background()
	failure := errors.New("test history error")
	store := newMemoryStore(t)
	failRead := true
	reads := historyReadStore{Store: store, read: func(ctx context.Context, id string) ([]ufo.HistoryTurn, error) {
		if failRead {
			return nil, failure
		}
		return store.History(ctx, id)
	}}
	runs := make(chan string, 2)
	h := buildHarness(t, runnerFunc(func(_ context.Context, _, input string) (string, error) {
		runs <- input
		return "OK", nil
	}), reads)
	conversation := newConversation(t, h)

	turn := acceptedTurn(t, conversation.DefaultThread().TrySubmit(ctx, "first"))
	if reply, err := turn.Wait(ctx); reply != "" || !errors.Is(err, failure) {
		t.Fatalf("Wait() = (%q, %v), want an empty reply and the history error", reply, err)
	}
	expectNoCall(t, runs, "runner call after history read failed")
	if history, err := store.History(ctx, conversation.DefaultThread().UID()); err != nil || len(history) != 1 ||
		history[0].UID != turn.UID() || history[0].Input != "first" || history[0].Status != ufo.HistoryTurnFailed || len(history[0].Steps) != 0 {
		t.Fatalf("History() = (%+v, %v), want the failed input without steps", history, err)
	}

	failRead = false
	turn = acceptedTurn(t, conversation.DefaultThread().TrySubmit(ctx, "retry"))
	expectReply(t, turn, "OK")
	expectCall(t, runs, "retry")
}
