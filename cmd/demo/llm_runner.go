package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"ufo"
	"ufo/pkg/ai"
	"ufo/pkg/ai/openai"
	"ufo/pkg/tools"
)

const maxLlmToolCalls = 8

type LlmRunner struct {
	client       openai.Client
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

	turn, err := r.client.NewTurn(request)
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

func loadLlmRunner(path string) (LlmRunner, ufo.Model, error) {
	file, err := os.Open(path)
	if err != nil {
		return LlmRunner{}, ufo.Model{}, err
	}
	defer file.Close()

	var runner LlmRunner
	var model ufo.Model
	var baseURL string
	fields := map[string]*string{
		"OPENAPI_URL": &baseURL,
		"API_KEY":     &runner.apiKey,
		"MODEL":       &model.ID,
		"REASONING":   &model.Effort,
	}

	// Accept literal KEY=value pairs, with optional surrounding quotes.
	scanner := bufio.NewScanner(file)
	for line := 1; scanner.Scan(); line++ {
		text := strings.TrimSpace(scanner.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		key, value, ok := strings.Cut(text, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return LlmRunner{}, ufo.Model{}, fmt.Errorf("%s:%d: expected KEY=value", path, line)
		}
		field, known := fields[key]
		if !known {
			continue
		}
		value = strings.TrimSpace(value)
		if value != "" && (value[0] == '\'' || value[0] == '"') {
			if len(value) < 2 || value[len(value)-1] != value[0] {
				return LlmRunner{}, ufo.Model{}, fmt.Errorf("%s:%d: unclosed quoted value", path, line)
			}
			value = value[1 : len(value)-1]
		}
		*field = value
	}
	if err := scanner.Err(); err != nil {
		return LlmRunner{}, ufo.Model{}, fmt.Errorf("read %s: %w", path, err)
	}
	for _, key := range []string{"OPENAPI_URL", "API_KEY", "MODEL"} {
		if *fields[key] == "" {
			return LlmRunner{}, ufo.Model{}, fmt.Errorf("%s: %s is required", path, key)
		}
	}
	base, err := url.Parse(baseURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Hostname() == "" || base.User != nil || base.Fragment != "" {
		return LlmRunner{}, ufo.Model{}, fmt.Errorf("%s: OPENAPI_URL must be an HTTP(S) base URL without credentials or a fragment", path)
	}
	runner.client = openai.NewClient(base.JoinPath("responses").String(), runner.apiKey)
	return runner, model, nil
}
