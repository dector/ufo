package harness

import "context"

// Runner produces replies. Calls for different sessions may run concurrently.
// The context retains submission values, but not its cancellation or deadline.
type Runner interface {
	Run(ctx context.Context, sessionID, input string) (reply string, err error)
}
