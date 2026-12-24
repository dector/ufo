package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/dector/ufo/pkg/harness"
)

type conversationExport struct {
	ConversationID string       `json:"conversation_id"`
	ThreadID       string       `json:"thread_id"`
	Turns          []exportTurn `json:"turns"`
}

type exportTurn struct {
	ID      string                `json:"id"`
	Input   string                `json:"input"`
	Status  ufo.HistoryTurnStatus `json:"status"`
	Failure string                `json:"failure,omitempty"`
	Steps   []exportStep          `json:"steps"`
}

type exportStep struct {
	Kind      string             `json:"kind"`
	Text      string             `json:"text,omitempty"`
	ToolCalls []exportToolCall   `json:"tool_calls,omitempty"`
	CallID    string             `json:"call_id,omitempty"`
	Status    ufo.ToolCallStatus `json:"status,omitempty"`
	Summary   string             `json:"summary,omitempty"`
	Output    []byte             `json:"output,omitempty"`
}

type exportToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

func exportConversation(ctx context.Context, out io.Writer, thread ufo.Thread, conversationID string) error {
	history, err := thread.History(ctx)
	if err != nil {
		return err
	}
	export := conversationExport{ConversationID: conversationID, ThreadID: thread.UID(), Turns: make([]exportTurn, 0, len(history))}
	for _, turn := range history {
		entry := exportTurn{
			ID: turn.UID, Input: turn.Input, Status: turn.Status, Failure: turn.Failure,
			Steps: make([]exportStep, 0, len(turn.Steps)),
		}
		for _, step := range turn.Steps {
			switch step := step.(type) {
			case ufo.AssistantStep:
				assistant := exportStep{Kind: "assistant", Text: step.Text}
				for _, call := range step.ToolCalls {
					assistant.ToolCalls = append(assistant.ToolCalls, exportToolCall{
						ID: call.ID, Name: call.Name, Arguments: call.Arguments,
					})
				}
				entry.Steps = append(entry.Steps, assistant)
			case ufo.ToolResultStep:
				entry.Steps = append(entry.Steps, exportStep{
					Kind: "tool_result", CallID: step.CallID, Status: step.Status, Summary: step.Summary, Output: step.Output,
				})
			default:
				return fmt.Errorf("unexpected saved step type %T", step)
			}
		}
		export.Turns = append(export.Turns, entry)
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(export)
}
