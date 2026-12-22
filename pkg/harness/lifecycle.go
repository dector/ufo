package harness

import (
	"context"
	"sync"
)

// lifecycle keeps provider cleanup behind all admitted store work.
type lifecycle struct {
	mu      sync.Mutex
	active  sync.WaitGroup
	closed  chan struct{}
	cleanup func() error
	err     error
}

func (l *lifecycle) begin() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed != nil {
		return ErrHarnessClosed
	}
	l.active.Add(1)
	return nil
}

func (l *lifecycle) end() { l.active.Done() }

func (l *lifecycle) Close(ctx context.Context) error {
	l.mu.Lock()
	if l.closed == nil {
		done := make(chan struct{})
		l.closed = done
		go func() {
			l.active.Wait()
			if l.cleanup != nil {
				l.err = l.cleanup()
			}
			close(done)
		}()
	}
	done := l.closed
	l.mu.Unlock()

	select {
	case <-done:
		return l.err
	default:
	}
	select {
	case <-done:
		return l.err
	case <-ctx.Done():
		return ctx.Err()
	}
}
