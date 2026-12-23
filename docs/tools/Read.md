# Read

`Read` returns the full contents of a regular UTF-8 text file. Its internal ID is `ufo:read+host/v1.0`; the model calls it `Read`.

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

The only argument is a non-empty `path` string, for example `{"path":"./notes.txt"}`.

| Input | Behavior |
| --- | --- |
| `notes.txt` or `./notes.txt` | Relative to the [effective working directory](../arch.html#tool-workdir). In the demo, that's the directory where you launched it. |
| `/tmp/notes.txt` | Absolute path on the host. |
| A regular UTF-8 file up to 64 KiB (65,536 bytes) | Returns the entire file unchanged, including empty files and original line endings. |
| A larger file, invalid UTF-8, NUL bytes, or a non-regular file | Fails with a reason, without returning partial contents. |

There is no line range, tilde expansion, or sandbox. A working directory is a starting point for relative paths, not a filesystem boundary.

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
