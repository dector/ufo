package harness

import (
	"context"
	"errors"
)

// ErrSessionBusy indicates that the session already has a turn in progress.
var ErrSessionBusy = errors.New("ufo: session busy")

// Harness provides handles to conversations by ID.
type Harness interface {
	// Session returns a handle for id without reading or writing session data.
	Session(id string) Session
}

// Session is a handle to one conversation.
type Session interface {
	// TrySubmit reserves the session and starts a turn without waiting for it to finish.
	// The session stays busy until the turn finishes, including saving a successful reply.
	// If the same ID is already busy in this harness, TrySubmit rejects the input
	// without saving or queuing it.
	// The context controls submission only. An accepted turn may be lost if the
	// process exits before the turn is saved.
	TrySubmit(ctx context.Context, text string) SubmitResult
}

// SubmitResult is the outcome of submitting a turn, not of running it.
type SubmitResult interface {
	// IsSessionBusy reports whether the input was rejected because a turn was already running.
	IsSessionBusy() bool
	// Turn returns the accepted turn or the submission error.
	// For a busy result, it returns ErrSessionBusy.
	Turn() (Turn, error)
}

// Turn is a handle to an accepted turn.
type Turn interface {
	// Wait returns the saved reply or the turn's error.
	// Canceling the context stops waiting without canceling the turn.
	Wait(ctx context.Context) (string, error)
}
