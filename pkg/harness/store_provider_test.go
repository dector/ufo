package ufo_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/dector/ufo/pkg/harness"
)

func TestStoreProviderReceivesBuildMode(t *testing.T) {
	for _, tc := range []struct {
		name     string
		readOnly bool
	}{
		{name: "writable"},
		{name: "read-only", readOnly: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newMemoryStore(t)
			var modes []ufo.StoreArgs
			builder := ufo.NewBuilder().WithStoreProvider(func(args ufo.StoreArgs) (ufo.HistoryStore, func() error, error) {
				modes = append(modes, args)
				return store, nil, nil
			})
			if tc.readOnly {
				builder.ReadOnly()
			} else {
				builder.WithRunner(runnerFunc(func(context.Context, string, string) (string, error) {
					return "reply", nil
				}))
			}
			if len(modes) != 0 {
				t.Fatalf("provider called before Build: %v", modes)
			}
			h, err := builder.Build()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = h.Close(context.Background()) })
			if len(modes) != 1 || modes[0].ReadOnly != tc.readOnly {
				t.Fatalf("provider args = %v, want one call with ReadOnly = %v", modes, tc.readOnly)
			}
			if h.IsReadOnly() != tc.readOnly {
				t.Fatalf("IsReadOnly() = %v, want %v", h.IsReadOnly(), tc.readOnly)
			}
		})
	}
}

func TestHarnessCloseDrainsAcceptedTurnBeforeCleanup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		runGate := newGate(t)
		calls := make(chan string, 3)
		store := storeFunc(func(context.Context, string, ufo.CompletedTurn) error {
			calls <- "save"
			return nil
		})
		h, err := ufo.NewBuilder().
			WithStoreProvider(func(ufo.StoreArgs) (ufo.HistoryStore, func() error, error) {
				return store, func() error {
					calls <- "cleanup"
					return nil
				}, nil
			}).
			WithRunner(runnerFunc(func(context.Context, string, string) (string, error) {
				runGate.Wait()
				return "reply", nil
			})).Build()
		if err != nil {
			t.Fatal(err)
		}
		conversation := newConversation(t, h)
		turn := acceptedTurn(t, conversation.DefaultThread().TrySubmit(ctx, "accepted"))

		closeCtx, cancel := context.WithCancel(ctx)
		cancel()
		if err := h.Close(closeCtx); !errors.Is(err, context.Canceled) {
			t.Fatalf("Close(canceled) = %v, want context.Canceled", err)
		}
		if _, err := conversation.DefaultThread().TrySubmit(ctx, "new").Turn(); !errors.Is(err, ufo.ErrHarnessClosed) {
			t.Fatalf("TrySubmit after Close = %v, want ErrHarnessClosed", err)
		}
		synctest.Wait()
		expectNoCall(t, calls, "save or cleanup before the runner finished")

		runGate.Release()
		if err := h.Close(ctx); err != nil {
			t.Fatal(err)
		}
		expectReply(t, turn, "reply")
		expectCall(t, calls, "save")
		expectCall(t, calls, "cleanup")
		if err := h.Close(ctx); err != nil {
			t.Fatal(err)
		}
		expectNoCall(t, calls, "repeated cleanup")
	})
}
