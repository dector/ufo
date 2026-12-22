package harness

import (
	"context"
	"slices"
)

// SystemPrompt contains the system instructions for a conversation.
// Its zero value means no system instructions.
type SystemPrompt struct {
	base string
}

// Text returns the system instructions to send to the model.
func (p SystemPrompt) Text() string { return p.base }

// SystemPromptBuilder builds a system prompt. Its zero value is usable.
type SystemPromptBuilder struct {
	prompt SystemPrompt
}

func NewSystemPromptBuilder() SystemPromptBuilder { return SystemPromptBuilder{} }

// WithBase replaces the base instructions without changing the original builder.
func (b SystemPromptBuilder) WithBase(text string) SystemPromptBuilder {
	b.prompt.base = text
	return b
}

func (b SystemPromptBuilder) Build() SystemPrompt { return b.prompt }

// SystemMessage replaces the base prompt at its point in the thread.
type SystemMessage struct {
	UID       string
	ParentUID string // Empty for the root entry.
	Prompt    SystemPrompt
}

type systemMessagesContextKey struct{}

// SystemMessagesFromContext returns the ordered system messages preceding a turn.
func SystemMessagesFromContext(ctx context.Context) []SystemMessage {
	messages, _ := ctx.Value(systemMessagesContextKey{}).([]SystemMessage)
	return slices.Clone(messages)
}

// SystemPromptFromContext returns the effective prompt for a runner turn.
func SystemPromptFromContext(ctx context.Context) SystemPrompt {
	messages, _ := ctx.Value(systemMessagesContextKey{}).([]SystemMessage)
	if len(messages) == 0 {
		return SystemPrompt{}
	}
	return messages[len(messages)-1].Prompt
}
