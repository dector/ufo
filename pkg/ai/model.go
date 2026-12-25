package ai

import "encoding/json"

// Request starts a model turn with its resolved settings, messages, and offered tools.
type Request struct {
	Model        string
	Effort       string
	Instructions string
	Messages     []Message
	Tools        []ToolDefinition
	// ContextWindowTokens is the configured maximum context size. Zero means unknown.
	ContextWindowTokens int
}

// Message is a text message in the model's input.
type Message struct {
	Role string
	Text string
}

// StreamEvent is a text preview or the completed model reply.
type StreamEvent interface {
	streamEvent()
}

// TextDelta is a text preview from an in-progress reply.
type TextDelta struct {
	Text string
}

// Completion is one model reply. It can contain text, tool calls, or both.
type Completion struct {
	Text      string
	ToolCalls []ToolCall
	// Usage is nil if the backend did not report token counts for this reply.
	Usage *TokenUsage
}

// TokenUsage counts tokens for a single model response, not a whole tool loop.
// InputTokens includes cached input; OutputTokens includes reasoning tokens when counted by the provider.
type TokenUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
	TotalTokens  int `json:"total_tokens"`
	// CachedInputTokens is the subset of input read from cache. Nil means unreported.
	CachedInputTokens *int `json:"cached_input_tokens,omitempty"`
}

func (TextDelta) streamEvent()  {}
func (Completion) streamEvent() {}

// ToolCall is a tool invocation requested by the model.
type ToolCall struct {
	ID        string
	Name      string
	Arguments json.RawMessage
}

// ImageAttachment is an encoded image, with its original bytes (not base64).
type ImageAttachment struct {
	MIMEType string
	Data     []byte
}

// ToolAttachments holds the non-text content of a tool result.
type ToolAttachments struct {
	Images []ImageAttachment
}

// ToolResult is the output to send back for a tool call.
type ToolResult struct {
	CallID      string
	Output      string
	Attachments *ToolAttachments
}
