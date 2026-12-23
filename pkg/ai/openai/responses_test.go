package openai_test

import (
	"reflect"
	"testing"

	"github.com/dector/ufo/pkg/ai"
	"github.com/dector/ufo/pkg/ai/openai"
)

func TestEncodeResponsesToolRequiredFields(t *testing.T) {
	for _, tc := range []struct {
		name     string
		optional bool
	}{
		{name: "all required"},
		{name: "with optional field", optional: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields := []ai.InputField{{Name: "query", Type: ai.InputString, Required: true}}
			if tc.optional {
				fields = append(fields, ai.InputField{Name: "hint", Type: ai.InputString})
			}
			decl, err := openai.EncodeResponsesTool(ai.ToolDefinition{
				Name:        "lookup",
				InputSchema: ai.InputSchema{Fields: fields},
			})
			if err != nil {
				t.Fatal(err)
			}
			params, ok := decl["parameters"].(map[string]any)
			if !ok {
				t.Fatalf("parameters = %#v, want object", decl["parameters"])
			}
			if got, want := params["required"], []string{"query"}; !reflect.DeepEqual(got, want) {
				t.Errorf("required = %#v, want %#v", got, want)
			}
			strict, present := decl["strict"]
			if tc.optional && (!present || strict != false) {
				t.Errorf("strict = %#v, want false with an optional field", strict)
			}
			if !tc.optional && present {
				t.Errorf("strict = %#v, want omitted when all fields are required", strict)
			}
		})
	}
}
