package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"sync"

	"github.com/dector/ufo/pkg/tools"
	"github.com/dector/ufo/pkg/tools/codemode"
)

type demoCodeMode struct{ tools.Tool }

type codeModeTurnKey struct{}
type codeModeBatchKey struct{}

func newDemoCodeMode() (tools.Tool, error) {
	tool, err := codemode.NewWithOutputFunctions(codemode.OutputFunction{
		Name:        "print",
		Description: "Display a line in the local demo chat. The model does not see it and it is not saved in the transcript.",
		Example:     `$.print("count", 3);`,
		Write: func(ctx context.Context, text string) {
			if batch, ok := ctx.Value(codeModeBatchKey{}).(*[]string); ok {
				*batch = append(*batch, text)
			}
		},
	})
	if err != nil {
		return nil, err
	}
	return demoCodeMode{tool}, nil
}

func (demoCodeMode) ID() tools.ToolID {
	return tools.ToolID{Namespace: "demo", Name: "codemode", Variant: "chat", Major: 1}
}

func (t demoCodeMode) Run(ctx context.Context, args json.RawMessage) (string, error) {
	output, _ := ctx.Value(codeModeTurnKey{}).(*codeModeOutput)
	if output == nil {
		return t.Tool.Run(ctx, args)
	}
	var batch []string
	result, err := t.Tool.Run(context.WithValue(ctx, codeModeBatchKey{}, &batch), args)
	// The runner calls tools serially and saves each result after Run returns.
	// Queue even empty batches, including describe calls, to match finish events.
	output.mu.Lock()
	output.batches = append(output.batches, batch)
	output.mu.Unlock()
	return result, err
}

type codeModeOutput struct {
	mu      sync.Mutex
	batches [][]string
}

func showCodeModeOutput(ctx context.Context, out io.Writer) {
	output, _ := ctx.Value(codeModeTurnKey{}).(*codeModeOutput)
	if output == nil {
		return
	}
	output.mu.Lock()
	var batch []string
	if len(output.batches) > 0 {
		batch = output.batches[0]
		output.batches[0] = nil
		output.batches = output.batches[1:]
	}
	output.mu.Unlock()
	for _, text := range batch {
		quoted := strconv.QuoteToGraphic(text)
		fmt.Fprintf(out, "  [CodeMode] %s\n", quoted[1:len(quoted)-1])
	}
}
