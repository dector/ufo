package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"
)

const readMaxBytes = 64 * 1024

// Read returns the host file tool. Relative paths start at the turn workdir,
// or the directory at tool creation if none is set. It is not sandboxed.
func Read() Tool {
	workdir, workdirErr := os.Getwd()
	return Tool{
		ID:          ToolID{Namespace: "ufo", Name: "read", Variant: "host", Major: 1},
		Name:        "Read",
		Description: "Read an entire UTF-8 text file, up to 64 KiB. Relative paths start at the working directory.",
		InputSchema: InputSchema{Fields: []InputField{
			{Name: "path", Type: InputString, Description: "Absolute host path or path relative to the working directory", Required: true},
		}},
		run: func(ctx context.Context, args json.RawMessage) (string, error) {
			dir, err := effectiveWorkdir(ctx, workdir, workdirErr)
			return runRead(ctx, args, dir, err)
		},
	}
}

func runRead(ctx context.Context, args json.RawMessage, workdir string, workdirErr error) (string, error) {
	var fields map[string]json.RawMessage
	var path string
	if err := json.Unmarshal(args, &fields); err != nil || len(fields) != 1 ||
		json.Unmarshal(fields["path"], &path) != nil || path == "" {
		return "", errors.New("Read expects only a non-empty string path")
	}
	if !filepath.IsAbs(path) {
		if workdirErr != nil {
			return "", errors.New("Read could not determine the working directory; use an absolute path")
		}
		path = filepath.Join(workdir, path)
	}

	file, err := openHostFile(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("Read requires a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(file, readMaxBytes+1))
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err != nil {
		return "", err
	}
	if len(data) > readMaxBytes {
		return "", errors.New("file exceeds the 64 KiB Read limit")
	}
	if !utf8.Valid(data) {
		return "", errors.New("file is not valid UTF-8")
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return "", errors.New("file contains NUL bytes")
	}
	return string(data), nil
}
