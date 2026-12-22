package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"ufo"
)

func TestLlmRunnerUsesSessionModel(t *testing.T) {
	ctx := context.Background()
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Model     string             `json:"model"`
			Reasoning *responseReasoning `json:"reasoning"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		if request.Model != "session-model" || request.Reasoning == nil || request.Reasoning.Effort != "high" {
			t.Errorf("request settings = %q, %+v; want session-model and high effort", request.Model, request.Reasoning)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"done\"}]}]}}\n\n")
	}))
	t.Cleanup(backend.Close)

	path := filepath.Join(t.TempDir(), ".env.local")
	env := "OPENAPI_URL=" + backend.URL + "/v1\nAPI_KEY=test\nMODEL=session-model\nREASONING=high\n"
	if err := os.WriteFile(path, []byte(env), 0600); err != nil {
		t.Fatal(err)
	}
	runner, model, err := loadLlmRunner(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := ufo.NewBuilder().WithInMemoryStore().WithRunner(runner).Build()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close(ctx) })
	conversation, err := h.Session(ufo.SessionOptions{Model: model}).Conversation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := conversation.TrySubmit(ctx, "hello").Turn()
	if err != nil {
		t.Fatal(err)
	}
	if reply, err := turn.Wait(ctx); reply != "done" || err != nil {
		t.Fatalf("Wait() = %q, %v; want done, nil", reply, err)
	}
}
