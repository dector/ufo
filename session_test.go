package ufo_test

import (
	"context"
	"testing"

	"ufo"
)

func TestSessionModelSettings(t *testing.T) {
	ctx := context.Background()
	defaults := ufo.Model{Provider: "default-provider", ID: "default-model", Effort: "low"}
	want := map[string]ufo.Model{
		"default session": defaults,
		"effort override": {Provider: defaults.Provider, ID: defaults.ID, Effort: "high"},
		"model override":  {Provider: "other-provider", ID: "other-model", Effort: defaults.Effort},
		"direct create":   defaults,
		"direct find":     defaults,
	}
	runner := runnerFunc(func(ctx context.Context, _, input string) (string, error) {
		if got := ufo.ModelFromContext(ctx); got != want[input] {
			t.Errorf("model for %q = %+v, want %+v", input, got, want[input])
		}
		return input, nil
	})
	h, err := ufo.NewBuilder().WithInMemoryStore().WithRunner(runner).WithModelDefaults(defaults).Build()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close(ctx) })

	conversation := newConversation(t, h)
	id := conversation.UID()
	for _, tc := range []struct {
		input string
		model ufo.Model
	}{
		{"effort override", ufo.Model{Effort: "high"}},
		{"model override", ufo.Model{Provider: "other-provider", ID: "other-model"}},
	} {
		session := h.Session(ufo.SessionOptions{Model: tc.model})
		found, err := session.FindConversation(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		expectReply(t, acceptedTurn(t, found.TrySubmit(ctx, tc.input)), tc.input)
	}
	expectReply(t, acceptedTurn(t, conversation.TrySubmit(ctx, "default session")), "default session")
	history, err := h.History(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 3 || history[0].Input != "effort override" || history[1].Input != "model override" || history[2].Input != "default session" {
		t.Fatalf("shared history = %+v, want all three inputs in order", history)
	}

	// The deprecated shortcuts still work and use the harness defaults.
	legacy, err := h.Conversation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	expectReply(t, acceptedTurn(t, legacy.TrySubmit(ctx, "direct create")), "direct create")
	legacy, err = h.FindConversation(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	expectReply(t, acceptedTurn(t, legacy.TrySubmit(ctx, "direct find")), "direct find")
}
