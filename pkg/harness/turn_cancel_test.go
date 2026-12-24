package ufo_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"testing/synctest"

	"github.com/dector/ufo/pkg/harness"
)

func cancelableTurn(t *testing.T, turn ufo.Turn) ufo.CancelableTurn {
	t.Helper()
	cancelable, ok := turn.(ufo.CancelableTurn)
	if !ok {
		t.Fatal("turn does not support cancellation")
	}
	return cancelable
}

type failureGateStore struct {
	*callbackStore
	fail func(context.Context, string) error
}

func (s failureGateStore) FailTurn(ctx context.Context, id, reason string) error {
	if err := s.fail(ctx, reason); err != nil {
		return err
	}
	return s.callbackStore.FailTurn(ctx, id, reason)
}

func TestCancelTurnWaitsForRunnerAndFinalization(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		runnerExit, storeExit := newGate(t), newGate(t)
		defer runnerExit.Release()
		defer storeExit.Release()
		abort := make(chan struct{})
		defer close(abort)
		runnerCanceled := make(chan error, 1)
		failureReason := make(chan string, 1)
		store := failureGateStore{
			callbackStore: storeFunc(func(context.Context, string, ufo.CompletedTurn) error { return nil }),
			fail: func(ctx context.Context, reason string) error {
				failureReason <- reason
				storeExit.Wait()
				return ctx.Err()
			},
		}
		runner := runnerFunc(func(ctx context.Context, _, input string) (string, error) {
			if input != "first" {
				return "next reply", nil
			}
			select {
			case <-abort:
				return "", nil
			case <-ctx.Done():
				runnerCanceled <- ctx.Err()
			}
			runnerExit.Wait()
			return "discard this reply", nil
		})
		conversation := newConversation(t, buildHarness(t, runner, store))
		turn := cancelableTurn(t, acceptedTurn(t, conversation.DefaultThread().TrySubmit(ctx, "first")))
		synctest.Wait()
		waited := waitAsync(ctx, turn)
		turn.Cancel()
		turn.Cancel()
		synctest.Wait()
		expectCall[error](t, runnerCanceled, context.Canceled)
		expectNoCall(t, failureReason, "store finalization before runner exit")
		expectNoCall(t, waited, "Wait result before runner exit")
		expectBusy(t, conversation.DefaultThread().TrySubmit(ctx, "still running"))

		runnerExit.Release()
		synctest.Wait()
		expectCall(t, failureReason, ufo.ErrTurnCanceled.Error())
		expectNoCall(t, waited, "Wait result before finalization")
		expectBusy(t, conversation.DefaultThread().TrySubmit(ctx, "still finalizing"))

		storeExit.Release()
		synctest.Wait()
		expectCall(t, waited, waitOutcome{err: ufo.ErrTurnCanceled})
		expectReply(t, acceptedTurn(t, conversation.DefaultThread().TrySubmit(ctx, "next")), "next reply")
	})
}

func TestCancelTurnAfterFinalizationStartsDoesNotChangeOutcome(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		complete := newGate(t)
		defer complete.Release()
		started := make(chan bool, 1)
		store := storeFunc(func(ctx context.Context, _ string, _ ufo.CompletedTurn) error {
			started <- true
			complete.Wait()
			return ctx.Err()
		})
		runner := runnerFunc(func(context.Context, string, string) (string, error) { return "reply", nil })
		conversation := newConversation(t, buildHarness(t, runner, store))
		turn := cancelableTurn(t, acceptedTurn(t, conversation.DefaultThread().TrySubmit(t.Context(), "input")))
		synctest.Wait()
		expectCall(t, started, true)
		turn.Cancel()
		complete.Release()
		expectReply(t, turn, "reply")
		turn.Cancel()
		expectReply(t, turn, "reply")
	})
}

func TestCanceledTurnKeepsSavedParts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newMemoryStore(t)
		finish := newGate(t)
		defer finish.Release()
		conversation := newConversation(t, buildHarness(t, toolThen(func() error {
			finish.Wait()
			return nil
		}), store))
		turn := submitLiveTurn(t, conversation)
		synctest.Wait()
		cancelableTurn(t, turn).Cancel()
		finish.Release()

		var parts []ufo.SavedPart
		var errs []error
		for part, err := range turn.PartsIter(t.Context()) {
			if err != nil {
				errs = append(errs, err)
				continue
			}
			parts = append(parts, part)
		}
		if !reflect.DeepEqual(parts, []ufo.SavedPart{wantToolPart()}) {
			t.Fatalf("PartsIter saved parts = %#v, want only the saved tool result", parts)
		}
		if len(errs) != 1 || !errors.Is(errs[0], ufo.ErrTurnCanceled) {
			t.Fatalf("PartsIter errors = %v, want just ErrTurnCanceled", errs)
		}
		if history, err := conversation.DefaultThread().History(t.Context()); err != nil || len(history) != 1 ||
			history[0].UID != turn.UID() || history[0].Status != ufo.HistoryTurnFailed || history[0].Failure != ufo.ErrTurnCanceled.Error() ||
			len(history[0].Steps) != 2 || !reflect.DeepEqual(history[0].Steps[1], wantToolPart().Tool.Result) {
			t.Fatalf("History() = (%#v, %v), want the canceled turn with the saved tool result", history, err)
		}
	})
}
