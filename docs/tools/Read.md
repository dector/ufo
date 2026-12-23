# Read

`Read` returns the full contents or an inclusive line range of a regular UTF-8 text file. Its internal ID is `ufo:read+host/v1.1`; the model calls it `Read`. Existing v1.0 selections can use v1.1.

## Try it in the demo

On Unix, configure the [real demo](../arch.html#quickstart), then run these commands from the repository root:

```sh
fixture=$(mktemp ./read-demo.XXXXXX)
printf 'Read smoke test: blue lantern\n' > "$fixture"
printf 'Ask the demo to read: %s\n' "$fixture"
go run ./cmd/demo --real
```

Type `/new`, then ask the model to use `Read` on the printed path. You should see a `Read` result and a model reply. Remove the fixture with `rm -- "$fixture"` when done.

**Host access:** The real demo enables `Read` by default. It runs with the process's OS permissions, not inside a sandbox. File contents can be sent to the model provider and saved in the transcript. `/export` can include those contents. Use harmless fixtures, not credentials or private files.

## Input and output

`path` is required. Paths can be absolute host paths or relative to the [effective working directory](../arch.html#tool-workdir). In the demo, that's the directory where you launched it.

| Example | Behavior |
| --- | --- |
| `{"path":"./notes.txt"}` | Returns the entire file unchanged, including an empty file. Files over 64 KiB (65,536 bytes) fail without returning partial content. |
| `{"path":"./notes.txt","start_line":10,"end_line":20}` | Returns lines 10 through 20, inclusive, even if the whole file exceeds 64 KiB. Both bounds must be positive JSON integers, with `start_line` no greater than `end_line`. |

Lines are split on LF, and original bytes are preserved, including CRLF and an unterminated final line. `end_line` past EOF is clamped; `start_line` past EOF is an error. For range reads, the 64 KiB limit and UTF-8/NUL checks apply only to the selected bytes. An oversized range (including a single oversized line) returns an error, not partial content. Non-regular files are rejected in either mode.

There is no tilde expansion or sandbox. A working directory is a starting point for relative paths, not a filesystem boundary.

## Select it in Go

```go
import (
    "github.com/dector/ufo/pkg/harness"
    "github.com/dector/ufo/pkg/tools/read"
)

// Register Read with the default runner, then select it for the session.
readTool := read.New()
h, err := ufo.NewBuilder().WithInMemoryStore().
    WithModelBackend(client).
    WithToolRegistry(ufo.NewToolRegistry(readTool)).
    Build()
// After checking err:
session := h.Session(ufo.SessionOptions{
    Model: ufo.Model{ID: modelID},
    Tools: ufo.Tools(readTool),
})
```

A conversation inherits the session's selection unless it calls `WithTools(readTool)` or `WithNoTools()`. The explicit choice survives reopening. See [tool selection and execution](../arch.html#tools) for the runner's role.

[Back to the tool index](README.md)
