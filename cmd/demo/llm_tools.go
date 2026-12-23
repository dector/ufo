package main

import (
	"context"
	"fmt"
	"strings"

	"ufo"
	"ufo/pkg/ai/openai"
	"ufo/pkg/tools"
)

func (r LlmRunner) selectTools(ids []tools.ToolID, request *responseRequest) (map[string]tools.Tool, error) {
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
		declaration, err := openai.EncodeResponsesTool(tool.Definition())
		if err != nil {
			return nil, err
		}
		request.Tools = append(request.Tools, declaration)
		selected[tool.Name] = tool
		fmt.Fprintf(&prompt, "- %s: %s\n", tool.Name, tool.Description)
	}
	prompt.WriteString("</tools>")
	if request.Instructions != "" {
		request.Instructions += "\n\n"
	}
	request.Instructions += prompt.String()
	request.Include = []string{"reasoning.encrypted_content"} // Needed to replay reasoning with store:false.
	return selected, nil
}

func (r LlmRunner) runTool(ctx context.Context, tool tools.Tool, call ufo.ToolCall, save func(ufo.TurnStep) error, progress ufo.ProgressReporter) (string, error) {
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
	result := ufo.ToolResultStep{CallID: call.ID, Status: ufo.ToolCallSucceeded}
	if err != nil {
		result.Status = ufo.ToolCallFailed
		result.Summary = "Failed: " + safeLlmErrorText(err.Error(), r.apiKey, 400)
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
