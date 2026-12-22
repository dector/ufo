package harness

import "context"

// Model identifies a model and its requested reasoning effort. The runner
// interprets these values and can use its own defaults for empty fields.
type Model struct {
	Provider string
	ID       string
	Effort   string
}

// SessionOptions configures a session.
type SessionOptions struct {
	// Model overrides each harness model field whose session value is non-empty.
	Model Model
	// SystemPrompt is the default for new conversations, not reopened ones.
	SystemPrompt SystemPrompt
}

// Session creates and reopens conversations using fixed settings. Sessions
// share their harness's store and one-active-turn-per-conversation guard.
type Session interface {
	// ConversationBuilder starts with this session's defaults for a new conversation.
	ConversationBuilder() ConversationBuilder
	// FindConversation returns a handle to an existing conversation, even if it has no turns.
	// It returns ErrConversationNotFound for unknown UIDs or
	// ErrConversationLookupUnavailable if the store does not support lookup.
	FindConversation(ctx context.Context, uid string) (Conversation, error)
}

// ConversationBuilder configures a new conversation before saving it.
type ConversationBuilder interface {
	// WithSystemPrompt replaces the session default, even with an empty prompt.
	WithSystemPrompt(prompt SystemPrompt) ConversationBuilder
	// Build saves a new empty conversation. A read-only session returns ErrReadOnly.
	Build(ctx context.Context) (Conversation, error)
}

type conversationBuilder struct {
	prompt SystemPrompt
	build  func(context.Context, SystemPrompt) (Conversation, error)
}

func (b conversationBuilder) WithSystemPrompt(prompt SystemPrompt) ConversationBuilder {
	b.prompt = prompt
	return b
}

func (b conversationBuilder) Build(ctx context.Context) (Conversation, error) {
	return b.build(ctx, b.prompt)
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
