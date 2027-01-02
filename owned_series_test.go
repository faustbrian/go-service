package service_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/faustbrian/go-service/v3"
)

func TestOwnedSeriesDrainsBeforeRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		entered, release := make(chan struct{}, 2), make(chan struct{})
		closing, finish := make(chan struct{}), make(chan struct{})
		failure := errors.New("provider shutdown")
		opens := 0
		var series *service.OwnedSeries[int]
		var err error
		series, err = service.NewOwnedSeries(service.OwnedConfig[int]{
			Name: "verification",
			Open: func(ctx context.Context) (int, error) {
				if _, err := series.Current(); !errors.Is(err, service.ErrResourceNotStarted) {
					t.Errorf("premature publication: %v", err)
				}
				opens++
				return opens, nil
			},
			Close: func(ctx context.Context, id int) error {
				if err := series.Component().Start(ctx); !errors.Is(err, service.ErrResourceAlreadyStarted) {
					t.Errorf("overlapping acquisition: %v", err)
				}
				if id == 1 {
					close(closing)
					<-finish
					return failure
				}
				return nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		lifecycle := series.Component()
		if err := lifecycle.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		finished := make(chan error, 2)
		for range 2 {
			go func() {
				finished <- series.Use(t.Context(), func(ctx context.Context, n int) error {
					entered <- struct{}{}
					<-release
					if n != 1 {
						t.Errorf("admitted generation: %d", n)
					}
					return context.Canceled
				})
			}()
		}
		<-entered
		<-entered
		stopped := make(chan error, 2)
		go func() { stopped <- lifecycle.Stop(t.Context()) }()
		synctest.Wait()
		if err := series.Use(t.Context(), func(context.Context, int) error { t.Error("late call"); return nil }); !errors.Is(err, service.ErrResourceClosed) {
			t.Fatalf("withdrawn: %v", err)
		}
		waiter, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := lifecycle.Stop(waiter); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("second stop: %v", err)
		}
		if err := lifecycle.Start(t.Context()); !errors.Is(err, service.ErrResourceAlreadyStarted) {
			t.Fatalf("reopened before drain: %v", err)
		}
		close(release)
		for range 2 {
			if err := <-finished; !errors.Is(err, context.Canceled) {
				t.Fatalf("operation: %v", err)
			}
		}
		<-closing
		go func() { stopped <- lifecycle.Stop(t.Context()) }()
		synctest.Wait()
		if opens != 1 || len(stopped) != 0 {
			t.Fatal("cleanup returned before physical close")
		}
		close(finish)
		for range 2 {
			if err := <-stopped; !errors.Is(err, failure) {
				t.Fatalf("retirement: %v", err)
			}
		}
		if err := lifecycle.Stop(t.Context()); err != nil {
			t.Fatalf("idle stop: %v", err)
		}
		if err := lifecycle.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		if n, err := series.Current(); n != 2 || err != nil {
			t.Fatalf("restart: %d, %v", n, err)
		}
		if err := lifecycle.Stop(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
}

func TestOwnedSeriesDiscardsLateOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		entered, closing, resume := make(chan struct{}), make(chan struct{}), make(chan struct{})
		opens := 0
		series, err := service.NewOwnedSeries(service.OwnedConfig[*ownedResource]{
			Name: "pool",
			Open: func(ctx context.Context) (*ownedResource, error) {
				opens++
				resource := &ownedResource{id: opens}
				if opens == 1 {
					close(entered)
					<-ctx.Done()
					resource.close = func(context.Context) error { close(closing); <-resume; return nil }
				}
				return resource, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		lifecycle := series.Component()
		opened, stopped := make(chan error, 1), make(chan error, 1)
		go func() { opened <- lifecycle.Start(t.Context()) }()
		<-entered
		go func() { stopped <- lifecycle.Stop(t.Context()) }()
		<-closing
		if _, err := series.Current(); !errors.Is(err, service.ErrResourceClosed) {
			t.Fatalf("discard published a resource: %v", err)
		}
		if err := lifecycle.Start(t.Context()); !errors.Is(err, service.ErrResourceAlreadyStarted) {
			t.Fatalf("restart overlapped disposal: %v", err)
		}
		close(resume)
		if err := <-opened; !errors.Is(err, service.ErrResourceClosed) {
			t.Fatalf("unpublished open: %v", err)
		}
		if err := <-stopped; err != nil {
			t.Fatal(err)
		}
		if err := lifecycle.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		resource, err := series.Current()
		if err != nil || resource.id != 2 {
			t.Fatalf("fresh admission: %v %v", resource, err)
		}
		if err := lifecycle.Stop(t.Context()); err != nil || resource.closes.Load() != 1 {
			t.Fatalf("retirement: %v", err)
		}
	})
}

func TestOwnedSeriesRejectsInvalidInputsAndRetriesOpen(t *testing.T) {
	t.Parallel()
	if _, err := service.NewOwnedSeries(service.OwnedConfig[int]{}); !errors.Is(err, service.ErrInvalidConfig) {
		t.Fatalf("invalid configuration: %v", err)
	}
	failure := errors.New("connection refused")
	acquired := false
	owner, err := service.NewOwnedSeries(service.OwnedConfig[int]{
		Name: "sender",
		Open: func(context.Context) (int, error) {
			if !acquired {
				return 0, failure
			}
			return 1, nil
		},
		Close: func(context.Context, int) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	control := owner.Component()
	var absent context.Context
	if err := control.Stop(absent); !errors.Is(err, service.ErrInvalidConfig) {
		t.Fatalf("missing context: %v", err)
	}
	if err := control.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := control.Start(t.Context()); !errors.Is(err, failure) {
		t.Fatalf("acquisition failure: %v", err)
	}
	if _, err := owner.Current(); !errors.Is(err, service.ErrResourceNotStarted) {
		t.Fatalf("failed generation retained: %v", err)
	}
	acquired = true
	if err := control.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := owner.Use(t.Context(), func(ctx context.Context, n int) error {
		return owner.Use(ctx, func(_ context.Context, other int) error {
			if n != other {
				t.Error("nested admission changed generations")
			}
			return nil
		})
	}); err != nil {
		t.Fatal(err)
	}
	if err := control.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestOwnedSeriesKeepsTheReplacementWhilePreviousWaitersReturn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		closing, resume := make(chan struct{}), make(chan struct{})
		failure := errors.New("old cache cleanup")
		acquisitions := 0
		series, err := service.NewOwnedSeries(service.OwnedConfig[*ownedResource]{
			Name: "cache",
			Open: func(context.Context) (*ownedResource, error) {
				acquisitions++
				cache := &ownedResource{id: acquisitions}
				if cache.id == 1 {
					cache.close = func(context.Context) error {
						close(closing)
						<-resume
						return failure
					}
				}
				return cache, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		component := series.Component()
		if err := component.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		const pending = 32
		results := make(chan error, pending+1)
		stop := func() { results <- component.Stop(t.Context()) }
		go stop()
		<-closing
		for range pending {
			go stop()
		}
		synctest.Wait()
		close(resume)
		if err := <-results; !errors.Is(err, failure) {
			t.Fatalf("first close: %v", err)
		}
		if err := component.Start(t.Context()); err != nil {
			t.Fatalf("replacement: %v", err)
		}
		for range pending {
			if err := <-results; !errors.Is(err, failure) {
				t.Errorf("previous waiter: %v", err)
			}
		}
		cache, err := series.Current()
		if err != nil || cache.id != 2 {
			t.Fatalf("replacement was lost: %v, %v", cache, err)
		}
		if err := component.Stop(t.Context()); err != nil || cache.closes.Load() != 1 {
			t.Fatalf("replacement shutdown: %v, releases: %d", err, cache.closes.Load())
		}
	})
}

func TestReplaceableSeriesRetiresBlockedOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		entered, resume := make(chan struct{}), make(chan struct{})
		first, next := &ownedResource{id: 1}, &ownedResource{id: 2}
		calls := 0
		series, err := service.NewReplaceableSeries(service.OwnedConfig[*ownedResource]{
			Name: "transport",
			Open: func(context.Context) (*ownedResource, error) {
				calls++
				if calls == 1 {
					close(entered)
					<-resume
					return first, nil
				}
				return next, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		role := series.Component()
		started := make(chan error, 1)
		go func() { started <- role.Start(t.Context()) }()
		<-entered
		if err := role.Start(t.Context()); !errors.Is(err, service.ErrResourceAlreadyStarted) {
			t.Fatalf("duplicate open: %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := role.Stop(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("stop during acquisition: %v", err)
		}
		if err := role.Start(t.Context()); err != nil {
			t.Fatalf("replacement while opening: %v", err)
		}
		close(resume)
		if err := <-started; !errors.Is(err, service.ErrResourceClosed) || first.closes.Load() != 1 {
			t.Fatalf("late acquisition: %v, closes %d", err, first.closes.Load())
		}
		if current, err := series.Current(); err != nil || current != next || next.closes.Load() != 0 {
			t.Fatalf("successor: %v, %v", current, err)
		}
		if err := role.Stop(t.Context()); err != nil || next.closes.Load() != 1 {
			t.Fatalf("successor cleanup: %v, closes %d", err, next.closes.Load())
		}
	})
}

func TestReplaceableSeriesIsolatesClosingGeneration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		closing, finish := make(chan struct{}), make(chan struct{})
		failure := errors.New("retired transport")
		first := &ownedResource{close: func(context.Context) error {
			close(closing)
			<-finish
			return failure
		}}
		next := &ownedResource{id: 2}
		resources := []*ownedResource{first, next}
		series, err := service.NewReplaceableSeries(service.OwnedConfig[*ownedResource]{
			Name: "transport",
			Open: func(context.Context) (*ownedResource, error) {
				resource := resources[0]
				resources = resources[1:]
				return resource, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		role := series.Component()
		if err := role.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		stopped := make(chan error, 1)
		go func() { stopped <- role.Stop(t.Context()) }()
		<-closing
		if err := role.Stop(t.Context()); err != nil {
			t.Fatalf("idle stop: %v", err)
		}
		if err := role.Start(t.Context()); err != nil {
			t.Fatalf("replacement during close: %v", err)
		}
		close(finish)
		if err := <-stopped; !errors.Is(err, failure) || first.closes.Load() != 1 {
			t.Fatalf("retired close: %v", err)
		}
		if err := series.Use(t.Context(), func(_ context.Context, selected *ownedResource) error {
			if selected != next || selected.closes.Load() != 0 {
				t.Fatal("wrong resource after predecessor close")
			}
			return nil
		}); err != nil {
			t.Fatalf("successor use: %v", err)
		}
		if err := role.Stop(t.Context()); err != nil || next.closes.Load() != 1 {
			t.Fatalf("successor close: %v", err)
		}
	})
}
