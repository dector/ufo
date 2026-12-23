package ufo_test

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dector/ufo/internal/uid"
	"github.com/dector/ufo/pkg/harness"
)

type runnerFunc func(context.Context, string, string) (string, error)

func (f runnerFunc) Run(ctx context.Context, id, input string, _ []ufo.HistoryTurn) (ufo.RunResult, error) {
	reply, err := f(ctx, id, input)
	return ufo.RunResult{Steps: assistantSteps(reply)}, err
}

func assistantSteps(text string) []ufo.TurnStep {
	return []ufo.TurnStep{ufo.AssistantStep{Text: text}}
}

type callbackStore struct {
	save    func(context.Context, string, ufo.CompletedTurn) error
	pending sync.Map
}

type pendingInput struct{ conversationID, input string }

func storeFunc(save func(context.Context, string, ufo.CompletedTurn) error) *callbackStore {
	return &callbackStore{save: save}
}

func (s *callbackStore) AppendTurn(ctx context.Context, id string, turn ufo.CompletedTurn) error {
	return s.save(ctx, id, turn)
}

func (*callbackStore) CreateConversation(context.Context, ufo.ConversationOptions) (ufo.ConversationIDs, error) {
	return ufo.ConversationIDs{ConversationUID: "one", ThreadUID: "one"}, nil
}

func (*callbackStore) LookupConversation(_ context.Context, id string) (ufo.ConversationInfo, error) {
	if id == "one" || id == "two" {
		return ufo.ConversationInfo{ThreadUID: id}, nil
	}
	return ufo.ConversationInfo{}, ufo.ErrConversationNotFound
}

func (*callbackStore) History(context.Context, string) ([]ufo.HistoryTurn, error) {
	return nil, nil
}

func (*callbackStore) SystemMessages(context.Context, string) ([]ufo.SystemMessage, error) {
	return nil, nil
}

func (*callbackStore) SetSystemPrompt(context.Context, string, ufo.SystemPrompt) error { return nil }

func (s *callbackStore) AcceptTurn(_ context.Context, conversationID, input string) (string, error) {
	id, err := uid.New()
	if err != nil {
		return "", err
	}
	s.pending.Store(id, pendingInput{conversationID, input})
	return id, nil
}

func (*callbackStore) StartTurn(context.Context, string) error { return nil }

func (s *callbackStore) CompleteTurn(ctx context.Context, id string, steps []ufo.TurnStep) error {
	value, ok := s.pending.LoadAndDelete(id)
	if !ok {
		return errors.New("test store: unknown accepted turn")
	}
	turn := value.(pendingInput)
	return s.save(ctx, turn.conversationID, ufo.CompletedTurn{Input: turn.input, Steps: steps})
}

func (s *callbackStore) FailTurn(_ context.Context, id, _ string) error {
	s.pending.Delete(id)
	return nil
}

// TestBuilderRequiresStoreAndRunner checks that callers must provide both dependencies.
// Failing at build time catches misconfiguration before a caller can submit a turn
// that the harness cannot run or save.
func TestBuilderRequiresStoreAndRunner(t *testing.T) {
	runner := runnerFunc(func(context.Context, string, string) (string, error) { return "reply", nil })
	store := newMemoryStore(t)
	for _, tc := range []struct {
		name       string
		withStore  bool
		withRunner bool
	}{
		{name: "neither"},
		{name: "missing runner", withStore: true},
		{name: "missing store", withRunner: true},
		{name: "both", withStore: true, withRunner: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := ufo.NewBuilder()
			if tc.withStore {
				b = b.WithStoreProvider(provideTestStore(store))
			}
			if tc.withRunner {
				b = b.WithRunner(runner)
			}

			// Check which configurations build, not the wording of validation errors.
			h, err := b.Build()
			if tc.withStore && tc.withRunner {
				if err != nil || h == nil {
					t.Fatalf("Build() = (%v, %v), want a harness and no error", h, err)
				}
			} else if err == nil {
				t.Fatal("Build() succeeded with a missing dependency")
			}
		})
	}
}

// TestTurnLifecycle checks that callers can look up a conversation without starting work
// and submit a turn without waiting for it. Reserving by ID through the save prevents
// overlapping turns across sessions without blocking unrelated conversations.
// Busy inputs are rejected rather than queued so callers decide whether to retry.
// Wait reports a reply only after saving, so success means the exchange is in the store.
func TestTurnLifecycle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		type runCall struct{ id, input string }
		type saveCall struct {
			id   string
			turn ufo.CompletedTurn
		}
		runs := make(chan runCall, 8)
		saves := make(chan saveCall, 8)
		runGate, saveGate := newGate(t), newGate(t)

		h := buildHarness(t, runnerFunc(func(_ context.Context, id, input string) (string, error) {
			runs <- runCall{id, input}
			if input == "first" {
				runGate.Wait()
			}
			return "reply to " + input, nil
		}), storeFunc(func(_ context.Context, id string, turn ufo.CompletedTurn) error {
			saves <- saveCall{id, turn}
			if turn.Input == "first" {
				saveGate.Wait()
			}
			return nil
		}))

		// Looking up a conversation does not start or save turns.
		conversation := findConversation(t, h, "one")
		otherSession := h.Session(ufo.SessionOptions{Model: ufo.Model{ID: "another-model"}})
		sameID, err := otherSession.FindConversation(ctx, "one")
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		expectNoCall(t, runs, "runner call during conversation lookup")
		expectNoCall(t, saves, "save during conversation lookup")

		// Submission returns an accepted turn even though the runner cannot finish yet.
		first := acceptedTurn(t, conversation.DefaultThread().TrySubmit(ctx, "first"))
		synctest.Wait()
		expectCall(t, runs, runCall{"one", "first"})
		expectNoCall(t, saves, "save before the runner finished")
		expectBusy(t, sameID.DefaultThread().TrySubmit(ctx, "rejected during run"))

		// The same ID stays busy through saving, and Wait cannot return the unsaved reply.
		runGate.Release()
		waited := waitAsync(ctx, first)
		synctest.Wait()
		expectCall(t, saves, saveCall{"one", ufo.CompletedTurn{Input: "first", Steps: assistantSteps("reply to first")}})
		expectNoCall(t, waited, "Wait result before save finished")
		expectBusy(t, sameID.DefaultThread().TrySubmit(ctx, "rejected during save"))

		// A different ID can complete a turn while the first ID is still saving.
		other := acceptedTurn(t, findConversation(t, h, "two").DefaultThread().TrySubmit(ctx, "other"))
		expectReply(t, other, "reply to other")
		expectCall(t, runs, runCall{"two", "other"})
		expectCall(t, saves, saveCall{"two", ufo.CompletedTurn{Input: "other", Steps: assistantSteps("reply to other")}})

		// Once saved, Wait returns the reply and the original ID is immediately reusable.
		saveGate.Release()
		got := <-waited
		if got.reply != "reply to first" || got.err != nil {
			t.Fatalf("Wait() = (%q, %v), want (%q, nil)", got.reply, got.err, "reply to first")
		}
		next := acceptedTurn(t, sameID.DefaultThread().TrySubmit(ctx, "next"))
		expectReply(t, next, "reply to next")
		synctest.Wait()
		expectCall(t, runs, runCall{"one", "next"})
		expectCall(t, saves, saveCall{"one", ufo.CompletedTurn{Input: "next", Steps: assistantSteps("reply to next")}})

		// The rejected inputs were not run, saved, or queued to run after release.
		expectNoCall(t, runs, "extra runner call")
		expectNoCall(t, saves, "extra store call")
	})
}

// TestCanceledSubmissionDoesNotStartTurn checks that a caller can cancel before
// submission without starting work or changing conversation history.
func TestCanceledSubmissionDoesNotStartTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		runs := make(chan string, 1)
		saves := make(chan ufo.CompletedTurn, 1)
		h := buildHarness(t, runnerFunc(func(_ context.Context, _, input string) (string, error) {
			runs <- input
			return "reply", nil
		}), storeFunc(func(_ context.Context, _ string, turn ufo.CompletedTurn) error {
			saves <- turn
			return nil
		}))

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		result := findConversation(t, h, "one").DefaultThread().TrySubmit(ctx, "canceled")
		if turn, err := result.Turn(); turn != nil || !errors.Is(err, context.Canceled) || result.IsConversationBusy() {
			t.Fatalf("canceled submission: Turn() = (%v, %v), busy = %t", turn, err, result.IsConversationBusy())
		}
		synctest.Wait()
		expectNoCall(t, runs, "runner call for canceled submission")
		expectNoCall(t, saves, "store call for canceled submission")
	})
}

// TestAcceptedTurnOutlivesSubmissionContext checks that cancellation and deadlines
// belong to submission, not the accepted turn. Values are retained so the runner
// can still correlate background work with the original request.
func TestAcceptedTurnOutlivesSubmissionContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		type contextKey struct{}
		runContexts := make(chan context.Context, 1)
		runGate := newGate(t)
		h := buildHarness(t, runnerFunc(func(ctx context.Context, _, _ string) (string, error) {
			runContexts <- ctx
			runGate.Wait()
			return "reply", ctx.Err()
		}), newMemoryStore(t))
		conversation := newConversation(t, h)

		ctx := context.WithValue(context.Background(), contextKey{}, "trace")
		submitCtx, cancelSubmit := context.WithTimeout(ctx, time.Hour)
		defer cancelSubmit()
		turn := acceptedTurn(t, conversation.DefaultThread().TrySubmit(submitCtx, "accepted"))
		runCtx := <-runContexts
		if got := runCtx.Value(contextKey{}); got != "trace" {
			t.Errorf("runner context value = %v, want trace", got)
		}
		if deadline, ok := runCtx.Deadline(); ok {
			t.Errorf("runner context inherited submission deadline %v", deadline)
		}

		// Cancel while the runner is blocked: the turn must still finish and save.
		cancelSubmit()
		if err := runCtx.Err(); err != nil {
			t.Errorf("runner context canceled with submission: %v", err)
		}
		runGate.Release()
		expectReply(t, turn, "reply")
	})
}

// TestCancelingWaitDoesNotCancelTurn checks that callers can stop waiting without
// discarding an accepted turn. Another Wait must still be able to get the saved reply.
func TestCancelingWaitDoesNotCancelTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		runGate := newGate(t)
		saves := make(chan ufo.CompletedTurn, 1)
		h := buildHarness(t, runnerFunc(func(ctx context.Context, _, _ string) (string, error) {
			runGate.Wait()
			return "reply", ctx.Err()
		}), storeFunc(func(ctx context.Context, _ string, turn ufo.CompletedTurn) error {
			saves <- turn
			return ctx.Err()
		}))
		ctx := context.Background()
		turn := acceptedTurn(t, findConversation(t, h, "one").DefaultThread().TrySubmit(ctx, "accepted"))

		waitCtx, cancelWait := context.WithCancel(ctx)
		defer cancelWait()
		waited := waitAsync(waitCtx, turn)
		synctest.Wait()
		expectNoCall(t, waited, "Wait result before cancellation")
		cancelWait()
		if got := <-waited; !errors.Is(got.err, context.Canceled) {
			t.Fatalf("canceled Wait() error = %v, want context.Canceled", got.err)
		}

		runGate.Release()
		expectReply(t, turn, "reply")
		expectCall(t, saves, ufo.CompletedTurn{Input: "accepted", Steps: assistantSteps("reply")})
	})
}

// TestTurnFailuresReleaseConversation checks that Wait reports runner and store failures
// without returning a reply. This keeps incomplete exchanges out of successful results
// and lets callers distinguish submission from execution failure. Either failure must
// also release the reservation so one failed turn does not strand the conversation.
func TestTurnFailuresReleaseConversation(t *testing.T) {
	for _, failAt := range []string{"runner", "store"} {
		t.Run(failAt, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := context.Background()
				failure := errors.New("test failure")
				saves := make(chan ufo.CompletedTurn, 4)
				h := buildHarness(t, runnerFunc(func(_ context.Context, _, input string) (string, error) {
					if failAt == "runner" && input == "fail" {
						return "reply", failure
					}
					return "reply", nil
				}), storeFunc(func(_ context.Context, _ string, turn ufo.CompletedTurn) error {
					saves <- turn
					if failAt == "store" && turn.Input == "fail" {
						return failure
					}
					return nil
				}))
				conversation := findConversation(t, h, "one")

				// Submission succeeds; execution failures come from Wait and never expose a reply.
				turn := acceptedTurn(t, conversation.DefaultThread().TrySubmit(ctx, "fail"))
				if reply, err := turn.Wait(ctx); reply != "" || !errors.Is(err, failure) {
					t.Fatalf("Wait() = (%q, %v), want an empty reply and the %s error", reply, err, failAt)
				}
				synctest.Wait()
				// Store saves complete exchanges only, so a failed run must not reach it.
				if failAt == "runner" {
					expectNoCall(t, saves, "store call after runner failure")
				} else {
					expectCall(t, saves, ufo.CompletedTurn{Input: "fail", Steps: assistantSteps("reply")})
				}

				// Neither kind of failure leaves the conversation reserved.
				retry := acceptedTurn(t, conversation.DefaultThread().TrySubmit(ctx, "retry"))
				expectReply(t, retry, "reply")
				expectCall(t, saves, ufo.CompletedTurn{Input: "retry", Steps: assistantSteps("reply")})
			})
		})
	}
}

// A gate holds a fake at a specific step until the test releases it.
type gate struct {
	done    <-chan struct{}
	release func()
}

func newGate(t *testing.T) gate {
	done := make(chan struct{})
	g := gate{done: done, release: sync.OnceFunc(func() { close(done) })}
	// Unblock the fake on early failure, too.
	t.Cleanup(g.Release)
	return g
}

func (g gate) Wait()    { <-g.done }
func (g gate) Release() { g.release() }

type waitOutcome struct {
	reply string
	err   error
}

func waitAsync(ctx context.Context, turn ufo.Turn) <-chan waitOutcome {
	// Buffer the result so the goroutine can exit even if the test fails before reading it.
	result := make(chan waitOutcome, 1)
	go func() {
		reply, err := turn.Wait(ctx)
		result <- waitOutcome{reply, err}
	}()
	return result
}

func newMemoryStore(t *testing.T) ufo.InMemoryStore {
	t.Helper()
	store, err := ufo.NewInMemoryStore()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func findConversation(t *testing.T, h ufo.Harness, uid string) ufo.Conversation {
	t.Helper()
	conversation, err := h.Session(ufo.SessionOptions{}).FindConversation(context.Background(), uid)
	if err != nil {
		t.Fatalf("FindConversation(%q): %v", uid, err)
	}
	return conversation
}

func newConversation(t *testing.T, h ufo.Harness) ufo.Conversation {
	t.Helper()
	conversation, err := h.Session(ufo.SessionOptions{}).ConversationBuilder().Build(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return conversation
}

func buildHarness(t *testing.T, runner ufo.Runner, store ufo.Store) ufo.Harness {
	t.Helper()
	h, err := ufo.NewBuilder().WithStoreProvider(provideTestStore(store)).WithRunner(runner).Build()
	if err != nil || h == nil {
		t.Fatalf("Build() = (%v, %v), want a harness and no error", h, err)
	}
	return h
}

func provideTestStore(store ufo.Store) ufo.StoreProvider {
	return func(ufo.StoreArgs) (ufo.HistoryStore, func() error, error) {
		return store, nil, nil
	}
}

func acceptedTurn(t *testing.T, result ufo.SubmitResult) ufo.Turn {
	t.Helper()
	turn, err := result.Turn()
	if turn == nil || err != nil || result.IsConversationBusy() {
		t.Fatalf("accepted submission: Turn() = (%v, %v), busy = %t", turn, err, result.IsConversationBusy())
	}
	return turn
}

func expectBusy(t *testing.T, result ufo.SubmitResult) {
	t.Helper()
	turn, err := result.Turn()
	if turn != nil || err != ufo.ErrConversationBusy || !result.IsConversationBusy() {
		t.Fatalf("busy submission: Turn() = (%v, %v), busy = %t", turn, err, result.IsConversationBusy())
	}
}

func expectReply(t *testing.T, turn ufo.Turn, want string) {
	t.Helper()
	if reply, err := turn.Wait(context.Background()); reply != want || err != nil {
		t.Fatalf("Wait() = (%q, %v), want (%q, nil)", reply, err, want)
	}
}

func expectCall[T any](t *testing.T, calls <-chan T, want T) {
	t.Helper()
	select {
	case got := <-calls:
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("call = %+v, want %+v", got, want)
		}
	default:
		t.Fatalf("missing call: want %+v", want)
	}
}

func expectNoCall[T any](t *testing.T, calls <-chan T, description string) {
	t.Helper()
	select {
	case got := <-calls:
		t.Fatalf("unexpected %s: %+v", description, got)
	default:
	}
}
