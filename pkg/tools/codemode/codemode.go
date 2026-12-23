// Package codemode runs JavaScript in an in-process moejs sandbox.
package codemode

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/MoeForge/moejs"

	"github.com/dector/ufo/internal/builtintool"
	"github.com/dector/ufo/pkg/ai"
	"github.com/dector/ufo/pkg/tools"
)

const (
	maxSourceBytes = 32 * 1024
	maxMemoryBytes = 32 * 1024 * 1024
	maxRunTime     = time.Second
	maxLogEntries  = 32
	maxLogUnits    = 512 // UTF-16 code units per entry
	logName        = "log"
	logPath        = "$." + logName
)

// The native sink stays in a closure, out of reach of model-written code.
// Format values inside the VM so getters and toJSON run under its limits.
const logPrelude = `"use strict";
return Object.freeze({
  ` + logName + `(...values) {
    if (remaining === 0) return;
    remaining--;
    const parts = [];
    for (const value of values.slice(0, 16)) {
      let text;
      try {
        text = typeof value === "string" ? value : JSON.stringify(value) ?? String(value);
      } catch {
        text = "[unserializable]";
      }
      parts.push(text.slice(0, entryLimit));
    }
    sink(parts.join(" "));
  },
});`

type sandbox struct{}

// New creates the opt-in CodeMode tool. Its only host capability is logging.
// This is an in-process VM, not an OS security boundary.
func New() tools.Tool { return builtintool.Wrap(sandbox{}) }

func (sandbox) ID() tools.ToolID {
	return tools.ToolID{Namespace: builtintool.Namespace, Name: "codemode", Variant: "sandbox", Major: 1, Minor: 1}
}

func (sandbox) Definition() ai.ToolDefinition {
	return ai.ToolDefinition{
		Name:        "CodeMode",
		Description: `Run sandboxed JavaScript or inspect the $ API. Pass exactly one of code or describe. Start with {"describe":"$"} to list the API. Execution does not return script values or host logs.`,
		InputSchema: ai.InputSchema{Fields: []ai.InputField{
			{Name: "code", Type: ai.InputString, Description: "JavaScript async function body to execute."},
			{Name: "describe", Type: ai.InputString, Description: "Use $ for the API index, or a full member name from the index for its signature and usage."},
		}},
	}
}

func (sandbox) Run(ctx context.Context, args json.RawMessage) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// Allow JSON string escaping without decoding arbitrarily large arguments.
	if len(args) > 6*maxSourceBytes+1024 {
		return "", errors.New("CodeMode arguments exceed the size limit")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(args, &fields) != nil || len(fields) != 1 {
		return "", errors.New("CodeMode requires exactly one of code or describe")
	}
	if raw, ok := fields["describe"]; ok {
		var name string
		if json.Unmarshal(raw, &name) != nil || strings.TrimSpace(name) == "" {
			return "", errors.New("CodeMode describe requires a non-empty string")
		}
		return describeAPI(name)
	}
	raw, ok := fields["code"]
	if !ok {
		return "", errors.New("CodeMode requires exactly one of code or describe")
	}
	var code string
	if json.Unmarshal(raw, &code) != nil || strings.TrimSpace(code) == "" {
		return "", errors.New("CodeMode code requires a non-empty string")
	}
	if len(code) > maxSourceBytes {
		return "", errors.New("CodeMode source exceeds 32 KiB")
	}

	runCtx, cancel := context.WithTimeout(ctx, maxRunTime)
	defer cancel()
	var logs []string
	err := execute(runCtx, code, &logs)
	err = executionError(runCtx, err)
	// Don't call host log handlers on the VM stack. Only bounded strings leave it.
	for _, entry := range logs {
		slog.InfoContext(ctx, "CodeMode log", "value", entry)
	}
	if err != nil {
		return "", err
	}
	return "JavaScript completed.", nil
}

func describeAPI(name string) (string, error) {
	switch name {
	case "$":
		return "CodeMode $ API:\n- " + logPath + " — Write values to the host log.", nil
	case logPath:
		return logPath + "(...values): void\n" +
			"Write values to the host log. Entries are bounded and are not included in the tool result.\n" +
			`Example: ` + logPath + `("count", 3);`, nil
	default:
		return "", errors.New(`Unknown CodeMode API member; use {"describe":"$"} to list available members`)
	}
}

func execute(ctx context.Context, code string, logs *[]string) error {
	script, err := moejs.CompileFunction("CodeMode", "$", "\"use strict\";\n"+code, moejs.FunctionOptions{
		Async: true, Context: ctx,
	})
	if err != nil {
		return err
	}
	factory, err := moejs.CompileFunction("CodeMode logging", "sink, remaining, entryLimit", logPrelude, moejs.FunctionOptions{Context: ctx})
	if err != nil {
		return err
	}
	rt := moejs.NewRuntime(moejs.Options{
		DisableDynamicCode: true,
		MemoryLimit:        maxMemoryBytes,
		TimeZone:           time.UTC,
		Locale:             "en-US",
	})
	return rt.RunContext(ctx, func(rt *moejs.Runtime) error {
		makeAPI, err := rt.RunScript(factory)
		if err != nil {
			return err
		}
		sink := rt.Function(logName, 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			value := moejs.Arg(args, 0)
			if value.IsString() && len(*logs) < maxLogEntries {
				text := value.AsString()
				if text.Len() > maxLogUnits {
					*logs = append(*logs, text.Substring(0, maxLogUnits).GoString()+"…")
				} else {
					*logs = append(*logs, text.GoString())
				}
			}
			return moejs.Undefined(), nil
		})
		api, err := rt.CallFunction(makeAPI, moejs.Undefined(), sink, moejs.Int(maxLogEntries), moejs.Int(maxLogUnits))
		if err != nil {
			return err
		}
		fn, err := rt.RunScript(script)
		if err != nil {
			return err
		}
		result, err := rt.CallFunction(fn, moejs.Undefined(), api)
		if err != nil {
			return err
		}
		state, _, _ := moejs.PromiseResult(result)
		switch state {
		case moejs.PromiseFulfilled:
			return nil
		case moejs.PromisePending:
			return errPending
		default:
			return errRejected
		}
	})
}

var (
	errPending  = errors.New("CodeMode script did not settle")
	errRejected = errors.New("CodeMode script threw an exception")
)

func executionError(ctx context.Context, err error) error {
	var syntax *moejs.SyntaxError
	// Never forward thrown values or raw engine errors to the agent.
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return errors.New("CodeMode exceeded its time limit")
	case ctx.Err() != nil:
		return ctx.Err()
	case err == nil, err == errPending, err == errRejected:
		return err
	case errors.Is(err, moejs.ErrMemoryLimit):
		return errors.New("CodeMode exceeded its memory limit")
	case errors.As(err, &syntax):
		return errors.New("CodeMode script has invalid JavaScript syntax")
	default:
		return errors.New("CodeMode execution failed")
	}
}
