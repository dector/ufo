package ufo

import (
	"errors"

	"ufo/pkg/harness"
)

// HarnessBuilder configures a harness and opens its store at build time.
type HarnessBuilder interface {
	// Store options replace any previously selected store option.
	WithStoreProvider(provider StoreProvider) HarnessBuilder
	// WithSQLiteStore selects a file-backed SQLite store.
	WithSQLiteStore(path string) HarnessBuilder
	// WithInMemoryStore selects a fresh private SQLite store for writable mode.
	WithInMemoryStore() HarnessBuilder
	WithRunner(runner Runner) HarnessBuilder
	// WithModelDefaults sets the default model settings for sessions. Empty fields leave the choice to the runner.
	WithModelDefaults(model Model) HarnessBuilder
	// WithAutoAbandonOnFind marks stale running turns when FindConversation
	// reopens an existing writable conversation. Use only after the previous writer has stopped.
	WithAutoAbandonOnFind() HarnessBuilder
	ReadOnly() HarnessBuilder
	Build() (Harness, error)
}

type builder struct {
	inner harness.HarnessBuilder
}

// NewBuilder creates a builder for a writable or read-only harness.
func NewBuilder() HarnessBuilder {
	return &builder{inner: harness.NewBuilder()}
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

func (b *builder) WithRunner(runner Runner) HarnessBuilder {
	b.inner.WithRunner(runner)
	return b
}

func (b *builder) WithModelDefaults(model Model) HarnessBuilder {
	b.inner.WithModelDefaults(model)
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

func (b *builder) Build() (Harness, error) { return b.inner.Build() }
