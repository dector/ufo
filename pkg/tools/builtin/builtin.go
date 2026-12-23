// Package builtin provides constructors for UFO's built-in tools.
// Host filesystem and shell tools are not sandboxed.
package builtin

import (
	"github.com/dector/ufo/pkg/tools"
	"github.com/dector/ufo/pkg/tools/bash"
	"github.com/dector/ufo/pkg/tools/codemode"
	"github.com/dector/ufo/pkg/tools/edit"
	"github.com/dector/ufo/pkg/tools/listfiles"
	"github.com/dector/ufo/pkg/tools/read"
)

// Ls creates a tool that lists directory entries.
func Ls() tools.Tool { return listfiles.New() }

// Read creates a tool that reads files.
func Read() tools.Tool { return read.New() }

// Edit creates a tool that replaces an exact text match or creates a file.
func Edit() tools.Tool { return edit.New() }

// Bash creates a tool that runs non-interactive Bash commands.
func Bash() tools.Tool { return bash.New() }

// CodeModeSandbox creates a sandboxed JavaScript tool with an empty $ API.
func CodeModeSandbox() tools.Tool { return codemode.New() }
