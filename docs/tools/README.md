# Tools

| Tool | Purpose |
| --- | --- |
| [Read](Read.md) | Read a whole UTF-8 text file or an explicit line range from the host, up to 64 KiB of output. |
| [Edit](Edit.md) | Replace one exact text match or explicitly create a host file without overwriting. |
| [ListFiles](ListFiles.md) | List immediate host directory entries, including hidden ones. |
| [Bash](Bash.md) | Run a non-interactive Bash command on the host. |
| [CodeMode](CodeMode.md) | Run sandboxed JavaScript and discover host-registered `$` output functions. |

- [Tool selection and execution](../arch.html#tools)
- [Deferred tool improvements](todo.md)

## Write a custom tool

Implement `tools.Tool` in your Go package. `ID()` identifies the implementation, `Definition()` tells the model when and how to call it, and `Run()` receives the model's JSON arguments. Validate arguments and respect cancellation in `Run()`. Tools that use relative paths can read `tools.WorkdirFromContext(ctx)`; an empty result means the tool supplies its own default.

```go
package greeting

import (
    "context"
    "encoding/json"
    "errors"

    "github.com/dector/ufo/pkg/ai"
    "github.com/dector/ufo/pkg/tools"
)

type Greeting struct{}

var _ tools.Tool = Greeting{}

func (Greeting) ID() tools.ToolID {
    return tools.ToolID{Namespace: "example", Name: "greet", Major: 1}
}

func (Greeting) Definition() ai.ToolDefinition {
    return ai.ToolDefinition{
        Name:        "Greet",
        Description: "Return a short greeting. Takes no arguments.",
    }
}

func (Greeting) Run(ctx context.Context, args json.RawMessage) (string, error) {
    if err := ctx.Err(); err != nil {
        return "", err
    }
    var fields map[string]json.RawMessage
    if err := json.Unmarshal(args, &fields); err != nil || fields == nil || len(fields) != 0 {
        return "", errors.New("Greet expects an empty JSON object")
    }
    return "Hello!", nil
}
```

## Register and select tools

Pass a registry to `WithToolRegistry` on the harness builder. `WithModelBackend` takes only the backend. Registration alone does not offer a tool to the model: select tools through `SessionOptions.Tools` or the conversation builder's `WithTools`.

Use `ufo.NewToolRegistry(greeting.Greeting{})` if you don't need aliases. For selection by name, use a registry builder:

```go
registry := ufo.NewToolRegistryBuilder().
    WithTool("greet", greeting.Greeting{}).
    MustBuild()
builder := ufo.NewBuilder().WithModelBackend(client).WithToolRegistry(registry)

selection, err := registry.ByName("greet")
// After checking err, set SessionOptions.Tools to selection.
// Use registry.All() instead to select every registered tool in registration order.
```

Aliases are local to the registry and do not change tool IDs or model-facing names. `ByName` preserves the requested order and returns an error for an unknown alias. Use `Build()` instead of `MustBuild()` to handle blank or duplicate alias errors without panicking.

Use your own namespace for custom tools. The `ufo` namespace is reserved for tools returned directly by UFO's built-in constructors. If you wrap a built-in in your own tool, give the wrapper its own ID outside `ufo`. Before opening the store, `Build()` rejects nil tools, invalid IDs, duplicate full IDs, and custom tools in the `ufo` namespace. Different versions of a tool can be registered together.

IDs use `namespace:name+variant/vMAJOR.MINOR`; the variant is optional. For example, `example:greet/v1.0` has no variant. Increase the major version for breaking changes and the minor version for backward-compatible updates. A conversation that selects `v1.2` can use `v1.2` or a newer `v1` implementation, but not `v1.1` or `v2.0`. The runner chooses the highest compatible minor and reports an error if none is registered. Legacy unversioned IDs are read as `v1.0`.
