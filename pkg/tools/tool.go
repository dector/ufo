// Package tools provides built-in tools that applications can give to a runner.
package tools

import (
	"context"
	"encoding/json"
	"errors"
)

// ToolID identifies a particular implementation independently of its model-facing name.
type ToolID string

// InputType describes the kind of value a tool input accepts.
type InputType uint8

const InputString InputType = 1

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

// Tool groups a tool's model declaration and its executable handler.
type Tool struct {
	ID          ToolID
	Name        string
	Description string
	InputSchema InputSchema

	run func(context.Context, json.RawMessage) (string, error)
}

// Run executes the tool with the model's JSON arguments.
func (t Tool) Run(ctx context.Context, args json.RawMessage) (string, error) {
	if t.run == nil {
		return "", errors.New("ufo: tool has no handler")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return t.run(ctx, args)
}
