// Package tools defines the contract for built-in and application-defined tools.
package tools

import (
	"context"
	"encoding/json"

	"github.com/dector/ufo/internal/workdir"
	"github.com/dector/ufo/pkg/ai"
)

// InputType describes the kind of value a tool input accepts.
type InputType = ai.InputType

const (
	InputString  = ai.InputString
	InputInteger = ai.InputInteger
)

// InputField describes one named input to a tool.
type InputField = ai.InputField

// InputSchema describes the input object independently of a provider's wire format.
type InputSchema = ai.InputSchema

// Tool describes an executable tool that can be offered to a model.
type Tool interface {
	// ID returns the stable identity and version of this implementation.
	ID() ToolID
	// Definition returns the model-facing name, description, and input schema.
	Definition() ai.ToolDefinition
	// Run validates and executes the model's JSON arguments and respects cancellation.
	Run(ctx context.Context, args json.RawMessage) (string, error)
}

// Result is the model-facing text and any images returned by a tool.
type Result struct {
	Text   string
	Images []ai.ImageAttachment
}

// ResultTool is an optional tool interface for returning attachments. The harness
// calls RunWithResult instead of Run when the tool implements it.
type ResultTool interface {
	Tool
	RunWithResult(ctx context.Context, args json.RawMessage) (Result, error)
}

// WorkdirFromContext returns the configured turn working directory, or an empty
// string if the tool should use its own default. The directory is not a sandbox.
func WorkdirFromContext(ctx context.Context) string {
	return workdir.FromContext(ctx)
}
