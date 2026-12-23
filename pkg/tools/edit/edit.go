package edit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/dector/ufo/internal/builtintool"
	"github.com/dector/ufo/internal/workdir"
	"github.com/dector/ufo/pkg/ai"
	"github.com/dector/ufo/pkg/tools"
	"github.com/dector/ufo/pkg/tools/internal/hostfile"
)

type editor struct {
	fallback workdir.Fallback
}

// New returns the host tool for replacing one exact text match or explicitly creating a file.
// Relative paths start at the turn workdir, or the directory at tool creation.
// It is not sandboxed.
func New() tools.Tool {
	return builtintool.Wrap(editor{fallback: workdir.CaptureFallback()})
}

func (editor) ID() tools.ToolID {
	return tools.ToolID{Namespace: builtintool.Namespace, Name: "edit", Variant: "host", Major: 1}
}

func (editor) Definition() ai.ToolDefinition {
	return ai.ToolDefinition{
		Name:        "Edit",
		Description: "Replace one exact text match in an existing file, or explicitly create a new file without overwriting. Relative paths start at the working directory.",
		InputSchema: ai.InputSchema{Fields: []ai.InputField{
			{Name: "path", Type: ai.InputString, Description: "Absolute host path or path relative to the working directory", Required: true},
			{Name: "mode", Type: ai.InputString, Description: "replace (default) or create (requires an existing parent directory)"},
			{Name: "old_text", Type: ai.InputString, Description: "In replace mode, non-empty text that must appear exactly once; omit in create mode"},
			{Name: "new_text", Type: ai.InputString, Description: "Replacement text in replace mode (empty to delete), or the full file contents in create mode", Required: true},
		}},
	}
}

func (t editor) Run(ctx context.Context, args json.RawMessage) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	dir, err := t.fallback.Resolve(ctx)
	return runEdit(ctx, args, dir, err)
}

func runEdit(ctx context.Context, args json.RawMessage, workdir string, workdirErr error) (string, error) {
	var fields map[string]json.RawMessage
	var path, newText *string
	if err := json.Unmarshal(args, &fields); err != nil ||
		json.Unmarshal(fields["path"], &path) != nil || path == nil || *path == "" ||
		json.Unmarshal(fields["new_text"], &newText) != nil || newText == nil {
		return "", errors.New("Edit expects a non-empty string path and a string new_text")
	}
	for key := range fields {
		switch key {
		case "path", "mode", "old_text", "new_text":
		default:
			return "", errors.New("Edit received an unknown argument: " + key)
		}
	}
	mode := "replace"
	if raw, ok := fields["mode"]; ok {
		var value *string
		if json.Unmarshal(raw, &value) != nil || value == nil || (*value != "replace" && *value != "create") {
			return "", errors.New(`Edit mode must be "replace" or "create"`)
		}
		mode = *value
	}
	var oldText *string
	if mode == "create" {
		if _, ok := fields["old_text"]; ok {
			return "", errors.New("Edit create mode requires omitting old_text")
		}
	} else if json.Unmarshal(fields["old_text"], &oldText) != nil || oldText == nil || *oldText == "" {
		return "", errors.New("Edit replace mode requires a non-empty string old_text")
	}
	name := *path
	if !filepath.IsAbs(name) {
		if workdirErr != nil {
			return "", errors.New("Edit could not determine the working directory; use an absolute path")
		}
		name = filepath.Join(workdir, name)
	}
	if mode == "create" {
		return createEditFile(ctx, name, *newText)
	}
	return replaceEditText(ctx, name, *oldText, *newText)
}

func createEditFile(ctx context.Context, name, text string) (string, error) {
	temp, err := stageEditFile(name, 0600, []byte(text))
	if err != nil {
		return "", err
	}
	defer os.Remove(temp)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// Publishing with a link, unlike rename, cannot replace an existing path.
	if err := os.Link(temp, name); err != nil {
		return "", err
	}
	return "Created file", nil
}

func replaceEditText(ctx context.Context, name, oldText, newText string) (string, error) {
	info, err := os.Lstat(name)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("Edit requires a regular file, not a symlink or special file")
	}
	file, err := hostfile.Open(name)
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
	old := []byte(oldText)
	start := bytes.Index(data, old)
	if start < 0 {
		return "", errors.New("old_text not found")
	}
	// Start one byte later so overlapping matches are also ambiguous.
	if bytes.Contains(data[start+1:], old) {
		return "", errors.New("old_text has multiple matches")
	}

	temp, err := stageEditFile(name, info.Mode().Perm(), data[:start], []byte(newText), data[start+len(old):])
	if err != nil {
		return "", err
	}
	defer os.Remove(temp)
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
	if err := os.Rename(temp, name); err != nil {
		return "", err
	}
	return "Replaced one exact match", nil
}

func stageEditFile(name string, mode os.FileMode, parts ...[]byte) (string, error) {
	temp, err := os.CreateTemp(filepath.Dir(name), ".ufo-edit-*")
	if err != nil {
		return "", err
	}
	keep := false
	defer func() {
		if !keep {
			temp.Close()
			os.Remove(temp.Name())
		}
	}()
	for _, part := range parts {
		if _, err := temp.Write(part); err != nil {
			return "", err
		}
	}
	if err := temp.Chmod(mode); err != nil {
		return "", err
	}
	if err := temp.Close(); err != nil {
		return "", err
	}
	keep = true
	return temp.Name(), nil
}
