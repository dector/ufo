package ufo_test

import (
	"context"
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
