package core

import (
	"context"
	"slices"

	"github.com/dector/ufo/internal/utils"
	"github.com/dector/ufo/pkg/tools"
)

// Model identifies a model and its requested reasoning effort. The runner
// interprets these values and can use its own defaults for empty fields.
type Model struct {
	Provider string
	ID       string
	Effort   string
	// ContextWindowTokens is the configured maximum context size. Zero means unknown.
	ContextWindowTokens int
}

// SessionOptions configures a session.
type SessionOptions struct {
	// Model supplies defaults for conversations without an explicit value for a model field.
	Model Model
	// Tools selects the default tools for conversations without an explicit selection.
	Tools []tools.Tool
	// Workdir is the default working directory for tools. Relative paths are
	// resolved against the process working directory when the session is created.
	// Empty leaves tools to use their own defaults.
	Workdir string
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
	// WithModel sets the conversation model override. Empty fields inherit from the session,
	// except the context limit, which only inherits for the same provider and model ID.
	WithModel(model Model) ConversationBuilder
	// WithTools replaces the session's tool selection for this conversation.
	WithTools(first tools.Tool, rest ...tools.Tool) ConversationBuilder
	// WithNoTools disables all tools for this conversation, overriding the session.
	WithNoTools() ConversationBuilder
	// WithWorkdir sets the working directory for this conversation. Relative paths
	// are resolved at Build against the session workdir, or the process working
	// directory if the session has none. Empty inherits the session.
	WithWorkdir(path string) ConversationBuilder
	// WithSystemPrompt replaces the session default, even with an empty prompt.
	WithSystemPrompt(prompt SystemPrompt) ConversationBuilder
	// Build saves a new empty conversation. A read-only session returns ErrReadOnly.
	Build(ctx context.Context) (Conversation, error)
	// MustBuild calls Build and panics if it returns an error.
	MustBuild(ctx context.Context) Conversation
}

// ConversationOptions are the settings saved when a conversation is created.
type ConversationOptions struct {
	Model        Model          // Explicit override, without session defaults.
	ToolIDs      []tools.ToolID // nil inherits the session; an empty selection disables tools.
	Workdir      string         // Absolute override; empty inherits the session.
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

func (b conversationBuilder) WithTools(first tools.Tool, rest ...tools.Tool) ConversationBuilder {
	ids := make([]tools.ToolID, 1, 1+len(rest))
	ids[0] = first.ID()
	for _, tool := range rest {
		ids = append(ids, tool.ID())
	}
	b.options.ToolIDs = ids
	return b
}

func (b conversationBuilder) WithNoTools() ConversationBuilder {
	b.options.ToolIDs = []tools.ToolID{}
	return b
}

func selectedToolIDs(selection []tools.Tool) []tools.ToolID {
	if len(selection) == 0 {
		return nil
	}
	ids := make([]tools.ToolID, len(selection))
	for i, tool := range selection {
		ids[i] = tool.ID()
	}
	return ids
}

func (b conversationBuilder) WithWorkdir(path string) ConversationBuilder {
	b.options.Workdir = path
	return b
}

func (b conversationBuilder) WithSystemPrompt(prompt SystemPrompt) ConversationBuilder {
	b.options.SystemPrompt = prompt
	return b
}

func (b conversationBuilder) Build(ctx context.Context) (Conversation, error) {
	return b.build(ctx, b.options)
}

func (b conversationBuilder) MustBuild(ctx context.Context) Conversation {
	return utils.Must(b.Build(ctx))
}

func (m Model) withOverrides(overrides Model) Model {
	provider, id := m.Provider, m.ID
	if overrides.Provider != "" {
		m.Provider = overrides.Provider
	}
	if overrides.ID != "" {
		m.ID = overrides.ID
	}
	if overrides.Effort != "" {
		m.Effort = overrides.Effort
	}
	if m.Provider != provider || m.ID != id || m.ContextWindowTokens < 0 {
		m.ContextWindowTokens = 0
	}
	if overrides.ContextWindowTokens > 0 {
		m.ContextWindowTokens = overrides.ContextWindowTokens
	}
	return m
}

type modelContextKey struct{}
type toolsContextKey struct{}

// ToolsFromContext returns a copy of the effective tool IDs for a runner turn.
func ToolsFromContext(ctx context.Context) []tools.ToolID {
	ids, _ := ctx.Value(toolsContextKey{}).([]tools.ToolID)
	return slices.Clone(ids)
}

// ModelFromContext returns the resolved conversation model from a runner context.
// It returns the zero Model if the context has no model settings.
func ModelFromContext(ctx context.Context) Model {
	model, _ := ctx.Value(modelContextKey{}).(Model)
	return model
}
