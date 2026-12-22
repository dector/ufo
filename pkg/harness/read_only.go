package harness

import "context"

type readOnlyHarness struct {
	lifecycle
	store HistoryStore
}

func (h *readOnlyHarness) IsReadOnly() bool { return true }

func (h *readOnlyHarness) Session(context.Context) (Session, error) {
	return nil, ErrReadOnly
}

func (h *readOnlyHarness) GetSession(uid string) Session {
	return readOnlySession{id: uid}
}

func (h *readOnlyHarness) History(ctx context.Context, sessionID string) ([]HistoryTurn, error) {
	if err := h.begin(); err != nil {
		return nil, err
	}
	defer h.end()
	return h.store.History(ctx, sessionID)
}

type readOnlySession struct {
	id string
}

func (s readOnlySession) UID() string { return s.id }

func (s readOnlySession) TrySubmit(context.Context, string) SubmitResult {
	return submission{err: ErrReadOnly}
}
