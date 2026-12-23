package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// Edit returns the host tool for replacing one exact text match in an existing file.
// Relative paths start at the turn workdir, or the directory at tool creation.
// It is not sandboxed.
func Edit() Tool {
	workdir, workdirErr := os.Getwd()
	return Tool{
		ID:          "ufo:edit+host",
		Name:        "Edit",
		Description: "Replace one exact text match in an existing file. Relative paths start at the working directory.",
		InputSchema: InputSchema{Fields: []InputField{
			{Name: "path", Type: InputString, Description: "Absolute host path or path relative to the working directory", Required: true},
			{Name: "old_text", Type: InputString, Description: "Non-empty text that must appear exactly once", Required: true},
			{Name: "new_text", Type: InputString, Description: "Replacement text; use an empty string to delete the match", Required: true},
		}},
		run: func(ctx context.Context, args json.RawMessage) (string, error) {
			dir, err := effectiveWorkdir(ctx, workdir, workdirErr)
			return runEdit(ctx, args, dir, err)
		},
	}
}

func runEdit(ctx context.Context, args json.RawMessage, workdir string, workdirErr error) (string, error) {
	var fields map[string]json.RawMessage
	var path, oldText, newText *string
	if err := json.Unmarshal(args, &fields); err != nil || len(fields) != 3 ||
		json.Unmarshal(fields["path"], &path) != nil || path == nil || *path == "" ||
		json.Unmarshal(fields["old_text"], &oldText) != nil || oldText == nil || *oldText == "" ||
		json.Unmarshal(fields["new_text"], &newText) != nil || newText == nil {
		return "", errors.New("Edit expects non-empty string path and old_text, and a string new_text")
	}
	name := *path
	if !filepath.IsAbs(name) {
		if workdirErr != nil {
			return "", errors.New("Edit could not determine the working directory; use an absolute path")
		}
		name = filepath.Join(workdir, name)
	}

	info, err := os.Lstat(name)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("Edit requires a regular file, not a symlink or special file")
	}
	file, err := openHostFile(name)
	if err != nil {
		return "", err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return "", err
	}
	if !os.SameFile(info, opened) {
		return "", errors.New("file changed during Edit")
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return "", err
	}
	old := []byte(*oldText)
	start := bytes.Index(data, old)
	if start < 0 {
		return "", errors.New("old_text not found")
	}
	// Start one byte later so overlapping matches are also ambiguous.
	if bytes.Contains(data[start+1:], old) {
		return "", errors.New("old_text has multiple matches")
	}

	temp, err := os.CreateTemp(filepath.Dir(name), ".ufo-edit-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	for _, part := range [][]byte{data[:start], []byte(*newText), data[start+len(old):]} {
		if _, err := temp.Write(part); err != nil {
			return "", err
		}
	}
	if err := temp.Chmod(info.Mode().Perm()); err != nil {
		return "", err
	}
	if err := temp.Close(); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	current, err := os.Lstat(name)
	if err != nil {
		return "", err
	}
	if !os.SameFile(info, current) || info.Size() != current.Size() || !info.ModTime().Equal(current.ModTime()) {
		return "", errors.New("file changed during Edit")
	}
	if err := os.Rename(temp.Name(), name); err != nil {
		return "", err
	}
	return "Replaced one exact match", nil
}
