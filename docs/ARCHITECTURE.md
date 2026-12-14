# Citra Negara LMS API Architecture

This repository runs the Citra Negara LMS API as a Go/Gin modular monolith
backed by MySQL through GORM. It serves one school and is deployed separately
from the Next.js client. Shared transport rules are in
[HTTP API Contracts](API_CONTRACTS.md); access controls and threat boundaries
are in the [Security Baseline](SECURITY.md).

## Runtime shape

```text
cmd/api
  └─ internal/app
      ├─ internal/config
      ├─ internal/database ── MySQL + numbered SQL migrations
      └─ internal/router
          ├─ middleware
          └─ internal/modules
              ├─ handler → service → repository → GORM/MySQL
              └─ pkg/ (shared transport and domain-agnostic helpers)
```

The application starts and handles a request in this order:

1. `cmd/api/main.go` creates and runs `internal/app.Server`.
2. `app.New` loads and validates environment configuration, opens MySQL,
   applies pending versioned migrations, optionally seeds fictional development
   data, and composes the router.
3. `app.Run` starts the HTTP server and the attempt-expiry worker. A shutdown
   signal stops the server within the configured timeout and closes the DB pool.
4. The router applies request ID, structured logging, security headers, CORS,
   gzip, and panic-recovery middleware before registering public and protected
   route groups.
5. A handler parses and validates transport input, obtains the authenticated
   principal when required, calls a service, and maps its result through the
   shared response package.

`/health/live` confirms process liveness. `/health` also pings MySQL and is the
readiness check. Both are mounted beneath `API_PREFIX`, whose default is
`/api/v1`.

## Responsibilities and boundaries

| Area | Owns | Main implementation |
|---|---|---|
| Composition | Configuration, dependencies, and lifecycle | `cmd/api/`, `internal/app/` |
| Routing | Route groups, shared middleware, module wiring | `internal/router/`, `internal/middleware/` |
| Identity and authorization | Session identity and role/capability gates | `internal/modules/auth/`, `internal/authz/`, auth middleware |
| Domain modules | DTOs, validation, use cases, repositories, handlers | `internal/modules/<domain>/` |
| Persistence lifecycle | MySQL connection, numbered migrations, development seeders | `internal/database/`, `migrations/` |
| Shared packages | Response envelopes, errors, binding, pagination, CSV safety | `pkg/` |

Handlers own HTTP concerns and must not perform direct GORM queries. Services
own business decisions, cross-module orchestration, and transactions.
Repositories own query construction and persistence details. DTOs whitelist
the fields accepted from or exposed to callers. Domain modules may call a
narrow exported service capability, but must not import another module's
private repository or model implementation.

`pkg/` stays domain-agnostic. Put a shared primitive there only after at least
two consumers establish a stable contract; otherwise keep it within its
feature.

## Domain and route map

This table lists the route prefixes. Check the registered handler for exact
endpoints and the service for their authorization rules.

| Domain | Route family | Focus |
|---|---|---|
| Authentication and users | `/auth`, `/users` | Login/session lifecycle, account administration, credential and session actions |
| Academics | `/academic-years`, `/class-groups`, `/subjects`, `/courses` | School structure, courses, membership and assignment boundaries |
| Teaching schedules | `/schedules`, `/teacher/schedule` | Effective weekly course slots, date-specific changes, and school holidays; rules are in [Teaching Schedules](TEACHING_SCHEDULES.md) |
| Questions and exams | `/questions`, `/exams` | Authoring, publication, exam setup and snapshots |
| Attempts | `/student/exams`, `/student/attempts` | Student eligibility, time, answer persistence, submission and expiry |
| Results | `/results`, `/student/results` | Staff grading/review, publication, student visibility and exports |
| Materials and assignments | `/materials`, `/assignments` | Structured course content, protected attachments, submissions, rubrics and feedback |
| Formative quizzes | `/practice-quizzes` | Course-scoped practice authoring, attempts and server-side scoring |
| Daily learning | `/learning`, `/learning/workbooks` | Announcements, calendar events, and course-scoped XLSX import/export |
| Monitoring and audit | `/monitoring`, `/audit-logs` | Course-scoped live exam status and administrative event review |
| Analytics | `/analytics` | Dashboard aggregates and bounded insight series |
| Governance | `/governance` | Exam readiness, school settings, quality and reports |

`internal/router/router.go` composes these groups. Student attempt routes are
mounted below `/student`; results expose separate staff and student groups.
The `curriculum` role receives explicit academic capabilities while account
administration and school governance remain separately gated. Detailed
governance invariants are in
[School Governance](SCHOOL_GOVERNANCE.md), and dashboard fields are in
[Dashboard Insights](DASHBOARD_INSIGHTS.md).

## Transaction, ownership, and exam boundaries

- A principal is created from a verified access token and checked against the
  active server-side session. Role middleware provides an outer route gate;
  services still verify resource ownership and course assignment for the
  requested operation.
- Exam snapshots, deadlines, attempt state, and answer persistence are server
  owned. Attempt start, answer saves, and submission require idempotency keys
  and execute through transactional service/repository paths.
- Result visibility is explicitly published. Student-facing DTOs omit correct
  answers and unpublished results.
- Course access is resolved through authenticated membership or teaching
  assignment, not caller-supplied role or owner IDs.
- Material attachment metadata and bytes are stored together in MySQL. Reads
  use protected download routes and the same course-ownership boundary as the
  material.
- Rich material content accepts a bounded, whitelisted document shape. Image
  references are checked against protected attachments owned by that material.
- Formative quiz attempts and scores are independent of official exam attempts
  and published exam results. Correct options and explanations stay out of
  student responses until submission.
- Workbook imports validate all rows before writing. Content is created as
  drafts in one database transaction; course ownership and duplicate-title
  checks remain server-side.
- Governance overview, readiness, reporting, settings, and published schedules
  remain available; schedule-request routes are no longer part of the API.

These boundaries describe how the code is organized; they do not cover every
domain acceptance rule. When changing a workflow, check its service and tests.

## Database and migration lifecycle

`internal/database.RunMigrations` applies checked-in, ordered `.up.sql` files
and records applied versions in `schema_migrations`. The API runs this before
registering the server. Production schema evolution uses these migrations;
automatic model synchronization is not the production path. Migration locking,
partial-application recovery, rollback limits, and backup procedures are in the
[operations runbook](OPERATIONS.md).

Demo seeders provide a separate path for development data, gated by
`SEED_DEMO_DATA`. They use fictional records and are rejected outside
development. They are not migrations and must never create real student data.

## Adding or changing a capability

| Change | Primary owner | Also inspect |
|---|---|---|
| Request/response shape | Domain DTO and handler | [HTTP contract](API_CONTRACTS.md), frontend service/types |
| Role or resource access | `internal/authz/`, middleware, domain service | [Security](SECURITY.md), role and ownership tests |
| New domain workflow | Domain service/repository/handler plus router registration | Migration safety, transaction boundaries, web consumer |
| Persistent schema | `migrations/` and owning model/repository | [Operations](OPERATIONS.md), integration fixtures |
| Shared response or parsing behavior | `pkg/` | All handler consumers and contract tests |
| Test or release process | Test sources and CI workflow | [API testing](TESTING.md), workspace status |

Run the relevant checks in [API Testing](TESTING.md). Never include real
credentials, tokens, answer keys, student identities, or query-bound values in
docs, test output, or logs.
