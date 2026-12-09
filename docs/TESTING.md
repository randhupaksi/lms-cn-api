# API Testing and Verification

Use this guide to choose checks for Go API changes. The
[architecture guide](ARCHITECTURE.md) describes module boundaries,
[HTTP contracts](API_CONTRACTS.md) cover shared transport behavior, and
[operations](OPERATIONS.md) explain production and recovery procedures.

## Local commands

Run these commands from `lms-cn-api/` with the Go version specified in
`go.mod`.

| Command | What it checks | Prerequisite |
|---|---|---|
| `gofmt -w <changed.go>` | Formats edited Go files | None. |
| `go vet ./...` | Static Go analysis | Go dependencies available. |
| `go test ./...` | Package-level unit and in-process HTTP tests | MySQL-specific checks skip unless explicitly enabled. |
| `go build ./cmd/api` | Builds the API executable | Go dependencies available; output binary is written under the working directory. |
| `go test -v -count=1 ./tests/integration` | MySQL migration and school workflow integration | A disposable loopback MySQL test database and `LMS_INTEGRATION_TEST_DSN`. |

`go test ./...` runs tests under `internal/`, `pkg/`, and
`tests/integration/`. MySQL-dependent tests run only when their environment
switches are set; otherwise, they report as skipped.

## Verification layers

| Layer | Source | Main coverage |
|---|---|---|
| Pure unit tests | `internal/**`, `pkg/**` files ending `_test.go` | Token validation, role capabilities, user-edit validation and deletion scope, grading, stable randomization, analytics window shaping, and audit/error privacy. |
| Router and middleware tests | `internal/router/`, `internal/middleware/` | Protected-route defaults, rate limiting, request recovery, and security headers. |
| Service boundary tests | `internal/modules/**` | Authorization-before-storage, business invariants, safe error paths, and CSV text escaping. |
| Database integration | `tests/integration/` and opt-in MySQL package tests | Migration replay/concurrency and preservation, role-scoped workflows, user role/password session revocation, refusal of linked-account deletion, safe deletion of an unlinked synthetic account, governance transactions, seed preservation, and read-only aggregate queries. |
| CI build checks | `.github/workflows/ci.yml` | Formatting, vet, tests, API build, and a separate MySQL 8.4 integration job. |

## MySQL checks are opt-in

Use only an isolated, disposable database bound to loopback. The integration
suite applies checked-in migrations and writes synthetic fixtures. Never point
it at a shared, staging, or production database. The school-workflow test
rejects a non-loopback host or a database name that does not end in `_test`.

| Check | Opt-in variables | What it does |
|---|---|---|
| School workflow and migration integration | `LMS_INTEGRATION_TEST_DSN` | Opens a loopback MySQL DSN ending in `_test`; applies migrations, verifies concurrent/repeated migration behavior, and runs synthetic workflow and access checks. |
| Governance MySQL transaction check | `GOVERNANCE_MYSQL_TEST=1`, `GOVERNANCE_TEST_DATABASE_URL` | Runs transaction and decision-integrity cases against an explicit loopback fixture. The test allows `_test` or the named development demo database; prefer a dedicated `_test` database. |
| Governance seeder restart check | `GOVERNANCE_SEED_TEST=1`, `GOVERNANCE_TEST_DATABASE_URL` | Checks that restarting the demo seeder preserves governed account/schedule changes; uses a transaction fixture. Use a disposable local database. |
| Analytics read-only schema check | `LMS_ANALYTICS_READONLY_CHECK=1`, local `.env` `DATABASE_URL` | Reads aggregates in a read-only transaction and permits only loopback development/test configuration. It does not add fixtures. |

Keep credentials in the ignored local environment or a secret manager. Do not
paste a DSN containing a password into shared documentation, source control,
CI logs, or support messages. Details of integration fixtures are in the test
sources; the flags above are not set by the regular unit-test command.

## CI behavior

`.github/workflows/ci.yml` runs on pull requests, pushes to `main`, merge-group
checks, and manual dispatch. The `verify` job checks tracked Go formatting,
runs `go vet ./...`, `go test ./...`, and builds `./cmd/api` into the runner's
temporary directory. A separate job provisions MySQL 8.4, creates a fresh
`_test` database, and runs `go test -v -count=1 ./tests/integration` with the
synthetic CI fixture. CI does not deploy the API and does not run the optional
governance seeder or analytics checks above.

## Load and release evidence

The k6 scenario in `tests/load/exam-flow.js` is a controlled load tool, not a
unit test or a CI capacity guarantee. Run it only with unique non-production
accounts and the environment guidance in [Operations](OPERATIONS.md). Record
the target environment, dataset size, concurrency, latency percentiles, error
rate, and database/pool metrics before making a capacity claim.

Passing source checks does not prove compatibility with the target database,
deployment readiness, backup recovery, support for school devices, or
production capacity. See
the workspace [implementation status](../../docs/IMPLEMENTATION_STATUS.md) for
the release evidence still required.
