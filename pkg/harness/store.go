package harness

import (
	"context"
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
		history[i] = HistoryTurn{
			Input:     turn.Input,
			Reply:     turn.Reply,
			ToolCalls: []ToolCall{},
		}
	}
	return history, nil
}
