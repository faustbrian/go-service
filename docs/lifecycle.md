# Lifecycle and ownership

[Documentation map](index.md) · [Repository README](../README.md)
[Next: Adoption examples](adoption.md)

## State model

```text
new --Start--> starting --success--> ready --Drain--> draining
                   |                    |                 |
                   | failure            `--Shutdown------|
                   v                                      v
                stopping ----------------------------> stopped
```

`new` is safe but not ready. `starting` admits no readiness traffic. `ready`
means every configured component started successfully. `draining` rejects new
readiness traffic while existing work is allowed to finish. `stopped` is
terminal and shutdown results are repeatable.

## Startup

Components start in registration order. A component becomes owned by the
runtime only after its start operation succeeds. If any start fails or panics,
the runtime cancels its service context and stops every successfully started
component in reverse order. The returned typed startup error identifies the
failed component and retains both the start failure and rollback failures.
Cancellation observed after a successful hook prevents every later component
from starting; the just-started component is included in rollback.

Component acquisition receives a context with a 30-second operation deadline
by default. `Config.StartupTimeout` overrides that deadline; zero selects the
default and a negative value is invalid. The service lifetime context remains
active after successful startup.

Rollback uses the configured bound. If a stop hook ignores cancellation,
`Start` returns a rollback timeout and the service remains `stopping`; one owned
cleanup coordinator retains the hook and a later `Shutdown` can join it.

Concurrent startup attempts do not execute a component twice. Operations that
are invalid for the current state return a typed state error.

## Draining and shutdown

Drain is an idempotent readiness transition. It invokes each successfully
started component's optional `CloseAdmission` once in reverse startup order.
Admission closure runs before service-initiated shutdown cancellation, must
return promptly, and must not wait for active work. A parent context may already
be canceled. Its failures are returned by `Drain` and retained in the final
shutdown result. Startup rollback also closes admission before component
cleanup.

Shutdown implies drain, cancels the service context with an observable cause,
joins accepted work, and stops owned components in reverse startup order. Use
the context-aware `Stop` operation to drain active permits or shut down policy
observers after accepted work joins. The caller supplies the shutdown context
and therefore owns its deadline. Concurrent shutdown callers observe the same
admission closure and terminal result, subject to their own waiting contexts.
The root signal runners and supervised-task failure coordinator use the same
ordering: transition to draining, finish the one shared admission closure, and
only then cancel accepted work.

In the cohesive runtime, business HTTP is supervised work. Cancellation closes
its listener and drains in-flight handlers alongside workers before dependency
components close. The management listener remains available until that cleanup
finishes.

Shutdown never silently converts an unbounded caller context into a bounded
one. Higher-level helpers and the HTTP runtime expose explicit timeout options
where they own the policy.

Only one cleanup coordinator runs. A shutdown caller may abandon its wait when
its context expires while cleanup remains owned and joinable by later callers.

### Component stop budget

`Plan.ComponentStopTimeout` is opt-in. With the zero value, one
`Plan.ShutdownTimeout` bounds the whole shutdown, as before. With a positive
value, shutdown has two phases:

1. Drain: `ShutdownTimeout`, measured from shutdown entry, bounds admission
   closure, service cancellation and the join of supervised tasks, including
   business HTTP drain and handler finalization.
2. Components: when that join completes in time, the first component `Stop`
   starts one shared deadline of `ComponentStopTimeout`. Every later `Stop` in
   the reverse-order sequence receives the same deadline, and the platform's
   wait extends to it.

The longest wait is `ShutdownTimeout + ComponentStopTimeout`; size the
orchestrator's termination grace for that sum. If the drain phase exhausts
`ShutdownTimeout`, shutdown returns `ShutdownTimeoutError` (exit 124) and the
component phase is not granted: late component stops receive a context with
that expired drain deadline, so `Deadline()` reports it and `Err()` is
`context.DeadlineExceeded`, as in the zero-budget path. When the component
deadline passes, shutdown reports `ShutdownTimeoutError` even if a `Stop`
returned its own error as the deadline expired. A second
termination signal cancels both phases without granting time. Startup rollback
keeps its own `RollbackTimeout`. The low-level `Service`, `Run` and `Wait`
helpers have no component budget; their caller's context bounds cleanup.

### Plan budgets at a glance

| Field | Bounds | Starts | Zero |
| --- | --- | --- | --- |
| `StartupTimeout` | every component `Start`, including platform listeners | startup entry | 30 s |
| `RollbackTimeout` | reverse `Stop` of started components after a failed or canceled start | the startup failure | 30 s |
| `ShutdownTimeout` | all post-start cleanup, or only the drain phase when `ComponentStopTimeout` is set | shutdown entry | 30 s |
| `ComponentStopTimeout` | component `Stop` after a successful start | the first component `Stop` | disabled |

Startup and rollback precede every task, so a startup failure never consumes
`ShutdownTimeout` or `ComponentStopTimeout`, and a successful start never
consumes `RollbackTimeout`.

### Owned resources

`NewOwned[R]` returns an `Owned[R]` whose `Component` plugs into
`Plan.Components` or `Config.Components`. It owns one resource for one ordered
lifecycle:

- `Start` calls `Open` outside the internal lock. A failed or panicking `Open`
  leaves the resource not started and retryable; a nil resource returns
  `ErrResourceNil`. `Start` returns `ErrResourceAlreadyStarted` while opening or
  open and `ErrResourceClosed` after withdrawal by `Drain` or `Stop`.
- If `Open` succeeds after `Start`'s context ended, or after a concurrent
  `Stop`, `Start` closes the unpublished resource with a context detached from
  that cancellation and bounded by `CloseTimeout`, and returns the cause or
  `ErrResourceClosed`. A concurrent `Stop` cancels `Open`'s context and waits
  for that discard.
- `Stop` is terminal and idempotent. The first call closes the resource with its
  context bounded by `CloseTimeout` (zero selects 30 seconds). Concurrent and
  later calls wait, within their own contexts, for that close and return its
  retained result. `Stop` before `Start` prevents a later `Start`.
- `Current` returns the resource, `ErrResourceNotStarted` before a successful
  `Start`, or `ErrResourceClosed` after withdrawal by `Drain` or `Stop`. Treat
  both errors as not ready. The resource is a snapshot, not a
  lease. Supervised tasks are joined before component stopping and can use it
  safely; business HTTP handlers are joined only with
  [`HTTP.JoinHandlers`](../README.md#five-minute-service).
- Use `owner.Use(ctx, fn)` instead of `Current` when a call can outlive
  task joining. The callback receives the original context and the resource.
  Calls can run concurrently. Do not retain the resource, spawn work that
  outlives the callback or wait for the same owner's Drain or Stop inside it. The
  callback must cooperate with cancellation. Its error or panic reaches its
  caller, not the stop waiter.
- When admission must end before cleanup, call `owner.Drain(ctx)` on the open
  owner. This rejects new calls and waits for admitted `Use` calls, not
  `Current` snapshots or Close. A canceled context still ends admission.
  If calls remain, the waiter returns the cancellation cause and another
  waiter can resume the join. Before publication (including during Open),
  Drain returns `ErrResourceNotStarted` without interfering with Start.
  Always call Stop for cleanup, even after an interrupted wait.
- The first component Stop withdraws the resource if necessary, joins active
  calls and runs Close, in that order. This prevents earlier dependencies from closing
  under unfinished work. The join holds no owner lock. An operation that
  ignores cancellation can delay cleanup indefinitely. CloseTimeout bounds
  Close, not the join; Close receives the original stop context and can
  observe an expired deadline. A canceled Service.Shutdown waiter or a later
  component Stop can return early without abandoning the underlying cleanup.
  A subsequent Shutdown can still observe the retained result.
- For a component that needs to restart, use `NewOwnedSeries` with the
  same config. The series selects a fresh terminal owner for each successful
  start. Calls selected on a retiring owner never move to its replacement.
  Stop cancels a pending open, waits for admitted calls and releases the
  resource before allowing another start. A canceled second waiter can
  return early. Close errors belong to that generation: concurrent waiters
  see them, a later idle Stop returns nil, and a fresh start is allowed
  once cleanup returns. Do not have a resource callback wait for its own
  retirement. This does not make the enclosing Service restartable.
- For independently owned clients, `NewReplaceableSeries` detaches the
  selected generation when Stop begins. Another Start can open a successor
  before the retiring factory returns or its resource closes. A second Stop
  selects only the successor, or returns nil if there is none. The original
  Stop retains its own cleanup result unless its wait was canceled. A late
  acquisition is discarded by its own owner. Dependencies must outlive
  **all** generations, including ones no longer selected. Prefer
  `NewOwnedSeries` when callbacks share state or depend on an ordered drain.
- `Owned` is terminal. After Drain withdraws an open resource or Stop begins,
  a restart needs a new `Owned`.

`Close` may be omitted when `R` implements `OwnedCloser`. Panics in `Open` or
`Close` become `PanicError`. Applications that expose their own sentinel can
return `fmt.Errorf("%w: %w", ErrClientNotStarted, err)`, which matches both.

## Supervised work

Supervised goroutines receive the service context. Returning an error before
cancellation or a non-cancellation error afterward cancels the service with a
typed cause. A result matching the canceled context's `Err` or cancellation
cause is normal completion; this permits context-aware runners to return their
usual cancellation result during graceful shutdown. Shutdown joins all
supervised work within the caller's bound. A goroutine that ignores
cancellation can make shutdown return the caller's context error, but it cannot
be abandoned or reported as joined.

`Config.MaxTasks` caps concurrently active supervised tasks. Zero selects 64;
values above the hard ceiling of 4096 are rejected. A completed task releases
its slot. Saturation returns a typed configuration error without starting an
extra goroutine.
Component and supervised-task names are runtime observation identities and
must contain at most `MaxRuntimeIdentityBytes` bytes.

## Signals

For a command that acquires resources before it can build a service,
pass its own signal channel to `SignalContext` before starting work.
A signal cancels that context with a `*SignalError`; inspect its
`Signal` field rather than parsing a message. The caller still owns
the channel and any signal registration. The watcher consumes at most
one value. It does not drain work or implement a second-signal policy.
Call the returned stop function to join it, including on early return.
Stopping observation does not cancel the context or remove its parent.
For full lifecycle supervision use the runners below instead; never have
two watchers compete for the same channel.

Signal handling is opt-in. The signal subscription is owned by the lifecycle
runner that creates it, is stopped during cleanup, and has a deterministic join
path. The first configured signal begins drain and shutdown; repeated signals
do not start overlapping shutdown sequences. A second signal cancels remaining
work immediately and the original finite cleanup deadline still bounds the
join.

`service.Run` owns its `os/signal` subscription and releases it before return.
`service.RunWithSignals` accepts a caller-owned channel and never closes or
unregisters it. Both accept an explicit shutdown timeout; zero selects the
documented 30-second default. The signal is retained as the service context's
typed cancellation cause.
Nil entries in an owned `RunConfig.Signals` slice are rejected before signal
registration. Caller-owned signal channels must be non-nil and are never
closed by the runtime.

`service.Wait` and `service.WaitWithSignals` provide the same behavior for an
already-started runtime. Use them after registering `Service.Go` tasks. This
keeps task registration explicit without causing a second startup attempt.
Both helpers also observe the service-owned context, so a supervised task
failure begins shutdown even when no process signal or parent cancellation is
received.

The cohesive `Execute` path owns its caller-supplied signal channel from command
construction through startup, runtime work, and cleanup for both long-running
and one-shot commands. The first signal cancels the current operation with a
typed `SignalError`; a second cancels remaining cleanup within the original
bound. `SIGINT` and `SIGTERM` map to exits 130 and 143 unless a cleanup failure
or deadline takes precedence.
