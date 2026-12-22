package harness

import (
	"context"
	"fmt"
	"slices"
	"sync"
)

type memoryStore struct {
	mu    sync.Mutex
	turns map[string][]CompletedTurn
}

func (s *memoryStore) AppendTurn(ctx context.Context, sessionID string, turn CompletedTurn) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}
	steps, err := cloneSteps(turn.Steps)
	if err != nil {
		return err
	}
	turn.Steps = steps
	s.turns[sessionID] = append(s.turns[sessionID], turn)
	return nil
}

func (s *memoryStore) History(ctx context.Context, sessionID string) ([]HistoryTurn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	turns := s.turns[sessionID]
	history := make([]HistoryTurn, len(turns))
	for i, turn := range turns {
		steps, err := cloneSteps(turn.Steps)
		if err != nil {
			return nil, err
		}
		history[i] = HistoryTurn{Input: turn.Input, Steps: steps}
	}
	return history, nil
}

func cloneSteps(steps []TurnStep) ([]TurnStep, error) {
	cloned := make([]TurnStep, len(steps))
	for i, step := range steps {
		switch s := step.(type) {
		case AssistantStep:
			cloned[i] = cloneAssistantStep(s)
			continue
		case *AssistantStep:
			if s != nil {
				copy := cloneAssistantStep(*s)
				cloned[i] = &copy
				continue
			}
		case ToolResultStep:
			s.Output = slices.Clone(s.Output)
			cloned[i] = s
			continue
		case *ToolResultStep:
			if s != nil {
				copy := *s
				copy.Output = slices.Clone(s.Output)
				cloned[i] = &copy
				continue
			}
		}
		return nil, fmt.Errorf("invalid turn step at index %d (%T)", i, step)
	}
	return cloned, nil
}

func cloneAssistantStep(step AssistantStep) AssistantStep {
	step.ToolCalls = slices.Clone(step.ToolCalls)
	for i := range step.ToolCalls {
		step.ToolCalls[i].Arguments = slices.Clone(step.ToolCalls[i].Arguments)
	}
	return step
}
