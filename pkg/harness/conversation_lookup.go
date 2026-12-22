package harness

import (
	"context"
	"fmt"
)

// findDefaultThread is called within an admitted store operation.
func findDefaultThread(ctx context.Context, store HistoryStore, uid string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	lookup, ok := store.(ConversationLookupStore)
	if !ok {
		return "", ErrConversationLookupUnavailable
	}
	thread, err := lookup.DefaultThreadUID(ctx, uid)
	if err != nil {
		return "", fmt.Errorf("ufo: find conversation: %w", err)
	}
	return thread, nil
}

type conversation struct {
	id     string
	thread Thread
}

func (c conversation) UID() string { return c.id }

func (c conversation) DefaultThread() Thread { return c.thread }

type threadReader struct {
	id    string
	life  *lifecycle
	store HistoryStore
}

func (r threadReader) UID() string { return r.id }

func (r threadReader) History(ctx context.Context) ([]HistoryTurn, error) {
	if err := r.life.begin(); err != nil {
		return nil, err
	}
	defer r.life.end()
	return r.store.History(ctx, r.id)
}

func (r threadReader) SystemMessages(ctx context.Context) ([]SystemMessage, error) {
	if err := r.life.begin(); err != nil {
		return nil, err
	}
	defer r.life.end()
	return r.store.SystemMessages(ctx, r.id)
}
