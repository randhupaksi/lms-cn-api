# Daily learning contracts

This guide covers the course workflows that sit beside the official exam
system: materials, assignments, formative quizzes, announcements, the learning
calendar, teacher progress summaries, and Excel workbooks. Route registration
is in `internal/router/router.go`; each handler and service remains the source
of truth for request fields and access checks.

All routes below are beneath the configured API prefix, `/api/v1` by default,
and require an authenticated session. A route prefix does not grant access:
the API checks course enrollment or teaching assignment for each resource.

## Materials and assignment rubrics

Material endpoints remain under `/materials`. Teachers manage materials only
for courses they manage; students read published materials in courses where
they are enrolled. Content may include structured text and references to
protected image attachments. The API accepts a bounded, whitelisted document
shape, rejects arbitrary HTML and unsafe links, and checks that referenced
images belong to the material. `estimated_minutes` stores the reading-time
estimate shown by the web client.

Assignment endpoints remain under `/assignments`. Optional rubrics contain up
to 12 criteria. Criterion maximum scores must add up to the assignment's
maximum score. When grading with a rubric, every criterion score must be within
its own range, and the final score must equal the sum of criterion scores.
The grading request must include a non-null score; an explicit `0` is valid,
while an omitted or `null` score is rejected. The score must remain within the
assignment maximum.
Existing submission ownership, course scope, and publication rules still
apply.

## Formative quizzes

Routes are registered at `/practice-quizzes`:

| Method and path | Purpose |
|---|---|
| `GET /practice-quizzes` | List quizzes; accepts the standard pagination parameters and optional `course_id`. |
| `POST /practice-quizzes` | Create a draft quiz for a managed course. |
| `GET /practice-quizzes/:quizID` | Read a quiz within the caller's course scope. |
| `PUT /practice-quizzes/:quizID` | Replace a draft quiz. Its course cannot be changed. |
| `POST /practice-quizzes/:quizID/publish` | Publish a managed course quiz. Published quizzes are locked against edits. |
| `POST /practice-quizzes/:quizID/attempts` | Start or resume the student's attempt on a published quiz. |
| `GET /practice-quizzes/attempts/:attemptID` | Read the current student's own attempt. |
| `POST /practice-quizzes/attempts/:attemptID/submit` | Submit answers and receive the server-calculated result. |

Teachers who manage the course own authoring and publication. Students must be
enrolled in the quiz's course to start, resume, or submit an attempt. Other
school roles can use only the read operations allowed by their service scope.

Each quiz has 1–50 questions and 1–99 allowed attempts. A question accepts
2–6 options, one of which must be correct. Points are calculated on the API.
Student quiz payloads omit the answer key and explanation while an attempt is
open; the review is returned after submission. These scores are formative and
do not alter official exam attempts, exam results, or result publication.

## Announcements and learning calendar

The `/learning` group provides:

| Method and path | Purpose |
|---|---|
| `GET /learning/announcements` | Read visible announcements; accepts optional `course_id` and standard pagination. |
| `POST /learning/announcements` | Create a draft announcement for a managed course. |
| `PUT /learning/announcements/:announcementID` | Edit a draft without moving it to another course. |
| `POST /learning/announcements/:announcementID/publish` | Publish the announcement. |
| `GET /learning/calendar?from=YYYY-MM-DD&to=YYYY-MM-DD` | Read a role-scoped calendar window. |

Only assigned teaching staff can create, edit, or publish course
announcements. A scheduled time, when supplied, must be in the future.
Students see published announcements for enrolled courses when those
announcements are due to appear. Course reads for staff are scoped to their
course assignments; school administrators use their authorized school-wide
read scope.

Calendar dates use school time (WIB, UTC+7). The window must be in order and no
longer than 90 days. Events are published assignment deadlines, published
official exam start times, and published announcements with a scheduled time.
The API returns at most 500 events, ordered by start time.

## Teacher course learning summary

`GET /analytics/courses/:courseID/learning` is available to teaching staff
assigned to the requested course. The response contains aggregate enrollment,
published-material completion, assignment submission/grading, and formative
quiz attempt metrics. It contains no student names or individual records.

Dashboard `learning_progress` is student-only and reports the student's
published material, assignment, and formative quiz progress within currently
enrolled courses. See the [dashboard insights contract](DASHBOARD_INSIGHTS.md)
for exact response fields and query scope.

## Course workbook import and export

The `/learning/workbooks` group is available to teaching staff. Import and
export also require course-manager access.

| Method and path | Response or input |
|---|---|
| `GET /learning/workbooks/template` | Downloads the XLSX template. |
| `GET /learning/workbooks/courses/:courseID/export` | Downloads course materials, assignments, rubrics, and practice quizzes. |
| `POST /learning/workbooks/courses/:courseID/import` | Multipart form upload with an XLSX field named `file`. |

The workbook has `Panduan`, `Materi`, `Tugas`, and `Kuis` sheets. The visual
style uses an evergreen title band, green column headers, a lime accent, pale
sage row banding, and Aptos fonts to match the LMS identity while keeping the
spreadsheet clear to scan. Imported materials and quizzes contain text data;
protected attachments are managed through the LMS material editor.

Uploads are limited to 5 MiB and 24 MiB after decompression. Each content type
is limited to 500 rows. The parser rejects unrecognized sheets, formulas,
invalid date/number values, malformed rubric data, missing quiz material
references, and quizzes without a valid answer key. Assignment deadlines use
`YYYY-MM-DD HH:mm` in WIB. A quiz's questions occupy separate rows; its title
groups them, and all rows in the group must use the same quiz settings.

The API validates the workbook before writing, checks title conflicts against
existing course content, then creates the accepted rows as drafts in one
database transaction. If validation, reference, or conflict checks fail, none
of the workbook is imported. Review and publish the drafts in the LMS after
import. Exported workbooks include quiz answer keys and assignment rubrics, so
store them in a school-approved location.

Migration `000011_daily_learning` adds the learning content, rubric, formative
quiz, and announcement schema used by these routes. Run the checked-in
migrations before starting the API; see the [architecture guide](ARCHITECTURE.md)
and [operations runbook](OPERATIONS.md) for migration behavior and recovery.
