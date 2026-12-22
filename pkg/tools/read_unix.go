//go:build unix

package tools

import (
	"os"
	"syscall"
)

func openHostFile(path string) (*os.File, error) {
	// Opening a FIFO must not block before Read can check the opened file's type.
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
