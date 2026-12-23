package ai

import "encoding/json"

// Request starts a model turn with its resolved settings, messages, and offered tools.
type Request struct {
	Model        string
	Effort       string
	Instructions string
	Messages     []Message
	Tools        []ToolDefinition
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
