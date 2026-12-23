// Package openai adapts model types to OpenAI API formats.
package openai

import (
	"fmt"

	"github.com/dector/ufo/pkg/ai"
)

// EncodeResponsesTool encodes a tool definition as an OpenAI Responses function declaration.
func EncodeResponsesTool(def ai.ToolDefinition) (map[string]any, error) {
	properties := make(map[string]any, len(def.InputSchema.Fields))
	var required []string
	for _, field := range def.InputSchema.Fields {
		var wireType string
		switch field.Type {
		case ai.InputString:
			wireType = "string"
		case ai.InputInteger:
			wireType = "integer"
		default:
			return nil, fmt.Errorf("Responses tool %q: unsupported input type %d for field %q", def.Name, field.Type, field.Name)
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
		"additionalProperties": def.InputSchema.AllowAdditionalProperties,
	}
	if len(required) > 0 {
		parameters["required"] = required
	}
	declaration := map[string]any{
		"type":        "function",
		"name":        def.Name,
		"description": def.Description,
		"parameters":  parameters,
	}
	if len(required) < len(def.InputSchema.Fields) {
		// Responses strict mode requires every property to be required.
		declaration["strict"] = false
	}
	return declaration, nil
}
