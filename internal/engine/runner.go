// Package engine runs model turns and their tool calls.
package engine

import (
	"context"
	"errors"
	"strings"

	"ufo/pkg/ai"
	"ufo/pkg/harness"
	"ufo/pkg/tools"
)

const maxLlmToolCalls = 8

// ModelTurn produces model replies and accepts results from the previous tool calls.
type ModelTurn interface {
	Next(ctx context.Context, results []ai.ToolResult, onText func(string)) (ai.Completion, error)
}

// StartTurn prepares a model turn with its own continuation state.
type StartTurn func(ai.Request) (ModelTurn, error)

// Runner runs the model/tool loop for a harness.
type Runner struct {
	startTurn    StartTurn
	redactSecret string
	toolRegistry map[tools.ToolID]tools.Tool
}

var _ harness.EventRunner = Runner{}

// New creates a runner with the given backend and tool catalog. redactSecret,
// if set, is removed from tool errors before they enter the transcript.
func New(startTurn StartTurn, redactSecret string, catalog ...tools.Tool) Runner {
	registry := make(map[tools.ToolID]tools.Tool, len(catalog))
	for _, tool := range catalog {
		registry[tool.ID] = tool
	}
	return Runner{startTurn: startTurn, redactSecret: redactSecret, toolRegistry: registry}
}

func (r Runner) Run(ctx context.Context, conversationID, input string, history []harness.HistoryTurn) (harness.RunResult, error) {
	var steps []harness.TurnStep
	step, err := r.RunStreaming(ctx, conversationID, input, history, func(step harness.TurnStep) error {
		steps = append(steps, step)
		return nil
	})
	if err != nil {
		return harness.RunResult{}, err
	}
	return harness.RunResult{Steps: append(steps, step)}, nil
}

func (r Runner) RunStreaming(ctx context.Context, conversationID, input string, history []harness.HistoryTurn, save func(harness.TurnStep) error) (harness.AssistantStep, error) {
	return r.RunWithEvents(ctx, conversationID, input, history, save, nil)
}

func (r Runner) RunWithEvents(ctx context.Context, _ string, input string, history []harness.HistoryTurn, save func(harness.TurnStep) error, progress harness.ProgressReporter) (harness.AssistantStep, error) {
	model := harness.ModelFromContext(ctx)
	request := ai.Request{
		Model: model.ID, Effort: model.Effort,
		Instructions: harness.SystemPromptFromContext(ctx).Text(),
	}
	selected, err := r.selectTools(harness.ToolsFromContext(ctx), &request)
	if err != nil {
		return harness.AssistantStep{}, err
	}
	var onDelta func(string)
	if reporter, ok := progress.(harness.AssistantTextReporter); ok {
		onDelta = reporter.AssistantTextDelta
	}
	for _, turn := range history {
		request.Messages = append(request.Messages, ai.Message{Role: "user", Text: turn.Input})
		for _, step := range turn.Steps {
			if reply, ok := step.(harness.AssistantStep); ok && reply.Text != "" {
				request.Messages = append(request.Messages, ai.Message{Role: "assistant", Text: reply.Text})
			}
		}
	}
	request.Messages = append(request.Messages, ai.Message{Role: "user", Text: input})

	if r.startTurn == nil {
		return harness.AssistantStep{}, errors.New("LLM runner has no model backend")
	}
	turn, err := r.startTurn(request)
	if err != nil {
		return harness.AssistantStep{}, err
	}
	var results []ai.ToolResult
	seen := make(map[string]struct{})
	for {
		if err := ctx.Err(); err != nil {
			return harness.AssistantStep{}, err
		}
		if progress != nil {
			progress.AssistantStarted()
		}
		completion, err := turn.Next(ctx, results, onDelta)
		if err != nil {
			return harness.AssistantStep{}, err
		}
		step := harness.AssistantStep{Text: completion.Text}
		for _, call := range completion.ToolCalls {
			step.ToolCalls = append(step.ToolCalls, harness.ToolCall{
				ID: call.ID, Name: call.Name, Arguments: call.Arguments,
			})
		}
		if len(step.ToolCalls) == 0 {
			if strings.TrimSpace(step.Text) == "" {
				return harness.AssistantStep{}, errors.New("LLM backend returned no assistant text")
			}
			return step, nil
		}
		if len(step.ToolCalls) > maxLlmToolCalls-len(seen) {
			return harness.AssistantStep{}, errors.New("LLM backend exceeded the per-turn tool call limit")
		}
		for _, call := range step.ToolCalls {
			if _, ok := selected[call.Name]; !ok {
				return harness.AssistantStep{}, errors.New("LLM backend called a tool that was not offered")
			}
			if _, ok := seen[call.ID]; ok {
				return harness.AssistantStep{}, errors.New("LLM backend repeated a tool call ID")
			}
			seen[call.ID] = struct{}{}
		}
		if save == nil {
			return harness.AssistantStep{}, errors.New("LLM tool calls require a step callback")
		}
		if err := save(step); err != nil {
			return harness.AssistantStep{}, err
		}
		results = results[:0]
		for _, call := range step.ToolCalls {
			output, err := r.runTool(ctx, selected[call.Name], call, save, progress)
			if err != nil {
				return harness.AssistantStep{}, err
			}
			results = append(results, ai.ToolResult{CallID: call.ID, Output: output})
		}
	}
}
