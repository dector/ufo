package ufo_test

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/dector/ufo/pkg/ai"
	"github.com/dector/ufo/pkg/harness"
	"github.com/dector/ufo/pkg/tools"
	"github.com/dector/ufo/pkg/tools/listfiles"
)

type modelBackendFunc func(ai.Request) (ai.Turn, error)

func (f modelBackendFunc) StartTurn(req ai.Request) (ai.Turn, error) {
	return f(req)
}

type textModelTurn string

func (t textModelTurn) Next(context.Context, []ai.ToolResult, func(string)) (ai.Completion, error) {
	return ai.Completion{Text: string(t)}, nil
}

func TestBuilderUsesDefaultRunnerForModelBackend(t *testing.T) {
	tool := listfiles.New()
	backend := modelBackendFunc(func(req ai.Request) (ai.Turn, error) {
		if req.Model != "test-model" || len(req.Tools) != 1 || req.Tools[0].Name != tool.Definition().Name {
			t.Errorf("model request = %+v, want test-model and %s", req, tool.Definition().Name)
		}
		return textModelTurn("done"), nil
	})
	h, err := ufo.NewBuilder().WithInMemoryStore().WithModelBackend(backend).WithToolRegistry(ufo.NewToolRegistry(tool)).Build()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close(context.Background()) })
	ctx := t.Context()
	session := h.Session(ufo.SessionOptions{Model: ufo.Model{ID: "test-model"}, Tools: []tools.Tool{tool}})
	conversation, err := session.ConversationBuilder().Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := conversation.DefaultThread().TrySubmit(ctx, "Hello").Turn()
	if err != nil {
		t.Fatal(err)
	}
	if reply, err := turn.Wait(ctx); reply != "done" || err != nil {
		t.Fatalf("Wait() = %q, %v, want done, nil", reply, err)
	}
}

type countingTool struct {
	workspaceTool
	runs int
}

func (t *countingTool) Run(context.Context, json.RawMessage) (string, error) {
	t.runs++
	return "ok", nil
}

func TestBuilderToolCallBudget(t *testing.T) {
	for _, tc := range []struct {
		name       string
		limit      int
		secondSize int
		wantRuns   int
		wantErr    string
	}{
		{name: "default allows more than eight", secondSize: 7, wantRuns: 9},
		{name: "positive limit rejects whole batch", limit: 3, secondSize: 2, wantRuns: 2, wantErr: "exceeded the per-turn tool call limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tool := &countingTool{workspaceTool: workspaceTool{id: tools.ToolID{Namespace: "example", Name: "workspace", Major: 1}}}
			backend := modelBackendFunc(func(ai.Request) (ai.Turn, error) {
				batches := [...]int{2, tc.secondSize}
				batch, nextID := 0, 0
				return modelTurnFunc(func(_ context.Context, results []ai.ToolResult, _ func(string)) (ai.Completion, error) {
					if batch > 0 && len(results) != batches[batch-1] {
						t.Errorf("batch %d returned %d results, want %d", batch, len(results), batches[batch-1])
					}
					if batch == len(batches) {
						return ai.Completion{Text: "done"}, nil
					}
					calls := make([]ai.ToolCall, batches[batch])
					for i := range calls {
						nextID++
						calls[i] = ai.ToolCall{ID: strconv.Itoa(nextID), Name: tool.Definition().Name, Arguments: json.RawMessage(`{}`)}
					}
					batch++
					return ai.Completion{ToolCalls: calls}, nil
				}), nil
			})
			builder := ufo.NewBuilder().WithInMemoryStore().WithModelBackend(backend).
				WithToolRegistry(ufo.NewToolRegistry(tool))
			if tc.limit > 0 {
				builder = builder.WithMaxToolCallsPerTurn(tc.limit)
			}
			h, err := builder.Build()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = h.Close(context.Background()) })
			ctx := t.Context()
			session := h.Session(ufo.SessionOptions{Model: ufo.Model{ID: "test-model"}, Tools: []tools.Tool{tool}})
			conversation, err := session.ConversationBuilder().Build(ctx)
			if err != nil {
				t.Fatal(err)
			}
			turn := acceptedTurn(t, conversation.DefaultThread().TrySubmit(ctx, "Hello"))
			reply, err := turn.Wait(ctx)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Wait() = %q, %v, want error containing %q", reply, err, tc.wantErr)
				}
			} else if err != nil || reply != "done" {
				t.Fatalf("Wait() = %q, %v, want done, nil", reply, err)
			}
			if tool.runs != tc.wantRuns {
				t.Errorf("tool ran %d times, want %d", tool.runs, tc.wantRuns)
			}
		})
	}
}

func TestBuilderRejectsNegativeToolCallBudgetBeforeOpeningStore(t *testing.T) {
	_, err := ufo.NewBuilder().WithStoreProvider(func(ufo.StoreArgs) (ufo.HistoryStore, func() error, error) {
		t.Fatal("store was opened before rejecting a negative tool call budget")
		return nil, nil, nil
	}).WithMaxToolCallsPerTurn(-1).Build()
	if err == nil || !strings.Contains(err.Error(), "max tool calls per turn must be non-negative") {
		t.Fatalf("Build() error = %v, want negative tool call budget error", err)
	}
}

func TestBuilderRejectsModelBackendAndCustomRunner(t *testing.T) {
	backend := modelBackendFunc(func(ai.Request) (ai.Turn, error) { return textModelTurn("backend"), nil })
	runner := runnerFunc(func(context.Context, string, string) (string, error) { return "runner", nil })
	_, err := ufo.NewBuilder().WithStoreProvider(func(ufo.StoreArgs) (ufo.HistoryStore, func() error, error) {
		t.Fatal("store was opened before rejecting conflicting runner options")
		return nil, nil, nil
	}).WithModelBackend(backend).WithRunner(runner).Build()
	if err == nil || !strings.Contains(err.Error(), "both a model backend and a custom runner") {
		t.Fatalf("Build() error = %v, want conflicting runner options error", err)
	}
}
