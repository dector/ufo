package main

import (
	"context"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"strings"
	"unicode"
	"unicode/utf8"

	"ufo"
)

const replaySeed = 42

type echoRunner struct{}

var echoTools = [...]struct {
	name   string
	chance int
	run    func(string) string
}{
	{"Oracle", 25, func(input string) string {
		return fmt.Sprintf("I foresee %d words.", len(strings.Fields(input)))
	}},
	{"Rune", 15, func(input string) string {
		letters := 0
		for _, r := range input {
			if unicode.IsLetter(r) {
				letters++
			}
		}
		return fmt.Sprintf("The inscription holds %d letters.", letters)
	}},
	{"Omen", 3, func(input string) string {
		if utf8.RuneCountInString(input)%2 == 0 {
			return "An even line foretells clear skies."
		}
		return "An odd line foretells a change in the wind."
	}},
}

func (echoRunner) Run(_ context.Context, _, input string, _ []ufo.HistoryTurn) (ufo.RunResult, error) {
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(input))
	rng := rand.New(rand.NewPCG(replaySeed, hash.Sum64()))

	var calls []ufo.ToolCall
	var results []ufo.TurnStep
	for _, tool := range echoTools {
		if rng.IntN(100) < tool.chance {
			calls = append(calls, ufo.ToolCall{ID: tool.name, Name: tool.name})
			results = append(results, ufo.ToolResultStep{
				CallID:  tool.name,
				Status:  ufo.ToolCallSucceeded,
				Summary: tool.run(input),
			})
		}
	}

	var steps []ufo.TurnStep
	if len(calls) > 0 {
		steps = append(steps, ufo.AssistantStep{ToolCalls: calls})
		steps = append(steps, results...)
	}
	steps = append(steps, ufo.AssistantStep{Text: shuffleWords(input, rng)})
	return ufo.RunResult{Steps: steps}, nil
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
