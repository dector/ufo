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

	"github.com/dector/ufo/pkg/harness"
)

func TestLlmRunnerUsesSessionModelAndConversationPrompt(t *testing.T) {
	ctx := context.Background()
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Model     string `json:"model"`
			Reasoning *struct {
				Effort string `json:"effort"`
			} `json:"reasoning"`
			Instructions *string `json:"instructions"`
			Input        []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		if request.Model != "session-model" || request.Reasoning == nil || request.Reasoning.Effort != "high" {
			t.Errorf("request settings = %q, %+v; want session-model and high effort", request.Model, request.Reasoning)
		}
		if len(request.Input) != 1 || request.Input[0].Role != "user" {
			t.Errorf("input = %+v, want only a user message", request.Input)
		} else if request.Input[0].Content == "cleared" {
			if request.Instructions != nil {
				t.Errorf("instructions were sent for a cleared prompt: %q", *request.Instructions)
			}
		} else if request.Instructions == nil || *request.Instructions != "You are a minimalistic AI-based assistant." {
			t.Error("request did not include the demo's default system instructions")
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
	client, model, err := loadOpenAIClient(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := ufo.NewBuilder().WithInMemoryStore().WithModelBackend(client).Build()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close(ctx) })
	builder := h.Session(llmSessionOptions(model)).ConversationBuilder()
	for _, tc := range []struct {
		input   string
		builder ufo.ConversationBuilder
	}{
		{"hello", builder},
		{"cleared", builder.WithSystemPrompt(ufo.SystemPrompt{})},
	} {
		conversation, err := tc.builder.Build(ctx)
		if err != nil {
			t.Fatal(err)
		}
		turn, err := conversation.DefaultThread().TrySubmit(ctx, tc.input).Turn()
		if err != nil {
			t.Fatal(err)
		}
		if reply, err := turn.Wait(ctx); reply != "done" || err != nil {
			t.Fatalf("Wait() = %q, %v; want done, nil", reply, err)
		}
	}
}
