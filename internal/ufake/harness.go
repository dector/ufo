package ufake

import (
	"context"
	"log/slog"

	"ufo"
)

// NewHarness returns a logging harness that completes turns immediately without storing them.
func NewHarness() ufo.Harness {
	return fakeHarness{logger: slog.Default()}
}

type fakeHarness struct {
	logger *slog.Logger
}

func (h fakeHarness) Session(id string) ufo.Session {
	logger := h.logger.With("session_id", id)
	logger.Info("fake harness: session requested")
	return fakeSession{logger: logger}
}

type fakeSession struct {
	logger *slog.Logger
}

func (s fakeSession) TrySubmit(ctx context.Context, _ string) ufo.SubmitResult {
	s.logger.InfoContext(ctx, "fake harness: submission accepted")
	return fakeSubmitResult{turn: fakeTurn{logger: s.logger}}
}

type fakeSubmitResult struct {
	turn ufo.Turn
}

func (fakeSubmitResult) IsSessionBusy() bool { return false }

func (r fakeSubmitResult) Turn() (ufo.Turn, error) { return r.turn, nil }

type fakeTurn struct {
	logger *slog.Logger
}

func (t fakeTurn) Wait(ctx context.Context) (string, error) {
	t.logger.InfoContext(ctx, "fake harness: returning reply")
	return "fake reply", nil
}
