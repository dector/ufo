package harness

import (
	"context"
	"encoding/json"
	"errors"
)

// ErrSessionBusy indicates that the session already has a turn in progress.
var ErrSessionBusy = errors.New("ufo: session busy")

// Harness provides handles to conversations by ID.
type Harness interface {
	// Session returns a handle for id without reading or writing session data.
	Session(id string) Session
}

// Session is a handle to one conversation.
type Session interface {
	// TrySubmit reserves the session and starts a turn without waiting for it to finish.
	// The session stays busy until the turn finishes, including saving a successful reply.
	// If the same ID is already busy in this harness, TrySubmit rejects the input
	// without saving or queuing it.
	// The context controls submission only. An accepted turn may be lost if the
	// process exits before the turn is saved.
	TrySubmit(ctx context.Context, text string) SubmitResult
}

// SubmitResult is the outcome of submitting a turn, not of running it.
type SubmitResult interface {
	// IsSessionBusy reports whether the input was rejected because a turn was already running.
	IsSessionBusy() bool
	// Turn returns the accepted turn or the submission error.
	// For a busy result, it returns ErrSessionBusy.
	Turn() (Turn, error)
}

// Turn is a handle to an accepted turn.
type Turn interface {
	// Wait returns the saved reply or the turn's error.
	// Canceling the context stops waiting without canceling the turn.
	Wait(ctx context.Context) (string, error)
}

// HarnessBuilder configures and builds a harness.
type HarnessBuilder interface {
	WithStore(store Store) HarnessBuilder
	WithRunner(runner Runner) HarnessBuilder
	Build() (Harness, error)
}

// NewBuilder creates a builder with neither a runner nor a store configured.
func NewBuilder() HarnessBuilder {
	return &builder{}
}

// Runner produces replies. Calls for different sessions may run concurrently.
// The context retains submission values, but not its cancellation or deadline.
type Runner interface {
	// Run receives the current input separately from the session's prior saved turns.
	Run(ctx context.Context, sessionID, input string, history []HistoryTurn) (RunResult, error)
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

// Store reads and saves completed turns. Implementations must support concurrent calls.
type Store interface {
	AppendTurn(ctx context.Context, sessionID string, turn CompletedTurn) error
	// History returns a snapshot of the session's saved turns in the order they were stored.
	// A session with no saved turns returns an empty history without an error.
	History(ctx context.Context, sessionID string) ([]HistoryTurn, error)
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
	Text      string
	ToolCalls []ToolCall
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

// HistoryTurn is a saved exchange returned when reading session history.
type HistoryTurn struct {
	Input string
	Steps []TurnStep
}

// InMemoryStore is the contract for an in-memory store.
type InMemoryStore interface {
	Store
}

// NewInMemoryStore creates an empty store that is lost when the process exits.
func NewInMemoryStore() InMemoryStore {
	return &memoryStore{turns: make(map[string][]CompletedTurn)}
}
