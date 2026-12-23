package workdir

import (
	"context"
	"os"
)

type contextKey struct{}

// WithContext sets the effective working directory for a turn.
func WithContext(ctx context.Context, path string) context.Context {
	return context.WithValue(ctx, contextKey{}, path)
}

// FromContext returns the effective working directory, if set.
func FromContext(ctx context.Context) string {
	path, _ := ctx.Value(contextKey{}).(string)
	return path
}

// Fallback is the process directory captured when a host tool is created.
type Fallback struct {
	path string
	err  error
}

func CaptureFallback() Fallback {
	path, err := os.Getwd()
	return Fallback{path: path, err: err}
}

func (f Fallback) Resolve(ctx context.Context) (string, error) {
	if path := FromContext(ctx); path != "" {
		return path, nil
	}
	return f.path, f.err
}
