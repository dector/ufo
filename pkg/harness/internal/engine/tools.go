package engine

import (
	"context"
	"fmt"

	"github.com/dector/ufo/internal/errtext"
	"github.com/dector/ufo/pkg/ai"
	"github.com/dector/ufo/pkg/harness/internal/core"
	"github.com/dector/ufo/pkg/tools"
)

func (r Runner) selectTools(ids []tools.ToolID, request *ai.Request) (map[string]tools.Tool, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	selected := make(map[string]tools.Tool, len(ids))
	for _, id := range ids {
		tool, ok := r.findTool(id)
		if !ok {
			return nil, fmt.Errorf("LLM runner has no compatible registered tool for %q", id)
		}
		definition := tool.Definition()
		if _, exists := selected[definition.Name]; exists {
			return nil, fmt.Errorf("multiple selected tools use the name %q", definition.Name)
		}
		request.Tools = append(request.Tools, definition)
		selected[definition.Name] = tool
	}
	return selected, nil
}

func (r Runner) findTool(required tools.ToolID) (tools.Tool, bool) {
	var best tools.Tool
	var bestMinor uint32
	for id, tool := range r.toolRegistry {
		if id.Namespace == required.Namespace && id.Name == required.Name &&
			id.Variant == required.Variant && id.Major == required.Major &&
			id.Minor >= required.Minor && (best == nil || id.Minor > bestMinor) {
			best, bestMinor = tool, id.Minor
		}
	}
	return best, best != nil
}

func (r Runner) runTool(ctx context.Context, tool tools.Tool, call core.ToolCall, save func(core.TurnStep) error, progress core.ProgressReporter) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if progress != nil {
		progress.ToolStarted(call)
	}
	output, err := tool.Run(ctx, call.Arguments)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", ctxErr
	}
	result := core.ToolResultStep{CallID: call.ID, Status: core.ToolCallSucceeded}
	if err != nil {
		result.Status = core.ToolCallFailed
		result.Summary = "Failed: " + r.formatToolError(err.Error())
		output = result.Summary
	} else {
		result.Summary = fmt.Sprintf("Returned %d bytes", len(output))
	}
	result.Output = []byte(output)
	if err := save(result); err != nil {
		return "", err
	}
	return output, nil
}

func (r Runner) formatToolError(text string) string {
	const maxRunes = 400
	// The backend can redact its credentials without exposing them to the engine.
	if formatter, ok := r.backend.(interface{ FormatErrorText(string, int) string }); ok {
		return formatter.FormatErrorText(text, maxRunes)
	}
	return errtext.Safe(text, "", maxRunes)
}
