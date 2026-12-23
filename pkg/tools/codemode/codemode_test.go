package codemode

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestCodeModeDefaultAPI(t *testing.T) {
	tool := New()
	got, err := tool.Run(t.Context(), json.RawMessage(`{"describe":"$"}`))
	if err != nil || got != "No CodeMode $ functions are registered." {
		t.Fatalf("default API index = %q, %v", got, err)
	}
	got, err = tool.Run(t.Context(), json.RawMessage(`{"code":"if (!Object.isFrozen($) || Object.keys($).length || typeof $.log !== 'undefined') throw Error('unexpected API'); return 42;"}`))
	if err != nil || got != "JavaScript completed." {
		t.Fatalf("default API execution = %q, %v", got, err)
	}
}

func TestCodeModeCustomOutput(t *testing.T) {
	var output []string
	tool, err := NewWithOutputFunctions(
		OutputFunction{
			Name:        "note",
			Description: "Display a note.",
			Example:     `$.note("hello");`,
			Write:       func(_ context.Context, text string) { output = append(output, "note: "+text) },
		},
		OutputFunction{
			Name:  "other",
			Write: func(_ context.Context, text string) { output = append(output, "other: "+text) },
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ args, want string }{
		{`{"describe":"$"}`, "- $.note\n- $.other"},
		{`{"describe":"$.note"}`, `Example: $.note("hello");`},
	} {
		got, err := tool.Run(t.Context(), json.RawMessage(tc.args))
		if err != nil || !strings.Contains(got, tc.want) {
			t.Fatalf("CodeMode(%s) = %q, %v; want %q", tc.args, got, err, tc.want)
		}
	}
	if len(output) != 0 {
		t.Fatalf("discovery unexpectedly called output handlers: %q", output)
	}
	got, err := tool.Run(t.Context(), json.RawMessage(`{"code":"$.other(1); if ($.note('count', {n: 2}) !== undefined) throw Error('callback return'); $.other(3);"}`))
	if err != nil || got != "JavaScript completed." {
		t.Fatalf("execution = %q, %v; want only completion status", got, err)
	}
	if want := []string{"other: 1", `note: count {"n":2}`, "other: 3"}; !slices.Equal(output, want) {
		t.Fatalf("callback output = %q; want %q", output, want)
	}
}

func TestCodeModeRejectsInvalidInputs(t *testing.T) {
	tool := New()
	for _, args := range []string{
		`{}`, `{"code":"1","describe":"$"}`, `{"code":null}`, `{"describe":42}`,
		`{"describe":"$.log"}`, `{"unknown":"$"}`,
	} {
		if got, err := tool.Run(t.Context(), json.RawMessage(args)); err == nil || got != "" {
			t.Errorf("CodeMode(%s) = %q, %v; want an error and no output", args, got, err)
		}
	}
}

func TestCodeModeRejectsInvalidOutputFunctions(t *testing.T) {
	valid := OutputFunction{Name: "print", Write: func(context.Context, string) {}}
	for _, functions := range [][]OutputFunction{
		{{Name: "print"}},
		{{Name: "$.print", Write: valid.Write}},
		{valid, valid},
	} {
		if tool, err := NewWithOutputFunctions(functions...); err == nil || tool != nil {
			t.Errorf("invalid functions %v registered without error", functions)
		}
	}
}
