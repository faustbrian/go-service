# Deterministic testing

[Documentation map](index.md) · [Repository README](../README.md)
[Next: Contributor checks](../CONTRIBUTING.md#verification)

`servicetest` provides synchronization primitives for lifecycle tests without
fixed startup sleeps.

`Barrier` has explicit entered and release edges, supports any number of
concurrent waiters, propagates context cancellation causes, and has a safe zero
value. Use it to stop a component at a precise transition before starting a
concurrent drain or shutdown call.

`NewComponent` creates a normal `service.Component` with optional start and
stop barriers, injected failures, and a concurrent event recorder. `Recorder`
returns immutable snapshots so assertions cannot mutate recorded state.

`Probe` invokes an HTTP handler and returns status, cloned headers, and a
strictly bounded body. The hard 16 MiB capture ceiling prevents a mistaken
test handler from allocating an unbounded retained result. Bytes past the
requested limit are discarded during each write, not buffered and truncated
afterward.

`scripts/check.sh` runs the repository checks with tools pinned in
`tools/go.mod`. Root architecture tests use `go list` and
Go's parser to enforce the exact allowed production dependency graph and reject
`init` functions. A package cannot silently acquire an optional SDK, another
runtime concern, or import-time side effect while the complete gate remains
green.

`scripts/check.sh` checks the isolated `compatibility` module as an
independent module, with race detection and govulncheck; the module minimum
remains Go 1.27.0. The selected root lifecycle race is not
proof of every composed service. See [contributing](../CONTRIBUTING.md#verification)
for the durability service requirements.

`make -f verification/package.mk kubernetes` is the explicit
disposable-cluster lifecycle gate. It is not
part of the routine package check because it requires Docker, downloads a
checksum-pinned kind binary, and creates a temporary Kubernetes cluster. A pass
atomically records input-fingerprinted evidence under
`.artifacts/kubernetes/report.json`; interrupted or failed runs do
not replace the last complete report.

The health concurrency regression runs inside a `testing/synctest` bubble. It
counts scheduled check goroutines at the saturation boundary and the bubble
cannot finish while a package-owned goroutine remains unjoined. Real-listener
tests explicitly close response bodies and verify graceful, forced, active,
and pre-run listener closure.

```go
var start servicetest.Barrier
component, _ := servicetest.NewComponent(servicetest.ComponentConfig{
    Name:         "worker",
    StartBarrier: &start,
})
go runtime.Start(ctx)
<-start.Entered()
// Assert the service is starting, then choose the next transition.
start.Release()
```

## Foreground roles

Use `Run` for one context-aware callback. Its `Process` owns the run, not
your listener or pool. Calling `Stop` requests cancellation and waits for
the callback's result. A timeout is not proof of retirement: retain the
dependencies and use `Wait` again with a fresh budget. Start cleanup with
a separate bound even when the readiness deadline has already expired.

`AwaitProbe` observes a running callback. Pass a context with a deadline,
a positive retry interval, and a synchronous check that respects the
supplied context. Return false and no error for a transient state, true
for an exact match, or an error for a terminal failure. A successful
probe establishes one observation, not ongoing readiness. Exit before
the match yields `ErrExited` and preserves the callback's error. It
does not consume the result. Probe code owns response bodies and decides
which status, body and dependency state are acceptable for each role.
Neither helper can force an uncooperative callback to return.
