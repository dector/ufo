// Package tools provides built-in tools that applications can give to a runner.
package tools

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/dector/ufo/internal/workdir"
	"github.com/dector/ufo/pkg/ai"
)

// ToolID identifies a particular implementation independently of its model-facing name.
type ToolID string

// InputType describes the kind of value a tool input accepts.
type InputType = ai.InputType

const InputString = ai.InputString

// InputField describes one named input to a tool.
type InputField = ai.InputField

// InputSchema describes the input object independently of a provider's wire format.
type InputSchema = ai.InputSchema

// Tool groups a tool's model declaration and its executable handler.
type Tool struct {
	ID          ToolID
	Name        string
	Description string
	InputSchema InputSchema

	run func(context.Context, json.RawMessage) (string, error)
}

// Definition returns the model-facing description of the tool, without its handler.
func (t Tool) Definition() ai.ToolDefinition {
	return ai.ToolDefinition{
		Name:        t.Name,
		Description: t.Description,
		InputSchema: t.InputSchema,
	}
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

func effectiveWorkdir(ctx context.Context, fallback string, fallbackErr error) (string, error) {
	if dir := workdir.FromContext(ctx); dir != "" {
		return dir, nil
	}
	return fallback, fallbackErr
}
