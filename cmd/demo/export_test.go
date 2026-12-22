package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"ufo"
)

func TestChatExport(t *testing.T) {
	var out bytes.Buffer
	in := strings.NewReader("/new\n/export\nhow are you\nhello\n/export\n/close\n")
	if err := runChat(t.Context(), in, &out); err != nil {
		t.Fatal(err)
	}

	chunks := strings.Split(out.String(), "> {\n")
	if len(chunks) != 3 {
		t.Fatalf("expected two pretty-printed exports, got:\n%s", &out)
	}
	decode := func(chunk string) sessionExport {
		t.Helper()
		var session sessionExport
		if err := json.NewDecoder(strings.NewReader("{\n" + chunk)).Decode(&session); err != nil {
			t.Fatal(err)
		}
		return session
	}
	empty := decode(chunks[1])
	if empty.SessionID == "" || empty.Turns == nil || len(empty.Turns) != 0 {
		t.Fatalf("empty export = %+v, want a session ID and an empty array of turns", empty)
	}

	session := decode(chunks[2])
	if session.SessionID != empty.SessionID || len(session.Turns) != 2 {
		t.Fatalf("export = %+v, want the same session with two turns", session)
	}
	first, second := session.Turns[0], session.Turns[1]
	if first.Input != "how are you" || second.Input != "hello" || first.ID == "" || second.ID == "" || first.ID == second.ID {
		t.Fatalf("unexpected exported turns: %+v", session.Turns)
	}
	if len(first.Steps) != 3 {
		t.Fatalf("first turn steps = %+v, want a tool request, result, and reply", first.Steps)
	}
	request, result, reply := first.Steps[0], first.Steps[1], first.Steps[2]
	if request.Kind != "assistant" || request.Text != "" || len(request.ToolCalls) != 1 || request.ToolCalls[0].Name != "Rune" {
		t.Fatalf("unexpected tool request: %+v", request)
	}
	if result.Kind != "tool_result" || result.CallID != request.ToolCalls[0].ID || result.Status != ufo.ToolCallSucceeded || result.Summary != "The inscription holds 9 letters." {
		t.Fatalf("unexpected tool result: %+v", result)
	}
	if reply.Kind != "assistant" || reply.Text != "woh aer you" {
		t.Fatalf("unexpected reply: %+v", reply)
	}
}
