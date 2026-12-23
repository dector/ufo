package tools_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/dector/ufo/internal/workdir"
	"github.com/dector/ufo/pkg/tools"
	"github.com/dector/ufo/pkg/tools/bash"
	"github.com/dector/ufo/pkg/tools/listfiles"
	"github.com/dector/ufo/pkg/tools/read"
)

func TestBuiltInToolsUseTurnWorkdir(t *testing.T) {
	fallback := t.TempDir()
	override := t.TempDir()
	t.Chdir(fallback)
	for dir, content := range map[string]string{fallback: "original", override: "configured"} {
		if err := os.WriteFile(filepath.Join(dir, "fixture.txt"), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(override, "extra.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		tool     tools.Tool
		args     string
		fallback string
		override string
	}{
		{read.New(), `{"path":"fixture.txt"}`, "original", "configured"},
		{listfiles.New(), `{}`, `["fixture.txt"]`, `["extra.txt","fixture.txt"]`},
		{bash.New(), `{"command":"printf '%s' \"$(<fixture.txt)\""}`, `{"output":"original","exit_code":0,"truncated":false}`, `{"output":"configured","exit_code":0,"truncated":false}`},
	} {
		name := tc.tool.Definition().Name
		t.Run(name, func(t *testing.T) {
			if name == "Bash" {
				if _, err := exec.LookPath("bash"); err != nil {
					t.Skip("Bash is not on PATH")
				}
			}
			for _, setting := range []struct{ dir, want string }{{override, tc.override}, {"", tc.fallback}} {
				ctx := workdir.WithContext(t.Context(), setting.dir)
				got, err := tc.tool.Run(ctx, json.RawMessage(tc.args))
				if err != nil || got != setting.want {
					t.Errorf("%s with workdir %q = %q, %v; want %q", name, setting.dir, got, err, setting.want)
				}
			}
		})
	}
}
