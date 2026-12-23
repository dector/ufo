package main

import (
	"bufio"
	"fmt"
	"net/url"
	"os"
	"strings"

	"ufo"
	"ufo/internal/engine"
	"ufo/pkg/ai"
	"ufo/pkg/ai/openai"
	"ufo/pkg/tools"
)

func openAIStarter(client openai.Client) engine.StartTurn {
	return func(request ai.Request) (engine.ModelTurn, error) {
		return client.NewTurn(request)
	}
}

func loadLlmRunner(path string, catalog ...tools.Tool) (engine.Runner, ufo.Model, error) {
	file, err := os.Open(path)
	if err != nil {
		return engine.Runner{}, ufo.Model{}, err
	}
	defer file.Close()

	var model ufo.Model
	var baseURL, apiKey string
	fields := map[string]*string{
		"OPENAPI_URL": &baseURL,
		"API_KEY":     &apiKey,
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
			return engine.Runner{}, ufo.Model{}, fmt.Errorf("%s:%d: expected KEY=value", path, line)
		}
		field, known := fields[key]
		if !known {
			continue
		}
		value = strings.TrimSpace(value)
		if value != "" && (value[0] == '\'' || value[0] == '"') {
			if len(value) < 2 || value[len(value)-1] != value[0] {
				return engine.Runner{}, ufo.Model{}, fmt.Errorf("%s:%d: unclosed quoted value", path, line)
			}
			value = value[1 : len(value)-1]
		}
		*field = value
	}
	if err := scanner.Err(); err != nil {
		return engine.Runner{}, ufo.Model{}, fmt.Errorf("read %s: %w", path, err)
	}
	for _, key := range []string{"OPENAPI_URL", "API_KEY", "MODEL"} {
		if *fields[key] == "" {
			return engine.Runner{}, ufo.Model{}, fmt.Errorf("%s: %s is required", path, key)
		}
	}
	base, err := url.Parse(baseURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Hostname() == "" || base.User != nil || base.Fragment != "" {
		return engine.Runner{}, ufo.Model{}, fmt.Errorf("%s: OPENAPI_URL must be an HTTP(S) base URL without credentials or a fragment", path)
	}
	client := openai.NewClient(base.JoinPath("responses").String(), apiKey)
	return engine.New(openAIStarter(client), apiKey, catalog...), model, nil
}
