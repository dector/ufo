package workdir

import "context"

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
