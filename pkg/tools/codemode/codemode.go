// Package codemode runs JavaScript in an in-process moejs sandbox.
package codemode

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/MoeForge/moejs"

	"github.com/dector/ufo/internal/builtintool"
	"github.com/dector/ufo/pkg/ai"
	"github.com/dector/ufo/pkg/tools"
)

const (
	maxSourceBytes   = 32 * 1024
	maxMemoryBytes   = 32 * 1024 * 1024
	maxRunTime       = time.Second
	maxOutputEntries = 32
	maxOutputUnits   = 512 // UTF-16 code units per entry
)

// Native sinks stay inside closures. Format values in the VM so getters and
// toJSON run under its limits, and share the output budget across all functions.
const apiPrelude = `"use strict";
const api = Object.create(null);
for (let i = 2; i < arguments.length; i += 2) {
  const name = arguments[i];
  const sink = arguments[i + 1];
  api[name] = (...values) => {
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
  };
}
return Object.freeze(api);`

type sandbox struct {
	functions []OutputFunction
}

// New creates the opt-in CodeMode tool with an empty $ API.
// This is an in-process VM, not an OS security boundary.
func New() tools.Tool { return builtintool.Wrap(sandbox{}) }

func (sandbox) ID() tools.ToolID {
	return tools.ToolID{Namespace: builtintool.Namespace, Name: "codemode", Variant: "sandbox", Major: 2}
}

func (sandbox) Definition() ai.ToolDefinition {
	return ai.ToolDefinition{
		Name:        "CodeMode",
		Description: `Run sandboxed JavaScript or inspect the $ API. Pass exactly one of code or describe. Start with {"describe":"$"} to list the API. Execution does not return script values or output from $ functions.`,
		InputSchema: ai.InputSchema{Fields: []ai.InputField{
			{Name: "code", Type: ai.InputString, Description: "JavaScript async function body to execute."},
			{Name: "describe", Type: ai.InputString, Description: "Use $ for the API index, or a full member name from the index for its signature and usage."},
		}},
	}
}

func (t sandbox) Run(ctx context.Context, args json.RawMessage) (string, error) {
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
		return t.describeAPI(name)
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
	var output []outputEntry
	err := executionError(runCtx, t.execute(runCtx, code, &output))
	// Call host handlers off the VM stack, in script order, with bounded text only.
	for _, entry := range output {
		t.functions[entry.function].Write(ctx, entry.text)
	}
	if err != nil {
		return "", err
	}
	return "JavaScript completed.", nil
}

func (t sandbox) execute(ctx context.Context, code string, output *[]outputEntry) error {
	script, err := moejs.CompileFunction("CodeMode", "$", "\"use strict\";\n"+code, moejs.FunctionOptions{
		Async: true, Context: ctx,
	})
	if err != nil {
		return err
	}
	factory, err := moejs.CompileFunction("CodeMode $ API", "entryLimit, remaining", apiPrelude, moejs.FunctionOptions{Context: ctx})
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
		args := []moejs.Value{moejs.Int(maxOutputUnits), moejs.Int(maxOutputEntries)}
		for i, function := range t.functions {
			sink := rt.Function(function.Name, 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
				value := moejs.Arg(args, 0)
				if value.IsString() && len(*output) < maxOutputEntries {
					text := value.AsString()
					var entry string
					if text.Len() > maxOutputUnits {
						entry = text.Substring(0, maxOutputUnits).GoString() + "…"
					} else {
						entry = text.GoString()
					}
					*output = append(*output, outputEntry{function: i, text: entry})
				}
				return moejs.Undefined(), nil
			})
			args = append(args, moejs.String(function.Name), sink)
		}
		api, err := rt.CallFunction(makeAPI, moejs.Undefined(), args...)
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
