// Package ai defines provider-neutral model types.
package ai

// InputType describes the kind of value a tool input accepts.
type InputType uint8

const (
	InputString  InputType = 1
	InputInteger InputType = 2
)

// InputField describes one named input to a tool.
type InputField struct {
	Name        string
	Type        InputType
	Description string
	Required    bool
}

// InputSchema describes the input object independently of a provider's wire format.
type InputSchema struct {
	Fields                    []InputField
	AllowAdditionalProperties bool
}

// ToolDefinition describes a tool to a model without its executable handler.
type ToolDefinition struct {
	Name        string
	Description string
	InputSchema InputSchema
}
