package harness

import "context"

// Model identifies a model and its requested reasoning effort. The runner
// interprets these values and can use its own defaults for empty fields.
type Model struct {
	Provider string
	ID       string
	Effort   string
}

// SessionOptions overrides harness defaults for a session.
type SessionOptions struct {
	// Model overrides each harness model field whose session value is non-empty.
	Model Model
}

// Session creates and reopens conversations using fixed settings. Sessions
// share their harness's store and one-active-turn-per-conversation guard.
type Session interface {
	// Conversation creates an empty conversation with a newly allocated UID.
	// A read-only session returns ErrReadOnly.
	Conversation(ctx context.Context) (Conversation, error)
	// FindConversation returns a handle to an existing conversation, even if it has no turns.
	// It returns ErrConversationNotFound for unknown UIDs or
	// ErrConversationLookupUnavailable if the store does not support lookup.
	FindConversation(ctx context.Context, uid string) (Conversation, error)
}

func (m Model) withOverrides(overrides Model) Model {
	if overrides.Provider != "" {
		m.Provider = overrides.Provider
	}
	if overrides.ID != "" {
		m.ID = overrides.ID
	}
	if overrides.Effort != "" {
		m.Effort = overrides.Effort
	}
	return m
}

type modelContextKey struct{}

// ModelFromContext returns the resolved session model from a runner context.
// It returns the zero Model if the context has no model settings.
func ModelFromContext(ctx context.Context) Model {
	model, _ := ctx.Value(modelContextKey{}).(Model)
	return model
}
