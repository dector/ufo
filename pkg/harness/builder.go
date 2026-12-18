package harness

// HarnessBuilder configures and builds a harness.
type HarnessBuilder interface {
	WithStore(store Store) HarnessBuilder
	Build() (Harness, error)
}
