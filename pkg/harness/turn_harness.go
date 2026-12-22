package harness

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

type turnHarness struct {
	store  Store
	runner Runner

	mu   sync.Mutex
	busy map[string]struct{}
}

func (h *turnHarness) Session(ctx context.Context) (Session, error) {
	uid, err := h.store.CreateSession(ctx)
	if err != nil {
		return nil, fmt.Errorf("ufo: create session: %w", err)
	}
	return h.GetSession(uid), nil
}

func (h *turnHarness) GetSession(uid string) Session {
	return turnSession{harness: h, id: uid}
}

type turnSession struct {
	harness *turnHarness
	id      string
}

func (s turnSession) UID() string { return s.id }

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
	turn.reply, turn.err = h.runAndSave(ctx, sessionID, input)

	// Publish the result while holding the same lock used to reserve the session.
	h.mu.Lock()
	delete(h.busy, sessionID)
	close(turn.done)
	h.mu.Unlock()
}

func (h *turnHarness) runAndSave(ctx context.Context, sessionID, input string) (string, error) {
	history, err := h.store.History(ctx, sessionID)
	if err != nil {
		return "", fmt.Errorf("ufo: read history: %w", err)
	}
	result, err := h.runner.Run(ctx, sessionID, input, history)
	if err != nil {
		return "", err
	}
	reply, ok := finalAssistantText(result.Steps)
	if !ok {
		return "", errors.New("ufo: runner result must end with an assistant step")
	}
	completed := CompletedTurn{Input: input, Steps: result.Steps}
	if err := h.store.AppendTurn(ctx, sessionID, completed); err != nil {
		return "", fmt.Errorf("ufo: save turn: %w", err)
	}
	return reply, nil
}

func finalAssistantText(steps []TurnStep) (string, bool) {
	if len(steps) != 0 {
		switch step := steps[len(steps)-1].(type) {
		case AssistantStep:
			return step.Text, true
		case *AssistantStep:
			if step != nil {
				return step.Text, true
			}
		}
	}
	return "", false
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
