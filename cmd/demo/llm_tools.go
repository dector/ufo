package main

import (
	"fmt"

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
	return map[string]any{
		"type":        "function",
		"name":        tool.Name,
		"description": tool.Description,
		"parameters":  parameters,
	}, nil
}
