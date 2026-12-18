package harness

// Store is the storage contract for a harness. It has no methods yet.
type Store interface{}

// InMemoryStore is the contract for an in-memory store.
type InMemoryStore interface {
	Store
}
