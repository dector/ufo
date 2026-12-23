package sqlite

import (
	"slices"
	"testing"

	"github.com/dector/ufo/internal/uid"
	"github.com/dector/ufo/pkg/harness/internal/core"
)

func TestThreadHistoryFollowsParentLinks(t *testing.T) {
	ctx := t.Context()
	store, err := NewInMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	prompt := core.NewSystemPromptBuilder()
	ids, err := store.CreateConversation(ctx, core.ConversationOptions{SystemPrompt: prompt.WithBase("root").Build()})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AppendTurn(ctx, ids.ThreadUID, core.CompletedTurn{Input: "shared"}); err != nil {
		t.Fatal(err)
	}

	// No public fork API yet. Start a second thread at the default thread's head.
	fork, err := uid.New()
	if err != nil {
		t.Fatal(err)
	}
	db := store.(*sqliteStore).db
	if _, err := db.ExecContext(ctx, `
		INSERT INTO threads(uid, conversation_uid, head_entry_uid, is_default)
		SELECT ?, conversation_uid, head_entry_uid, 0 FROM threads WHERE uid = ?`, fork, ids.ThreadUID); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct{ thread, input string }{
		{ids.ThreadUID, "default only"}, {fork, "fork only"},
	} {
		if err := store.SetSystemPrompt(ctx, tc.thread, prompt.WithBase(tc.input).Build()); err != nil {
			t.Fatal(err)
		}
		if err := store.AppendTurn(ctx, tc.thread, core.CompletedTurn{Input: tc.input}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ thread, input string }{
		{ids.ThreadUID, "default only"}, {fork, "fork only"},
	} {
		history, err := store.History(ctx, tc.thread)
		if err != nil {
			t.Fatal(err)
		}
		var inputs []string
		for _, turn := range history {
			inputs = append(inputs, turn.Input)
		}
		if !slices.Equal(inputs, []string{"shared", tc.input}) {
			t.Errorf("thread %q: inputs %v, want shared then %q", tc.thread, inputs, tc.input)
		}
		messages, err := store.SystemMessages(ctx, tc.thread)
		if err != nil {
			t.Fatal(err)
		}
		if len(messages) != 2 || messages[0].Prompt.Text() != "root" || messages[1].Prompt.Text() != tc.input {
			t.Errorf("thread %q: messages %+v, want root then %q", tc.thread, messages, tc.input)
		}
	}
}
