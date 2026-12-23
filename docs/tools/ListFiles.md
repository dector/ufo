# ListFiles

`ListFiles` lists the immediate entries in a host directory, including hidden entries. Its internal ID is `ufo:listfiles+host`; the model calls it `ListFiles`.

| Arguments | Behavior |
| --- | --- |
| `{}` | List the working directory captured when `tools.ListFiles()` was called. |
| `{"path":"pkg/tools"}` | List a directory relative to that working directory. |
| `{"path":"/tmp"}` | List an absolute host directory. |

The result is a JSON array sorted by entry name, for example `[".gitignore","docs/","go.mod"]`. Directory names end in `/`. An empty directory returns `[]`. The tool does not recurse or read file contents.

In the [real demo](../arch.html#quickstart), type `/new` and ask the model to list a directory. The tool uses the process's OS permissions, not a sandbox. Directory listings may be sent to the model provider and saved in the transcript, so use a directory whose names are safe to share.

To use it in Go, pass `tools.ListFiles()` to `WithModelBackend` and select it for the session or conversation. See [tool selection and execution](../arch.html#tools).

[Back to the tool index](README.md)
