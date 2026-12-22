package main

import (
	"context"
	"fmt"
	"strings"

	"ufo"
	"ufo/pkg/tools"
)

type toolSerializer uint8

const toolSerializerOpenAIResponses toolSerializer = 1

func (r LlmRunner) serializeTool(tool tools.Tool) (map[string]any, error) {
	switch r.toolSerializer {
	case toolSerializerOpenAIResponses:
		return responsesTool(tool)
	default:
		return nil, fmt.Errorf("unsupported tool serializer %d", r.toolSerializer)
	}
}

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
		declaration, err := r.serializeTool(tool)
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

// responsesTool encodes a tool definition as an OpenAI Responses function declaration.
func responsesTool(tool tools.Tool) (map[string]any, error) {
	properties := make(map[string]any, len(tool.InputSchema.Fields))
	var required []string
	for _, field := range tool.InputSchema.Fields {
		var wireType string
		switch field.Type {
		case tools.InputString:
			wireType = "string"
		default:
			return nil, fmt.Errorf("Responses tool %q: unsupported input type %d for field %q", tool.Name, field.Type, field.Name)
		}
		property := map[string]any{"type": wireType}
		if field.Description != "" {
			property["description"] = field.Description
		}
		properties[field.Name] = property
		if field.Required {
			required = append(required, field.Name)
		}
	}
	parameters := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": tool.InputSchema.AllowAdditionalProperties,
	}
	if len(required) > 0 {
		parameters["required"] = required
	}
	declaration := map[string]any{
		"type":        "function",
		"name":        tool.Name,
		"description": tool.Description,
		"parameters":  parameters,
	}
	if len(required) < len(tool.InputSchema.Fields) {
		// Responses strict mode requires every property to be required.
		declaration["strict"] = false
	}
	return declaration, nil
}
