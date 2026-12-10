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
as `assigned_class_group_id` to those actors. This is the student's single
current administrative placement; the update does not change course members,
course access, or learning history and does not create placement history.

`GET /users?role=student&include_class_groups=true` returns a `class_groups`
array derived from the student's existing course enrollments and each course's
class group. A student may have more than one recorded class or none.
The legacy query parameter `class_group_id` filters this list to students
enrolled in at least one course for that class; it does not filter the direct
administrative placement. It is only valid with `role=student`, and the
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
`users.class_group_id`. Each course's `teachers` and `students` lists come from
that course's membership records and remain independent of administrative
placement. A Walas assignment does not grant course, content, examination, or
grade access and does not add or remove course members. Changing a student's
administrative class likewise does not change course membership. Disabling or
changing the role of an assigned teacher does not create history or another
assignment state; the teacher self view requires an active teacher account, and
an academic manager can replace or remove the assignment. A class group with a
Walas assignment must be explicitly unassigned before the class group or its
assigned teacher account can be deleted.

## Course membership changes

The existing `PUT /courses/:courseID/teachers` and
`PUT /courses/:courseID/students` endpoints replace the full membership list.
The web member-management flow uses the additive `PATCH` contracts below so a
batch addition cannot silently drop existing members:

| Method / path | Contract |
|---|---|
| `PATCH /courses/:courseID/teachers` | Body: `{ "expected_user_ids": [...], "add_user_ids": [...], "remove_user_ids": [...] }`. Superadmin, principal, curriculum, or admin may update. The expected list must match the current roster; additions must be active teacher or curriculum accounts, and at least one teacher must remain. |
| `PATCH /courses/:courseID/students` | Same delta shape. Superadmin, principal, or admin may update. Additions must be active students. Explicit removals are rejected while the student has submission, material progress, quiz/exam attempt history, or participation in an active exam. |

Both delta operations run in a transaction, reject duplicate/overlapping IDs,
and return `COURSE_ROSTER_CHANGED` if the roster changed since it was loaded.
Clients should reload the roster after a conflict. These operations only
change the selected course membership; they do not change a student's
administrative class placement. Moving a student between class groups does not
invoke either membership endpoint.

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
