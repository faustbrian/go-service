# Changelog

All notable changes to this integration module are documented here.

## Unreleased

### Changed

- Exercise two Scheduler v4 replicas with the PostgreSQL v5 lease store,
  a caller-owned PostgreSQL v3 pool and Queue v2 Valkey Streams. Keep the
  Outbox, recovery and version-skew scenarios on their Queue v1 contracts.
- Adopt public Outbox v2.0.0 and its queue adapter v2.0.0 in both normal
  staging and fresh-process recovery, preserving transaction and queue
  lifecycle ownership. This internal harness remains non-releasable.
- Adopt published PostgreSQL v2.0.0 with fixture-owned DSN resolution and
  explicit startup ping, preserving native transactions and shutdown ownership.
- Adopt Idempotency v2 alongside Migrations v2 while preserving the reference
  service's migration SQL, atomic completion, and replay behavior.
- Adopt Migrations v2 through its required major-version import path while
  preserving the reference durability migration composition.
- Require Go 1.27.0 as the module language and minimum supported toolchain.
- Adopt Idempotency v1.1.0's canonical outbox adapter together with the public
  Migrations v2 and PostgreSQL v1.1.0 lifecycle contracts.
- Make the queue composition explicitly reject acknowledgement before
  application processing completes.
- Join recovered delivery handling and acknowledgement to the service-owned
  intake-withdrawal, admitted-work drain, and exactly-once worker shutdown
  lifecycle.
- Repair all durability launchers so they resolve this repository from any
  working directory and pass their digest-pinned image identities to Docker.
- Align the transitive `golang.org/x/text` dependency with the current owned
  module graph.

### Added

- Add a digest-pinned PostgreSQL 14 through 18 durability composition matrix
  against Valkey 9.1.0 with task-owned backend and cache cleanup.
- Add a task-owned process-death and PostgreSQL/Valkey container-replacement
  recovery campaign with durable replay and queue reclamation checks.
- Maintained PostgreSQL and Valkey durability composition fixture, including
  transactional rollback isolation and unacknowledged-task recovery after
  consumer restart.
