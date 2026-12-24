package ufo

import (
	"errors"

	"github.com/dector/ufo/internal/utils"
	"github.com/dector/ufo/pkg/ai"
	"github.com/dector/ufo/pkg/harness/internal/core"
	"github.com/dector/ufo/pkg/harness/internal/engine"
	"github.com/dector/ufo/pkg/harness/internal/toolregistry"
)

// HarnessBuilder configures a harness and opens its store at build time.
type HarnessBuilder interface {
	// Store options replace any previously selected store option.
	WithStoreProvider(provider StoreProvider) HarnessBuilder
	// WithSQLiteStore selects a file-backed SQLite store.
	WithSQLiteStore(path string) HarnessBuilder
	// WithInMemoryStore selects a fresh private SQLite store for writable mode.
	WithInMemoryStore() HarnessBuilder
	// WithModelBackend configures the default runner. Do not combine it with a custom runner.
	WithModelBackend(backend ai.Backend) HarnessBuilder
	// WithToolRegistry sets the tools available to the default runner.
	// Sessions and conversations still select which tools to offer.
	// Build rejects nil tools, invalid or duplicate IDs, and custom tools in the ufo namespace.
	WithToolRegistry(registry ToolRegistry) HarnessBuilder
	// WithMaxToolCallsPerTurn limits individual tool calls across a turn in the default runner.
	// Zero (the default) means no limit. If a batch would exceed a positive limit,
	// the runner rejects the whole batch. Build rejects negative limits before opening the store.
	WithMaxToolCallsPerTurn(max int) HarnessBuilder
	// WithRunner configures a custom runner instead of a model backend.
	WithRunner(runner Runner) HarnessBuilder
	// WithAutoAbandonOnFind marks stale running turns when FindConversation
	// reopens an existing writable conversation. Use only after the previous writer has stopped.
	WithAutoAbandonOnFind() HarnessBuilder
	ReadOnly() HarnessBuilder
	Build() (Harness, error)
	// MustBuild calls Build and panics if it returns an error.
	MustBuild() Harness
}

type builder struct {
	inner               core.HarnessBuilder
	runner              Runner
	backend             ai.Backend
	registry            ToolRegistry
	maxToolCallsPerTurn int
}

// NewBuilder creates a builder for a writable or read-only core.
func NewBuilder() HarnessBuilder {
	return &builder{inner: core.NewBuilder()}
}

func (b *builder) WithStoreProvider(provider StoreProvider) HarnessBuilder {
	b.inner.WithStoreProvider(provider)
	return b
}

func (b *builder) WithSQLiteStore(path string) HarnessBuilder {
	return b.WithStoreProvider(func(args StoreArgs) (HistoryStore, func() error, error) {
		if path == ":memory:" {
			return nil, nil, errors.New("use WithInMemoryStore for a private SQLite store")
		}
		if args.ReadOnly {
			store, err := NewReadOnlySQLiteStore(path)
			return storeWithCleanup(store, err)
		}
		store, err := NewSQLiteStore(path)
		return storeWithCleanup(store, err)
	})
}

func (b *builder) WithInMemoryStore() HarnessBuilder {
	return b.WithStoreProvider(func(args StoreArgs) (HistoryStore, func() error, error) {
		if args.ReadOnly {
			return nil, nil, errors.New("a fresh in-memory store requires writable mode")
		}
		store, err := NewInMemoryStore()
		return storeWithCleanup(store, err)
	})
}

func storeWithCleanup(store ReadOnlySQLiteStore, err error) (HistoryStore, func() error, error) {
	if err != nil {
		return nil, nil, err
	}
	return store, store.Close, nil
}

func (b *builder) WithModelBackend(backend ai.Backend) HarnessBuilder {
	b.backend = backend
	return b
}

func (b *builder) WithToolRegistry(registry ToolRegistry) HarnessBuilder {
	b.registry = registry
	return b
}

func (b *builder) WithMaxToolCallsPerTurn(max int) HarnessBuilder {
	b.maxToolCallsPerTurn = max
	return b
}

func (b *builder) WithRunner(runner Runner) HarnessBuilder {
	b.runner = runner
	return b
}

func (b *builder) WithAutoAbandonOnFind() HarnessBuilder {
	b.inner.WithAutoAbandonOnFind()
	return b
}

func (b *builder) ReadOnly() HarnessBuilder {
	b.inner.ReadOnly()
	return b
}

func (b *builder) Build() (Harness, error) {
	if b.maxToolCallsPerTurn < 0 {
		return nil, errors.New("ufo: max tool calls per turn must be non-negative")
	}
	runner := b.runner
	if b.backend != nil {
		if runner != nil {
			return nil, errors.New("ufo: builder cannot use both a model backend and a custom runner")
		}
		registry, err := toolregistry.New(b.registry.entries)
		if err != nil {
			return nil, err
		}
		runner = engine.New(b.backend, registry, b.maxToolCallsPerTurn)
	}
	return b.inner.WithRunner(runner).Build()
}

func (b *builder) MustBuild() Harness {
	return utils.Must(b.Build())
}
