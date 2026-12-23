package engine

import (
	"context"
	"fmt"
	"strings"

	"ufo/internal/errtext"
	"ufo/pkg/ai"
	"ufo/pkg/harness"
	"ufo/pkg/tools"
)

func (r Runner) selectTools(ids []tools.ToolID, request *ai.Request) (map[string]tools.Tool, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	selected := make(map[string]tools.Tool, len(ids))
	var prompt strings.Builder
	prompt.WriteString("<tools>\n")
	for _, id := range ids {
		tool, ok := r.toolRegistry[id]
		if !ok {
			return nil, fmt.Errorf("LLM runner has no registered tool for %q", id)
		}
		if _, exists := selected[tool.Name]; exists {
			return nil, fmt.Errorf("multiple selected tools use the name %q", tool.Name)
		}
		request.Tools = append(request.Tools, tool.Definition())
		selected[tool.Name] = tool
		fmt.Fprintf(&prompt, "- %s: %s\n", tool.Name, tool.Description)
	}
	prompt.WriteString("</tools>")
	if request.Instructions != "" {
		request.Instructions += "\n\n"
	}
	request.Instructions += prompt.String()
	return selected, nil
}

func (r Runner) runTool(ctx context.Context, tool tools.Tool, call harness.ToolCall, save func(harness.TurnStep) error, progress harness.ProgressReporter) (string, error) {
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
	result := harness.ToolResultStep{CallID: call.ID, Status: harness.ToolCallSucceeded}
	if err != nil {
		result.Status = harness.ToolCallFailed
		result.Summary = "Failed: " + errtext.Safe(err.Error(), r.redactSecret, 400)
		output = result.Summary
	} else if tool.Name == "Read" {
		result.Summary = fmt.Sprintf("Read %d bytes", len(output))
	} else {
		result.Summary = fmt.Sprintf("Returned %d bytes", len(output))
	}
	result.Output = []byte(output)
	if err := save(result); err != nil {
		return "", err
	}
	return output, nil
}
