package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"ufo"
)

type sessionExport struct {
	SessionID string       `json:"session_id"`
	Turns     []exportTurn `json:"turns"`
}

type exportTurn struct {
	ID    string       `json:"id"`
	Input string       `json:"input"`
	Steps []exportStep `json:"steps"`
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

func exportSession(ctx context.Context, out io.Writer, source ufo.HistoryStore, sessionID string) error {
	history, err := source.History(ctx, sessionID)
	if err != nil {
		return err
	}
	export := sessionExport{SessionID: sessionID, Turns: make([]exportTurn, 0, len(history))}
	for _, turn := range history {
		entry := exportTurn{ID: turn.UID, Input: turn.Input, Steps: make([]exportStep, 0, len(turn.Steps))}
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
