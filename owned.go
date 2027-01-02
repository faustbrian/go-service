package service

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"time"
)

var (
	// ErrResourceNotStarted identifies an Owned resource that has not opened yet,
	// including while Open is still running or after a failed Open.
	ErrResourceNotStarted = errors.New("owned resource not started")
	// ErrResourceAlreadyStarted identifies a Start while Open is running or the
	// resource is already open.
	ErrResourceAlreadyStarted = errors.New("owned resource already started")
	// ErrResourceClosed identifies an Owned resource withdrawn by Drain or
	// Stop. It is terminal: an Owned value is not restartable.
	ErrResourceClosed = errors.New("owned resource closed")
	// ErrResourceNil identifies an Open callback that returned a nil resource
	// without an error.
	ErrResourceNil = errors.New("owned resource open returned nil")
)

const defaultOwnedCloseTimeout = 30 * time.Second

// OwnedCloser is the close contract an Owned resource may implement instead of
// supplying OwnedConfig.Close.
type OwnedCloser interface {
	// Close releases the resource and must honor context cancellation.
	Close(context.Context) error
}

// OwnedConfig describes one lifecycle-owned resource.
type OwnedConfig[R any] struct {
	// Name is the component name; it follows Component.Name limits.
	Name string
	// Open acquires the resource. Ownership transfers to Owned only when it
	// returns a non-nil resource and a nil error; on error Open must release
	// any partial acquisition itself.
	Open func(context.Context) (R, error)
	// Close releases an opened resource. Nil selects the resource's own
	// OwnedCloser implementation; NewOwned rejects a nil Close when R does not
	// implement OwnedCloser.
	Close func(context.Context, R) error
	// CloseTimeout bounds each Close call in addition to the caller's context.
	// Zero selects 30 seconds; negative values are invalid.
	CloseTimeout time.Duration
}

type ownedState uint8

const (
	ownedNew ownedState = iota
	ownedOpening
	ownedOpen
	ownedDraining
	ownedClosed
)

// Owned holds one resource for one ordered lifecycle: new, opening, open,
// optionally draining, and closed. Its mutex is the single owner of state and
// resource; Open and Close always run outside it. Construct it with NewOwned
// and do not copy it after use.
//
// Owned is terminal: once withdrawn it never opens again, so a restart
// needs a new Owned. Current returns a borrowed snapshot, not a lease: a
// reader can still hold the resource while Stop closes it. Plan tasks are
// joined before component stopping, so they can use snapshots safely; business
// HTTP handlers are joined only when HTTP.JoinHandlers is set. Use protects
// a synchronous call when its lifetime is not otherwise joined.
type Owned[R any] struct {
	name    string
	open    func(context.Context) (R, error)
	close   func(context.Context, R) error
	timeout time.Duration

	mu         sync.RWMutex
	state      ownedState
	resource   R
	cancelOpen context.CancelCauseFunc
	stopDone   chan struct{}
	stopErr    error
	// Drain and Stop share one join. Only the last Use after withdrawal
	// closes drained, and no new call can enter once the wait begins.
	users   int
	drained chan struct{}
}

// NewOwned validates config and returns an inert Owned. Errors are
// ConfigError values matching ErrInvalidConfig.
func NewOwned[R any](config OwnedConfig[R]) (*Owned[R], error) {
	if !validRuntimeIdentity(config.Name) {
		return nil, &ConfigError{
			Field: "Name", Reason: fmt.Sprintf("must contain 1 to %d bytes", MaxRuntimeIdentityBytes),
		}
	}
	if config.Open == nil {
		return nil, &ConfigError{Field: "Open", Reason: "must not be nil"}
	}
	if config.CloseTimeout < 0 {
		return nil, &ConfigError{Field: "CloseTimeout", Reason: "must not be negative"}
	}
	closeResource := config.Close
	if closeResource == nil {
		if !reflect.TypeFor[R]().Implements(reflect.TypeFor[OwnedCloser]()) {
			return nil, &ConfigError{Field: "Close", Reason: "is required when the resource has no Close(context.Context) error method"}
		}
		closeResource = func(ctx context.Context, resource R) error {
			return any(resource).(OwnedCloser).Close(ctx)
		}
	}
	timeout := config.CloseTimeout
	if timeout == 0 {
		timeout = defaultOwnedCloseTimeout
	}

	return &Owned[R]{name: config.Name, open: config.Open, close: closeResource, timeout: timeout}, nil
}

// Component returns the lifecycle callbacks for Plan.Components or
// Config.Components. Every call returns callbacks for the same Owned state.
//
// Start rejects a nil context with ConfigError, returns ErrResourceAlreadyStarted
// while opening or open and ErrResourceClosed after withdrawal. A failed Open
// leaves the resource not started and may be retried. When Open succeeds after its
// context ended or after a concurrent Stop, Start closes the unpublished
// resource itself and returns the cancellation cause or ErrResourceClosed,
// joined with any close failure.
//
// Stop is idempotent and terminal. The first call closes an open resource with
// its context bounded by CloseTimeout. It withdraws the resource and joins
// admitted Use calls before Close, even if the stop context expires during
// the join. Stop before Start prevents acquisition. Stop during Open cancels
// its context and waits for Start to discard
// any resource it acquired. Concurrent and repeated calls wait, within their
// own contexts, for that one close and return its retained result.
func (owned *Owned[R]) Component() Component {
	return Component{Name: owned.name, Start: owned.start, Stop: owned.stop}
}

// Current returns the open resource. It returns ErrResourceNotStarted before a
// successful Start and ErrResourceClosed after withdrawal by Drain or Stop,
// with the zero R.
// Applications can wrap these sentinels and still match them with errors.Is.
func (owned *Owned[R]) Current() (R, error) {
	owned.mu.RLock()
	defer owned.mu.RUnlock()

	return owned.currentLocked()
}

// Use calls fn once with the open resource and returns its error unchanged.
// Admission has the same lifecycle errors as Current. A nil context or
// callback returns ErrInvalidConfig. An ended context prevents admission;
// cancellation during fn is cooperative. Panics propagate after release.
//
// Concurrent calls may overlap. The resource must support that use and must
// not escape the callback. Do not wait for Drain or Stop from within fn: both
// wait for admitted calls. Only Stop reports the close result.
func (owned *Owned[R]) Use(ctx context.Context, fn func(context.Context, R) error) error {
	if ctx == nil {
		return &ConfigError{Field: "ctx", Reason: "must not be nil"}
	}
	if fn == nil {
		return &ConfigError{Field: "fn", Reason: "must not be nil"}
	}
	if err := context.Cause(ctx); err != nil {
		return err
	}
	owned.mu.Lock()
	resource, err := owned.currentLocked()
	if err != nil {
		owned.mu.Unlock()
		return err
	}
	owned.users++
	owned.mu.Unlock()

	defer owned.release()
	return fn(ctx, resource)
}

func (owned *Owned[R]) release() {
	owned.mu.Lock()
	defer owned.mu.Unlock()

	owned.users--
	if owned.users == 0 && owned.drained != nil {
		close(owned.drained)
	}
}

// Drain withdraws an open resource from Current and Use and waits for admitted
// Use calls to finish, not for Close. It does not track earlier Current snapshots.
// Even an ended context withdraws the resource. If calls remain, cancellation
// ends only this wait with context.Cause(ctx); Drain can be retried. Call the
// component's Stop to close the resource even if Drain timed out. A concurrent
// Stop still joins all calls before closing and retains its own result.
//
// Before a successful Start, including during Open, Drain returns
// ErrResourceNotStarted without changing the lifecycle. After Stop begins,
// Drain still waits only for Use calls. A nil context returns ErrInvalidConfig.
func (owned *Owned[R]) Drain(ctx context.Context) error {
	if ctx == nil {
		return &ConfigError{Field: "ctx", Reason: "must not be nil"}
	}
	owned.mu.Lock()
	switch owned.state {
	case ownedNew, ownedOpening:
		owned.mu.Unlock()
		return ErrResourceNotStarted
	case ownedOpen:
		owned.state = ownedDraining
	case ownedDraining, ownedClosed:
		// Admission has already ended. Join the same calls, not Close.
	}
	drained := owned.drainLocked()
	owned.mu.Unlock()

	return waitOwned(ctx, drained)
}

// The caller has stopped admission under mu. An idle resource needs no waiter.
func (owned *Owned[R]) drainLocked() <-chan struct{} {
	if owned.users == 0 {
		return nil
	}
	if owned.drained == nil {
		owned.drained = make(chan struct{})
	}
	return owned.drained
}

func (owned *Owned[R]) currentLocked() (R, error) {
	if owned.state == ownedOpen {
		return owned.resource, nil
	}
	var zero R
	if owned.state == ownedDraining || owned.state == ownedClosed {
		return zero, ErrResourceClosed
	}
	return zero, ErrResourceNotStarted
}

func (owned *Owned[R]) start(ctx context.Context) error {
	if ctx == nil {
		return &ConfigError{Field: "ctx", Reason: "must not be nil"}
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}

	openContext, cancelOpen := context.WithCancelCause(ctx)
	defer cancelOpen(nil)
	owned.mu.Lock()
	switch owned.state {
	case ownedNew:
		owned.state = ownedOpening
		owned.cancelOpen = cancelOpen
	case ownedOpening, ownedOpen:
		owned.mu.Unlock()
		return ErrResourceAlreadyStarted
	case ownedDraining, ownedClosed:
		owned.mu.Unlock()
		return ErrResourceClosed
	}
	owned.mu.Unlock()

	resource, err := owned.invokeOpen(openContext)
	if err == nil && nilResource(resource) {
		err = ErrResourceNil
	}

	owned.mu.Lock()
	owned.cancelOpen = nil
	stopped := owned.state == ownedClosed
	if err != nil {
		if stopped {
			// Nothing was acquired, so the waiting Stop has nothing to close.
			close(owned.stopDone)
		} else {
			owned.state = ownedNew
		}
		owned.mu.Unlock()
		return err
	}
	if !stopped && ctx.Err() == nil {
		owned.state = ownedOpen
		owned.resource = resource
		owned.mu.Unlock()
		return nil
	}
	owned.mu.Unlock()

	// The resource was never published, so no reader can hold it. Detach the
	// close from Start's cancellation so an ended context does not abandon it.
	cause := ErrResourceClosed
	if !stopped {
		cause = context.Cause(ctx)
	}
	closeErr := owned.closeWith(context.WithoutCancel(ctx), resource)

	owned.mu.Lock()
	if owned.state == ownedClosed {
		owned.stopErr = closeErr
		close(owned.stopDone)
	} else {
		owned.state = ownedNew
	}
	owned.mu.Unlock()

	return errors.Join(cause, closeErr)
}

func (owned *Owned[R]) stop(ctx context.Context) error {
	if ctx == nil {
		return &ConfigError{Field: "ctx", Reason: "must not be nil"}
	}

	owned.mu.Lock()
	switch owned.state {
	case ownedNew:
		owned.state = ownedClosed
		owned.stopDone = make(chan struct{})
		close(owned.stopDone)
		owned.mu.Unlock()
		return nil
	case ownedOpening:
		owned.state = ownedClosed
		owned.stopDone = make(chan struct{})
		// cancelOpen is nil while Start discards a resource it acquired after
		// its own context ended; that discard needs no further cancellation.
		if owned.cancelOpen != nil {
			owned.cancelOpen(ErrResourceClosed)
		}
		done := owned.stopDone
		owned.mu.Unlock()
		return owned.waitStop(ctx, done)
	case ownedClosed:
		done := owned.stopDone
		owned.mu.Unlock()
		return owned.waitStop(ctx, done)
	case ownedOpen, ownedDraining:
		// The first Stop owns cleanup even when Drain already withdrew access.
	}
	resource := owned.resource
	var zero R
	owned.resource = zero
	owned.state = ownedClosed
	owned.stopDone = make(chan struct{})
	done := owned.stopDone
	drained := owned.drainLocked()
	owned.mu.Unlock()

	// Stop owns cleanup, not its waiters. Returning before the join would
	// let the service stop earlier dependencies beneath active calls.
	if drained != nil {
		<-drained
	}
	err := owned.closeWith(ctx, resource)

	owned.mu.Lock()
	owned.stopErr = err
	close(done)
	owned.mu.Unlock()

	return err
}

func (owned *Owned[R]) waitStop(ctx context.Context, done <-chan struct{}) error {
	if err := waitOwned(ctx, done); err != nil {
		return err
	}
	owned.mu.RLock()
	defer owned.mu.RUnlock()

	return owned.stopErr
}

// Prefer completed work to a canceled wait, including when there was no work.
func waitOwned(ctx context.Context, done <-chan struct{}) error {
	if done == nil {
		return nil
	}
	select {
	case <-done:
	default:
		select {
		case <-done:
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
	return nil
}

func (owned *Owned[R]) invokeOpen(ctx context.Context) (resource R, err error) {
	defer func() {
		if value := recover(); value != nil {
			var zero R
			resource = zero
			err = &PanicError{Component: owned.name, Operation: "open", Value: value}
		}
	}()

	return owned.open(ctx)
}

func (owned *Owned[R]) closeWith(ctx context.Context, resource R) (err error) {
	bounded, cancel := context.WithTimeout(ctx, owned.timeout)
	defer cancel()
	defer func() {
		if value := recover(); value != nil {
			err = &PanicError{Component: owned.name, Operation: "close", Value: value}
		}
	}()

	return owned.close(bounded, resource)
}

func nilResource[R any](resource R) bool {
	value := reflect.ValueOf(any(resource))
	if !value.IsValid() {
		return true
	}
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}
