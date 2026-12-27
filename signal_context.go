package service

import (
	"context"
	"os"
	"sync"
)

// SignalContext watches a caller-owned signal channel during construction or
// a one-shot operation. The first signal cancels the returned context with a
// *SignalError. Closing the channel cancels it with ErrSignal. Parent causes
// propagate normally. A nil parent or channel returns ErrInvalidConfig.
//
// Always call stop. It joins the watcher without interrupting an otherwise
// successful command; the child continues to inherit parent cancellation.
// The caller owns registration, unregistration and any escalation signals.
// Do not concurrently read the same channel in another lifecycle runner.
func SignalContext(parent context.Context, signals <-chan os.Signal) (context.Context, func(), error) {
	if parent == nil {
		return nil, nil, &ConfigError{Field: "parent", Reason: "must not be nil"}
	}
	if signals == nil {
		return nil, nil, &ConfigError{Field: "signals", Reason: "must not be nil"}
	}
	ctx, cancel := context.WithCancelCause(parent)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-ctx.Done():
		case <-stop:
		case received, open := <-signals:
			if !open {
				cancel(ErrSignal)
				return
			}
			cancel(&SignalError{Signal: received})
		}
	}()
	return ctx, sync.OnceFunc(func() { close(stop); <-done }), nil
}
