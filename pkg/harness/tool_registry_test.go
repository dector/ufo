package ufo_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/dector/ufo/pkg/harness"
	"github.com/dector/ufo/pkg/tools"
	"github.com/dector/ufo/pkg/tools/builtin"
)

func TestToolRegistryBuilderRejectsInvalidAliases(t *testing.T) {
	for _, tc := range []struct {
		name   string
		second string
		want   string
	}{
		{name: "empty", second: "", want: "tool alias cannot be blank"},
		{name: "whitespace", second: " \t", want: "tool alias cannot be blank"},
		{name: "duplicate", second: "files", want: `duplicate tool alias "files"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ufo.NewToolRegistryBuilder().
				WithTool("files", builtin.Ls()).
				WithTool(tc.second, builtin.Read()).
				Build()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Build() error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestToolRegistryByName(t *testing.T) {
	ls, read := builtin.Ls(), builtin.Read()
	registry := ufo.NewToolRegistryBuilder().
		WithTool("files", ls).
		WithTool("contents", read).
		MustBuild()

	selected, err := registry.ByName("contents", "files")
	if err != nil {
		t.Fatal(err)
	}
	want := []tools.ToolID{read.ID(), ls.ID()}
	if !slices.EqualFunc(selected, want, func(tool tools.Tool, id tools.ToolID) bool {
		return tool.ID() == id
	}) {
		t.Fatalf("ByName(contents, files) = %v, want tools with IDs %v", selected, want)
	}

	selected, err = registry.ByName("files", "missing")
	if len(selected) != 0 || err == nil || !strings.Contains(err.Error(), `unknown tool alias "missing"`) {
		t.Fatalf("ByName(files, missing) = %v, %v; want no tools and an unknown alias error", selected, err)
	}
}

func TestToolRegistryBuilderMustBuildPanicsOnInvalidAlias(t *testing.T) {
	defer func() {
		got := recover()
		err, ok := got.(error)
		if !ok || !strings.Contains(err.Error(), "tool alias cannot be blank") {
			t.Errorf("MustBuild() panic = %v, want a blank alias error", got)
		}
	}()

	ufo.NewToolRegistryBuilder().WithTool("", builtin.Read()).MustBuild()
}
