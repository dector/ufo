package ufo

import (
	"context"

	"ufo/pkg/harness"
	"ufo/pkg/harness/sqlite"
	"ufo/pkg/tools"
)

type (
	Harness               = harness.Harness
	Session               = harness.Session
	SessionOptions        = harness.SessionOptions
	ConversationBuilder   = harness.ConversationBuilder
	ConversationOptions   = harness.ConversationOptions
	ConversationInfo      = harness.ConversationInfo
	SystemPrompt          = harness.SystemPrompt
	SystemPromptBuilder   = harness.SystemPromptBuilder
	Model                 = harness.Model
	HistoryStore          = harness.HistoryStore
	ReadOnlySQLiteStore   = sqlite.ReadOnlyStore
	Conversation          = harness.Conversation
	ConversationIDs       = harness.ConversationIDs
	Thread                = harness.Thread
	SystemMessage         = harness.SystemMessage
	SubmitResult          = harness.SubmitResult
	Turn                  = harness.Turn
	CancelableTurn        = harness.CancelableTurn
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
	StoreProvider         = harness.StoreProvider
	StoreArgs             = harness.StoreArgs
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

type ConversationLookupStore = harness.ConversationLookupStore

type ConversationAbandoner = harness.ConversationAbandoner
type AbandonmentStore = harness.AbandonmentStore

const (
	ToolCallSucceeded = harness.ToolCallSucceeded
	ToolCallFailed    = harness.ToolCallFailed
)

var (
	ErrConversationBusy     = harness.ErrConversationBusy
	ErrTurnCanceled         = harness.ErrTurnCanceled
	ErrReadOnly             = harness.ErrReadOnly
	ErrHarnessClosed        = harness.ErrHarnessClosed
	ErrLivePartsUnavailable = harness.ErrLivePartsUnavailable
	ErrTurnEventsLagged     = harness.ErrTurnEventsLagged

	ErrConversationNotFound          = harness.ErrConversationNotFound
	ErrConversationLookupUnavailable = harness.ErrConversationLookupUnavailable
	ErrAbandonmentUnavailable        = harness.ErrAbandonmentUnavailable
)

// ModelFromContext returns the resolved conversation model from a runner context.
// It returns the zero Model if the context has no model settings.
func ModelFromContext(ctx context.Context) Model {
	return harness.ModelFromContext(ctx)
}

// Tools collects one or more tool definitions for SessionOptions.Tools.
func Tools(first tools.Tool, rest ...tools.Tool) []tools.Tool {
	return append([]tools.Tool{first}, rest...)
}

// ToolsFromContext returns a copy of the effective tool IDs for a runner turn.
func ToolsFromContext(ctx context.Context) []tools.ToolID {
	return harness.ToolsFromContext(ctx)
}

// NewSystemPromptBuilder creates a builder for conversation system instructions.
func NewSystemPromptBuilder() SystemPromptBuilder { return harness.NewSystemPromptBuilder() }

// SystemPromptFromContext returns the resolved conversation system prompt from a runner context.
func SystemPromptFromContext(ctx context.Context) SystemPrompt {
	return harness.SystemPromptFromContext(ctx)
}

// SystemMessagesFromContext returns the ordered system messages preceding a runner turn.
func SystemMessagesFromContext(ctx context.Context) []SystemMessage {
	return harness.SystemMessagesFromContext(ctx)
}

// NewReadOnlySQLiteStore opens an existing database without initializing the schema.
func NewReadOnlySQLiteStore(path string) (ReadOnlySQLiteStore, error) {
	return sqlite.NewReadOnly(path)
}

// NewInMemoryStore creates a private, empty SQLite database in memory.
func NewInMemoryStore() (InMemoryStore, error) {
	return sqlite.NewInMemory()
}

// NewSQLiteStore opens or creates a SQLite database at path without migrating existing tables.
// Callers must ensure that only one writable harness uses the database at a time.
func NewSQLiteStore(path string) (SQLiteStore, error) {
	return sqlite.New(path)
}
