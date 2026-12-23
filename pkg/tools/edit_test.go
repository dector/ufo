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

func TestEditCreateWritesNewFile(t *testing.T) {
	for _, tc := range []struct{ name, text string }{
		{"text", "café\r\nno trailing newline"},
		{"empty", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			ctx := workdir.WithContext(t.Context(), dir)
			if _, err := Edit().Run(ctx, createEditArgs(t, "new.txt", tc.text)); err != nil {
				t.Fatalf("Edit create: %v", err)
			}
			assertEditContents(t, filepath.Join(dir, "new.txt"), tc.text)
		})
	}
}

func TestEditCreateDoesNotOverwrite(t *testing.T) {
	dir := t.TempDir()
	path := editFixture(t, dir, "original")
	link := filepath.Join(dir, "dangling-link")
	target := filepath.Join(dir, "missing.txt")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	edit := Edit()
	for _, dest := range []string{path, link} {
		if _, err := edit.Run(t.Context(), createEditArgs(t, dest, "replacement")); !errors.Is(err, fs.ErrExist) {
			t.Errorf("Edit create %q = %v; want an already-exists error", dest, err)
		}
	}
	assertEditContents(t, path, "original")
	if got, err := os.Readlink(link); err != nil || got != target {
		t.Errorf("Readlink after Edit = %q, %v; want %q", got, err, target)
	}
	if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Lstat of symlink target after Edit = %v; want a missing file", err)
	}
}

func TestEditCreateRequiresExistingParent(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "missing")
	args := createEditArgs(t, filepath.Join(parent, "new.txt"), "contents")
	if _, err := Edit().Run(t.Context(), args); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Edit create = %v; want a missing-parent error", err)
	}
	if _, err := os.Lstat(parent); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Lstat of parent after Edit = %v; want a missing directory", err)
	}
}

func TestEditRejectsInvalidCreateArguments(t *testing.T) {
	dir := t.TempDir()
	ctx := workdir.WithContext(t.Context(), dir)
	edit := Edit()
	for _, args := range []string{
		`{"path":"new.txt","mode":"create","old_text":"","new_text":"contents"}`,
		`{"path":"new.txt","mode":"create","old_text":null,"new_text":"contents"}`,
		`{"path":"new.txt","mode":"create"}`,
		`{"path":"new.txt","mode":"create","new_text":null}`,
		`{"path":"new.txt","mode":"upsert","new_text":"contents"}`,
		`{"path":"new.txt","mode":null,"new_text":"contents"}`,
	} {
		if _, err := edit.Run(ctx, json.RawMessage(args)); err == nil {
			t.Errorf("Edit(%s) succeeded; want an argument error", args)
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, "new.txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Lstat after invalid calls = %v; want a missing file", err)
	}
}

func createEditArgs(t *testing.T, path, text string) json.RawMessage {
	t.Helper()
	args, err := json.Marshal(map[string]string{"path": path, "mode": "create", "new_text": text})
	if err != nil {
		t.Fatal(err)
	}
	return args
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
