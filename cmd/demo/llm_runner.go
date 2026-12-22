package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"ufo"
)

type LlmRunner struct {
	baseURL   string
	apiKey    string
	model     string
	reasoning string
}

func (LlmRunner) Run(context.Context, string, string, []ufo.HistoryTurn) (ufo.RunResult, error) {
	return ufo.RunResult{}, errors.New("LLM backend calls are not implemented yet")
}

func loadLlmRunner(path string) (LlmRunner, error) {
	file, err := os.Open(path)
	if err != nil {
		return LlmRunner{}, err
	}
	defer file.Close()

	var runner LlmRunner
	fields := map[string]*string{
		"OPENAPI_URL": &runner.baseURL,
		"API_KEY":     &runner.apiKey,
		"MODEL":       &runner.model,
		"REASONING":   &runner.reasoning,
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
			return LlmRunner{}, fmt.Errorf("%s:%d: expected KEY=value", path, line)
		}
		field, known := fields[key]
		if !known {
			continue
		}
		value = strings.TrimSpace(value)
		if value != "" && (value[0] == '\'' || value[0] == '"') {
			if len(value) < 2 || value[len(value)-1] != value[0] {
				return LlmRunner{}, fmt.Errorf("%s:%d: unclosed quoted value", path, line)
			}
			value = value[1 : len(value)-1]
		}
		*field = value
	}
	if err := scanner.Err(); err != nil {
		return LlmRunner{}, fmt.Errorf("read %s: %w", path, err)
	}
	for _, key := range []string{"OPENAPI_URL", "API_KEY", "MODEL"} {
		if *fields[key] == "" {
			return LlmRunner{}, fmt.Errorf("%s: %s is required", path, key)
		}
	}
	return runner, nil
}
