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
)

const (
	maxLlmResponseBytes = 4 << 20
	maxLlmErrorBytes    = 16 << 10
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
}

type responseInputMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type responseReasoning struct {
	Effort string `json:"effort"`
}

var _ ufo.EventRunner = LlmRunner{}

func (r LlmRunner) Run(ctx context.Context, conversationID, input string, history []ufo.HistoryTurn) (ufo.RunResult, error) {
	step, err := r.RunStreaming(ctx, conversationID, input, history, nil)
	if err != nil {
		return ufo.RunResult{}, err
	}
	return ufo.RunResult{Steps: []ufo.TurnStep{step}}, nil
}

func (r LlmRunner) RunStreaming(ctx context.Context, conversationID, input string, history []ufo.HistoryTurn, save func(ufo.TurnStep) error) (ufo.AssistantStep, error) {
	return r.RunWithEvents(ctx, conversationID, input, history, save, nil)
}

func (r LlmRunner) RunWithEvents(ctx context.Context, _ string, input string, history []ufo.HistoryTurn, _ func(ufo.TurnStep) error, progress ufo.ProgressReporter) (ufo.AssistantStep, error) {
	if progress != nil {
		progress.AssistantStarted()
	}
	var onDelta func(string)
	if reporter, ok := progress.(ufo.AssistantTextReporter); ok {
		onDelta = reporter.AssistantTextDelta
	}
	var messages []responseInputMessage
	for _, turn := range history {
		messages = append(messages, responseInputMessage{Role: "user", Content: turn.Input})
		for _, step := range turn.Steps {
			if reply, ok := step.(ufo.AssistantStep); ok && reply.Text != "" {
				messages = append(messages, responseInputMessage{Role: "assistant", Content: reply.Text})
			}
		}
	}
	messages = append(messages, responseInputMessage{Role: "user", Content: input})
	model := ufo.ModelFromContext(ctx)
	var reasoning *responseReasoning
	if model.Effort != "" {
		reasoning = &responseReasoning{Effort: model.Effort}
	}
	body, err := json.Marshal(struct {
		Model        string                 `json:"model"`
		Instructions string                 `json:"instructions,omitempty"`
		Input        []responseInputMessage `json:"input"`
		Reasoning    *responseReasoning     `json:"reasoning,omitempty"`
		Store        bool                   `json:"store"`
		Stream       bool                   `json:"stream"`
	}{
		Model:        model.ID,
		Instructions: ufo.SystemPromptFromContext(ctx).Text(),
		Input:        messages,
		Reasoning:    reasoning,
		Store:        false,
		Stream:       true,
	})
	if err != nil {
		return ufo.AssistantStep{}, fmt.Errorf("encode LLM request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint, bytes.NewReader(body))
	if err != nil {
		return ufo.AssistantStep{}, errors.New("could not create LLM request")
	}
	req.Header.Set("Authorization", "Bearer "+r.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")

	resp, err := llmHTTPClient.Do(req)
	if err != nil {
		return ufo.AssistantStep{}, llmConnectionError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ufo.AssistantStep{}, llmHTTPError(resp, r.apiKey)
	}
	reply, err := readLlmReply(resp.Body, r.apiKey, onDelta)
	if err != nil {
		return ufo.AssistantStep{}, err
	}
	return ufo.AssistantStep{Text: reply}, nil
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
		Output []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
	} `json:"response"`
}

func readLlmReply(body io.Reader, apiKey string, onDelta func(string)) (string, error) {
	limited := &io.LimitedReader{R: body, N: maxLlmResponseBytes + 1}
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(nil, maxLlmResponseBytes+1)
	var data []string
	for scanner.Scan() {
		if limited.N == 0 {
			return "", errors.New("LLM response exceeded size limit")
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
			return "", errors.New("invalid LLM response event JSON")
		}
		switch event.Type {
		case "response.output_text.delta":
			if onDelta != nil && event.Delta != "" {
				onDelta(event.Delta)
			}
		case "response.completed":
			if reply := event.reply(); strings.TrimSpace(reply) != "" {
				return reply, nil
			}
			return "", errors.New("LLM backend returned no assistant text")
		case "error", "response.failed", "response.incomplete":
			for _, detail := range []string{event.Message, event.Response.Error.Message, event.Response.Incomplete.Reason} {
				if detail := safeLlmErrorText(detail, apiKey, 400); detail != "" {
					return "", errors.New("LLM backend did not complete the response: " + detail)
				}
			}
			return "", errors.New("LLM backend did not complete the response")
		}
	}
	if limited.N == 0 {
		return "", errors.New("LLM response exceeded size limit")
	}
	if err := scanner.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", llmConnectionError(err)
		}
		return "", errors.New("could not read LLM response stream")
	}
	return "", errors.New("LLM response stream ended before completion")
}

func (event responseEvent) reply() string {
	var reply strings.Builder
	for _, item := range event.Response.Output {
		if item.Type != "message" {
			continue
		}
		for _, part := range item.Content {
			if part.Type == "output_text" {
				reply.WriteString(part.Text)
			}
		}
	}
	return reply.String()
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
