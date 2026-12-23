# Bash

`Bash` runs a non-interactive Bash command on the host. Its internal ID is `ufo:bash+host/v1.0`; the model calls it `Bash`. Bash must be available on `PATH`.

| Arguments | Behavior |
| --- | --- |
| `{"command":"pwd"}` | Print the call's [starting directory](../arch.html#tool-workdir). Each call starts there. |
| `{"command":"printf 'hello\\n'"}` | Print a line of text. |

`command` is required. Each call starts a fresh shell without an interactive terminal or Bash startup files. The tool passes `PATH` rather than inheriting the app's full environment. Directory and shell variable changes don't carry over between calls, but file changes do.

The result is a JSON object, for example `{"output":"hello\n","exit_code":0,"truncated":false}`. The tool keeps the last 64 KiB of combined stdout and stderr. If it drops any output, `truncated` is `true`. It doesn't save the full output to a temporary file. Nonzero exit codes still return captured output; `-1` means there was no normal exit code.

Each command has a 60-second timeout. If the tool times out, the result includes `"timed_out":true`. Canceling the turn also requests that Bash stop. Neither timeout nor cancellation undoes side effects or guarantees that every descendant process stops.

The [real demo](../arch.html#quickstart) enables Bash without per-command confirmation. **Bash is not sandboxed.** It runs with the demo user's permissions and can access files outside the starting directory, modify data, or use the network if the host permits it. Output may be sent to the model provider and saved in the transcript. Only run the demo where those permissions and data are safe to expose.

In Go, import `github.com/dector/ufo/pkg/tools/bash` and register `bash.New()` with `WithToolRegistry` and select it for the session or conversation. See [tool selection and execution](../arch.html#tools).

[Back to the tool index](README.md)
