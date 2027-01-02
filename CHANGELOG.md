# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

No unreleased changes.

## [3.10.0] - 2027-01-02

### Added

- `Service.GoHTTP` supervises a configured HTTP server and keeps components
  alive through handler finalization, even after a shutdown waiter times out.
  `serverhttp.Server.HandlersDone` signals completion without closing admission.

## [3.9.0] - 2027-01-02

### Added

- `Owned.Drain` withdraws a resource and lets callers retry the wait for
  active uses without closing it. Component Stop still owns cleanup.

## [3.8.0] - 2027-01-02

### Added

- `NewReplaceableSeries` lets components with independent clients open
  a replacement while the previous client is still retiring.

## [3.7.0] - 2027-01-02

### Added

- `NewOwnedSeries` selects fresh resource generations for components
  that support restart. Calls already using a resource drain before
  its replacement can open. An overlapping Stop can leave on its own
  deadline without permitting an early replacement.

## [3.6.0] - 2027-01-02

### Added

- `Owned.Use` keeps a resource open through a synchronous operation.
  Stop rejects new users immediately and delays Close until admitted
  operations finish, even if a stop waiter cancels.

## [3.5.0] - 2026-12-27

### Added

- `SignalContext` observes a caller-owned signal channel during command
  startup. The cancellation cause retains the first signal. Its stop
  function joins the watcher without interrupting a successful command.
- `servicetest.Run` starts a cooperative role and keeps its completion
  result for repeated waits. `AwaitProbe` stops retrying when the role
  exits, the probe fails or the caller's deadline expires.

### Changed

- The root module now selects `go-correlation` v1.1.4.
  Its dependency graph also selects `go-identifier/v2` v2.1.0 and
  `pgx/v5` v5.13.0. Check the selected versions when upgrading a shared
  application graph.
- Run CI with this repository's own `scripts/check.sh` and standard tools
  pinned in `tools/go.mod`: `go vet`, tests (race-enabled where they were
  before), glippy, govulncheck, gosec, gitleaks and apidiff, with PostgreSQL
  and Valkey as service containers. The repository no longer depends on
  go-library-tools; `.golib.yaml`, `modules.json`, `packages.json`, the golib
  Makefile, the cspell setup, the API baseline and the `.verification`
  evidence are removed.

## [3.4.0] - 2026-10-30

### Added

- Add `Owned`, `OwnedConfig`, `OwnedCloser` and `NewOwned`: a generic component
  for one lifecycle-owned resource with `Current`, a bounded idempotent and
  terminal close, and disposal of resources opened after cancellation or a
  concurrent `Stop`. Stable sentinels `ErrResourceNotStarted`,
  `ErrResourceAlreadyStarted`, `ErrResourceClosed` and `ErrResourceNil`
  identify its states and can be wrapped by application errors.
- Let a `Plan` give component cleanup its own phase budget with
  `ComponentStopTimeout`. `ShutdownTimeout` then bounds the task and HTTP drain,
  and component stops share one deadline from the first `Stop`. An expired
  component phase reports a shutdown timeout. Zero keeps the single total
  allowance.
- Expose the startup acquisition and failed-start rollback deadlines on `Plan`
  as `StartupTimeout` and `RollbackTimeout`. Zero keeps 30 seconds each;
  rollback never uses the shutdown or component-stop budgets.

## [3.3.0] - 2026-10-28

### Added

- Let direct `serverhttp` consumers opt into full-stack handler ownership with
  `WithHandlerJoin`, `CloseAdmission` and bounded `WaitHandlers`. Timed-out waits
  retain ownership; the platform's existing handler join uses the same owner.

### Fixed

- Preserve unexpected serving failures when cancellation wins the shutdown
  race, including failures accompanying graceful shutdown or forced close.
- Retain supervised-task failures joined with cancellation instead of treating
  the entire mixed error as a clean stop. HTTP shutdown deadlines remain failures
  even when they coincide with the parent's deadline.
- Avoid repeated visits to shared joined and slice-backed causes during
  command shutdown and exit, including the CLI error handoff.

## [3.2.0] - 2026-10-27

### Added

- Opt in to business HTTP handler joining with `HTTP.JoinHandlers`. The existing
  HTTP owner rejects new work during drain and retains dependent components
  through handler finalization, including after forced close or serving failure.
  The total wait remains bounded by the selected `Plan.ShutdownTimeout`; request
  cancellation policy and the default Serve-only join remain unchanged.

## [3.1.0] - 2026-10-27

### Added

- Let each selected `Plan` set its total post-start cleanup allowance through
  `ShutdownTimeout`. Zero retains the 30-second default; negative values fail
  before resource ownership. Startup rollback and HTTP drain limits are unchanged.

## [3.0.0] - 2026-10-22

### Changed

- Move the module to `github.com/faustbrian/go-service/v3` and build on
  `github.com/faustbrian/go-cli/v2`. `CommandSpec.Options` and
  `Invocation.Input()` use go-cli v2 types.
- Parse every definition through the canonical go-cli grammar. When no command
  declares options and no maintenance store is configured, `COMMAND --` runs
  the command, `--` alone exits 0, `COMMAND extra --help` renders help, and
  `-- COMMAND` or a bare `-` is an unknown command.
- Pin the repository toolchain to Go 1.27.3, which fixes GO-2026-6809 in
  `crypto/x509`.

### Removed

- Remove the v1 and v2 API baselines; v2 is no longer maintained.

### Fixed

- Keep the failure's own exit code (70, 75 or 124) when parent cancellation
  coincides with a failed shutdown, cleanup or startup rollback. A one-shot
  task that observed the cancellation, or a component start cancelled
  mid-startup, previously made those failures exit 0.
- Treat a stray negative-number-shaped token such as `-1` in an option-less
  definition as an argument, as the canonical grammar does.

## [2.3.0] - 2026-10-15

### Added

- Add `serverhttp.WithMaxConnections` for finite accepted-connection admission
  before request bytes, including canonical `HTTP.Options` composition and
  native TLS connections. Hijack explicitly transfers capacity and ownership.

### Changed

- Management HTTP uses the common server admission owner; remove its private
  connection wrapper so lifecycle, TLS identity and release policy have one owner.

## [2.2.0] - 2026-10-15

### Added

- Expose canonical typed command options through `Invocation.Input()` so
  configuration loaders use the CLI-owned values and provenance without
  reparsing arguments. Input remains local to each execution.

## [2.1.0] - 2026-10-15

### Added

- Add `serverhttp.WithPanicRecovery` so applications can explicitly retain
  native `net/http` connection/stream abort behavior instead of the built-in
  recovered response. Recovery remains enabled by default; opting out leaves
  panic logging and diagnostic privacy with the application.

### Documentation

- Confirm the supported `net/http` boundary with a reproducible, separately
  disclosed Service v2/Fiber architecture comparison covering realistic loads,
  memory, saturation, cancellation and lifecycle behavior.

- Clarify cooperative lifecycle deadlines, joining and resource transfer,
  maintenance disclosure and polling, probe callback bounds, and the separate
  ownership and published bindings of non-production reference fixtures.

## [2.0.0] - 2026-10-14

### Security

- Stop printing generated maintenance bypass credentials from `down --with-secret`,
  restoring the frozen no-command-secret-output policy while retaining generation,
  protected store retrieval, safe confirmation, and status reporting.

### Changed

- Move the root module and subpackage imports to `github.com/faustbrian/go-service/v2`.
  Scripts consuming generated credentials from command output must use protected
  caller-owned store retrieval or a preselected `--secret`; published v1 and the
  separately pinned nested reference cohorts remain available unchanged.

## [1.1.4] - 2026-10-08

### Security

- Adopt CLI v1.1.1's protected diagnostics for commands declaring secret
  options while retaining Service's configuration, startup, maintenance,
  signal, and cleanup exit classifications. Protected CLI errors preserve
  cause identity without exposing concrete callback causes.

### Changed

- Adopt Authorization v1.1.0's maintained HTTP adapter in the compatibility
  and HTTP reference compositions, retaining authentication ordering, tenant
  enforcement, and the existing released Service API.

## [1.1.3] - 2026-10-04

### Fixed

- Give the maintained HTTP composition fixture caller-owned client transports
  so unused speculative connections close before graceful shutdown, retaining
  request signing and the existing shutdown deadline.

### Changed

- Refresh the maintained comparison and composition dependency graphs,
  including Chi, Fiber, Queue, AWS SDK, Log v2, and Validation v2, while
  preserving the released root service API and direct runtime dependency
  versions.
- Advance immutable verification workflow pins for maintained assurance.

## [1.1.2] - 2026-10-01

### Security

- Bound maintenance snapshot reads before retaining file contents and validate
  persisted duration fields before conversion. Valid zero and seven-day values
  are unchanged; out-of-range state is rejected without returning a snapshot.
- Document the versioned service threat model and caller-owned callback,
  filesystem, transport, diagnostic, and deployment boundaries.

### Changed

- Select Adaptive Throttle v1.0.1 in the non-releasable adoption and external
  reference harnesses, retaining their public policy compositions while using
  the published resource-ownership and cancellation fixes.

## [1.1.1] - 2026-09-30

### Security

- Adopt `go-correlation` v1.1.1 for default service correlation IDs. Its
  published `go-identifier/v2` UUIDv4 generator retains classified generation
  failures without rendering entropy-reader details in the retained cause;
  service command and UUIDv4 contracts remain unchanged.

### Changed

- Require Go 1.27.0 across the repository's module language, minimum
  compatibility, development, CI, and reference platform build claims.
- Recalibrate the Go 1.27.0 reference binary ceiling while retaining the
  cohesive-over-low-level limit.

## [1.1.0] - 2026-09-09

### Changed

- Adopt the public canonical Config, Correlation, Idempotency, Kafka, Lease,
  Migrations, PostgreSQL, and Telemetry integration paths across the service
  runtime and maintained composition modules while preserving their observed
  lifecycle behavior.
- Adopt Scheduler v1.1.0 through its canonical service adapter and Validation
  v1.1.0 in the maintained compatibility and HTTP composition modules.
- Advance shared tooling and required CI enforcement to the immutable
  `go-library-tools` v1.6.2 release so this adoption batch uses proportional
  assurance and current specification governance.
- Replace universal coverage, mutation, and provenance requirements with
  risk-classified Tier A-D assurance while retaining the repository's service
  safety, concurrency, dependency, and documentation rules.
- Adopt strict retry execution and the v1.1.0 retry and rate-limit contracts in
  the maintained adoption and external-dependency compositions.
- Adopt the target-oriented `go-queue/adapters/service` module in the service
  composition harness while preserving the existing queue lifecycle contract.
- Advance shared tooling and required CI enforcement to the immutable
  `go-library-tools` v1.4.0 release and its checksum-verified cohesion contract.
- Adopt the `go-library-tools` v1.3.0 schema-v2 cohesion contract and local
  `make cohesion` gate without changing service APIs or runtime behavior.
- Pin reusable CI to the immutable v1.3.0 workflow and enforce cohesion
  metadata in the repository's required CI contract.
- Replace copied repository verification tooling with the immutable
  `go-library-tools` v1.3.0 contract while preserving package-owned evidence,
  API baselines, fixtures, benchmark harnesses, and public behavior.
- Keep clean-consumer and service-specific lifecycle verification as typed
  repository operations with task-owned temporary resources.

### Documentation

- Add clean-consumer executable recipes for a minimal real-listener HTTP
  lifecycle and an acknowledged ingester-to-processor handoff with drain and
  shutdown ownership.
- Extend the external durability receipt through queue/service-owned intake
  withdrawal, admitted-work completion, acknowledgement, and transport
  shutdown, and repair its task-owned launchers.
- Point ecosystem and package-family navigation at the immutable v1.4.0
  documentation set.
- Publish the module's family, capabilities, ownership, lifecycle, supported
  environments, package selection, and delivery status, and link the README to
  the immutable v1.3.0 ecosystem index and family guidance.

## [1.0.0] - 2026-08-25

### Changed

- Restore standalone interoperability targets for the compatibility module and
  clean external consumer verification.
- Synchronize management-probe assertions with the owned readiness transition
  so race-enabled verification cannot observe partial startup.
- Normalize reference-durability imports with the standalone CI formatter.
- Align nested integration and benchmark modules with the current standalone
  root archive checksum used by repository-local and CI verification.
- Make CodeQL resolve nested modules through that same current root archive.

- Exclude intentional nested modules from root local-proxy archives so local,
  bootstrap, CI, and public module checksums describe the same source
  boundary.

- Track the pinned documentation-tool lockfile so clean CI checkouts install
  the exact validated cspell dependency.

- Reconcile standalone dependency checksums against deterministic current
  module archives so CI, local verification, and release consumers resolve
  identical content.

- Harden standalone documentation validation with deterministic spelling and
  link checks, package-specific documentation gates, and repository-local
  contributor guidance.

### Documentation

- Link the package README to the package documentation index and released
  shared repository tooling.

### Added

- Add hardening simulations for stateful resilience lifecycles, concurrent
  policy activity, sustained dependency outages, replica scaling, mixed
  revisions, cold state, HPA feedback, and bounded fleet amplification.
- Bound runtime observation identities to 128 bytes and add structural guards
  against implicit policy stacks, copied resilience algorithms, and global
  policy registries.
- Add explicit component admission closure before cancellation, with
  concurrency-safe repeated drain, rollback ordering, retained failures, and
  integration hooks for stateful resilience policy lifecycle.
- Add resilience adoption evidence and guidance for named policy construction,
  inbound and outbound placement, shared budgets and deadlines, readiness,
  diagnostics, and Kubernetes replica and termination semantics.

- Add caller-owned runtime observation with identity-enriched logging and
  bounded construction, lifecycle, component, task, probe, maintenance, and
  business-request events.
- Add optional store-backed maintenance mode with `down`, `up`, and `status`,
  multi-replica storage adapters, readiness withdrawal, retry and refresh
  headers, redirects, custom responses, and secret-cookie bypass.
- Add a canonical no-workspace clean-consumer gate that resolves and exercises
  every documented public package through the repository source proxy without
  a `replace` directive.
- Allow typed service commands to declare bounded CLI options that are parsed
  before their configuration loader receives the immutable invocation.
- Add the cohesive `Main`, `Execute`, typed command, management probe, and
  business HTTP construction path with correlation-owned request identity.
- Expose base and per-connection context hooks through `serverhttp` options.
- Bound context-aware component startup with a configurable 30-second default.
- Freeze the cohesive service-platform consumer inventory, public contracts,
  dependency direction, compatibility plan, and numeric performance and
  adoption budgets required before production API implementation.
- Add bounded Track, Postal, and Location adoption fixtures that preserve
  explicit role dependencies and caller-owned correlation.
- Add an equivalent-behavior comparison harness for plain `net/http`,
  low-level and cohesive `service`, Chi, Gin, Echo, and Fiber/fasthttp.
- Add isolated process comparison evidence for startup, RSS, stripped binary
  size, JSON-RPC and probe latency, throughput, and graceful shutdown.
- Extend equivalent-behavior performance evidence with Track ingestion and
  JSON-RPC fan-out, Location lookup, and worker dispatch and supervision.
- Measure configured HTTP drain in a separately started process against the
  declared graceful-shutdown deadline.
- Add a checksum-pinned disposable Kubernetes gate that proves canonical probe
  and correlation behavior, readiness withdrawal, bounded termination,
  business-only Service exposure, and probe-free one-shot migrations.
- Allow a selected typed plan to supply its validated management listener
  configuration after application configuration loading.

### Compatibility

- Added a pinned module export baseline so incompatible public API changes
  fail the canonical repository gate.

### Changed

- Publish the module from its standalone `github.com/faustbrian/go-service` identity while preserving its documented API and behavior.
- Replace obsolete owned-module pseudo-version pins with the monorepo's local
  `v0.0.0` source-proxy coordinates; release tooling continues to emit exact
  `v1.0.0` dependency versions.
- Close component admission before root-runner, supervised-failure, and
  startup-rollback cancellation so accepted work observes a stable drain
  boundary.
- Remove unsupported exact-coverage and 2/2-mutation claims from the cataloged
  non-production adoption harness while retaining its behavioral, race, and
  frozen bootstrap-budget evidence.
- Supersede the earlier exact-`v1.0.0` publication decision for this platform
  goal: completion now ends at a verified commit tree, while version selection
  and tag publication require separate maintainer authorization.
- Align compatibility, integration, security, testing, and release guidance
  with the repository's Go 1.26.5 toolchain and sole owned CI workflow, and
  state that platform completion does not select or publish a `v1.0.0` tag.
- Reconcile the adoption and evidence summaries with the reviewed passing
  Darwin and Linux/arm64 process-performance reports.
- Point every hosted service-gate mapping at the repository's sole owned CI
  workflow.
- Rebaseline only the Darwin request, probe, startup, no-work shutdown, and
  cohesive idle-RSS performance budgets from reviewed default-runtime captures
  under the accepted sustained daily-work load.
- Default platform correlation uses bounded buffered UUIDv4 entropy to reduce
  per-request system randomness overhead without changing identifier semantics.
- Migrate every runnable service example and the Kubernetes workload guide to
  the cohesive command API, canonical management probes, and role-specific
  initialization contract.
- Pin owned sibling modules to immutable source revisions so service resolves
  from a clean external consumer without relying on `go.work`.

- Move the lifecycle API from the pre-release `service/service` import into the
  canonical root `service` package.
- Replace ambiguous `serverhttp` request-ID ownership with the typed
  `correlation/http` adapter.
- Join supervised tasks before closing their infrastructure components and
  retain startup success while graceful cleanup runs.
- Supervise business HTTP so listener draining begins with readiness withdrawal
  while dependency components remain available until in-flight work joins.
- Withdraw readiness immediately when the service lifetime context is
  canceled.
- Escalate a second process signal by canceling remaining work while retaining
  the original cleanup deadline and exit classification.
- Apply `Execute` signal events from command construction through startup,
  finite work, and cleanup while preserving the initiating typed cause.
- Keep an omitted caller-owned logger absent so the logging-disabled cohesive
  path carries no platform logging initialization or binary cost.
- Refresh the hardening verdict with exact final-commit hosted evidence and
  clarify that release publication is a separate maintainer action.
- Correct the platform release verdict to distinguish completed owning-module
  adapters and consumer spikes from the remaining performance, aggregate
  verification, and separately authorized publication gates.
- Record current input-fingerprinted local verification, including exact
  coverage and mutation results plus retained NilAway and SBOM warnings.
- Record the sustained daily-work performance environment and preserve the
  failed frozen absolute and lifecycle-relative budgets without waiting for an
  otherwise idle host or weakening the thresholds.
- Refresh the release evidence matrix against the current service fingerprint
  after analyzer maintenance and retain the current frozen-budget failures as
  release blockers.
- Record passing Linux/arm64 portable and relative performance budgets plus
  current complete framework and middleware-state comparison coverage while
  retaining the failed Darwin absolute budgets as release blockers.

### Added

- Add an isolated, pinned compatibility module and hosted gate that execute the
  real configuration, logging, telemetry, authentication, authorization,
  scheduler, and queue integration contracts without changing core dependencies.
- Prove real sensitive configuration failures preserve typed causes, redact
  rendered secrets, and prevent later component startup.
- Refresh five-sample lifecycle, middleware, readiness, and integration
  benchmark baselines after the concurrency hardening changes.

### Fixed

- Record the reviewed disposition of every retained service and process-harness
  NilAway advisory without representing the analyzer result as clean.
- Enforce statistically significant paired evidence before classifying a
  relative platform benchmark ratio as a regression, and distinguish the
  corrected historical relative verdict from unchanged absolute failures.
- Keep typed command options on the bounded CLI command-set path so cohesive
  service binaries remain within the frozen absolute and relative size budgets.
- Run compatibility dependency and vulnerability checks through the canonical
  repository verifier so mutable local `v0.0.0` source-proxy checksums cannot
  poison workspace verification.
- Restore clean external installation from `main` by pinning the service
  module's sibling requirements to reachable main pseudo-versions.
- Resolve unreleased sibling modules from their main-branch pseudo-versions so
  clean consumers can install the service module before tagged publication.
- Apply the shared health-check concurrency limit before scheduling check work
  so hostile probe traffic cannot create one waiting goroutine per check.
- Treat supervised task results matching their canceled context or cancellation
  cause as normal shutdown so context-aware runners do not create false errors.
- Preserve public nil-context rejection tests under direct Staticcheck and
  golangci-lint without weakening either analyzer.

## Pre-platform implementation record (unreleased) - 2026-07-16

### Added

- Establish the module, architecture, lifecycle, security, contribution, and
  release contracts for the initial implementation.
- Add ordered lifecycle startup, rollback, draining, concurrent repeatable
  shutdown, typed failures, cancellation causes, panic containment, and
  supervised-task joins in the `service` package.
- Enforce exact coverage for packages with executable production statements
  while allowing documentation-only packages to remain minimal.
- Add bounded process runners with owned OS signal subscriptions,
  caller-managed signal channels, and signal-preserving cancellation causes.
- Add the `serverhttp` runtime with explicit listener ownership, secure timeout
  defaults, bounded draining, request IDs, body limits, panic recovery, and
  deterministic standard-library middleware composition.
- Add lifecycle-aware health handlers with stable secret-safe JSON, bounded
  concurrent or sequential dependency checks, panic containment, and explicit
  protection from cancellation-ignoring checks.
- Add dependency-neutral lifecycle hooks and optional caller-owned `slog`
  status reporting for configuration, telemetry, queue, and scheduler wiring.
- Add `servicetest` barriers, controlled components, concurrent event recording,
  and bounded HTTP probe capture for deterministic tests without sleeps.
- Add runnable HTTP API, RPC, worker, ingester, scheduled-command, and mixed-role
  adoption examples.
- Add signal-aware wait helpers for runtimes that register supervised tasks
  after startup while preserving parent cancellation causes.
- Add pinned CI, compatibility, security, fuzz, benchmark, dependency-update,
  signed-tag verification, provenance, and reproducible release automation.
- Add API, Kubernetes, migration, operations, compatibility, security,
  performance, FAQ, troubleshooting, and hardening evidence documentation.
- Queue concurrent health checks within their deadlines, propagate HTTP run
  cancellation into request contexts, bound probe capture before buffering,
  and keep timed-out component cleanup joinable.
- Make signal wait helpers observe supervised task failures so worker and
  mixed-role runtimes cannot remain blocked after their service is canceled.
- Add real-listener regressions for independent HTTP timeouts, hostile headers,
  disconnects, keep-alive expiry, response hijacking, and HTTP/2 operation.
- Document every exported field and enforce exported API documentation in the
  repository docs gate.
- Prevent startup from acquiring later components after cancellation, reject
  nil owned signals and nil-returning middleware, and make duplicate logging
  integration explicit configuration errors.
- Keep startup probes unavailable after failed startup rollback instead of
  treating every stopped lifecycle as successfully started.
- Bound concurrently supervised tasks with a safe default, explicit limit, hard
  ceiling, saturation error, deterministic regression, and fuzz coverage.
- Add pinned GitHub workflow validation to the local and hosted-equivalent
  `make check` gate.
- Add repeatable `Server.Close` so callers can release an owned listener when
  composition is abandoned before `Run`, with active and pre-run leak proof.
- Execute configuration, caller-owned logging, and authentication-before-
  authorization composition examples with complete error handling.
- Add enforced allocation budgets and refreshed five-sample latency baselines
  for lifecycle, middleware, readiness, and integration paths.
- Add deterministic evidence for concurrent lifecycle calls, signal storms,
  successful task return, dependency recovery, duplicate middleware, hook
  context propagation, and bounded log attributes.
- Add a release evidence matrix mapping lifecycle, HTTP, health, integration,
  resource, scenario, safety, CI, and release promises to executable proof.
- Refresh remote `main` before release comparison, prove stale-checkout
  rejection in an isolated Git remote, and make the README quickstart runnable.
- Remove the undeclared ripgrep dependency from safety and fuzz gates, and
  prove both scripts remain effective with only Go and standard shell tools.
- Require release tags to use an explicit locally available OpenPGP key that
  matches the hosted verification format instead of inheriting SSH signing.
- Add an executable queue and scheduler composition proving supervised work
  and reverse lifecycle cleanup without importing either optional module.
- Replace the RPC skeleton with a real `net/rpc` listener and expand the mixed
  service example to supervise consumer, processor, and scheduler roles.
- Prove successful health checks, startup rollback, and signal-driven shutdown
  cancel their timeout contexts immediately instead of retaining timers.
- Enforce exact production dependency boundaries and the absence of import-
  time initializers with architecture tests proven against temporary violations.
- Replace the safety regex with an AST scan so cgo imports in grouped import
  declarations cannot bypass `GO-SAFETY-1`.
- Require hosted jobs to resolve the latest Go patch so a stale runner cache
  cannot reintroduce a fixed standard-library vulnerability.
- Rehearse the complete signed-tag release flow in a disposable matching-main
  clone and record the successful OpenPGP verification evidence.
- Record the green hosted complete gate, security scan, and six-platform
  compatibility matrix on the final pre-release implementation.

[Unreleased]: https://github.com/faustbrian/go-service/compare/v3.10.0...HEAD
[3.10.0]: https://github.com/faustbrian/go-service/compare/v3.9.0...v3.10.0
[3.9.0]: https://github.com/faustbrian/go-service/compare/v3.8.0...v3.9.0
[3.8.0]: https://github.com/faustbrian/go-service/compare/v3.7.0...v3.8.0
[3.7.0]: https://github.com/faustbrian/go-service/compare/v3.6.0...v3.7.0
[3.6.0]: https://github.com/faustbrian/go-service/compare/v3.5.0...v3.6.0
[3.5.0]: https://github.com/faustbrian/go-service/compare/v3.4.0...v3.5.0
[3.4.0]: https://github.com/faustbrian/go-service/compare/v3.3.0...v3.4.0
[3.3.0]: https://github.com/faustbrian/go-service/compare/v3.2.0...v3.3.0
[3.2.0]: https://github.com/faustbrian/go-service/compare/v3.1.0...v3.2.0
[3.1.0]: https://github.com/faustbrian/go-service/compare/v3.0.0...v3.1.0
[3.0.0]: https://github.com/faustbrian/go-service/compare/v2.3.0...v3.0.0
[2.3.0]: https://github.com/faustbrian/go-service/compare/v2.2.0...v2.3.0
[2.2.0]: https://github.com/faustbrian/go-service/compare/v2.1.0...v2.2.0
[2.1.0]: https://github.com/faustbrian/go-service/compare/v2.0.0...v2.1.0
[2.0.0]: https://github.com/faustbrian/go-service/compare/v1.1.4...v2.0.0
[1.1.4]: https://github.com/faustbrian/go-service/compare/v1.1.3...v1.1.4
[1.1.3]: https://github.com/faustbrian/go-service/compare/v1.1.2...v1.1.3
[1.1.2]: https://github.com/faustbrian/go-service/compare/v1.1.1...v1.1.2
[1.1.1]: https://github.com/faustbrian/go-service/compare/v1.1.0...v1.1.1
[1.1.0]: https://github.com/faustbrian/go-service/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/faustbrian/go-service/releases/tag/v1.0.0
