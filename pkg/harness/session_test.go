package ufo_test

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/dector/ufo/pkg/harness"
	"github.com/dector/ufo/pkg/tools"
	"github.com/dector/ufo/pkg/tools/read"
)

func TestConversationSystemPromptSurvivesReopening(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "conversations.db")
	runner := runnerFunc(func(ctx context.Context, _, _ string) (string, error) {
		return ufo.SystemPromptFromContext(ctx).Text(), nil
	})
	open := func() ufo.Harness {
		t.Helper()
		h, err := ufo.NewBuilder().WithSQLiteStore(path).WithRunner(runner).Build()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = h.Close(context.Background()) })
		return h
	}
	prompt := ufo.NewSystemPromptBuilder()
	h := open()
	session := h.Session(ufo.SessionOptions{SystemPrompt: prompt.WithBase("session default").Build()})
	builder := session.ConversationBuilder()
	cases := []struct {
		name    string
		builder ufo.ConversationBuilder
		want    string
	}{
		{"override", builder.WithSystemPrompt(prompt.WithBase("custom\n\ninstructions").Build()), "custom\n\ninstructions"},
		{"clear", builder.WithSystemPrompt(prompt.WithBase("").Build()), ""},
		{"inherit", builder, "session default"},
		{"no default", h.Session(ufo.SessionOptions{}).ConversationBuilder(), ""},
	}
	ids := make(map[string]string, len(cases))
	for _, tc := range cases {
		conversation, err := tc.builder.Build(ctx)
		if err != nil {
			t.Fatalf("build %s: %v", tc.name, err)
		}
		ids[tc.name] = conversation.UID()
		t.Run("create/"+tc.name, func(t *testing.T) {
			expectReply(t, acceptedTurn(t, conversation.DefaultThread().TrySubmit(ctx, "first turn")), tc.want)
		})
	}
	if err := h.Close(ctx); err != nil {
		t.Fatal(err)
	}
	session = open().Session(ufo.SessionOptions{SystemPrompt: prompt.WithBase("different default").Build()})
	for _, tc := range cases {
		t.Run("reopen/"+tc.name, func(t *testing.T) {
			conversation, err := session.FindConversation(ctx, ids[tc.name])
			if err != nil {
				t.Fatal(err)
			}
			expectReply(t, acceptedTurn(t, conversation.DefaultThread().TrySubmit(ctx, "after reopen")), tc.want)
		})
	}
}

func TestThreadPromptEditsApplyAfterActiveTurn(t *testing.T) {
	ctx := t.Context()
	started := make(chan struct{})
	gate := newGate(t)
	runner := runnerFunc(func(ctx context.Context, _, input string) (string, error) {
		if input == "first" {
			close(started)
			gate.Wait()
		}
		messages := ufo.SystemMessagesFromContext(ctx)
		if len(messages) == 0 || messages[len(messages)-1].Prompt != ufo.SystemPromptFromContext(ctx) {
			t.Errorf("inconsistent runner prompt context: %+v", messages)
		}
		return ufo.SystemPromptFromContext(ctx).Text(), nil
	})
	path := filepath.Join(t.TempDir(), "chat.db")
	h, err := ufo.NewBuilder().WithSQLiteStore(path).WithRunner(runner).Build()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close(context.Background()) })
	defer gate.Release()
	prompt := ufo.NewSystemPromptBuilder()
	conversation, err := h.Session(ufo.SessionOptions{}).ConversationBuilder().
		WithSystemPrompt(prompt.WithBase("initial").Build()).Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	thread := conversation.DefaultThread()
	first := acceptedTurn(t, thread.TrySubmit(ctx, "first"))
	<-started
	edited := prompt.WithBase("edited").Build()
	if err := thread.SetSystemPrompt(ctx, edited); !errors.Is(err, ufo.ErrConversationBusy) {
		t.Fatalf("edit during turn = %v, want ErrConversationBusy", err)
	}
	gate.Release()
	expectReply(t, first, "initial")
	if err := thread.SetSystemPrompt(ctx, edited); err != nil {
		t.Fatal(err)
	}
	expectReply(t, acceptedTurn(t, thread.TrySubmit(ctx, "second")), "edited")
	if err := thread.SetSystemPrompt(ctx, ufo.SystemPrompt{}); err != nil {
		t.Fatal(err)
	}
	expectReply(t, acceptedTurn(t, thread.TrySubmit(ctx, "third")), "")
	if err := h.Close(ctx); err != nil {
		t.Fatal(err)
	}

	reader, err := ufo.NewBuilder().WithSQLiteStore(path).ReadOnly().Build()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.Close(context.Background()) })
	reopened, err := reader.Session(ufo.SessionOptions{}).FindConversation(ctx, conversation.UID())
	if err != nil {
		t.Fatal(err)
	}
	readThread := reopened.DefaultThread()
	if readThread.UID() != thread.UID() {
		t.Fatalf("reopened thread UID = %q, want %q", readThread.UID(), thread.UID())
	}
	messages, err := readThread.SystemMessages(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var prompts []string
	for _, message := range messages {
		prompts = append(prompts, message.Prompt.Text())
	}
	if !reflect.DeepEqual(prompts, []string{"initial", "edited", ""}) {
		t.Fatalf("saved prompts = %q, want initial, edited, empty", prompts)
	}
	if messages[0].ParentUID != "" || messages[1].ParentUID == "" || messages[2].ParentUID == "" {
		t.Fatalf("unexpected system message parents: %+v", messages)
	}
	if err := readThread.SetSystemPrompt(ctx, edited); !errors.Is(err, ufo.ErrReadOnly) {
		t.Fatalf("read-only edit = %v, want ErrReadOnly", err)
	}
}

func TestSessionModelSettings(t *testing.T) {
	ctx := context.Background()
	defaults := ufo.Model{Provider: "default-provider", ID: "default-model", Effort: "low"}
	want := map[string]ufo.Model{
		"created conversation":                {Provider: defaults.Provider, ID: defaults.ID, Effort: "high"},
		"reopen with same session model":      {Provider: defaults.Provider, ID: defaults.ID, Effort: "high"},
		"reopen with different session model": {Provider: "other-provider", ID: "other-model", Effort: "high"},
	}
	runner := runnerFunc(func(ctx context.Context, _, input string) (string, error) {
		if got := ufo.ModelFromContext(ctx); got != want[input] {
			t.Errorf("model for %q = %+v, want %+v", input, got, want[input])
		}
		return input, nil
	})
	h, err := ufo.NewBuilder().WithInMemoryStore().WithRunner(runner).Build()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close(ctx) })

	conversation, err := h.Session(ufo.SessionOptions{Model: defaults}).ConversationBuilder().
		WithModel(ufo.Model{Effort: "high"}).Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id := conversation.UID()
	for _, tc := range []struct {
		input string
		model ufo.Model
	}{
		{"reopen with same session model", defaults},
		{"reopen with different session model", ufo.Model{Provider: "other-provider", ID: "other-model"}},
	} {
		session := h.Session(ufo.SessionOptions{Model: tc.model})
		found, err := session.FindConversation(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		expectReply(t, acceptedTurn(t, found.DefaultThread().TrySubmit(ctx, tc.input)), tc.input)
	}
	expectReply(t, acceptedTurn(t, conversation.DefaultThread().TrySubmit(ctx, "created conversation")), "created conversation")
	history, err := conversation.DefaultThread().History(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 3 || history[0].Input != "reopen with same session model" || history[1].Input != "reopen with different session model" || history[2].Input != "created conversation" {
		t.Fatalf("shared history = %+v, want all three inputs in order", history)
	}
}

func TestConversationToolSelectionSurvivesReopening(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "conversations.db")
	read := read.New()
	received := make(chan []tools.ToolID, 1)
	runner := runnerFunc(func(ctx context.Context, _, input string) (string, error) {
		received <- ufo.ToolsFromContext(ctx)
		return input, nil
	})
	open := func() ufo.Harness {
		t.Helper()
		h, err := ufo.NewBuilder().WithSQLiteStore(path).WithRunner(runner).Build()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = h.Close(context.Background()) })
		return h
	}
	h := open()
	builder := h.Session(ufo.SessionOptions{Tools: ufo.Tools(read)}).ConversationBuilder()
	create := func(builder ufo.ConversationBuilder) string {
		t.Helper()
		conversation, err := builder.Build(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return conversation.UID()
	}
	inherited := create(builder)
	selected := create(builder.WithTools(read))
	disabled := create(builder.WithNoTools())
	if err := h.Close(ctx); err != nil {
		t.Fatal(err)
	}

	h = open()
	withRead := h.Session(ufo.SessionOptions{Tools: ufo.Tools(read)})
	withoutRead := h.Session(ufo.SessionOptions{})
	for _, tc := range []struct {
		name    string
		id      string
		session ufo.Session
		want    []tools.ToolID
	}{
		{"inherits Read", inherited, withRead, []tools.ToolID{read.ID()}},
		{"inherits no tools", inherited, withoutRead, nil},
		{"keeps explicit Read", selected, withoutRead, []tools.ToolID{read.ID()}},
		{"keeps opt-out", disabled, withRead, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conversation, err := tc.session.FindConversation(ctx, tc.id)
			if err != nil {
				t.Fatal(err)
			}
			turn := acceptedTurn(t, conversation.DefaultThread().TrySubmit(ctx, tc.name))
			expectReply(t, turn, tc.name)
			if got := <-received; !slices.Equal(got, tc.want) {
				t.Fatalf("runner tools = %v, want %v", got, tc.want)
			}
		})
	}
}
