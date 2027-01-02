package service

import (
	"context"
	"errors"

	"github.com/faustbrian/go-service/v3/serverhttp"
)

// GoHTTP supervises an unused server built with serverhttp.WithHandlerJoin(true)
// as one task under [Service.Go] naming, state and capacity rules. On rejection
// the caller still owns the server. Success transfers serving and cleanup to
// the service, without changing middleware or request contexts.
//
// On serving failure or an unexpected exit, the optional onFailure hook runs
// after readiness withdrawal and before this task cancels the service or
// force-closes connections. It must return promptly and must not wait for
// shutdown. Run may have already forced a close on shutdown timeout. A panic
// in the hook becomes a PanicError and does not skip cleanup.
//
// A failure begins drain before joining handlers. A Shutdown deadline bounds
// only its caller: components cannot stop until all admitted handlers and
// middleware return. Hijacked connections and application-spawned work remain
// caller-owned. Use [Wait] or [Service.Shutdown] to finish retirement.
func (service *Service) GoHTTP(name string, server *serverhttp.Server, onFailure func()) error {
	if server == nil || server.HandlersDone() == nil {
		return &ConfigError{Field: "server", Reason: "requires a server with handler joining enabled"}
	}

	beforeFailureClose := func() {
		_ = service.Drain()
		if onFailure != nil {
			onFailure()
		}
	}
	stopped := func(err error) {
		if err != nil {
			service.cancelWithCause(&ComponentError{Component: name, Operation: "run", Err: err})
		}
	}
	return service.Go(name, func(ctx context.Context) error {
		return runJoinedHTTP(ctx, name, server, beforeFailureClose, stopped)
	})
}

// Report serving termination before joining so the outer shutdown allowance
// starts even while a handler finalizer is still using a component.
func runJoinedHTTP(
	ctx context.Context,
	name string,
	server *serverhttp.Server,
	beforeFailureClose func(),
	stopped func(error),
) error {
	runErr := invoke(name, "run", server.Run, ctx)
	if runErr == nil && ctx.Err() == nil {
		runErr = errors.New("business HTTP stopped before cancellation")
	}
	if runErr != nil && beforeFailureClose != nil {
		hookErr := invoke(name, "on failure", func(context.Context) error {
			beforeFailureClose()
			return nil
		}, ctx)
		runErr = errors.Join(runErr, hookErr)
	}
	closeErr := invoke(name, "close", func(context.Context) error {
		return server.Close()
	}, ctx)
	failure := errors.Join(runErr, closeErr)
	stopped(failure)
	// The task owns every admitted call. Only the shutdown waiter, never
	// this join, may leave on its deadline.
	<-server.HandlersDone()
	return failure
}
