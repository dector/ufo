package ufo_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/dector/ufo/pkg/harness"
)

func TestConversationWorkdirSurvivesReopening(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	t.Chdir(root)
	db := filepath.Join(root, "conversations.db")
	runner := runnerFunc(func(ctx context.Context, _, _ string) (string, error) {
		return ufo.WorkdirFromContext(ctx), nil
	})
	open := func() ufo.Harness {
		t.Helper()
		h, err := ufo.NewBuilder().WithSQLiteStore(db).WithRunner(runner).Build()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = h.Close(context.Background()) })
		return h
	}
	check := func(t *testing.T, conversation ufo.Conversation, want string) {
		t.Helper()
		turn := acceptedTurn(t, conversation.DefaultThread().TrySubmit(ctx, "report workdir"))
		expectReply(t, turn, want)
	}
	create := func(builder ufo.ConversationBuilder, want string) string {
		t.Helper()
		conversation, err := builder.Build(ctx)
		if err != nil {
			t.Fatal(err)
		}
		check(t, conversation, want)
		return conversation.UID()
	}

	h := open()
	builder := h.Session(ufo.SessionOptions{Workdir: "projects"}).ConversationBuilder()
	elsewhere := t.TempDir()
	t.Chdir(elsewhere)
	projectRoot := filepath.Join(root, "projects")
	project := filepath.Join(projectRoot, "my-app")
	inherited := create(builder.WithWorkdir(""), projectRoot)
	overridden := create(builder.WithWorkdir("my-app"), project)
	noDefault := h.Session(ufo.SessionOptions{}).ConversationBuilder()
	create(noDefault.WithWorkdir("local"), filepath.Join(elsewhere, "local"))
	create(noDefault, "")
	if err := h.Close(ctx); err != nil {
		t.Fatal(err)
	}

	h = open()
	reopenedUnder := h.Session(ufo.SessionOptions{Workdir: elsewhere})
	for _, tc := range []struct{ name, uid, want string }{
		{"inherits the new session", inherited, elsewhere},
		{"keeps the saved override", overridden, project},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conversation, err := reopenedUnder.FindConversation(ctx, tc.uid)
			if err != nil {
				t.Fatal(err)
			}
			check(t, conversation, tc.want)
		})
	}
}
