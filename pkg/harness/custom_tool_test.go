package ufo_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/dector/ufo/pkg/ai"
	"github.com/dector/ufo/pkg/harness"
	"github.com/dector/ufo/pkg/tools"
)

type workspaceTool struct{ id tools.ToolID }

func (t workspaceTool) ID() tools.ToolID { return t.id }

func (workspaceTool) Definition() ai.ToolDefinition {
	return ai.ToolDefinition{Name: "Workspace", Description: "Return the working directory."}
}

func (t workspaceTool) Run(ctx context.Context, args json.RawMessage) (string, error) {
	if string(args) != `{}` {
		return "", fmt.Errorf("unexpected tool arguments: %s", args)
	}
	return t.id.String() + " " + tools.WorkdirFromContext(ctx), nil
}

type modelTurnFunc func(context.Context, []ai.ToolResult, func(string)) (ai.Completion, error)

func (f modelTurnFunc) Next(ctx context.Context, results []ai.ToolResult, onText func(string)) (ai.Completion, error) {
	return f(ctx, results, onText)
}

func TestCustomToolUsesHighestCompatibleMinor(t *testing.T) {
	const callID = "workspace-1"
	for _, tc := range []struct {
		name     string
		minMinor uint32
		missing  bool
	}{
		{name: "highest compatible", minMinor: 2},
		{name: "no compatible version", minMinor: 6, missing: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			required := workspaceTool{tools.ToolID{Namespace: "example", Name: "workspace", Major: 1, Minor: tc.minMinor}}
			backend := modelBackendFunc(func(req ai.Request) (ai.Turn, error) {
				if tc.missing {
					t.Error("model called without a compatible tool")
				}
				if len(req.Tools) != 1 || req.Tools[0].Name != "Workspace" {
					t.Errorf("offered tools = %+v, want Workspace", req.Tools)
				}
				return modelTurnFunc(func(_ context.Context, results []ai.ToolResult, _ func(string)) (ai.Completion, error) {
					if len(results) == 0 {
						return ai.Completion{ToolCalls: []ai.ToolCall{{ID: callID, Name: "Workspace", Arguments: json.RawMessage(`{}`)}}}, nil
					}
					want := []ai.ToolResult{{CallID: callID, Output: "example:workspace/v1.5 " + dir}}
					if !slices.Equal(results, want) {
						t.Errorf("tool results = %+v, want %+v", results, want)
					}
					return ai.Completion{Text: "done"}, nil
				}), nil
			})
			tool := func(variant string, major, minor uint32) tools.Tool {
				return workspaceTool{tools.ToolID{Namespace: "example", Name: "workspace", Variant: variant, Major: major, Minor: minor}}
			}
			h, err := ufo.NewBuilder().WithInMemoryStore().WithModelBackend(backend,
				tool("", 1, 5), tool("", 1, 2), tool("", 1, 1), tool("", 2, 9), tool("other", 1, 9)).Build()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = h.Close(context.Background()) })
			ctx := t.Context()
			session := h.Session(ufo.SessionOptions{Model: ufo.Model{ID: "test-model"}, Workdir: dir})
			conversation, err := session.ConversationBuilder().WithTools(required).Build(ctx)
			if err != nil {
				t.Fatal(err)
			}
			turn := acceptedTurn(t, conversation.DefaultThread().TrySubmit(ctx, "where am I?"))
			reply, err := turn.Wait(ctx)
			if tc.missing {
				if err == nil || !strings.Contains(err.Error(), required.ID().String()) {
					t.Fatalf("Wait() = %q, %v, want an error for %s", reply, err, required.ID())
				}
			} else if err != nil || reply != "done" {
				t.Fatalf("Wait() = %q, %v, want done, nil", reply, err)
			}
		})
	}
}
