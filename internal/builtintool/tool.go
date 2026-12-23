// Package builtintool identifies tools supplied by UFO itself.
package builtintool

import (
	"context"
	"encoding/json"

	"github.com/dector/ufo/pkg/ai"
	"github.com/dector/ufo/pkg/tools"
)

const Namespace = "ufo"

type builtin struct {
	implementation tools.Tool
}

// Wrap marks a tool constructed inside UFO as a built-in.
func Wrap(tool tools.Tool) tools.Tool {
	return builtin{implementation: tool}
}

// IsBuiltin checks the exact wrapper type so embedding a built-in in a custom
// tool does not confer built-in status.
func IsBuiltin(tool tools.Tool) bool {
	t, ok := tool.(builtin)
	return ok && t.implementation != nil
}

func (t builtin) ID() tools.ToolID              { return t.implementation.ID() }
func (t builtin) Definition() ai.ToolDefinition { return t.implementation.Definition() }

func (t builtin) Run(ctx context.Context, args json.RawMessage) (string, error) {
	return t.implementation.Run(ctx, args)
}
