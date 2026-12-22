package ufo_test

import (
	"context"
	"testing"

	"ufo"
)

// TestHistoryKeepsSaveOrderAndSeparatesSessions checks that reading a session
// reconstructs just that conversation in save order, even when saves are interleaved.
func TestHistoryKeepsSaveOrderAndSeparatesSessions(t *testing.T) {
	ctx := context.Background()
	store := ufo.NewInMemoryStore()
	first := ufo.CompletedTurn{Input: "z first", Reply: "first reply"}
	second := ufo.CompletedTurn{Input: "a second", Reply: "second reply"}
	other := ufo.CompletedTurn{Input: "other input", Reply: "other reply"}
	for _, save := range []struct {
		id   string
		turn ufo.CompletedTurn
	}{
		{"one", first},
		{"two", other},
		{"one", second},
	} {
		if err := store.AppendTurn(ctx, save.id, save.turn); err != nil {
			t.Fatalf("AppendTurn(%q, %+v): %v", save.id, save.turn, err)
		}
	}

	for _, tc := range []struct {
		id   string
		want []ufo.CompletedTurn
	}{
		{"one", []ufo.CompletedTurn{first, second}},
		{"two", []ufo.CompletedTurn{other}},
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
				if turn.Input != want.Input || turn.Reply != want.Reply {
					t.Errorf("History(%q)[%d] = %+v, want %+v", tc.id, i, turn, want)
				}
				// Tool capture isn't supported yet, so history must not report tool calls.
				if len(turn.ToolCalls) != 0 {
					t.Errorf("History(%q)[%d] has unexpected tool calls: %+v", tc.id, i, turn.ToolCalls)
				}
			}
		})
	}
}

// TestHistoryReturnsIndependentSnapshot checks that editing a returned turn cannot
// rewrite the conversation. History is a read operation, not a way to edit the store.
func TestHistoryReturnsIndependentSnapshot(t *testing.T) {
	ctx := context.Background()
	store := ufo.NewInMemoryStore()
	saved := ufo.CompletedTurn{Input: "original input", Reply: "original reply"}
	if err := store.AppendTurn(ctx, "one", saved); err != nil {
		t.Fatalf("AppendTurn(): %v", err)
	}

	snapshot, err := store.History(ctx, "one")
	if err != nil || len(snapshot) != 1 {
		t.Fatalf("History() = (%+v, %v), want one saved turn", snapshot, err)
	}
	snapshot[0] = ufo.HistoryTurn{Input: "edited input", Reply: "edited reply"}

	fresh, err := store.History(ctx, "one")
	if err != nil || len(fresh) != 1 || fresh[0].Input != saved.Input || fresh[0].Reply != saved.Reply {
		t.Fatalf("History() after editing the snapshot = (%+v, %v), want the original turn %+v", fresh, err, saved)
	}
}
