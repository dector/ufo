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
		tool, ok := r.toolRegistry.Find(id)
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

func (r Runner) runTool(ctx context.Context, tool tools.Tool, call core.ToolCall, save func(core.TurnStep) error, progress core.ProgressReporter) (ai.ToolResult, error) {
	if err := ctx.Err(); err != nil {
		return ai.ToolResult{}, err
	}
	if progress != nil {
		progress.ToolStarted(call)
	}
	var output tools.Result
	var err error
	if resultTool, ok := tool.(tools.ResultTool); ok {
		output, err = resultTool.RunWithResult(ctx, call.Arguments)
	} else {
		output.Text, err = tool.Run(ctx, call.Arguments)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ai.ToolResult{}, ctxErr
	}
	result := core.ToolResultStep{CallID: call.ID, Status: core.ToolCallSucceeded}
	modelResult := ai.ToolResult{CallID: call.ID, Output: output.Text}
	switch {
	case err != nil:
		result.Status = core.ToolCallFailed
		result.Summary = "Failed: " + r.formatToolError(err.Error())
		result.Output = []byte(result.Summary)
		modelResult.Output = result.Summary
	case len(output.Images) > 0:
		// Image-bearing results are available to the backend for this turn only.
		result.Summary = fmt.Sprintf("Returned image attachments: %d", len(output.Images))
		modelResult.Attachments = &ai.ToolAttachments{Images: output.Images}
	default:
		result.Summary = fmt.Sprintf("Returned %d bytes", len(output.Text))
		result.Output = []byte(output.Text)
	}
	if err := save(result); err != nil {
		return ai.ToolResult{}, err
	}
	return modelResult, nil
}

func (r Runner) formatToolError(text string) string {
	const maxRunes = 400
	// The backend can redact its credentials without exposing them to the engine.
	if formatter, ok := r.backend.(interface{ FormatErrorText(string, int) string }); ok {
		return formatter.FormatErrorText(text, maxRunes)
	}
	return errtext.Safe(text, "", maxRunes)
}
