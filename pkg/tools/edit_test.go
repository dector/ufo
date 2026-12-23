//go:build unix

package tools

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dector/ufo/internal/workdir"
)

func TestEditReplacesOneExactMatch(t *testing.T) {
	for _, tc := range []struct {
		name, before, old, replacement, want string
	}{
		{"multiline", "café\r\nfirst\r\nsecond\r\nlast", "first\r\nsecond", "changed\r\nnew", "café\r\nchanged\r\nnew\r\nlast"},
		{"delete", "remove me\nkeep me\n", "remove me\n", "", "keep me\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := editFixture(t, t.TempDir(), tc.before)
			_, err := Edit().Run(t.Context(), editArgs(t, path, tc.old, tc.replacement))
			if err != nil {
				t.Fatalf("Edit: %v", err)
			}
			assertEditContents(t, path, tc.want)
		})
	}
}

func TestEditRejectsNonUniqueMatches(t *testing.T) {
	for _, tc := range []struct {
		name, before, old, wantError string
	}{
		{"no exact match", "timeout = 5\n", "timeout=5", "not found"},
		{"multiple matches", "timeout = 5\ntimeout = 5\n", "timeout = 5", "multiple"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := editFixture(t, t.TempDir(), tc.before)
			_, err := Edit().Run(t.Context(), editArgs(t, path, tc.old, "timeout = 10"))
			assertEditContents(t, path, tc.before)
			if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("Edit error = %v; want an error containing %q", err, tc.wantError)
			}
		})
	}
}

func TestEditDoesNotCreateMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.txt")
	_, err := Edit().Run(t.Context(), editArgs(t, path, "before", "after"))
	if _, statErr := os.Stat(path); !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("Stat after Edit = %v; want a missing file", statErr)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Edit error = %v; want a missing-file error", err)
	}
}

func TestEditUsesEffectiveWorkdir(t *testing.T) {
	fallback := t.TempDir()
	override := t.TempDir()
	fallbackFile := editFixture(t, fallback, "before")
	overrideFile := editFixture(t, override, "before")
	t.Chdir(fallback)
	edit := Edit()
	t.Chdir(t.TempDir())

	args := editArgs(t, "fixture.txt", "before", "after")
	ctx := workdir.WithContext(t.Context(), override)
	if _, err := edit.Run(ctx, args); err != nil {
		t.Fatalf("Edit with turn workdir: %v", err)
	}
	assertEditContents(t, overrideFile, "after")
	assertEditContents(t, fallbackFile, "before")
	if _, err := edit.Run(t.Context(), args); err != nil {
		t.Fatalf("Edit with fallback workdir: %v", err)
	}
	assertEditContents(t, fallbackFile, "after")
}

func editFixture(t *testing.T, dir, text string) string {
	t.Helper()
	path := filepath.Join(dir, "fixture.txt")
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertEditContents(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("file contents = %q; want %q", got, want)
	}
}

func editArgs(t *testing.T, path, old, replacement string) json.RawMessage {
	t.Helper()
	args, err := json.Marshal(map[string]string{"path": path, "old_text": old, "new_text": replacement})
	if err != nil {
		t.Fatal(err)
	}
	return args
}
