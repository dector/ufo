//go:build unix

package read

import (
	"encoding/json"
	"fmt"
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
	read := New()
	t.Chdir(t.TempDir())

	for _, path := range []string{"fixture.txt", "./fixture.txt", path} {
		got, err := read.Run(t.Context(), readArgs(t, path))
		if err != nil || got != text {
			t.Errorf("Read(%q) = %q, %v; want %q", path, got, err, text)
		}
	}
}

func TestReadWholeFileOrError(t *testing.T) {
	read := New()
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

func TestReadLineRange(t *testing.T) {
	read := New()
	for _, tc := range []struct {
		name       string
		text, want string
		start, end int64
		err        string
	}{
		{name: "inclusive", text: "skip\r\ncafé\r\n\nlast", start: 2, end: 3, want: "café\r\n\n"},
		{name: "clamp at EOF", text: "skip\nlast", start: 2, end: 1<<63 - 1, want: "last"},
		{name: "no phantom line", text: "only\n", start: 2, end: 2, err: "past the end"},
		{name: "empty file", start: 1, end: 1, err: "past the end"},
		{name: "skip oversized line", text: strings.Repeat("a", readMaxBytes+1) + "\nwant\n", start: 2, end: 2, want: "want\n"},
		{name: "exact limit", text: strings.Repeat("a", readMaxBytes-1) + "\nextra", start: 1, end: 1, want: strings.Repeat("a", readMaxBytes-1) + "\n"},
		{name: "over limit", text: strings.Repeat("a", readMaxBytes-1) + "\n\n", start: 1, end: 2, err: "exceeds the 64 KiB Read limit"},
		{name: "invalid UTF-8", text: "skip\n\xff", start: 2, end: 2, err: "not valid UTF-8"},
		{name: "NUL", text: "skip\n\x00", start: 2, end: 2, err: "contains NUL bytes"},
		{name: "validate selected lines only", text: "\xff\nwant\n\x00", start: 2, end: 2, want: "want\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "fixture")
			if err := os.WriteFile(path, []byte(tc.text), 0600); err != nil {
				t.Fatal(err)
			}
			args := fmt.Appendf(nil, `{"path":%s,"start_line":%d,"end_line":%d}`, readPathJSON(t, path), tc.start, tc.end)
			got, err := read.Run(t.Context(), args)
			if tc.err == "" {
				if err != nil || got != tc.want {
					t.Fatalf("got %d bytes, %v; want exact %d bytes", len(got), err, len(tc.want))
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.err) || got != "" {
				t.Fatalf("got %d bytes, %v; want no output and error containing %q", len(got), err, tc.err)
			}
		})
	}
}

func TestReadRejectsInvalidInput(t *testing.T) {
	read := New()
	for _, args := range []string{
		`{`, `{}`, `{"path":null}`, `{"path":""}`, `{"path":1}`,
		`{"path":"file","start_line":1}`, `{"path":"file","end_line":1}`,
		`{"path":"file","start_line":null,"end_line":1}`,
		`{"path":"file","start_line":1,"end_line":null}`,
		`{"path":"file","start_line":"1","end_line":2}`,
		`{"path":"file","start_line":1,"end_line":1.5}`,
		`{"path":"file","start_line":0,"end_line":1}`,
		`{"path":"file","start_line":2,"end_line":1}`,
		`{"path":"file","start_line":1,"end_line":9223372036854775808}`,
		`{"path":"file","start_line":1,"end_line":2,"extra":true}`,
	} {
		got, err := read.Run(t.Context(), json.RawMessage(args))
		if err == nil || !(strings.HasPrefix(err.Error(), "Read requires a non-empty string path") ||
			strings.HasPrefix(err.Error(), "Read accepts only path and an optional pair of integers")) || got != "" {
			t.Errorf("Run(%s) = %q, %v; want an argument error and no output", args, got, err)
		}
	}
	if got, err := read.Run(t.Context(), readArgs(t, t.TempDir())); err == nil || !strings.Contains(err.Error(), "regular file") || got != "" {
		t.Errorf("Read(directory) = %q, %v; want a regular-file error and no output", got, err)
	}
}

func readArgs(t *testing.T, path string) json.RawMessage {
	t.Helper()
	return fmt.Appendf(nil, `{"path":%s}`, readPathJSON(t, path))
}

func readPathJSON(t *testing.T, path string) []byte {
	t.Helper()
	data, err := json.Marshal(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
