package servicetest

import (
	"context"
	"errors"
	"time"
)

// ErrExited indicates that the callback returned before the probe matched,
// even if it returned successfully.
var ErrExited = errors.New("service stopped before probe matched")

// Process owns a single callback started by Run. Wait and Stop can be
// called repeatedly and concurrently. Do not copy a Process after use.
type Process struct {
	stop     context.CancelFunc
	finished chan struct{}
	result   error // Written only by the runner, published by closing finished.
}

// Run invokes start exactly once in a new goroutine with a child of parent.
// The caller must stop or cancel the work and wait for its return before
// closing dependencies. The callback must observe cancellation and join its
// own work. Its errors are preserved; panics are not recovered.
func Run(parent context.Context, start func(context.Context) error) (*Process, error) {
	if parent == nil {
		return nil, &ConfigError{Field: "parent", Reason: "must not be nil"}
	}
	if start == nil {
		return nil, &ConfigError{Field: "start", Reason: "must not be nil"}
	}
	ctx, stop := context.WithCancel(parent)
	// Cancellation requests retirement; only the callback's return proves it.
	process := &Process{stop: stop, finished: make(chan struct{})}
	go func() {
		defer close(process.finished)
		defer stop()
		process.result = start(ctx)
	}()
	return process, nil
}

// Wait returns the callback's error after it exits. Cancellation of ctx
// bounds this wait only; the result remains available to other waiters.
func (process *Process) Wait(ctx context.Context) error {
	if ctx == nil {
		return &ConfigError{Field: "ctx", Reason: "must not be nil"}
	}
	if process == nil || process.finished == nil {
		return &ConfigError{Field: "process", Reason: "must be returned by Run"}
	}
	select {
	case <-process.finished:
		return process.result
	case <-ctx.Done():
		select {
		case <-process.finished:
			return process.result
		default:
			return context.Cause(ctx)
		}
	}
}

// Stop requests cooperative cancellation and waits as in Wait. An expired
// wait does not mean the callback has stopped; use a fresh bound to rejoin.
func (process *Process) Stop(ctx context.Context) error {
	if ctx == nil {
		return &ConfigError{Field: "ctx", Reason: "must not be nil"}
	}
	if process == nil || process.stop == nil {
		return &ConfigError{Field: "process", Reason: "must be returned by Run"}
	}
	process.stop()
	return process.Wait(ctx)
}

// AwaitProbe checks immediately and retries false, nil after interval until
// the caller's predicate matches. probe owns the meaning of readiness, must
// honor its context, and runs synchronously. An error stops polling.
// ctx must have a deadline. Process exit interrupts an in-flight check and
// returns ErrExited joined with any runtime error. A match does not assert
// future availability, consume the result, or stop the process.
func AwaitProbe(ctx context.Context, process *Process, interval time.Duration, probe func(context.Context) (bool, error)) error {
	if ctx == nil {
		return &ConfigError{Field: "ctx", Reason: "must not be nil"}
	}
	if _, ok := ctx.Deadline(); !ok {
		return &ConfigError{Field: "ctx", Reason: "requires a deadline"}
	}
	if process == nil || process.finished == nil {
		return &ConfigError{Field: "process", Reason: "must be returned by Run"}
	}
	if interval <= 0 {
		return &ConfigError{Field: "interval", Reason: "must be positive"}
	}
	if probe == nil {
		return &ConfigError{Field: "probe", Reason: "must not be nil"}
	}

	active, cancel := context.WithCancel(ctx)
	// A pending HTTP check must wake up even if the role exits while the
	// handler is blocked. Join this watcher before returning to the caller.
	joined := make(chan struct{})
	go func() {
		defer close(joined)
		select {
		case <-process.finished:
			cancel()
		case <-active.Done():
		}
	}()
	defer func() {
		cancel()
		<-joined
	}()
	for {
		if err := probeInterrupted(ctx, process); err != nil {
			return err
		}
		ready, err := probe(active)
		if interrupted := probeInterrupted(ctx, process); interrupted != nil {
			return interrupted
		}
		if err != nil || ready {
			return err
		}

		timer := time.NewTimer(interval)
		select {
		case <-timer.C:
		case <-active.Done():
			timer.Stop()
		}
	}
}

func probeInterrupted(ctx context.Context, process *Process) error {
	select {
	case <-process.finished:
		return errors.Join(ErrExited, process.result)
	default:
		return context.Cause(ctx)
	}
}
