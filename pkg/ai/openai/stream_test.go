package openai_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dector/ufo/pkg/ai"
	"github.com/dector/ufo/pkg/ai/openai"
)

func TestNextIterBreakClosesStreamWithoutAdvancingReplay(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	closed := make(chan struct{})
	var requests atomic.Int32
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Input []struct {
				Type   string `json:"type"`
				CallID string `json:"call_id"`
				Output string `json:"output"`
			} `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		n := requests.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		if n == 1 {
			fmt.Fprint(w, `data: {"type":"response.completed","response":{"output":[{"type":"function_call","call_id":"call-1","name":"lookup","arguments":"{}"}]}}`+"\n\n")
			return
		}
		if len(request.Input) != 3 || request.Input[1].Type != "function_call" || request.Input[1].CallID != "call-1" ||
			request.Input[2].Type != "function_call_output" || request.Input[2].CallID != "call-1" || request.Input[2].Output != "found" {
			t.Errorf("request %d input = %+v, want the original message, call, and exactly one result", n, request.Input)
			http.Error(w, "unexpected replay", http.StatusBadRequest)
			return
		}
		if n == 2 {
			fmt.Fprint(w, `data: {"type":"response.output_text.delta","delta":"partial"}`+"\n\n")
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Errorf("flush text delta: %v", err)
				return
			}
			<-r.Context().Done()
			close(closed)
			return
		}
		fmt.Fprint(w, `data: {"type":"response.completed","response":{"output":[{"type":"message","content":[{"type":"output_text","text":"done"}]}]}}`+"\n\n")
	}))
	t.Cleanup(backend.Close)

	turn, err := openai.NewClient(backend.URL, "test").NewTurn(ai.Request{
		Model:    "test-model",
		Messages: []ai.Message{{Role: "user", Text: "Look up the fixture"}},
		Tools:    []ai.ToolDefinition{{Name: "lookup"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	first, err := turn.Next(ctx, nil, nil)
	if err != nil || len(first.ToolCalls) != 1 || first.ToolCalls[0].ID != "call-1" {
		t.Fatalf("first reply = %+v, %v, want tool call call-1", first, err)
	}
	results := []ai.ToolResult{{CallID: "call-1", Output: "found"}}
	sawDelta := false
	for event, err := range turn.NextIter(ctx, results) {
		if err != nil {
			t.Fatal(err)
		}
		if event != (ai.TextDelta{Text: "partial"}) {
			t.Fatalf("first event = %#v, want partial text delta", event)
		}
		sawDelta = true
		break
	}
	if !sawDelta {
		t.Fatal("iterator did not yield a text delta")
	}
	select {
	case <-closed:
	case <-ctx.Done():
		t.Fatal("breaking the iterator did not close the request")
	}
	last, err := turn.Next(ctx, results, nil)
	if err != nil || last.Text != "done" {
		t.Fatalf("retry reply = %+v, %v, want done", last, err)
	}
}
