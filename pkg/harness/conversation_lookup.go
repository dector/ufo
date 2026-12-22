package harness

import (
	"context"
	"fmt"
)

func lookupConversation(ctx context.Context, life *lifecycle, store HistoryStore, uid string) error {
	if err := life.begin(); err != nil {
		return err
	}
	defer life.end()
	if err := ctx.Err(); err != nil {
		return err
	}
	lookup, ok := store.(ConversationLookupStore)
	if !ok {
		return ErrConversationLookupUnavailable
	}
	exists, err := lookup.ConversationExists(ctx, uid)
	if err != nil {
		return fmt.Errorf("ufo: find conversation: %w", err)
	}
	if !exists {
		return ErrConversationNotFound
	}
	return nil
}
