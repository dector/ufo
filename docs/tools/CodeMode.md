# CodeMode

`CodeMode` runs JavaScript in a fresh, in-process moejs runtime. `builtin.CodeModeSandbox()` exposes an empty, frozen `$` object by default. Register and select the tool as described in [Tools](README.md#register-and-select-tools).

## Call it

Pass exactly one of `code` or `describe`:

| Arguments | Result |
| --- | --- |
| `{"describe":"$"}` | Lists the `$` functions registered on this tool instance. |
| `{"describe":"$.print"}` | Shows that function’s signature and usage, if registered. |
| `{"code":"$.print('count', 3)"}` | Runs JavaScript if `$.print` is registered. Returns completion status, not the script’s return value or callback output. |

Discovery does not run JavaScript. The `code` argument is an async function body, so it can use `await` with JavaScript promises.

## In the demo

Run `go run ./cmd/demo --real` with the [demo configuration](../arch.html#demo). The real demo enables `CodeMode` with one function: `$.print(...values)`. The terminal shows an escaped `[CodeMode]` line after the tool runs. Printed values are not included in the tool result or saved as printed lines in the transcript. The **script source** is still a tool argument and can be sent to the model provider and saved, so don’t put secrets in it.

Try asking: “Use CodeMode to compute `6 * 7` and display it with `$.print()`.”

## Add an output function

Only the functions the host supplies appear under `$`. Each function returns `undefined` in JavaScript and delivers bounded, formatted text to a Go callback after execution. Discovery uses metadata from the same registration.

```go
import (
    "context"
    "log/slog"

    "github.com/dector/ufo/pkg/tools/codemode"
)

codeTool, err := codemode.NewWithOutputFunctions(codemode.OutputFunction{
    Name:        "note",
    Description: "Write a note to the application log.",
    Example:     `$.note("job finished", {count: 3});`,
    Write: func(ctx context.Context, text string) {
        slog.InfoContext(ctx, "CodeMode note", "value", text)
    },
})
// Check err, then register and select codeTool.
```

Callbacks receive untrusted text. Escape it for the destination and make callbacks safe for concurrent calls if multiple turns can use the tool at once. There is no built-in `$.log()` or `$.print()` in the library constructor.

## Limits

The VM has a 32 KiB source cap, a one-second execution timeout, and a 32 MiB memory budget. At most 32 output calls per run are delivered, with up to 16 arguments formatted per call and each line truncated to 512 UTF-16 code units plus a truncation marker. The runtime has JavaScript built-ins but no module loader, dynamic code generation, timers, filesystem, or network APIs. This is not OS-process isolation. The execution timeout does not bound time spent in the host’s Go callbacks.
