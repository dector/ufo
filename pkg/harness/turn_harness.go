package harness

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"sync"
)

type turnHarness struct {
	lifecycle
	store             Store
	runner            Runner
	modelDefaults     Model
	autoAbandonOnFind bool

	mu   sync.Mutex
	busy map[string]struct{}
}

func (h *turnHarness) IsReadOnly() bool { return false }

func (h *turnHarness) Session(options SessionOptions) Session {
	return turnSession{harness: h, model: h.modelDefaults.withOverrides(options.Model)}
}

func (h *turnHarness) Conversation(ctx context.Context) (Conversation, error) {
	return h.Session(SessionOptions{}).Conversation(ctx)
}

func (h *turnHarness) FindConversation(ctx context.Context, uid string) (Conversation, error) {
	return h.Session(SessionOptions{}).FindConversation(ctx, uid)
}

type turnSession struct {
	harness *turnHarness
	model   Model
}

func (s turnSession) Conversation(ctx context.Context) (Conversation, error) {
	h := s.harness
	if err := h.begin(); err != nil {
		return nil, err
	}
	defer h.end()
	uid, err := h.store.CreateConversation(ctx)
	if err != nil {
		return nil, fmt.Errorf("ufo: create conversation: %w", err)
	}
	return turnConversation{session: s, id: uid}, nil
}

func (s turnSession) FindConversation(ctx context.Context, uid string) (Conversation, error) {
	h := s.harness
	if h.autoAbandonOnFind {
		if _, err := h.MarkAbandonedIfNeeded(ctx, uid); err != nil {
			return nil, err
		}
	} else if err := lookupConversation(ctx, &h.lifecycle, h.store, uid); err != nil {
		return nil, err
	}
	return turnConversation{session: s, id: uid}, nil
}

func (h *turnHarness) MarkAbandonedIfNeeded(ctx context.Context, uid string) (int64, error) {
	if err := h.begin(); err != nil {
		return 0, err
	}
	defer h.end()
	store, ok := h.store.(AbandonmentStore)
	if !ok {
		return 0, ErrAbandonmentUnavailable
	}
	if err := requireConversation(ctx, h.store, uid); err != nil {
		return 0, err
	}

	// Reserve this conversation so a local submission cannot start during recovery.
	h.mu.Lock()
	if _, busy := h.busy[uid]; busy {
		h.mu.Unlock()
		return 0, ErrConversationBusy
	}
	h.busy[uid] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.busy, uid)
		h.mu.Unlock()
	}()

	n, err := store.MarkAbandonedIfNeeded(ctx, uid)
	if err != nil {
		return 0, fmt.Errorf("ufo: mark turns as abandoned: %w", err)
	}
	return n, nil
}

func (h *turnHarness) History(ctx context.Context, conversationID string) ([]HistoryTurn, error) {
	if err := h.begin(); err != nil {
		return nil, err
	}
	defer h.end()
	return h.store.History(ctx, conversationID)
}

type turnConversation struct {
	session turnSession
	id      string
}

func (s turnConversation) UID() string { return s.id }

func (s turnConversation) TrySubmit(ctx context.Context, text string) SubmitResult {
	if err := ctx.Err(); err != nil {
		return submission{err: err}
	}
	h := s.session.harness
	if err := h.begin(); err != nil {
		return submission{err: err}
	}
	accepted := false
	defer func() {
		if !accepted {
			h.end()
		}
	}()

	h.mu.Lock()
	if _, busy := h.busy[s.id]; busy {
		h.mu.Unlock()
		return submission{err: ErrConversationBusy}
	}
	h.busy[s.id] = struct{}{}
	h.mu.Unlock()

	id, err := h.store.AcceptTurn(ctx, s.id, text)
	if err != nil {
		h.mu.Lock()
		delete(h.busy, s.id)
		h.mu.Unlock()
		return submission{err: fmt.Errorf("ufo: accept turn: %w", err)}
	}

	parts, _ := h.store.(PartsStore)
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	turn := &runningTurn{id: id, done: make(chan struct{}), parts: parts, changed: make(chan struct{}), lifecycle: &h.lifecycle, cancel: cancel}
	accepted = true // The runner now owns this admission through finalization.
	go h.run(ctx, s.id, text, s.session.model, turn)
	return submission{turn: turn}
}

func (h *turnHarness) run(ctx context.Context, conversationID, input string, model Model, turn *runningTurn) {
	defer h.end()
	defer turn.cancel()
	progress := progressReporter{events: &turn.events}
	steps, runErr := h.runSteps(ctx, conversationID, input, model, turn, &progress)

	// Serialize cancellation against the decision to begin finalization. Store
	// writes from here on must finish even when the runner's context was canceled.
	turn.mu.Lock()
	turn.finalizing = true
	canceled := ctx.Err() != nil
	turn.mu.Unlock()

	storeCtx := context.WithoutCancel(ctx)
	switch {
	case canceled:
		turn.err = ErrTurnCanceled
	case runErr != nil:
		turn.err = runErr
	default:
		turn.reply, turn.err = h.completeTurn(storeCtx, turn.id, steps, &progress)
	}
	if turn.err != nil {
		if err := h.store.FailTurn(storeCtx, turn.id, turn.err.Error()); err != nil {
			turn.err = errors.Join(turn.err, fmt.Errorf("ufo: record turn failure: %w", err))
		}
	}

	// Publish the result while holding the same lock used to reserve the conversation.
	h.mu.Lock()
	delete(h.busy, conversationID)
	if turn.err != nil {
		turn.events.publish(TurnFailed{Err: turn.err})
	} else {
		turn.events.publish(TurnCompleted{})
	}
	close(turn.done)
	h.mu.Unlock()
}

func (h *turnHarness) runSteps(ctx context.Context, conversationID, input string, model Model, turn *runningTurn, progress *progressReporter) ([]TurnStep, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	history, err := h.store.History(ctx, conversationID)
	if err != nil {
		return nil, fmt.Errorf("ufo: read history: %w", err)
	}
	if err := h.store.StartTurn(ctx, turn.id); err != nil {
		return nil, fmt.Errorf("ufo: start turn: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	turn.events.publish(TurnStarted{})
	runnerCtx := context.WithValue(ctx, modelContextKey{}, model)
	if runner, ok := h.runner.(StreamingRunner); ok && turn.parts != nil {
		var saveErr error
		save := func(step TurnStep) error {
			if saveErr == nil {
				saveErr = ctx.Err()
			}
			if saveErr == nil {
				if err := turn.parts.AppendTurnStep(ctx, turn.id, step); err != nil {
					saveErr = fmt.Errorf("ufo: save turn step: %w", err)
				} else {
					turn.notifyPart()
					progress.stepSaved(step)
				}
			}
			return saveErr
		}
		var final AssistantStep
		var err error
		if eventRunner, ok := runner.(EventRunner); ok {
			final, err = eventRunner.RunWithEvents(runnerCtx, conversationID, input, history, save, progress)
		} else {
			final, err = runner.RunStreaming(runnerCtx, conversationID, input, history, save)
		}
		if saveErr != nil && !errors.Is(err, saveErr) {
			err = errors.Join(err, saveErr)
		}
		if err != nil {
			return nil, err
		}
		if len(final.ToolCalls) != 0 {
			return nil, errors.New("ufo: streaming runner final reply must not declare tool calls")
		}
		return []TurnStep{final}, nil
	}
	result, err := h.runner.Run(runnerCtx, conversationID, input, history)
	return result.Steps, err
}

func (h *turnHarness) completeTurn(ctx context.Context, turnID string, steps []TurnStep, progress *progressReporter) (string, error) {
	reply, ok := finalAssistantText(steps)
	if !ok {
		return "", errors.New("ufo: runner result must end with an assistant step")
	}
	if err := h.store.CompleteTurn(ctx, turnID, steps); err != nil {
		return "", fmt.Errorf("ufo: complete turn: %w", err)
	}
	for _, step := range steps {
		progress.stepSaved(step)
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
	turn LiveTurn
	err  error
}

func (s submission) IsConversationBusy() bool { return s.err == ErrConversationBusy }

func (s submission) Turn() (Turn, error) { return s.turn, s.err }

func (s submission) LiveTurn() (LiveTurn, error) { return s.turn, s.err }

type runningTurn struct {
	lifecycle *lifecycle
	id        string
	done      chan struct{}
	reply     string
	err       error
	parts     PartsStore
	events    turnEvents

	cancel context.CancelFunc

	mu         sync.Mutex
	finalizing bool
	changed    chan struct{}
}

func (t *runningTurn) Cancel() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.finalizing {
		t.cancel()
	}
}

func (t *runningTurn) notifyPart() {
	t.mu.Lock()
	close(t.changed)
	t.changed = make(chan struct{})
	t.mu.Unlock()
}

func (t *runningTurn) PartsIter(ctx context.Context) iter.Seq2[SavedPart, error] {
	return func(yield func(SavedPart, error) bool) {
		if t.parts == nil {
			yield(SavedPart{}, ErrLivePartsUnavailable)
			return
		}
		after := int64(-1)
		for {
			if err := ctx.Err(); err != nil {
				yield(SavedPart{}, err)
				return
			}
			// Capture the wakeup before reading so a commit cannot be missed.
			t.mu.Lock()
			changed := t.changed
			t.mu.Unlock()
			finished := false
			select {
			case <-t.done:
				finished = true
			default:
			}
			parts, err := t.readParts(ctx, after)
			if err != nil {
				yield(SavedPart{}, err)
				return
			}
			for _, part := range parts {
				if err := ctx.Err(); err != nil {
					yield(SavedPart{}, err)
					return
				}
				if !yield(part, nil) {
					return
				}
				after = part.Position
			}
			if len(parts) != 0 {
				continue
			}
			if finished {
				if t.err != nil {
					yield(SavedPart{}, t.err)
				}
				return
			}
			select {
			case <-ctx.Done():
			case <-changed:
			case <-t.done:
			}
		}
	}
}

func (t *runningTurn) readParts(ctx context.Context, after int64) ([]SavedPart, error) {
	if err := t.lifecycle.begin(); err != nil {
		return nil, err
	}
	defer t.lifecycle.end()
	return t.parts.ReadTurnParts(ctx, t.id, after)
}

func (t *runningTurn) UID() string { return t.id }

func (t *runningTurn) Wait(ctx context.Context) (string, error) {
	select {
	case <-t.done:
		return t.reply, t.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
