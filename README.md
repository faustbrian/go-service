# service

[![CI](https://github.com/faustbrian/go-service/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/faustbrian/go-service/actions/workflows/ci.yml)
[![Documentation](https://img.shields.io/badge/docs-adoption_and_API-blue)](docs/index.md)
[![Go Reference](https://pkg.go.dev/badge/github.com/faustbrian/go-service/v3.svg)](https://pkg.go.dev/github.com/faustbrian/go-service/v3)
[![Release](https://img.shields.io/github/v/release/faustbrian/go-service?sort=semver)](https://github.com/faustbrian/go-service/releases)
[![Go](https://img.shields.io/badge/go-1.27.0-00ADD8?logo=go)](https://go.dev/)
[![License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

`service` is a standard-library-first runtime foundation for independently
deployed Go services. It coordinates lifecycle, HTTP serving, probes, and
cross-cutting hooks without choosing an application architecture, router,
logger backend, telemetry SDK, queue, database, or configuration source.

The cohesive API starts its stable release history at `v1.0.0`. Use it when
your application needs explicit startup, probes, supervision, and bounded
shutdown across caller-owned resources. Use plain `net/http` or your existing
runtime when it already owns those concerns; `service` is not a framework,
protocol implementation, durable queue, or dependency-injection container.

## Install

The v3 module requires Go 1.27.0 or later. Pin it, for example
`go get github.com/faustbrian/go-service/v3@v3.10.0`. Subpackages share that
module. v3 is the supported line; see [adoption](docs/adoption.md#migrating-to-v3)
to migrate from v2. The nested integration, compatibility, and benchmark
modules are non-releasable engineering fixtures, not additional application
dependencies.

See [compatibility](docs/compatibility.md) and [migration](docs/migration.md).

## Design

- Every goroutine has an owner, cancellation path, and join path.
- Startup is ordered; rollback and shutdown are reverse ordered and bounded.
- Lifecycle states and failure causes are explicit and observable.
- Runtime observation identities are bounded before execution.
- Each subpackage is independently importable and has no initialization side
  effects.
- Optional integrations accept caller-owned values and never own exporters,
  logging handlers, or configuration loading.

See [architecture](docs/architecture.md) and
[lifecycle and ownership](docs/lifecycle.md) for the complete contract.
The [adoption guides](docs/adoption.md) map each supported service shape to a
runnable program under `examples`.

Start with the [documentation map](docs/index.md) for adoption, operations,
troubleshooting, examples, and contributor routes.

Reference documentation includes the [API index](docs/api.md),
[Kubernetes operations](docs/kubernetes.md), [migration](docs/migration.md),
[security](docs/security.md), [performance](docs/performance.md), and current
[hardening evidence](docs/hardening.md). Operational integrations are covered
by [runtime observability](docs/observability.md) and
[maintenance mode](docs/maintenance.md). Explicit owned policy construction,
execution scope, lifecycle, and diagnostics are covered by
[resilience composition](docs/resilience.md). The
[release evidence matrix](docs/evidence.md) maps every material promise to
implementation, tests, and public contracts.

## Package surface

| Package | Responsibility |
| --- | --- |
| `service` | Typed commands, cohesive construction, lifecycle, signals, supervision, and ordered cleanup |
| `serverhttp` | Secure HTTP defaults, serving, draining, and middleware |
| `healthhttp` | Startup, liveness, readiness, and dependency checks |
| `integration` | Dependency-neutral hooks for caller-owned facilities |
| `servicetest` | Deterministic lifecycle and probe test utilities |

## Five-minute service

```go
package main

import (
    "context"
    "os"

    "github.com/faustbrian/go-service/v3"
)

func main() {
    os.Exit(service.Main(service.Definition{
        Identity: service.Identity{Name: "worker"},
        Commands: service.Commands{
            Worker: service.CommandFor(service.CommandSpec[struct{}]{
                Name: "worker",
                Kind: service.CommandKindLongRunning,
                Load: func(
                    context.Context,
                    service.Invocation,
                ) (struct{}, error) {
                    return struct{}{}, nil
                },
                Build: func(
                    context.Context,
                    service.BuildContext,
                    struct{},
                ) (service.Plan, error) {
                    return service.Plan{Tasks: []service.Task{{
                        Name: "worker",
                        Run: func(ctx context.Context) error {
                            <-ctx.Done()

                            return context.Cause(ctx)
                        },
                    }}}, nil
                },
            }),
        },
    }))
}
```

Save this as `main.go`, run `go mod init example`, install the released module
[as above](#install), and run it with `go run .`. Send
SIGINT or SIGTERM to stop it. Long-running commands expose `/livez`,
`/startupz`, and `/readyz` on `127.0.0.1:8081` by default. Startup follows
registration order. Failed startup rolls back only transferred components.
Shutdown withdraws readiness, joins supervised tasks, and then stops components
in reverse order. The lower-level `New`, `Run`, and `Wait` APIs remain available
for direct lifecycle composition.

Set `Plan.ShutdownTimeout` when a selected command needs a different total
post-start cleanup allowance. Zero keeps 30 seconds; negative values are invalid
before resources are acquired. The allowance begins when shutdown starts and
is shared by supervised-task joining and reverse-order component cleanup.
It does not change the separate startup-rollback or HTTP drain limits, and it
bounds waiting rather than forcibly terminating application callbacks. Align
the process allowance with the HTTP/queue cleanup limits and the orchestrator's
termination grace when adopting a nondefault value.

Set `Plan.ComponentStopTimeout` to give component cleanup its own phase budget.
`ShutdownTimeout` then bounds only admission closure, cancellation and the join
of tasks and business HTTP; component stops share one fresh
`ComponentStopTimeout` deadline from the first `Stop`. The longest wait becomes
the sum of both values, so size the orchestrator grace for it. A join that
exhausts `ShutdownTimeout` still reports a shutdown timeout without granting the
component budget. Zero keeps the single total allowance.

`Plan.StartupTimeout` and `Plan.RollbackTimeout` select the startup budgets of
the low-level `Config`. Every component `Start` shares the startup deadline;
after a failed or canceled start, the already started components stop under
the rollback deadline, measured from the failure. Zero keeps 30 seconds for
each. Rollback happens before tasks run, so `ShutdownTimeout` and
`ComponentStopTimeout` never bound it.

`NewOwned` builds a component for one lifecycle-owned resource: `Open` acquires
it during `Start`, `Stop` closes it once under `OwnedConfig.CloseTimeout`, and
`Current` returns it or `ErrResourceNotStarted`/`ErrResourceClosed`. A resource
whose `Open` finishes after cancellation or a concurrent `Stop` is closed rather
than leaked. Applications can wrap these sentinels in their own errors.
For repeated acquisition after shutdown, `NewOwnedSeries` gives each
generation its own owner and waits for retirement before reopening.
For independent resources only, `NewReplaceableSeries` allows a new
generation to open while the old one drains. It never moves calls
between generations.
Use `owner.Use(ctx, fn)` when a call needs the resource to stay open until
it returns. Unlike `Current`, this keeps shutdown from closing the resource
during the call. To stop admitting calls and wait on a separate budget
before cleanup, call `owner.Drain(ctx)`. A canceled wait can be retried;
the component still needs `Stop` to close the resource.
See [owned resources](docs/lifecycle.md#owned-resources).

`HTTP.JoinHandlers` opts the business listener into handler completion ownership.
Readiness withdrawal rejects new handler admission; the existing HTTP task stays
owned until every admitted `ServeHTTP` returns, even after a forced socket close.
Serving failure is reported before that wait so it can initiate shutdown. A
timed-out overall wait reports incomplete cleanup without releasing dependencies
under held handlers. Application-spawned work and hijacked connections remain
caller-owned. The default remains the existing Serve-only join.

Direct `serverhttp` users can select `WithHandlerJoin(true)` and call
`CloseAdmission` during retirement, then `WaitHandlers(ctx)` before releasing
dependent resources. The complete constructed middleware stack is owned. `Run`
still joins only serving, so a listener failure can initiate bounded shutdown
while finalizers remain active. A failed wait includes `ErrHandlersUnjoined`
and the context cause; it does not release ownership, and a later wait can
establish completion. Without opt-in, `WaitHandlers` rejects the operation.
The platform's `HTTP.JoinHandlers` composes this same owner, not a second drain.

For a standalone listener on a started `Service`, use
`role.GoHTTP("http", server, nil)` with a fresh `serverhttp.Server` built with
`serverhttp.WithHandlerJoin(true)`. Registration takes one supervised task,
not a second listener. On rejection the caller still owns the server. On
success the task owns serving, connection closure and the full handler join.
The optional failure hook can mark a failed instance unhealthy before forced close.
A failure starts service cancellation without waiting for finalizers; the
supervisor still owns them when a caller's shutdown allowance expires.
Use a fresh `Shutdown` context to obtain the retained result. `Drain` alone
does not close the listener: register `server.CloseAdmission` as a component's
admission hook if the application wants admission withdrawn at that point.

Joining does not change request cancellation policy. To preserve admitted work
through process retirement while retaining native disconnect/forced-close
cancellation, select `serverhttp.WithConnContext` with
`context.WithoutCancel(ctx)` before the standard library derives the per-request
cancelable context. Do not detach `request.Context()` in a handler. Install the
application's supported request deadlines and reserve time for late finalization
and component cleanup in `Plan.ShutdownTimeout` and the orchestrator allowance.

Supplying `Definition.Observer` standardizes bounded runtime events while
retaining caller ownership of metrics and tracing. Supplying
`Definition.Maintenance.Store` adds `down`, `up`, and `status`, business
admission control, and a readiness overlay without changing liveness.

## Compatibility

Consumers should pin an exact released version. Breaking API changes require a
new major release and explicit migration guidance.

## Development

Use the toolchain in [`.go-version`](.go-version); public minima remain
Go 1.27.0. `scripts/check.sh` runs the same checks as CI for all nine modules,
which remain separate; the durability checks need PostgreSQL and Valkey and the
`integration` tag, which CI provides. See [contributing](CONTRIBUTING.md#verification)
for standalone tests, seeds versus active fuzz smoke and explicit composition
gates.

## License

MIT. See [LICENSE](LICENSE).

## Documentation

This repository's package-specific contracts and operational guidance are
indexed in the [documentation map](docs/index.md).
