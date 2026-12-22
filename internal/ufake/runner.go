package ufake

import (
	"context"

	"ufo"
)

// NewRunner returns a runner that answers every turn with reply.
func NewRunner(reply string) ufo.Runner {
	return fixedRunner{reply: reply}
}

type fixedRunner struct {
	reply string
}

func (r fixedRunner) Run(context.Context, string, string, []ufo.HistoryTurn) (string, error) {
	return r.reply, nil
}
