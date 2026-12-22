package ufake

import (
	"context"
	"log/slog"

	"ufo"
	"ufo/internal/uid"
)

// NewHarness returns a logging harness that completes turns immediately without storing them.
func NewHarness() ufo.Harness {
	return fakeHarness{logger: slog.Default()}
}

type fakeHarness struct {
	logger *slog.Logger
}

func (h fakeHarness) Session(ctx context.Context) (ufo.Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	id, err := uid.New()
	if err != nil {
		return nil, err
	}
	return h.GetSession(id), nil
}

func (h fakeHarness) GetSession(id string) ufo.Session {
	logger := h.logger.With("session_id", id)
	logger.Info("fake harness: session requested")
	return fakeSession{logger: logger, id: id}
}

type fakeSession struct {
	logger *slog.Logger
	id     string
}

func (s fakeSession) UID() string { return s.id }

func (s fakeSession) TrySubmit(ctx context.Context, _ string) ufo.SubmitResult {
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
	turn ufo.Turn
	err  error
}

func (fakeSubmitResult) IsSessionBusy() bool { return false }

func (r fakeSubmitResult) Turn() (ufo.Turn, error) { return r.turn, r.err }

type fakeTurn struct {
	id     string
	logger *slog.Logger
}

func (t fakeTurn) UID() string { return t.id }

func (t fakeTurn) Wait(ctx context.Context) (string, error) {
	t.logger.InfoContext(ctx, "fake harness: returning reply")
	return "fake reply", nil
}
