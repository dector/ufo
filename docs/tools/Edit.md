# Edit

`Edit` replaces exactly one occurrence of text in an existing regular file on Unix. Its internal ID is `ufo:edit+host`; the model calls it `Edit`.

## Try it in the demo

Configure the [real demo](../arch.html#quickstart), then run these commands from the repository root:

```sh
fixture=$(mktemp ./edit-demo.XXXXXX)
printf 'The lantern is blue.\n' > "$fixture"
printf 'Ask the demo to replace blue with green in %s\n' "$fixture"
go run ./cmd/demo --real
```

Type `/new`, then ask the model to use `Edit` on the printed path. After exiting the demo, verify with `cat -- "$fixture"` and clean up with `rm -- "$fixture"`.

**Host access:** The real demo enables `Edit` by default. It runs with the process's OS permissions, without a sandbox or confirmation prompt. Tool arguments, including the old and new text, can be sent to the model provider and saved in the transcript. Use a disposable fixture, not credentials or private files.

## Input and output

```json
{"path":"./notes.txt","old_text":"blue","new_text":"green"}
```

- `path` is an absolute host path or a path relative to the [effective working directory](../arch.html#tool-workdir). The target must already exist and must be a regular file, not a symlink.
- `old_text` must be non-empty and match exactly once. Whitespace and line endings matter, and overlapping matches count. If there are zero or multiple matches, `Edit` reports why and leaves the file unchanged.
- `new_text` replaces the match. Use an empty string to delete it. Text outside the match is preserved byte for byte.

On success, `Edit` reports that it replaced one match without echoing the file contents.

To use it in Go, register `tools.Edit()` with `WithModelBackend` and select it for the session or conversation. See [tool selection and execution](../arch.html#tools).

[Back to the tool index](README.md)
