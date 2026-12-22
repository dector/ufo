package ufake

import (
	"context"
	"iter"
	"log/slog"
	"sync"
	"sync/atomic"

	"ufo"
	"ufo/internal/uid"
)

// NewHarness returns a logging harness that completes turns immediately without storing them.
func NewHarness() ufo.Harness {
	return &fakeHarness{logger: slog.Default()}
}

type fakeHarness struct {
	logger        *slog.Logger
	closed        atomic.Bool
	conversations sync.Map
}

func (h *fakeHarness) IsReadOnly() bool { return false }

// The fake has no runner, so session model settings do not affect its replies.
func (h *fakeHarness) Session(ufo.SessionOptions) ufo.Session {
	return fakeSession{harness: h}
}

func (h *fakeHarness) Close(context.Context) error {
	h.closed.Store(true)
	return nil
}

type fakeSession struct {
	harness *fakeHarness
}

func (s fakeSession) Conversation(ctx context.Context) (ufo.Conversation, error) {
	h := s.harness
	if h.closed.Load() {
		return nil, ufo.ErrHarnessClosed
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	id, err := uid.New()
	if err != nil {
		return nil, err
	}
	h.conversations.Store(id, struct{}{})
	return h.conversation(id), nil
}

func (s fakeSession) FindConversation(ctx context.Context, id string) (ufo.Conversation, error) {
	h := s.harness
	if h.closed.Load() {
		return nil, ufo.ErrHarnessClosed
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if _, ok := h.conversations.Load(id); !ok {
		return nil, ufo.ErrConversationNotFound
	}
	return h.conversation(id), nil
}

func (h *fakeHarness) conversation(id string) ufo.Conversation {
	logger := h.logger.With("conversation_id", id)
	logger.Info("fake harness: conversation requested")
	return fakeConversation{logger: logger, id: id, harness: h}
}

func (h *fakeHarness) History(ctx context.Context, _ string) ([]ufo.HistoryTurn, error) {
	if h.closed.Load() {
		return nil, ufo.ErrHarnessClosed
	}
	return nil, ctx.Err()
}

type fakeConversation struct {
	logger  *slog.Logger
	id      string
	harness *fakeHarness
}

func (s fakeConversation) UID() string { return s.id }

func (s fakeConversation) TrySubmit(ctx context.Context, _ string) ufo.SubmitResult {
	if s.harness.closed.Load() {
		return fakeSubmitResult{err: ufo.ErrHarnessClosed}
	}
	if err := ctx.Err(); err != nil {
		return fakeSubmitResult{err: err}
	}
	id, err := uid.New()
	if err != nil {
		return fakeSubmitResult{err: err}
	}
	s.logger.InfoContext(ctx, "fake harness: submission accepted")
	return fakeSubmitResult{turn: fakeTurn{id: id, logger: s.logger}}
}

type fakeSubmitResult struct {
	turn ufo.LiveTurn
	err  error
}

func (fakeSubmitResult) IsConversationBusy() bool { return false }

func (r fakeSubmitResult) Turn() (ufo.Turn, error) { return r.turn, r.err }

func (r fakeSubmitResult) LiveTurn() (ufo.LiveTurn, error) { return r.turn, r.err }

type fakeTurn struct {
	id     string
	logger *slog.Logger
}

func (t fakeTurn) UID() string { return t.id }

func (t fakeTurn) Wait(ctx context.Context) (string, error) {
	t.logger.InfoContext(ctx, "fake harness: returning reply")
	return "fake reply", nil
}

func (t fakeTurn) PartsIter(ctx context.Context) iter.Seq2[ufo.SavedPart, error] {
	return func(yield func(ufo.SavedPart, error) bool) {
		if err := ctx.Err(); err != nil {
			yield(ufo.SavedPart{}, err)
			return
		}
		reply, err := t.Wait(ctx)
		if err != nil {
			yield(ufo.SavedPart{}, err)
			return
		}
		yield(ufo.SavedPart{Assistant: &ufo.AssistantStep{Text: reply}}, nil)
	}
}
