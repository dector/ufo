// Package ufo provides a harness for running and storing model-backed conversations.
package ufo

import (
	"context"

	"github.com/dector/ufo/internal/workdir"
	"github.com/dector/ufo/pkg/ai"
	"github.com/dector/ufo/pkg/harness/internal/core"
	"github.com/dector/ufo/pkg/harness/sqlite"
	"github.com/dector/ufo/pkg/tools"
)

type (
	Harness               = core.Harness
	Session               = core.Session
	SessionOptions        = core.SessionOptions
	ConversationBuilder   = core.ConversationBuilder
	ConversationOptions   = core.ConversationOptions
	ConversationInfo      = core.ConversationInfo
	SystemPrompt          = core.SystemPrompt
	SystemPromptBuilder   = core.SystemPromptBuilder
	Model                 = core.Model
	HistoryStore          = core.HistoryStore
	ReadOnlySQLiteStore   = sqlite.ReadOnlyStore
	Conversation          = core.Conversation
	ConversationIDs       = core.ConversationIDs
	Thread                = core.Thread
	SystemMessage         = core.SystemMessage
	SubmitResult          = core.SubmitResult
	Turn                  = core.Turn
	ContextWindowTurn     = core.ContextWindowTurn
	ContextWindow         = core.ContextWindow
	TokenUsage            = ai.TokenUsage
	CancelableTurn        = core.CancelableTurn
	LiveTurn              = core.LiveTurn
	EventTurn             = core.EventTurn
	EventOptions          = core.EventOptions
	TurnEvent             = core.TurnEvent
	TurnStarted           = core.TurnStarted
	AssistantID           = core.AssistantID
	AssistantStarted      = core.AssistantStarted
	AssistantTextDelta    = core.AssistantTextDelta
	AssistantFinished     = core.AssistantFinished
	ToolStarted           = core.ToolStarted
	ToolFinished          = core.ToolFinished
	TurnCompleted         = core.TurnCompleted
	TurnFailed            = core.TurnFailed
	SavedPart             = core.SavedPart
	FinishedTool          = core.FinishedTool
	StoreProvider         = core.StoreProvider
	StoreArgs             = core.StoreArgs
	Runner                = core.Runner
	StreamingRunner       = core.StreamingRunner
	EventRunner           = core.EventRunner
	ProgressReporter      = core.ProgressReporter
	AssistantTextReporter = core.AssistantTextReporter
	RunResult             = core.RunResult
	CompletedTurn         = core.CompletedTurn
	HistoryTurn           = core.HistoryTurn
	HistoryTurnStatus     = core.HistoryTurnStatus
	TurnStep              = core.TurnStep
	AssistantStep         = core.AssistantStep
	ToolCall              = core.ToolCall
	ToolCallStatus        = core.ToolCallStatus
	ToolResultStep        = core.ToolResultStep
	Store                 = core.Store
	PartsStore            = core.PartsStore
	InMemoryStore         = sqlite.Store
	SQLiteStore           = sqlite.Store
)

type ConversationLookupStore = core.ConversationLookupStore

type ConversationAbandoner = core.ConversationAbandoner
type AbandonmentStore = core.AbandonmentStore

const (
	HistoryTurnCompleted = core.HistoryTurnCompleted
	HistoryTurnFailed    = core.HistoryTurnFailed
	HistoryTurnAbandoned = core.HistoryTurnAbandoned

	ToolCallSucceeded = core.ToolCallSucceeded
	ToolCallFailed    = core.ToolCallFailed
)

var (
	ErrConversationBusy     = core.ErrConversationBusy
	ErrTurnCanceled         = core.ErrTurnCanceled
	ErrReadOnly             = core.ErrReadOnly
	ErrHarnessClosed        = core.ErrHarnessClosed
	ErrLivePartsUnavailable = core.ErrLivePartsUnavailable
	ErrTurnEventsLagged     = core.ErrTurnEventsLagged

	ErrConversationNotFound          = core.ErrConversationNotFound
	ErrConversationLookupUnavailable = core.ErrConversationLookupUnavailable
	ErrAbandonmentUnavailable        = core.ErrAbandonmentUnavailable
)

// ModelFromContext returns the resolved conversation model from a runner context.
// It returns the zero Model if the context has no model settings.
func ModelFromContext(ctx context.Context) Model {
	return core.ModelFromContext(ctx)
}

// Tools collects one or more tool definitions for SessionOptions.Tools.
func Tools(first tools.Tool, rest ...tools.Tool) []tools.Tool {
	return append([]tools.Tool{first}, rest...)
}

// ToolsFromContext returns a copy of the effective tool IDs for a runner turn.
func ToolsFromContext(ctx context.Context) []tools.ToolID {
	return core.ToolsFromContext(ctx)
}

// WorkdirFromContext returns the effective working directory for a runner turn.
// An empty result means tools use their own defaults.
func WorkdirFromContext(ctx context.Context) string {
	return workdir.FromContext(ctx)
}

// NewSystemPromptBuilder creates a builder for conversation system instructions.
func NewSystemPromptBuilder() SystemPromptBuilder { return core.NewSystemPromptBuilder() }

// SystemPromptFromContext returns the resolved conversation system prompt from a runner context.
func SystemPromptFromContext(ctx context.Context) SystemPrompt {
	return core.SystemPromptFromContext(ctx)
}

// SystemMessagesFromContext returns the ordered system messages preceding a runner turn.
func SystemMessagesFromContext(ctx context.Context) []SystemMessage {
	return core.SystemMessagesFromContext(ctx)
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
