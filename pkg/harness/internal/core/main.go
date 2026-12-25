package core

import (
	"context"
	"encoding/json"
	"errors"
	"iter"

	"github.com/dector/ufo/pkg/ai"
	"github.com/dector/ufo/pkg/tools"
)

// ErrConversationBusy indicates that the conversation already has a turn in progress.
var ErrConversationBusy = errors.New("ufo: conversation busy")

// ErrConversationNotFound indicates that no conversation has the requested UID.
var ErrConversationNotFound = errors.New("ufo: conversation not found")

// ErrConversationLookupUnavailable indicates that the store does not support conversation lookup.
var ErrConversationLookupUnavailable = errors.New("ufo: store does not support conversation lookup")

// ErrAbandonmentUnavailable indicates that the store does not support marking turns as abandoned.
var ErrAbandonmentUnavailable = errors.New("ufo: store does not support marking turns as abandoned")

// ErrTurnCanceled is the outcome of an explicit turn cancellation.
var ErrTurnCanceled = errors.New("ufo: turn canceled")

// ErrLivePartsUnavailable is returned by PartsIter when the store cannot read saved parts.
var ErrLivePartsUnavailable = errors.New("ufo: store does not support live parts")

// ErrReadOnly is returned when an operation would write through a read-only harness.
var ErrReadOnly = errors.New("ufo: harness is read-only")

// ErrHarnessClosed indicates that the harness has started shutting down.
var ErrHarnessClosed = errors.New("ufo: harness is closed")

// Harness owns the store and runner shared by its sessions.
// Callers must ensure that only one writable harness uses a given store at a time.
// UFO does not enforce exclusive ownership, even across processes.
type Harness interface {
	// IsReadOnly reports the configured mode, not store health or writer ownership.
	IsReadOnly() bool
	// Session creates a session with fixed settings.
	Session(options SessionOptions) Session
	// Close stops new store operations, drains accepted turns and active store calls,
	// then runs provider cleanup. Canceling ctx only stops waiting for shutdown.
	Close(ctx context.Context) error
}

// ConversationAbandoner is an optional Harness capability for crash recovery.
type ConversationAbandoner interface {
	Harness
	// MarkAbandonedIfNeeded marks running turns in an existing conversation as
	// abandoned and returns the number changed. It never replays turns or
	// changes accepted turns. The caller must ensure the previous writer has stopped.
	// It returns ErrConversationBusy if a turn is active in this harness,
	// ErrReadOnly in read-only mode, or ErrAbandonmentUnavailable for unsupported stores.
	MarkAbandonedIfNeeded(ctx context.Context, conversationID string) (int64, error)
}

// Conversation is a handle to one conversation.
type Conversation interface {
	UID() string
	DefaultThread() Thread
}

// Thread is a path through a conversation's transcript tree.
type Thread interface {
	UID() string
	// History returns completed, failed, and abandoned turns along this thread's path.
	// Accepted and running turns are not included.
	History(ctx context.Context) ([]HistoryTurn, error)
	// SystemMessages returns the system messages along this thread's path, in order.
	SystemMessages(ctx context.Context) ([]SystemMessage, error)
	// SetSystemPrompt appends a replacement base prompt, including an empty one.
	// It returns ErrConversationBusy if a turn is in progress, or ErrReadOnly.
	SetSystemPrompt(ctx context.Context, prompt SystemPrompt) error
	// TrySubmit reserves the conversation and stores the input before accepting the turn.
	// It does not wait for the runner. The conversation stays busy through finalization.
	// If the same ID is already busy in this harness, TrySubmit rejects the input
	// without saving or queuing it. A read-only thread rejects with ErrReadOnly.
	// The context controls submission only. Accepted turns survive process exit
	// with a file-backed SQLite store, but are not automatically recovered.
	TrySubmit(ctx context.Context, text string) SubmitResult
}

// SubmitResult is the outcome of submitting a turn, not of running it.
type SubmitResult interface {
	// IsConversationBusy reports whether the input was rejected because a turn was already running.
	IsConversationBusy() bool
	// Turn returns the accepted turn or the submission error.
	// For a busy result, it returns ErrConversationBusy.
	Turn() (Turn, error)
	// LiveTurn returns the same accepted turn with access to saved parts.
	// Like Turn, it returns the submission error if the input was rejected.
	LiveTurn() (LiveTurn, error)
}

// Turn is a handle to an accepted turn.
type Turn interface {
	// UID identifies the stored turn and matches its UID in history.
	UID() string
	// Wait returns the saved reply or the turn's error.
	// Canceling the context stops waiting without canceling the turn.
	Wait(ctx context.Context) (string, error)
}

// ContextWindowTurn is an optional capability on turns returned by the writable harness.
type ContextWindowTurn interface {
	Turn
	// ContextWindow returns a snapshot, safe to read while the turn runs or after Wait.
	ContextWindow() ContextWindow
}

// ContextWindow holds the configured limit and last saved reply's token usage for this turn.
// This is not a prediction of the next request's size or a sum across model calls.
type ContextWindow struct {
	MaxTokens int // Zero means the limit is unknown.
	// Usage is nil before the first reply is saved, or if the latest saved reply has no counts.
	Usage *ai.TokenUsage
}

// CancelableTurn is an optional capability on turns returned by the writable harness.
type CancelableTurn interface {
	Turn
	// Cancel signals the runner without waiting for it to exit. If finalization
	// has already begun, Cancel does nothing. Repeated calls are safe.
	// The conversation remains busy until finalization finishes. Use Wait for the outcome.
	Cancel()
}

// LiveTurn adds iteration over the saved parts of an accepted turn.
type LiveTurn interface {
	Turn
	// PartsIter starts at the beginning, yields committed parts in transcript order,
	// and waits for more until the turn finishes. A read or turn error ends iteration.
	// Breaking or canceling stops only this iterator, not the turn.
	PartsIter(ctx context.Context) iter.Seq2[SavedPart, error]
}

// EventTurn is an optional LiveTurn capability for observing turn lifecycle events.
// A harness turn returned by LiveTurn supports this interface.
type EventTurn interface {
	LiveTurn
	// EventsIter subscribes when iteration starts. Canceling or breaking the
	// iteration does not cancel the turn. Use Wait for an outcome that may have
	// been published before subscribing.
	EventsIter(ctx context.Context, opts EventOptions) iter.Seq2[TurnEvent, error]
}

// EventOptions controls how a consumer attaches to a turn's live events.
type EventOptions struct {
	// ReplayUnfinished first yields starts for assistant work and tool calls
	// still in progress at subscription time, in their original start order.
	// It does not replay turn events, completed parts, or events across restarts.
	ReplayUnfinished bool
	// IncludeTextDeltas enables transient AssistantTextDelta events and assistant IDs.
	// Earlier deltas are not replayed, even with ReplayUnfinished.
	IncludeTextDeltas bool
}

// ErrTurnEventsLagged indicates that a consumer fell behind the live event stream.
var ErrTurnEventsLagged = errors.New("ufo: turn event consumer fell behind")

// TurnEvent is a live lifecycle notification. TurnFailed carries an execution
// error; iterator errors instead describe problems reading the stream.
type TurnEvent interface {
	turnEvent()
}

// AssistantID identifies a live assistant operation within one turn. Zero means
// no ID was requested or no start was reported. IDs are not saved.
type AssistantID uint64

type (
	TurnStarted      struct{}
	AssistantStarted struct{ AssistantID AssistantID }
	// AssistantTextDelta is a text preview, not a saved transcript step.
	AssistantTextDelta struct {
		AssistantID AssistantID
		Text        string
	}
	AssistantFinished struct {
		Step        AssistantStep
		AssistantID AssistantID
	}
	ToolStarted   struct{ Call ToolCall }
	ToolFinished  struct{ Tool FinishedTool }
	TurnCompleted struct{}
	TurnFailed    struct{ Err error }
)

func (TurnStarted) turnEvent()        {}
func (AssistantStarted) turnEvent()   {}
func (AssistantFinished) turnEvent()  {}
func (AssistantTextDelta) turnEvent() {}
func (ToolStarted) turnEvent()        {}
func (ToolFinished) turnEvent()       {}
func (TurnCompleted) turnEvent()      {}
func (TurnFailed) turnEvent()         {}

// SavedPart is an assistant message or a finished tool call. Exactly one is set.
type SavedPart struct {
	Position  int64          // Zero-based transcript step position; positions need not be consecutive.
	Assistant *AssistantStep // Text only; tool declarations alone are not streamed.
	Tool      *FinishedTool
}

// FinishedTool pairs a tool call with its saved success or failure result.
type FinishedTool struct {
	Call   ToolCall
	Result ToolResultStep
}

// StoreArgs describes the mode in which a provider must open its store.
type StoreArgs struct {
	ReadOnly bool
}

// StoreProvider opens a store at build time. It must honor ReadOnly, return a
// Store for writable mode, and clean up its own resources on error. On success,
// the builder takes ownership of the optional cleanup function.
type StoreProvider func(args StoreArgs) (store HistoryStore, cleanup func() error, err error)

// HarnessBuilder configures and builds a harness.
type HarnessBuilder interface {
	WithStoreProvider(provider StoreProvider) HarnessBuilder
	WithRunner(runner Runner) HarnessBuilder
	// WithAutoAbandonOnFind makes FindConversation mark stale running turns
	// when reopening an existing writable conversation. The caller must ensure
	// the previous writer has stopped. The option has no effect in read-only mode.
	WithAutoAbandonOnFind() HarnessBuilder
	// ReadOnly disables writes and recovery and does not require a runner.
	ReadOnly() HarnessBuilder
	// Build requires a Store and runner in writable mode, or just a HistoryStore in read-only mode.
	Build() (Harness, error)
}

// NewBuilder creates a builder with neither a runner nor a store configured.
func NewBuilder() HarnessBuilder {
	return &builder{}
}

// Runner produces replies. Calls for different conversations may run concurrently.
// The context retains submission values, but not its cancellation or deadline.
// Explicit turn cancellation cancels this context. Use ModelFromContext and
// SystemPromptFromContext to read the effective model and system prompt for a
// turn, including in streaming and event runners.
type Runner interface {
	// Run receives the current input separately from the thread's prior saved turns.
	Run(ctx context.Context, conversationID, input string, history []HistoryTurn) (RunResult, error)
}

// StreamingRunner is an optional Runner that can save steps before it finishes.
// A harness with a PartsStore uses RunStreaming in place of Run.
type StreamingRunner interface {
	Runner
	// RunStreaming saves steps synchronously and in transcript order. Save a tool
	// declaration before its result, and stop on a save error. Return the final
	// assistant reply instead of saving it; the harness commits it with completion.
	// Do not call save concurrently or after RunStreaming returns.
	RunStreaming(ctx context.Context, conversationID, input string, history []HistoryTurn, save func(TurnStep) error) (AssistantStep, error)
}

// EventRunner is an optional StreamingRunner that reports when work begins.
// A harness with a PartsStore prefers RunWithEvents over RunStreaming.
type EventRunner interface {
	StreamingRunner
	// RunWithEvents follows the same save contract as RunStreaming. Call save
	// and the reporter serially, and do not call either after returning.
	RunWithEvents(ctx context.Context, conversationID, input string, history []HistoryTurn,
		save func(TurnStep) error, progress ProgressReporter) (AssistantStep, error)
}

// ProgressReporter reports starts; the harness reports finishes after saving.
type ProgressReporter interface {
	// AssistantStarted starts one assistant operation. Save its step (or return
	// it as the final reply) before starting another assistant operation.
	AssistantStarted()
	// ToolStarted starts a tool invocation. Report it once, after saving its
	// declaration and before executing it. Use the same ID in the result.
	ToolStarted(call ToolCall)
}

// AssistantTextReporter is an optional capability on the ProgressReporter
// passed to EventRunner. Report nonempty text after AssistantStarted and before
// saving that operation's step or returning it as the final reply.
type AssistantTextReporter interface {
	AssistantTextDelta(text string)
}

// RunResult contains the steps of a turn in order. The last step must be an AssistantStep.
type RunResult struct {
	Steps []TurnStep
}

// CompletedTurn is a successful exchange to be saved together.
type CompletedTurn struct {
	Input string
	Steps []TurnStep
}

// HistoryStore reads thread transcripts without modifying the store.
type HistoryStore interface {
	// History returns completed, failed, and abandoned turns in transcript order.
	History(ctx context.Context, threadUID string) ([]HistoryTurn, error)
	SystemMessages(ctx context.Context, threadUID string) ([]SystemMessage, error)
}

// ConversationLookupStore is an optional capability for writable and read-only stores.
type ConversationLookupStore interface {
	// LookupConversation returns ErrConversationNotFound for an unknown conversation.
	LookupConversation(ctx context.Context, conversationUID string) (ConversationInfo, error)
}

// ConversationInfo contains the default thread and explicit overrides of a saved conversation.
type ConversationInfo struct {
	ThreadUID string
	Model     Model
	ToolIDs   []tools.ToolID // nil inherits the session; an empty selection disables tools.
	Workdir   string         // Absolute override; empty inherits the session.
}

// ConversationIDs identifies a new conversation and its initial thread.
type ConversationIDs struct {
	ConversationUID string
	ThreadUID       string
}

// AbandonmentStore is an optional Store capability for crash recovery.
type AbandonmentStore interface {
	ConversationLookupStore
	// MarkAbandonedIfNeeded changes only running turns for conversationID
	// to abandoned, preserving their saved parts, and returns the number changed.
	MarkAbandonedIfNeeded(ctx context.Context, conversationID string) (int64, error)
}

// Store records turn acceptance and outcomes. Implementations must support concurrent calls.
type Store interface {
	HistoryStore
	// CreateConversation saves the conversation, its options, and its default thread atomically.
	CreateConversation(ctx context.Context, options ConversationOptions) (ConversationIDs, error)
	// SetSystemPrompt appends a system message to the thread.
	SetSystemPrompt(ctx context.Context, threadUID string, prompt SystemPrompt) error
	// AcceptTurn records the input for an existing thread and allocates a stable turn UID.
	AcceptTurn(ctx context.Context, threadUID, input string) (uid string, err error)
	// StartTurn marks an accepted turn as running before execution.
	StartTurn(ctx context.Context, turnUID string) error
	// CompleteTurn appends the remaining steps and marks a running turn completed atomically.
	CompleteTurn(ctx context.Context, turnUID string, steps []TurnStep) error
	// FailTurn records why an accepted or running turn failed.
	FailTurn(ctx context.Context, turnUID, reason string) error
	// AppendTurn saves an already completed turn without running it.
	AppendTurn(ctx context.Context, threadUID string, turn CompletedTurn) error
}

// PartsStore is an optional Store that supports incremental transcript writes and reads.
type PartsStore interface {
	Store
	// AppendTurnStep commits one step at the next position of a running turn.
	AppendTurnStep(ctx context.Context, turnUID string, step TurnStep) error
	// ReadTurnParts reads a batch of committed parts strictly after afterPosition,
	// in ascending position order. Pass -1 to start at the beginning. An empty
	// batch means there are no more parts currently saved, not that the turn is done.
	ReadTurnParts(ctx context.Context, turnUID string, afterPosition int64) ([]SavedPart, error)
}

// ToolCallStatus is the outcome of a tool call. Its zero value is unspecified.
type ToolCallStatus string

const (
	ToolCallSucceeded ToolCallStatus = "succeeded"
	ToolCallFailed    ToolCallStatus = "failed"
)

// TurnStep is an assistant message or a tool result within a turn.
type TurnStep interface {
	turnStep()
}

// AssistantStep contains text, a batch of tool calls in call order, or both.
type AssistantStep struct {
	Text          string
	ToolCalls     []ToolCall
	ContextWindow ContextWindow // Limit and usage for this reply.
}

func (AssistantStep) turnStep() {}

// ToolCall describes a tool invocation. ID links it to its result within the turn.
type ToolCall struct {
	ID   string
	Name string
	// Arguments holds the raw JSON supplied by the runner, if available.
	// TODO: Add redaction, size limits, and retention controls for tool arguments and outputs before using real data.
	Arguments json.RawMessage
}

// ToolResultStep contains a tool outcome linked to a ToolCall by CallID.
type ToolResultStep struct {
	CallID  string
	Status  ToolCallStatus
	Summary string
	Output  []byte // Raw tool output, if supplied by the runner.
}

func (ToolResultStep) turnStep() {}

// HistoryTurnStatus is the outcome of a turn in the saved transcript.
type HistoryTurnStatus string

const (
	HistoryTurnCompleted HistoryTurnStatus = "completed"
	HistoryTurnFailed    HistoryTurnStatus = "failed"
	HistoryTurnAbandoned HistoryTurnStatus = "abandoned"
)

// HistoryTurn is a saved attempt, including any steps committed before it ended.
type HistoryTurn struct {
	UID   string
	Input string
	Steps []TurnStep
	// Status is set by SQLite. A zero value from a custom store is treated as completed by the harness.
	Status HistoryTurnStatus
	// Failure is the stored failure reason, if any. Cancellation also records a failure reason.
	Failure string
}
