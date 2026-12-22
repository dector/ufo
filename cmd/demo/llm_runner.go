package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"
	"unicode"

	"ufo"
	"ufo/pkg/tools"
)

const (
	maxLlmResponseBytes = 4 << 20
	maxLlmErrorBytes    = 16 << 10
	maxLlmToolCalls     = 8
)

var llmHTTPClient = &http.Client{
	Timeout: 2 * time.Minute,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

type LlmRunner struct {
	endpoint       string
	apiKey         string
	toolSerializer toolSerializer
	toolRegistry   map[tools.ToolID]tools.Tool
}

type responseInputMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type responseReasoning struct {
	Effort string `json:"effort"`
}

var _ ufo.EventRunner = LlmRunner{}

type responseRequest struct {
	Model        string             `json:"model"`
	Instructions string             `json:"instructions,omitempty"`
	Input        []any              `json:"input"`
	Reasoning    *responseReasoning `json:"reasoning,omitempty"`
	Tools        []map[string]any   `json:"tools,omitempty"`
	Include      []string           `json:"include,omitempty"`
	Store        bool               `json:"store"`
	Stream       bool               `json:"stream"`
}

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
	request := responseRequest{
		Model: model.ID, Stream: true,
		Instructions: ufo.SystemPromptFromContext(ctx).Text(),
	}
	if model.Effort != "" {
		request.Reasoning = &responseReasoning{Effort: model.Effort}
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
		request.Input = append(request.Input, responseInputMessage{Role: "user", Content: turn.Input})
		for _, step := range turn.Steps {
			if reply, ok := step.(ufo.AssistantStep); ok && reply.Text != "" {
				request.Input = append(request.Input, responseInputMessage{Role: "assistant", Content: reply.Text})
			}
		}
	}
	request.Input = append(request.Input, responseInputMessage{Role: "user", Content: input})

	seen := make(map[string]struct{})
	for {
		if err := ctx.Err(); err != nil {
			return ufo.AssistantStep{}, err
		}
		if progress != nil {
			progress.AssistantStarted()
		}
		completion, err := r.requestCompletion(ctx, request, onDelta)
		if err != nil {
			return ufo.AssistantStep{}, err
		}
		step := completion.step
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
		// With store:false, replay the completed items (including reasoning) before tool outputs.
		for _, item := range completion.output {
			request.Input = append(request.Input, item)
		}
		for _, call := range step.ToolCalls {
			output, err := r.runTool(ctx, selected[call.Name], call, save, progress)
			if err != nil {
				return ufo.AssistantStep{}, err
			}
			request.Input = append(request.Input, map[string]any{
				"type": "function_call_output", "call_id": call.ID, "output": output,
			})
		}
	}
}

func (r LlmRunner) requestCompletion(ctx context.Context, request responseRequest, onDelta func(string)) (responseCompletion, error) {
	body, err := json.Marshal(request)
	if err != nil {
		return responseCompletion{}, fmt.Errorf("encode LLM request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint, bytes.NewReader(body))
	if err != nil {
		return responseCompletion{}, errors.New("could not create LLM request")
	}
	req.Header.Set("Authorization", "Bearer "+r.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")

	resp, err := llmHTTPClient.Do(req)
	if err != nil {
		return responseCompletion{}, llmConnectionError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return responseCompletion{}, llmHTTPError(resp, r.apiKey)
	}
	return readLlmCompletion(resp.Body, r.apiKey, onDelta)
}

type responseEvent struct {
	Type     string `json:"type"`
	Message  string `json:"message"`
	Delta    string `json:"delta"`
	Response struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Incomplete struct {
			Reason string `json:"reason"`
		} `json:"incomplete_details"`
		Output []json.RawMessage `json:"output"`
	} `json:"response"`
}

type responseCompletion struct {
	step   ufo.AssistantStep
	output []json.RawMessage
}

func readLlmCompletion(body io.Reader, apiKey string, onDelta func(string)) (responseCompletion, error) {
	limited := &io.LimitedReader{R: body, N: maxLlmResponseBytes + 1}
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(nil, maxLlmResponseBytes+1)
	var data []string
	for scanner.Scan() {
		if limited.N == 0 {
			return responseCompletion{}, errors.New("LLM response exceeded size limit")
		}
		if line := scanner.Text(); line != "" {
			if value, ok := strings.CutPrefix(line, "data:"); ok {
				data = append(data, strings.TrimPrefix(value, " "))
			}
			continue
		}
		if len(data) == 0 {
			continue
		}
		payload := strings.Join(data, "\n")
		data = data[:0]
		if payload == "[DONE]" {
			break
		}
		var event responseEvent
		if err := json.Unmarshal([]byte(payload), &event); err != nil {
			return responseCompletion{}, errors.New("invalid LLM response event JSON")
		}
		switch event.Type {
		case "response.output_text.delta":
			if onDelta != nil && event.Delta != "" {
				onDelta(event.Delta)
			}
		case "response.completed":
			return parseResponseCompletion(event.Response.Output)
		case "error", "response.failed", "response.incomplete":
			for _, detail := range []string{event.Message, event.Response.Error.Message, event.Response.Incomplete.Reason} {
				if detail := safeLlmErrorText(detail, apiKey, 400); detail != "" {
					return responseCompletion{}, errors.New("LLM backend did not complete the response: " + detail)
				}
			}
			return responseCompletion{}, errors.New("LLM backend did not complete the response")
		}
	}
	if limited.N == 0 {
		return responseCompletion{}, errors.New("LLM response exceeded size limit")
	}
	if err := scanner.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return responseCompletion{}, llmConnectionError(err)
		}
		return responseCompletion{}, errors.New("could not read LLM response stream")
	}
	return responseCompletion{}, errors.New("LLM response stream ended before completion")
}

func parseResponseCompletion(output []json.RawMessage) (responseCompletion, error) {
	completion := responseCompletion{output: output}
	var reply strings.Builder
	for _, raw := range output {
		var item struct {
			Type      string `json:"type"`
			Status    string `json:"status"`
			CallID    string `json:"call_id"`
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
			Content   []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return responseCompletion{}, errors.New("invalid LLM response output item")
		}
		switch item.Type {
		case "message":
			for _, part := range item.Content {
				if part.Type == "output_text" {
					reply.WriteString(part.Text)
				}
			}
		case "function_call":
			if item.CallID == "" || item.Name == "" || (item.Status != "" && item.Status != "completed") {
				return responseCompletion{}, errors.New("invalid or incomplete LLM tool call")
			}
			var args json.RawMessage
			if json.Valid([]byte(item.Arguments)) {
				args = json.RawMessage(item.Arguments)
			}
			completion.step.ToolCalls = append(completion.step.ToolCalls, ufo.ToolCall{
				ID: item.CallID, Name: item.Name, Arguments: args,
			})
		}
	}
	completion.step.Text = reply.String()
	return completion, nil
}

func llmHTTPError(resp *http.Response, apiKey string) error {
	status := fmt.Sprintf("LLM backend returned HTTP %d", resp.StatusCode)
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxLlmErrorBytes+1))
	if err != nil || len(data) > maxLlmErrorBytes {
		return errors.New(status)
	}
	var payload struct {
		Detail any `json:"detail"`
		Error  struct {
			Message string `json:"message"`
			Code    any    `json:"code"`
			Param   any    `json:"param"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return errors.New(status)
	}

	var details []string
	message := payload.Error.Message
	if message == "" {
		message, _ = payload.Detail.(string)
	}
	if message := safeLlmErrorText(message, apiKey, 400); message != "" {
		details = append(details, message)
	}
	for _, field := range []struct {
		name  string
		value any
	}{
		{"code", payload.Error.Code},
		{"param", payload.Error.Param},
	} {
		switch field.value.(type) {
		case string, float64:
			if value := safeLlmErrorText(fmt.Sprint(field.value), apiKey, 80); value != "" {
				details = append(details, field.name+"="+value)
			}
		}
	}
	if len(details) == 0 {
		return errors.New(status)
	}
	return errors.New(status + ": " + strings.Join(details, "; "))
}

func safeLlmErrorText(text, apiKey string, maxRunes int) string {
	if apiKey != "" {
		text = strings.ReplaceAll(text, apiKey, "[redacted]")
	}
	text = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		default:
			return r
		}
	}, text)
	if apiKey != "" {
		text = strings.ReplaceAll(text, apiKey, "[redacted]")
	}
	text = strings.Join(strings.Fields(text), " ")
	if runes := []rune(text); len(runes) > maxRunes {
		return string(runes[:maxRunes]) + "…"
	}
	return text
}

func llmConnectionError(err error) error {
	// Use fixed messages: transport errors can include URLs or invalid header values.
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var network net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.As(err, &dns):
		return errors.New("LLM backend DNS lookup failed: check the hostname in OPENAPI_URL and whether you need a VPN or private DNS")
	case errors.Is(err, syscall.ECONNREFUSED):
		return errors.New("LLM backend refused the connection: check that it is running and that OPENAPI_URL uses the right port")
	case errors.As(err, &cert):
		return errors.New("LLM backend TLS certificate could not be verified: check the hostname and trusted certificates")
	case errors.Is(err, http.ErrSchemeMismatch), errors.As(err, &record):
		return errors.New("LLM backend TLS connection failed: check the scheme and port in OPENAPI_URL")
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &network) && network.Timeout():
		return errors.New("LLM request timed out: check network connectivity and whether the backend is responding")
	default:
		return errors.New("could not reach LLM backend: check OPENAPI_URL and network connectivity")
	}
}

func loadLlmRunner(path string) (LlmRunner, ufo.Model, error) {
	file, err := os.Open(path)
	if err != nil {
		return LlmRunner{}, ufo.Model{}, err
	}
	defer file.Close()

	runner := LlmRunner{toolSerializer: toolSerializerOpenAIResponses}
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
	runner.endpoint = base.JoinPath("responses").String()
	return runner, model, nil
}
