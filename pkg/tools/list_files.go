package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// ListFiles returns the host directory listing tool. Relative paths start at
// the turn workdir, or the directory at tool creation if none is set. It is not sandboxed.
func ListFiles() Tool {
	workdir, workdirErr := os.Getwd()
	return Tool{
		ID:          ToolID{Namespace: "ufo", Name: "listfiles", Variant: "host", Major: 1},
		Name:        "ListFiles",
		Description: "List immediate directory entries, including hidden ones, as a sorted JSON array of names. Directories end with /. Omit path to list the working directory.",
		InputSchema: InputSchema{Fields: []InputField{
			{Name: "path", Type: InputString, Description: "Absolute host directory path or path relative to the working directory"},
		}},
		run: func(ctx context.Context, args json.RawMessage) (string, error) {
			dir, err := effectiveWorkdir(ctx, workdir, workdirErr)
			return runListFiles(ctx, args, dir, err)
		},
	}
}

func runListFiles(ctx context.Context, args json.RawMessage, workdir string, workdirErr error) (string, error) {
	path := "."
	if len(bytes.TrimSpace(args)) != 0 {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(args, &fields); err != nil || fields == nil {
			return "", errors.New("ListFiles expects an object with an optional non-empty string path")
		}
		if len(fields) != 0 {
			path = ""
			if len(fields) != 1 || json.Unmarshal(fields["path"], &path) != nil || path == "" {
				return "", errors.New("ListFiles expects an object with an optional non-empty string path")
			}
		}
	}
	if !filepath.IsAbs(path) {
		if workdirErr != nil {
			return "", errors.New("ListFiles could not determine the working directory; use an absolute path")
		}
		path = filepath.Join(workdir, path)
	}

	entries, err := os.ReadDir(path)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", ctxErr
	}
	if err != nil {
		return "", err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			name += "/"
		}
		names = append(names, name)
	}
	output, err := json.Marshal(names)
	return string(output), err
}
