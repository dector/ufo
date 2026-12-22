package harness

import "context"

type readOnlyHarness struct {
	lifecycle
	store HistoryStore
}

func (h *readOnlyHarness) IsReadOnly() bool { return true }

func (h *readOnlyHarness) Conversation(context.Context) (Conversation, error) {
	return nil, ErrReadOnly
}

func (h *readOnlyHarness) GetConversation(uid string) Conversation {
	return readOnlyConversation{id: uid}
}

func (h *readOnlyHarness) History(ctx context.Context, conversationID string) ([]HistoryTurn, error) {
	if err := h.begin(); err != nil {
		return nil, err
	}
	defer h.end()
	return h.store.History(ctx, conversationID)
}

type readOnlyConversation struct {
	id string
}

func (s readOnlyConversation) UID() string { return s.id }

func (s readOnlyConversation) TrySubmit(context.Context, string) SubmitResult {
	return submission{err: ErrReadOnly}
}
