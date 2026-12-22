package ufo

import "ufo/pkg/harness"

type (
	Harness        = harness.Harness
	Session        = harness.Session
	SubmitResult   = harness.SubmitResult
	Turn           = harness.Turn
	HarnessBuilder = harness.HarnessBuilder
	Runner         = harness.Runner
	RunResult      = harness.RunResult
	CompletedTurn  = harness.CompletedTurn
	HistoryTurn    = harness.HistoryTurn
	TurnStep       = harness.TurnStep
	AssistantStep  = harness.AssistantStep
	ToolCall       = harness.ToolCall
	ToolCallStatus = harness.ToolCallStatus
	ToolResultStep = harness.ToolResultStep
	Store          = harness.Store
	InMemoryStore  = harness.InMemoryStore
)

const (
	ToolCallSucceeded = harness.ToolCallSucceeded
	ToolCallFailed    = harness.ToolCallFailed
)

var ErrSessionBusy = harness.ErrSessionBusy

// NewBuilder creates a builder that requires a runner and a store.
func NewBuilder() HarnessBuilder {
	return harness.NewBuilder()
}

// NewInMemoryStore creates an empty, process-local store.
func NewInMemoryStore() InMemoryStore {
	return harness.NewInMemoryStore()
}
