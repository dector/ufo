package harness

import (
	"context"
	"sync"
)

// CompletedTurn is a successful exchange to be saved together.
type CompletedTurn struct {
	Input string
	Reply string
}

// Store saves completed turns. Implementations must support concurrent calls.
type Store interface {
	AppendTurn(ctx context.Context, sessionID string, turn CompletedTurn) error
}

// InMemoryStore is the contract for an in-memory store.
type InMemoryStore interface {
	Store
}

// NewInMemoryStore creates an empty store that is lost when the process exits.
func NewInMemoryStore() InMemoryStore {
	return &memoryStore{turns: make(map[string][]CompletedTurn)}
}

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
