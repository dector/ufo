package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dector/ufo/pkg/ai"
	"github.com/dector/ufo/pkg/harness"
	"github.com/dector/ufo/pkg/tools/listfiles"
)

type modelBackendFunc func(ai.Request) (ai.Turn, error)

func (f modelBackendFunc) StartTurn(req ai.Request) (ai.Turn, error) {
	return f(req)
}

type modelTurnFunc func(context.Context, []ai.ToolResult, func(string)) (ai.Completion, error)

func (f modelTurnFunc) Next(ctx context.Context, results []ai.ToolResult, onText func(string)) (ai.Completion, error) {
	return f(ctx, results, onText)
}

func TestLlmRunnerWithInjectedBackend(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "fixture.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	args, err := json.Marshal(map[string]string{"path": dir})
	if err != nil {
		t.Fatal(err)
	}
	tool := listfiles.New()
	const callID = "list-1"
	start := func(req ai.Request) (ai.Turn, error) {
		if len(req.Tools) != 1 || req.Tools[0].Name != tool.Definition().Name {
			t.Errorf("offered tools = %+v, want %s", req.Tools, tool.Definition().Name)
		}
		step := 0
		return modelTurnFunc(func(_ context.Context, results []ai.ToolResult, _ func(string)) (ai.Completion, error) {
			step++
			switch step {
			case 1:
				if len(results) != 0 {
					t.Errorf("initial results = %+v, want none", results)
				}
				return ai.Completion{ToolCalls: []ai.ToolCall{{ID: callID, Name: tool.Definition().Name, Arguments: args}}}, nil
			case 2:
				want := []ai.ToolResult{{CallID: callID, Output: `["fixture.txt"]`}}
				if !slices.Equal(results, want) {
					t.Errorf("tool results = %+v, want %+v", results, want)
				}
				return ai.Completion{Text: "done"}, nil
			default:
				return ai.Completion{}, errors.New("unexpected third model call")
			}
		}), nil
	}
	h, err := ufo.NewBuilder().WithInMemoryStore().WithModelBackend(modelBackendFunc(start)).WithToolRegistry(ufo.NewToolRegistry(tool)).Build()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close(context.Background()) })
	ctx := t.Context()
	conversation, err := h.Session(llmSessionOptions(ufo.Model{ID: "fake"}, tool)).ConversationBuilder().Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := conversation.DefaultThread().TrySubmit(ctx, "List the fixture directory").Turn()
	if err != nil {
		t.Fatal(err)
	}
	if reply, err := turn.Wait(ctx); reply != "done" || err != nil {
		t.Fatalf("Wait() = %q, %v, want done, nil", reply, err)
	}
}
