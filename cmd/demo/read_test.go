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

	"ufo"
	"ufo/pkg/ai/openai"
	"ufo/pkg/tools"
)

func TestLlmRunnerReturnsReadOutputToModel(t *testing.T) {
	const contents = "fixture: blue lantern\r\nutf-8: café\n"
	const callID = "call_read"
	t.Chdir(t.TempDir())
	if err := os.WriteFile("fixture.txt", []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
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
			!strings.Contains(request.Instructions, "<tools>\n- Read:") || request.Store {
			t.Errorf("expected Read in tool declarations and prompt with store:false: %+v", request)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		switch len(request.Input) {
		case 1:
			fmt.Fprintf(w, `data: {"type":"response.completed","response":{"output":[{"type":"function_call","id":"fc_read","call_id":%q,"name":"Read","arguments":"{\"path\":\"fixture.txt\"}"}]}}`+"\n\n", callID)
		case 3:
			call, result := request.Input[1], request.Input[2]
			if call.Type != "function_call" || call.CallID != callID ||
				result.Type != "function_call_output" || result.CallID != callID || result.Output != contents {
				t.Errorf("follow-up input = %+v; want call %q and its exact file contents %q", request.Input, callID, contents)
			}
			fmt.Fprint(w, `data: {"type":"response.completed","response":{"output":[{"type":"message","content":[{"type":"output_text","text":"done"}]}]}}`+"\n\n")
		default:
			t.Errorf("unexpected request input: %+v", request.Input)
			http.Error(w, "unexpected input", http.StatusBadRequest)
		}
	}))
	t.Cleanup(backend.Close)

	read := tools.Read()
	runner := LlmRunner{
		startTurn:    openAIStarter(openai.NewClient(backend.URL, "test")),
		apiKey:       "test",
		toolRegistry: map[tools.ToolID]tools.Tool{read.ID: read},
	}
	h, err := ufo.NewBuilder().WithInMemoryStore().WithRunner(runner).Build()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close(context.Background()) })
	ctx := t.Context()
	conversation, err := h.Session(llmSessionOptions(ufo.Model{ID: "test-model"}, read)).ConversationBuilder().Build(ctx)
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
	if !ok || result.Status != ufo.ToolCallSucceeded || result.CallID != callID || string(result.Output) != contents {
		t.Fatalf("saved result = %+v; want a successful result for %q with exact file contents", history[0].Steps[1], callID)
	}
}
