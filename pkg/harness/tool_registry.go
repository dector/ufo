package ufo

import (
	"fmt"
	"slices"
	"strings"

	"github.com/dector/ufo/internal/utils"
	"github.com/dector/ufo/pkg/tools"
)

// ToolRegistry lists the implementations available to the default runner.
// The zero value registers no tools.
type ToolRegistry struct {
	entries []tools.Tool
	aliases map[string]int
}

// NewToolRegistry collects tools without aliases. HarnessBuilder.Build validates the tools.
func NewToolRegistry(entries ...tools.Tool) ToolRegistry {
	return ToolRegistry{entries: slices.Clone(entries)}
}

// All returns a copy of the registered tools in registration order.
func (r ToolRegistry) All() []tools.Tool {
	return slices.Clone(r.entries)
}

// ByName selects tools by alias in the requested order. Unknown aliases return an error.
func (r ToolRegistry) ByName(names ...string) ([]tools.Tool, error) {
	selected := make([]tools.Tool, 0, len(names))
	for _, name := range names {
		index, ok := r.aliases[name]
		if !ok {
			return nil, fmt.Errorf("ufo: unknown tool alias %q", name)
		}
		selected = append(selected, r.entries[index])
	}
	return selected, nil
}

// ToolRegistryBuilder registers tools with local aliases.
type ToolRegistryBuilder struct {
	entries []namedTool
}

type namedTool struct {
	name string
	tool tools.Tool
}

// NewToolRegistryBuilder creates an empty named tool registry builder.
func NewToolRegistryBuilder() *ToolRegistryBuilder {
	return &ToolRegistryBuilder{}
}

// WithTool adds a tool under an alias independent of its ID and model-facing name.
func (b *ToolRegistryBuilder) WithTool(name string, tool tools.Tool) *ToolRegistryBuilder {
	b.entries = append(b.entries, namedTool{name: name, tool: tool})
	return b
}

// Build creates a registry and rejects blank or duplicate aliases.
// HarnessBuilder.Build validates the tools themselves.
func (b *ToolRegistryBuilder) Build() (ToolRegistry, error) {
	r := ToolRegistry{
		entries: make([]tools.Tool, 0, len(b.entries)),
		aliases: make(map[string]int, len(b.entries)),
	}
	for _, entry := range b.entries {
		if strings.TrimSpace(entry.name) == "" {
			return ToolRegistry{}, fmt.Errorf("ufo: tool alias cannot be blank")
		}
		if _, ok := r.aliases[entry.name]; ok {
			return ToolRegistry{}, fmt.Errorf("ufo: duplicate tool alias %q", entry.name)
		}
		r.aliases[entry.name] = len(r.entries)
		r.entries = append(r.entries, entry.tool)
	}
	return r, nil
}

// MustBuild calls Build and panics if it returns an error.
func (b *ToolRegistryBuilder) MustBuild() ToolRegistry {
	return utils.Must(b.Build())
}
