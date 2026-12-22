package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestListFilesPaths(t *testing.T) {
	dir := t.TempDir()
	subdir := filepath.Join(dir, "sub")
	if err := os.Mkdir(subdir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "empty"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(dir, "z.txt"), filepath.Join(dir, ".hidden"), filepath.Join(subdir, "inside.txt")} {
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	list := ListFiles()
	t.Chdir(t.TempDir())

	absoluteArgs, err := json.Marshal(map[string]string{"path": subdir})
	if err != nil {
		t.Fatal(err)
	}
	const rootListing = `[".hidden","empty/","sub/","z.txt"]`
	for _, tt := range []struct {
		name string
		args string
		want string
	}{
		{"no arguments", "", rootListing},
		{"empty object", `{}`, rootListing},
		{"relative path", `{"path":"sub"}`, `["inside.txt"]`},
		{"absolute path", string(absoluteArgs), `["inside.txt"]`},
		{"empty directory", `{"path":"empty"}`, `[]`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := list.Run(t.Context(), json.RawMessage(tt.args))
			if err != nil || got != tt.want {
				t.Fatalf("ListFiles(%s) = %q, %v; want %q", tt.args, got, err, tt.want)
			}
		})
	}
}

func TestListFilesRejectsInvalidInput(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("file.txt", nil, 0600); err != nil {
		t.Fatal(err)
	}
	list := ListFiles()
	for _, args := range []string{
		`{`, `null`, `{"path":null}`, `{"path":""}`, `{"path":1}`,
		`{"path":".","recursive":true}`, `{"path":"missing"}`, `{"path":"file.txt"}`,
	} {
		if got, err := list.Run(t.Context(), json.RawMessage(args)); err == nil || got != "" {
			t.Errorf("ListFiles(%s) = %q, %v; want an error and no output", args, got, err)
		}
	}
}
