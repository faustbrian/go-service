package service

import (
	"context"
	"sync/atomic"
)

// OwnedSeries owns successive generations of one resource. It admits calls
// through the selected Owned and never transfers a call to a later generation.
// Construct with NewOwnedSeries or NewReplaceableSeries. Do not copy after first use.
type OwnedSeries[R any] struct {
	// The template is validated and never started. It supplies the normal
	// admission errors when no generation is selected.
	template     *Owned[R]
	active       atomic.Pointer[Owned[R]]
	detachOnStop bool
}

// NewOwnedSeries validates config like NewOwned. Use it for components that
// must support a fresh Start after Stop. It does not restart a Service.
func NewOwnedSeries[R any](config OwnedConfig[R]) (*OwnedSeries[R], error) {
	template, err := NewOwned(config)
	if err != nil {
		return nil, err
	}
	return &OwnedSeries[R]{template: template}, nil
}

// NewReplaceableSeries permits a fresh Start as soon as Stop deselects the
// previous generation. Use it only when each generation owns independent
// resources. Open, Use and Close may overlap across generations. Stop still
// drains the calls it owns, but a later Stop cannot join a detached generation:
// it stops the replacement if one exists, otherwise it returns nil.
func NewReplaceableSeries[R any](config OwnedConfig[R]) (*OwnedSeries[R], error) {
	series, err := NewOwnedSeries(config)
	if err != nil {
		return nil, err
	}
	series.detachOnStop = true
	return series, nil
}

// Component returns callbacks for the selected generation. Start rejects
// an opening or active generation with ErrResourceAlreadyStarted. An idle
// Stop is harmless and does not replay a previous generation's error.
// By default concurrent stops join retirement and Start rejects replacement
// until cleanup returns, even when a waiter cancels. NewReplaceableSeries
// instead removes the selection at the beginning of Stop.
func (series *OwnedSeries[R]) Component() Component {
	return Component{Name: series.template.name, Start: series.start, Stop: series.stop}
}

// Current returns the selected generation's borrowed snapshot, not a lease.
// An idle series returns ErrResourceNotStarted.
func (series *OwnedSeries[R]) Current() (R, error) {
	return series.selected().Current()
}

// Use protects a synchronous call exactly as Owned.Use does. Do not wait
// for Stop from an Open, Close or Use callback on this same series.
func (series *OwnedSeries[R]) Use(ctx context.Context, fn func(context.Context, R) error) error {
	return series.selected().Use(ctx, fn)
}

func (series *OwnedSeries[R]) selected() *Owned[R] {
	if current := series.active.Load(); current != nil {
		return current
	}
	return series.template
}

func (series *OwnedSeries[R]) start(ctx context.Context) error {
	source := series.template
	generation := &Owned[R]{name: source.name, open: source.open, close: source.close, timeout: source.timeout}
	if !series.active.CompareAndSwap(nil, generation) {
		return ErrResourceAlreadyStarted
	}
	err := generation.start(ctx)
	if err != nil {
		series.active.CompareAndSwap(generation, nil)
	}
	return err
}

func (series *OwnedSeries[R]) stop(ctx context.Context) error {
	if ctx == nil {
		return &ConfigError{Field: "ctx", Reason: "must not be nil"}
	}
	if series.detachOnStop {
		current := series.active.Swap(nil)
		if current == nil {
			return nil
		}
		return current.stop(ctx)
	}
	current := series.active.Load()
	if current == nil {
		return nil
	}
	err := current.stop(ctx)
	// A canceled waiter can leave while another goroutine still owns
	// cleanup. Only the generation's completion permits replacement.
	current.mu.RLock()
	done := current.stopDone
	current.mu.RUnlock()
	select {
	case <-done:
		series.active.CompareAndSwap(current, nil)
	default:
	}
	return err
}
