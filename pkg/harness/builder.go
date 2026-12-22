package harness

import (
	"errors"
	"fmt"
)

type builder struct {
	provider            StoreProvider
	runner              Runner
	readOnly            bool
	autoInterruptOnFind bool
}

func (b *builder) WithStoreProvider(provider StoreProvider) HarnessBuilder {
	b.provider = provider
	return b
}

func (b *builder) WithRunner(runner Runner) HarnessBuilder {
	b.runner = runner
	return b
}

func (b *builder) WithAutoInterruptOnFind() HarnessBuilder {
	b.autoInterruptOnFind = true
	return b
}

func (b *builder) ReadOnly() HarnessBuilder {
	b.readOnly = true
	return b
}

func (b *builder) Build() (Harness, error) {
	if b.provider == nil {
		return nil, errors.New("ufo: builder requires a store provider")
	}
	if !b.readOnly && b.runner == nil {
		return nil, errors.New("ufo: builder requires a runner")
	}
	store, cleanup, err := b.provider(StoreArgs{ReadOnly: b.readOnly})
	if err != nil {
		return nil, fmt.Errorf("ufo: open harness store: %w", err)
	}
	if store == nil {
		return nil, rejectStore(cleanup, errors.New("ufo: store provider returned no store"))
	}
	if b.readOnly {
		return &readOnlyHarness{store: store, lifecycle: lifecycle{cleanup: cleanup}}, nil
	}
	writable, ok := store.(Store)
	if !ok {
		return nil, rejectStore(cleanup, errors.New("ufo: writable harness requires a writable store"))
	}
	if _, ok := writable.(InterruptionStore); b.autoInterruptOnFind && !ok {
		return nil, rejectStore(cleanup, ErrInterruptionUnavailable)
	}
	return &turnHarness{
		store: writable, runner: b.runner, autoInterruptOnFind: b.autoInterruptOnFind,
		busy: make(map[string]struct{}), lifecycle: lifecycle{cleanup: cleanup},
	}, nil
}

func rejectStore(cleanup func() error, err error) error {
	if cleanup != nil {
		if cleanupErr := cleanup(); cleanupErr != nil {
			return errors.Join(err, fmt.Errorf("ufo: close rejected harness store: %w", cleanupErr))
		}
	}
	return err
}
