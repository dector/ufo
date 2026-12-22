//go:build unix

package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadPaths(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.txt")
	text := "first line\r\nutf-8: café\n"
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	read := Read()
	t.Chdir(t.TempDir())

	for _, path := range []string{"fixture.txt", "./fixture.txt", path} {
		got, err := read.Run(t.Context(), readArgs(t, path))
		if err != nil || got != text {
			t.Errorf("Read(%q) = %q, %v; want %q", path, got, err, text)
		}
	}
}

func TestReadWholeFileOrError(t *testing.T) {
	read := Read()
	for _, tc := range []struct {
		name string
		text string
		err  string
	}{
		{name: "empty"},
		{name: "exact limit", text: strings.Repeat("a", 64*1024)},
		{name: "over limit", text: strings.Repeat("a", 64*1024+1), err: "exceeds the 64 KiB Read limit"},
		{name: "invalid UTF-8", text: "a\xff", err: "not valid UTF-8"},
		{name: "NUL", text: "a\x00", err: "contains NUL bytes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "fixture")
			if err := os.WriteFile(path, []byte(tc.text), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := read.Run(t.Context(), readArgs(t, path))
			if tc.err == "" {
				if err != nil || got != tc.text {
					t.Fatalf("got %d bytes, %v; want the original %d bytes", len(got), err, len(tc.text))
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.err) || got != "" {
				t.Fatalf("got %d bytes, %v; want no output and error containing %q", len(got), err, tc.err)
			}
		})
	}
}

func TestReadRejectsInvalidInput(t *testing.T) {
	read := Read()
	for _, args := range []string{`{`, `{}`, `{"path":null}`, `{"path":""}`, `{"path":1}`, `{"path":"file","start_line":1}`} {
		if got, err := read.Run(t.Context(), json.RawMessage(args)); err == nil || got != "" {
			t.Errorf("Run(%s) = %q, %v; want an argument error and no output", args, got, err)
		}
	}
	if got, err := read.Run(t.Context(), readArgs(t, t.TempDir())); err == nil || !strings.Contains(err.Error(), "regular file") || got != "" {
		t.Errorf("Read(directory) = %q, %v; want a regular-file error and no output", got, err)
	}
}

func readArgs(t *testing.T, path string) json.RawMessage {
	t.Helper()
	args, err := json.Marshal(map[string]string{"path": path})
	if err != nil {
		t.Fatal(err)
	}
	return args
}
