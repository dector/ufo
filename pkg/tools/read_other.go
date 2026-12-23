//go:build !unix

package tools

import (
	"errors"
	"os"
)

func openHostFile(string) (*os.File, error) {
	return nil, errors.New("opening host files is only supported on Unix")
}
