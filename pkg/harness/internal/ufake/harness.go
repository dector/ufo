package ufake

import (
	"context"
	"iter"
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/dector/ufo/internal/uid"
	"github.com/dector/ufo/internal/utils"
	"github.com/dector/ufo/pkg/harness"
	"github.com/dector/ufo/pkg/tools"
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

// The fake has no runner, so session settings do not affect its replies.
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

func (s fakeSession) ConversationBuilder() ufo.ConversationBuilder {
	return fakeConversationBuilder{harness: s.harness}
}

type fakeConversationBuilder struct{ harness *fakeHarness }

func (b fakeConversationBuilder) WithModel(ufo.Model) ufo.ConversationBuilder { return b }

func (b fakeConversationBuilder) WithTools(tools.Tool, ...tools.Tool) ufo.ConversationBuilder {
	return b
}

func (b fakeConversationBuilder) WithNoTools() ufo.ConversationBuilder { return b }

func (b fakeConversationBuilder) WithWorkdir(string) ufo.ConversationBuilder { return b }

func (b fakeConversationBuilder) WithSystemPrompt(ufo.SystemPrompt) ufo.ConversationBuilder {
	return b
}

func (b fakeConversationBuilder) Build(ctx context.Context) (ufo.Conversation, error) {
	h := b.harness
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
	thread, err := uid.New()
	if err != nil {
		return nil, err
	}
	h.conversations.Store(id, thread)
	return h.conversation(id, thread), nil
}

func (b fakeConversationBuilder) MustBuild(ctx context.Context) ufo.Conversation {
	return utils.Must(b.Build(ctx))
}

func (s fakeSession) FindConversation(ctx context.Context, id string) (ufo.Conversation, error) {
	h := s.harness
	if h.closed.Load() {
		return nil, ufo.ErrHarnessClosed
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	thread, ok := h.conversations.Load(id)
	if !ok {
		return nil, ufo.ErrConversationNotFound
	}
	return h.conversation(id, thread.(string)), nil
}

func (h *fakeHarness) conversation(id, threadID string) ufo.Conversation {
	logger := h.logger.With("conversation_id", id, "thread_id", threadID)
	logger.Info("fake harness: conversation requested")
	return fakeConversation{id: id, thread: fakeThread{logger: logger, id: threadID, harness: h}}
}

type fakeConversation struct {
	id     string
	thread fakeThread
}

func (s fakeConversation) UID() string { return s.id }

func (s fakeConversation) DefaultThread() ufo.Thread { return s.thread }

type fakeThread struct {
	logger  *slog.Logger
	id      string
	harness *fakeHarness
}

func (s fakeThread) UID() string { return s.id }

func (s fakeThread) History(ctx context.Context) ([]ufo.HistoryTurn, error) {
	return nil, s.check(ctx)
}

func (s fakeThread) SystemMessages(ctx context.Context) ([]ufo.SystemMessage, error) {
	return nil, s.check(ctx)
}

func (s fakeThread) SetSystemPrompt(ctx context.Context, _ ufo.SystemPrompt) error {
	return s.check(ctx)
}

func (s fakeThread) check(ctx context.Context) error {
	if s.harness.closed.Load() {
		return ufo.ErrHarnessClosed
	}
	return ctx.Err()
}

func (s fakeThread) TrySubmit(ctx context.Context, _ string) ufo.SubmitResult {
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
