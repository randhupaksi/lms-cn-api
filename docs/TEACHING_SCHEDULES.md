# Teaching Schedule Rules

This guide describes the weekly teaching timetable and its one-date changes.
It does not cover exams, assignments, student calendars, or attendance
check-ins. The API source and migration remain authoritative.

## Data ownership

An existing `Course` remains the owner of its class, subject, academic year,
teacher and student memberships, materials, assignments, grades, and exams.
Schedule records refer to a course; they never create a course or alter its
members. A subject has an `is_active` flag so the catalog can keep old records
while preventing inactive subjects from being selected for new courses and
weekly plans. Deactivating a subject does not silence an already active plan
or remove its course history.

The LMS does not currently model Absensi CN's organizational units, majors, or
semester scope. Its valid schedule context is the existing course, class
group, subject, academic year, and assigned teacher. It also uses manual
start/end times rather than teaching-period numbers.

## Roles and visibility

| User | Access |
|---|---|
| Superadmin, principal, curriculum, admin | Manage weekly plans, dated changes, and school holidays. |
| Teacher | Read their own active course schedule and one-off substitute assignments. |
| Student | No teaching-schedule route is provided. |

Creating a weekly plan requires an active teacher who is already assigned to
that course through `course_teachers`. A substitute must be an active teacher.
The substitute sees only the one meeting's class/course metadata through the
teacher schedule response; the assignment does not add course membership or
grant access to learning content.

## Weekly plans

A plan ties an existing course and assigned teacher to one or more weekly
slots. Each slot uses an ISO weekday (`1` Monday through `7` Sunday) and a
manual `HH:mm` start and end time in the school's WIB clock. The end must be
later than the start. A slot ending at 08:30 may be followed by one starting at
08:30.

The effective start must fall inside the course's active academic year. An
optional end must not precede the start or exceed the academic-year end. The
course, academic year, subject, and teacher must all remain active. A teacher
must still be a member of that course.

Two recurring slots conflict only when their effective periods contain a
shared occurrence of the same weekday and their time ranges overlap. The API
checks other active plans in the same academic year for either the same
teacher or the same class group. A row lock on the teacher and class, inside
the save transaction, serializes competing schedule writes so simultaneous
requests cannot both pass the conflict check. Back-to-back ranges are valid.

Editing a plan creates a new dated version and keeps its prior record for
history. A plan that has already started cannot be rewritten in place; the
replacement must start in the future. Deactivation keeps the record. A
deactivated plan cannot be reactivated through the API; create a new version
instead. Course and teacher foreign keys restrict destructive deletion while
schedule history remains.

## One-date changes and holidays

An override attaches to a real slot and its matching calendar date. The API
supports:

- `cancelled`: suppress that one occurrence;
- `rescheduled`: suppress the original occurrence and add a replacement date
  and manual time range;
- `substitute`: suppress the original teacher's occurrence and show the
  one-time assignment to another active teacher.

Each change needs a reason and appends a before/after event to the override
history. It does not edit the weekly plan. A cancelled override can be
replaced or withdrawn while retaining its event history. A moved or substitute
meeting is checked against recurring and other one-date meetings for the same
class or teacher. Its original and replacement dates must be within the
academic year and outside active school holidays.

School holidays are global date ranges. Active holiday ranges may not overlap.
On an active holiday the teacher response shows one holiday entry for the
date instead of its routine classes. Creating or revising a one-date override
and holiday creation or status changes share academic-year row locks, so a
holiday cannot race with an override on the same date. Weekly plan edits use
class and teacher locks for their overlap checks. This feature does not perform
attendance, GPS, check-in tickets, report cards, or other attendance-system
workflows.

## HTTP routes

All routes use the normal `/api/v1` prefix and response envelope.

| Method and path | Access | Behavior |
|---|---|---|
| `GET /schedules/courses` | Academic managers | List active course references with their existing class, subject, and academic-year context. |
| `GET /schedules/courses/:courseID/teachers` | Academic managers | Return active teachers already assigned to an active course. |
| `GET /schedules/plans` | Academic managers | List active plans and retained plan history with slots. |
| `POST /schedules/plans` | Academic managers | Create a weekly plan. |
| `PUT /schedules/plans/:planID` | Academic managers | Create a new effective-dated version of a plan. |
| `PATCH /schedules/plans/:planID/status` | Academic managers | Deactivate a plan with `{ "is_active": false }`. |
| `GET /schedules/overrides` | Academic managers | List one-date changes. |
| `POST /schedules/overrides` | Academic managers | Create or revise one-date change data. |
| `PATCH /schedules/overrides/:overrideID/status` | Academic managers | Withdraw a change with `{ "status": "cancelled" }`. |
| `GET /schedules/overrides/:overrideID/history` | Academic managers | Read its audit trail. |
| `GET /schedules/holidays` | Academic managers | List holiday ranges and status. |
| `POST /schedules/holidays` | Academic managers | Add a non-overlapping holiday range. |
| `PATCH /schedules/holidays/:holidayID/status` | Academic managers | Activate or deactivate a range. Re-activation checks overlaps. |
| `GET /teacher/schedule?from=YYYY-MM-DD&to=YYYY-MM-DD` | Teacher | Read inclusive, effective occurrences for the signed-in teacher. Defaults to 14 days and accepts up to 90 days. |

The manager route group is guarded by the API. The teacher route takes the
teacher ID from the authenticated principal rather than from query parameters.

## Persistence and verification

Migration `000015_course_teaching_schedules` adds the subject status and the
plan, slot, holiday, override, and override-history tables. It is additive and
uses restrictive foreign keys to preserve references. Apply it only through
the normal versioned migration runner and validate it against a disposable
database before rollout; do not test against a regular or production database.

The opt-in MySQL workflow test exercises schedule conflict, adjacent-time,
holiday, cancellation, rescheduling, substitute visibility, and retained
course enrollment behavior. Run it only with the isolated loopback
`LMS_INTEGRATION_TEST_DSN` described in [Testing](TESTING.md). Unit tests cover
input and overlap rules without a database.
