//go:build !unix

package tools

import (
	"errors"
	"os"
)

func openHostFile(string) (*os.File, error) {
	return nil, errors.New("host Read is only supported on Unix")
}
