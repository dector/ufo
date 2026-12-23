package ai

import "context"

// Backend starts model turns. It may be shared by concurrent callers.
type Backend interface {
	StartTurn(Request) (Turn, error)
}

// Turn holds the continuation state for one model/tool loop. Calls are serial.
type Turn interface {
	// Next returns the next reply. Pass nil results on the first call, then pass
	// the previous tool call results to continue. onText may be nil.
	Next(ctx context.Context, results []ToolResult, onText func(string)) (Completion, error)
}
