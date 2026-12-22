package harness

import "context"

type readOnlyHarness struct {
	lifecycle
	store HistoryStore
}

func (h *readOnlyHarness) IsReadOnly() bool { return true }

func (h *readOnlyHarness) Session(SessionOptions) Session {
	return readOnlySession{harness: h}
}

func (h *readOnlyHarness) Conversation(ctx context.Context) (Conversation, error) {
	return h.Session(SessionOptions{}).Conversation(ctx)
}

func (h *readOnlyHarness) FindConversation(ctx context.Context, uid string) (Conversation, error) {
	return h.Session(SessionOptions{}).FindConversation(ctx, uid)
}

type readOnlySession struct {
	harness *readOnlyHarness
}

func (s readOnlySession) Conversation(context.Context) (Conversation, error) {
	return nil, ErrReadOnly
}

func (s readOnlySession) FindConversation(ctx context.Context, uid string) (Conversation, error) {
	h := s.harness
	if err := lookupConversation(ctx, &h.lifecycle, h.store, uid); err != nil {
		return nil, err
	}
	return readOnlyConversation{id: uid}, nil
}

func (h *readOnlyHarness) MarkAbandonedIfNeeded(context.Context, string) (int64, error) {
	return 0, ErrReadOnly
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
