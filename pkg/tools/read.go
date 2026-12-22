package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"unicode/utf8"
)

const readMaxBytes = 64 * 1024

// Read returns the host file tool. It uses the process's OS permissions, not a sandbox.
func Read() Tool {
	return Tool{
		ID:          "ufo:read+host",
		Name:        "Read",
		Description: "Read an entire UTF-8 text file by absolute host path, up to 64 KiB.",
		InputSchema: InputSchema{Fields: []InputField{
			{Name: "path", Type: InputString, Description: "Absolute host file path", Required: true},
		}},
		run: runRead,
	}
}

func runRead(ctx context.Context, args json.RawMessage) (string, error) {
	var fields map[string]json.RawMessage
	var path string
	if err := json.Unmarshal(args, &fields); err != nil || len(fields) != 1 ||
		json.Unmarshal(fields["path"], &path) != nil || path == "" {
		return "", errors.New("Read expects only a non-empty string path")
	}
	if !filepath.IsAbs(path) {
		return "", errors.New("Read requires an absolute host path")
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
