package ufo

import (
	"ufo/pkg/harness"
	"ufo/pkg/harness/sqlite"
)

type (
	Harness               = harness.Harness
	Session               = harness.Session
	SubmitResult          = harness.SubmitResult
	Turn                  = harness.Turn
	LiveTurn              = harness.LiveTurn
	EventTurn             = harness.EventTurn
	EventOptions          = harness.EventOptions
	TurnEvent             = harness.TurnEvent
	TurnStarted           = harness.TurnStarted
	AssistantID           = harness.AssistantID
	AssistantStarted      = harness.AssistantStarted
	AssistantTextDelta    = harness.AssistantTextDelta
	AssistantFinished     = harness.AssistantFinished
	ToolStarted           = harness.ToolStarted
	ToolFinished          = harness.ToolFinished
	TurnCompleted         = harness.TurnCompleted
	TurnFailed            = harness.TurnFailed
	SavedPart             = harness.SavedPart
	FinishedTool          = harness.FinishedTool
	HarnessBuilder        = harness.HarnessBuilder
	Runner                = harness.Runner
	StreamingRunner       = harness.StreamingRunner
	EventRunner           = harness.EventRunner
	ProgressReporter      = harness.ProgressReporter
	AssistantTextReporter = harness.AssistantTextReporter
	RunResult             = harness.RunResult
	CompletedTurn         = harness.CompletedTurn
	HistoryTurn           = harness.HistoryTurn
	TurnStep              = harness.TurnStep
	AssistantStep         = harness.AssistantStep
	ToolCall              = harness.ToolCall
	ToolCallStatus        = harness.ToolCallStatus
	ToolResultStep        = harness.ToolResultStep
	Store                 = harness.Store
	PartsStore            = harness.PartsStore
	InMemoryStore         = sqlite.Store
	SQLiteStore           = sqlite.Store
)

const (
	ToolCallSucceeded = harness.ToolCallSucceeded
	ToolCallFailed    = harness.ToolCallFailed
)

var (
	ErrSessionBusy          = harness.ErrSessionBusy
	ErrLivePartsUnavailable = harness.ErrLivePartsUnavailable
	ErrTurnEventsLagged     = harness.ErrTurnEventsLagged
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
