# Contributing

## Before Editing

1. Read [`AGENTS.md`](AGENTS.md) and the affected module's current docs.
2. Run the narrow tests for the module.
3. Inspect direct consumers when changing a public or composition contract.
4. Preserve unrelated work and release-bound source attribution.

## Changes

Keep commits focused and conventional. Update affected changelogs for
user-visible behavior or migration impact. Public API changes require the
applicable compatibility evidence and documentation.

New direct dependencies and dependency updates must follow the
[dependency governance policy](AGENTS.md#dependencies-and-supply-chain). Package-local
update bots are forbidden; the root policy owns every module and action update.

Specification-backed changes must follow the
[specification governance contract](AGENTS.md#design). Update a decision record
and run conformance evidence when the change affects an interpretation or
claimed specification behavior. Peer behavior cannot silently select policy.

Mutation, race, fuzz, performance, and external-service gates are required only
when the change affects the risk they exercise or at an applicable release
boundary.

Do not add package-local workflows, permanent replacements, machine-specific
paths, bypass flags, broad mutation exclusions, or aggregate quality metrics
that hide a failing package.

## Verification

Classify the change under the Tier A-D assurance model in `AGENTS.md`. Use
Go 1.27.3; public module minima remain Go 1.27.0. An isolated checkout needs
no sibling repositories or coordination goal files. Begin with deterministic
root tests and one active target when lifecycle configuration changes, using
a disposable cache per bounded session:

```bash
(
  set -eu
  GOCACHE="$(mktemp -d)"
  export GOCACHE
  trap 'rm -rf "${GOCACHE}"' EXIT
  GOWORK=off go test ./...
  GOWORK=off go test . -run '^$' -fuzz '^FuzzConfig$' -fuzztime=2s -timeout=2m
)
```

Deterministic tests execute fuzz seeds/corpus, not active fuzzing, and omit
intentional nested modules.

`scripts/check.sh` runs the same checks as CI: `go vet`, `go test` (with
`-race` for the root, `compatibility` and `integration/adoption` modules),
the glippy lint configured in `.glippy.toml`, govulncheck and gosec, for all
nine modules. Vet and tests use the `integration` and `benchmark_disabled`
tags, which only `integration/reference-durability` and `benchmarks/platform`
use. Tool versions are pinned in `tools/go.mod`, so the Go toolchain is the
only prerequisite. Run one step with `scripts/check.sh test` (or `vet`,
`lint`, `vuln`, `gosec`). `API_BASE=<commit> scripts/check.sh api` fails on
incompatible changes to the root module's API since that commit; CI runs it
against the pull request's base.

All nine modules retain separate public/dependency boundaries. The
`integration/reference-durability` tests need PostgreSQL in `DATABASE_URL` and
Valkey in `VALKEY_ADDRESS`; CI provides both as service containers. CI also
runs `scripts/check-api-docs.go`, builds the examples, runs the candidate
consumer fixture in `scripts/testdata/clean-consumer` and a 5s fuzz smoke for
each fuzz target. These component assertions do not certify every composed
reference service or live durability semantics.

CI accepts false-by-default `platform_containers`, `constrained_load`,
`durability_recovery`, `durability_version_matrix`, and `durability_version_skew`
manual-dispatch inputs. The skew selection exercises independent released Queue
consumers; `check-version-skew.sh --build-only` checks their public build inputs
without starting the hosted-only process/backend campaign.
The first two use separate native Linux amd64 and arm64 runners without QEMU;
the recovery and supported PostgreSQL matrix campaigns use isolated Linux amd64
runners. Selected jobs must pass Required; unselected jobs remain skipped.
Scenario logs and summaries identify the checked-out source SHA, runner and
actual outcome. These are non-production qualification, not deployment or
universal platform-readiness evidence.

The workflow also accepts the optional `durability_composition`
manual-dispatch input. It runs the native `check-durability.sh` composition
against digest-pinned PostgreSQL 18.4 and Valkey 9.1.0 on an isolated hosted
runner, with public dependencies and disposable caches and service resources.
The selected result must pass Required; an unselected job is skipped, not
passing evidence. This proves transaction/replay/rollback and queue
handoff/drain/acknowledgement, not the separate destructive process-recovery
campaign or the complete supported-version matrix. Run those only for a named
recovery or version-compatibility requirement.

The disposable Kubernetes gate, `make -f verification/package.mk kubernetes`,
remains explicit, not an ordinary prerequisite. Report unavailable or failing
applicable commands; an unrelated unselected gate is neither a blocker nor a
pass.

glippy accepts the existing findings recorded in each module's
`.glippy-baseline.json`; new findings fail. Fix a finding, or suppress it
inline with `//glippy:ignore <rule> <reason>`. Secret scanning runs gitleaks
with `.gitleaks.toml`; reviewed false positives go in `.gitleaksignore` as
exact finding fingerprints.
After publication, `make -f verification/package.mk clean-consumer` must resolve
the released version through the public proxy without replacements. Candidate
composition before tagging does not satisfy that public-consumer boundary.

## Adding A Module

Follow [repository structure policy](AGENTS.md#repository-structure). New
modules require an explicit purpose, ownership boundary, dependency review,
and assurance proportional to their public contract and risks.
