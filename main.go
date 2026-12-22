package ufo

import (
	"ufo/pkg/harness"
	"ufo/pkg/harness/sqlite"
)

type (
	Harness         = harness.Harness
	Session         = harness.Session
	SubmitResult    = harness.SubmitResult
	Turn            = harness.Turn
	LiveTurn        = harness.LiveTurn
	SavedPart       = harness.SavedPart
	FinishedTool    = harness.FinishedTool
	HarnessBuilder  = harness.HarnessBuilder
	Runner          = harness.Runner
	StreamingRunner = harness.StreamingRunner
	RunResult       = harness.RunResult
	CompletedTurn   = harness.CompletedTurn
	HistoryTurn     = harness.HistoryTurn
	TurnStep        = harness.TurnStep
	AssistantStep   = harness.AssistantStep
	ToolCall        = harness.ToolCall
	ToolCallStatus  = harness.ToolCallStatus
	ToolResultStep  = harness.ToolResultStep
	Store           = harness.Store
	PartsStore      = harness.PartsStore
	InMemoryStore   = sqlite.Store
	SQLiteStore     = sqlite.Store
)

const (
	ToolCallSucceeded = harness.ToolCallSucceeded
	ToolCallFailed    = harness.ToolCallFailed
)

var (
	ErrSessionBusy          = harness.ErrSessionBusy
	ErrLivePartsUnavailable = harness.ErrLivePartsUnavailable
)

// NewBuilder creates a builder that requires a runner and a store.
func NewBuilder() HarnessBuilder {
	return harness.NewBuilder()
}

// NewInMemoryStore creates a private, empty SQLite database in memory.
func NewInMemoryStore() (InMemoryStore, error) {
	return sqlite.NewInMemory()
}

// NewSQLiteStore opens or creates a SQLite database at path.
func NewSQLiteStore(path string) (SQLiteStore, error) {
	return sqlite.New(path)
}
