package service_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/faustbrian/go-service/v3"
)

func TestSignalContextDuringStartup(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		input := make(chan os.Signal, 2)
		ctx, stop, err := service.SignalContext(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		var events []string
		runtime, err := service.New(service.Config{Components: []service.Component{
			{Name: "pool", Start: func(context.Context) error { events = append(events, "acquired"); return nil }, Stop: func(context.Context) error { events = append(events, "closed"); return nil }},
			{Name: "listen", Start: func(ctx context.Context) error {
				events = append(events, "binding")
				<-ctx.Done()
				return context.Cause(ctx)
			}, Stop: func(context.Context) error { t.Error("rolled back an unstarted component"); return nil }},
		}})
		if err != nil {
			t.Fatal(err)
		}
		result := make(chan error, 1)
		go func() { result <- runtime.Start(ctx) }()
		synctest.Wait()
		input <- os.Interrupt
		input <- os.Kill
		synctest.Wait()
		var cause *service.SignalError
		if !errors.As(context.Cause(ctx), &cause) || cause.Signal != os.Interrupt || !errors.Is(cause, service.ErrSignal) {
			t.Fatal("wrong interrupt cause")
		}
		if err := <-result; !errors.Is(err, service.ErrSignal) {
			t.Fatalf("startup = %v", err)
		}
		if len(events) != 3 || events[0] != "acquired" || events[1] != "binding" || events[2] != "closed" || runtime.StartupComplete() {
			t.Fatalf("incorrect startup rollback: %v", events)
		}
		if len(input) != 1 || <-input != os.Kill {
			t.Fatal("command watcher consumed the escalation signal")
		}
	})
}

func TestSignalContextStopJoinsWithoutCanceling(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		parent, cancel := context.WithCancelCause(t.Context())
		defer cancel(nil)
		signals := make(chan os.Signal, 1)
		ctx, stop, err := service.SignalContext(parent, signals)
		if err != nil {
			t.Fatal(err)
		}
		var group sync.WaitGroup
		for range 4 {
			group.Go(stop)
		}
		group.Wait()
		signals <- os.Interrupt
		synctest.Wait()
		if ctx.Err() != nil || len(signals) != 1 {
			t.Fatal("stop consumed a signal or canceled work")
		}
		original := errors.New("source retired")
		cancel(original)
		if context.Cause(ctx) != original {
			t.Fatal("lost parent cancellation after joining the subscription")
		}
	})
}

func TestSignalContextInputsAndParent(t *testing.T) {
	t.Parallel()
	// Construction must reject the zero interface before launching the watcher.
	var omitted context.Context
	if _, _, err := service.SignalContext(omitted, make(chan os.Signal)); !errors.Is(err, service.ErrInvalidConfig) {
		t.Fatalf("nil parent = %v", err)
	}
	if _, _, err := service.SignalContext(t.Context(), nil); !errors.Is(err, service.ErrInvalidConfig) {
		t.Fatalf("nil signals = %v", err)
	}
	parent, cancel := context.WithCancelCause(t.Context())
	cause := errors.New("retained cause")
	cancel(cause)
	closed := make(chan os.Signal)
	close(closed)
	child, join, err := service.SignalContext(parent, closed)
	if err != nil {
		t.Fatal(err)
	}
	join()
	if context.Cause(child) != cause {
		t.Fatal("closed stream replaced prior parent cause")
	}
	ctx, stop, err := service.SignalContext(t.Context(), closed)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	<-ctx.Done()
	if context.Cause(ctx) != service.ErrSignal {
		t.Fatal("closed signal stream lost its sentinel")
	}
}
