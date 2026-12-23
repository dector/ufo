package main

import (
	"context"
	"errors"
	"strings"

	"ufo"
	"ufo/pkg/ai"
	"ufo/pkg/tools"
)

const maxLlmToolCalls = 8

type modelTurn interface {
	Next(ctx context.Context, results []ai.ToolResult, onText func(string)) (ai.Completion, error)
}

type startModelTurn func(ai.Request) (modelTurn, error)

type LlmRunner struct {
	startTurn    startModelTurn
	apiKey       string
	toolRegistry map[tools.ToolID]tools.Tool
}

var _ ufo.EventRunner = LlmRunner{}

func (r LlmRunner) Run(ctx context.Context, conversationID, input string, history []ufo.HistoryTurn) (ufo.RunResult, error) {
	var steps []ufo.TurnStep
	step, err := r.RunStreaming(ctx, conversationID, input, history, func(step ufo.TurnStep) error {
		steps = append(steps, step)
		return nil
	})
	if err != nil {
		return ufo.RunResult{}, err
	}
	return ufo.RunResult{Steps: append(steps, step)}, nil
}

func (r LlmRunner) RunStreaming(ctx context.Context, conversationID, input string, history []ufo.HistoryTurn, save func(ufo.TurnStep) error) (ufo.AssistantStep, error) {
	return r.RunWithEvents(ctx, conversationID, input, history, save, nil)
}

func (r LlmRunner) RunWithEvents(ctx context.Context, _ string, input string, history []ufo.HistoryTurn, save func(ufo.TurnStep) error, progress ufo.ProgressReporter) (ufo.AssistantStep, error) {
	model := ufo.ModelFromContext(ctx)
	request := ai.Request{
		Model: model.ID, Effort: model.Effort,
		Instructions: ufo.SystemPromptFromContext(ctx).Text(),
	}
	selected, err := r.selectTools(ufo.ToolsFromContext(ctx), &request)
	if err != nil {
		return ufo.AssistantStep{}, err
	}
	var onDelta func(string)
	if reporter, ok := progress.(ufo.AssistantTextReporter); ok {
		onDelta = reporter.AssistantTextDelta
	}
	for _, turn := range history {
		request.Messages = append(request.Messages, ai.Message{Role: "user", Text: turn.Input})
		for _, step := range turn.Steps {
			if reply, ok := step.(ufo.AssistantStep); ok && reply.Text != "" {
				request.Messages = append(request.Messages, ai.Message{Role: "assistant", Text: reply.Text})
			}
		}
	}
	request.Messages = append(request.Messages, ai.Message{Role: "user", Text: input})

	if r.startTurn == nil {
		return ufo.AssistantStep{}, errors.New("LLM runner has no model backend")
	}
	turn, err := r.startTurn(request)
	if err != nil {
		return ufo.AssistantStep{}, err
	}
	var results []ai.ToolResult
	seen := make(map[string]struct{})
	for {
		if err := ctx.Err(); err != nil {
			return ufo.AssistantStep{}, err
		}
		if progress != nil {
			progress.AssistantStarted()
		}
		completion, err := turn.Next(ctx, results, onDelta)
		if err != nil {
			return ufo.AssistantStep{}, err
		}
		step := ufo.AssistantStep{Text: completion.Text}
		for _, call := range completion.ToolCalls {
			step.ToolCalls = append(step.ToolCalls, ufo.ToolCall{
				ID: call.ID, Name: call.Name, Arguments: call.Arguments,
			})
		}
		if len(step.ToolCalls) == 0 {
			if strings.TrimSpace(step.Text) == "" {
				return ufo.AssistantStep{}, errors.New("LLM backend returned no assistant text")
			}
			return step, nil
		}
		if len(step.ToolCalls) > maxLlmToolCalls-len(seen) {
			return ufo.AssistantStep{}, errors.New("LLM backend exceeded the per-turn tool call limit")
		}
		for _, call := range step.ToolCalls {
			if _, ok := selected[call.Name]; !ok {
				return ufo.AssistantStep{}, errors.New("LLM backend called a tool that was not offered")
			}
			if _, ok := seen[call.ID]; ok {
				return ufo.AssistantStep{}, errors.New("LLM backend repeated a tool call ID")
			}
			seen[call.ID] = struct{}{}
		}
		if save == nil {
			return ufo.AssistantStep{}, errors.New("LLM tool calls require a step callback")
		}
		if err := save(step); err != nil {
			return ufo.AssistantStep{}, err
		}
		results = results[:0]
		for _, call := range step.ToolCalls {
			output, err := r.runTool(ctx, selected[call.Name], call, save, progress)
			if err != nil {
				return ufo.AssistantStep{}, err
			}
			results = append(results, ai.ToolResult{CallID: call.ID, Output: output})
		}
	}
}
