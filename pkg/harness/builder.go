package harness

import "errors"

type builder struct {
	store  Store
	runner Runner
}

func (b *builder) WithStore(store Store) HarnessBuilder {
	b.store = store
	return b
}

func (b *builder) WithRunner(runner Runner) HarnessBuilder {
	b.runner = runner
	return b
}

func (b *builder) Build() (Harness, error) {
	if b.store == nil {
		return nil, errors.New("ufo: builder requires a store")
	}
	if b.runner == nil {
		return nil, errors.New("ufo: builder requires a runner")
	}
	return &turnHarness{store: b.store, runner: b.runner, busy: make(map[string]struct{})}, nil
}
