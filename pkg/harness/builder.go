package harness

import "errors"

type builder struct {
	store    HistoryStore
	runner   Runner
	readOnly bool
}

func (b *builder) WithStore(store HistoryStore) HarnessBuilder {
	b.store = store
	return b
}

func (b *builder) WithRunner(runner Runner) HarnessBuilder {
	b.runner = runner
	return b
}

func (b *builder) ReadOnly() HarnessBuilder {
	b.readOnly = true
	return b
}

func (b *builder) Build() (Harness, error) {
	if b.store == nil {
		return nil, errors.New("ufo: builder requires a store")
	}
	if b.readOnly {
		return readOnlyHarness{store: b.store}, nil
	}
	store, ok := b.store.(Store)
	if !ok {
		return nil, errors.New("ufo: writable harness requires a writable store")
	}
	if b.runner == nil {
		return nil, errors.New("ufo: builder requires a runner")
	}
	return &turnHarness{store: store, runner: b.runner, busy: make(map[string]struct{})}, nil
}
