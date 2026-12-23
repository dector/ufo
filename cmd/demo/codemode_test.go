package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestDemoCodeModePrintEscapesAndDrainsOutput(t *testing.T) {
	tool, err := newDemoCodeMode()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(t.Context(), codeModeTurnKey{}, &codeModeOutput{})
	index, err := tool.Run(ctx, json.RawMessage(`{"describe":"$"}`))
	if err != nil || !strings.Contains(index, "$.print") || strings.Contains(index, "$.log") {
		t.Fatalf("demo API index = %q, %v", index, err)
	}
	status, err := tool.Run(ctx, json.RawMessage(`{"code":"$.print('start' + String.fromCharCode(27) + '[2J' + String.fromCharCode(10) + 'next' + String.fromCharCode(8238));"}`))
	if err != nil || status != "JavaScript completed." {
		t.Fatalf("execution = %q, %v; want only completion status", status, err)
	}
	var out bytes.Buffer
	showCodeModeOutput(ctx, &out) // The describe call must not consume the print batch.
	if out.Len() != 0 {
		t.Fatalf("describe output = %q; want empty", out.String())
	}
	showCodeModeOutput(ctx, &out)
	showCodeModeOutput(ctx, &out) // Repeated drains must not duplicate output.
	if want := `  [CodeMode] start\x1b[2J\nnext\u202e` + "\n"; out.String() != want {
		t.Fatalf("local display = %q; want %q", out.String(), want)
	}
}
