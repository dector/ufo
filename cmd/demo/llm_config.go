package main

import (
	"bufio"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/dector/ufo/pkg/ai/openai"
	"github.com/dector/ufo/pkg/harness"
)

func loadOpenAIClient(path string) (openai.Client, ufo.Model, error) {
	file, err := os.Open(path)
	if err != nil {
		return openai.Client{}, ufo.Model{}, err
	}
	defer file.Close()

	var model ufo.Model
	var baseURL, apiKey, imageInput string
	fields := map[string]*string{
		"OPENAPI_URL":       &baseURL,
		"API_KEY":           &apiKey,
		"MODEL":             &model.ID,
		"REASONING":         &model.Effort,
		"MODEL_IMAGE_INPUT": &imageInput,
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
			return openai.Client{}, ufo.Model{}, fmt.Errorf("%s:%d: expected KEY=value", path, line)
		}
		field, known := fields[key]
		if !known {
			continue
		}
		value = strings.TrimSpace(value)
		if value != "" && (value[0] == '\'' || value[0] == '"') {
			if len(value) < 2 || value[len(value)-1] != value[0] {
				return openai.Client{}, ufo.Model{}, fmt.Errorf("%s:%d: unclosed quoted value", path, line)
			}
			value = value[1 : len(value)-1]
		}
		*field = value
	}
	if err := scanner.Err(); err != nil {
		return openai.Client{}, ufo.Model{}, fmt.Errorf("read %s: %w", path, err)
	}
	for _, key := range []string{"OPENAPI_URL", "API_KEY", "MODEL"} {
		if *fields[key] == "" {
			return openai.Client{}, ufo.Model{}, fmt.Errorf("%s: %s is required", path, key)
		}
	}
	base, err := url.Parse(baseURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Hostname() == "" || base.User != nil || base.Fragment != "" {
		return openai.Client{}, ufo.Model{}, fmt.Errorf("%s: OPENAPI_URL must be an HTTP(S) base URL without credentials or a fragment", path)
	}
	client := openai.NewClient(base.JoinPath("responses").String(), apiKey)
	switch imageInput {
	case "", "true":
	case "false":
		client = client.WithTextOnlyModels(model.ID)
	default:
		return openai.Client{}, ufo.Model{}, fmt.Errorf("%s: MODEL_IMAGE_INPUT must be true or false", path)
	}
	return client, model, nil
}
