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
	// Model supplies defaults for conversations without an explicit value for a model field.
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
	// WithModel sets the conversation model override. Empty fields inherit from the session.
	WithModel(model Model) ConversationBuilder
	// WithSystemPrompt replaces the session default, even with an empty prompt.
	WithSystemPrompt(prompt SystemPrompt) ConversationBuilder
	// Build saves a new empty conversation. A read-only session returns ErrReadOnly.
	Build(ctx context.Context) (Conversation, error)
}

// ConversationOptions are the settings saved when a conversation is created.
type ConversationOptions struct {
	Model        Model // Explicit override, without session defaults.
	SystemPrompt SystemPrompt
}

type conversationBuilder struct {
	options ConversationOptions
	build   func(context.Context, ConversationOptions) (Conversation, error)
}

func (b conversationBuilder) WithModel(model Model) ConversationBuilder {
	b.options.Model = model
	return b
}

func (b conversationBuilder) WithSystemPrompt(prompt SystemPrompt) ConversationBuilder {
	b.options.SystemPrompt = prompt
	return b
}

func (b conversationBuilder) Build(ctx context.Context) (Conversation, error) {
	return b.build(ctx, b.options)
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

// ModelFromContext returns the resolved conversation model from a runner context.
// It returns the zero Model if the context has no model settings.
func ModelFromContext(ctx context.Context) Model {
	model, _ := ctx.Value(modelContextKey{}).(Model)
	return model
}
