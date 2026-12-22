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
