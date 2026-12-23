//go:build !unix

package tools

import "os/exec"

// Keep os/exec's default cancellation on platforms without Unix process groups.
func configureBashCancellation(cmd *exec.Cmd) {}
