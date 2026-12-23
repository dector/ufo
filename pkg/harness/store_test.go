package ufo_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/dector/ufo/pkg/harness"
)

// TestHistoryKeepsSaveOrderAndSeparatesConversations checks that reading a conversation
// reconstructs just that conversation in save order, even when saves are interleaved.
func TestHistoryKeepsSaveOrderAndSeparatesConversations(t *testing.T) {
	ctx := context.Background()
	store := newMemoryStore(t)
	one, two := createStoredConversation(t, store).ThreadUID, createStoredConversation(t, store).ThreadUID
	first := ufo.CompletedTurn{Input: "z first", Steps: assistantSteps("first reply")}
	second := ufo.CompletedTurn{Input: "a second", Steps: assistantSteps("second reply")}
	other := ufo.CompletedTurn{Input: "other input", Steps: assistantSteps("other reply")}
	for _, save := range []struct {
		id   string
		turn ufo.CompletedTurn
	}{
		{one, first},
		{two, other},
		{one, second},
	} {
		if err := store.AppendTurn(ctx, save.id, save.turn); err != nil {
			t.Fatalf("AppendTurn(%q, %+v): %v", save.id, save.turn, err)
		}
	}

	for _, tc := range []struct {
		id   string
		want []ufo.CompletedTurn
	}{
		{one, []ufo.CompletedTurn{first, second}},
		{two, []ufo.CompletedTurn{other}},
		{"unknown", nil},
	} {
		t.Run(tc.id, func(t *testing.T) {
			got, err := store.History(ctx, tc.id)
			if err != nil {
				t.Fatalf("History(%q): %v", tc.id, err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("History(%q) has %d turns, want %d: %+v", tc.id, len(got), len(tc.want), got)
			}
			for i, want := range tc.want {
				turn := got[i]
				if turn.Input != want.Input || !reflect.DeepEqual(turn.Steps, want.Steps) {
					t.Errorf("History(%q)[%d] = %+v, want %+v", tc.id, i, turn, want)
				}
			}
		})
	}
}

// TestHistoryReturnsIndependentSnapshot checks that editing a returned turn cannot
// rewrite the conversation. History is a read operation, not a way to edit the store.
func TestHistoryReturnsIndependentSnapshot(t *testing.T) {
	ctx := context.Background()
	store := newMemoryStore(t)
	one := createStoredConversation(t, store).ThreadUID
	saved := ufo.CompletedTurn{Input: "original input", Steps: assistantSteps("original reply")}
	if err := store.AppendTurn(ctx, one, saved); err != nil {
		t.Fatalf("AppendTurn(): %v", err)
	}

	snapshot, err := store.History(ctx, one)
	if err != nil || len(snapshot) != 1 {
		t.Fatalf("History() = (%+v, %v), want one saved turn", snapshot, err)
	}
	snapshot[0] = ufo.HistoryTurn{Input: "edited input", Steps: assistantSteps("edited reply")}

	fresh, err := store.History(ctx, one)
	if err != nil || len(fresh) != 1 || fresh[0].Input != saved.Input || !reflect.DeepEqual(fresh[0].Steps, saved.Steps) {
		t.Fatalf("History() after editing the snapshot = (%+v, %v), want the original turn %+v", fresh, err, saved)
	}
}

func createStoredConversation(t *testing.T, store ufo.Store) ufo.ConversationIDs {
	t.Helper()
	id, err := store.CreateConversation(context.Background(), ufo.ConversationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return id
}
