# School Governance API

See the [API documentation index](INDEX.md) for security and operational
guidance.

Scope: one school and six fixed roles (`superadmin`, `principal`,
`curriculum`, `admin`, `teacher`, `student`). Principal shares the documented
school governance, academic administration, monitoring, reporting, and
read-only audit access. Principal can manage admin, teacher, and student
accounts. Only superadmin can create/manage principal or superadmin accounts,
change roles, inspect sessions, and revoke sessions. Teacher ownership of
authoring, grading, and result publication remains unchanged.

Curriculum is a teaching-staff role with school-wide academic coordination. It
manages academic structure and can review readiness, quality data, published
exam schedules, and reports. It can author, grade, and publish only in courses where
it is explicitly assigned. It cannot manage accounts, audit logs, or school
settings. Superadmin and principal share school
governance; neither bypasses assigned-teacher ownership of learning content,
grading, or result publication.

## Endpoints (prefix `/api/v1`)

| Method / path | Actor | Behavior |
|---|---|---|
| GET `/school-profile` | Public | Whitelisted school name, motto, support email/message only |
| GET `/governance/overview` | Superadmin, principal, curriculum | Whole-school counters, role distribution, global exam lifecycle, six upcoming/running exams, quality checks, and 30-day published exam schedule |
| GET `/governance/exams` | Superadmin, principal, curriculum | Paginated readiness, searchable by title/course |
| GET `/governance/quality` | Superadmin, principal, curriculum | Six complete-data counts and at most eight samples per category |
| GET `/governance/agenda` | Superadmin, principal, curriculum | Published exam schedule only; date-only WIB range with exclusive end, maximum 366 days, capped at 500 |
| GET/PUT `/governance/settings` | Superadmin, principal | Read/save school profile and reporting reference; save requires version and reason |
| GET `/governance/settings/history` | Superadmin, principal | Last 50 version snapshots with actor name, reason, and date |
| GET `/governance/reports` | Superadmin, principal, curriculum | Paginated per-course aggregates; optional `year_id` and `class_id` |
| GET `/governance/reports/export` | Superadmin, principal, curriculum | Same filters, CSV capped at 10,000 courses, spreadsheet-formula protection |
| POST `/users` | Superadmin, principal, admin | Create with `identifier`, `full_name`, `role`, and temporary password; role assignment is server-checked and never creates superadmin |
| PATCH `/users/:id/role` | Superadmin | New `role`, `reason`, and `current_password`; revokes target sessions |
| GET `/users/:id/sessions` | Superadmin | At most 100 active session IDs and timestamps; no hashes/tokens |
| POST `/users/:id/revoke-sessions` | Superadmin | Revoke target sessions and record audit atomically |
| PATCH `/users/:id` | Superadmin, principal, admin | Update identity/status; the ordinary directory edit supports only teacher/student role changes and optional password updates, with session revocation for password/role changes |
| DELETE `/users/:id` | Superadmin, principal, admin | Remove only teacher/student accounts without academic/workflow references; retain audit history, reject linked records without cascading |

Governance endpoints use the shared response envelope and pagination metadata.
JSON dates are RFC3339; user-facing dates are WIB. Calendar entries are derived
from published exams and are read-only. No schedule-request endpoints are
exposed.

## Invariants

- Normal admin can list or mutate teacher/student accounts only. It can create
  teacher/student accounts, but cannot create administrators or manage
  privileged targets by guessing IDs.
- Superadmin can create principal/curriculum/admin/teacher/student accounts
  from its dedicated user-access page. Creating superadmin remains unavailable;
  granting that role requires the dedicated role-change action and
  current-password confirmation.
- Self-demotion/deactivation is blocked. Privileged mutations lock existing
  superadmin records; at least one active superadmin must remain.
- Teacher/student role changes are blocked while academic relations/history
  exist. Preserve identity attribution with a separate account when necessary.
- Password reset, deactivation, role change, and session revocation invalidate
  server sessions. Authentication compares token role/password-change state
  with current database state on authenticated requests.
- Directory role/password edits apply only to teacher/student targets. Role
  changes are blocked while academic or workflow history references the
  account; deletion is blocked for linked accounts and leaves academic records
  intact. Deactivate a linked account instead.
- Session `last_used_at` means last refresh-session rotation, not last request.
- Exam-schedule requests are outside the supported workflow. Legacy request
  records remain in the database for history and referential checks, but no API
  routes expose or mutate them. The development seeder still reads approved
  records so that refreshing demo dates does not overwrite those schedules.
- School settings use optimistic version checks and transactional history/audit.
  The passing reference affects report interpretation, not grades/publication.
- Role, status, credential, schedule, and settings changes are audited
  in the same transaction as the write. Audit logs have no mutation endpoint.

## Schema and local development data

The governance schema is introduced and extended by these migrations:

1. `000006_school_governance` — school governance data and access foundations.
2. `000007_principal_leadership_actions` — historical leadership-action
   schema, retired by migration `000010`.
3. `000008_curriculum_role` — curriculum role support and related constraints.
4. `000009_material_attachments` — protected file metadata and content for
   course material attachments.
5. `000010_retire_school_events_and_leadership_actions` — removes the unused
   general school-event and leadership-action tables while keeping exam agenda
   entries derived from published exams.

The complete current migration range is `000001` through `000010`. The up
migration permanently drops rows in the retired tables; its down migration
recreates empty tables and cannot restore those rows. Keep historical
migrations `000006` and `000007` unchanged so existing migration checksums
remain valid. Review the specific down migration and preserve a verified
backup before any rollback.

The API seeder creates fictional development data and runs only when
`SEED_DEMO_DATA` is enabled in a development environment. It is disabled in
production. Keep account identifiers and passwords out of documentation,
source control, and shared logs. For a controlled initial administrative
account, use the environment-based `cmd/bootstrap-admin` flow described in the
[API README](../README.md).

## Verification

Run from the API repository root:

```bash
go test ./...
go vet ./...
go build ./cmd/api
```

Optional transaction integration test: set `GOVERNANCE_MYSQL_TEST=1` and
`GOVERNANCE_TEST_DATABASE_URL` to a migrated, seeded, disposable localhost
database named `*_test` or `lms_governance_demo`, then run
`go test ./internal/modules/governance -count=1`. Integration fixture
mutations roll back; the test does not apply migrations.

Seeder restart preservation can be checked separately with
`GOVERNANCE_SEED_TEST=1` and the same disposable database URL, using
`go test ./internal/database -run TestDemoRestartPreservesGovernance -count=1`.

MFA/recovery, bulk imports, and external message delivery remain separate
future features. There are no placeholder controls claiming these capabilities.
