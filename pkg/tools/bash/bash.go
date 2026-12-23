package bash

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/dector/ufo/internal/builtintool"
	"github.com/dector/ufo/internal/workdir"
	"github.com/dector/ufo/pkg/ai"
	"github.com/dector/ufo/pkg/tools"
)

const (
	bashTimeout     = 60 * time.Second
	bashOutputLimit = 64 * 1024
)

type shell struct {
	fallback workdir.Fallback
}

// New returns a non-interactive host shell tool. It starts in the turn
// workdir, or the directory at tool creation if none is set. It is not sandboxed.
func New() tools.Tool {
	return builtintool.Wrap(shell{fallback: workdir.CaptureFallback()})
}

func (shell) ID() tools.ToolID {
	return tools.ToolID{Namespace: builtintool.Namespace, Name: "bash", Variant: "host", Major: 1}
}

func (shell) Definition() ai.ToolDefinition {
	return ai.ToolDefinition{
		Name:        "Bash",
		Description: "Run a non-interactive Bash command in the working directory with a 60-second timeout. Returns the exit code and the last 64 KiB of combined stdout and stderr, with a truncation flag.",
		InputSchema: ai.InputSchema{Fields: []ai.InputField{
			{Name: "command", Type: ai.InputString, Required: true, Description: "Bash command to execute"},
		}},
	}
}

func (t shell) Run(ctx context.Context, args json.RawMessage) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	dir, err := t.fallback.Resolve(ctx)
	return runBash(ctx, args, dir, err)
}

func runBash(ctx context.Context, args json.RawMessage, workdir string, workdirErr error) (string, error) {
	var fields map[string]json.RawMessage
	var command string
	if json.Unmarshal(args, &fields) != nil || len(fields) != 1 ||
		json.Unmarshal(fields["command"], &command) != nil || strings.TrimSpace(command) == "" {
		return "", errors.New("Bash expects an object with a non-empty command string")
	}
	if workdirErr != nil {
		return "", fmt.Errorf("Bash could not determine the working directory: %w", workdirErr)
	}

	deadline, cancel := context.WithTimeout(ctx, bashTimeout)
	defer cancel()
	cmd := exec.CommandContext(deadline, "bash", "--noprofile", "--norc", "-c", command)
	cmd.Dir = workdir
	// Keep command lookup available without passing application credentials or Bash startup overrides.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	// Descendants may keep stdout or stderr open after Bash exits.
	cmd.WaitDelay = time.Second
	configureBashCancellation(cmd)
	var output bashOutputTail
	cmd.Stdout, cmd.Stderr = &output, &output
	err := cmd.Run()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", ctxErr
	}
	if cmd.ProcessState == nil {
		return "", fmt.Errorf("Bash could not start: %w", err)
	}
	timedOut := err != nil && errors.Is(deadline.Err(), context.DeadlineExceeded)
	var exitErr *exec.ExitError
	if err != nil && !timedOut && !errors.As(err, &exitErr) {
		return "", fmt.Errorf("Bash could not collect command output: %w", err)
	}

	result, err := json.Marshal(struct {
		Output    string `json:"output"`
		ExitCode  int    `json:"exit_code"`
		Truncated bool   `json:"truncated"`
		TimedOut  bool   `json:"timed_out,omitempty"`
	}{output.String(), cmd.ProcessState.ExitCode(), output.truncated, timedOut})
	return string(result), err
}

// bashOutputTail keeps a fixed-size ring after the initial buffer fills.
// os/exec serializes writes when stdout and stderr share the same writer.
type bashOutputTail struct {
	data      []byte
	next      int
	truncated bool
}

func (t *bashOutputTail) Write(p []byte) (int, error) {
	n := len(p)
	if n > bashOutputLimit-len(t.data) {
		t.truncated = true
	}
	if n >= bashOutputLimit {
		t.data = append(t.data[:0], p[n-bashOutputLimit:]...)
		t.next = 0
		return n, nil
	}
	if len(t.data) < bashOutputLimit {
		fill := min(n, bashOutputLimit-len(t.data))
		t.data = append(t.data, p[:fill]...)
		p = p[fill:]
	}
	if len(p) > 0 {
		copied := copy(t.data[t.next:], p)
		copy(t.data, p[copied:])
		t.next = (t.next + len(p)) % bashOutputLimit
	}
	return n, nil
}

func (t *bashOutputTail) String() string {
	return string(t.data[t.next:]) + string(t.data[:t.next])
}
