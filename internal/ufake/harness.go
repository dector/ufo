package ufake

import (
	"context"
	"iter"
	"log/slog"
	"sync/atomic"

	"ufo"
	"ufo/internal/uid"
)

// NewHarness returns a logging harness that completes turns immediately without storing them.
func NewHarness() ufo.Harness {
	return &fakeHarness{logger: slog.Default()}
}

type fakeHarness struct {
	logger *slog.Logger
	closed atomic.Bool
}

func (h *fakeHarness) IsReadOnly() bool { return false }

func (h *fakeHarness) Close(context.Context) error {
	h.closed.Store(true)
	return nil
}

func (h *fakeHarness) Session(ctx context.Context) (ufo.Session, error) {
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
	return h.GetSession(id), nil
}

func (h *fakeHarness) GetSession(id string) ufo.Session {
	logger := h.logger.With("session_id", id)
	logger.Info("fake harness: session requested")
	return fakeSession{logger: logger, id: id, harness: h}
}

func (h *fakeHarness) History(ctx context.Context, _ string) ([]ufo.HistoryTurn, error) {
	if h.closed.Load() {
		return nil, ufo.ErrHarnessClosed
	}
	return nil, ctx.Err()
}

type fakeSession struct {
	logger  *slog.Logger
	id      string
	harness *fakeHarness
}

func (s fakeSession) UID() string { return s.id }

func (s fakeSession) TrySubmit(ctx context.Context, _ string) ufo.SubmitResult {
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

func (fakeSubmitResult) IsSessionBusy() bool { return false }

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
