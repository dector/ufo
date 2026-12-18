package ufo

import "ufo/pkg/harness"

type (
	Harness        = harness.Harness
	Session        = harness.Session
	SubmitResult   = harness.SubmitResult
	Turn           = harness.Turn
	HarnessBuilder = harness.HarnessBuilder
	Store          = harness.Store
	InMemoryStore  = harness.InMemoryStore
)

var ErrSessionBusy = harness.ErrSessionBusy
