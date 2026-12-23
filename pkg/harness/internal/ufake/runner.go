package ufake

import (
	"context"

	"github.com/dector/ufo/pkg/harness"
)

// NewRunner returns a runner that answers every turn with reply.
func NewRunner(reply string) ufo.Runner {
	return fixedRunner{reply: reply}
}

type fixedRunner struct {
	reply string
}

func (r fixedRunner) Run(context.Context, string, string, []ufo.HistoryTurn) (ufo.RunResult, error) {
	return ufo.RunResult{Steps: []ufo.TurnStep{ufo.AssistantStep{Text: r.reply}}}, nil
}
