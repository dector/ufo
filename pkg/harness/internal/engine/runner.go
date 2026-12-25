// Package engine runs model turns and their tool calls.
package engine

import (
	"context"
	"errors"
	"strings"

	"github.com/dector/ufo/pkg/ai"
	"github.com/dector/ufo/pkg/harness/internal/core"
	"github.com/dector/ufo/pkg/harness/internal/toolregistry"
)

// Runner runs the model/tool loop for a harness.
type Runner struct {
	backend             ai.Backend
	toolRegistry        toolregistry.Registry
	maxToolCallsPerTurn int
}

var _ core.EventRunner = Runner{}

// New creates a runner with the given backend, validated tool registry, and
// per-turn tool call limit. A zero limit allows any number of tool calls.
func New(backend ai.Backend, registry toolregistry.Registry, maxToolCallsPerTurn int) Runner {
	return Runner{backend: backend, toolRegistry: registry, maxToolCallsPerTurn: maxToolCallsPerTurn}
}

func (r Runner) Run(ctx context.Context, conversationID, input string, history []core.HistoryTurn) (core.RunResult, error) {
	var steps []core.TurnStep
	step, err := r.RunStreaming(ctx, conversationID, input, history, func(step core.TurnStep) error {
		steps = append(steps, step)
		return nil
	})
	if err != nil {
		return core.RunResult{}, err
	}
	return core.RunResult{Steps: append(steps, step)}, nil
}

func (r Runner) RunStreaming(ctx context.Context, conversationID, input string, history []core.HistoryTurn, save func(core.TurnStep) error) (core.AssistantStep, error) {
	return r.RunWithEvents(ctx, conversationID, input, history, save, nil)
}

func (r Runner) RunWithEvents(ctx context.Context, _ string, input string, history []core.HistoryTurn, save func(core.TurnStep) error, progress core.ProgressReporter) (core.AssistantStep, error) {
	model := core.ModelFromContext(ctx)
	request := ai.Request{
		Model: model.ID, Effort: model.Effort,
		Instructions:        core.SystemPromptFromContext(ctx).Text(),
		ContextWindowTokens: model.ContextWindowTokens,
	}
	selected, err := r.selectTools(core.ToolsFromContext(ctx), &request)
	if err != nil {
		return core.AssistantStep{}, err
	}
	var onDelta func(string)
	if reporter, ok := progress.(core.AssistantTextReporter); ok {
		onDelta = reporter.AssistantTextDelta
	}
	for _, turn := range history {
		request.Messages = append(request.Messages, ai.Message{Role: "user", Text: turn.Input})
		for _, step := range turn.Steps {
			if reply, ok := step.(core.AssistantStep); ok && reply.Text != "" {
				request.Messages = append(request.Messages, ai.Message{Role: "assistant", Text: reply.Text})
			}
		}
	}
	request.Messages = append(request.Messages, ai.Message{Role: "user", Text: input})

	if r.backend == nil {
		return core.AssistantStep{}, errors.New("LLM runner has no model backend")
	}
	turn, err := r.backend.StartTurn(request)
	if err != nil {
		return core.AssistantStep{}, err
	}
	var results []ai.ToolResult
	seen := make(map[string]struct{})
	for {
		if err := ctx.Err(); err != nil {
			return core.AssistantStep{}, err
		}
		if progress != nil {
			progress.AssistantStarted()
		}
		completion, err := turn.Next(ctx, results, onDelta)
		if err != nil {
			return core.AssistantStep{}, err
		}
		step := core.AssistantStep{Text: completion.Text, ContextWindow: core.ContextWindow{
			MaxTokens: model.ContextWindowTokens, Usage: completion.Usage,
		}}
		for _, call := range completion.ToolCalls {
			step.ToolCalls = append(step.ToolCalls, core.ToolCall{
				ID: call.ID, Name: call.Name, Arguments: call.Arguments,
			})
		}
		if len(step.ToolCalls) == 0 {
			if strings.TrimSpace(step.Text) == "" {
				return core.AssistantStep{}, errors.New("LLM backend returned no assistant text")
			}
			return step, nil
		}
		if r.maxToolCallsPerTurn > 0 && len(step.ToolCalls) > r.maxToolCallsPerTurn-len(seen) {
			return core.AssistantStep{}, errors.New("LLM backend exceeded the per-turn tool call limit")
		}
		for _, call := range step.ToolCalls {
			if _, ok := selected[call.Name]; !ok {
				return core.AssistantStep{}, errors.New("LLM backend called a tool that was not offered")
			}
			if _, ok := seen[call.ID]; ok {
				return core.AssistantStep{}, errors.New("LLM backend repeated a tool call ID")
			}
			seen[call.ID] = struct{}{}
		}
		if save == nil {
			return core.AssistantStep{}, errors.New("LLM tool calls require a step callback")
		}
		if err := save(step); err != nil {
			return core.AssistantStep{}, err
		}
		results = results[:0]
		for _, call := range step.ToolCalls {
			result, err := r.runTool(ctx, selected[call.Name], call, save, progress)
			if err != nil {
				return core.AssistantStep{}, err
			}
			results = append(results, result)
		}
	}
}
