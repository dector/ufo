package toolregistry

import (
	"fmt"
	"reflect"

	"github.com/dector/ufo/internal/builtintool"
	"github.com/dector/ufo/pkg/tools"
)

// Registry is a validated lookup of tool implementations by ID.
type Registry struct {
	byID map[tools.ToolID]tools.Tool
}

func New(catalog []tools.Tool) (Registry, error) {
	registry := make(map[tools.ToolID]tools.Tool, len(catalog))
	for i, tool := range catalog {
		if nilTool(tool) {
			return Registry{}, fmt.Errorf("ufo: tool catalog entry %d is nil", i+1)
		}
		id := tool.ID()
		if _, err := id.MarshalText(); err != nil {
			return Registry{}, fmt.Errorf("ufo: tool catalog entry %d: %w", i+1, err)
		}
		if id.Namespace == builtintool.Namespace && !builtintool.IsBuiltin(tool) {
			return Registry{}, fmt.Errorf("ufo: tool %q uses a namespace reserved for built-in tools", id)
		}
		if _, exists := registry[id]; exists {
			return Registry{}, fmt.Errorf("ufo: duplicate tool ID %q", id)
		}
		registry[id] = tool
	}
	return Registry{byID: registry}, nil
}

func nilTool(tool tools.Tool) bool {
	value := reflect.ValueOf(tool)
	switch value.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

// Find returns the highest compatible minor version of the requested tool.
func (r Registry) Find(required tools.ToolID) (tools.Tool, bool) {
	var best tools.Tool
	var bestMinor uint32
	for id, tool := range r.byID {
		if id.Namespace == required.Namespace && id.Name == required.Name &&
			id.Variant == required.Variant && id.Major == required.Major &&
			id.Minor >= required.Minor && (best == nil || id.Minor > bestMinor) {
			best, bestMinor = tool, id.Minor
		}
	}
	return best, best != nil
}
