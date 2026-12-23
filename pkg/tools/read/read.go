package read

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"unicode/utf8"

	"github.com/dector/ufo/internal/builtintool"
	"github.com/dector/ufo/internal/workdir"
	"github.com/dector/ufo/pkg/ai"
	"github.com/dector/ufo/pkg/tools"
	"github.com/dector/ufo/pkg/tools/internal/hostfile"
)

const readMaxBytes = 64 * 1024

type reader struct {
	fallback workdir.Fallback
}

// New returns the host file tool. Relative paths start at the turn workdir,
// or the directory at tool creation if none is set. It is not sandboxed.
func New() tools.Tool {
	return builtintool.Wrap(reader{fallback: workdir.CaptureFallback()})
}

func (reader) ID() tools.ToolID {
	return tools.ToolID{Namespace: builtintool.Namespace, Name: "read", Variant: "host", Major: 1, Minor: 1}
}

func (reader) Definition() ai.ToolDefinition {
	return ai.ToolDefinition{
		Name:        "Read",
		Description: "Read an entire UTF-8 text file or an inclusive line range, up to 64 KiB of output. Relative paths start at the working directory.",
		InputSchema: ai.InputSchema{Fields: []ai.InputField{
			{Name: "path", Type: ai.InputString, Description: "Absolute host path or path relative to the working directory", Required: true},
			{Name: "start_line", Type: ai.InputInteger, Description: "First line to return (1-based, inclusive); requires end_line"},
			{Name: "end_line", Type: ai.InputInteger, Description: "Last line to return (inclusive, clamped to EOF); requires start_line"},
		}},
	}
}

func (t reader) Run(ctx context.Context, args json.RawMessage) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	dir, err := t.fallback.Resolve(ctx)
	return runRead(ctx, args, dir, err)
}

func runRead(ctx context.Context, args json.RawMessage, workdir string, workdirErr error) (string, error) {
	var fields map[string]json.RawMessage
	var path string
	if err := json.Unmarshal(args, &fields); err != nil ||
		json.Unmarshal(fields["path"], &path) != nil || path == "" {
		return "", errors.New("Read requires a non-empty string path")
	}
	var start, end int64
	if len(fields) != 1 {
		if len(fields) != 3 || json.Unmarshal(fields["start_line"], &start) != nil ||
			json.Unmarshal(fields["end_line"], &end) != nil || start < 1 || end < start {
			return "", errors.New("Read accepts only path and an optional pair of integers: 1 <= start_line <= end_line")
		}
	}
	if !filepath.IsAbs(path) {
		if workdirErr != nil {
			return "", errors.New("Read could not determine the working directory; use an absolute path")
		}
		path = filepath.Join(workdir, path)
	}

	file, err := hostfile.Open(path)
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
	var data []byte
	if start == 0 {
		data, err = io.ReadAll(io.LimitReader(file, readMaxBytes+1))
	} else {
		data, err = readLineRange(ctx, file, start, end)
	}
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

func readLineRange(ctx context.Context, file io.Reader, start, end int64) ([]byte, error) {
	r := bufio.NewReader(file)
	var data []byte
	for line := int64(1); ; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// Read fragments so even a skipped line can be arbitrarily long.
		fragment, err := r.ReadSlice('\n')
		if err != nil && err != bufio.ErrBufferFull && err != io.EOF {
			return nil, err
		}
		if line >= start {
			if len(fragment) > readMaxBytes-len(data) {
				return nil, errors.New("line range exceeds the 64 KiB Read limit; try a smaller range")
			}
			data = append(data, fragment...)
		}
		if err == io.EOF {
			if len(data) == 0 {
				return nil, errors.New("start_line is past the end of the file")
			}
			return data, nil
		}
		if err == nil {
			if line == end {
				return data, nil
			}
			line++
		}
	}
}
