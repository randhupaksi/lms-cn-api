# HTTP API Contracts

This guide defines the HTTP conventions shared by the web client and API
modules. Domain-specific rules are covered in their guides, including
[school governance](SCHOOL_GOVERNANCE.md) and
[dashboard insights](DASHBOARD_INSIGHTS.md). For token expiry, rotation,
revocation, cookie settings, and production setup, see the
[security baseline](SECURITY.md).

## Base path and route ownership

The router mounts routes beneath `API_PREFIX`, which defaults to `/api/v1`.
Handlers register domain routes in `internal/router/router.go`; the source
router and handler registrations are authoritative. A generated OpenAPI
artifact is not currently checked in.

| Domain | Default path family | Route registration owner |
|---|---|---|
| Health | `/health`, `/health/live` | `internal/router/router.go` |
| Public school profile | `/school-profile` | `internal/modules/governance/handler.go` |
| Authentication | `/auth/login`, `/auth/refresh`, `/auth/me`, `/auth/logout`, `/auth/change-password` | `internal/modules/auth/handler.go` |
| User access | `/users` | `internal/modules/users/handler.go` |
| Academic structure | `/academic-years`, `/class-groups`, `/subjects`, `/courses`, `/teacher/homeroom` | `internal/modules/academics/handler.go` |
| Teaching schedules | `/schedules`, `/teacher/schedule` | `internal/modules/schedules/handler.go`; see [teaching schedule rules](TEACHING_SCHEDULES.md) |
| Questions and exams | `/questions`, `/exams` | `internal/modules/questions/handler.go`, `internal/modules/exams/handler.go` |
| Student attempts | `/student/exams`, `/student/attempts` | `internal/modules/attempts/handler.go` |
| Results and grading | `/results`, `/student/results` | `internal/modules/results/handler.go`; grading rules are in `internal/modules/grading/` |
| Materials and assignments | `/materials`, `/assignments` | Their corresponding module handlers |
| Formative quizzes | `/practice-quizzes` | `internal/modules/practice/handler.go` |
| Course announcements and calendar | `/learning` | `internal/modules/learning/handler.go` |
| Learning workbooks | `/learning/workbooks` | `internal/modules/learningworkbooks/handler.go` |
| Analytics | `/analytics` | `internal/modules/analytics/handler.go` |
| School governance | `/governance` | `internal/modules/governance/handler.go` |
| Monitoring and audit | `/monitoring`, `/audit-logs` | Their corresponding module handlers |

`/health/live`, `/health`, `/school-profile`, and the login/refresh endpoints
are registered outside the authenticated route group. Business endpoints use
the authenticated group; role and ownership checks are also applied in the
router, handler, or service. A route prefix does not grant access. Check the
security and domain guides for the rules that apply to each role.

## JSON envelope

JSON endpoints use `pkg/response.Envelope`:

```json
{
  "success": true,
  "message": "Human-readable status",
  "data": {},
  "meta": {}
}
```

Error responses use the same envelope shape with `success: false`, a stable
machine-readable `code`, and a safe `message`. `errors` may carry field-level
messages; `data`, `meta`, `code`, and `errors` are optional and omitted when
empty. Clients should use the HTTP status and, when present, the stable error
code. They should not treat the human-readable message as a protocol value.

Handlers translate known application errors through `pkg/apperror`. Unknown
errors return a generic `INTERNAL_ERROR` response. Keep technical details in
protected server-side diagnostics, not in the response.

For student responses from `GET /practice-quizzes`, `has_open_attempt` marks
that the student already has an unfinished server-side attempt for that quiz.
The client uses this flag to offer resume access when the attempt limit has
otherwise been reached; the start endpoint remains the authority that returns
the same open attempt or rejects an exhausted quiz.

### Paginated lists

Endpoints that return `meta` use `page` and `per_page` query parameters. The
shared parser defaults to page `1` and `per_page` `20`, falls back to the
default for invalid or non-positive values, and caps `per_page` at `100`.
Metadata contains `page`, `per_page`, `total`, and `total_pages`. Not every
collection is paginated; follow the owning handler and service contract.

### Request bodies and non-JSON responses

JSON request bodies bound through `pkg/request.BindJSON` are limited to 4 MiB.
Invalid input maps to HTTP 422 with `VALIDATION_FAILED`; an oversized body maps
to HTTP 413 with `REQUEST_BODY_TOO_LARGE`. Domain constraints may return other
status codes and stable error codes.

CSV exports and protected material downloads return files instead of the JSON
envelope. The owning module defines their content types, filenames, size
limits, and access rules; see the [operations guide](OPERATIONS.md).

## User creation, directory edits and deletion

`POST /users` accepts `identifier`, `full_name`, `role`, and a temporary
password. The server authorizes the requested role for the actor: admin can
create teacher/student/admin/curriculum accounts; principal can create
curriculum/admin/teacher/student accounts; superadmin can create
principal/curriculum/admin/teacher/student accounts. The creation endpoint
never creates a superadmin account. Temporary passwords are 8-72 bytes and new
accounts must change them at first sign-in. The `/admin/users` form follows the
admin's four-role management scope; `/superadmin/users` has its separate role
selector.

`PATCH /users/:userID` retains the existing `identifier`, `full_name`, and
`status` fields and also accepts `role` and an optional `new_password`. The
admin directory may manage teacher, student, admin, and curriculum accounts;
superadmin directory scope remains teacher and student. Privileged role changes
remain on the separately reauthenticated role-change endpoint. Identifiers are
trimmed and normalized to lowercase, then checked against the unique index.
Validation and duplicate identifier responses include field errors keyed by the
JSON field name.

Admin and superadmin may also send `class_group_id` when the target account is
a student. Provide an existing class-group ID to place or move the student, or
an empty string to clear the current placement. The response exposes this value
as `assigned_class_group_id` to those actors. The class must belong to an
active academic year; a student may be unplaced by sending an empty string.
This is the student's single current administrative placement. It controls
future access to active Courses attached to the same class and academic year.
Moving or clearing a placement never deletes legacy Course membership rows,
learning progress, submissions, grades, or attempts. Published exam audiences
remain the snapshot selected when the exam was released.

`GET /users?role=student&include_class_groups=true` may also return a legacy
`class_groups` list derived from historical Course membership. That list is
informational compatibility data; it is not the current placement and does not
grant access. The `class_group_id` filter uses the direct
`users.class_group_id` placement. It is only valid with `role=student`, and the
endpoint's existing actor-role restrictions still apply.

An omitted or empty `new_password` leaves the stored password unchanged. A
provided password must be 8–72 bytes, is stored as a bcrypt hash, and requires
the user to change it at sign-in. A password or role update revokes the target's
active sessions in the same transaction. Role changes are rejected when any
academic, course, exam, assignment, practice, announcement, or governance
reference remains.

`DELETE /users/:userID` only removes teacher/student accounts that have no
academic or workflow references. The check and deletion run in one transaction;
linked history is never deleted as a side effect. A linked account receives a
`USER_HAS_LINKED_RECORDS` conflict with guidance to deactivate the account.
Deleting an eligible account removes its active sessions through the existing
foreign-key rule and records a `user.deleted` audit event.

## Class-group overview and homeroom teacher

The class overview and assignment routes use the academic manager guard already
applied to class-group mutations: superadmin, principal, curriculum, and admin.
The self-view route is teacher-only. A homeroom teacher is an assignment to a
year-specific class group, not a login role.

| Method / path | Contract |
|---|---|
| `GET /class-groups/:classGroupID/overview` | Returns the class group, its homeroom teacher (or `null`), students placed through `users.class_group_id`, and each course with its own teacher and student rosters. |
| `PUT /class-groups/:classGroupID/homeroom` | Body: `{ "teacher_id": "<uuid>" }`. Sets or replaces the homeroom teacher. The target must be an active `teacher` account. Repeating the same assignment is safe. |
| `DELETE /class-groups/:classGroupID/homeroom` | Removes the assignment. Repeating the request when no teacher is assigned is safe. |
| `GET /teacher/homeroom` | Teacher-only self view. The actor comes from the authenticated session; callers cannot provide a teacher or class-group ID. Returns only assigned class groups and their administratively placed students, or an empty `classes` array when no assignment exists. |

The overview `data` has this shape (inside the normal JSON envelope):

```json
{
  "class_group": {
    "id": "<uuid>",
    "academic_year_id": "<uuid>",
    "name": "XI IPA 1",
    "grade_level": 11,
    "academic_year_name": "2026/2027"
  },
  "homeroom_teacher": {
    "id": "<uuid>",
    "identifier": "T-001",
    "full_name": "Nama Guru",
    "role": "teacher",
    "status": "active"
  },
  "students": [
    { "id": "<uuid>", "identifier": "S-001", "full_name": "Nama Siswa", "status": "active" }
  ],
  "courses": [
    {
      "course": {
        "id": "<uuid>",
        "name": "Biologi",
        "status": "active",
        "academic_year": { "id": "<uuid>", "name": "2026/2027", "starts_on": "2026-07-01T00:00:00Z", "ends_on": "2027-06-30T00:00:00Z", "status": "active" },
        "class_group": { "id": "<uuid>", "academic_year_id": "<uuid>", "name": "XI IPA 1", "grade_level": 11, "academic_year_name": "2026/2027" },
        "subject": { "id": "<uuid>", "code": "BIO", "name": "Biologi" }
      },
      "teachers": [ { "id": "<uuid>", "identifier": "T-002", "full_name": "Nama Guru", "role": "teacher", "status": "active" } ],
      "students": [ { "id": "<uuid>", "identifier": "S-002", "full_name": "Nama Siswa", "status": "active" } ]
    }
  ]
}
```

The top-level `students` list is based on direct administrative placement in
`users.class_group_id`. Each Course's `teachers` list remains explicitly
assigned. Its `students` list contains active student accounts placed in the
Course's class, when that class belongs to the same active academic year.
Historical `course_students` rows are retained for compatibility and history,
but do not grant current access. A Walas assignment does not grant Course,
content, examination, or grade access. Disabling or changing the role of an
assigned teacher does not create history or another assignment state; the
teacher self view requires an active teacher account, and an academic manager
can replace or remove the assignment. A class group with a Walas assignment
must be explicitly unassigned before the class group or its assigned teacher
account can be deleted.

## Course titles

`Course.name` remains the response field and a denormalized compatibility
column because existing list, schedule, learning, assessment, results, and
analytics queries read it directly. The server sets it to
`<subject name> · <class name>` on creation and updates it in the same
transaction as subject or class renames. API responses derive the title from
the related records as a consistency safeguard.

`POST /courses` requires `class_group_id` and `subject_id`; `academic_year_id`
and `name` are optional legacy inputs. The year is taken from the selected
class, and a supplied year that does not match is rejected. Inactive subjects
and inactive academic years cannot be selected for a new Course. The existing
unique key on academic year, class, and subject remains the duplicate guard.
`PUT /courses/:courseID` changes status only; a legacy `name` field is accepted
but ignored. Course IDs, relations, roster, and linked learning or assessment
records do not change when the title changes.

`GET /courses` accepts optional `search`, `academic_year_id`,
`class_group_id`, and `status` query parameters alongside pagination. The
academic and class filters are applied before pagination; `status` supports
`active` and `archived`. Role-based Course visibility remains in force when
filters are combined.

Migration `000017_derived_course_titles` saves current labels for rollback,
widens the compatibility column to 255 characters, and backfills canonical
titles. Its down migration restores those saved labels without narrowing the
column. The migration has been authored locally and has not been applied to a
database.

## Course membership changes

`GET /courses/:courseID/members` returns explicitly assigned teachers and the
current active student roster derived from class placement. Admin and
superadmin responses also include `roster_source: "class_placement"` and a
read-only `roster_transition` preview: newly eligible students and historical
Course members who no longer match the active placement. The preview does not
write or delete membership or learning records.

Teacher assignment remains explicit. The web member-management flow uses the
additive `PATCH` contract so a batch addition cannot silently drop existing
teachers:

| Method / path | Contract |
|---|---|
| `PATCH /courses/:courseID/teachers` | Body: `{ "expected_user_ids": [...], "add_user_ids": [...], "remove_user_ids": [...] }`. Superadmin, principal, curriculum, or admin may update. The expected list must match the current roster; additions must be active teacher or curriculum accounts, and at least one teacher must remain. |

Teacher changes run in a transaction, reject duplicate or overlapping IDs,
and return `COURSE_ROSTER_CHANGED` if the assignment changed since it was
loaded. The legacy student `PUT` and `PATCH` endpoints remain available for
compatibility but return `409 COURSE_STUDENT_ROSTER_DERIVED` to authorized
callers. Student access changes through the existing Admin/Superadmin class
placement flow; the server checks active account, active Course, active year,
and matching class/year on Course reads and learning actions. Course access
does not depend on a teaching schedule. A placement change affects future
Course access while preserving legacy memberships and all learning history.
Published exam participants remain unchanged; draft exam candidates are
validated against the current class roster.

## Practice quiz question workbooks

The quiz editor offers a separate question-only template and a read-only
preview. Both endpoints require the caller to retain the existing teaching-staff
role and manage the selected Course:

| Method / path | Contract |
|---|---|
| GET /practice-quizzes/workbook/template?course_id=... | Downloads citra-negara-template-soal-kuis-latihan.xlsx. |
| POST /practice-quizzes/workbook/preview | Multipart fields: course_id and .xlsx file; returns per-row validation without writing. |

The workbook contains only one Soal sheet: question, options A–F, answer
key, points, and explanation. It accepts up to 50 rows and 5 MiB. A preview
may contain both valid and invalid rows; confirmation adds only valid rows to
the current editor and saves the resulting draft through the existing Practice
create/update contract. Existing draft questions are appended and retained.
No question is written to the shared question bank or exam records, and the
quiz is never published by this flow.

## User XLSX workbooks

The following routes use the `/api/v1` prefix and require an authenticated
actor. They return an XLSX attachment for template/export or the normal JSON
envelope for preview/import:

| Method / path | Scope and behavior |
|---|---|
| `GET /users/import/template?scope=managed` | Admin and superadmin; teacher/student roles only. |
| `GET /users/import/template?scope=all` | Superadmin only; importable roles follow the existing account-create policy, and superadmin accounts cannot be created by workbook. |
| `POST /users/import/preview?scope=...` | Multipart `file`; validates the workbook and returns sanitized rows plus per-row errors without writing data. |
| `POST /users/import?scope=...` | Multipart `file`; repeats validation and creates all accounts in one transaction, or none. |
| `GET /users/export?scope=...&search=...&role=...` | Exports accounts within the caller's allowed scope and optional list filters. |

Import files must be `.xlsx`, at most 5 MiB and contain no more than 200 data
rows. The `Pengguna` sheet uses the fixed row-3 headers from the matching
template. All four import fields must be plain text; numeric identifiers,
formulas, unsupported sheets, malformed headers, invalid fields, duplicate
identifiers, and roles outside the existing create policy are reported before
any account is saved. Preview and error responses never include the temporary
password. Created accounts use the established forced-password-change flow.

For `scope=managed`, an admin's export can include teacher, student, admin, and
curriculum accounts; a superadmin's managed export includes teacher and student
accounts. The optional `role` filter follows that same boundary. `scope=all` is
available only to superadmin and exports all roles. The workbook's `Kelas`
column comes from the student's direct `users.class_group_id` placement and
includes the related academic year when present; it does not derive a class
from course enrollment. The cell is blank for non-students and students without
a direct class placement.

Export is capped at 10,000 rows. It includes account name, identifier, role,
class, status, and created/updated timestamps formatted in WIB. Passwords and
password hashes are never selected or written. Workbook downloads use private
no-store response headers. There is no count-only export endpoint; use the
paginated `GET /users` response's `meta.total` when a count is needed.

## System reports

`GET /governance/system-reports` is available only to `admin` and
`superadmin`. Optional query fields are `months` (`6` or `12`, default `12`),
`year_id`, `class_id`, `page`, and `per_page`. Academic filters scope course,
exam, grading, and activity data. Account counts by role remain system-wide.

The response contains global active/inactive account counts, filtered active
course/published-exam/pending-grading totals, exam lifecycle counts, and a
monthly activity series for exam starts, practice-quiz starts, assignment
submissions, and material completions. It also returns global monthly account
creation, content publication states, exam/practice/assignment workflow states,
published-result summary and score bands, class comparisons, and the eight
Courses with the most learning events in the selected period. Account creation
and role counts remain system-wide; academic filters scope Course-backed data.
Months use Asia/Jakarta boundaries. The paginated Course rows reuse the
published-results and pending-grading definitions from
`GET /governance/reports`; no student-level identity or answer data is
returned. Existing `/governance/reports` and its export retain their separate
role and response contracts.

## Authentication transport

Protected requests send the access token as `Authorization: Bearer <token>`.
Login and refresh return an access-token session in `data`; the rotating
refresh token is held in an HttpOnly cookie. The web client sends credentials
with requests so the browser can attach that cookie. The cookie path, secure
flag, and allowed origins are configured by the API. The
[security baseline](SECURITY.md) owns expiry, rotation, revocation, cookie
security, and production setup details.

When the access token expires, the client interceptor can try to refresh it
once. A successful refresh rotates the cookie. Do not add another refresh flow
in a feature handler or query hook. The
`must_change_password` session state restricts business requests until the
protected password-change endpoint succeeds; logout and session inspection
remain available.

### Refresh and logout recovery

The refresh endpoint clears its HttpOnly cookie only when the session is
definitively invalid, expired, or revoked (401). A temporary server or storage
failure returns an error without clearing the cookie. During initial restore,
the web client fails closed while a session is unverified, shows a retry action,
and does not render protected content. A definitive 401 requires a new login.

Logout locks access locally before requesting server revocation. The client
reports a completed logout only after the API confirms it; a network or server
failure keeps the local session locked and offers a retry. The pending logout
marker is limited to the current tab so reload does not restore permissions
before revocation is confirmed.

Exam attempt mutations use `Idempotency-Key` for start, answer save, and final
submission. A missing or invalid key is rejected; reusing a key with a
different payload returns a conflict. Clients should retain the same key when
retrying the same logical mutation and generate a new key for a new action.

## Cross-origin and request metadata

The API CORS middleware allows configured origins with credentials, permits the
`Authorization`, `Content-Type`, `Idempotency-Key`, and `X-Request-ID` request
headers, and exposes `X-Request-ID` to clients. Use request IDs to match a
safe client report with server logs. Never put credentials,
answers, or student identity into request IDs or URLs.

## Evolving a contract

1. Update the request or response DTO and behavior in the owning module.
2. Preserve role, ownership, transaction, and redaction rules in the service
   and repository path.
3. Add or update tests for normal, invalid, unauthorized, and failure responses
   in the relevant layer.
4. Update the web service, types, and journey tests if the client uses the
   changed contract.
5. Update this guide only for shared HTTP behavior; update a domain guide for
   domain semantics and the API documentation index when a new owner is added.

See [API architecture](ARCHITECTURE.md) for responsibility boundaries and
[API testing](TESTING.md) for the verification matrix.
