package tools_test

import (
	"encoding/json"
	"testing"

	"github.com/dector/ufo/pkg/tools"
)

func TestToolIDJSON(t *testing.T) {
	for _, tc := range []struct {
		input     string
		canonical string
		want      tools.ToolID
	}{
		{`"ufo:read+host"`, `"ufo:read+host/v1.0"`, tools.ToolID{Namespace: "ufo", Name: "read", Variant: "host", Major: 1}},
		{`"ufo:read+host/v1.0"`, `"ufo:read+host/v1.0"`, tools.ToolID{Namespace: "ufo", Name: "read", Variant: "host", Major: 1}},
		{`"example:workspace/v2.3"`, `"example:workspace/v2.3"`, tools.ToolID{Namespace: "example", Name: "workspace", Major: 2, Minor: 3}},
	} {
		t.Run(tc.input, func(t *testing.T) {
			var id tools.ToolID
			if err := json.Unmarshal([]byte(tc.input), &id); err != nil || id != tc.want {
				t.Fatalf("decoded ID = %+v, %v; want %+v", id, err, tc.want)
			}
			encoded, err := json.Marshal(id)
			if err != nil || string(encoded) != tc.canonical {
				t.Fatalf("encoded ID = %s, %v; want %s", encoded, err, tc.canonical)
			}
		})
	}
}

func TestToolIDRejectsInvalidJSONStrings(t *testing.T) {
	for _, input := range []string{`"read"`, `"ufo:read+"`, `"ufo:read/v1"`, `"ufo:read/v0.1"`, `"ufo:read/v1.-1"`} {
		var id tools.ToolID
		if err := json.Unmarshal([]byte(input), &id); err == nil {
			t.Errorf("decoding %s succeeded; want an invalid ID error", input)
		}
	}
}
