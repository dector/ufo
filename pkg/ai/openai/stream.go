package openai

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"net"
	"net/http"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/dector/ufo/internal/errtext"
	"github.com/dector/ufo/pkg/ai"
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

// Client streams model replies from an OpenAI Responses-compatible endpoint.
// A client can be shared across turns.
type Client struct {
	endpoint       string
	apiKey         string
	textOnlyModels []string
}

// NewClient creates a client for the full Responses endpoint URL.
func NewClient(endpoint, apiKey string) Client {
	return Client{endpoint: endpoint, apiKey: apiKey}
}

// WithTextOnlyModels returns a client that replaces image attachments with text
// placeholders for the given model IDs. Other models are sent images as usual.
func (c Client) WithTextOnlyModels(models ...string) Client {
	c.textOnlyModels = slices.Clone(models)
	return c
}

// FormatErrorText sanitizes error details and redacts the client's API key.
func (c Client) FormatErrorText(text string, maxRunes int) string {
	return errtext.Safe(text, c.apiKey, maxRunes)
}

// Turn owns the Responses request and replay state for one model/tool loop.
// Stream one reply at a time.
type Turn struct {
	client  Client
	request responseRequest
}

// StartTurn prepares a model turn through the provider-neutral backend interface.
func (c Client) StartTurn(input ai.Request) (ai.Turn, error) {
	turn, err := c.NewTurn(input)
	if err != nil {
		return nil, err
	}
	return turn, nil
}

// NewTurn prepares a model turn without making a network request.
func (c Client) NewTurn(input ai.Request) (*Turn, error) {
	request := responseRequest{Model: input.Model, Instructions: input.Instructions, Stream: true}
	if input.Effort != "" {
		request.Reasoning = &responseReasoning{Effort: input.Effort}
	}
	for _, msg := range input.Messages {
		request.Input = append(request.Input, responseInputMessage{Role: msg.Role, Content: msg.Text})
	}
	for _, def := range input.Tools {
		declaration, err := EncodeResponsesTool(def)
		if err != nil {
			return nil, err
		}
		request.Tools = append(request.Tools, declaration)
	}
	if len(request.Tools) > 0 {
		request.Include = []string{"reasoning.encrypted_content"} // Needed for replay with store:false.
	}
	return &Turn{client: c, request: request}, nil
}

// Next streams one model reply. If onText is non-nil, it is called
// synchronously for each text delta. See NextIter for how results are passed.
func (t *Turn) Next(ctx context.Context, results []ai.ToolResult, onText func(string)) (ai.Completion, error) {
	for event, err := range t.NextIter(ctx, results) {
		if err != nil {
			return ai.Completion{}, err
		}
		switch event := event.(type) {
		case ai.TextDelta:
			if onText != nil {
				onText(event.Text)
			}
		case ai.Completion:
			return event, nil
		}
	}
	return ai.Completion{}, errors.New("LLM response stream ended before completion")
}

// NextIter streams one model reply when iteration starts. Pass nil results for
// the first reply, then pass the previous reply's tool results to continue.
// The iterator yields text deltas followed by a completion or an error.
// Breaking before completion closes the response without advancing replay state.
// Range over each returned iterator once.
func (t *Turn) NextIter(ctx context.Context, results []ai.ToolResult) iter.Seq2[ai.StreamEvent, error] {
	return func(yield func(ai.StreamEvent, error) bool) {
		request := t.request
		textOnly := slices.Contains(t.client.textOnlyModels, request.Model)
		for _, result := range results {
			output, err := encodeToolOutput(result, textOnly)
			if err != nil {
				yield(nil, err)
				return
			}
			request.Input = append(request.Input, output)
		}
		completion, err := t.client.requestCompletion(ctx, request, func(text string) bool {
			return yield(ai.TextDelta{Text: text}, nil)
		})
		if err == errStreamStopped {
			return
		}
		if err != nil {
			yield(nil, err)
			return
		}
		if len(completion.reply.ToolCalls) > 0 {
			// With store:false, replay the completed items (including reasoning) before tool outputs.
			for _, item := range completion.output {
				request.Input = append(request.Input, item)
			}
			t.request = request
		}
		yield(completion.reply, nil)
	}
}

type responseToolOutput struct {
	Type   string `json:"type"`
	CallID string `json:"call_id"`
	Output any    `json:"output"` // A string or an array of input content blocks.
}

type responseToolOutputContent struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
}

func encodeToolOutput(result ai.ToolResult, textOnly bool) (responseToolOutput, error) {
	output := responseToolOutput{Type: "function_call_output", CallID: result.CallID, Output: result.Output}
	if result.Attachments == nil || len(result.Attachments.Images) == 0 {
		return output, nil
	}
	if textOnly {
		const placeholder = "[Image attachments omitted: this model is configured for text input only.]"
		output.Output = placeholder
		if result.Output != "" {
			output.Output = result.Output + "\n\n" + placeholder
		}
		return output, nil
	}

	images := result.Attachments.Images
	content := make([]responseToolOutputContent, 0, len(images)+1)
	if result.Output != "" {
		content = append(content, responseToolOutputContent{Type: "input_text", Text: result.Output})
	}
	for _, image := range images {
		switch image.MIMEType {
		case "image/png", "image/jpeg", "image/gif", "image/webp":
		default:
			return responseToolOutput{}, errors.New("OpenAI tool output images must have PNG, JPEG, GIF, or WebP MIME types")
		}
		if len(image.Data) == 0 {
			return responseToolOutput{}, errors.New("OpenAI tool output image is empty")
		}
		content = append(content, responseToolOutputContent{
			Type:     "input_image",
			ImageURL: "data:" + image.MIMEType + ";base64," + base64.StdEncoding.EncodeToString(image.Data),
		})
	}
	output.Output = content
	return output, nil
}

type responseInputMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type responseReasoning struct {
	Effort string `json:"effort"`
}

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

func (c Client) requestCompletion(ctx context.Context, request responseRequest, yieldText func(string) bool) (responseCompletion, error) {
	body, err := json.Marshal(request)
	if err != nil {
		return responseCompletion{}, fmt.Errorf("encode LLM request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return responseCompletion{}, errors.New("could not create LLM request")
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")

	resp, err := llmHTTPClient.Do(req)
	if err != nil {
		return responseCompletion{}, llmConnectionError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return responseCompletion{}, llmHTTPError(resp, c.apiKey)
	}
	return readLlmCompletion(resp.Body, c.apiKey, yieldText)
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
		Usage  *responseUsage    `json:"usage"`
	} `json:"response"`
}

type responseUsage struct {
	InputTokens        *int `json:"input_tokens"`
	OutputTokens       *int `json:"output_tokens"`
	TotalTokens        *int `json:"total_tokens"`
	InputTokensDetails struct {
		CachedTokens *int `json:"cached_tokens"`
	} `json:"input_tokens_details"`
}

func (u *responseUsage) tokenUsage() *ai.TokenUsage {
	if u == nil || u.InputTokens == nil || u.OutputTokens == nil {
		return nil
	}
	usage := &ai.TokenUsage{InputTokens: *u.InputTokens, OutputTokens: *u.OutputTokens}
	usage.TotalTokens = usage.InputTokens + usage.OutputTokens
	if u.TotalTokens != nil {
		usage.TotalTokens = *u.TotalTokens
	}
	if cached := u.InputTokensDetails.CachedTokens; cached != nil && *cached >= 0 && *cached <= usage.InputTokens {
		usage.CachedInputTokens = cached
	}
	return usage
}

type responseCompletion struct {
	reply  ai.Completion
	output []json.RawMessage
}

var errStreamStopped = errors.New("LLM stream consumer stopped")

func readLlmCompletion(body io.Reader, apiKey string, yieldText func(string) bool) (responseCompletion, error) {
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
			if event.Delta != "" && !yieldText(event.Delta) {
				return responseCompletion{}, errStreamStopped
			}
		case "response.completed":
			completion, err := parseResponseCompletion(event.Response.Output)
			completion.reply.Usage = event.Response.Usage.tokenUsage()
			return completion, err
		case "error", "response.failed", "response.incomplete":
			for _, detail := range []string{event.Message, event.Response.Error.Message, event.Response.Incomplete.Reason} {
				if detail := errtext.Safe(detail, apiKey, 400); detail != "" {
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
			completion.reply.ToolCalls = append(completion.reply.ToolCalls, ai.ToolCall{
				ID: item.CallID, Name: item.Name, Arguments: args,
			})
		}
	}
	completion.reply.Text = reply.String()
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
	if message := errtext.Safe(message, apiKey, 400); message != "" {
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
			if value := errtext.Safe(fmt.Sprint(field.value), apiKey, 80); value != "" {
				details = append(details, field.name+"="+value)
			}
		}
	}
	if len(details) == 0 {
		return errors.New(status)
	}
	return errors.New(status + ": " + strings.Join(details, "; "))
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
