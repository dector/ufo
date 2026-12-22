package harness

import (
	"context"
	"fmt"
	"sync"
)

type turnHarness struct {
	store  Store
	runner Runner

	mu   sync.Mutex
	busy map[string]struct{}
}

func (h *turnHarness) Session(id string) Session {
	return turnSession{harness: h, id: id}
}

type turnSession struct {
	harness *turnHarness
	id      string
}

func (s turnSession) TrySubmit(ctx context.Context, text string) SubmitResult {
	h := s.harness
	h.mu.Lock()
	defer h.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return submission{err: err}
	}
	if _, busy := h.busy[s.id]; busy {
		return submission{err: ErrSessionBusy}
	}
	h.busy[s.id] = struct{}{}

	turn := &runningTurn{done: make(chan struct{})}
	go h.run(context.WithoutCancel(ctx), s.id, text, turn)
	return submission{turn: turn}
}

func (h *turnHarness) run(ctx context.Context, sessionID, input string, turn *runningTurn) {
	reply, err := h.runner.Run(ctx, sessionID, input)
	if err == nil {
		if saveErr := h.store.AppendTurn(ctx, sessionID, CompletedTurn{Input: input, Reply: reply}); saveErr != nil {
			err = fmt.Errorf("ufo: save turn: %w", saveErr)
		}
	}
	if err == nil {
		turn.reply = reply
	}
	turn.err = err

	// Publish the result while holding the same lock used to reserve the session.
	h.mu.Lock()
	delete(h.busy, sessionID)
	close(turn.done)
	h.mu.Unlock()
}

type submission struct {
	turn Turn
	err  error
}

func (s submission) IsSessionBusy() bool { return s.err == ErrSessionBusy }

func (s submission) Turn() (Turn, error) { return s.turn, s.err }

type runningTurn struct {
	done  chan struct{}
	reply string
	err   error
}

func (t *runningTurn) Wait(ctx context.Context) (string, error) {
	select {
	case <-t.done:
		return t.reply, t.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
