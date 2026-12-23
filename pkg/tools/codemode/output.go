package codemode

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/dector/ufo/internal/builtintool"
	"github.com/dector/ufo/pkg/tools"
)

// OutputFunction registers an output-only $.Name(...values) function. Write
// receives one bounded, formatted line after execution; it cannot return a
// value to JavaScript. The host decides where to send and how to escape it.
// Calls from concurrent tool runs may invoke Write concurrently.
type OutputFunction struct {
	Name        string
	Description string
	Example     string
	Write       func(ctx context.Context, text string)
}

type outputEntry struct {
	function int
	text     string
}

var functionName = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)

// NewWithOutputFunctions creates CodeMode with only the supplied $ functions.
// Names must be unique ASCII JavaScript identifiers, without a $. prefix.
func NewWithOutputFunctions(functions ...OutputFunction) (tools.Tool, error) {
	seen := make(map[string]bool, len(functions))
	for _, function := range functions {
		if !functionName.MatchString(function.Name) {
			return nil, fmt.Errorf("invalid CodeMode function name %q", function.Name)
		}
		if seen[function.Name] {
			return nil, fmt.Errorf("duplicate CodeMode function name %q", function.Name)
		}
		if function.Write == nil {
			return nil, fmt.Errorf("CodeMode function %q requires a Write callback", function.Name)
		}
		seen[function.Name] = true
	}
	return builtintool.Wrap(sandbox{functions: slices.Clone(functions)}), nil
}

func (t sandbox) describeAPI(name string) (string, error) {
	if name == "$" {
		if len(t.functions) == 0 {
			return "No CodeMode $ functions are registered.", nil
		}
		var index strings.Builder
		index.WriteString("CodeMode $ API:")
		for _, function := range t.functions {
			fmt.Fprintf(&index, "\n- $.%s", function.Name)
		}
		return index.String(), nil
	}
	for _, function := range t.functions {
		if name != "$."+function.Name {
			continue
		}
		detail := name + "(...values): void\nValues are formatted and bounded. Output is not included in the tool result."
		if function.Description != "" {
			detail += "\n" + function.Description
		}
		if function.Example != "" {
			detail += "\nExample: " + function.Example
		}
		return detail, nil
	}
	return "", errors.New(`Unknown CodeMode API member; use {"describe":"$"} to list available members`)
}
