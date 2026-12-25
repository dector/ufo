package core

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"path/filepath"
	"sync"

	"github.com/dector/ufo/internal/workdir"
	"github.com/dector/ufo/pkg/tools"
)

type turnHarness struct {
	lifecycle
	store             Store
	runner            Runner
	autoAbandonOnFind bool

	mu   sync.Mutex
	busy map[string]struct{}
}

func (h *turnHarness) IsReadOnly() bool { return false }

func (h *turnHarness) Session(options SessionOptions) Session {
	s := turnSession{
		harness: h, model: options.Model, defaultPrompt: options.SystemPrompt,
		toolIDs: selectedToolIDs(options.Tools),
	}
	if options.Workdir != "" {
		s.workdir, s.workdirErr = filepath.Abs(options.Workdir)
		if s.workdirErr != nil {
			s.workdirErr = fmt.Errorf("ufo: resolve session workdir: %w", s.workdirErr)
		}
	}
	return s
}

type turnSession struct {
	harness       *turnHarness
	model         Model
	defaultPrompt SystemPrompt
	toolIDs       []tools.ToolID
	workdir       string
	workdirErr    error
}

func (s turnSession) resolveWorkdir(path string) (string, error) {
	if filepath.IsAbs(path) {
		return filepath.Clean(path), nil
	}
	if s.workdirErr != nil {
		return "", s.workdirErr
	}
	if path == "" {
		return s.workdir, nil
	}
	if s.workdir != "" {
		if filepath.VolumeName(path) != "" {
			return "", errors.New("ufo: relative conversation workdir must not name a volume")
		}
		return filepath.Join(s.workdir, path), nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("ufo: resolve conversation workdir: %w", err)
	}
	return abs, nil
}

func (s turnSession) ConversationBuilder() ConversationBuilder {
	return conversationBuilder{options: ConversationOptions{SystemPrompt: s.defaultPrompt}, build: s.createConversation}
}

func (s turnSession) createConversation(ctx context.Context, options ConversationOptions) (Conversation, error) {
	h := s.harness
	if err := h.begin(); err != nil {
		return nil, err
	}
	defer h.end()
	dir, err := s.resolveWorkdir(options.Workdir)
	if err != nil {
		return nil, err
	}
	if options.Workdir != "" {
		options.Workdir = dir
	}
	ids, err := h.store.CreateConversation(ctx, options)
	if err != nil {
		return nil, fmt.Errorf("ufo: create conversation: %w", err)
	}
	return s.conversation(ids.ConversationUID, ids.ThreadUID, options.Model, options.ToolIDs, dir), nil
}

func (s turnSession) FindConversation(ctx context.Context, uid string) (Conversation, error) {
	h := s.harness
	if err := h.begin(); err != nil {
		return nil, err
	}
	defer h.end()
	info, err := findConversation(ctx, h.store, uid)
	if err != nil {
		return nil, err
	}
	dir, err := s.resolveWorkdir(info.Workdir)
	if err != nil {
		return nil, err
	}
	if h.autoAbandonOnFind {
		if _, err := h.markAbandonedIfNeeded(ctx, uid, true); err != nil {
			return nil, err
		}
	}
	return s.conversation(uid, info.ThreadUID, info.Model, info.ToolIDs, dir), nil
}

func (s turnSession) conversation(uid, thread string, model Model, toolIDs []tools.ToolID, dir string) Conversation {
	h := s.harness
	if toolIDs == nil {
		toolIDs = s.toolIDs
	}
	return conversation{id: uid, thread: turnThread{
		threadReader:   threadReader{thread, &h.lifecycle, h.store},
		session:        s,
		conversationID: uid,
		settings:       turnSettings{model: s.model.withOverrides(model), toolIDs: toolIDs, workdir: dir},
	}}
}

func (h *turnHarness) MarkAbandonedIfNeeded(ctx context.Context, uid string) (int64, error) {
	if err := h.begin(); err != nil {
		return 0, err
	}
	defer h.end()
	return h.markAbandonedIfNeeded(ctx, uid, false)
}

func (h *turnHarness) markAbandonedIfNeeded(ctx context.Context, uid string, known bool) (int64, error) {
	store, ok := h.store.(AbandonmentStore)
	if !ok {
		return 0, ErrAbandonmentUnavailable
	}
	if !known {
		if _, err := findConversation(ctx, h.store, uid); err != nil {
			return 0, err
		}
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

type turnThread struct {
	threadReader
	session        turnSession
	conversationID string
	settings       turnSettings
}

type turnSettings struct {
	model   Model
	toolIDs []tools.ToolID
	workdir string
}

func (s turnThread) SetSystemPrompt(ctx context.Context, prompt SystemPrompt) error {
	h := s.session.harness
	if err := h.begin(); err != nil {
		return err
	}
	defer h.end()
	h.mu.Lock()
	if _, busy := h.busy[s.conversationID]; busy {
		h.mu.Unlock()
		return ErrConversationBusy
	}
	h.busy[s.conversationID] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.busy, s.conversationID)
		h.mu.Unlock()
	}()
	return h.store.SetSystemPrompt(ctx, s.id, prompt)
}

func (s turnThread) TrySubmit(ctx context.Context, text string) SubmitResult {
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
	if _, busy := h.busy[s.conversationID]; busy {
		h.mu.Unlock()
		return submission{err: ErrConversationBusy}
	}
	h.busy[s.conversationID] = struct{}{}
	h.mu.Unlock()

	id, err := h.store.AcceptTurn(ctx, s.id, text)
	if err != nil {
		h.mu.Lock()
		delete(h.busy, s.conversationID)
		h.mu.Unlock()
		return submission{err: fmt.Errorf("ufo: accept turn: %w", err)}
	}

	parts, _ := h.store.(PartsStore)
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	turn := &runningTurn{
		id: id, done: make(chan struct{}), parts: parts, changed: make(chan struct{}),
		lifecycle: &h.lifecycle, cancel: cancel, contextWindowTokens: s.settings.model.ContextWindowTokens,
	}
	accepted = true // The runner now owns this admission through finalization.
	go h.run(ctx, s.conversationID, s.id, text, s.settings, turn)
	return submission{turn: turn}
}

func (h *turnHarness) run(ctx context.Context, conversationID, threadID, input string, settings turnSettings, turn *runningTurn) {
	defer h.end()
	defer turn.cancel()
	progress := progressReporter{events: &turn.events}
	steps, runErr := h.runSteps(ctx, conversationID, threadID, input, settings, turn, &progress)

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

func (h *turnHarness) runSteps(ctx context.Context, conversationID, threadID, input string, settings turnSettings, turn *runningTurn, progress *progressReporter) ([]TurnStep, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	transcript, err := h.store.History(ctx, threadID)
	if err != nil {
		return nil, fmt.Errorf("ufo: read history: %w", err)
	}
	// Transcript visibility does not change the runner's context policy.
	history := make([]HistoryTurn, 0, len(transcript))
	for _, prior := range transcript {
		if prior.Status == HistoryTurnCompleted || prior.Status == "" {
			history = append(history, prior)
		}
	}
	messages, err := h.store.SystemMessages(ctx, threadID)
	if err != nil {
		return nil, fmt.Errorf("ufo: read system messages: %w", err)
	}
	if err := h.store.StartTurn(ctx, turn.id); err != nil {
		return nil, fmt.Errorf("ufo: start turn: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	turn.events.publish(TurnStarted{})
	runnerCtx := context.WithValue(ctx, modelContextKey{}, settings.model)
	runnerCtx = context.WithValue(runnerCtx, toolsContextKey{}, settings.toolIDs)
	runnerCtx = context.WithValue(runnerCtx, systemMessagesContextKey{}, messages)
	runnerCtx = workdir.WithContext(runnerCtx, settings.workdir)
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
	lifecycle           *lifecycle
	id                  string
	done                chan struct{}
	reply               string
	err                 error
	parts               PartsStore
	events              turnEvents
	contextWindowTokens int

	cancel context.CancelFunc

	mu         sync.Mutex
	finalizing bool
	changed    chan struct{}
}

func (t *runningTurn) ContextWindow() ContextWindow {
	t.events.mu.Lock()
	defer t.events.mu.Unlock()
	return ContextWindow{MaxTokens: t.contextWindowTokens, Usage: cloneUsage(t.events.latestUsage)}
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
