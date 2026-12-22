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

type readOnlySession struct {
	harness *readOnlyHarness
}

func (s readOnlySession) ConversationBuilder() ConversationBuilder {
	return conversationBuilder{build: func(context.Context, ConversationOptions) (Conversation, error) {
		return nil, ErrReadOnly
	}}
}

func (s readOnlySession) FindConversation(ctx context.Context, uid string) (Conversation, error) {
	h := s.harness
	if err := h.begin(); err != nil {
		return nil, err
	}
	defer h.end()
	info, err := findConversation(ctx, h.store, uid)
	if err != nil {
		return nil, err
	}
	return conversation{id: uid, thread: readOnlyThread{threadReader{info.ThreadUID, &h.lifecycle, h.store}}}, nil
}

func (h *readOnlyHarness) MarkAbandonedIfNeeded(context.Context, string) (int64, error) {
	return 0, ErrReadOnly
}

type readOnlyThread struct{ threadReader }

func (s readOnlyThread) SetSystemPrompt(context.Context, SystemPrompt) error { return ErrReadOnly }

func (s readOnlyThread) TrySubmit(context.Context, string) SubmitResult {
	return submission{err: ErrReadOnly}
}
