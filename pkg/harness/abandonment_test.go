package ufo_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/dector/ufo/pkg/harness"
)

func TestConversationAbandonment(t *testing.T) {
	for _, mode := range []string{"manual", "auto on find", "read-only"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "chat.db")
			store, err := ufo.NewSQLiteStore(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = store.Close() })
			first, other := createStoredConversation(t, store), createStoredConversation(t, store)
			id := first.ConversationUID
			accept := func(threadID string, start bool) string {
				turnID, err := store.AcceptTurn(ctx, threadID, "saved prompt")
				if err != nil {
					t.Fatal(err)
				}
				if start {
					if err := store.StartTurn(ctx, turnID); err != nil {
						t.Fatal(err)
					}
				}
				return turnID
			}
			completed := accept(first.ThreadUID, true)
			if err := store.CompleteTurn(ctx, completed, assistantSteps("finished")); err != nil {
				t.Fatal(err)
			}
			accepted, running, otherRunning := accept(first.ThreadUID, false), accept(first.ThreadUID, true), accept(other.ThreadUID, true)
			if err := store.(ufo.PartsStore).AppendTurnStep(ctx, running, ufo.AssistantStep{Text: "partial"}); err != nil {
				t.Fatal(err)
			}
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}

			builder := ufo.NewBuilder().WithSQLiteStore(path).WithRunner(runnerFunc(func(context.Context, string, string) (string, error) {
				t.Error("recovery should not invoke the runner")
				return "", nil
			}))
			if mode != "manual" {
				builder.WithAutoAbandonOnFind()
			}
			if mode == "read-only" {
				builder.ReadOnly()
			}
			h, err := builder.Build()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = h.Close(ctx) })

			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			checkStatus := func(turnID, want string) {
				t.Helper()
				var status string
				if err := db.QueryRowContext(ctx, "SELECT status FROM turns WHERE uid = ?", turnID).Scan(&status); err != nil || status != want {
					t.Fatalf("turn %q: status = %q, err = %v; want %q", turnID, status, err, want)
				}
			}
			checkStatus(running, "running") // Build alone never marks turns.
			conversation, err := h.Session(ufo.SessionOptions{}).FindConversation(ctx, id)
			if err != nil || conversation.UID() != id {
				t.Fatalf("FindConversation: %v, %v", conversation, err)
			}
			recoverer := h.(ufo.ConversationAbandoner)
			switch mode {
			case "manual":
				checkStatus(running, "running") // Default find does not write.
				if n, err := recoverer.MarkAbandonedIfNeeded(ctx, id); n != 1 || err != nil {
					t.Fatalf("manual recovery = %d, %v; want 1, nil", n, err)
				}
			case "auto on find":
				checkStatus(running, "abandoned")
			case "read-only":
				if n, err := recoverer.MarkAbandonedIfNeeded(ctx, id); n != 0 || !errors.Is(err, ufo.ErrReadOnly) {
					t.Fatalf("read-only recovery = %d, %v; want 0, ErrReadOnly", n, err)
				}
			}
			if mode == "read-only" {
				checkStatus(running, "running")
			} else {
				checkStatus(running, "abandoned")
				if n, err := recoverer.MarkAbandonedIfNeeded(ctx, id); n != 0 || err != nil {
					t.Fatalf("repeat recovery = %d, %v; want 0, nil", n, err)
				}
				if _, err := recoverer.MarkAbandonedIfNeeded(ctx, "missing"); !errors.Is(err, ufo.ErrConversationNotFound) {
					t.Fatalf("unknown conversation recovery = %v; want ErrConversationNotFound", err)
				}
			}
			checkStatus(accepted, "accepted")
			checkStatus(completed, "completed")
			checkStatus(otherRunning, "running")
			history, err := conversation.DefaultThread().History(ctx)
			if err != nil || len(history) == 0 || history[0].UID != completed || history[0].Status != ufo.HistoryTurnCompleted {
				t.Fatalf("History() = (%+v, %v), want the completed turn first", history, err)
			}
			if mode == "read-only" {
				if len(history) != 1 {
					t.Fatalf("History() = %+v, want only the completed turn", history)
				}
			} else if len(history) != 2 || history[1].UID != running || history[1].Status != ufo.HistoryTurnAbandoned ||
				history[1].Failure != "" || len(history[1].Steps) != 1 || !reflect.DeepEqual(history[1].Steps, assistantSteps("partial")) {
				t.Fatalf("History() = %+v, want completed then abandoned with its saved step", history)
			}
			var partial string
			if err := db.QueryRowContext(ctx, `SELECT json_extract(payload, '$.text') FROM conversation_entries
				WHERE turn_uid = ? AND kind = 'assistant'`, running).Scan(&partial); err != nil || partial != "partial" {
				t.Fatalf("saved part = %q, %v; want partial, nil", partial, err)
			}
		})
	}
}

func TestAbandonmentRejectsActiveTurn(t *testing.T) {
	ctx := context.Background()
	started, release := make(chan struct{}), make(chan struct{})
	h, err := ufo.NewBuilder().WithInMemoryStore().WithAutoAbandonOnFind().WithRunner(runnerFunc(func(context.Context, string, string) (string, error) {
		close(started)
		<-release
		return "done", nil
	})).Build()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close(ctx) })
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	session := h.Session(ufo.SessionOptions{})
	conversation, err := session.ConversationBuilder().Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := conversation.DefaultThread().TrySubmit(ctx, "hello").Turn()
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if n, err := h.(ufo.ConversationAbandoner).MarkAbandonedIfNeeded(ctx, conversation.UID()); n != 0 || !errors.Is(err, ufo.ErrConversationBusy) {
		t.Errorf("manual recovery = %d, %v; want 0, ErrConversationBusy", n, err)
	}
	if _, err := session.FindConversation(ctx, conversation.UID()); !errors.Is(err, ufo.ErrConversationBusy) {
		t.Errorf("auto recovery = %v; want ErrConversationBusy", err)
	}
	unblock()
	if reply, err := turn.Wait(ctx); reply != "done" || err != nil {
		t.Fatalf("active turn = %q, %v; want done, nil", reply, err)
	}
}

func TestAbandonmentRequiresStoreSupport(t *testing.T) {
	ctx := context.Background()
	store := newMemoryStore(t)
	builder := ufo.NewBuilder().WithStoreProvider(func(ufo.StoreArgs) (ufo.HistoryStore, func() error, error) {
		return struct{ ufo.Store }{store}, nil, nil
	}).WithRunner(runnerFunc(func(context.Context, string, string) (string, error) { return "", nil }))
	h, err := builder.Build()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close(ctx) })
	if _, err := h.(ufo.ConversationAbandoner).MarkAbandonedIfNeeded(ctx, "any"); !errors.Is(err, ufo.ErrAbandonmentUnavailable) {
		t.Errorf("manual recovery = %v; want ErrAbandonmentUnavailable", err)
	}
	if _, err := builder.WithAutoAbandonOnFind().Build(); !errors.Is(err, ufo.ErrAbandonmentUnavailable) {
		t.Errorf("auto recovery build = %v; want ErrAbandonmentUnavailable", err)
	}
}
