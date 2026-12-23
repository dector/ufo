//go:build unix

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/dector/ufo/pkg/ai/openai"
	"github.com/dector/ufo/pkg/harness"
	"github.com/dector/ufo/pkg/tools/read"
)

func TestLlmRunnerReturnsReadOutputToModel(t *testing.T) {
	const contents = "fixture: blue lantern\r\nutf-8: café\n"
	t.Chdir(t.TempDir())
	if err := os.WriteFile("fixture.txt", []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	t.Run("whole file", func(t *testing.T) {
		checkReadRoundTrip(t, map[string]any{"path": "fixture.txt"}, "test-key", ufo.ToolCallSucceeded, func(output string) bool {
			return output == contents
		})
	})
	t.Run("line range", func(t *testing.T) {
		checkReadRoundTrip(t, map[string]any{"path": "fixture.txt", "start_line": 2, "end_line": 2}, "test-key", ufo.ToolCallSucceeded, func(output string) bool {
			return output == "utf-8: café\n"
		})
	})
}

func TestDefaultRunnerRedactsAPIKeyFromToolErrors(t *testing.T) {
	const apiKey = "fixture-secret-key"
	t.Chdir(t.TempDir())
	checkReadRoundTrip(t, map[string]any{"path": "missing-" + apiKey}, apiKey, ufo.ToolCallFailed, func(output string) bool {
		return strings.HasPrefix(output, "Failed: ") && strings.Contains(output, "missing-[redacted]") && !strings.Contains(output, apiKey)
	})
}

func checkReadRoundTrip(t *testing.T, input map[string]any, apiKey string, status ufo.ToolCallStatus, wantOutput func(string) bool) {
	t.Helper()
	const callID = "call_read"
	args, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	read := read.New()
	options := llmSessionOptions(ufo.Model{ID: "test-model"}, read)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Input []struct {
				Type   string `json:"type"`
				CallID string `json:"call_id"`
				Output string `json:"output"`
			} `json:"input"`
			Instructions string `json:"instructions"`
			Tools        []struct {
				Name string `json:"name"`
			} `json:"tools"`
			Store bool `json:"store"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		if len(request.Tools) != 1 || request.Tools[0].Name != "Read" ||
			request.Instructions != options.SystemPrompt.Text() || request.Store {
			t.Errorf("expected Read in tool declarations, unchanged system prompt, and store:false: %+v", request)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		switch len(request.Input) {
		case 1:
			fmt.Fprintf(w, `data: {"type":"response.completed","response":{"output":[{"type":"function_call","id":"fc_read","call_id":%q,"name":"Read","arguments":%q}]}}`+"\n\n", callID, args)
		case 3:
			call, result := request.Input[1], request.Input[2]
			if call.Type != "function_call" || call.CallID != callID ||
				result.Type != "function_call_output" || result.CallID != callID || !wantOutput(result.Output) {
				t.Errorf("follow-up input = %+v; want call %q and its expected output", request.Input, callID)
			}
			fmt.Fprint(w, `data: {"type":"response.completed","response":{"output":[{"type":"message","content":[{"type":"output_text","text":"done"}]}]}}`+"\n\n")
		default:
			t.Errorf("unexpected request input: %+v", request.Input)
			http.Error(w, "unexpected input", http.StatusBadRequest)
		}
	}))
	t.Cleanup(backend.Close)

	client := openai.NewClient(backend.URL, apiKey)
	h, err := ufo.NewBuilder().WithInMemoryStore().WithModelBackend(client).WithToolRegistry(ufo.NewToolRegistry(read)).Build()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close(context.Background()) })
	ctx := t.Context()
	conversation, err := h.Session(options).ConversationBuilder().Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	thread := conversation.DefaultThread()
	turn, err := thread.TrySubmit(ctx, "Read the fixture").Turn()
	if err != nil {
		t.Fatal(err)
	}
	if reply, err := turn.Wait(ctx); reply != "done" || err != nil {
		t.Fatalf("Wait() = %q, %v; want done, nil", reply, err)
	}
	history, err := thread.History(ctx)
	if err != nil || len(history) != 1 || len(history[0].Steps) != 3 {
		t.Fatalf("history = %+v, %v; want a call, its result, and the final reply", history, err)
	}
	assistant, ok := history[0].Steps[0].(ufo.AssistantStep)
	if !ok || len(assistant.ToolCalls) != 1 || assistant.ToolCalls[0].ID != callID {
		t.Fatalf("saved call = %+v; want call %q", history[0].Steps[0], callID)
	}
	result, ok := history[0].Steps[1].(ufo.ToolResultStep)
	if !ok || result.Status != status || result.CallID != callID || !wantOutput(string(result.Output)) {
		t.Fatalf("saved result = %+v; want %s result for %q with expected output", history[0].Steps[1], status, callID)
	}
	if status == ufo.ToolCallFailed && !wantOutput(result.Summary) {
		t.Errorf("saved error summary = %q, want redacted error", result.Summary)
	}
}
