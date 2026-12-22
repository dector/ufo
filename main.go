package ufo

import "ufo/pkg/harness"

type (
	Harness        = harness.Harness
	Session        = harness.Session
	SubmitResult   = harness.SubmitResult
	Turn           = harness.Turn
	HarnessBuilder = harness.HarnessBuilder
	Runner         = harness.Runner
	CompletedTurn  = harness.CompletedTurn
	HistoryTurn    = harness.HistoryTurn
	ToolCall       = harness.ToolCall
	Store          = harness.Store
	InMemoryStore  = harness.InMemoryStore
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
