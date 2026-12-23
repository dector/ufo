//go:build !unix

package hostfile

import (
	"errors"
	"os"
)

func Open(string) (*os.File, error) {
	return nil, errors.New("opening host files is only supported on Unix")
}
