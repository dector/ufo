# Edit

`Edit` replaces exactly one occurrence of text in an existing regular file or explicitly creates a new file. Its internal ID is `ufo:edit+host/v1.0`; the model calls it `Edit`.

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

`path` is an absolute host path or a path relative to the [effective working directory](../arch.html#tool-workdir).

### Replace (default)

Omit `mode` or set it to `"replace"`.

```json
{"path":"./notes.txt","old_text":"blue","new_text":"green"}
```

- Replacement is supported on Unix. The target must already exist and must be a regular file, not a symlink.
- `old_text` must be non-empty and match exactly once. Whitespace and line endings matter, and overlapping matches count. If there are zero or multiple matches, `Edit` reports why and leaves the file unchanged.
- `new_text` replaces the match. Use an empty string to delete it. Text outside the match is preserved byte for byte.

### Create

```json
{"path":"./notes.txt","mode":"create","new_text":"First draft\n"}
```

- Omit `old_text`. `new_text` becomes the entire file contents; use an empty string for an empty file.
- The parent directory must already exist and support hard links. `Edit` never overwrites an existing path, including a symlink.

On success, `Edit` reports whether it replaced a match or created a file, without echoing the contents.

In Go, import `github.com/dector/ufo/pkg/tools/edit` and register `edit.New()` with `WithToolRegistry` and select it for the session or conversation. See [tool selection and execution](../arch.html#tools).

[Back to the tool index](README.md)
