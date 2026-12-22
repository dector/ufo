package harness

import (
	"context"
	"fmt"
)

// findConversation is called within an admitted store operation.
func findConversation(ctx context.Context, store HistoryStore, uid string) (ConversationInfo, error) {
	if err := ctx.Err(); err != nil {
		return ConversationInfo{}, err
	}
	lookup, ok := store.(ConversationLookupStore)
	if !ok {
		return ConversationInfo{}, ErrConversationLookupUnavailable
	}
	info, err := lookup.LookupConversation(ctx, uid)
	if err != nil {
		return ConversationInfo{}, fmt.Errorf("ufo: find conversation: %w", err)
	}
	return info, nil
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
