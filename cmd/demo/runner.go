package main

import (
	"context"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dector/ufo/pkg/harness"
)

const replaySeed = 42

type echoRunner struct{}

var echoTools = [...]struct {
	name   string
	chance int
	run    func(string) string
}{
	{"Oracle", 75, func(input string) string {
		return fmt.Sprintf("I foresee %d words.", len(strings.Fields(input)))
	}},
	{"Rune", 70, func(input string) string {
		letters := 0
		for _, r := range input {
			if unicode.IsLetter(r) {
				letters++
			}
		}
		return fmt.Sprintf("The inscription holds %d letters.", letters)
	}},
	{"Omen", 10, func(input string) string {
		if utf8.RuneCountInString(input)%2 == 0 {
			return "An even line foretells clear skies."
		}
		return "An odd line foretells a change in the wind."
	}},
}

func (r echoRunner) Run(ctx context.Context, conversationID, input string, history []ufo.HistoryTurn) (ufo.RunResult, error) {
	var steps []ufo.TurnStep
	final, err := r.RunStreaming(ctx, conversationID, input, history, func(step ufo.TurnStep) error {
		steps = append(steps, step)
		return nil
	})
	if err != nil {
		return ufo.RunResult{}, err
	}
	return ufo.RunResult{Steps: append(steps, final)}, nil
}

func (r echoRunner) RunStreaming(ctx context.Context, conversationID, input string, history []ufo.HistoryTurn, save func(ufo.TurnStep) error) (ufo.AssistantStep, error) {
	return r.RunWithEvents(ctx, conversationID, input, history, save, nil)
}

func (echoRunner) RunWithEvents(ctx context.Context, _, input string, _ []ufo.HistoryTurn, save func(ufo.TurnStep) error, progress ufo.ProgressReporter) (ufo.AssistantStep, error) {
	if err := ctx.Err(); err != nil {
		return ufo.AssistantStep{}, err
	}
	if progress != nil {
		progress.AssistantStarted()
	}
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(input))
	rng := rand.New(rand.NewPCG(replaySeed, hash.Sum64()))

	var selected []int
	var calls []ufo.ToolCall
	for i, tool := range echoTools {
		if rng.IntN(100) < tool.chance {
			selected = append(selected, i)
			calls = append(calls, ufo.ToolCall{ID: tool.name, Name: tool.name})
		}
	}
	if len(calls) > 0 {
		if err := save(ufo.AssistantStep{ToolCalls: calls}); err != nil {
			return ufo.AssistantStep{}, err
		}
	}
	for j, i := range selected {
		if err := ctx.Err(); err != nil {
			return ufo.AssistantStep{}, err
		}
		tool := echoTools[i]
		if progress != nil {
			progress.ToolStarted(calls[j])
		}
		if err := save(ufo.ToolResultStep{
			CallID:  tool.name,
			Status:  ufo.ToolCallSucceeded,
			Summary: tool.run(input),
		}); err != nil {
			return ufo.AssistantStep{}, err
		}
	}
	if len(calls) > 0 && progress != nil {
		progress.AssistantStarted()
	}
	return ufo.AssistantStep{Text: shuffleWords(input, rng)}, nil
}

func shuffleWords(input string, rng *rand.Rand) string {
	letters := []rune(input)
	start := 0
	for end := 0; end <= len(letters); end++ {
		if end < len(letters) && unicode.IsLetter(letters[end]) {
			continue
		}
		rng.Shuffle(end-start, func(i, j int) {
			letters[start+i], letters[start+j] = letters[start+j], letters[start+i]
		})
		start = end + 1
	}
	return string(letters)
}
