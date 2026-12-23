# ListFiles

`ListFiles` lists the immediate entries in a host directory, including hidden entries. Its internal ID is `ufo:listfiles+host/v1.0`; the model calls it `ListFiles`.

| Arguments | Behavior |
| --- | --- |
| `{}` | List the [effective working directory](../arch.html#tool-workdir). |
| `{"path":"pkg/tools"}` | List a directory relative to that working directory. |
| `{"path":"/tmp"}` | List an absolute host directory. |

The result is a JSON array sorted by entry name, for example `[".gitignore","docs/","go.mod"]`. Directory names end in `/`. An empty directory returns `[]`. The tool does not recurse or read file contents.

In the [real demo](../arch.html#quickstart), type `/new` and ask the model to list a directory. The tool uses the process's OS permissions, not a sandbox. Directory listings may be sent to the model provider and saved in the transcript, so use a directory whose names are safe to share.

In Go, import `github.com/dector/ufo/pkg/tools/listfiles` and register `listfiles.New()` with `WithToolRegistry` and select it for the session or conversation. See [tool selection and execution](../arch.html#tools).

[Back to the tool index](README.md)
