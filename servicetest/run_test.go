package servicetest_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/faustbrian/go-service/v3/servicetest"
)

func TestRunRetainsFailureAndJoinsAfterWaitTimeout(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		failure := errors.New("resource still owned")
		release := make(chan struct{})
		task, err := servicetest.Run(t.Context(), func(ctx context.Context) error {
			<-ctx.Done()
			<-release
			return failure
		})
		if err != nil {
			t.Fatal(err)
		}
		wait, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := task.Stop(wait); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("early stop = %v", err)
		}
		close(release)
		for range 2 {
			if err := task.Stop(t.Context()); err != failure {
				t.Fatalf("late stop = %v", err)
			}
			if err := task.Wait(t.Context()); err != failure {
				t.Fatalf("completion = %v", err)
			}
		}
	})
}

func TestAwaitProbeTracksDependencyRecoveryAndRuntimeExit(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		exit := make(chan struct{})
		failure := errors.New("listener disappeared")
		task, err := servicetest.Run(t.Context(), func(context.Context) error {
			<-exit
			return failure
		})
		if err != nil {
			t.Fatal(err)
		}
		limit, stop := context.WithTimeout(t.Context(), time.Second)
		defer stop()
		attempts := 0
		err = servicetest.AwaitProbe(limit, task, time.Millisecond, func(ctx context.Context) (bool, error) {
			attempts++
			return attempts == 2, nil
		})
		if err != nil || attempts != 2 {
			t.Fatalf("recovery = %d, %v", attempts, err)
		}
		err = servicetest.AwaitProbe(limit, task, time.Millisecond, func(ctx context.Context) (bool, error) {
			close(exit)
			<-ctx.Done()
			return true, nil
		})
		if !errors.Is(err, servicetest.ErrExited) || !errors.Is(err, failure) {
			t.Fatalf("exit during probe = %v", err)
		}
		if task.Wait(t.Context()) != failure {
			t.Fatal("probe consumed the run result")
		}
	})
}

func TestAwaitProbeRejectsAlreadyExitedProcess(t *testing.T) {
	t.Parallel()
	task, err := servicetest.Run(t.Context(), func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := task.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := servicetest.AwaitProbe(ctx, task, time.Second, func(context.Context) (bool, error) {
		t.Fatal("probe ran after process finished")
		return true, nil
	}); !errors.Is(err, servicetest.ErrExited) {
		t.Fatalf("successful early exit = %v", err)
	}
}

func TestAwaitProbeDoesNotPollAfterCancellationOrFatalError(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		task, err := servicetest.Run(t.Context(), func(ctx context.Context) error { <-ctx.Done(); return nil })
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := task.Stop(t.Context()); err != nil {
				t.Error(err)
			}
		}()
		failure := errors.New("wrong response schema")
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		err = servicetest.AwaitProbe(ctx, task, time.Millisecond, func(context.Context) (bool, error) { return false, failure })
		if err != failure {
			t.Fatalf("status error = %v", err)
		}
		polls := 0
		err = servicetest.AwaitProbe(ctx, task, 2*time.Second, func(context.Context) (bool, error) { polls++; return false, nil })
		if !errors.Is(err, context.DeadlineExceeded) || polls != 1 {
			t.Fatalf("polls = %d, err = %v", polls, err)
		}
	})
}

func TestRunAndProbeBoundaries(t *testing.T) {
	t.Parallel()
	// A zero-value context interface is the rejected public input under test.
	var omitted context.Context
	if _, err := servicetest.Run(omitted, func(context.Context) error { return nil }); !errors.Is(err, servicetest.ErrInvalidConfig) {
		t.Fatalf("nil parent = %v", err)
	}
	if _, err := servicetest.Run(t.Context(), nil); !errors.Is(err, servicetest.ErrInvalidConfig) {
		t.Fatalf("nil callback = %v", err)
	}
	ctx, done := context.WithTimeout(t.Context(), synchronizationTimeout)
	defer done()
	called := false
	check := func(context.Context) (bool, error) { called = true; return true, nil }
	role, err := servicetest.Run(t.Context(), func(ctx context.Context) error { <-ctx.Done(); return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := role.Stop(t.Context()); err != nil {
			t.Error(err)
		}
	}()
	var zero servicetest.Process
	for name, run := range map[string]func() error{
		"nil probe context": func() error { return servicetest.AwaitProbe(omitted, role, time.Second, check) },
		"no probe deadline": func() error { return servicetest.AwaitProbe(context.Background(), role, time.Second, check) },
		"nil process":       func() error { return servicetest.AwaitProbe(ctx, nil, time.Second, check) },
		"zero interval":     func() error { return servicetest.AwaitProbe(ctx, role, 0, check) },
		"nil probe":         func() error { return servicetest.AwaitProbe(ctx, role, time.Second, nil) },
		"zero process wait": func() error { return zero.Wait(ctx) },
		"zero process stop": func() error { return zero.Stop(ctx) },
		"nil stop context":  func() error { return role.Stop(omitted) },
		"nil wait context":  func() error { return role.Wait(omitted) },
	} {
		if err := run(); !errors.Is(err, servicetest.ErrInvalidConfig) {
			t.Fatalf("%s = %v", name, err)
		}
	}
	done()
	if err := servicetest.AwaitProbe(ctx, role, time.Second, check); !errors.Is(err, context.Canceled) || called {
		t.Fatalf("canceled caller = %v, probe called: %t", err, called)
	}
}

func TestRuntimeExitInterruptsProbeBackoff(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		finished := make(chan struct{})
		task, err := servicetest.Run(t.Context(), func(context.Context) error { <-finished; return nil })
		if err != nil {
			t.Fatal(err)
		}
		limit, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		first := make(chan struct{})
		result := make(chan error, 1)
		go func() {
			result <- servicetest.AwaitProbe(limit, task, time.Hour, func(context.Context) (bool, error) {
				close(first)
				return false, nil
			})
		}()
		<-first
		synctest.Wait()
		close(finished)
		if err := <-result; !errors.Is(err, servicetest.ErrExited) || limit.Err() != nil {
			t.Fatalf("completion did not wake backoff: %v", err)
		}
	})
}
